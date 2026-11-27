package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/report"
)

type lisTestOut struct {
	LisID     int64  `json:"lisId"`
	Code      string `json:"code"`
	Name      string `json:"name"`
	Unit      string `json:"unit"`
	Removed   bool   `json:"removed"`
	InCatalog bool   `json:"inCatalog"`
}

// searchLisTests — поиск тестов в ЛИС по неполному коду или названию (метод get_lis_tests).
// Запрос к ЛИС выполняется только бэкендом, ключ передаётся в заголовке Authorization.
func (s *Server) searchLisTests(w http.ResponseWriter, r *http.Request) {
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	if utf8.RuneCountInString(search) < 2 {
		writeErr(w, http.StatusBadRequest, "search_too_short")
		return
	}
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
	items, err := cl.SearchTests(ctx, strings.TrimSpace(cfg["lis_tests_method"]), search)
	ev := applog.QueryEvent{UserID: uidPtr(r), Kind: "lis_tests", Params: map[string]any{"search": search}, Duration: time.Since(start), Success: err == nil, Rows: len(items)}
	if err != nil {
		ev.Error = err.Error()
		applog.RecordQuery(ev)
		noteErr(w, "lis", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "lis_request_failed", "details": err.Error()})
		return
	}
	applog.RecordQuery(ev)
	codes := make([]string, 0, len(items))
	for _, it := range items {
		codes = append(codes, it.Code)
	}
	inCat := map[string]bool{}
	if len(codes) > 0 {
		rows, err := s.DB.Query(r.Context(), `SELECT code FROM tests_catalog WHERE code = ANY($1)`, codes)
		if err != nil {
			dbErr(w, err)
			return
		}
		for rows.Next() {
			var c string
			if rows.Scan(&c) == nil {
				inCat[c] = true
			}
		}
		rows.Close()
	}
	out := make([]lisTestOut, 0, len(items))
	for _, it := range items {
		out = append(out, lisTestOut{LisID: it.ID, Code: it.Code, Name: strings.TrimSpace(it.Name),
			Unit: strings.TrimSpace(it.Unit), Removed: it.Removed != 0, InCatalog: inCat[it.Code]})
	}
	writeJSON(w, http.StatusOK, out)
}

type lisImportIn struct {
	Items []struct {
		LisID int64  `json:"lisId"`
		Code  string `json:"code"`
		Name  string `json:"name"`
		Unit  string `json:"unit"`
	} `json:"items"`
}

// importLisTests — добавление/обновление выбранных тестов ЛИС в справочнике (UPSERT по коду).
func (s *Server) importLisTests(w http.ResponseWriter, r *http.Request) {
	var in lisImportIn
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	if len(in.Items) == 0 {
		writeErr(w, http.StatusBadRequest, "nothing_selected")
		return
	}
	tx, err := s.DB.Begin(r.Context())
	if err != nil {
		dbErr(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	inserted, updated, skipped := 0, 0, 0
	for _, it := range in.Items {
		code, name, unit := strings.TrimSpace(it.Code), strings.TrimSpace(it.Name), strings.TrimSpace(it.Unit)
		if code == "" || name == "" {
			skipped++
			continue
		}
		var lisID any
		if it.LisID > 0 {
			lisID = it.LisID
		}
		var isInsert bool
		err := tx.QueryRow(r.Context(), `INSERT INTO tests_catalog (code, name, unit, lis_id) VALUES ($1,$2,$3,$4)
			ON CONFLICT (code) DO UPDATE SET name=EXCLUDED.name, unit=EXCLUDED.unit,
			lis_id=COALESCE(EXCLUDED.lis_id, tests_catalog.lis_id), updated_at=now()
			RETURNING (xmax = 0)`, code, name, unit, lisID).Scan(&isInsert)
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
