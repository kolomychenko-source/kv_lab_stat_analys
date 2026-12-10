package monitoring

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// Дашборд контроля качества (Этап 14.4): светофор по АКТУАЛЬНОМУ состоянию контроля тест × анализатор,
// отбраковки контроля, смены лотов реагентов без контроля и результаты, не подтверждённые контролем.
// Всё вычисляется на чтении по сохранённым точкам контроля, результатам (done_at) и регистрациям реагентов.

// QCRunWindow — точки контроля прибора в пределах окна от первой точки считаются одной постановкой (все уровни).
const QCRunWindow = 2 * time.Hour

// QCStateLookbackDays — глубина поиска последней постановки контроля для светофора.
const QCStateLookbackDays = 31

// Цвета светофора.
const (
	LightGreen  = "green"
	LightYellow = "yellow"
	LightRed    = "red"
	LightGrey   = "grey"
)

// Причины неподтверждённости результата / жёлтого-красного сигнала.
const (
	ReasonNoQCGap    = "no_qc_gap"   // не было действительного контроля в пределах qc_max_gap_hours
	ReasonQCRejected = "qc_rejected" // последний контроль отбракован, успешного после него не было
	ReasonLotNoQC    = "lot_no_qc"   // смена лота реагента без последующего контроля
	ReasonQCWarning  = "qc_warning"  // последний контроль с предупреждением (только светофор)
	ReasonOverdue    = "qc_overdue"  // контроль просрочен на текущий момент (только светофор)
)

// QCRun — постановка контроля на приборе: точки всех уровней в пределах QCRunWindow.
type QCRun struct {
	EquipmentID   int64     `json:"equipmentId"`
	EquipmentName string    `json:"equipmentName"`
	TestCode      string    `json:"testCode"`
	Start         time.Time `json:"start"`
	At            time.Time `json:"at"` // время последней точки постановки
	Status        string    `json:"status"`
	Rules         []string  `json:"rules"`
	Levels        []int     `json:"levels"`
	N             int       `json:"n"`
}

// QCRuns группирует оценённые точки (без исключённых оператором) в постановки по приборам; результат —
// по прибору, затем по времени. Точки без цели (no_target) считаются выполненным контролем без нарушений.
func QCRuns(ev []QCPointEval, window time.Duration) []QCRun {
	pts := make([]QCPointEval, 0, len(ev))
	for _, e := range ev {
		if !e.Removed && e.Status != QCStatusRemoved {
			pts = append(pts, e)
		}
	}
	sort.SliceStable(pts, func(i, j int) bool {
		if pts[i].EquipmentID != pts[j].EquipmentID {
			return pts[i].EquipmentID < pts[j].EquipmentID
		}
		return pts[i].MeasureDate.Before(pts[j].MeasureDate)
	})
	out := []QCRun{}
	for _, p := range pts {
		n := len(out)
		if n == 0 || out[n-1].EquipmentID != p.EquipmentID || p.MeasureDate.Sub(out[n-1].Start) > window {
			out = append(out, QCRun{EquipmentID: p.EquipmentID, EquipmentName: p.EquipmentName, TestCode: p.TestCode,
				Start: p.MeasureDate, At: p.MeasureDate, Status: QCStatusOK, Rules: []string{}, Levels: []int{}})
			n++
		}
		r := &out[n-1]
		r.N++
		r.At = p.MeasureDate
		if r.EquipmentName == "" {
			r.EquipmentName = p.EquipmentName
		}
		if len(p.Violations) == 0 {
			continue
		}
		r.Status = worseQCStatus(r.Status, p.Status)
		for _, c := range p.Violations {
			if !containsStr(r.Rules, c) {
				r.Rules = append(r.Rules, c)
			}
		}
		if !containsInt(r.Levels, p.LevelRank) {
			r.Levels = append(r.Levels, p.LevelRank)
		}
	}
	for i := range out {
		sort.Strings(out[i].Rules)
		sort.Ints(out[i].Levels)
	}
	return out
}

// lastRunBefore — последняя постановка (по At) не позже t; runs — одного прибора по возрастанию времени.
func lastRunBefore(runs []QCRun, t time.Time) *QCRun {
	i := sort.Search(len(runs), func(i int) bool { return runs[i].At.After(t) })
	if i == 0 {
		return nil
	}
	return &runs[i-1]
}

