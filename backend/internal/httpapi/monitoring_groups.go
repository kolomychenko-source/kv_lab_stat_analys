package httpapi

import (
	"net/http"
	"strconv"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/monitoring"
)

// ---------- группы конфигураций мониторинга ----------

func (s *Server) monListGroups(w http.ResponseWriter, r *http.Request) {
	if !s.monReady(w) {
		return
	}
	list, err := s.Monitoring.Store().ListGroups(r.Context())
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) monCreateGroup(w http.ResponseWriter, r *http.Request) {
	if !s.monReady(w) {
		return
	}
	var in monitoring.GroupInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	if err := in.Normalize(); err != nil {
		monErr(w, err)
		return
	}
	uid := claims(r).UID
	id, err := s.Monitoring.Store().CreateGroup(r.Context(), in, &uid)
	if err != nil {
		monErr(w, err) // дубль названия → 409 duplicate
		return
	}
	s.audit(r, "создана группа мониторинга", "id", id, "name", in.Name)
	g, err := s.Monitoring.Store().GetGroup(r.Context(), id)
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, g)
}

func (s *Server) monUpdateGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := intParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if !s.monReady(w) {
		return
	}
	var in monitoring.GroupInput
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	if err := in.Normalize(); err != nil {
		monErr(w, err)
		return
	}
	if err := s.Monitoring.Store().UpdateGroup(r.Context(), id, in); err != nil {
		monErr(w, err)
		return
	}
	s.audit(r, "изменена группа мониторинга", "id", id, "name", in.Name)
	g, err := s.Monitoring.Store().GetGroup(r.Context(), id)
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

func (s *Server) monDeleteGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := intParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	if !s.monReady(w) {
		return
	}
	if err := s.Monitoring.Store().DeleteGroup(r.Context(), id); err != nil {
		monErr(w, err)
		return
	}
	s.audit(r, "удалена группа мониторинга", "id", id)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// monRaw — сырые значения пациентов: ?configId=&from=&to=&sex=M|F&ageRangeId=.
func (s *Server) monRaw(w http.ResponseWriter, r *http.Request) {
	if !s.monReady(w) {
		return
	}
	q := r.URL.Query()
	cid, err := strconv.Atoi(q.Get("configId"))
	if err != nil || cid <= 0 {
		writeErr(w, http.StatusBadRequest, "config_id_required")
		return
	}
	from, to := q.Get("from"), q.Get("to")
	if !validDateQuery(from) || !validDateQuery(to) {
		writeErr(w, http.StatusBadRequest, "bad_date")
		return
	}
	sex := q.Get("sex")
	switch sex {
	case "", monitoring.SexMale, monitoring.SexFemale:
	case monitoring.SexBoth:
		sex = ""
	default:
		writeErr(w, http.StatusBadRequest, "bad_sex")
		return
	}
	var ar *int64
	if a := q.Get("ageRangeId"); a != "" && a != "all" && a != "0" {
		v, err := strconv.ParseInt(a, 10, 64)
		if err != nil || v <= 0 {
			writeErr(w, http.StatusBadRequest, "bad_age_range")
			return
		}
		ar = &v
	}
	eq, ok := equipmentQuery(q.Get("equipmentId"))
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_equipment")
		return
	}
	list, err := s.Monitoring.Store().ListRawValues(r.Context(), cid, from, to, sex, ar, eq)
	if err != nil {
		monErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}
