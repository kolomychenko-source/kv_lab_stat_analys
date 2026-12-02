package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// defaultPeriod — если период не задан, берутся последние 30 дней.
func defaultPeriod(q url.Values) url.Values {
	if q.Get("from") == "" && q.Get("to") == "" {
		q = cloneValues(q)
		q.Set("from", time.Now().AddDate(0, 0, -29).Format("2006-01-02"))
	}
	return q
}

func cloneValues(q url.Values) url.Values {
	out := url.Values{}
	for k, v := range q {
		out[k] = append([]string(nil), v...)
	}
	return out
}

func boolParam(v string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "yes":
		return true, true
	case "false", "0", "no":
		return false, true
	}
	return false, false
}

// ---------- входы ----------

type loginRow struct {
	ID         int64     `json:"id"`
	TS         time.Time `json:"ts"`
	Username   string    `json:"username"`
	UserID     *int64    `json:"userId"`
	Success    bool      `json:"success"`
	Reason     string    `json:"reason"`
	AuthSource string    `json:"authSource"`
	IP         string    `json:"ip"`
	UserAgent  string    `json:"userAgent"`
}

func (s *Server) loginWhere(q url.Values) (*sqlWhere, string) {
	wh := &sqlWhere{}
	if e := s.addPeriod(wh, q, "ts"); e != "" {
		return nil, e
	}
	if u := strings.TrimSpace(q.Get("username")); u != "" {
		wh.add("lower(username) = lower($%d)", u)
	}
	if b, ok := boolParam(q.Get("success")); ok {
		wh.add("success = $%d", b)
	}
	return wh, ""
}

// loginEvents — список попыток входа (фильтры: from, to, username, success; limit/offset).
func (s *Server) loginEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	wh, e := s.loginWhere(q)
	if e != "" {
		writeErr(w, http.StatusBadRequest, e)
		return
	}
	limit, offset := pageParams(q, 100, 1000)
	var total int
	if err := s.DB.QueryRow(r.Context(), `SELECT count(*) FROM login_events WHERE `+wh.sql(), wh.args...).Scan(&total); err != nil {
		dbErr(w, err)
		return
	}
	args := append(wh.args, limit, offset)
	rows, err := s.DB.Query(r.Context(), fmt.Sprintf(`SELECT id, ts, username, user_id, success, reason, auth_source, ip, user_agent
		FROM login_events WHERE %s ORDER BY ts DESC, id DESC LIMIT $%d OFFSET $%d`, wh.sql(), len(args)-1, len(args)), args...)
	if err != nil {
		dbErr(w, err)
		return
	}
	defer rows.Close()
	items := []loginRow{}
	for rows.Next() {
		var x loginRow
		if err := rows.Scan(&x.ID, &x.TS, &x.Username, &x.UserID, &x.Success, &x.Reason, &x.AuthSource, &x.IP, &x.UserAgent); err != nil {
			dbErr(w, err)
			return
		}
		items = append(items, x)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "limit": limit, "offset": offset})
}

