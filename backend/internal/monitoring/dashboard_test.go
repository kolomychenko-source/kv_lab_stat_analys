package monitoring

import (
	"fmt"
	"testing"
	"time"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
)

var t0 = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)

func evp(eq int64, at time.Time, level int, status string, viol ...string) QCPointEval {
	return QCPointEval{QCPoint: QCPoint{QCPoint: lis.QCPoint{EquipmentID: eq, MeasureDate: at, LevelRank: level, TestCode: "GLU"}},
		Status: status, Violations: viol}
}

func TestQCRuns(t *testing.T) {
	ev := []QCPointEval{
		evp(1, t0, 1, QCStatusOK),
		evp(1, t0.Add(10*time.Minute), 2, QCStatusReject, "1-3s"),
		evp(1, t0.Add(5*time.Hour), 1, QCStatusOK),
		evp(2, t0, 1, QCStatusWarning, "1-2s"),
		{QCPoint: QCPoint{QCPoint: lis.QCPoint{EquipmentID: 2, MeasureDate: t0.Add(time.Hour), Removed: true}}, Status: QCStatusRemoved},
	}
	runs := QCRuns(ev, QCRunWindow)
	if len(runs) != 3 {
		t.Fatalf("runs=%d", len(runs))
	}
	if runs[0].Status != QCStatusReject || runs[0].N != 2 || fmt.Sprint(runs[0].Levels) != "[2]" || runs[0].At != t0.Add(10*time.Minute) {
		t.Fatalf("run0=%+v", runs[0])
	}
	if runs[1].Status != QCStatusOK || runs[2].EquipmentID != 2 || runs[2].Status != QCStatusWarning || runs[2].N != 1 {
		t.Fatalf("runs=%+v", runs)
	}
}

func TestResultReason(t *testing.T) {
	gap := 24 * time.Hour
	runs := []QCRun{{At: t0, Status: QCStatusOK}, {At: t0.Add(30 * time.Hour), Status: QCStatusReject}, {At: t0.Add(32 * time.Hour), Status: QCStatusOK}}
	lots := []time.Time{t0.Add(40 * time.Hour)}
	cases := []struct {
		at   time.Duration
		want string
	}{
		{-time.Hour, ReasonNoQCGap},        // до первого контроля
		{2 * time.Hour, ""},                // в пределах 24 ч
		{25 * time.Hour, ReasonNoQCGap},    // разрыв > 24 ч
		{31 * time.Hour, ReasonQCRejected}, // после отбраковки, до повторного успешного
		{33 * time.Hour, ""},               // после корректирующего успешного контроля
		{41 * time.Hour, ReasonLotNoQC},    // смена лота без контроля
	}
	for _, c := range cases {
		if got := ResultReason(t0.Add(c.at), runs, lots, gap); got != c.want {
			t.Errorf("at %v: %q, want %q", c.at, got, c.want)
		}
	}
}

func TestTrafficLight(t *testing.T) {
	gap := 24 * time.Hour
	now := t0.Add(5 * time.Hour)
	if l, _ := TrafficLight(now, nil, nil, gap, false); l != LightGrey {
		t.Fatal(l)
	}
	if l, r := TrafficLight(now, nil, nil, gap, true); l != LightYellow || r[0] != ReasonOverdue {
		t.Fatal(l, r)
	}
	ok := []QCRun{{At: t0, Status: QCStatusOK}}
	if l, _ := TrafficLight(now, ok, nil, gap, true); l != LightGreen {
		t.Fatal(l)
	}
	if l, r := TrafficLight(t0.Add(25*time.Hour), ok, nil, gap, true); l != LightYellow || r[0] != ReasonOverdue {
		t.Fatal(l, r)
	}
	if l, r := TrafficLight(now, ok, []time.Time{t0.Add(time.Hour)}, gap, true); l != LightYellow || r[0] != ReasonLotNoQC {
		t.Fatal(l, r)
	}
	if l, _ := TrafficLight(now, []QCRun{{At: t0, Status: QCStatusWarning}}, nil, gap, true); l != LightYellow {
		t.Fatal(l)
	}
	if l, _ := TrafficLight(now, []QCRun{{At: t0, Status: QCStatusReject}}, nil, gap, true); l != LightRed {
		t.Fatal(l)
	}
}

