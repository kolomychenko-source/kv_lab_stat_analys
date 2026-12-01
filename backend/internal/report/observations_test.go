package report

import (
	"os"
	"testing"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
)

func TestToObservationsEquipment(t *testing.T) {
	body, err := os.ReadFile("../lis/testdata/kvapi_stats_31-01_equipment.json")
	if err != nil {
		t.Fatal(err)
	}
	resp, err := lis.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	obs := ToObservations(resp)
	if len(obs) != 12 || obs[0].Equipment != "Mindray Cl2000Bs800" || obs[0].EquipmentID != 102557306 || obs[0].NormLow != nil {
		t.Fatalf("bad obs[0]: %+v", obs[0])
	}
	// старый формат: analyzer без byEquipment — название есть, id нет
	old, err := lis.Parse([]byte(`{"count":1,"values":[{"requestDate":"2026-01-01T00:00:00","value":1,"analyzer":"A"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	o := ToObservations(old)
	if len(o) != 1 || o[0].Equipment != "A" || o[0].EquipmentID != 0 || o[0].Date != "2026-01-01" {
		t.Fatalf("bad old obs: %+v", o)
	}
}
