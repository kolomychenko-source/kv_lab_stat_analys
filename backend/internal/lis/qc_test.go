package lis

import (
        "context"
        "math"
        "net/http"
        "net/http/httptest"
        "testing"
        "time"
)

// Фрагмент реального ответа get_lis_qc_data (поля-ID строками, числа float32).
const qcSample = `[
  {"Active": "1", "DeviationFromTargetPct": 0.9658711552619934, "EquipmentId": "102557306", "EquipmentName": "Mindray Cl2000Bs800",
   "IsRemoved": "0", "LevelRank": "2", "MeasureDate": "2026-12-03T16:14:41.443Z", "MeasuredValue": 4.361725807189941,
   "PointIndex": "80", "QCMethod": "2", "QCPointId": "284092888", "QCTestSeriesId": "272991864",
   "QCTestSeriesName": "QCP multi", "SeriesEnd": "2026-12-03T16:14:41.443Z", "SeriesStart": "2026-09-16T13:44:21.313Z",
   "TargetCV": 4.3981475830078125, "TargetMean": 4.320000171661377, "TargetSD": 0.1899999976158142,
   "TestCode": "31-01", "TestId": "42397", "TestMnemonics": "", "TestName": "Холестерин общий", "ZScore": 0.2196086049079895},
  {"Active": 0, "EquipmentId": 67097919, "IsRemoved": "1", "LevelRank": 1, "MeasureDate": "2026-12-03T14:15:49.517Z",
   "MeasuredValue": 2.65, "QCPointId": 284068168, "TestCode": "31-01"},
  {"EquipmentId": 67097919, "IsRemoved": "0", "LevelRank": 1, "MeasureDate": "2026-12-03T15:00:00.000Z",
   "MeasuredValue": 2.70, "QCPointId": 284068169, "TestCode": "31-01"},
  {"QCPointId": "1", "MeasureDate": "", "MeasuredValue": 1}
]`

func TestParseQCData(t *testing.T) {
        pts, skipped, err := ParseQCData([]byte(qcSample))
        if err != nil {
                t.Fatal(err)
        }
        if len(pts) != 3 || skipped != 1 {
                t.Fatalf("ожидалось 3 точки и 1 пропуск, получено %d/%d", len(pts), skipped)
        }
        p := pts[0]
        if p.PointID != 284092888 || p.SeriesID != 272991864 || p.EquipmentID != 102557306 || p.LevelRank != 2 ||
                p.PointIndex != 80 || p.TestID != 42397 || p.Removed || p.QCMethod != "2" {
                t.Fatalf("неверный разбор: %+v", p)
        }
        if p.SeriesActive == nil || !*p.SeriesActive {
                t.Fatalf("ожидалось SeriesActive=true, получено %v", p.SeriesActive)
        }
        if p.MeasureDate.Format(time.RFC3339) != "2026-12-03T16:14:41Z" || p.SeriesStart == nil || p.TargetSD == nil {
                t.Fatalf("неверные даты/цели: %+v", p)
        }
        if math.Abs(p.Value-4.3617) > 1e-3 || math.Abs(*p.ZScore-0.2196) > 1e-3 {
                t.Fatalf("неверные числа: %v %v", p.Value, *p.ZScore)
        }
        if !pts[1].Removed || pts[1].EquipmentID != 67097919 || pts[1].LevelRank != 1 || pts[1].TargetMean != nil {
                t.Fatalf("числовые ID/IsRemoved: %+v", pts[1])
        }
        if pts[1].SeriesActive == nil || *pts[1].SeriesActive {
                t.Fatalf("ожидалось SeriesActive=false для Active=0, получено %v", pts[1].SeriesActive)
        }
        if pts[2].SeriesActive != nil {
                t.Fatalf("ожидалось SeriesActive=nil при отсутствии поля, получено %v", pts[2].SeriesActive)
        }
        // Обёртка KVAPI.
        w, _, err := ParseQCData([]byte(`{"result_type":"raw_json","data":` + qcSample + `}`))
        if err != nil || len(w) != 3 {
                t.Fatalf("обёртка: %v %d", err, len(w))
        }
}

func TestFetchQCRequest(t *testing.T) {
        var got string
        srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
                got = r.URL.RawQuery
                if r.Header.Get("Authorization") != "Bearer k" {
                        w.WriteHeader(401)
                        return
                }
                _, _ = w.Write([]byte(`{"result_type":"raw_json","data":[]}`))
        }))
        defer srv.Close()
        c := New(srv.URL+"/api/v1/query", "k", "", time.Second)
        from := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
        pts, err := c.FetchQC(context.Background(), "", "31-01", from, from.AddDate(0, 0, 2))
        if err != nil || len(pts) != 0 {
                t.Fatalf("FetchQC: %v %d", err, len(pts))
        }
        want := "DateFrom=01.12.2026&DateTo=03.12.2026&TestCode=31-01&method=get_lis_qc_data"
        if got != want {
                t.Fatalf("запрос %q, ожидался %q", got, want)
        }
        if _, err := c.FetchQC(context.Background(), "", " ", from, from); err == nil {
                t.Fatal("без TestCode должна быть ошибка")
        }
}
