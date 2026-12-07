package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/monitoring"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/reagents"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/settings"
)

// photoMimes — допустимые форматы фото реагентов.
var photoMimes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true}

// reagentsRouter — /api/reagents (внутри requireAuth). Регистрация доступна всем пользователям
// (веб и мобильное приложение с JWT); удаление — администратору или автору; UDF-поля — администратору.
func (s *Server) reagentsRouter() http.Handler {
	r := chi.NewRouter()
	r.Get("/", s.rgList)
	r.Post("/", s.rgCreate)
	r.Get("/check", s.rgCheck)
	r.Get("/udf-fields", s.rgUDFList)
	r.Get("/photos/{id}", s.rgPhoto)
	r.Delete("/photos/{id}", s.rgDeletePhoto)
	r.Get("/{id}", s.rgGet)
	r.Delete("/{id}", s.rgDelete)
	r.Post("/{id}/photos", s.rgAddPhoto)
	r.Group(func(r chi.Router) {
		r.Use(s.requireAdmin)
		r.Post("/udf-fields", s.rgUDFSave)
		r.Put("/udf-fields/{id}", s.rgUDFSave)
		r.Delete("/udf-fields/{id}", s.rgUDFDelete)
	})
	return r
}

func (s *Server) rg() *reagents.Store { return s.reag }

