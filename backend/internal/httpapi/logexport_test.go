package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCheckLogExportToken(t *testing.T) {
	cases := []struct {
		name     string
		enabled  bool
		expected string
		got      string
		code     int
		err      string
	}{
		{"выключено", false, "tok", "tok", http.StatusForbidden, "log_export_disabled"},
		{"токен не задан", true, "", "x", http.StatusForbidden, "log_export_token_not_set"},
		{"нет токена", true, "tok", "", http.StatusUnauthorized, "log_export_token_required"},
		{"неверный токен", true, "tok", "tok2", http.StatusUnauthorized, "log_export_token_invalid"},
		{"верный токен", true, "tok", "tok", 0, ""},
	}
	for _, c := range cases {
		code, e := checkLogExportToken(c.enabled, c.expected, c.got)
		if code != c.code || e != c.err {
			t.Errorf("%s: получено (%d, %q), ожидалось (%d, %q)", c.name, code, e, c.code, c.err)
		}
	}
}

func TestExtractLogExportToken(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/api/v1/log-export/logs", nil)
	r.Header.Set("Authorization", "bearer  abc ")
	if got := extractLogExportToken(r); got != "abc" {
		t.Fatalf("Bearer: %q", got)
	}
	r = httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("X-Log-Export-Token", "xyz")
	if got := extractLogExportToken(r); got != "xyz" {
		t.Fatalf("X-Log-Export-Token: %q", got)
	}
	r = httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Basic Zm9vOmJhcg==")
	if got := extractLogExportToken(r); got != "" {
		t.Fatalf("Basic не должен считаться токеном: %q", got)
	}
	if tok, err := generateLogExportToken(); err != nil || len(tok) != 64 || strings.Trim(tok, "0123456789abcdef") != "" {
		t.Fatalf("generateLogExportToken: %q %v", tok, err)
	}
}

func TestParseLogExportQuery(t *testing.T) {
	q, e := parseLogExportQuery(url.Values{})
	if e != "" || q.Limit != logExportDefaultLimit || q.Days != logExportDefaultDays || q.DaysSet || q.Filter != "all" || q.Levels != nil {
		t.Fatalf("значения по умолчанию: %+v %q", q, e)
	}
	q, e = parseLogExportQuery(url.Values{"since_id": {"42"}, "limit": {"5000"}, "days": {"0"}})
	if e != "" || q.SinceID != 42 || q.Limit != logExportMaxLimit || q.Days != 1 || !q.DaysSet {
		t.Fatalf("ограничения: %+v %q", q, e)
	}
	q, _ = parseLogExportQuery(url.Values{"days": {"1000"}, "limit": {"0"}})
	if q.Days != logExportMaxDays || q.Limit != 1 {
		t.Fatalf("ограничения сверху/снизу: %+v", q)
	}
	q, _ = parseLogExportQuery(url.Values{"level": {"warn"}})
	if !reflect.DeepEqual(q.Levels, []string{"warning", "error", "critical"}) {
		t.Fatalf("один уровень = минимальный: %v", q.Levels)
	}
	q, _ = parseLogExportQuery(url.Values{"level": {"FATAL"}})
	if !reflect.DeepEqual(q.Levels, []string{"critical"}) {
		t.Fatalf("level=FATAL: %v", q.Levels)
	}
	q, _ = parseLogExportQuery(url.Values{"level": {"error,info"}})
	if !reflect.DeepEqual(q.Levels, []string{"error", "info"}) {
		t.Fatalf("список уровней: %v", q.Levels)
	}
	q, _ = parseLogExportQuery(url.Values{"filter": {"errors"}})
	if !reflect.DeepEqual(q.Levels, []string{"warning", "error", "critical"}) {
		t.Fatalf("filter=errors (WARN, ERROR, FATAL): %v", q.Levels)
	}
	for k, v := range map[string]string{"since_id": "-1", "limit": "abc", "days": "x", "offset": "-3", "filter": "zzz", "level": "loud"} {
		if _, e := parseLogExportQuery(url.Values{k: {v}}); e == "" {
			t.Errorf("%s=%s должен давать ошибку", k, v)
		}
	}
}

func TestLogExportResponseFormat(t *testing.T) {
	ts := time.Date(2026, 11, 27, 10, 0, 0, 0, time.UTC)
	uid := int64(7)
	rows := []logRow{
		{ID: 12, TS: ts, Level: "error", Module: "lis", Message: "ЛИС недоступна", Details: json.RawMessage(`{"code":502}`), UserID: &uid, Path: "/api/lis/tests", Status: 502},
		{ID: 11, TS: ts.Add(-time.Minute), Level: "info", Module: "system", Message: "сервер запущен"},
	}
	var logs []map[string]any
	for _, r := range rows {
		logs = append(logs, exportLogItem(r))
	}
	q, _ := parseLogExportQuery(url.Values{"since_id": {"10"}})
	b, err := json.Marshal(logExportResponse(map[string]any{"code": systemCode, "name": systemName, "instance": "test"}, q, nil, ts, 2, 12, logs))
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		System map[string]any   `json:"system"`
		To     string           `json:"to"`
		MaxID  int64            `json:"max_id"`
		Count  int              `json:"count"`
		Logs   []map[string]any `json:"logs"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	if out.System["code"] != systemCode || out.To != "2026-11-27T10:00:00Z" || out.MaxID != 12 || out.Count != 2 || len(out.Logs) != 2 {
		t.Fatalf("ответ: %s", b)
	}
	for _, k := range []string{"id", "created_at", "level", "module", "message", "context_json", "user_id"} {
		if _, ok := out.Logs[0][k]; !ok {
			t.Errorf("нет поля %q в записи", k)
		}
	}
	if out.Logs[0]["id"].(float64) != 12 || out.Logs[1]["id"].(float64) != 11 {
		t.Errorf("ожидался порядок newest-first: %v", out.Logs)
	}
	if out.Logs[0]["created_at"] != "2026-11-27T10:00:00Z" {
		t.Errorf("created_at: %v", out.Logs[0]["created_at"])
	}
	if out.Logs[0]["level"] != "ERROR" || out.Logs[1]["level"] != "INFO" {
		t.Errorf("уровни должны быть в формате контракта: %v / %v", out.Logs[0]["level"], out.Logs[1]["level"])
	}
	if c, ok := out.Logs[0]["context_json"].(map[string]any); !ok || c["code"].(float64) != 502 || c["path"] != "/api/lis/tests" {
		t.Errorf("context_json: %v", out.Logs[0]["context_json"])
	}
	if c, ok := out.Logs[1]["context_json"].(map[string]any); !ok || len(c) != 0 {
		t.Errorf("пустой context_json должен быть {}: %v", out.Logs[1]["context_json"])
	}
	if _, ok := out.Logs[1]["user_id"]; ok {
		t.Errorf("user_id без значения не должен выводиться")
	}
}

func TestExportLevel(t *testing.T) {
	for in, want := range map[string]string{"debug": "DEBUG", "info": "INFO", "warning": "WARN", "error": "ERROR", "critical": "FATAL"} {
		if got := exportLevel(in); got != want {
			t.Errorf("exportLevel(%q) = %q, ожидалось %q", in, got, want)
		}
	}
	if migrationName(3) != "00003_logs_and_stats.sql" {
		t.Errorf("migrationName(3) = %q", migrationName(3))
	}
}