// loginSummary — сводка входов: итоги, по дням, по пользователям, IP с неуспешными попытками.
func (s *Server) loginSummary(w http.ResponseWriter, r *http.Request) {
	q := defaultPeriod(r.URL.Query())
	wh, e := s.loginWhere(q)
	if e != "" {
		writeErr(w, http.StatusBadRequest, e)
		return
	}
	ctx := r.Context()
	cond := wh.sql()
	out := map[string]any{}
	var total, ok, failed, users int
	if err := s.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE success), count(*) FILTER (WHERE NOT success),
		count(DISTINCT lower(username)) FILTER (WHERE success) FROM login_events WHERE `+cond, wh.args...).Scan(&total, &ok, &failed, &users); err != nil {
		dbErr(w, err)
		return
	}
	out["total"], out["success"], out["failed"], out["uniqueUsers"] = total, ok, failed, users

	type day struct {
		Day     string `json:"day"`
		Success int    `json:"success"`
		Failed  int    `json:"failed"`
	}
	tzArgs := append(append([]any{}, wh.args...), s.tzName())
	tzP := "$" + strconv.Itoa(len(tzArgs))
	rows, err := s.DB.Query(ctx, `SELECT to_char(ts AT TIME ZONE `+tzP+`, 'YYYY-MM-DD') d, count(*) FILTER (WHERE success), count(*) FILTER (WHERE NOT success)
		FROM login_events WHERE `+cond+` GROUP BY d ORDER BY d`, tzArgs...)
	if err != nil {
		dbErr(w, err)
		return
	}
	days := []day{}
	for rows.Next() {
		var x day
		if err := rows.Scan(&x.Day, &x.Success, &x.Failed); err != nil {
			rows.Close()
			dbErr(w, err)
			return
		}
		days = append(days, x)
	}
	rows.Close()
	out["byDay"] = days

	type user struct {
		Username    string     `json:"username"`
		Success     int        `json:"success"`
		Failed      int        `json:"failed"`
		LastSuccess *time.Time `json:"lastSuccess"`
		LastFailure *time.Time `json:"lastFailure"`
		AuthSource  string     `json:"authSource"`
	}
	rows, err = s.DB.Query(ctx, `SELECT min(username), count(*) FILTER (WHERE success), count(*) FILTER (WHERE NOT success),
		max(ts) FILTER (WHERE success), max(ts) FILTER (WHERE NOT success), COALESCE(max(auth_source), '')
		FROM login_events WHERE `+cond+` GROUP BY lower(username) ORDER BY count(*) DESC LIMIT 100`, wh.args...)
	if err != nil {
		dbErr(w, err)
		return
	}
	byUser := []user{}
	for rows.Next() {
		var x user
		if err := rows.Scan(&x.Username, &x.Success, &x.Failed, &x.LastSuccess, &x.LastFailure, &x.AuthSource); err != nil {
			rows.Close()
			dbErr(w, err)
			return
		}
		byUser = append(byUser, x)
	}
	rows.Close()
	out["byUser"] = byUser

	type ipRow struct {
		IP     string `json:"ip"`
		Failed int    `json:"failed"`
	}
	rows, err = s.DB.Query(ctx, `SELECT ip, count(*) FROM login_events WHERE `+cond+` AND NOT success GROUP BY ip ORDER BY count(*) DESC LIMIT 20`, wh.args...)
	if err != nil {
		dbErr(w, err)
		return
	}
	ips := []ipRow{}
	for rows.Next() {
		var x ipRow
		if rows.Scan(&x.IP, &x.Failed) == nil {
			ips = append(ips, x)
		}
	}
	rows.Close()
	out["failedByIp"] = ips
	writeJSON(w, http.StatusOK, out)
}

// ---------- запросы ----------

var queryKinds = map[string]bool{"lis_stats": true, "lis_tests": true, "lis_equipment": true, "ri_study": true, "report_build": true, "report_rerun": true, "compare": true, "trend": true, "schedule": true, "monitoring": true}

type queryRow struct {
	ID         int64           `json:"id"`
	TS         time.Time       `json:"ts"`
	UserID     *int64          `json:"userId"`
	Username   string          `json:"username"`
	Kind       string          `json:"kind"`
	TestCode   string          `json:"testCode"`
	Params     json.RawMessage `json:"params"`
	DurationMs int64           `json:"durationMs"`
	Rows       int             `json:"rows"`
	Success    bool            `json:"success"`
	Error      string          `json:"error"`
}

func (s *Server) queryWhere(q url.Values) (*sqlWhere, string) {
	wh := &sqlWhere{}
	if e := s.addPeriod(wh, q, "e.ts"); e != "" {
		return nil, e
	}
	if kinds := splitList(q.Get("kind")); len(kinds) > 0 {
		for _, k := range kinds {
			if !queryKinds[k] {
				return nil, "bad_kind"
			}
		}
		wh.add("e.kind = ANY($%d)", kinds)
	}
	if v := strings.TrimSpace(q.Get("user_id")); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, "bad_user_id"
		}
		wh.add("e.user_id = $%d", id)
	}
	if v := strings.TrimSpace(q.Get("test_code")); v != "" {
		wh.add("e.test_code = $%d", v)
	}
	if b, ok := boolParam(q.Get("success")); ok {
		wh.add("e.success = $%d", b)
	}
	return wh, ""
}

// queryEvents — список событий построения запросов (фильтры: from, to, kind, user_id, test_code, success).
func (s *Server) queryEvents(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	wh, e := s.queryWhere(q)
	if e != "" {
		writeErr(w, http.StatusBadRequest, e)
		return
	}
	limit, offset := pageParams(q, 100, 1000)
	var total int
	if err := s.DB.QueryRow(r.Context(), `SELECT count(*) FROM query_events e WHERE `+wh.sql(), wh.args...).Scan(&total); err != nil {
		dbErr(w, err)
		return
	}
	args := append(wh.args, limit, offset)
	rows, err := s.DB.Query(r.Context(), fmt.Sprintf(`SELECT e.id, e.ts, e.user_id, COALESCE(u.username, ''), e.kind, e.test_code, e.params,
		e.duration_ms, e.rows, e.success, e.error
		FROM query_events e LEFT JOIN users u ON u.id = e.user_id
		WHERE %s ORDER BY e.ts DESC, e.id DESC LIMIT $%d OFFSET $%d`, wh.sql(), len(args)-1, len(args)), args...)
	if err != nil {
		dbErr(w, err)
		return
	}
	defer rows.Close()
	items := []queryRow{}
	for rows.Next() {
		var x queryRow
		if err := rows.Scan(&x.ID, &x.TS, &x.UserID, &x.Username, &x.Kind, &x.TestCode, &x.Params, &x.DurationMs, &x.Rows, &x.Success, &x.Error); err != nil {
			dbErr(w, err)
			return
		}
		items = append(items, x)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "limit": limit, "offset": offset})
}

type aggRow struct {
	Key   string  `json:"key"`
	Label string  `json:"label,omitempty"`
	Count int     `json:"count"`
	Fail  int     `json:"failed"`
	AvgMs float64 `json:"avgMs"`
	Rows  int64   `json:"rows"`
}

// querySummary — сводка: количество, средняя/p95 длительность, ошибки, по типам, по дням, топ тестов, по пользователям.
func (s *Server) querySummary(w http.ResponseWriter, r *http.Request) {
	q := defaultPeriod(r.URL.Query())
	wh, e := s.queryWhere(q)
	if e != "" {
		writeErr(w, http.StatusBadRequest, e)
		return
	}
	ctx := r.Context()
	cond := wh.sql()
	var total, failed int
	var avg, p95 float64
	var rowsSum int64
	if err := s.DB.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE NOT e.success), COALESCE(avg(e.duration_ms), 0),
		COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY e.duration_ms), 0), COALESCE(sum(e.rows), 0)
		FROM query_events e WHERE `+cond, wh.args...).Scan(&total, &failed, &avg, &p95, &rowsSum); err != nil {
		dbErr(w, err)
		return
	}
	agg := func(keyExpr, labelExpr, join, extra, order string, args []any) ([]aggRow, error) {
		rows, err := s.DB.Query(ctx, `SELECT `+keyExpr+` k, `+labelExpr+`, count(*), count(*) FILTER (WHERE NOT e.success),
			COALESCE(avg(e.duration_ms), 0), COALESCE(sum(e.rows), 0)
			FROM query_events e `+join+` WHERE `+cond+extra+` GROUP BY 1 ORDER BY `+order, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []aggRow{}
		for rows.Next() {
			var x aggRow
			if err := rows.Scan(&x.Key, &x.Label, &x.Count, &x.Fail, &x.AvgMs, &x.Rows); err != nil {
				return nil, err
			}
			out = append(out, x)
		}
		return out, rows.Err()
	}
	byKind, err := agg("e.kind", "''", "", "", "count(*) DESC", wh.args)
	if err != nil {
		dbErr(w, err)
		return
	}
	tzArgs := append(append([]any{}, wh.args...), s.tzName())
	byDay, err := agg("to_char(e.ts AT TIME ZONE $"+strconv.Itoa(len(tzArgs))+", 'YYYY-MM-DD')", "''", "", "", "1", tzArgs)
	if err != nil {
		dbErr(w, err)
		return
	}
	topTests, err := agg("e.test_code", "COALESCE(max(t.name), '')", "LEFT JOIN tests_catalog t ON t.code = e.test_code", " AND e.test_code <> ''", "count(*) DESC LIMIT 20", wh.args)
	if err != nil {
		dbErr(w, err)
		return
	}
	byUser, err := agg("COALESCE(e.user_id::text, '')", "COALESCE(max(u.username), '')", "LEFT JOIN users u ON u.id = e.user_id", "", "count(*) DESC LIMIT 50", wh.args)
	if err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"total": total, "failed": failed, "avgDurationMs": avg, "p95DurationMs": p95, "totalRows": rowsSum,
		"byKind": byKind, "byDay": byDay, "topTests": topTests, "byUser": byUser,
	})
}
