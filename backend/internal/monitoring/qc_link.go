package monitoring

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Связь контроля качества с мониторингом PBRTQC (Этап 13.3). Всё вычисляется на чтении по сохранённым точкам
// контроля и текущим правилам Вестгарда: прибор сопоставляется по числовому id (EquipmentId ЛИС), день — по
// календарному дню измерения в часовом поясе сервиса.

// Синтетические события из данных контроля (в БД не хранятся, вручную не создаются и не удаляются).
const (
	EventQCViolation = "qc_violation"  // день с отбраковкой контроля (правило уровня reject) на приборе
	EventQCLotChange = "qc_lot_change" // смена серии (лота) контрольного материала на уровне прибора
	EventSourceQC    = "qc"
)

// QCDay — итог контроля прибора за день: худший статус и сработавшие правила.
type QCDay struct {
	EquipmentID   int64    `json:"equipmentId"`
	EquipmentName string   `json:"equipmentName"`
	Day           string   `json:"day"`
	Status        string   `json:"status"` // ok | warning | reject
	Rules         []string `json:"rules"`
	Levels        []int    `json:"levels"` // уровни с нарушениями
	N             int      `json:"n"`      // точек за день (без исключённых)
}

// QCLotChange — первая точка новой серии контрольного материала на уровне прибора.
type QCLotChange struct {
	EquipmentID    int64  `json:"equipmentId"`
	EquipmentName  string `json:"equipmentName"`
	Day            string `json:"day"`
	LevelRank      int    `json:"levelRank"`
	SeriesID       int64  `json:"seriesId"`
	SeriesName     string `json:"seriesName"`
	PrevSeriesID   int64  `json:"prevSeriesId"`
	PrevSeriesName string `json:"prevSeriesName"`
}

type qcDayKey struct {
	eq  int64
	day string
}

// QCDays — итоги по прибору × дню (точки — в хронологическом порядке; исключённые оператором не учитываются).
func QCDays(ev []QCPointEval) []QCDay {
	idx := map[qcDayKey]int{}
	out := []QCDay{}
	for _, e := range ev {
		if e.Removed {
			continue
		}
		k := qcDayKey{e.EquipmentID, e.MeasureDay}
		i, ok := idx[k]
		if !ok {
			i = len(out)
			idx[k] = i
			out = append(out, QCDay{EquipmentID: e.EquipmentID, EquipmentName: e.EquipmentName, Day: e.MeasureDay,
				Status: QCStatusOK, Rules: []string{}, Levels: []int{}})
		}
		d := &out[i]
		d.N++
		if len(e.Violations) == 0 {
			continue
		}
		d.Status = worseQCStatus(d.Status, e.Status)
		for _, c := range e.Violations {
			if !containsStr(d.Rules, c) {
				d.Rules = append(d.Rules, c)
			}
		}
		if !containsInt(d.Levels, e.LevelRank) {
			d.Levels = append(d.Levels, e.LevelRank)
		}
	}
	for i := range out {
		sort.Ints(out[i].Levels)
		sort.Strings(out[i].Rules)
	}
	return out
}

func containsInt(a []int, v int) bool {
	for _, x := range a {
		if x == v {
			return true
		}
	}
	return false
}

// QCLotChanges — смены серии контрольного материала по прибору × уровню (первая серия периода сменой не считается).
func QCLotChanges(pts []QCPoint) []QCLotChange {
	type key struct {
		eq  int64
		lvl int
	}
	type last struct {
		id   int64
		name string
	}
	prev := map[key]last{}
	out := []QCLotChange{}
	for _, p := range pts {
		if p.SeriesID == 0 {
			continue
		}
		k := key{p.EquipmentID, p.LevelRank}
		l, seen := prev[k]
		if seen && l.id != p.SeriesID {
			out = append(out, QCLotChange{EquipmentID: p.EquipmentID, EquipmentName: p.EquipmentName, Day: p.MeasureDay,
				LevelRank: p.LevelRank, SeriesID: p.SeriesID, SeriesName: p.SeriesName, PrevSeriesID: l.id, PrevSeriesName: l.name})
		}
		if !seen || l.id != p.SeriesID {
			prev[k] = last{p.SeriesID, p.SeriesName}
		}
	}
	return out
}

// QCLink — итоги контроля теста за период для привязки к мониторингу.
type QCLink struct {
	Days       []QCDay
	LotChanges []QCLotChange
	byDay      map[qcDayKey]QCDay
}

// Day — итог контроля прибора за день (ok=false — контроль в этот день не ставился/не загружен).
func (l *QCLink) Day(eq int64, day string) (QCDay, bool) {
	if l == nil {
		return QCDay{}, false
	}
	d, ok := l.byDay[qcDayKey{eq, day}]
	return d, ok
}

// QCLinkFor — итоги контроля теста за период [from; to] (YYYY-MM-DD; пусто — без ограничения) по всем приборам.
// Для правил «подряд» и смены серии подгружается QCRulesLookbackDays дней до начала периода.
func (s *Service) QCLinkFor(ctx context.Context, testCode, from, to string, rules []WestgardRule) (*QCLink, error) {
	codes, err := s.QCCodes(ctx, testCode)
	if err != nil {
		return nil, err
	}
	ev, err := s.EvaluatedQC(ctx, QCFilter{TestCode: testCode, TestCodes: codes, From: from, To: to}, rules)
	if err != nil {
		return nil, err
	}
	l := &QCLink{Days: QCDays(ev), byDay: map[qcDayKey]QCDay{}}
	for _, d := range l.Days {
		l.byDay[qcDayKey{d.EquipmentID, d.Day}] = d
	}
	// смена серии: нужна точка до периода, иначе первая серия периода неотличима от смены
	lf := QCFilter{TestCode: testCode, TestCodes: codes, From: from, To: to}
	if from != "" {
		lf.From = shiftDay(from, -QCRulesLookbackDays)
	}
	pts, err := s.store.ListQCPoints(ctx, lf)
	if err != nil {
		return nil, err
	}
	for _, c := range QCLotChanges(pts) {
		if from == "" || c.Day >= from {
			l.LotChanges = append(l.LotChanges, c)
		}
	}
	return l, nil
}

