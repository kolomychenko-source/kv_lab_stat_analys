package monitoring

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"sort"
	"strings"
	"time"
)

// Правила Вестгарда для контроля качества (docs/QC_DATA_DESIGN.md §6). Вычисляются на чтении: включение/выключение
// правила или смена уровня сразу меняют картину без пересбора данных.

// QCRulesSettingKey — системная настройка с набором правил (JSON-массив WestgardRule).
const QCRulesSettingKey = "qc_westgard_rules"

// Уровни правил и статусы точек.
const (
	QCLevelWarning = "warning"
	QCLevelReject  = "reject"

	QCStatusOK      = "ok"
	QCStatusWarning = "warning"
	QCStatusReject  = "reject"
	QCStatusRemoved = "removed"   // исключена оператором: показывается серым, в правила не входит
	QCStatusNoZ     = "no_target" // нет цели (TargetMean/TargetSD) — z не вычислить
)

// QCRulesLookbackDays — сколько дней до начала периода подгружается для правил «подряд» (10x и т. п.).
const QCRulesLookbackDays = 30

// WestgardRule — правило и его настройка.
type WestgardRule struct {
	Code    string `json:"code"`
	Enabled bool   `json:"enabled"`
	Level   string `json:"level"`
}

// DefaultWestgardRules — согласованный набор по умолчанию (2026-12-03).
func DefaultWestgardRules() []WestgardRule {
	return []WestgardRule{
		{"1-2s", true, QCLevelWarning},
		{"1-3s", true, QCLevelReject},
		{"2-2s", true, QCLevelReject},
		{"R-4s", true, QCLevelReject},
		{"4-1s", true, QCLevelWarning},
		{"10x", true, QCLevelWarning},
		{"8x", false, QCLevelWarning},
		{"2of3-2s", false, QCLevelReject},
		{"3-1s", false, QCLevelWarning},
		{"7T", false, QCLevelWarning},
	}
}

// NormalizeWestgardRules проверяет коды и уровни, дополняет пропущенные правила значениями по умолчанию и
// возвращает их в каноническом порядке.
func NormalizeWestgardRules(in []WestgardRule) ([]WestgardRule, error) {
	out := DefaultWestgardRules()
	idx := map[string]int{}
	for i, r := range out {
		idx[r.Code] = i
	}
	for _, r := range in {
		i, ok := idx[r.Code]
		if !ok {
			return nil, errors.New("bad_qc_rule")
		}
		if r.Level != QCLevelWarning && r.Level != QCLevelReject {
			return nil, errors.New("bad_qc_rule_level")
		}
		out[i].Enabled = r.Enabled
		out[i].Level = r.Level
	}
	return out, nil
}

// ParseWestgardRules разбирает значение настройки; при пустом/повреждённом значении — правила по умолчанию.
func ParseWestgardRules(s string) []WestgardRule {
	var in []WestgardRule
	if strings.TrimSpace(s) == "" || json.Unmarshal([]byte(s), &in) != nil {
		return DefaultWestgardRules()
	}
	// неизвестные коды/уровни (например, после отката версии) пропускаем, остальное применяем
	ok := in[:0]
	for _, r := range in {
		if _, err := NormalizeWestgardRules([]WestgardRule{r}); err == nil {
			ok = append(ok, r)
		}
	}
	out, _ := NormalizeWestgardRules(ok)
	return out
}

// QCPointEval — точка контроля с результатом правил.
type QCPointEval struct {
	QCPoint
	Z          *float64 `json:"z"`
	Violations []string `json:"violations"` // коды сработавших ВКЛЮЧЁННЫХ правил
	Status     string   `json:"status"`
}

// qcZ — z = (x − TargetMean) / TargetSD; без цели — z из ЛИС (если есть).
func qcZ(p QCPoint) *float64 {
	if p.TargetMean != nil && p.TargetSD != nil && *p.TargetSD > 0 {
		z := (p.Value - *p.TargetMean) / *p.TargetSD
		return &z
	}
	if p.ZScore != nil && !math.IsNaN(*p.ZScore) {
		z := *p.ZScore
		return &z
	}
	return nil
}

func sgn(z float64, lim float64) int {
	switch {
	case z > lim:
		return 1
	case z < -lim:
		return -1
	}
	return 0
}

