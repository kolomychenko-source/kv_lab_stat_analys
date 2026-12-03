package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// Персональные настройки интерфейса текущего пользователя: GET/PUT/DELETE /api/me/ui-prefs[/{key}].

const (
	uiPrefMaxValue = 64 << 10 // 64 КБ на одно значение
	uiPrefMaxKeys  = 500      // не больше ключей на пользователя
)

// uiPrefKeyRe — ключ: латиница, цифры, точка, дефис, подчёркивание, двоеточие; 1–100 символов.
var uiPrefKeyRe = regexp.MustCompile(`^[A-Za-z0-9._:\-]{1,100}$`)

func validUIPrefKey(k string) bool { return uiPrefKeyRe.MatchString(k) }

// validUIPrefValue проверяет размер и что тело — корректный JSON.
func validUIPrefValue(b []byte) (string, bool) {
	if len(b) == 0 {
		return "empty_value", false
	}
	if len(b) > uiPrefMaxValue {
		return "value_too_large", false
	}
	if !json.Valid(b) {
		return "bad_json", false
	}
	return "", true
}

func (s *Server) listUIPrefs(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(), `SELECT key, value FROM user_ui_prefs WHERE user_id=$1`, claims(r).UID)
	if err != nil {
		dbErr(w, err)
		return
	}
	defer rows.Close()
	out := map[string]json.RawMessage{}
	for rows.Next() {
		var k string
		var v []byte
		if err := rows.Scan(&k, &v); err != nil {
			dbErr(w, err)
			return
		}
		out[k] = v
	}
	if err := rows.Err(); err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getUIPref(w http.ResponseWriter, r *http.Request) {
	k := chi.URLParam(r, "key")
	if !validUIPrefKey(k) {
		writeErr(w, http.StatusBadRequest, "bad_key")
		return
	}
	var v []byte
	err := s.DB.QueryRow(r.Context(), `SELECT value FROM user_ui_prefs WHERE user_id=$1 AND key=$2`, claims(r).UID, k).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		dbErr(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(v)
}

func (s *Server) putUIPref(w http.ResponseWriter, r *http.Request) {
	k := chi.URLParam(r, "key")
	if !validUIPrefKey(k) {
		writeErr(w, http.StatusBadRequest, "bad_key")
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, uiPrefMaxValue+1))
	if err != nil && len(b) <= uiPrefMaxValue {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	if code, ok := validUIPrefValue(b); !ok {
		st := http.StatusBadRequest
		if code == "value_too_large" {
			st = http.StatusRequestEntityTooLarge
		}
		writeErr(w, st, code)
		return
	}
	uid := claims(r).UID
	var n int
	if err := s.DB.QueryRow(r.Context(), `SELECT count(*) FROM user_ui_prefs WHERE user_id=$1 AND key<>$2`, uid, k).Scan(&n); err != nil {
		dbErr(w, err)
		return
	}
	if n >= uiPrefMaxKeys {
		writeErr(w, http.StatusBadRequest, "too_many_prefs")
		return
	}
	if _, err := s.DB.Exec(r.Context(), `INSERT INTO user_ui_prefs (user_id, key, value) VALUES ($1,$2,$3::jsonb)
		ON CONFLICT (user_id, key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, uid, k, string(b)); err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deleteUIPref(w http.ResponseWriter, r *http.Request) {
	k := chi.URLParam(r, "key")
	if !validUIPrefKey(k) {
		writeErr(w, http.StatusBadRequest, "bad_key")
		return
	}
	if _, err := s.DB.Exec(r.Context(), `DELETE FROM user_ui_prefs WHERE user_id=$1 AND key=$2`, claims(r).UID, k); err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
