package httpapi

import (
        "context"
        "net/http"
        "sort"
        "strconv"
        "strings"
        "time"

        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/auth"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/report"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/scheduler"
        "github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/settings"
)

// ---------- настройки ----------

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
        items, err := s.Settings.Public(r.Context())
        if err != nil {
                dbErr(w, err)
                return
        }
        writeJSON(w, http.StatusOK, items)
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
        var in map[string]string
        if err := readJSON(r, &in); err != nil {
                writeErr(w, http.StatusBadRequest, "bad_json")
                return
        }
        // Токен экспорта журнала меняется только через /api/admin/log-export/token/rotate.
        delete(in, "log_export_token")
        // Правила Вестгарда меняются только через PUT /api/qc/rules (с проверкой).
        delete(in, "qc_westgard_rules")
        // Час запуска заданий загрузки данных ЛИС — целое 0–23.
        for _, k := range scheduler.HourSettings {
                if v, ok := in[k]; ok {
                        if h, err := strconv.Atoi(strings.TrimSpace(v)); err != nil || h < 0 || h > 23 {
                                writeErr(w, http.StatusBadRequest, "bad_collect_hour")
                                return
                        }
                }
        }
        for k, lim := range map[string][2]int{"qc_max_gap_hours": {1, 720}, "reagent_photo_max_mb": {1, 50}} {
                if v, ok := in[k]; ok {
                        if n, err := strconv.Atoi(strings.TrimSpace(v)); err != nil || n < lim[0] || n > lim[1] {
                                writeErr(w, http.StatusBadRequest, "bad_"+k)
                                return
                        }
                }
        }
        if v, ok := in[scheduler.QCIntervalSetting]; ok {
                n, err := strconv.Atoi(strings.TrimSpace(v))
                if err != nil || (n != 0 && (n < scheduler.MinQCIntervalMin || n > scheduler.MaxQCIntervalMin)) {
                        writeErr(w, http.StatusBadRequest, "bad_"+scheduler.QCIntervalSetting)
                        return
                }
        }
        if err := s.Settings.Update(r.Context(), in); err != nil {
                if strings.HasPrefix(err.Error(), "unknown_setting") {
                        writeErr(w, http.StatusBadRequest, "unknown_setting")
                        return
                }
                dbErr(w, err)
                return
        }
        keys := make([]string, 0, len(in))
        for k := range in {
                keys = append(keys, k)
        }
        sort.Strings(keys)
        s.audit(r, "изменены системные настройки", "keys", strings.Join(keys, ","))
        if m, err := s.Settings.All(r.Context()); err == nil {
                s.Log.ApplySettings(m)
        }
        s.getSettings(w, r)
}

// formWithSaved объединяет значения формы (ещё не сохранённые) с сохранёнными настройками.
func (s *Server) formWithSaved(r *http.Request) (map[string]string, string, bool) {
        var in map[string]string
        if err := readJSON(r, &in); err != nil {
                in = map[string]string{}
        }
        saved, err := s.Settings.All(r.Context())
        if err != nil {
                return nil, "internal_error", false
        }
        return settings.Merge(saved, in), "", true
}

// testLIS — проверка соединения с API ЛИС (запрос вызывается только с бэкенда).
func (s *Server) testLIS(w http.ResponseWriter, r *http.Request) {
        m, code, ok := s.formWithSaved(r)
        if !ok {
                writeErr(w, http.StatusInternalServerError, code)
                return
        }
        cl, err := report.LISClient(m)
        if err != nil {
                writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
                return
        }
        ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
        defer cancel()
        start := time.Now()
        n, err := cl.Ping(ctx, strings.TrimSpace(m["lis_test_code"]))
        if err != nil {
                applog.Warn("lis", "проверка соединения с API ЛИС не прошла", "err", err)
                writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "lis_connection_failed", "details": err.Error()})
                return
        }
        out := map[string]any{"ok": true, "count": n, "elapsedMs": time.Since(start).Milliseconds()}
        // Дополнительно проверяем метод данных контроля качества (тот же адрес и ключ) по тестовому коду за последние 7 дней;
        // его ошибка не делает основную проверку неуспешной, а показывается отдельной строкой.
        if code := strings.TrimSpace(m["lis_test_code"]); code != "" {
                to := time.Now()
                pts, err := cl.FetchQC(ctx, strings.TrimSpace(m["lis_qc_method"]), code, to.AddDate(0, 0, -7), to)
                out["qcChecked"] = true
                out["qcOk"] = err == nil
                out["qcCount"] = len(pts)
                if err != nil {
                        applog.Warn("lis", "проверка метода контроля качества ЛИС не прошла", "err", err)
                        out["qcError"] = err.Error()
                }
        }
        writeJSON(w, http.StatusOK, out)
}

// testLDAP — проверка подключения и сервисной привязки к LDAP.
func (s *Server) testLDAP(w http.ResponseWriter, r *http.Request) {
        m, code, ok := s.formWithSaved(r)
        if !ok {
                writeErr(w, http.StatusInternalServerError, code)
                return
        }
        c := auth.LDAPConfigFrom(m)
        if c.Host == "" {
                writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "ldap_host_not_set"})
                return
        }
        start := time.Now()
        if err := auth.LDAPTest(c); err != nil {
                applog.Warn("ldap", "проверка соединения с LDAP не прошла", "host", c.Host, "err", err)
                writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "ldap_connection_failed", "details": err.Error()})
                return
        }
        writeJSON(w, http.StatusOK, map[string]any{"ok": true, "elapsedMs": time.Since(start).Milliseconds()})
}

