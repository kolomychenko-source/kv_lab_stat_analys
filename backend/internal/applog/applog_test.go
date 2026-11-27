package applog

import "testing"

func TestNormalizeLevel(t *testing.T) {
	for in, want := range map[string]string{"WARN": "warning", "fatal": "critical", "": "info", "trace": "debug", "bogus": ""} {
		if got := NormalizeLevel(in); got != want {
			t.Errorf("NormalizeLevel(%q) = %q, ожидалось %q", in, got, want)
		}
	}
	if Rank(LevelError) <= Rank(LevelWarning) {
		t.Fatal("error должен быть важнее warning")
	}
}

func TestNilLoggerSafe(t *testing.T) {
	var l *Logger
	l.Write(Entry{Level: LevelError, Module: "system", Message: "тест"})
	l.RecordLogin(LoginEvent{})
	l.RecordQuery(QueryEvent{})
	if l.Dropped() != 0 {
		t.Fatal("dropped")
	}
	l.Close(0)
}

func TestKV(t *testing.T) {
	m := KV("a", 1, "b")
	if m["a"] != 1 {
		t.Fatalf("KV: %v", m)
	}
}
