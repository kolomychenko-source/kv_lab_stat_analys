package httpapi

import (
	"encoding/csv"
	"io"
	"net/http"
	"strings"
	"time"
)

// ---------- справочник тестов ----------

type testItem struct {
	ID          int64     `json:"id"`
	Code        string    `json:"code"`
	Name        string    `json:"name"`
	Unit        string    `json:"unit"`
	Description string    `json:"description"`
	IsActive    bool      `json:"isActive"`
	CreatedAt   time.Time `json:"createdAt"`
}

func (s *Server) listTests(w http.ResponseWriter, r *http.Request) {
	q := `SELECT id, code, name, unit, description, is_active, created_at FROM tests_catalog`
	args := []any{}
	if r.URL.Query().Get("active") == "true" {
		q += ` WHERE is_active = TRUE`
	}
	q += ` ORDER BY code`
	rows, err := s.DB.Query(r.Context(), q, args...)
	if err != nil {
		dbErr(w, err)
		return
	}
	defer rows.Close()
	out := []testItem{}
	for rows.Next() {
		var t testItem
		if err := rows.Scan(&t.ID, &t.Code, &t.Name, &t.Unit, &t.Description, &t.IsActive, &t.CreatedAt); err != nil {
			dbErr(w, err)
			return
		}
		out = append(out, t)
	}
	writeJSON(w, http.StatusOK, out)
}

func validTest(t *testItem) string {
	t.Code = strings.TrimSpace(t.Code)
	t.Name = strings.TrimSpace(t.Name)
	t.Unit = strings.TrimSpace(t.Unit)
	if t.Code == "" {
		return "code_required"
	}
	if t.Name == "" {
		return "name_required"
	}
	return ""
}

func (s *Server) createTest(w http.ResponseWriter, r *http.Request) {
	t := testItem{IsActive: true}
	if err := readJSON(r, &t); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	if e := validTest(&t); e != "" {
		writeErr(w, http.StatusBadRequest, e)
		return
	}
	err := s.DB.QueryRow(r.Context(), `INSERT INTO tests_catalog (code, name, unit, description, is_active)
		VALUES ($1,$2,$3,$4,$5) RETURNING id`, t.Code, t.Name, t.Unit, t.Description, t.IsActive).Scan(&t.ID)
	if err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": t.ID})
}

