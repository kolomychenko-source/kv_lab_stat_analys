package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/report"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/ri"
)

// Исследования референсных интервалов (РИ-1 прямой метод, РИ-2 косвенный TML).
// Данные берутся из ЛИС помесячно по каждой возрастной группе, расчёт — в фоне.

const (
	riMaxDays   = 731 // период не более 24 месяцев
	riMaxGroups = 10
)

type riCreateIn struct {
	TestCode   string        `json:"testCode"`
	Sex        int           `json:"sex"`
	AgeGroups  []ri.AgeGroup `json:"ageGroups"`
	PeriodFrom string        `json:"periodFrom"`
	PeriodTo   string        `json:"periodTo"`
	Analyzer   *string       `json:"analyzer"`
	// Equipment — прибор из справочника ЛИС; если задан, данные запрашиваются с EquipmentId
	// и название прибора записывается в analyzer.
	Equipment *lis.EquipmentRef `json:"equipment"`
}

// riStudy — карточка исследования (в списке result не отдаётся).
type riStudy struct {
	ID         int64             `json:"id"`
	TestCode   string            `json:"testCode"`
	TestName   string            `json:"testName"`
	Sex        int               `json:"sex"`
	AgeGroups  json.RawMessage   `json:"ageGroups"`
	Analyzer   *string           `json:"analyzer"`
	Equipment  *lis.EquipmentRef `json:"equipment"`
	PeriodFrom string            `json:"periodFrom"`
	PeriodTo   string            `json:"periodTo"`
	Params     json.RawMessage   `json:"params"`
	Status     string            `json:"status"`
	Error      string            `json:"error"`
	CreatedBy  *int64            `json:"createdBy"`
	CreatedAt  time.Time         `json:"createdAt"`
	FinishedAt *time.Time        `json:"finishedAt"`
	Result     json.RawMessage   `json:"result,omitempty"`
}

const riCols = `id, test_code, test_name, sex, age_groups, analyzer, to_char(period_from,'YYYY-MM-DD'),
	to_char(period_to,'YYYY-MM-DD'), params, status, error, created_by, created_at, finished_at, equipment_id, equipment_code`

func scanRIStudy(row pgx.Row, withResult bool) (*riStudy, error) {
	var st riStudy
	var eqID *int64
	var eqCode string
	dst := []any{&st.ID, &st.TestCode, &st.TestName, &st.Sex, &st.AgeGroups, &st.Analyzer, &st.PeriodFrom,
		&st.PeriodTo, &st.Params, &st.Status, &st.Error, &st.CreatedBy, &st.CreatedAt, &st.FinishedAt, &eqID, &eqCode}
	var res []byte
	if withResult {
		dst = append(dst, &res)
	}
	if err := row.Scan(dst...); err != nil {
		return nil, err
	}
	if len(res) > 0 {
		st.Result = res
	}
	if eqID != nil {
		st.Equipment = &lis.EquipmentRef{ID: *eqID, Code: eqCode}
		if st.Analyzer != nil {
			st.Equipment.Name = *st.Analyzer
		}
	}
	return &st, nil
}

// validateRI проверяет тело запроса и возвращает машинный код ошибки.
func validateRI(in *riCreateIn) (time.Time, time.Time, string) {
	in.TestCode = strings.TrimSpace(in.TestCode)
	if in.TestCode == "" {
		return time.Time{}, time.Time{}, "bad_test_code"
	}
	if in.Sex != 1 && in.Sex != 2 {
		return time.Time{}, time.Time{}, "bad_sex"
	}
	df, err := time.Parse("2006-01-02", in.PeriodFrom)
	if err != nil {
		return time.Time{}, time.Time{}, "bad_date_from"
	}
	dt, err := time.Parse("2006-01-02", in.PeriodTo)
	if err != nil {
		return time.Time{}, time.Time{}, "bad_date_to"
	}
	if dt.Before(df) || dt.Sub(df) > riMaxDays*24*time.Hour {
		return time.Time{}, time.Time{}, "bad_period"
	}
	if len(in.AgeGroups) == 0 || len(in.AgeGroups) > riMaxGroups {
		return time.Time{}, time.Time{}, "bad_age_groups"
	}
	for i := range in.AgeGroups {
		g := &in.AgeGroups[i]
		g.Label = strings.TrimSpace(g.Label)
		if g.Min < 0 || g.Max > 120 || g.Min > g.Max {
			return time.Time{}, time.Time{}, "bad_age_groups"
		}
		if c := g.ValidateManuf(); c != "" {
			return time.Time{}, time.Time{}, c
		}
	}
	// Группы не должны пересекаться: каждая загружается из ЛИС отдельным запросом
	for i := range in.AgeGroups {
		for j := i + 1; j < len(in.AgeGroups); j++ {
			a, b := in.AgeGroups[i], in.AgeGroups[j]
			if a.Min <= b.Max && b.Min <= a.Max {
				return time.Time{}, time.Time{}, "age_groups_overlap"
			}
		}
	}
	eq, err := report.NormalizeEquipment(in.Equipment)
	if err != nil {
		return time.Time{}, time.Time{}, "bad_equipment"
	}
	in.Equipment = eq
	if eq != nil {
		name := eq.Name
		if name == "" {
			name = eq.Code
		}
		in.Analyzer = &name
	}
	if in.Analyzer != nil {
		a := strings.TrimSpace(*in.Analyzer)
		if a == "" {
			in.Analyzer = nil
		} else {
			in.Analyzer = &a
		}
	}
	return df, dt, ""
}