func TestLotTimes(t *testing.T) {
	ch := []LotChange{{EquipmentID: 1, TestCode: "glu", OpenedAt: t0.Add(2 * time.Hour)}, {EquipmentID: 1, OpenedAt: t0},
		{EquipmentID: 2, OpenedAt: t0}, {EquipmentID: 1, TestCode: "ALT", OpenedAt: t0}}
	got := lotTimes(ch, 1, []string{"GLU", "GLU_P"})
	if len(got) != 2 || !got[0].Equal(t0) {
		t.Fatal(got)
	}
}

func TestParseDoneAt(t *testing.T) {
	loc := time.FixedZone("MSK", 3*3600)
	for in, want := range map[string]string{
		"2026-12-01T10:15:00":       "2026-12-01T07:15:00Z",
		"2026-12-01 10:15:00":       "2026-12-01T07:15:00Z",
		"2026-12-01T10:15:00+05:00": "2026-12-01T05:15:00Z",
		"01.12.2026 10:15":          "2026-12-01T07:15:00Z",
	} {
		got := ParseDoneAt(in, loc)
		if got == nil || got.Format(time.RFC3339) != want {
			t.Errorf("%s → %v, want %s", in, got, want)
		}
	}
	if ParseDoneAt("", loc) != nil || ParseDoneAt("мусор", loc) != nil {
		t.Error("ожидался nil")
	}
}

func TestNormalizeQCAliases(t *testing.T) {
	got, err := NormalizeQCAliases("GLU", []string{" glu_p ", "GLU_P", "glu", ""})
	if err != nil || fmt.Sprint(got) != "[glu_p]" {
		t.Fatal(got, err)
	}
	many := make([]string, MaxQCAliases+1)
	for i := range many {
		many[i] = fmt.Sprintf("T%d", i)
	}
	if _, err := NormalizeQCAliases("GLU", many); err == nil {
		t.Fatal("ожидалась ошибка too_many_aliases")
	}
}

func TestFilterUnconfirmed(t *testing.T) {
	base := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	items := []UnconfirmedItem{
		{DoneAt: base, TestCode: "GLU", EquipmentID: 1, Reason: ReasonNoQCGap},
		{DoneAt: base.Add(time.Hour), TestCode: "GLU", EquipmentID: 2, Reason: ReasonQCRejected},
		{DoneAt: base.Add(2 * time.Hour), TestCode: "ALT", EquipmentID: 1, Reason: ReasonLotNoQC},
		{DoneAt: base.Add(3 * time.Hour), TestCode: "glu", EquipmentID: 1, Reason: ReasonNoQCGap},
	}
	codes := map[int]string{7: "GLU"}
	pg := FilterUnconfirmed(items, codes, UnconfirmedFilter{})
	if pg.Total != 4 || !pg.Items[0].DoneAt.Equal(base.Add(3*time.Hour)) {
		t.Fatalf("сортировка по убыванию: %+v", pg)
	}
	if pg := FilterUnconfirmed(items, codes, UnconfirmedFilter{TestCode: "glu", EquipmentID: 1}); pg.Total != 2 {
		t.Fatalf("тест+прибор: %d", pg.Total)
	}
	if pg := FilterUnconfirmed(items, codes, UnconfirmedFilter{ConfigID: 7, Reason: ReasonQCRejected}); pg.Total != 1 || pg.Items[0].EquipmentID != 2 {
		t.Fatalf("конфигурация+причина: %+v", pg)
	}
	if pg := FilterUnconfirmed(items, codes, UnconfirmedFilter{ConfigID: 99}); pg.Total != 0 {
		t.Fatalf("неизвестная конфигурация: %d", pg.Total)
	}
	pg = FilterUnconfirmed(items, codes, UnconfirmedFilter{Page: 2, PageSize: 3})
	if pg.Total != 4 || len(pg.Items) != 1 || pg.Items[0].TestCode != "GLU" || pg.Items[0].EquipmentID != 1 {
		t.Fatalf("страница 2: %+v", pg)
	}
	if pg := FilterUnconfirmed(items, codes, UnconfirmedFilter{Page: 5, PageSize: 3}); len(pg.Items) != 0 || pg.Total != 4 {
		t.Fatalf("за пределами: %+v", pg)
	}
}