// ---------- пользователи ----------

type userIn struct {
        Username    string `json:"username"`
        DisplayName string `json:"displayName"`
        Email       string `json:"email"`
        AuthSource  string `json:"authSource"`
        Password    string `json:"password"`
        Role        string `json:"role"`
        IsActive    *bool  `json:"isActive"`
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
        rows, err := s.DB.Query(r.Context(), `SELECT id, username, display_name, email, auth_source, role, is_active, is_protected, last_login_at, created_at
                FROM users ORDER BY lower(username)`)
        if err != nil {
                dbErr(w, err)
                return
        }
        defer rows.Close()
        out := []auth.User{}
        for rows.Next() {
                var u auth.User
                if err := rows.Scan(&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.AuthSource, &u.Role, &u.IsActive, &u.IsProtected, &u.LastLoginAt, &u.CreatedAt); err != nil {
                        dbErr(w, err)
                        return
                }
                out = append(out, u)
        }
        writeJSON(w, http.StatusOK, out)
}

func normUser(in *userIn) string {
        in.Username = strings.TrimSpace(in.Username)
        if in.AuthSource == "" {
                in.AuthSource = "local"
        }
        if in.Role == "" {
                in.Role = "user"
        }
        if in.AuthSource != "local" && in.AuthSource != "ldap" {
                return "bad_auth_source"
        }
        if in.Role != "admin" && in.Role != "user" {
                return "bad_role"
        }
        return ""
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
        var in userIn
        if err := readJSON(r, &in); err != nil {
                writeErr(w, http.StatusBadRequest, "bad_json")
                return
        }
        if e := normUser(&in); e != "" {
                writeErr(w, http.StatusBadRequest, e)
                return
        }
        if in.Username == "" {
                writeErr(w, http.StatusBadRequest, "username_required")
                return
        }
        var hash *string
        if in.AuthSource == "local" {
                if len(in.Password) < 8 {
                        writeErr(w, http.StatusBadRequest, "password_too_short")
                        return
                }
                h, err := auth.HashPassword(in.Password)
                if err != nil {
                        writeErr(w, http.StatusInternalServerError, "internal_error")
                        return
                }
                hash = &h
        }
        active := true
        if in.IsActive != nil {
                active = *in.IsActive
        }
        var id int64
        err := s.DB.QueryRow(r.Context(), `INSERT INTO users (username, display_name, email, auth_source, password_hash, role, is_active)
                VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, in.Username, in.DisplayName, in.Email, in.AuthSource, hash, in.Role, active).Scan(&id)
        if err != nil {
                dbErr(w, err)
                return
        }
        s.audit(r, "пользователь создан", "user", in.Username, "role", in.Role, "authSource", in.AuthSource)
        writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
        id, ok := idParam(r, "id")
        if !ok {
                writeErr(w, http.StatusBadRequest, "bad_id")
                return
        }
        var in userIn
        if err := readJSON(r, &in); err != nil {
                writeErr(w, http.StatusBadRequest, "bad_json")
                return
        }
        if e := normUser(&in); e != "" {
                writeErr(w, http.StatusBadRequest, e)
                return
        }
        cur, err := s.Auth.GetUser(r.Context(), id)
        if err != nil {
                dbErr(w, err)
                return
        }
        active := cur.IsActive
        if in.IsActive != nil {
                active = *in.IsActive
        }
        if cur.IsProtected && (in.Role != "admin" || !active) {
                writeErr(w, http.StatusConflict, "user_protected")
                return
        }
        if id == claims(r).UID && (in.Role != "admin" || !active) {
                writeErr(w, http.StatusConflict, "cannot_demote_self")
                return
        }
        _, err = s.DB.Exec(r.Context(), `UPDATE users SET display_name=$2, email=$3, role=$4, is_active=$5, updated_at=now() WHERE id=$1`,
                id, in.DisplayName, in.Email, in.Role, active)
        if err != nil {
                dbErr(w, err)
                return
        }
        if in.Password != "" {
                if cur.AuthSource != "local" {
                        writeErr(w, http.StatusBadRequest, "password_not_local")
                        return
                }
                if len(in.Password) < 8 {
                        writeErr(w, http.StatusBadRequest, "password_too_short")
                        return
                }
                h, err := auth.HashPassword(in.Password)
                if err != nil {
                        writeErr(w, http.StatusInternalServerError, "internal_error")
                        return
                }
                if _, err := s.DB.Exec(r.Context(), `UPDATE users SET password_hash=$2, updated_at=now() WHERE id=$1`, id, h); err != nil {
                        dbErr(w, err)
                        return
                }
        }
        s.audit(r, "пользователь изменён", "user", cur.Username, "role", in.Role, "active", active, "passwordChanged", in.Password != "")
        writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
        id, ok := idParam(r, "id")
        if !ok {
                writeErr(w, http.StatusBadRequest, "bad_id")
                return
        }
        cur, err := s.Auth.GetUser(r.Context(), id)
        if err != nil {
                dbErr(w, err)
                return
        }
        if cur.IsProtected {
                writeErr(w, http.StatusConflict, "user_protected")
                return
        }
        if id == claims(r).UID {
                writeErr(w, http.StatusConflict, "cannot_delete_self")
                return
        }
        if _, err := s.DB.Exec(r.Context(), `DELETE FROM users WHERE id=$1`, id); err != nil {
                dbErr(w, err)
                return
        }
        s.audit(r, "пользователь удалён", "user", cur.Username)
        writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
