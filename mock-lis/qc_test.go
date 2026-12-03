package main

import (
	"encoding/json"
	"testing"
)

func TestQCData(t *testing.T) {
	h := handler("")
	if rec := get(t, h, "/api/v1/query?method=get_lis_qc_data&DateFrom=01.12.2026&DateTo=02.12.2026&TestCode=", "k"); rec.Code != 400 {
		t.Fatalf("без TestCode ожидался 400, получено %d", rec.Code)
	}
	var resp struct {
		Data []qcPoint `json:"data"`
	}
	url := "/api/v1/query?method=get_lis_qc_data&DateFrom=01.12.2026&DateTo=03.12.2026&TestCode=15-CHOL"
	if err := json.Unmarshal(get(t, h, url, "k").Body.Bytes(), &resp); err != nil || len(resp.Data) == 0 {
		t.Fatalf("ответ QC: %v, точек %d", err, len(resp.Data))
	}
	// Детерминированность и уникальность QCPointId.
	var again struct {
		Data []qcPoint `json:"data"`
	}
	_ = json.Unmarshal(get(t, h, url, "k").Body.Bytes(), &again)
	if len(again.Data) != len(resp.Data) || again.Data[0] != resp.Data[0] {
		t.Fatal("данные QC не детерминированы")
	}
	ids := map[string]bool{}
	levels := map[string]bool{}
	for _, p := range resp.Data {
		if ids[p.QCPointID] {
			t.Fatalf("повтор QCPointId %s", p.QCPointID)
		}
		ids[p.QCPointID] = true
		levels[p.LevelRank] = true
		if p.TestCode != "15-CHOL" || p.TargetSD <= 0 || p.EquipmentID == "" {
			t.Fatalf("некорректная точка: %+v", p)
		}
	}
	// QCPointId не пересекаются между тестами.
	var other struct {
		Data []qcPoint `json:"data"`
	}
	_ = json.Unmarshal(get(t, h, "/api/v1/query?method=get_lis_qc_data&DateFrom=01.12.2026&DateTo=03.12.2026&TestCode=10-D", "k").Body.Bytes(), &other)
	for _, p := range other.Data {
		if ids[p.QCPointID] {
			t.Fatalf("QCPointId %s повторяется в другом тесте", p.QCPointID)
		}
	}
	if !levels["1"] || !levels["2"] {
		t.Fatalf("ожидались уровни 1 и 2: %v", levels)
	}
	// Фильтр по прибору и формат даты yyyy-MM-dd.
	var one struct {
		Data []qcPoint `json:"data"`
	}
	_ = json.Unmarshal(get(t, h, "/api/v1/query?method=get_lis_qc_data&DateFrom=2026-12-01&DateTo=2026-12-01&TestCode=15-CHOL&EquipmentId=67097919", "k").Body.Bytes(), &one)
	if len(one.Data) == 0 {
		t.Fatal("нет точек по прибору")
	}
	for _, p := range one.Data {
		if p.EquipmentID != "67097919" {
			t.Fatalf("фильтр по прибору не сработал: %s", p.EquipmentID)
		}
	}
}
