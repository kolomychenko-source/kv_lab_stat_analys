package monitoring

import (
	"testing"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
)

func lqp(eq int64, lvl int, day string, series int64, name string) QCPoint {
	return QCPoint{QCPoint: lis.QCPoint{EquipmentID: eq, EquipmentName: "EQ", LevelRank: lvl, SeriesID: series,
		SeriesName: name}, MeasureDay: day}
}

func qe(eq int64, lvl int, day, status string, viol ...string) QCPointEval {
	return QCPointEval{QCPoint: lqp(eq, lvl, day, 1, "L1"), Status: status, Violations: viol}
}

func TestQCDaysPerEquipment(t *testing.T) {
	removed := qe(1, 1, "2026-12-01", QCStatusRemoved)
	removed.Removed = true
	days := QCDays([]QCPointEval{
		qe(1, 1, "2026-12-01", QCStatusOK),
		qe(1, 2, "2026-12-01", QCStatusWarning, "1-2s"),
		qe(1, 1, "2026-12-01", QCStatusReject, "1-3s"),
		removed,
		qe(2, 1, "2026-12-01", QCStatusOK), // другой прибор — отдельный итог
	})
	if len(days) != 2 {
		t.Fatalf("ожидалось 2 итога (по прибору), получено %d", len(days))
	}
	d := days[0]
	if d.EquipmentID != 1 || d.Status != QCStatusReject || d.N != 3 {
		t.Fatalf("прибор 1: %+v", d)
	}
	if len(d.Rules) != 2 || len(d.Levels) != 2 || d.Levels[0] != 1 || d.Levels[1] != 2 {
		t.Fatalf("правила/уровни: %+v", d)
	}
	if days[1].Status != QCStatusOK || days[1].N != 1 {
		t.Fatalf("прибор 2: %+v", days[1])
	}
}

func TestQCLotChanges(t *testing.T) {
	ch := QCLotChanges([]QCPoint{
		lqp(1, 1, "2026-11-01", 10, "A"),
		lqp(1, 2, "2026-11-01", 20, "B"),
		lqp(2, 1, "2026-11-01", 30, "C"),
		lqp(1, 1, "2026-11-05", 10, "A"),
		lqp(1, 1, "2026-11-06", 11, "A2"), // смена на приборе 1 уровень 1
		lqp(2, 1, "2026-11-06", 30, "C"),
		lqp(1, 1, "2026-11-07", 11, "A2"),
	})
	if len(ch) != 1 {
		t.Fatalf("ожидалась 1 смена серии, получено %d: %+v", len(ch), ch)
	}
	c := ch[0]
	if c.EquipmentID != 1 || c.LevelRank != 1 || c.Day != "2026-11-06" || c.SeriesName != "A2" || c.PrevSeriesName != "A" {
		t.Fatalf("смена серии: %+v", c)
	}
}

func linkOf(days ...QCDay) *QCLink {
	l := &QCLink{Days: days, byDay: map[qcDayKey]QCDay{}}
	for _, d := range days {
		l.byDay[qcDayKey{d.EquipmentID, d.Day}] = d
	}
	return l
}