// EvaluateWestgard применяет включённые правила к точкам (ожидается хронологический порядок).
// Несколько контрольных материалов на тесте не смешиваются: правила считаются по материалу = прибор × название
// серии (seriesName; уровни одного материала — разные seriesId с общим названием). Последовательности «внутри
// уровня» — строго по паре seriesId × levelRank; «по всем уровням» — по материалу, со сбросом при смене серии
// любого уровня; «постановка» — материал × календарный день.
func EvaluateWestgard(pts []QCPoint, rules []WestgardRule) []QCPointEval {
	on := map[string]string{}
	for _, r := range rules {
		if r.Enabled {
			on[r.Code] = r.Level
		}
	}
	out := make([]QCPointEval, len(pts))
	hit := make([]map[string]bool, len(pts))
	mark := func(i int, code string) {
		if _, ok := on[code]; !ok {
			return
		}
		if hit[i] == nil {
			hit[i] = map[string]bool{}
		}
		hit[i][code] = true
	}
	zs := make([]*float64, len(pts))
	for i, p := range pts {
		out[i] = QCPointEval{QCPoint: p, Violations: []string{}}
		if !p.Removed {
			zs[i] = qcZ(p)
		}
	}
	// индексы действительных точек в хронологическом порядке, по прибору
	order := make([]int, 0, len(pts))
	for i := range pts {
		if zs[i] != nil {
			order = append(order, i)
		}
	}
	sort.SliceStable(order, func(a, b int) bool {
		pa, pb := pts[order[a]], pts[order[b]]
		if !pa.MeasureDate.Equal(pb.MeasureDate) {
			return pa.MeasureDate.Before(pb.MeasureDate)
		}
		if pa.LevelRank != pb.LevelRank {
			return pa.LevelRank < pb.LevelRank
		}
		return pa.PointIndex < pb.PointIndex
	})
	// материал контроля: прибор × название серии
	type matKey struct {
		eq   int64
		name string
	}
	byMat := map[matKey][]int{}
	mats := []matKey{}
	for _, i := range order {
		k := matKey{pts[i].EquipmentID, strings.TrimSpace(pts[i].SeriesName)}
		if _, ok := byMat[k]; !ok {
			mats = append(mats, k)
		}
		byMat[k] = append(byMat[k], i)
	}
	z := func(i int) float64 { return *zs[i] }

	for _, m := range mats {
		seq := byMat[m]
		// одиночные точки
		for _, i := range seq {
			if math.Abs(z(i)) > 3 {
				mark(i, "1-3s")
			} else if math.Abs(z(i)) > 2 {
				mark(i, "1-2s")
			}
		}
		// последовательности внутри уровня (уровень × серия)
		type lk struct {
			lvl    int
			series int64
		}
		within := map[lk][]int{}
		var lks []lk
		for _, i := range seq {
			k := lk{pts[i].LevelRank, pts[i].SeriesID}
			if _, ok := within[k]; !ok {
				lks = append(lks, k)
			}
			within[k] = append(within[k], i)
		}
		for _, k := range lks {
			applySeqRules(within[k], z, mark, true)
		}
		// последовательности по всем уровням: сброс при смене серии любого уровня
		lastSeries := map[int]int64{}
		var cur []int
		for _, i := range seq {
			p := pts[i]
			if s, ok := lastSeries[p.LevelRank]; ok && s != p.SeriesID {
				applySeqRules(cur, z, mark, false)
				cur = nil
			}
			lastSeries[p.LevelRank] = p.SeriesID
			cur = append(cur, i)
		}
		applySeqRules(cur, z, mark, false)
		// постановки: материал × день
		runs := map[string][]int{}
		var days []string
		for _, i := range seq {
			d := pts[i].MeasureDay
			if _, ok := runs[d]; !ok {
				days = append(days, d)
			}
			runs[d] = append(runs[d], i)
		}
		for _, d := range days {
			applyRunRules(runs[d], pts, z, mark)
		}
	}

	codes := make([]string, 0, len(rules))
	for _, r := range rules {
		codes = append(codes, r.Code)
	}
	for i := range out {
		switch {
		case pts[i].Removed:
			out[i].Status = QCStatusRemoved
			continue
		case zs[i] == nil:
			out[i].Status = QCStatusNoZ
			continue
		}
		out[i].Z = zs[i]
		out[i].Status = QCStatusOK
		for _, c := range codes {
			if hit[i][c] {
				out[i].Violations = append(out[i].Violations, c)
				out[i].Status = worseQCStatus(out[i].Status, on[c])
			}
		}
	}
	return out
}

func worseQCStatus(a, b string) string {
	rank := map[string]int{QCStatusOK: 0, QCStatusWarning: 1, QCStatusReject: 2}
	if rank[b] > rank[a] {
		return b
	}
	return a
}

// applySeqRules — правила «подряд» на хронологической последовательности. Срабатывание отмечается на точке,
// завершающей шаблон. within=true — последовательность одного уровня (там же 2-2s между постановками и тренд 7T);
// within=false — все уровни прибора вместе (2-2s по уровням одной постановки — в applyRunRules).
func applySeqRules(seq []int, z func(int) float64, mark func(int, string), within bool) {
	// sameSide: последние n точек (включая j) за пределом lim с одной стороны
	sameSide := func(j, n int, lim float64) bool {
		if j+1 < n {
			return false
		}
		s := sgn(z(seq[j]), lim)
		if s == 0 {
			return false
		}
		for k := j - n + 1; k < j; k++ {
			if sgn(z(seq[k]), lim) != s {
				return false
			}
		}
		return true
	}
	for j := range seq {
		i := seq[j]
		if within && sameSide(j, 2, 2) {
			mark(i, "2-2s")
		}
		if sameSide(j, 4, 1) {
			mark(i, "4-1s")
		}
		if sameSide(j, 3, 1) {
			mark(i, "3-1s")
		}
		if sameSide(j, 10, 0) {
			mark(i, "10x")
		}
		if sameSide(j, 8, 0) {
			mark(i, "8x")
		}
		if j >= 2 {
			if s := sgn(z(i), 2); s != 0 {
				n := 0
				for k := j - 2; k <= j; k++ {
					if sgn(z(seq[k]), 2) == s {
						n++
					}
				}
				if n >= 2 {
					mark(i, "2of3-2s")
				}
			}
		}
		if within && j >= 6 {
			up, down := true, true
			for k := j - 5; k <= j; k++ {
				d := z(seq[k]) - z(seq[k-1])
				up = up && d > 0
				down = down && d < 0
			}
			if up || down {
				mark(i, "7T")
			}
		}
	}
}

