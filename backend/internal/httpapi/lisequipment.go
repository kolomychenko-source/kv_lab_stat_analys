package httpapi

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/report"
)

// lisEquipmentTTL — время жизни кэша справочника приборов ЛИС.
const lisEquipmentTTL = 5 * time.Minute

type lisEquipmentOut struct {
	ID       int64  `json:"id"`
	Code     string `json:"code"`
	Name     string `json:"name"`
	Model    string `json:"model"`
	Producer string `json:"producer"`
	Removed  bool   `json:"removed"`
	Disabled bool   `json:"disabled"`
}

type equipmentCacheEntry struct {
	at    time.Time
	items []lisEquipmentOut
}

// equipmentCache — кэш ответов get_lis_equipment в памяти; ключ — адрес ЛИС, метод, поиск, OnlyActive.
var equipmentCache = struct {
	sync.Mutex
	m map[string]equipmentCacheEntry
}{m: map[string]equipmentCacheEntry{}}

// listLisEquipment — справочник приборов (анализаторов) ЛИС, метод get_lis_equipment.
// Параметры: search (часть названия/кода, необязателен), only_active (1 по умолчанию, 0 — все).
func (s *Server) listLisEquipment(w http.ResponseWriter, r *http.Request) {
	search := strings.TrimSpace(r.URL.Query().Get("search"))
	onlyActive := r.URL.Query().Get("only_active") != "0"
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
	method := strings.TrimSpace(cfg["lis_equipment_method"])
	key := strings.Join([]string{cl.BaseURL, method, strings.ToLower(search), map[bool]string{true: "1", false: "0"}[onlyActive]}, "\x00")
	equipmentCache.Lock()
	if e, ok := equipmentCache.m[key]; ok && time.Since(e.at) < lisEquipmentTTL {
		equipmentCache.Unlock()
		writeJSON(w, http.StatusOK, e.items)
		return
	}
	equipmentCache.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	start := time.Now()
	items, err := cl.ListEquipment(ctx, method, search, onlyActive)
	ev := applog.QueryEvent{UserID: uidPtr(r), Kind: "lis_equipment", Params: map[string]any{"search": search, "onlyActive": onlyActive},
		Duration: time.Since(start), Success: err == nil, Rows: len(items)}
	if err != nil {
		ev.Error = err.Error()
		applog.RecordQuery(ev)
		noteErr(w, "lis", err)
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "lis_request_failed", "details": err.Error()})
		return
	}
	applog.RecordQuery(ev)
	out := toEquipmentOut(items)
	equipmentCache.Lock()
	equipmentCache.m[key] = equipmentCacheEntry{at: time.Now(), items: out}
	for k, e := range equipmentCache.m { // не даём кэшу расти бесконечно
		if time.Since(e.at) >= lisEquipmentTTL {
			delete(equipmentCache.m, k)
		}
	}
	equipmentCache.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func toEquipmentOut(items []lis.Equipment) []lisEquipmentOut {
	out := make([]lisEquipmentOut, 0, len(items))
	for _, e := range items {
		out = append(out, lisEquipmentOut{ID: e.ID, Code: e.Code, Name: e.Name, Model: strings.TrimSpace(e.Model),
			Producer: strings.TrimSpace(e.Producer), Removed: e.Removed != 0, Disabled: e.Disabled != 0})
	}
	return out
}