// ApplyQCToAlerts дополняет тревоги приборных серий статусом контроля того же прибора в тот же день и повышает
// уровень: warning → critical, если контроль в этот день отбракован (правило уровня reject). Информационные
// тревоги (мало наблюдений) не повышаются; сводная строка (без прибора) не сопоставляется.
func ApplyQCToAlerts(alerts []Alert, link func(cfgID int) *QCLink) {
	for i := range alerts {
		a := &alerts[i]
		if a.EquipmentID == nil || *a.EquipmentID <= 0 {
			continue
		}
		d, ok := link(a.ConfigID).Day(*a.EquipmentID, a.StatDate)
		if !ok || d.Status == QCStatusOK {
			continue
		}
		st := d.Status
		a.QCStatus = &st
		a.QCRules = d.Rules
		if d.Status == QCStatusReject && a.Severity == SeverityWarning {
			a.SeverityBase = a.Severity
			a.Severity = SeverityCritical
		}
	}
}

// SortAlerts — порядок как в ListAlerts: уровень (critical → info), затем дата и id по убыванию.
func SortAlerts(alerts []Alert) {
	sort.SliceStable(alerts, func(i, j int) bool {
		a, b := alerts[i], alerts[j]
		if ra, rb := SeverityRank(a.Severity), SeverityRank(b.Severity); ra != rb {
			return ra < rb
		}
		if a.StatDate != b.StatDate {
			return a.StatDate > b.StatDate
		}
		return a.ID > b.ID
	})
}

// QCEvents — синтетические события для вкладки «События» и графиков: дни с отбраковкой контроля и смены серии.
// eq — фильтр по прибору (nil — все). Идентификаторы отрицательные (не пересекаются с событиями БД).
func QCEvents(l *QCLink, testCode string, eq *int64) []Event {
	out := []Event{}
	if l == nil {
		return out
	}
	tc := testCode
	match := func(id int64) bool { return eq == nil || *eq == id }
	for _, d := range l.Days {
		if d.Status != QCStatusReject || !match(d.EquipmentID) {
			continue
		}
		id := d.EquipmentID
		st := d.Status
		out = append(out, Event{TestCode: &tc, EquipmentID: &id, EventDate: d.Day, EventType: EventQCViolation,
			Source: EventSourceQC, QCStatus: &st, QCRules: d.Rules, QCLevels: d.Levels, EquipmentName: d.EquipmentName})
	}
	// смены серии одного прибора за день объединяются в одно событие (уровни перечисляются)
	type lotKey struct {
		eq  int64
		day string
	}
	lotIdx := map[lotKey]int{}
	addUniq := func(list *string, v string) {
		for _, x := range strings.Split(*list, "; ") {
			if x == v {
				return
			}
		}
		if *list == "" {
			*list = v
		} else {
			*list += "; " + v
		}
	}
	for _, c := range l.LotChanges {
		if !match(c.EquipmentID) {
			continue
		}
		lot, prev := strings.TrimSpace(c.SeriesName), strings.TrimSpace(c.PrevSeriesName)
		if lot == prev { // одноимённые серии различаются только id ЛИС
			lot, prev = fmt.Sprintf("%s #%d", lot, c.SeriesID), fmt.Sprintf("%s #%d", prev, c.PrevSeriesID)
		}
		k := lotKey{c.EquipmentID, c.Day}
		if i, ok := lotIdx[k]; ok {
			e := &out[i]
			if !containsInt(e.QCLevels, c.LevelRank) {
				e.QCLevels = append(e.QCLevels, c.LevelRank)
				sort.Ints(e.QCLevels)
			}
			addUniq(e.Lot, lot)
			addUniq(e.QCPrevLot, prev)
			continue
		}
		id := c.EquipmentID
		lotIdx[k] = len(out)
		out = append(out, Event{TestCode: &tc, EquipmentID: &id, EventDate: c.Day, EventType: EventQCLotChange,
			Lot: &lot, Source: EventSourceQC, QCLevels: []int{c.LevelRank}, QCPrevLot: &prev, EquipmentName: c.EquipmentName})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].EventDate != out[j].EventDate {
			return out[i].EventDate < out[j].EventDate
		}
		return out[i].EventType < out[j].EventType
	})
	for i := range out {
		out[i].ID = -int64(i + 1)
	}
	return out
}

// shiftDay — дата YYYY-MM-DD, сдвинутая на n дней (некорректная — без изменений).
func shiftDay(day string, n int) string {
	d, err := time.Parse("2006-01-02", day)
	if err != nil {
		return day
	}
	return d.AddDate(0, 0, n).Format("2006-01-02")
}

// MergeEvents объединяет события БД и синтетические события контроля в хронологическом порядке.
func MergeEvents(db, qc []Event) []Event {
	out := append(append([]Event{}, db...), qc...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].EventDate < out[j].EventDate })
	return out
}