// applyRunRules — правила внутри постановки (все уровни прибора за день): R-4s и 2-2s по разным уровням.
// Отмечаются все точки постановки, участвующие в нарушении.
func applyRunRules(run []int, pts []QCPoint, z func(int) float64, mark func(int, string)) {
	for a := 0; a < len(run); a++ {
		for b := a + 1; b < len(run); b++ {
			i, j := run[a], run[b]
			if pts[i].LevelRank == pts[j].LevelRank {
				continue
			}
			si, sj := sgn(z(i), 2), sgn(z(j), 2)
			if si != 0 && si == sj {
				mark(i, "2-2s")
				mark(j, "2-2s")
			}
			if si != 0 && sj == -si && math.Abs(z(i)-z(j)) > 4 {
				mark(i, "R-4s")
				mark(j, "R-4s")
			}
		}
	}
}

// QCViolationInfo — сводка нарушений по строке прибор × уровень.
type QCViolationInfo struct {
	Status        string         `json:"status"`
	Violations    map[string]int `json:"violations"`
	LastViolation *string        `json:"lastViolation"` // день последнего нарушения
	LastRules     []string       `json:"lastRules"`
}

// QCSummaryEvalRow — строка сводки с результатом правил.
type QCSummaryEvalRow struct {
	QCSummaryRow
	QCViolationInfo
}

// SummarizeQCEval — сводка прибор × уровень по оценённым точкам (статус — худшее правило за период).
func SummarizeQCEval(ev []QCPointEval) []QCSummaryEvalRow {
	pts := make([]QCPoint, len(ev))
	for i, e := range ev {
		pts[i] = e.QCPoint
	}
	base := SummarizeQC(pts)
	type key struct {
		eq  int64
		lvl int
	}
	info := map[key]*QCViolationInfo{}
	for _, r := range base {
		info[key{r.EquipmentID, r.LevelRank}] = &QCViolationInfo{Status: QCStatusOK, Violations: map[string]int{}, LastRules: []string{}}
	}
	for _, e := range ev {
		if len(e.Violations) == 0 {
			continue
		}
		in := info[key{e.EquipmentID, e.LevelRank}]
		in.Status = worseQCStatus(in.Status, e.Status)
		for _, c := range e.Violations {
			in.Violations[c]++
		}
		if in.LastViolation == nil || e.MeasureDay >= *in.LastViolation {
			d := e.MeasureDay
			if in.LastViolation == nil || d != *in.LastViolation {
				in.LastRules = []string{}
			}
			in.LastViolation = &d
			for _, c := range e.Violations {
				if !containsStr(in.LastRules, c) {
					in.LastRules = append(in.LastRules, c)
				}
			}
		}
	}
	out := make([]QCSummaryEvalRow, len(base))
	for i, r := range base {
		in := info[key{r.EquipmentID, r.LevelRank}]
		if r.N == 0 {
			in.Status = QCStatusNoZ
		}
		out[i] = QCSummaryEvalRow{QCSummaryRow: r, QCViolationInfo: *in}
	}
	return out
}

func containsStr(a []string, s string) bool {
	for _, x := range a {
		if x == s {
			return true
		}
	}
	return false
}

// EvaluatedQC — точки периода с правилами Вестгарда. Для правил «подряд» подгружаются QCRulesLookbackDays дней
// до начала периода; в ответ попадают только точки периода.
func (s *Service) EvaluatedQC(ctx context.Context, f QCFilter, rules []WestgardRule) ([]QCPointEval, error) {
	if len(f.TestCodes) == 0 {
		codes, err := s.QCCodes(ctx, f.TestCode)
		if err != nil {
			return nil, err
		}
		f.TestCodes = codes
	}
	lf := f
	// уровень не фильтруем при оценке: правила внутри постановки и «по всем уровням» требуют всех уровней
	lf.LevelRank = nil
	if f.From != "" {
		if d, err := time.Parse("2006-01-02", f.From); err == nil {
			lf.From = d.AddDate(0, 0, -QCRulesLookbackDays).Format("2006-01-02")
		}
	}
	pts, err := s.store.ListQCPoints(ctx, lf)
	if err != nil {
		return nil, err
	}
	ev := EvaluateWestgard(pts, rules)
	out := make([]QCPointEval, 0, len(ev))
	for _, e := range ev {
		if f.From != "" && e.MeasureDay < f.From {
			continue
		}
		if f.LevelRank != nil && e.LevelRank != *f.LevelRank {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}
