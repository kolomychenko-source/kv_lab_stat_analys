package monitoring

import (
	"context"
	"math"
	"sort"
)

// Контроль качества в отчётах за период (Этап 13.4): сводка прибор × уровень, итоги по дням для наложения на
// дневной тренд отчёта и сравнение межприборного смещения по контролю со смещением медианы пациентов.
// Всё вычисляется на чтении по сохранённым точкам и текущим правилам Вестгарда.

// DefaultQCCompareThresholdPct — порог значимого межприборного расхождения, % (по умолчанию).
const DefaultQCCompareThresholdPct = 2.0

// Вердикты сравнения «контроль vs пациенты» по прибору.
const (
	QCCmpConfirmed   = "confirmed"    // расхождение пациентов подтверждено контролем (то же направление)
	QCCmpPatientOnly = "patient_only" // расхождение только по пациентам — вероятно преаналитика/популяция
	QCCmpQCOnly      = "qc_only"      // смещение только по контролю — материал/лот или ранний сигнал
	QCCmpOpposite    = "opposite"     // смещения в разные стороны
	QCCmpNone        = "none"         // расхождения нет ни там, ни там
	QCCmpNoQC        = "no_qc"        // по прибору нет контроля с целью
	QCCmpNoPatients  = "no_patients"  // по прибору нет результатов пациентов в пункте отчёта
	QCCmpSingle      = "single"       // один прибор — сравнивать не с чем
)

// PatientEquipment — смещение медианы пациентов прибора от общей медианы пункта отчёта.
type PatientEquipment struct {
	EquipmentID   int64
	Label         string
	N             int
	Median        float64
	MedianDiffPct *float64
}

// QCCompareRow — сравнение прибора: контроль (смещение от цели и относительно среднего по приборам) и пациенты.
type QCCompareRow struct {
	EquipmentID   int64    `json:"equipmentId"`
	EquipmentName string   `json:"equipmentName"`
	QCN           int      `json:"qcN"`
	QCBiasPct     *float64 `json:"qcBiasPct"`    // среднее смещение от цели по уровням, %
	QCMeanZ       *float64 `json:"qcMeanZ"`      // средний z по уровням
	QCRelPct      *float64 `json:"qcRelPct"`     // смещение контроля относительно среднего по приборам, п.п.
	QCStatus      string   `json:"qcStatus"`     // худший статус уровней за период
	PatientN      int      `json:"patientN"`     // результатов пациентов
	PatientMedian *float64 `json:"patientMedian"`
	PatientRelPct *float64 `json:"patientRelPct"` // отклонение медианы прибора от общей медианы, %
	Verdict       string   `json:"verdict"`
}

// QCReport — блок «Контроль качества» отчёта за период.
type QCReport struct {
	TestCode     string             `json:"testCode"`
	Monitored    bool               `json:"monitored"` // данные КК собираются только по тестам мониторинга
	From         string             `json:"from"`
	To           string             `json:"to"`
	EquipmentID  *int64             `json:"equipmentId"`
	ThresholdPct float64            `json:"thresholdPct"`
	Points       int                `json:"points"`
	RemovedN     int                `json:"removedN"`
	Summary      []QCSummaryEvalRow `json:"summary"`
	Days         []QCDay            `json:"days"`
	LotChanges   []QCLotChange      `json:"lotChanges"`
	Comparison   []QCCompareRow     `json:"comparison"`
}

// ReportQC — блок КК для отчёта: тест, период [from; to], необязательный прибор (фильтр отчёта), смещения пациентов
// по приборам выбранного пункта и порог сравнения (≤0 — по умолчанию).
func (s *Service) ReportQC(ctx context.Context, testCode, from, to string, eq *int64, patients []PatientEquipment,
	thresholdPct float64, rules []WestgardRule) (*QCReport, error) {
	if thresholdPct <= 0 {
		thresholdPct = DefaultQCCompareThresholdPct
	}
	out := &QCReport{TestCode: testCode, From: from, To: to, EquipmentID: eq, ThresholdPct: thresholdPct,
		Summary: []QCSummaryEvalRow{}, Days: []QCDay{}, LotChanges: []QCLotChange{}, Comparison: []QCCompareRow{}}
	ok, err := s.IsMonitoredTest(ctx, testCode)
	if err != nil || !ok {
		return out, err
	}
	out.Monitored = true
	link, err := s.QCLinkFor(ctx, testCode, from, to, rules)
	if err != nil {
		return nil, err
	}
	ev, err := s.EvaluatedQC(ctx, QCFilter{TestCode: testCode, From: from, To: to, EquipmentID: eq}, rules)
	if err != nil {
		return nil, err
	}
	match := func(id int64) bool { return eq == nil || *eq == id }
	for _, e := range ev {
		out.Points++
		if e.Removed {
			out.RemovedN++
		}
	}
	out.Summary = SummarizeQCEval(ev)
	for _, d := range link.Days {
		if match(d.EquipmentID) {
			out.Days = append(out.Days, d)
		}
	}
	for _, c := range link.LotChanges {
		if match(c.EquipmentID) {
			out.LotChanges = append(out.LotChanges, c)
		}
	}
	if eq != nil { // сравнение по отчёту одного прибора — только с его пациентами
		ps := []PatientEquipment{}
		for _, p := range patients {
			if p.EquipmentID == *eq {
				ps = append(ps, p)
			}
		}
		patients = ps
	}
	out.Comparison = CompareQCPatients(out.Summary, patients, thresholdPct)
	return out, nil
}

