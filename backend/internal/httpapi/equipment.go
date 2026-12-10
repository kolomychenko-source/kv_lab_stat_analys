package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/report"
)

// equipmentItem — запись локального справочника анализаторов (таблица equipment_catalog).
type equipmentItem struct {
	ID             int64     `json:"id"`
	LisEquipmentID *int64    `json:"lisEquipmentId"`
	Code           string    `json:"code"`
	Name           string    `json:"name"`
	Alias          string    `json:"alias"`
	Model          string    `json:"model"`
	Producer       string    `json:"producer"`
	IsActive       bool      `json:"isActive"`
	Notes          string    `json:"notes"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// equipmentInput — тело POST/PUT /api/equipment (принимаются и snake_case-ключи is_active).
type equipmentInput struct {
	Code          string `json:"code"`
	Name          string `json:"name"`
	Alias         string `json:"alias"`
	Model         string `json:"model"`
	Producer      string `json:"producer"`
	IsActive      *bool  `json:"isActive"`
	IsActiveSnake *bool  `json:"is_active"`
	Notes         string `json:"notes"`
}

// equipmentFieldMax — ограничения длины полей справочника.
var equipmentFieldMax = map[string]int{"code": 64, "name": 255, "alias": 64, "model": 255, "producer": 255, "notes": 4000}

// normalize обрезает пробелы и проверяет поля; возвращает код ошибки ("" — ок) и признак активности.
func (in *equipmentInput) normalize() (string, bool) {
	for _, p := range []*string{&in.Code, &in.Name, &in.Alias, &in.Model, &in.Producer, &in.Notes} {
		*p = strings.TrimSpace(*p)
	}
	if in.Name == "" {
		return "name_required", false
	}
	for k, v := range map[string]string{"code": in.Code, "name": in.Name, "alias": in.Alias, "model": in.Model, "producer": in.Producer, "notes": in.Notes} {
		if len([]rune(v)) > equipmentFieldMax[k] {
			return "too_long", false
		}
	}
	active := true
	if in.IsActive != nil {
		active = *in.IsActive
	} else if in.IsActiveSnake != nil {
		active = *in.IsActiveSnake
	}
	return "", active
}

const equipmentCols = `id, lis_equipment_id, code, name, alias, model, producer, is_active, notes, created_at, updated_at`

// listEquipment — GET /api/equipment?search=&only_active=1|0 (по умолчанию 0 — все записи).
func (s *Server) listEquipment(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	where := []string{"TRUE"}
	args := []any{}
	if v := strings.TrimSpace(q.Get("search")); v != "" {
		args = append(args, "%"+escapeLike(v)+"%")
		where = append(where, `(name ILIKE $1 OR code ILIKE $1 OR alias ILIKE $1)`)
	}
	if q.Get("only_active") == "1" {
		where = append(where, "is_active")
	}
	rows, err := s.DB.Query(r.Context(), `SELECT `+equipmentCols+` FROM equipment_catalog WHERE `+strings.Join(where, " AND ")+
		` ORDER BY name, id`, args...)
	if err != nil {
		dbErr(w, err)
		return
	}
	defer rows.Close()
	out := []equipmentItem{}
	for rows.Next() {
		var e equipmentItem
		if err := rows.Scan(&e.ID, &e.LisEquipmentID, &e.Code, &e.Name, &e.Alias, &e.Model, &e.Producer, &e.IsActive, &e.Notes,
			&e.CreatedAt, &e.UpdatedAt); err != nil {
			dbErr(w, err)
			return
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// escapeLike экранирует спецсимволы шаблона LIKE (\ — символ экранирования по умолчанию в PostgreSQL).
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// createEquipment — POST /api/equipment.
func (s *Server) createEquipment(w http.ResponseWriter, r *http.Request) {
	var in equipmentInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	e, active := in.normalize()
	if e != "" {
		writeErr(w, http.StatusBadRequest, e)
		return
	}
	var id int64
	if err := s.DB.QueryRow(r.Context(), `INSERT INTO equipment_catalog (code, name, alias, model, producer, is_active, notes)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, in.Code, in.Name, in.Alias, in.Model, in.Producer, active, in.Notes).Scan(&id); err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]int64{"id": id})
}

