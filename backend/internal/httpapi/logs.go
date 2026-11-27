package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/settings"
)

// sqlWhere — построитель условий WHERE с позиционными параметрами.
type sqlWhere struct {
	conds []string
	args  []any
}

func (w *sqlWhere) add(cond string, v any) {
	w.args = append(w.args, v)
	w.conds = append(w.conds, fmt.Sprintf(cond, len(w.args)))
}

func (w *sqlWhere) sql() string {
	if len(w.conds) == 0 {
		return "TRUE"
	}
	return strings.Join(w.conds, " AND ")
}

// next — номер следующего параметра.
func (w *sqlWhere) next(v any) string {
	w.args = append(w.args, v)
	return "$" + strconv.Itoa(len(w.args))
}

// parseTimeParam принимает YYYY-MM-DD или RFC3339. endOfDay — для даты «по» берётся начало следующего дня.
func parseTimeParam(v string, loc *time.Location, endOfDay bool) (*time.Time, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil, nil
	}
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return &t, nil
	}
	t, err := time.ParseInLocation("2006-01-02", v, loc)
	if err != nil {
		return nil, err
	}
	if endOfDay {
		t = t.AddDate(0, 0, 1)
	}
	return &t, nil
}

func (s *Server) location() *time.Location {
	if s.TZ != "" {
		if l, err := time.LoadLocation(s.TZ); err == nil {
			return l
		}
	}
	return time.UTC
}

func (s *Server) tzName() string {
	if s.TZ == "" {
		return "UTC"
	}
	return s.TZ
}

// addPeriod добавляет условия по периоду (from/to); при ошибке возвращает код ошибки.
func (s *Server) addPeriod(w *sqlWhere, q url.Values, col string) string {
	from, err := parseTimeParam(q.Get("from"), s.location(), false)
	if err != nil {
		return "bad_from"
	}
	to, err := parseTimeParam(q.Get("to"), s.location(), true)
	if err != nil {
		return "bad_to"
	}
	if from != nil {
		w.add(col+" >= $%d", *from)
	}
	if to != nil {
		w.add(col+" < $%d", *to)
	}
	return ""
}