func (s *Server) createRIStudy(w http.ResponseWriter, r *http.Request) {
	var in riCreateIn
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	df, dt, code := validateRI(&in)
	if code != "" {
		writeErr(w, http.StatusBadRequest, code)
		return
	}
	var name string
	err := s.DB.QueryRow(r.Context(), `SELECT name FROM tests_catalog WHERE code=$1`, in.TestCode).Scan(&name)
	if errors.Is(err, pgx.ErrNoRows) {
		writeErr(w, http.StatusNotFound, "test_not_found")
		return
	} else if err != nil {
		dbErr(w, err)
		return
	}
	groups, _ := json.Marshal(in.AgeGroups)
	params, _ := json.Marshal(ri.Params{}.Normalize())
	uid := claims(r).UID
	var id int64
	var eqID any
	eqCode := ""
	if in.Equipment != nil {
		eqID, eqCode = in.Equipment.ID, in.Equipment.Code
	}
	err = s.DB.QueryRow(r.Context(), `INSERT INTO ri_studies (test_code, test_name, sex, age_groups, analyzer,
		period_from, period_to, params, created_by, equipment_id, equipment_code)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
		in.TestCode, name, in.Sex, groups, in.Analyzer, df, dt, params, uid, eqID, eqCode).Scan(&id)
	if err != nil {
		dbErr(w, err)
		return
	}
	s.audit(r, "исследование РИ создано", "id", id, "test", in.TestCode, "sex", in.Sex)
	s.runRIAsync(id, &uid)
	writeJSON(w, http.StatusAccepted, map[string]any{"id": id, "status": "pending"})
}

func (s *Server) listRIStudies(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.Query(r.Context(), `SELECT `+riCols+` FROM ri_studies ORDER BY created_at DESC LIMIT 500`)
	if err != nil {
		dbErr(w, err)
		return
	}
	defer rows.Close()
	out := []riStudy{}
	for rows.Next() {
		st, err := scanRIStudy(rows, false)
		if err != nil {
			dbErr(w, err)
			return
		}
		out = append(out, *st)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "total": len(out)})
}

func (s *Server) getRIStudy(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	st, err := scanRIStudy(s.DB.QueryRow(r.Context(), `SELECT `+riCols+`, result FROM ri_studies WHERE id=$1`, id), true)
	if err != nil {
		dbErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// deleteRIStudy — удалить может автор исследования или администратор.
func (s *Server) deleteRIStudy(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r, "id")
	if !ok {
		writeErr(w, http.StatusBadRequest, "bad_id")
		return
	}
	c := claims(r)
	var owner *int64
	if err := s.DB.QueryRow(r.Context(), `SELECT created_by FROM ri_studies WHERE id=$1`, id).Scan(&owner); err != nil {
		dbErr(w, err)
		return
	}
	if c.Role != "admin" && (owner == nil || *owner != c.UID) {
		writeErr(w, http.StatusForbidden, "forbidden")
		return
	}
	if _, err := s.DB.Exec(r.Context(), `DELETE FROM ri_studies WHERE id=$1`, id); err != nil {
		dbErr(w, err)
		return
	}
	s.audit(r, "исследование РИ удалено", "id", id)
	w.WriteHeader(http.StatusNoContent)
}

// riMonths делит период [df, dt] (включительно) на календарные месяцы.
func riMonths(df, dt time.Time) [][2]time.Time {
	var out [][2]time.Time
	for cur := df; !cur.After(dt); {
		end := time.Date(cur.Year(), cur.Month()+1, 1, 0, 0, 0, 0, cur.Location()).AddDate(0, 0, -1)
		if end.After(dt) {
			end = dt
		}
		out = append(out, [2]time.Time{cur, end})
		cur = end.AddDate(0, 0, 1)
	}
	return out
}

// runRIAsync выполняет расчёт исследования в фоне.
func (s *Server) runRIAsync(id int64, uid *int64) {
	go func() {
		ctx, cancel := context.WithTimeout(applog.WithUser(context.Background(), uid), 60*time.Minute)
		defer cancel()
		start := time.Now()
		rows, err := s.runRI(ctx, id, uid)
		status, msg := "done", ""
		var res []byte
		if err != nil {
			status, msg = "error", err.Error()
			applog.Error("ri", "ошибка расчёта референсных интервалов", "study", id, "err", err)
		} else {
			res = rows.result
		}
		if _, e := s.DB.Exec(context.Background(), `UPDATE ri_studies SET status=$2, error=$3, result=$4, finished_at=now() WHERE id=$1`,
			id, status, msg, res); e != nil {
			applog.Error("ri", "не удалось сохранить результат РИ", "study", id, "err", e)
		}
		applog.RecordQuery(applog.QueryEvent{UserID: uid, Kind: "ri_study", TestCode: rows.testCode,
			Params: map[string]any{"studyId": id}, Duration: time.Since(start), Rows: rows.n, Success: err == nil, Error: msg})
	}()
}

type riRunOut struct {
	testCode string
	n        int
	result   []byte
}

func (s *Server) runRI(ctx context.Context, id int64, uid *int64) (riRunOut, error) {
	var out riRunOut
	var (
		sex       int
		groupsRaw []byte
		paramsRaw []byte
		analyzer  *string
		eqID      *int64
		eqCode    string
		df, dt    time.Time
	)
	err := s.DB.QueryRow(ctx, `UPDATE ri_studies SET status='running' WHERE id=$1
		RETURNING test_code, sex, age_groups, params, analyzer, period_from, period_to, equipment_id, equipment_code`, id).
		Scan(&out.testCode, &sex, &groupsRaw, &paramsRaw, &analyzer, &df, &dt, &eqID, &eqCode)
	if err != nil {
		return out, err
	}
	var eq *lis.EquipmentRef
	if eqID != nil {
		eq = &lis.EquipmentRef{ID: *eqID, Code: eqCode}
		if analyzer != nil {
			eq.Name = *analyzer
		}
	}
	var groups []ri.AgeGroup
	if err := json.Unmarshal(groupsRaw, &groups); err != nil {
		return out, fmt.Errorf("age_groups: %w", err)
	}
	var params ri.Params
	_ = json.Unmarshal(paramsRaw, &params)
	cfg, err := s.Settings.All(ctx)
	if err != nil {
		return out, err
	}
	cli, err := report.LISClient(cfg)
	if err != nil {
		return out, err
	}
	var obs []ri.Obs
	for _, g := range groups {
		for _, m := range riMonths(df, dt) {
			t0 := time.Now()
			resp, _, e := cli.Fetch(ctx, lis.Query{TestCode: out.testCode, Sex: sex, AgeFrom: g.Min, AgeTo: g.Max, DateFrom: m[0], DateTo: m[1], Equipment: eq})
			ev := applog.QueryEvent{UserID: uid, Kind: "lis_stats", TestCode: out.testCode, Duration: time.Since(t0), Success: e == nil,
				Params: map[string]any{"riStudyId": id, "sex": sex, "ageFrom": g.Min, "ageTo": g.Max,
					"dateFrom": m[0].Format("2006-01-02"), "dateTo": m[1].Format("2006-01-02")}}
			if e != nil {
				ev.Error = e.Error()
				applog.RecordQuery(ev)
				return out, e
			}
			ev.Rows = len(resp.Values)
			applog.RecordQuery(ev)
			obs = append(obs, ri.FromLIS(resp.Values)...)
		}
	}
	out.n = len(obs)
	in := ri.Input{Groups: groups, Obs: obs, Params: params}
	// При выбранном приборе данные уже отфильтрованы по нему (EquipmentId + FilterEquipment),
	// фильтр по названию не нужен: название в справочнике может отличаться от values[].equipment.
	if analyzer != nil && eq == nil {
		in.Analyzer = *analyzer
	}
	res := ri.Analyze(in)
	out.result, err = json.Marshal(res)
	return out, err
}

// resetStaleRI помечает ошибкой исследования, прерванные перезапуском сервера.
func (s *Server) resetStaleRI() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if _, err := s.DB.Exec(ctx, `UPDATE ri_studies SET status='error', error='interrupted', finished_at=now()
		WHERE status IN ('pending','running')`); err != nil {
		applog.Error("ri", "не удалось сбросить прерванные исследования РИ", "err", err)
	}
}
