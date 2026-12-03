package monitoring

import "testing"


func sumRow(eq int64, name string, lvl int, bias, z float64, status string) QCSummaryEvalRow {
	return QCSummaryEvalRow{
		QCSummaryRow:    QCSummaryRow{EquipmentID: eq, EquipmentName: name, LevelRank: lvl, N: 10, BiasPct: fp(bias), MeanZ: fp(z)},
		QCViolationInfo: QCViolationInfo{Status: status},
	}
}

func TestCompareQCPatients(t *testing.T) {
	summary := []QCSummaryEvalRow{
		sumRow(1, "A", 1, 6, 1.2, QCStatusWarning), sumRow(1, "A", 2, 4, 1.0, QCStatusOK), // A: +5 %
		sumRow(2, "B", 1, 0, 0, QCStatusOK), sumRow(2, "B", 2, 0, 0, QCStatusOK), // B: 0 %
		sumRow(3, "C", 1, -1, -0.2, QCStatusReject), // C: −1 %
	}
	patients := []PatientEquipment{
		{EquipmentID: 1, Label: "A", N: 100, Median: 5.5, MedianDiffPct: fp(4)},
		{EquipmentID: 2, Label: "B", N: 100, Median: 5.0, MedianDiffPct: fp(-3)},
		{EquipmentID: 3, Label: "C", N: 100, Median: 5.2, MedianDiffPct: fp(0.5)},
		{EquipmentID: 4, Label: "D", N: 20, Median: 5.1, MedianDiffPct: fp(1)},
		{EquipmentID: 0, Label: "", N: 5, Median: 5, MedianDiffPct: fp(0)},
	}
	rows := CompareQCPatients(summary, patients, 2)
	if len(rows) != 4 {
		t.Fatalf("rows=%d", len(rows))
	}
	got := map[string]QCCompareRow{}
	for _, r := range rows {
		got[r.EquipmentName] = r
	}
	// среднее смещение по приборам: (5 + 0 − 1)/3 = 4/3
	a := got["A"]
	if a.QCRelPct == nil || *a.QCRelPct < 3.6 || *a.QCRelPct > 3.7 || a.Verdict != QCCmpConfirmed || a.QCStatus != QCStatusWarning {
		t.Fatalf("A=%+v rel=%v", a, *a.QCRelPct)
	}
	if b := got["B"]; b.Verdict != QCCmpPatientOnly { // контроль −1,33 (<2), пациенты −3
		t.Fatalf("B=%+v", b)
	}
	if c := got["C"]; c.Verdict != QCCmpQCOnly || c.QCStatus != QCStatusReject { // контроль −2,33, пациенты +0,5
		t.Fatalf("C=%+v", c)
	}
	if d := got["D"]; d.Verdict != QCCmpNoQC || d.QCStatus != QCStatusNoZ {
		t.Fatalf("D=%+v", d)
	}
}

func TestCompareQCPatientsSingleAndOpposite(t *testing.T) {
	one := CompareQCPatients([]QCSummaryEvalRow{sumRow(1, "A", 1, 5, 1, QCStatusOK)},
		[]PatientEquipment{{EquipmentID: 1, N: 10, Median: 1, MedianDiffPct: fp(0)}}, 2)
	if one[0].Verdict != QCCmpSingle || one[0].QCRelPct != nil {
		t.Fatalf("single=%+v", one[0])
	}
	two := CompareQCPatients([]QCSummaryEvalRow{sumRow(1, "A", 1, 5, 1, QCStatusOK), sumRow(2, "B", 1, -5, -1, QCStatusOK)},
		[]PatientEquipment{{EquipmentID: 1, N: 10, Median: 1, MedianDiffPct: fp(-3)}, {EquipmentID: 2, N: 10, Median: 1, MedianDiffPct: fp(3)}}, 2)
	for _, r := range two {
		if r.Verdict != QCCmpOpposite {
			t.Fatalf("opposite=%+v", r)
		}
	}
	none := CompareQCPatients([]QCSummaryEvalRow{sumRow(1, "A", 1, 1, 0.1, QCStatusOK), sumRow(2, "B", 1, 0, 0, QCStatusOK)},
		[]PatientEquipment{{EquipmentID: 1, N: 10, Median: 1, MedianDiffPct: fp(0.5)}}, 2)
	for _, r := range none {
		want := QCCmpSingle // пациенты только у одного прибора
		if r.EquipmentID == 2 {
			want = QCCmpNoPatients
		}
		if r.Verdict != want {
			t.Fatalf("none=%+v", r)
		}
	}
}
