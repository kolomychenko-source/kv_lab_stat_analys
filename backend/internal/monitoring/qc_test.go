package monitoring

import (
        "math"
        "testing"

        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
)

func qp(eq int64, lvl int, v float64, removed bool, day string) QCPoint {
        m, sd := 4.0, 0.2
        return QCPoint{QCPoint: lis.QCPoint{EquipmentID: eq, EquipmentName: "П" + string(rune('0'+eq)), LevelRank: lvl, Value: v,
                TargetMean: &m, TargetSD: &sd, Removed: removed, SeriesID: 7}, MeasureDay: day}
}

func TestSummarizeQCExcludesRemoved(t *testing.T) {
        rows := SummarizeQC([]QCPoint{
                qp(1, 1, 4.2, false, "2026-12-01"),
                qp(1, 1, 4.4, false, "2026-12-02"),
                qp(1, 1, 9.0, true, "2026-12-03"), // исключена оператором — только в счётчике
                qp(1, 2, 3.8, false, "2026-12-01"),
                qp(2, 1, 4.0, false, "2026-12-01"),
        })
        if len(rows) != 3 {
                t.Fatalf("ожидалось 3 строки, получено %d", len(rows))
        }
        r := rows[0]
        if r.EquipmentID != 1 || r.LevelRank != 1 || r.N != 2 || r.RemovedN != 1 {
                t.Fatalf("строка 1: %+v", r)
        }
        if math.Abs(*r.Mean-4.3) > 1e-9 || math.Abs(*r.BiasPct-7.5) > 1e-9 || math.Abs(*r.MeanZ-1.5) > 1e-9 {
                t.Fatalf("mean/bias/z: %v %v %v", *r.Mean, *r.BiasPct, *r.MeanZ)
        }
        if *r.LastMeasure != "2026-12-02" || len(r.SeriesIDs) != 1 || r.SD == nil {
                t.Fatalf("last/series/sd: %+v", r)
        }
        if rows[1].LevelRank != 2 || rows[1].SD != nil || rows[2].EquipmentID != 2 {
                t.Fatalf("сортировка/SD при N=1: %+v %+v", rows[1], rows[2])
        }
}

func TestCheckQCMethodNoPanic(t *testing.T) {
        checkQCMethod("31-01", []lis.QCPoint{{EquipmentID: 1, LevelRank: 1, QCMethod: "2"}, {EquipmentID: 1, LevelRank: 2, QCMethod: "x"}})
}

func TestFilterQCPointsByCodes(t *testing.T) {
        pts := []lis.QCPoint{
                {PointID: 1, TestCode: "10-D"},
                {PointID: 2, TestCode: "glu_qc"},
                {PointID: 3, TestCode: "OTHER"},
                {PointID: 4, TestCode: ""},
                {PointID: 5, TestCode: "10-d"},
        }
        filtered, byCode := filterQCPointsByCodes(pts, []string{"10-D", "GLU_QC"})
        if len(filtered) != 3 {
                t.Fatalf("ожидалось 3 точки, получено %d", len(filtered))
        }
        if len(byCode["10-D"]) != 1 || len(byCode["glu_qc"]) != 1 || len(byCode["10-d"]) != 1 {
                t.Fatalf("неожиданная группировка: %+v", byCode)
        }
}