func rgErr(w http.ResponseWriter, err error) {
	if errors.Is(err, reagents.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	dbErr(w, err)
}

func (s *Server) rgList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := reagents.Filter{TestCode: strings.TrimSpace(q.Get("test_code")), Lot: strings.TrimSpace(q.Get("lot")),
		From: q.Get("from"), To: q.Get("to")}
	if v := q.Get("equipment_id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			writeErr(w, http.StatusBadRequest, "bad_equipment")
			return
		}
		f.EquipmentID = &id
	}
	for _, d := range []string{f.From, f.To} {
		if d != "" {
			if _, err := time.Parse("2006-01-02", d); err != nil {
				writeErr(w, http.StatusBadRequest, "bad_date")
				return
			}
		}
	}
	if v := q.Get("limit"); v != "" {
		f.Limit, _ = strconv.Atoi(v)
	}
	list, err := s.rg().List(r.Context(), f)
	if err != nil {
		rgErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) rgGet(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	l, err := s.rg().Get(r.Context(), id)
	if err != nil {
		rgErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

// rgAnalysis — предыдущая регистрация, признак смены лота, проверка склада и предупреждения.
type rgAnalysis struct {
	Prev       *reagents.Lot         `json:"previous"`
	LotChanged bool                  `json:"lotChanged"`
	Stock      *reagents.StockResult `json:"stockCheck"`
	Warnings   []string              `json:"warnings"`
	stockJSON  json.RawMessage
}

func (s *Server) rgAnalyze(ctx context.Context, in reagents.LotInput, exclude int64, now time.Time) (*rgAnalysis, error) {
	a := &rgAnalysis{Warnings: []string{}}
	prev, err := s.rg().Previous(ctx, in.EquipmentID, in.TestCode, in.ManufacturerArticle, in.ReagentName, *in.OpenedAt, exclude)
	if err != nil {
		return nil, err
	}
	a.Prev = prev
	switch {
	case prev == nil:
		a.Warnings = append(a.Warnings, "first_registration")
	case !strings.EqualFold(strings.TrimSpace(prev.LotNo), in.LotNo):
		a.LotChanged = true
		a.Warnings = append(a.Warnings, "lot_changed")
	}
	if a.LotChanged {
		cfg, err := s.Settings.All(ctx)
		if err != nil {
			return nil, err
		}
		if sc := reagents.StockConfigFrom(cfg); sc.Enabled {
			res := reagents.CheckStock(ctx, sc, reagents.StockQuery{Lot: prev.LotNo, Article: in.ManufacturerArticle,
				ReagentName: in.ReagentName, EquipmentID: in.EquipmentID}, nil)
			a.Stock = &res
			a.stockJSON, _ = json.Marshal(res)
			switch {
			case res.Status == "error":
				applog.Warn("reagents", "проверка склада не прошла", "err", res.Error)
				a.Warnings = append(a.Warnings, "stock_check_error")
			case res.Available:
				a.Warnings = append(a.Warnings, "prev_lot_in_stock")
			}
		}
	}
	if in.ExpiryDate != "" {
		loc := s.location()
		exp, _ := time.ParseInLocation("2006-01-02", in.ExpiryDate, loc)
		day := time.Date(now.In(loc).Year(), now.In(loc).Month(), now.In(loc).Day(), 0, 0, 0, 0, loc)
		switch {
		case exp.Before(day):
			a.Warnings = append(a.Warnings, "expired")
		case exp.Before(day.AddDate(0, 0, reagents.ExpirySoonDays+1)):
			a.Warnings = append(a.Warnings, "expiry_soon")
		}
	}
	return a, nil
}

// rgCheck — GET /api/reagents/check: предпросмотр перед регистрацией (без сохранения).
func (s *Server) rgCheck(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	eq, _ := strconv.ParseInt(q.Get("equipment_id"), 10, 64)
	in := reagents.LotInput{EquipmentID: eq, TestCode: q.Get("test_code"), ReagentName: q.Get("reagent_name"),
		ManufacturerArticle: q.Get("article"), LotNo: q.Get("lot"), ExpiryDate: q.Get("expiry_date")}
	now := time.Now()
	// UDF при предпросмотре не проверяются.
	if err := in.Normalize(nil, now); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	a, err := s.rgAnalyze(r.Context(), in, 0, now)
	if err != nil {
		rgErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (s *Server) rgCreate(w http.ResponseWriter, r *http.Request) {
	var in reagents.LotInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	ctx := r.Context()
	fields, err := s.rg().UDFFields(ctx, true)
	if err != nil {
		rgErr(w, err)
		return
	}
	now := time.Now()
	if err := in.Normalize(fields, now); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	a, err := s.rgAnalyze(ctx, in, 0, now)
	if err != nil {
		rgErr(w, err)
		return
	}
	uid := claims(r).UID
	id, err := s.rg().Create(ctx, in, a.Prev, a.stockJSON, &uid)
	if err != nil {
		rgErr(w, err)
		return
	}
	// Автособытие на графиках мониторинга и контроля качества.
	if s.Monitoring != nil {
		typ := monitoring.EventReagentOpen
		if a.LotChanged {
			typ = monitoring.EventReagentLot
		}
		eq := in.EquipmentID
		at := *in.OpenedAt
		ev := monitoring.EventInput{TestCode: in.TestCode, EquipmentID: &eq, EventAt: &at, EventType: typ, Lot: in.LotNo,
			Description: rgEventText(in, a), Source: "system"}
		if evID, _, err := s.createEvent(ctx, ev, &uid); err != nil {
			applog.Warn("reagents", "не удалось создать событие по реагенту", "lot", id, "err", err)
		} else if err := s.rg().SetEvent(ctx, id, evID); err != nil {
			applog.Warn("reagents", "не удалось связать событие с реагентом", "lot", id, "err", err)
		}
	}
	s.audit(r, "зарегистрировано вскрытие реагента", "id", id, "equipment", in.EquipmentID, "test", in.TestCode,
		"lot", in.LotNo, "lotChanged", a.LotChanged, "source", in.Source)
	l, err := s.rg().Get(ctx, id)
	if err != nil {
		rgErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"lot": l, "warnings": a.Warnings, "previous": a.Prev, "stockCheck": a.Stock})
}

// rgEventText — описание автособытия (хранится в реестре событий как текст).
func rgEventText(in reagents.LotInput, a *rgAnalysis) string {
	name := in.ReagentName
	if name == "" {
		name = in.ManufacturerArticle
	}
	parts := []string{fmt.Sprintf("Реагент %s, лот %s", name, in.LotNo)}
	if a.LotChanged && a.Prev != nil {
		parts = append(parts, "предыдущий лот "+a.Prev.LotNo)
	}
	if in.PackageNo != "" {
		parts = append(parts, "упаковка "+in.PackageNo)
	}
	if a.Stock != nil && a.Stock.Status == "ok" && a.Stock.Available {
		parts = append(parts, "на складе остались упаковки предыдущего лота")
	}
	return strings.Join(parts, "; ")
}

// canEditLot — администратор или автор регистрации.
func canEditLot(r *http.Request, l *reagents.Lot) bool {
	c := claims(r)
	return c.Role == "admin" || (l.CreatedBy != nil && *l.CreatedBy == c.UID)
}

func (s *Server) rgDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	l, err := s.rg().Get(r.Context(), id)
	if err != nil {
		rgErr(w, err)
		return
	}
	if !canEditLot(r, l) {
		writeErr(w, http.StatusForbidden, "forbidden")
		return
	}
	ev, err := s.rg().Delete(r.Context(), id)
	if err != nil {
		rgErr(w, err)
		return
	}
	if ev != nil && s.Monitoring != nil {
		if err := s.Monitoring.Store().DeleteEvent(r.Context(), *ev); err != nil && !errors.Is(err, monitoring.ErrNotFound) {
			applog.Warn("reagents", "не удалось удалить событие реагента", "event", *ev, "err", err)
		}
	}
	s.audit(r, "удалена регистрация реагента", "id", id, "lot", l.LotNo)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) rgAddPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	l, err := s.rg().Get(r.Context(), id)
	if err != nil {
		rgErr(w, err)
		return
	}
	if !canEditLot(r, l) {
		writeErr(w, http.StatusForbidden, "forbidden")
		return
	}
	cfg, err := s.Settings.All(r.Context())
	if err != nil {
		dbErr(w, err)
		return
	}
	maxMB := settings.Int(cfg, "reagent_photo_max_mb", 5)
	if maxMB < 1 || maxMB > 50 {
		maxMB = 5
	}
	limit := int64(maxMB) << 20
	r.Body = http.MaxBytesReader(w, r.Body, limit+(1<<20))
	if err := r.ParseMultipartForm(limit + (1 << 20)); err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "photo_too_large")
		return
	}
	file, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "photo_required")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "photo_required")
		return
	}
	if int64(len(data)) > limit {
		writeErr(w, http.StatusRequestEntityTooLarge, "photo_too_large")
		return
	}
	mime := http.DetectContentType(data)
	if !photoMimes[mime] {
		writeErr(w, http.StatusBadRequest, "photo_bad_type")
		return
	}
	name := hdr.Filename
	if len([]rune(name)) > 200 {
		name = string([]rune(name)[:200])
	}
	pid, err := s.rg().AddPhoto(r.Context(), id, mime, name, data)
	if err != nil {
		rgErr(w, err)
		return
	}
	s.audit(r, "добавлено фото реагента", "lot", id, "photo", pid, "size", len(data))
	writeJSON(w, http.StatusCreated, reagents.Photo{ID: pid, LotID: id, Mime: mime, FileName: name, Size: len(data), CreatedAt: time.Now()})
}