// lastTimeBefore — последний момент из times (по возрастанию) не позже t.
func lastTimeBefore(times []time.Time, t time.Time) *time.Time {
	i := sort.Search(len(times), func(i int) bool { return times[i].After(t) })
	if i == 0 {
		return nil
	}
	return &times[i-1]
}

// ResultReason — причина, по которой результат, выполненный в момент t, не подтверждён контролем ("" — подтверждён).
// runs — постановки контроля теста (с алиасами) на том же приборе по возрастанию; lots — моменты смены лота
// реагента (тест или общий для прибора) по возрастанию. Приоритет: отбраковка → смена лота → разрыв контроля.
func ResultReason(t time.Time, runs []QCRun, lots []time.Time, maxGap time.Duration) string {
	last := lastRunBefore(runs, t)
	if last != nil && last.Status == QCStatusReject {
		return ReasonQCRejected
	}
	if l := lastTimeBefore(lots, t); l != nil && (last == nil || last.At.Before(*l)) {
		return ReasonLotNoQC
	}
	if last == nil || t.Sub(last.At) > maxGap {
		return ReasonNoQCGap
	}
	return ""
}

// TrafficLight — актуальное состояние контроля теста на приборе в момент now.
func TrafficLight(now time.Time, runs []QCRun, lots []time.Time, maxGap time.Duration, hasResults bool) (string, []string) {
	reasons := []string{}
	last := lastRunBefore(runs, now)
	if last == nil {
		if !hasResults {
			return LightGrey, reasons
		}
		reasons = append(reasons, ReasonOverdue)
		if l := lastTimeBefore(lots, now); l != nil {
			reasons = append(reasons, ReasonLotNoQC)
		}
		return LightYellow, reasons
	}
	light := LightGreen
	switch last.Status {
	case QCStatusReject:
		light = LightRed
		reasons = append(reasons, ReasonQCRejected)
	case QCStatusWarning:
		light = LightYellow
		reasons = append(reasons, ReasonQCWarning)
	}
	if now.Sub(last.At) > maxGap {
		reasons = append(reasons, ReasonOverdue)
	}
	if l := lastTimeBefore(lots, now); l != nil && last.At.Before(*l) {
		reasons = append(reasons, ReasonLotNoQC)
	}
	if light == LightGreen && len(reasons) > 0 {
		light = LightYellow
	}
	return light, reasons
}

// LotChange — вскрытие реагента с новым лотом (из модуля «Реагенты»). TestCode "" — реагент общий для прибора.
type LotChange struct {
	ID            int64     `json:"id"`
	EquipmentID   int64     `json:"equipmentId"`
	EquipmentName string    `json:"equipmentName"`
	TestCode      string    `json:"testCode"`
	ReagentName   string    `json:"reagentName"`
	LotNo         string    `json:"lotNo"`
	PrevLotNo     string    `json:"prevLotNo"`
	OpenedAt      time.Time `json:"openedAt"`
	// NeedsQC — после смены лота на приборе не было контроля по затронутым тестам мониторинга.
	NeedsQC   bool     `json:"needsQc"`
	TestsNoQC []string `json:"testsNoQc"`
}

// DoneValue — результат с временем выполнения (для подсчёта неподтверждённых).
type DoneValue struct {
	ConfigID    int
	EquipmentID int64
	EqName      string
	DoneAt      time.Time
	Value       float64
	Sex         string
	Age         int
	SampleNo    *string
	Unit        *string
	Activation  *string
}

// UnconfirmedItem — один результат пациента, не подтверждённый контролем (GET /api/dashboard/unconfirmed).
type UnconfirmedItem struct {
	DoneAt        time.Time `json:"doneAt"`
	TestCode      string    `json:"testCode"`
	Name          string    `json:"name"`
	EquipmentID   int64     `json:"equipmentId"`
	EquipmentName string    `json:"equipmentName"`
	SampleNo      *string   `json:"sampleNo"` // nil — ЛИС не передала номер пробы
	// ActivationDate — дата активации пробы из ЛИС как есть (nil — не передана).
	ActivationDate *string `json:"activationDate"`
	Value          float64 `json:"value"`
	Unit           string  `json:"unit,omitempty"`
	Sex            string  `json:"sex"`
	Age            int     `json:"age"`
	Reason         string  `json:"reason"` // no_qc_gap | qc_rejected | lot_no_qc
}

// UnconfirmedFilter — фильтры и страница детального списка неподтверждённых результатов.
type UnconfirmedFilter struct {
	TestCode    string // код теста мониторинга (без учёта регистра); пусто — все
	ConfigID    int    // конфигурация мониторинга (её код теста); 0 — не задано
	EquipmentID int64  // 0 — все приборы
	Reason      string // "" — все причины
	Page        int    // с 1
	PageSize    int
}

// UnconfirmedPage — страница детального списка.
type UnconfirmedPage struct {
	Items    []UnconfirmedItem `json:"items"`
	Total    int               `json:"total"`
	Page     int               `json:"page"`
	PageSize int               `json:"pageSize"`
}

// DashboardParams — параметры построения дашборда.
type DashboardParams struct {
	Now        time.Time
	Days       int           // глубина ленты событий и подсчёта неподтверждённых результатов
	MaxGap     time.Duration // qc_max_gap_hours
	Rules      []WestgardRule
	LotChanges []LotChange // смены лотов за QCStateLookbackDays (по возрастанию времени)
	// CollectItems — собрать построчный список неподтверждённых результатов (Dashboard.items).
	CollectItems bool
}

// DashCell — ячейка светофора тест × прибор.
type DashCell struct {
	EquipmentID   int64      `json:"equipmentId"`
	EquipmentName string     `json:"equipmentName"`
	Light         string     `json:"light"`
	Reasons       []string   `json:"reasons"`
	LastQCAt      *time.Time `json:"lastQcAt"`
	LastQCStatus  string     `json:"lastQcStatus,omitempty"`
	LastQCRules   []string   `json:"lastQcRules"`
	LastQCLevels  []int      `json:"lastQcLevels"`
	HoursSinceQC  *float64   `json:"hoursSinceQc"`
	LotChangedAt  *time.Time `json:"lotChangedAt"`
	Results       int        `json:"results"`     // результатов с временем выполнения за период
	Unconfirmed   int        `json:"unconfirmed"` // из них не подтверждено контролем
}

// DashTest — строка светофора.
type DashTest struct {
	TestCode  string     `json:"testCode"`
	Name      string     `json:"name"`
	QCAliases []string   `json:"qcAliases"`
	Light     string     `json:"light"` // худший цвет строки
	Cells     []DashCell `json:"cells"`
}

// DashReject — отбракованная постановка контроля за период.
type DashReject struct {
	TestCode      string    `json:"testCode"`
	QCTestCode    string    `json:"qcTestCode"`
	EquipmentID   int64     `json:"equipmentId"`
	EquipmentName string    `json:"equipmentName"`
	At            time.Time `json:"at"`
	Rules         []string  `json:"rules"`
	Levels        []int     `json:"levels"`
	// Resolved — после отбраковки на приборе была успешная (без отбраковки) постановка.
	Resolved bool `json:"resolved"`
}

// UnconfirmedRow — неподтверждённые результаты теста на приборе за период.
type UnconfirmedRow struct {
	TestCode      string     `json:"testCode"`
	Name          string     `json:"name"`
	EquipmentID   int64      `json:"equipmentId"`
	EquipmentName string     `json:"equipmentName"`
	Results       int        `json:"results"`
	Unconfirmed   int        `json:"unconfirmed"`
	NoQCGap       int        `json:"noQcGap"`
	QCRejected    int        `json:"qcRejected"`
	LotNoQC       int        `json:"lotNoQc"`
	First         *time.Time `json:"first"`
	Last          *time.Time `json:"last"`
}

// UnconfirmedSummary — итог по неподтверждённым результатам.
type UnconfirmedSummary struct {
	Results     int              `json:"results"`     // результатов с временем выполнения за период (без дублей)
	Unconfirmed int              `json:"unconfirmed"` // не подтверждено контролем
	NoDoneAt    int              `json:"noDoneAt"`    // результатов без времени выполнения (не оцениваются)
	ByReason    map[string]int   `json:"byReason"`
	Rows        []UnconfirmedRow `json:"rows"`
}

// Dashboard — ответ GET /api/dashboard (без тревог PBRTQC — их добавляет HTTP-слой).
type Dashboard struct {
	GeneratedAt time.Time          `json:"generatedAt"`
	Days        int                `json:"days"`
	Since       time.Time          `json:"since"`
	MaxGapHours float64            `json:"maxGapHours"`
	Equipment   []DashEquipment    `json:"equipment"`
	Tests       []DashTest         `json:"tests"`
	Lights      map[string]int     `json:"lights"`
	Rejects     []DashReject       `json:"rejects"`
	LotChanges  []LotChange        `json:"lotChanges"`
	Unconfirmed UnconfirmedSummary `json:"unconfirmed"`

	items    []UnconfirmedItem // построчно (только при CollectItems)
	cfgCodes map[int]string    // конфигурация → код теста мониторинга
}

// DashEquipment — столбец светофора.
type DashEquipment struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

var lightRank = map[string]int{LightGrey: 0, LightGreen: 1, LightYellow: 2, LightRed: 3}

type eqTest struct {
	code string
	eq   int64
}

// lotTimes — моменты смены лота, относящиеся к тесту (коды теста и алиасов) на приборе, по возрастанию.
func lotTimes(changes []LotChange, eq int64, codes []string) []time.Time {
	out := []time.Time{}
	for _, c := range changes {
		if c.EquipmentID == eq && (c.TestCode == "" || containsFold(codes, c.TestCode)) {
			out = append(out, c.OpenedAt)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Before(out[j]) })
	return out
}