func (s *Server) updateTest(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	var t testItem
	if err := readJSON(r, &t); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	if e := validTest(&t); e != "" {
		writeErr(w, http.StatusBadRequest, e)
		return
	}
	ct, err := s.DB.Exec(r.Context(), `UPDATE tests_catalog SET code=$2, name=$3, unit=$4, description=$5, is_active=$6, updated_at=now()
		WHERE id=$1`, id, t.Code, t.Name, t.Unit, t.Description, t.IsActive)
	if err != nil {
		dbErr(w, err)
		return
	}
	if ct.RowsAffected() == 0 {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deleteTest(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	ct, err := s.DB.Exec(r.Context(), `DELETE FROM tests_catalog WHERE id=$1`, id)
	if err != nil {
		dbErr(w, err) // 23503 → in_use (используется в расписании)
		return
	}
	if ct.RowsAffected() == 0 {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// importTests принимает CSV (text/csv или JSON {"csv": "..."}) со строками code;name;unit (разделитель ; или ,).
// Существующие коды обновляются (UPSERT).
func (s *Server) importTests(w http.ResponseWriter, r *http.Request) {
	var raw string
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		var in struct {
			CSV string `json:"csv"`
		}
		if err := readJSON(r, &in); err != nil {
			writeErr(w, http.StatusBadRequest, "bad_json")
			return
		}
		raw = in.CSV
	} else {
		b, err := io.ReadAll(io.LimitReader(r.Body, 5<<20))
		if err != nil {
			writeErr(w, http.StatusBadRequest, "bad_body")
			return
		}
		raw = string(b)
	}
	raw = strings.TrimPrefix(raw, "\ufeff")
	sep := ';'
	if first, _, _ := strings.Cut(raw, "\n"); !strings.Contains(first, ";") && strings.Contains(first, ",") {
		sep = ','
	}
	cr := csv.NewReader(strings.NewReader(raw))
	cr.Comma = sep
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	recs, err := cr.ReadAll()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "bad_csv")
		return
	}
	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		dbErr(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	inserted, updated, skipped := 0, 0, 0
	for i, rec := range recs {
		if len(rec) < 2 {
			skipped++
			continue
		}
		code, name := strings.TrimSpace(rec[0]), strings.TrimSpace(rec[1])
		unit := ""
		if len(rec) > 2 {
			unit = strings.TrimSpace(rec[2])
		}
		if i == 0 && strings.EqualFold(code, "code") {
			continue // заголовок
		}
		if code == "" || name == "" {
			skipped++
			continue
		}
		var isInsert bool
		err := tx.QueryRow(r.Context(), `INSERT INTO tests_catalog (code, name, unit) VALUES ($1,$2,$3)
			ON CONFLICT (code) DO UPDATE SET name=EXCLUDED.name, unit=EXCLUDED.unit, updated_at=now()
			RETURNING (xmax = 0)`, code, name, unit).Scan(&isInsert)
		if err != nil {
			dbErr(w, err)
			return
		}
		if isInsert {
			inserted++
		} else {
			updated++
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"inserted": inserted, "updated": updated, "skipped": skipped})
}

// ---------- справочник возрастных диапазонов ----------

type ageRange struct {
	ID        int64  `json:"id"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	AgeFrom   int    `json:"ageFrom"`
	AgeTo     int    `json:"ageTo"`
	SortOrder int    `json:"sortOrder"`
	IsActive  bool   `json:"isActive"`
}

func (s *Server) listAgeRanges(w http.ResponseWriter, r *http.Request) {
	q := `SELECT id, code, name, age_from, age_to, sort_order, is_active FROM age_ranges`
	if r.URL.Query().Get("active") == "true" {
		q += ` WHERE is_active = TRUE`
	}
	q += ` ORDER BY sort_order, age_from`
	rows, err := s.DB.Query(r.Context(), q)
	if err != nil {
		dbErr(w, err)
		return
	}
	defer rows.Close()
	out := []ageRange{}
	for rows.Next() {
		var a ageRange
		if err := rows.Scan(&a.ID, &a.Code, &a.Name, &a.AgeFrom, &a.AgeTo, &a.SortOrder, &a.IsActive); err != nil {
			dbErr(w, err)
			return
		}
		out = append(out, a)
	}
	writeJSON(w, http.StatusOK, out)
}

func validAge(a *ageRange) string {
	a.Code = strings.TrimSpace(a.Code)
	a.Name = strings.TrimSpace(a.Name)
	if a.Code == "" {
		return "code_required"
	}
	if a.Name == "" {
		return "name_required"
	}
	if a.AgeFrom < 0 || a.AgeTo < a.AgeFrom || a.AgeTo > 150 {
		return "bad_age_range"
	}
	return ""
}

func (s *Server) createAgeRange(w http.ResponseWriter, r *http.Request) {
	a := ageRange{IsActive: true}
	if err := readJSON(r, &a); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	if e := validAge(&a); e != "" {
		writeErr(w, http.StatusBadRequest, e)
		return
	}
	err := s.DB.QueryRow(r.Context(), `INSERT INTO age_ranges (code, name, age_from, age_to, sort_order, is_active)
		VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`, a.Code, a.Name, a.AgeFrom, a.AgeTo, a.SortOrder, a.IsActive).Scan(&a.ID)
	if err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": a.ID})
}

func (s *Server) updateAgeRange(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	var a ageRange
	if err := readJSON(r, &a); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	if e := validAge(&a); e != "" {
		writeErr(w, http.StatusBadRequest, e)
		return
	}
	ct, err := s.DB.Exec(r.Context(), `UPDATE age_ranges SET code=$2, name=$3, age_from=$4, age_to=$5, sort_order=$6, is_active=$7, updated_at=now()
		WHERE id=$1`, id, a.Code, a.Name, a.AgeFrom, a.AgeTo, a.SortOrder, a.IsActive)
	if err != nil {
		dbErr(w, err)
		return
	}
	if ct.RowsAffected() == 0 {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deleteAgeRange(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	var used int
	_ = s.DB.QueryRow(r.Context(), `SELECT count(*) FROM schedules WHERE $1 = ANY(age_range_ids)`, id).Scan(&used)
	if used > 0 {
		writeErr(w, http.StatusConflict, "in_use")
		return
	}
	ct, err := s.DB.Exec(r.Context(), `DELETE FROM age_ranges WHERE id=$1`, id)
	if err != nil {
		dbErr(w, err)
		return
	}
	if ct.RowsAffected() == 0 {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
