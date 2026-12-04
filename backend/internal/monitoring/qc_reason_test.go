package monitoring

import "testing"

func TestNormalizeQCReason(t *testing.T) {
	if r, c, err := NormalizeQCReason("  ", "x"); err != nil || r != "" || c != "" {
		t.Fatalf("пустая причина: %q %q %v", r, c, err)
	}
	if _, _, err := NormalizeQCReason("operator_error", " "); err != nil {
		t.Fatalf("operator_error: %v", err)
	}
	if _, _, err := NormalizeQCReason("bogus", ""); err == nil || err.Error() != "bad_reason" {
		t.Fatalf("ожидалась bad_reason: %v", err)
	}
	if _, _, err := NormalizeQCReason("other", ""); err == nil || err.Error() != "comment_required" {
		t.Fatalf("ожидалась comment_required: %v", err)
	}
	if _, c, err := NormalizeQCReason("other", " пролит контроль "); err != nil || c != "пролит контроль" {
		t.Fatalf("other с комментарием: %q %v", c, err)
	}
}

func TestEventInputEquipmentOnly(t *testing.T) {
	eq := int64(5)
	in := EventInput{EventType: EventRepair, EquipmentID: &eq, EventDate: "2026-12-01"}
	if err := in.Normalize(nil); err != nil {
		t.Fatalf("событие прибора без теста: %v", err)
	}
	in = EventInput{EventType: EventRepair, EventDate: "2026-12-01"}
	if err := in.Normalize(nil); err == nil || err.Error() != "test_code_required" {
		t.Fatalf("без теста и прибора: %v", err)
	}
	in = EventInput{EventType: "control_lot", TestCode: "A1"}
	if err := in.Normalize(nil); err != nil {
		t.Fatalf("control_lot: %v", err)
	}
}