func (s *Server) rgPhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	mime, data, _, err := s.rg().PhotoData(r.Context(), id)
	if err != nil {
		rgErr(w, err)
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(data)
}

func (s *Server) rgDeletePhoto(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	_, _, lotID, err := s.rg().PhotoData(r.Context(), id)
	if err != nil {
		rgErr(w, err)
		return
	}
	l, err := s.rg().Get(r.Context(), lotID)
	if err != nil {
		rgErr(w, err)
		return
	}
	if !canEditLot(r, l) {
		writeErr(w, http.StatusForbidden, "forbidden")
		return
	}
	if err := s.rg().DeletePhoto(r.Context(), id); err != nil {
		rgErr(w, err)
		return
	}
	s.audit(r, "удалено фото реагента", "lot", lotID, "photo", id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// ---------- UDF-поля ----------

func (s *Server) rgUDFList(w http.ResponseWriter, r *http.Request) {
	all := r.URL.Query().Get("all") == "1" && claims(r).Role == "admin"
	list, err := s.rg().UDFFields(r.Context(), !all)
	if err != nil {
		rgErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) rgUDFSave(w http.ResponseWriter, r *http.Request) {
	var f reagents.UDFField
	if err := readJSON(r, &f); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	f.ID = 0
	if chi.URLParam(r, "id") != "" {
		id, ok := intParam(r, "id")
		if !ok {
			writeErr(w, http.StatusBadRequest, "bad_id")
			return
		}
		f.ID = id
	}
	if err := f.Normalize(); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := s.rg().SaveUDF(r.Context(), f)
	if err != nil {
		rgErr(w, err)
		return
	}
	s.audit(r, "сохранено дополнительное поле реагентов", "id", id, "code", f.Code)
	f.ID = id
	writeJSON(w, http.StatusOK, f)
}

func (s *Server) rgUDFDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := intParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if err := s.rg().DeleteUDF(r.Context(), id); err != nil {
		rgErr(w, err)
		return
	}
	s.audit(r, "удалено дополнительное поле реагентов", "id", id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// testStock — POST /api/admin/settings/test-stock: проверка соединения со складской системой
// (значения формы, ещё не сохранённые, накладываются на сохранённые).
func (s *Server) testStock(w http.ResponseWriter, r *http.Request) {
	m, code, ok := s.formWithSaved(r)
	if !ok {
		writeErr(w, http.StatusInternalServerError, code)
		return
	}
	c := reagents.StockConfigFrom(m)
	if c.URL == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": "stock_url_not_set"})
		return
	}
	c.Enabled = true
	start := time.Now()
	res := reagents.CheckStock(r.Context(), c, reagents.StockQuery{Lot: "connection-test"}, nil)
	if res.Status != "ok" {
		applog.Warn("reagents", "проверка соединения со складом не прошла", "err", res.Error)
		code, details := res.Error, ""
		if i := strings.Index(code, ":"); i > 0 {
			code, details = code[:i], strings.TrimSpace(code[i+1:])
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": code, "details": details})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "elapsedMs": time.Since(start).Milliseconds()})
}