func TestApplyQCToAlerts(t *testing.T) {
	eq1, eq2 := int64(1), int64(2)
	alerts := []Alert{
		{ID: 1, ConfigID: 5, StatDate: "2026-12-01", Severity: SeverityWarning, EquipmentID: &eq1},
		{ID: 2, ConfigID: 5, StatDate: "2026-12-01", Severity: SeverityInfo, EquipmentID: &eq1},
		{ID: 3, ConfigID: 5, StatDate: "2026-12-01", Severity: SeverityWarning, EquipmentID: &eq2},
		{ID: 4, ConfigID: 5, StatDate: "2026-12-01", Severity: SeverityWarning}, // сводная строка
		{ID: 5, ConfigID: 5, StatDate: "2026-12-02", Severity: SeverityWarning, EquipmentID: &eq1},
	}
	l := linkOf(
		QCDay{EquipmentID: 1, Day: "2026-12-01", Status: QCStatusReject, Rules: []string{"1-3s"}},
		QCDay{EquipmentID: 2, Day: "2026-12-01", Status: QCStatusWarning, Rules: []string{"1-2s"}},
		QCDay{EquipmentID: 1, Day: "2026-12-02", Status: QCStatusOK, Rules: []string{}},
	)
	ApplyQCToAlerts(alerts, func(int) *QCLink { return l })
	if a := alerts[0]; a.Severity != SeverityCritical || a.SeverityBase != SeverityWarning || a.QCStatus == nil || *a.QCStatus != QCStatusReject {
		t.Fatalf("тревога 1 должна быть повышена: %+v", a)
	}
	if a := alerts[1]; a.Severity != SeverityInfo || a.SeverityBase != "" || a.QCStatus == nil {
		t.Fatalf("info не повышается, но статус КК ставится: %+v", a)
	}
	if a := alerts[2]; a.Severity != SeverityWarning || a.QCStatus == nil || *a.QCStatus != QCStatusWarning {
		t.Fatalf("предупреждение КК не повышает уровень: %+v", a)
	}
	if a := alerts[3]; a.QCStatus != nil || a.Severity != SeverityWarning {
		t.Fatalf("сводная строка не сопоставляется: %+v", a)
	}
	if a := alerts[4]; a.QCStatus != nil {
		t.Fatalf("день без нарушений КК: %+v", a)
	}
	// nil-связь безопасна
	ApplyQCToAlerts([]Alert{{EquipmentID: &eq1, Severity: SeverityWarning}}, func(int) *QCLink { return nil })
	SortAlerts(alerts)
	if alerts[0].ID != 1 {
		t.Fatalf("повышенная тревога должна быть первой, получено id=%d", alerts[0].ID)
	}
}

func TestQCEvents(t *testing.T) {
	l := linkOf(
		QCDay{EquipmentID: 1, Day: "2026-12-02", Status: QCStatusReject, Rules: []string{"2-2s"}, Levels: []int{1, 2}},
		QCDay{EquipmentID: 2, Day: "2026-12-02", Status: QCStatusWarning},
		QCDay{EquipmentID: 2, Day: "2026-12-03", Status: QCStatusReject},
	)
	l.LotChanges = []QCLotChange{{EquipmentID: 1, Day: "2026-12-01", LevelRank: 2, SeriesName: " B2 ", PrevSeriesName: "B"}}
	ev := QCEvents(l, "64-01", nil)
	if len(ev) != 3 {
		t.Fatalf("ожидалось 3 события, получено %d", len(ev))
	}
	if ev[0].EventType != EventQCLotChange || *ev[0].Lot != "B2" || *ev[0].QCPrevLot != "B" || ev[0].ID != -1 {
		t.Fatalf("смена серии: %+v", ev[0])
	}
	for _, e := range ev {
		if e.ID >= 0 || e.Source != EventSourceQC {
			t.Fatalf("синтетическое событие: %+v", e)
		}
	}
	eq := int64(2)
	ev = QCEvents(l, "64-01", &eq)
	if len(ev) != 1 || ev[0].EventDate != "2026-12-03" || ev[0].EventType != EventQCViolation {
		t.Fatalf("фильтр по прибору: %+v", ev)
	}
	same := linkOf()
	same.LotChanges = []QCLotChange{{EquipmentID: 1, Day: "2026-12-01", LevelRank: 1, SeriesID: 11, SeriesName: "A", PrevSeriesID: 10, PrevSeriesName: "A"}}
	same.LotChanges = append(same.LotChanges, QCLotChange{EquipmentID: 1, Day: "2026-12-01", LevelRank: 2, SeriesID: 21, SeriesName: "B", PrevSeriesID: 20, PrevSeriesName: "B0"})
	e := QCEvents(same, "x", nil)
	if len(e) != 1 || *e[0].Lot != "A #11; B" || *e[0].QCPrevLot != "A #10; B0" || len(e[0].QCLevels) != 2 {
		t.Fatalf("одноимённые серии / объединение уровней: %+v", e)
	}
	if len(QCEvents(nil, "x", nil)) != 0 {
		t.Fatal("nil-связь")
	}
	m := MergeEvents([]Event{{ID: 7, EventDate: "2026-12-02"}}, QCEvents(l, "64-01", nil))
	if len(m) != 4 || m[0].EventDate != "2026-12-01" {
		t.Fatalf("объединение: %+v", m)
	}
}

func TestShiftDay(t *testing.T) {
	if shiftDay("2026-03-01", -1) != "2026-02-28" || shiftDay("bad", 3) != "bad" {
		t.Fatal("shiftDay")
	}
}
