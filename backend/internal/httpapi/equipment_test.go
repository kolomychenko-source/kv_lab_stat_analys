package httpapi

import "testing"

func TestEquipmentInputNormalize(t *testing.T) {
	f := false
	in := equipmentInput{Name: "  Mindray BS800 ", Code: " BS800 ", IsActiveSnake: &f}
	if e, active := in.normalize(); e != "" || active || in.Name != "Mindray BS800" || in.Code != "BS800" {
		t.Fatalf("normalize: %q %v %+v", e, active, in)
	}
	empty := equipmentInput{Name: "  "}
	if e, _ := empty.normalize(); e != "name_required" {
		t.Fatalf("ожидалось name_required, получено %q", e)
	}
	def := equipmentInput{Name: "X"}
	if _, active := def.normalize(); !active {
		t.Fatal("по умолчанию запись активна")
	}
	if got := escapeLike(`a%b_c\`); got != `a\%b\_c\\` {
		t.Fatalf("escapeLike: %q", got)
	}
}