func pageParams(q url.Values, def, max int) (int, int) {
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	if limit <= 0 {
		limit = def
	}
	if limit > max {
		limit = max
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

func likeEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(s) + "%"
}

func splitList(v string) []string {
	var out []string
	for _, p := range strings.Split(v, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

type logRow struct {
	ID        int64           `json:"id"`
	TS        time.Time       `json:"ts"`
	Level     string          `json:"level"`
	Module    string          `json:"module"`
	Message   string          `json:"message"`
	Details   json.RawMessage `json:"details"`
	RequestID string          `json:"requestId"`
	UserID    *int64          `json:"userId"`
	Username  string          `json:"username"`
	Path      string          `json:"path"`
	Status    int             `json:"status"`
}

// listLogs — журнал событий/ошибок с фильтрами: level (список через запятую), min_level,
// module (список), from, to, q (поиск по тексту), limit, offset.
func (s *Server) listLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	wh := &sqlWhere{}
	if e := s.addPeriod(wh, q, "l.ts"); e != "" {
		writeErr(w, http.StatusBadRequest, e)
		return
	}
	if lv := splitList(q.Get("level")); len(lv) > 0 {
		norm := make([]string, 0, len(lv))
		for _, l := range lv {
			if n := applog.NormalizeLevel(l); n != "" {
				norm = append(norm, n)
			}
		}
		wh.add("l.level = ANY($%d)", norm)
	}
	if ml := applog.NormalizeLevel(q.Get("min_level")); ml != "" && q.Get("min_level") != "" {
		wh.add("l.level = ANY($%d)", applog.Levels[applog.Rank(ml):])
	}
	if mods := splitList(q.Get("module")); len(mods) > 0 {
		wh.add("l.module = ANY($%d)", mods)
	}
	if text := strings.TrimSpace(q.Get("q")); text != "" {
		p := wh.next(likeEscape(text))
		wh.conds = append(wh.conds, "(l.message ILIKE "+p+" OR l.details::text ILIKE "+p+" OR l.request_id = "+wh.next(text)+")")
	}
	limit, offset := pageParams(q, 100, 1000)
	var total int
	if err := s.DB.QueryRow(r.Context(), `SELECT count(*) FROM system_logs l WHERE `+wh.sql(), wh.args...).Scan(&total); err != nil {
		dbErr(w, err)
		return
	}
	args := append(wh.args, limit, offset)
	rows, err := s.DB.Query(r.Context(), fmt.Sprintf(`SELECT l.id, l.ts, l.level, l.module, l.message, l.details, l.request_id, l.user_id,
		COALESCE(u.username, ''), l.path, l.status
		FROM system_logs l LEFT JOIN users u ON u.id = l.user_id
		WHERE %s ORDER BY l.ts DESC, l.id DESC LIMIT $%d OFFSET $%d`, wh.sql(), len(args)-1, len(args)), args...)
	if err != nil {
		dbErr(w, err)
		return
	}
	defer rows.Close()
	items := []logRow{}
	for rows.Next() {
		var x logRow
		if err := rows.Scan(&x.ID, &x.TS, &x.Level, &x.Module, &x.Message, &x.Details, &x.RequestID, &x.UserID, &x.Username, &x.Path, &x.Status); err != nil {
			dbErr(w, err)
			return
		}
		items = append(items, x)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "limit": limit, "offset": offset})
}

// logsMeta — справочные данные для фильтров журнала.
func (s *Server) logsMeta(w http.ResponseWriter, r *http.Request) {
	mods := map[string]bool{}
	for _, m := range applog.Modules {
		mods[m] = true
	}
	rows, err := s.DB.Query(r.Context(), `SELECT DISTINCT module FROM system_logs WHERE ts > now() - interval '30 days'`)
	if err != nil {
		dbErr(w, err)
		return
	}
	for rows.Next() {
		var m string
		if rows.Scan(&m) == nil {
			mods[m] = true
		}
	}
	rows.Close()
	list := make([]string, 0, len(mods))
	for m := range mods {
		list = append(list, m)
	}
	sort.Strings(list)
	cfg, _ := s.Settings.All(r.Context())
	var counts struct {
		Total, Errors24h int64
	}
	_ = s.DB.QueryRow(r.Context(), `SELECT count(*), count(*) FILTER (WHERE level IN ('error','critical') AND ts > now() - interval '24 hours') FROM system_logs`).Scan(&counts.Total, &counts.Errors24h)
	writeJSON(w, http.StatusOK, map[string]any{
		"levels":             applog.Levels,
		"modules":            list,
		"retentionDays":      settings.Int(cfg, "log_retention_days", 30),
		"loginRetentionDays": settings.Int(cfg, "login_stats_retention_days", 90),
		"queryRetentionDays": settings.Int(cfg, "query_stats_retention_days", 90),
		"minLevel":           cfg["log_db_min_level"],
		"total":              counts.Total,
		"errors24h":          counts.Errors24h,
		"dropped":            s.Log.Dropped(),
	})
}

// clearLogs — DELETE /api/admin/logs: удаляет все записи журнала system_logs (таблица не партиционирована).
// После очистки в журнал пишется событие об очистке с указанием администратора.
func (s *Server) clearLogs(w http.ResponseWriter, r *http.Request) {
	ct, err := s.DB.Exec(r.Context(), `DELETE FROM system_logs`)
	if err != nil {
		dbErr(w, err)
		return
	}
	n := ct.RowsAffected()
	var uid *int64
	by := ""
	if c := claims(r); c != nil {
		id := c.UID
		uid, by = &id, c.Subject
	}
	applog.Write(applog.Entry{Level: applog.LevelWarning, Module: "admin", UserID: uid, Path: r.URL.Path,
		Message: fmt.Sprintf("журнал очищен пользователем %s", by), Details: map[string]any{"deleted": n, "by": by}})
	writeJSON(w, http.StatusOK, map[string]any{"deleted": n})
}