// Dashboard строит светофор и сводки. Тесты — коды активных конфигураций мониторинга (с алиасами контроля).
func (s *Service) Dashboard(ctx context.Context, p DashboardParams) (*Dashboard, error) {
	if p.Now.IsZero() {
		p.Now = time.Now()
	}
	if p.Days <= 0 {
		p.Days = 7
	}
	if p.MaxGap <= 0 {
		p.MaxGap = 24 * time.Hour
	}
	since := p.Now.Add(-time.Duration(p.Days) * 24 * time.Hour)
	d := &Dashboard{GeneratedAt: p.Now.UTC(), Days: p.Days, Since: since.UTC(), MaxGapHours: p.MaxGap.Hours(),
		Equipment: []DashEquipment{}, Tests: []DashTest{}, Lights: map[string]int{}, Rejects: []DashReject{},
		LotChanges: []LotChange{}, Unconfirmed: UnconfirmedSummary{ByReason: map[string]int{}, Rows: []UnconfirmedRow{}}}

	cfgs, err := s.store.ListConfigs(ctx, true)
	if err != nil {
		return nil, err
	}
	type testInfo struct {
		code, name string
		codes      []string // тест + алиасы
		cfgIDs     []int
	}
	tests := []*testInfo{}
	byCode := map[string]*testInfo{}
	cfgTest := map[int]*testInfo{}
	d.cfgCodes = map[int]string{}
	for _, c := range cfgs {
		code := strings.TrimSpace(c.TestCode)
		if code == "" {
			continue
		}
		k := strings.ToLower(code)
		ti := byCode[k]
		if ti == nil {
			ti = &testInfo{code: code, name: strings.TrimSpace(c.Name), codes: []string{code}}
			byCode[k] = ti
			tests = append(tests, ti)
		}
		for _, a := range c.QCAliases {
			if !containsFold(ti.codes, a) {
				ti.codes = append(ti.codes, a)
			}
		}
		ti.cfgIDs = append(ti.cfgIDs, c.ID)
		cfgTest[c.ID] = ti
		d.cfgCodes[c.ID] = ti.code
	}
	sort.Slice(tests, func(i, j int) bool {
		return strings.ToLower(firstNonEmpty(tests[i].name, tests[i].code)) < strings.ToLower(firstNonEmpty(tests[j].name, tests[j].code))
	})

	loc := s.loc
	if loc == nil {
		loc = time.UTC
	}
	qcFrom := p.Now.In(loc).AddDate(0, 0, -QCStateLookbackDays).Format("2006-01-02")
	runsBy := map[eqTest][]QCRun{}
	eqNames := map[int64]string{}
	for _, ti := range tests {
		ev, err := s.EvaluatedQC(ctx, QCFilter{TestCode: ti.code, TestCodes: ti.codes, From: qcFrom}, p.Rules)
		if err != nil {
			return nil, err
		}
		for _, r := range QCRuns(ev, QCRunWindow) {
			k := eqTest{strings.ToLower(ti.code), r.EquipmentID}
			runsBy[k] = append(runsBy[k], r)
			if r.EquipmentName != "" {
				eqNames[r.EquipmentID] = r.EquipmentName
			}
		}
	}

	// Результаты с временем выполнения за период (без дублей между конфигурациями одного теста).
	ids := []int{}
	for id := range cfgTest {
		ids = append(ids, id)
	}
	vals, noDone, err := s.store.ListDoneValues(ctx, ids, since, p.Now, since.In(loc).Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	d.Unconfirmed.NoDoneAt = noDone
	type dedupKey struct {
		code  string
		eq    int64
		at    int64
		value float64
		sex   string
		age   int
	}
	seen := map[dedupKey]bool{}
	valsBy := map[eqTest][]DoneValue{}
	for _, v := range vals {
		ti := cfgTest[v.ConfigID]
		if ti == nil {
			continue
		}
		code := strings.ToLower(ti.code)
		k := dedupKey{code, v.EquipmentID, v.DoneAt.UnixNano(), v.Value, v.Sex, v.Age}
		if seen[k] {
			continue
		}
		seen[k] = true
		valsBy[eqTest{code, v.EquipmentID}] = append(valsBy[eqTest{code, v.EquipmentID}], v)
		if v.EqName != "" && eqNames[v.EquipmentID] == "" {
			eqNames[v.EquipmentID] = v.EqName
		}
	}
	for _, c := range p.LotChanges {
		if c.EquipmentName != "" && eqNames[c.EquipmentID] == "" {
			eqNames[c.EquipmentID] = c.EquipmentName
		}
	}

	// Приборы-столбцы: где есть контроль или результаты по тестам мониторинга.
	eqSet := map[int64]bool{}
	for k := range runsBy {
		eqSet[k.eq] = true
	}
	for k := range valsBy {
		eqSet[k.eq] = true
	}
	for id := range eqSet {
		d.Equipment = append(d.Equipment, DashEquipment{ID: id, Name: firstNonEmpty(eqNames[id], fmt.Sprintf("#%d", id))})
	}
	sort.Slice(d.Equipment, func(i, j int) bool {
		return strings.ToLower(d.Equipment[i].Name) < strings.ToLower(d.Equipment[j].Name)
	})

	for _, ti := range tests {
		code := strings.ToLower(ti.code)
		aliases := []string{}
		if len(ti.codes) > 1 {
			aliases = append(aliases, ti.codes[1:]...)
		}
		row := DashTest{TestCode: ti.code, Name: ti.name, QCAliases: aliases, Light: LightGrey, Cells: []DashCell{}}
		for _, eq := range d.Equipment {
			k := eqTest{code, eq.ID}
			runs := runsBy[k]
			vs := valsBy[k]
			if len(runs) == 0 && len(vs) == 0 {
				continue
			}
			lots := lotTimes(p.LotChanges, eq.ID, ti.codes)
			light, reasons := TrafficLight(p.Now, runs, lots, p.MaxGap, len(vs) > 0)
			cell := DashCell{EquipmentID: eq.ID, EquipmentName: eq.Name, Light: light, Reasons: reasons,
				LastQCRules: []string{}, LastQCLevels: []int{}}
			if last := lastRunBefore(runs, p.Now); last != nil {
				at := last.At.UTC()
				h := math.Round(p.Now.Sub(last.At).Hours()*10) / 10
				cell.LastQCAt, cell.LastQCStatus, cell.HoursSinceQC = &at, last.Status, &h
				cell.LastQCRules, cell.LastQCLevels = last.Rules, last.Levels
			}
			if l := lastTimeBefore(lots, p.Now); l != nil {
				t := l.UTC()
				cell.LotChangedAt = &t
			}
			// Неподтверждённые результаты.
			ur := UnconfirmedRow{TestCode: ti.code, Name: ti.name, EquipmentID: eq.ID, EquipmentName: eq.Name}
			for _, v := range vs {
				ur.Results++
				reason := ResultReason(v.DoneAt, runs, lots, p.MaxGap)
				if reason == "" {
					continue
				}
				ur.Unconfirmed++
				d.Unconfirmed.ByReason[reason]++
				if p.CollectItems {
					it := UnconfirmedItem{DoneAt: v.DoneAt.UTC(), TestCode: ti.code, Name: ti.name, EquipmentID: eq.ID,
						EquipmentName: eq.Name, SampleNo: v.SampleNo, ActivationDate: v.Activation, Value: v.Value, Sex: v.Sex, Age: v.Age, Reason: reason}
					if v.Unit != nil {
						it.Unit = *v.Unit
					}
					d.items = append(d.items, it)
				}
				switch reason {
				case ReasonNoQCGap:
					ur.NoQCGap++
				case ReasonQCRejected:
					ur.QCRejected++
				case ReasonLotNoQC:
					ur.LotNoQC++
				}
				t := v.DoneAt.UTC()
				if ur.First == nil || t.Before(*ur.First) {
					ur.First = &t
				}
				if ur.Last == nil || t.After(*ur.Last) {
					tt := t
					ur.Last = &tt
				}
			}
			cell.Results, cell.Unconfirmed = ur.Results, ur.Unconfirmed
			d.Unconfirmed.Results += ur.Results
			d.Unconfirmed.Unconfirmed += ur.Unconfirmed
			if ur.Unconfirmed > 0 {
				d.Unconfirmed.Rows = append(d.Unconfirmed.Rows, ur)
			}
			// Отбраковки за период.
			for i, r := range runs {
				if r.Status != QCStatusReject || r.At.Before(since) {
					continue
				}
				res := false
				for _, n := range runs[i+1:] {
					if n.Status != QCStatusReject {
						res = true
						break
					}
				}
				d.Rejects = append(d.Rejects, DashReject{TestCode: ti.code, QCTestCode: r.TestCode, EquipmentID: eq.ID,
					EquipmentName: eq.Name, At: r.At.UTC(), Rules: r.Rules, Levels: r.Levels, Resolved: res})
			}
			d.Lights[light]++
			if lightRank[light] > lightRank[row.Light] {
				row.Light = light
			}
			row.Cells = append(row.Cells, cell)
		}
		d.Tests = append(d.Tests, row)
	}
	sort.SliceStable(d.Rejects, func(i, j int) bool { return d.Rejects[i].At.After(d.Rejects[j].At) })
	sort.SliceStable(d.Unconfirmed.Rows, func(i, j int) bool { return d.Unconfirmed.Rows[i].Unconfirmed > d.Unconfirmed.Rows[j].Unconfirmed })

	// Смены лотов за период: нужен ли контроль (нет постановки после смены по затронутым тестам).
	for _, c := range p.LotChanges {
		if c.OpenedAt.Before(since) {
			continue
		}
		c.TestsNoQC = []string{}
		for _, ti := range tests {
			if c.TestCode != "" && !containsFold(ti.codes, c.TestCode) {
				continue
			}
			runs, ok := runsBy[eqTest{strings.ToLower(ti.code), c.EquipmentID}]
			if !ok && c.TestCode == "" {
				continue // общий реагент: учитываем только тесты, контроль которых ставится на этом приборе
			}
			if last := lastRunBefore(runs, p.Now); last == nil || last.At.Before(c.OpenedAt) {
				c.TestsNoQC = append(c.TestsNoQC, ti.code)
			}
		}
		c.NeedsQC = len(c.TestsNoQC) > 0
		d.LotChanges = append(d.LotChanges, c)
	}
	sort.SliceStable(d.LotChanges, func(i, j int) bool { return d.LotChanges[i].OpenedAt.After(d.LotChanges[j].OpenedAt) })
	return d, nil
}

// MaxUnconfirmedPageSize — предел размера страницы детального списка.
const MaxUnconfirmedPageSize = 500

// Unconfirmed — построчный список неподтверждённых результатов за период (та же логика причин, что в сводке
// дашборда — ResultReason), с фильтрами; сортировка по времени выполнения по убыванию, постранично.
func (s *Service) Unconfirmed(ctx context.Context, p DashboardParams, f UnconfirmedFilter) (*UnconfirmedPage, error) {
	p.CollectItems = true
	d, err := s.Dashboard(ctx, p)
	if err != nil {
		return nil, err
	}
	return FilterUnconfirmed(d.items, d.cfgCodes, f), nil
}

// FilterUnconfirmed фильтрует, сортирует (по убыванию времени выполнения) и разбивает на страницы.
func FilterUnconfirmed(items []UnconfirmedItem, cfgCodes map[int]string, f UnconfirmedFilter) *UnconfirmedPage {
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PageSize <= 0 {
		f.PageSize = 100
	}
	if f.PageSize > MaxUnconfirmedPageSize {
		f.PageSize = MaxUnconfirmedPageSize
	}
	code := strings.TrimSpace(f.TestCode)
	cfgCode, cfgOK := "", true
	if f.ConfigID > 0 {
		cfgCode, cfgOK = cfgCodes[f.ConfigID]
	}
	out := []UnconfirmedItem{}
	if cfgOK {
		for _, it := range items {
			if code != "" && !strings.EqualFold(it.TestCode, code) {
				continue
			}
			if f.ConfigID > 0 && !strings.EqualFold(it.TestCode, cfgCode) {
				continue
			}
			if f.EquipmentID != 0 && it.EquipmentID != f.EquipmentID {
				continue
			}
			if f.Reason != "" && it.Reason != f.Reason {
				continue
			}
			out = append(out, it)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if !out[i].DoneAt.Equal(out[j].DoneAt) {
			return out[i].DoneAt.After(out[j].DoneAt)
		}
		if out[i].TestCode != out[j].TestCode {
			return out[i].TestCode < out[j].TestCode
		}
		return out[i].EquipmentID < out[j].EquipmentID
	})
	pg := &UnconfirmedPage{Total: len(out), Page: f.Page, PageSize: f.PageSize, Items: []UnconfirmedItem{}}
	if from := (f.Page - 1) * f.PageSize; from < len(out) {
		to := from + f.PageSize
		if to > len(out) {
			to = len(out)
		}
		pg.Items = out[from:to]
	}
	return pg
}

func firstNonEmpty(a ...string) string {
	for _, s := range a {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

// ListDoneValues — результаты конфигураций с done_at в [from, to] и число результатов без done_at с stat_date >= fromDay.
func (s *Store) ListDoneValues(ctx context.Context, cfgIDs []int, from, to time.Time, fromDay string) ([]DoneValue, int, error) {
	if len(cfgIDs) == 0 {
		return []DoneValue{}, 0, nil
	}
	rows, err := s.db.Query(ctx, `SELECT config_id, equipment_id, equipment_name, done_at, value::float8, sex, age, sample_no, unit, activation_date
		FROM monitoring_raw_values WHERE config_id = ANY($1) AND equipment_id IS NOT NULL AND done_at >= $2 AND done_at <= $3 ORDER BY done_at LIMIT 500000`,
		cfgIDs, from, to)
	if err != nil {
		return nil, 0, err
	}
	out := []DoneValue{}
	for rows.Next() {
		var v DoneValue
		if err := rows.Scan(&v.ConfigID, &v.EquipmentID, &v.EqName, &v.DoneAt, &v.Value, &v.Sex, &v.Age, &v.SampleNo, &v.Unit, &v.Activation); err != nil {
			rows.Close()
			return nil, 0, err
		}
		out = append(out, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var noDone int
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM (SELECT DISTINCT c.test_code, v.equipment_id, v.stat_date, v.value, v.sex, v.age
		FROM monitoring_raw_values v JOIN monitoring_configs c ON c.id = v.config_id
		WHERE v.config_id = ANY($1) AND v.done_at IS NULL AND v.stat_date >= $2::date) x`, cfgIDs, fromDay).Scan(&noDone)
	return out, noDone, err
}