// updateEquipment — PUT /api/equipment/{id}.
func (s *Server) updateEquipment(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	var in equipmentInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	e, active := in.normalize()
	if e != "" {
		writeErr(w, http.StatusBadRequest, e)
		return
	}
	ct, err := s.DB.Exec(r.Context(), `UPDATE equipment_catalog SET code=$2, name=$3, alias=$4, model=$5, producer=$6, is_active=$7,
		notes=$8, updated_at=now() WHERE id=$1`, id, in.Code, in.Name, in.Alias, in.Model, in.Producer, active, in.Notes)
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

// deleteEquipment — DELETE /api/equipment/{id} (запись удаляется из таблицы; импортированная из ЛИС
// вернётся при следующей синхронизации).
func (s *Server) deleteEquipment(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	ct, err := s.DB.Exec(r.Context(), `DELETE FROM equipment_catalog WHERE id=$1`, id)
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

// equipmentSyncResult — итог синхронизации справочника с ЛИС.
type equipmentSyncResult struct {
	Inserted int `json:"inserted"`
	Updated  int `json:"updated"`
	Skipped  int `json:"skipped"`
}

// syncEquipment — POST /api/equipment/sync: загрузка приборов из ЛИС (get_lis_equipment, все, включая неактивные)
// и UPSERT по lis_equipment_id. У существующих записей обновляются только code, name, model, producer;
// alias, notes и is_active не меняются. skipped — приборы без id и записи без изменений.
func (s *Server) syncEquipment(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.Settings.All(r.Context())
	if err != nil {
		dbErr(w, err)
		return
	}
	cl, err := report.LISClient(cfg)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	start := time.Now()
	items, err := cl.ListEquipment(ctx, strings.TrimSpace(cfg["lis_equipment_method"]), "", false)
	ev := applog.QueryEvent{UserID: uidPtr(r), Kind: "lis_equipment", Params: map[string]any{"sync": true},
		Duration: time.Since(start), Success: err == nil, Rows: len(items)}
	if err != nil {
		ev.Error = err.Error()
		applog.RecordQuery(ev)
		noteErr(w, "lis", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "lis_request_failed", "details": err.Error()})
		return
	}
	applog.RecordQuery(ev)
	res, err := s.upsertEquipment(r.Context(), items)
	if err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// upsertEquipment записывает приборы ЛИС в справочник в одной транзакции.
func (s *Server) upsertEquipment(ctx context.Context, items []lis.Equipment) (equipmentSyncResult, error) {
	var res equipmentSyncResult
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return res, err
	}
	defer tx.Rollback(ctx)
	seen := map[int64]bool{}
	for _, e := range items {
		name := strings.TrimSpace(e.Name)
		if e.ID <= 0 || seen[e.ID] {
			res.Skipped++
			continue
		}
		seen[e.ID] = true
		if name == "" {
			name = strings.TrimSpace(e.Code)
		}
		if name == "" {
			res.Skipped++
			continue
		}
		// inserted = (xmax = 0): новая строка; при конфликте без изменений RETURNING не возвращает строк.
		var inserted bool
		err := tx.QueryRow(ctx, `INSERT INTO equipment_catalog (lis_equipment_id, code, name, model, producer)
			VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (lis_equipment_id) WHERE lis_equipment_id IS NOT NULL DO UPDATE
			SET code=EXCLUDED.code, name=EXCLUDED.name, model=EXCLUDED.model, producer=EXCLUDED.producer, updated_at=now()
			WHERE (equipment_catalog.code, equipment_catalog.name, equipment_catalog.model, equipment_catalog.producer)
			      IS DISTINCT FROM (EXCLUDED.code, EXCLUDED.name, EXCLUDED.model, EXCLUDED.producer)
			RETURNING (xmax = 0)`, e.ID, strings.TrimSpace(e.Code), name, strings.TrimSpace(e.Model), strings.TrimSpace(e.Producer)).Scan(&inserted)
		switch {
		case isNoRows(err):
			res.Skipped++
		case err != nil:
			return res, err
		case inserted:
			res.Inserted++
		default:
			res.Updated++
		}
	}
	return res, tx.Commit(ctx)
}

func isNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }
