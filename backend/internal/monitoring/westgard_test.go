package monitoring

import (
	"fmt"
	"testing"
	"time"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
)

// wp — точка с целью 100 ± 10: z = (v − 100) / 10.
func wp(id int64, eq int64, lvl int, series int64, day int, z float64) QCPoint {
	m, sd := 100.0, 10.0
	t := time.Date(2026, 11, 1, 8+lvl, 0, 0, 0, time.UTC).AddDate(0, 0, day)
	return QCPoint{QCPoint: lis.QCPoint{PointID: id, EquipmentID: eq, LevelRank: lvl, SeriesID: series, Value: m + z*sd,
		TargetMean: &m, TargetSD: &sd, MeasureDate: t}, MeasureDay: t.Format("2006-01-02")}
}

func allRules() []WestgardRule {
	r := DefaultWestgardRules()
	for i := range r {
		r[i].Enabled = true
	}
	return r
}

func hasRule(e QCPointEval, code string) bool { return containsStr(e.Violations, code) }

func TestWestgardSingle(t *testing.T) {
	ev := EvaluateWestgard([]QCPoint{wp(1, 1, 1, 1, 0, 0.5), wp(2, 1, 1, 1, 1, 2.5), wp(3, 1, 1, 1, 2, -3.2)}, DefaultWestgardRules())
	if ev[0].Status != QCStatusOK || len(ev[0].Violations) != 0 {
		t.Fatalf("точка 1: %+v", ev[0])
	}
	if !hasRule(ev[1], "1-2s") || ev[1].Status != QCStatusWarning {
		t.Fatalf("1-2s: %+v", ev[1])
	}
	if !hasRule(ev[2], "1-3s") || hasRule(ev[2], "1-2s") || ev[2].Status != QCStatusReject {
		t.Fatalf("1-3s: %+v", ev[2])
	}
}

func TestWestgard22sWithinAndAcrossLevels(t *testing.T) {
	// внутри уровня: две постановки подряд > +2SD
	ev := EvaluateWestgard([]QCPoint{wp(1, 1, 1, 1, 0, 2.2), wp(2, 1, 1, 1, 1, 2.4)}, DefaultWestgardRules())
	if hasRule(ev[0], "2-2s") || !hasRule(ev[1], "2-2s") || ev[1].Status != QCStatusReject {
		t.Fatalf("2-2s внутри уровня: %+v", ev)
	}
	// оба уровня в одной постановке за −2SD
	ev = EvaluateWestgard([]QCPoint{wp(1, 1, 1, 1, 0, -2.1), wp(2, 1, 2, 2, 0, -2.3)}, DefaultWestgardRules())
	if !hasRule(ev[0], "2-2s") || !hasRule(ev[1], "2-2s") {
		t.Fatalf("2-2s по уровням: %+v", ev)
	}
	// разные приборы не смешиваются
	ev = EvaluateWestgard([]QCPoint{wp(1, 1, 1, 1, 0, 2.2), wp(2, 2, 1, 1, 1, 2.4)}, DefaultWestgardRules())
	if hasRule(ev[1], "2-2s") {
		t.Fatalf("приборы смешаны: %+v", ev)
	}
}

func TestWestgardR4s(t *testing.T) {
	ev := EvaluateWestgard([]QCPoint{wp(1, 1, 1, 1, 0, 2.1), wp(2, 1, 2, 2, 0, -2.2)}, DefaultWestgardRules())
	if !hasRule(ev[0], "R-4s") || !hasRule(ev[1], "R-4s") {
		t.Fatalf("R-4s: %+v", ev)
	}
	// разные дни — не постановка
	ev = EvaluateWestgard([]QCPoint{wp(1, 1, 1, 1, 0, 2.1), wp(2, 1, 2, 2, 1, -2.2)}, DefaultWestgardRules())
	if hasRule(ev[1], "R-4s") {
		t.Fatalf("R-4s через дни: %+v", ev)
	}
}

func TestWestgard41sAcrossLevelsAndSeriesReset(t *testing.T) {
	// 2 уровня × 2 дня, все > +1SD → 4-1s на четвёртой точке (по всем уровням)
	pts := []QCPoint{wp(1, 1, 1, 1, 0, 1.3), wp(2, 1, 2, 2, 0, 1.4), wp(3, 1, 1, 1, 1, 1.2), wp(4, 1, 2, 2, 1, 1.5)}
	ev := EvaluateWestgard(pts, DefaultWestgardRules())
	if !hasRule(ev[3], "4-1s") || hasRule(ev[2], "4-1s") || ev[3].Status != QCStatusWarning {
		t.Fatalf("4-1s: %+v", ev)
	}
	// смена серии уровня 1 на третьей точке сбрасывает последовательность
	pts[2] = wp(3, 1, 1, 9, 1, 1.2)
	ev = EvaluateWestgard(pts, DefaultWestgardRules())
	if hasRule(ev[3], "4-1s") {
		t.Fatalf("4-1s без сброса при смене серии: %+v", ev)
	}
}

func TestWestgard10xAnd7T(t *testing.T) {
	var pts []QCPoint
	for i := 0; i < 10; i++ {
		pts = append(pts, wp(int64(i+1), 1, 1, 1, i, 0.1+0.05*float64(i)))
	}
	ev := EvaluateWestgard(pts, allRules())
	if !hasRule(ev[9], "10x") || hasRule(ev[8], "10x") || !hasRule(ev[7], "8x") || hasRule(ev[6], "8x") {
		t.Fatalf("10x/8x: %v %v %v", ev[9].Violations, ev[8].Violations, ev[7].Violations)
	}
	if !hasRule(ev[6], "7T") || hasRule(ev[5], "7T") {
		t.Fatalf("7T: %v %v", ev[6].Violations, ev[5].Violations)
	}
	// по умолчанию 8x и 7T выключены
	ev = EvaluateWestgard(pts, DefaultWestgardRules())
	if hasRule(ev[9], "8x") || hasRule(ev[9], "7T") || !hasRule(ev[9], "10x") {
		t.Fatalf("выключенные правила: %v", ev[9].Violations)
	}
}

