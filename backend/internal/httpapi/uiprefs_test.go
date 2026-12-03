package httpapi

import (
	"strings"
	"testing"
)

func TestValidUIPrefKey(t *testing.T) {
	for _, k := range []string{"table.monitoring.alerts", "a", "page:monitoring.showInfo", "x-y_z"} {
		if !validUIPrefKey(k) {
			t.Errorf("%q должен быть допустим", k)
		}
	}
	for _, k := range []string{"", "с кириллицей", "a/b", "a b", strings.Repeat("k", 101), "../x"} {
		if validUIPrefKey(k) {
			t.Errorf("%q должен быть отклонён", k)
		}
	}
}

func TestValidUIPrefValue(t *testing.T) {
	if _, ok := validUIPrefValue([]byte(`{"hidden":["a"],"sort":null}`)); !ok {
		t.Fatal("корректный JSON отклонён")
	}
	if c, ok := validUIPrefValue([]byte(`{bad`)); ok || c != "bad_json" {
		t.Fatalf("плохой JSON: %s", c)
	}
	if c, ok := validUIPrefValue(nil); ok || c != "empty_value" {
		t.Fatalf("пусто: %s", c)
	}
	big := `"` + strings.Repeat("x", uiPrefMaxValue) + `"`
	if c, ok := validUIPrefValue([]byte(big)); ok || c != "value_too_large" {
		t.Fatalf("большое значение: %s", c)
	}
}