// CompareQCPatients сопоставляет приборы: смещение контроля относительно среднего по приборам (п.п.) и отклонение
// медианы пациентов прибора от общей медианы (%). Вердикт — при двух и более приборах с данными.
func CompareQCPatients(summary []QCSummaryEvalRow, patients []PatientEquipment, thr float64) []QCCompareRow {
	idx := map[int64]int{}
	rows := []QCCompareRow{}
	get := func(id int64, name string) *QCCompareRow {
		i, ok := idx[id]
		if !ok {
			i = len(rows)
			idx[id] = i
			rows = append(rows, QCCompareRow{EquipmentID: id, EquipmentName: name, QCStatus: QCStatusNoZ})
		}
		if rows[i].EquipmentName == "" {
			rows[i].EquipmentName = name
		}
		return &rows[i]
	}
	biasSum, zSum := map[int64]float64{}, map[int64]float64{}
	biasN, zN := map[int64]int{}, map[int64]int{}
	for _, r := range summary {
		c := get(r.EquipmentID, r.EquipmentName)
		c.QCN += r.N
		if r.N > 0 && r.Status != QCStatusNoZ {
			if c.QCStatus == QCStatusNoZ {
				c.QCStatus = QCStatusOK
			}
			c.QCStatus = worseQCStatus(c.QCStatus, r.Status)
		}
		if r.BiasPct != nil {
			biasSum[r.EquipmentID] += *r.BiasPct
			biasN[r.EquipmentID]++
		}
		if r.MeanZ != nil {
			zSum[r.EquipmentID] += *r.MeanZ
			zN[r.EquipmentID]++
		}
	}
	for _, p := range patients {
		if p.EquipmentID <= 0 { // наблюдения без прибора не сопоставить с контролем
			continue
		}
		c := get(p.EquipmentID, p.Label)
		c.PatientN = p.N
		if p.N > 0 {
			m := p.Median
			c.PatientMedian = &m
			c.PatientRelPct = p.MedianDiffPct
		}
	}
	var meanBias float64
	withQC := 0
	for i := range rows {
		id := rows[i].EquipmentID
		if n := biasN[id]; n > 0 {
			b := biasSum[id] / float64(n)
			rows[i].QCBiasPct = &b
			meanBias += b
			withQC++
		}
		if n := zN[id]; n > 0 {
			z := zSum[id] / float64(n)
			rows[i].QCMeanZ = &z
		}
	}
	if withQC > 0 {
		meanBias /= float64(withQC)
	}
	withPat := 0
	for _, r := range rows {
		if r.PatientRelPct != nil {
			withPat++
		}
	}
	for i := range rows {
		r := &rows[i]
		if r.QCBiasPct != nil && withQC >= 2 {
			rel := *r.QCBiasPct - meanBias
			r.QCRelPct = &rel
		}
		r.Verdict = compareVerdict(r, withQC, withPat, thr)
	}
	sort.Slice(rows, func(a, b int) bool {
		if rows[a].EquipmentName != rows[b].EquipmentName {
			return rows[a].EquipmentName < rows[b].EquipmentName
		}
		return rows[a].EquipmentID < rows[b].EquipmentID
	})
	return rows
}

func compareVerdict(r *QCCompareRow, withQC, withPat int, thr float64) string {
	switch {
	case r.QCBiasPct == nil:
		return QCCmpNoQC
	case r.PatientRelPct == nil:
		return QCCmpNoPatients
	case withQC < 2 || withPat < 2:
		return QCCmpSingle
	}
	q, p := *r.QCRelPct, *r.PatientRelPct
	qs, ps := math.Abs(q) >= thr, math.Abs(p) >= thr
	switch {
	case qs && ps && (q > 0) == (p > 0):
		return QCCmpConfirmed
	case qs && ps:
		return QCCmpOpposite
	case ps:
		return QCCmpPatientOnly
	case qs:
		return QCCmpQCOnly
	}
	return QCCmpNone
}