func TestWestgardRemovedSkipped(t *testing.T) {
	p := wp(2, 1, 1, 1, 1, 5)
	p.Removed = true
	ev := EvaluateWestgard([]QCPoint{wp(1, 1, 1, 1, 0, 2.2), p, wp(3, 1, 1, 1, 2, 2.3)}, DefaultWestgardRules())
	if ev[1].Status != QCStatusRemoved || len(ev[1].Violations) != 0 || ev[1].Z != nil {
		t.Fatalf("исключённая: %+v", ev[1])
	}
	// исключённая точка пропускается — 2-2s между 1 и 3
	if !hasRule(ev[2], "2-2s") {
		t.Fatalf("2-2s через исключённую: %+v", ev[2])
	}
}

func TestWestgardDisabledAndLevel(t *testing.T) {
	r := DefaultWestgardRules()
	r[0].Level = QCLevelReject // 1-2s → отклонение
	r[1].Enabled = false       // 1-3s выключено
	ev := EvaluateWestgard([]QCPoint{wp(1, 1, 1, 1, 0, 2.5), wp(2, 1, 1, 1, 5, 0), wp(3, 1, 1, 1, 9, 3.5)}, r)
	if ev[0].Status != QCStatusReject {
		t.Fatalf("уровень 1-2s: %+v", ev[0])
	}
	if ev[2].Status != QCStatusOK || len(ev[2].Violations) != 0 {
		t.Fatalf("1-3s выключено (и 1-2s не считается за > 3SD): %+v", ev[2])
	}
}

func TestParseAndNormalizeRules(t *testing.T) {
	if r := ParseWestgardRules(""); len(r) != 10 || !r[0].Enabled {
		t.Fatalf("по умолчанию: %+v", r)
	}
	r := ParseWestgardRules(`[{"code":"8x","enabled":true,"level":"reject"},{"code":"zzz","enabled":true,"level":"warning"}]`)
	if len(r) != 10 || !r[6].Enabled || r[6].Level != QCLevelReject {
		t.Fatalf("разбор: %+v", r)
	}
	if ParseWestgardRules("{bad")[1].Code != "1-3s" {
		t.Fatal("повреждённое значение")
	}
	if _, err := NormalizeWestgardRules([]WestgardRule{{Code: "x", Level: QCLevelWarning}}); err == nil || err.Error() != "bad_qc_rule" {
		t.Fatalf("неизвестное правило: %v", err)
	}
	if _, err := NormalizeWestgardRules([]WestgardRule{{Code: "1-2s", Level: "x"}}); err == nil || err.Error() != "bad_qc_rule_level" {
		t.Fatalf("неверный уровень: %v", err)
	}
}

func TestSummarizeQCEval(t *testing.T) {
	ev := EvaluateWestgard([]QCPoint{wp(1, 1, 1, 1, 0, 2.5), wp(2, 1, 1, 1, 1, 0), wp(3, 1, 2, 2, 0, 0.3), wp(4, 1, 1, 1, 2, 3.4)}, DefaultWestgardRules())
	rows := SummarizeQCEval(ev)
	if len(rows) != 2 {
		t.Fatalf("строк: %d", len(rows))
	}
	r := rows[0]
	if r.Status != QCStatusReject || r.Violations["1-2s"] != 1 || r.Violations["1-3s"] != 1 || r.LastViolation == nil ||
		*r.LastViolation != "2026-11-03" || fmt.Sprint(r.LastRules) != "[1-3s]" {
		t.Fatalf("строка 1: %+v", r.QCViolationInfo)
	}
	if rows[1].Status != QCStatusOK || len(rows[1].Violations) != 0 {
		t.Fatalf("строка 2: %+v", rows[1].QCViolationInfo)
	}
}

// Разные контрольные материалы (seriesName) на одном приборе не смешиваются в правилах по уровням и постановке.
func TestWestgardMaterialsNotMixed(t *testing.T) {
	a, b := wp(1, 1, 1, 10, 0, 2.1), wp(2, 1, 1, 20, 0, -2.2)
	a.SeriesName, b.SeriesName = "QCP multi", "Контроль ХП"
	b.LevelRank = 2
	ev := EvaluateWestgard([]QCPoint{a, b}, allRules())
	if hasRule(ev[0], "R-4s") || hasRule(ev[1], "R-4s") {
		t.Fatalf("R-4s между материалами: %+v", ev)
	}
	// один материал, два уровня (разные seriesId, общее название) — R-4s срабатывает
	b.SeriesName = "QCP multi"
	ev = EvaluateWestgard([]QCPoint{a, b}, allRules())
	if !hasRule(ev[0], "R-4s") || !hasRule(ev[1], "R-4s") {
		t.Fatalf("R-4s внутри материала: %+v", ev)
	}
	// внутри уровня: разные seriesId одного уровня не образуют 2-2s
	c, d := wp(3, 1, 1, 10, 0, 2.2), wp(4, 1, 1, 11, 1, 2.4)
	c.SeriesName, d.SeriesName = "M", "M"
	ev = EvaluateWestgard([]QCPoint{c, d}, allRules())
	if hasRule(ev[1], "2-2s") {
		t.Fatalf("2-2s через серии: %+v", ev)
	}
}
