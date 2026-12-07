package main

import (
        "math"
        "math/rand"
        "strconv"
        "strings"
        "time"
)

// qcPoint — точка контроля качества в формате KVAPI get_lis_qc_data
// (ID, уровни и признаки приходят строками, числа — float32).
type qcPoint struct {
        Active                 string  `json:"Active"`
        DeviationFromTargetPct float64 `json:"DeviationFromTargetPct"`
        EquipmentID            string  `json:"EquipmentId"`
        EquipmentName          string  `json:"EquipmentName"`
        IsRemoved              string  `json:"IsRemoved"`
        LevelRank              string  `json:"LevelRank"`
        MeasureDate            string  `json:"MeasureDate"`
        MeasuredValue          float64 `json:"MeasuredValue"`
        PointIndex             string  `json:"PointIndex"`
        QCMethod               string  `json:"QCMethod"`
        QCPointID              string  `json:"QCPointId"`
        QCTestSeriesID         string  `json:"QCTestSeriesId"`
        QCTestSeriesName       string  `json:"QCTestSeriesName"`
        SeriesEnd              string  `json:"SeriesEnd"`
        SeriesStart            string  `json:"SeriesStart"`
        TargetCV               float64 `json:"TargetCV"`
        TargetMean             float64 `json:"TargetMean"`
        TargetSD               float64 `json:"TargetSD"`
        TestCode               string  `json:"TestCode"`
        TestID                 string  `json:"TestId"`
        TestMnemonics          string  `json:"TestMnemonics"`
        TestName               string  `json:"TestName"`
        ZScore                 float64 `json:"ZScore"`
}

// qcLotDays — длительность серии (лота) контрольного материала в mock-ЛИС.
const qcLotDays = 28

// parseQCDate принимает дату без времени в формате dd.MM.yyyy (как у остальных методов KVAPI) или yyyy-MM-dd.
func parseQCDate(s string) (time.Time, bool) {
        s = strings.TrimSpace(s)
        for _, f := range []string{dateFmt, "2006-01-02"} {
                if t, err := time.Parse(f, s); err == nil {
                        return t, true
                }
        }
        return time.Time{}, false
}

func f32(v float64) float64 { return float64(float32(v)) }

// qcTargets — целевые значения уровней контроля теста: уровень 1 — в норме, уровень 2 — выше нормы; CV 4 %.
func qcTargets(t *testDef) [2][2]float64 {
        mid := (t.Male.low + t.Male.high) / 2
        if t.Male.low == 0 {
                mid = t.Male.high * 0.6
        }
        l1, l2 := round(mid, t.Decimals+1), round(mid*1.7, t.Decimals+1)
        return [2][2]float64{{l1, round(l1*0.04, t.Decimals+2)}, {l2, round(l2*0.04, t.Decimals+2)}}
}

// buildQC — точки контроля теста за период: каждый прибор, 2 уровня, 1–2 постановки в день.
// Сдвиг значений прибора и «плохих» недель — как у результатов пациентов (чтобы контроль и PBRTQC сходились);
// ~3 % точек исключены оператором; каждые qcLotDays дней — новая серия контрольного материала.
func buildQC(t *testDef, from, to time.Time, eqParam string) []qcPoint {
        out := []qcPoint{}
        if t == nil {
                return out
        }
        tg := qcTargets(t)
        epoch := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
        toDayN := int(to.Sub(epoch).Hours() / 24)
        curLot := toDayN / qcLotDays
        if toDayN < 0 {
                curLot = -1
        }
        for _, e := range equipment {
                if eqParam != "" && strconv.FormatInt(e.ID, 10) != eqParam {
                        continue
                }
                for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
                        dayN := int(d.Sub(epoch).Hours() / 24)
                        lot := dayN / qcLotDays
                        if dayN < 0 {
                                lot = -1
                        }
                        active := "0"
                        if lot == curLot {
                                active = "1"
                        }
                        sStart := epoch.AddDate(0, 0, lot*qcLotDays).Add(8 * time.Hour)
                        sEnd := sStart.AddDate(0, 0, qcLotDays).Add(-time.Hour)
                        seriesID := 270000000 + (t.ID%100)*100000 + int64(lot)*1000 + e.ID%1000 // уникальна по тесту, лоту и прибору
                        r := rand.New(rand.NewSource(seed("qc", t.Code, strconv.FormatInt(e.ID, 10), d.Format("2006-01-02"))))
                        runs := 1 + r.Intn(2)
                        for run := 0; run < runs; run++ {
                                at := d.Add(time.Duration(8+run*6)*time.Hour + time.Duration(r.Intn(3600))*time.Second)
                                for lvl := 0; lvl < 2; lvl++ {
                                        mean, sd := tg[lvl][0], tg[lvl][1]
                                        v := mean * (1 + e.Bias)
                                        if shiftedWeek(d) {
                                                v *= 1 + t.Shift/2
                                        }
                                        v += r.NormFloat64() * sd
                                        v = math.Max(v, 0)
                                        removed := "0"
                                        if r.Intn(100) < 3 {
                                                removed = "1"
                                        }
                                        idx := (dayN-lot*qcLotDays)*2 + run + 1
                                        pid := seriesID*1000 + int64(idx)*10 + int64(lvl+1) // idx < 100 при qcLotDays = 28
                                        ts := at.Add(time.Duration(lvl*90) * time.Second)
                                        out = append(out, qcPoint{
                                                Active:                 active,
                                                DeviationFromTargetPct: f32((v - mean) / mean * 100),
                                                EquipmentID:            strconv.FormatInt(e.ID, 10), EquipmentName: e.Name,
                                                IsRemoved: removed, LevelRank: strconv.Itoa(lvl + 1),
                                                MeasureDate: ts.Format("2006-01-02T15:04:05.000Z"), MeasuredValue: f32(v),
                                                PointIndex: strconv.Itoa(idx), QCMethod: "2", QCPointID: strconv.FormatInt(pid, 10),
                                                QCTestSeriesID: strconv.FormatInt(seriesID, 10), QCTestSeriesName: "QCP multi",
                                                SeriesStart: sStart.Format("2006-01-02T15:04:05.000Z"), SeriesEnd: sEnd.Format("2006-01-02T15:04:05.000Z"),
                                                TargetCV: f32(sd / mean * 100), TargetMean: f32(mean), TargetSD: f32(sd),
                                                TestCode: t.Code, TestID: strconv.FormatInt(t.ID, 10), TestName: t.Name,
                                                ZScore: f32((v - mean) / sd),
                                        })
                                }
                        }
                }
        }
        return out
}
