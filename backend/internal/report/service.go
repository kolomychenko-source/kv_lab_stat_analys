// Package report — формирование отчётов: запросы в ЛИС по возрастным диапазонам,
// расчёт статистики, сравнение отчётов и трендов.
package report

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/applog"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/lis"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/settings"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/stats"
)

var ErrNotFound = errors.New("not_found")

type Service struct {
	db       *pgxpool.Pool
	settings *settings.Store
	loc      *time.Location
}

func New(db *pgxpool.Pool, st *settings.Store, loc *time.Location) *Service {
	return &Service{db: db, settings: st, loc: loc}
}

// AnalysisOptions — параметры анализа, задаваемые пользователем для отчёта.
type AnalysisOptions struct {
	OutlierMethod string  `json:"outlierMethod"` // none | iqr | mad
	OutlierK      float64 `json:"outlierK"`      // 0 = авто
	MinDailyN     int     `json:"minDailyN"`     // 0 = без ограничения
}

// Normalize проверяет и нормализует параметры.
func (o AnalysisOptions) Normalize() (AnalysisOptions, error) {
	o.OutlierMethod = stats.NormalizeOutlierMethod(strings.TrimSpace(o.OutlierMethod))
	if o.OutlierK < 0 || o.OutlierK > 100 {
		return o, fmt.Errorf("bad_outlier_k")
	}
	if o.MinDailyN < 0 || o.MinDailyN > 100000 {
		return o, fmt.Errorf("bad_min_daily_n")
	}
	if o.OutlierMethod == "none" {
		o.OutlierK = 0
	}
	return o, nil
}

// Apply переносит параметры в stats.Params.
func (o AnalysisOptions) Apply(p stats.Params) stats.Params {
	p.OutlierMethod, p.OutlierK, p.MinDailyN = o.OutlierMethod, o.OutlierK, o.MinDailyN
	return p
}

// CreateRequest — параметры нового отчёта.
type CreateRequest struct {
	TestID      int64   `json:"testId"`
	Sex         int     `json:"sex"`
	DateFrom    string  `json:"dateFrom"` // YYYY-MM-DD
	DateTo      string  `json:"dateTo"`
	AgeRangeIDs []int64 `json:"ageRangeIds"` // пусто = все активные
	Title       string  `json:"title"`
	// Equipment — необязательный фильтр по прибору ЛИС (передаётся в KVAPI как EquipmentId).
	Equipment *lis.EquipmentRef `json:"equipment,omitempty"`
	AnalysisOptions
	Source     string `json:"-"`
	ScheduleID *int64 `json:"-"`
	CreatedBy  *int64 `json:"-"`
}

type Report struct {
	ID         int64           `json:"id"`
	Title      string          `json:"title"`
	TestID     *int64          `json:"testId"`
	TestCode   string          `json:"testCode"`
	TestName   string          `json:"testName"`
	Sex        int             `json:"sex"`
	DateFrom   string          `json:"dateFrom"`
	DateTo     string          `json:"dateTo"`
	Status     string          `json:"status"`
	Error      string          `json:"error"`
	Source     string          `json:"source"`
	ScheduleID *int64          `json:"scheduleId"`
	Flags      json.RawMessage `json:"flags"`
	AgeGroups  json.RawMessage `json:"ageGroups,omitempty"`
	Options    AnalysisOptions `json:"analysisOpts"`
	// Equipment — прибор, выбранный при создании отчёта (null = все приборы).
	Equipment  *lis.EquipmentRef `json:"equipment"`
	CreatedBy  *int64            `json:"createdBy"`
	CreatedAt  time.Time         `json:"createdAt"`
	FinishedAt *time.Time        `json:"finishedAt"`
	Items      []Item            `json:"items,omitempty"`
	AlertCount int               `json:"alertCount"`
}

type Item struct {
	ID           int64               `json:"id"`
	AgeRangeID   *int64              `json:"ageRangeId"`
	AgeRangeCode string              `json:"ageRangeCode"`
	AgeRangeName string              `json:"ageRangeName"`
	AgeFrom      int                 `json:"ageFrom"`
	AgeTo        int                 `json:"ageTo"`
	Status       string              `json:"status"`
	Error        string              `json:"error"`
	N            int                 `json:"n"`
	Stats        json.RawMessage     `json:"stats"`
	Observations []stats.Observation `json:"observations,omitempty"`
}

const reportCols = `id, title, test_id, test_code, test_name, sex, to_char(date_from,'YYYY-MM-DD'), to_char(date_to,'YYYY-MM-DD'),
        status, error, source, schedule_id, flags, age_groups, created_by, created_at, finished_at, analysis_opts,
        equipment_id, equipment_code, equipment_name`

func scanReport(r pgx.Row) (*Report, error) {
	var x Report
	var eqID *int64
	var eqCode, eqName string
	err := r.Scan(&x.ID, &x.Title, &x.TestID, &x.TestCode, &x.TestName, &x.Sex, &x.DateFrom, &x.DateTo,
		&x.Status, &x.Error, &x.Source, &x.ScheduleID, &x.Flags, &x.AgeGroups, &x.CreatedBy, &x.CreatedAt, &x.FinishedAt, &x.Options,
		&eqID, &eqCode, &eqName)
	if err != nil {
		return nil, err
	}
	if eqID != nil {
		x.Equipment = &lis.EquipmentRef{ID: *eqID, Code: eqCode, Name: eqName}
	}
	if x.Options.OutlierMethod == "" {
		x.Options.OutlierMethod = "none"
	}
	var fl []stats.Flag
	_ = json.Unmarshal(x.Flags, &fl)
	for _, f := range fl {
		if f.Level == "alert" {
			x.AlertCount++
		}
	}
	return &x, nil
}

// Create создаёт отчёт и позиции по диапазонам; выполнение — асинхронно (Run).
func (s *Service) Create(ctx context.Context, req CreateRequest) (int64, error) {
	df, err := time.Parse("2006-01-02", req.DateFrom)
	if err != nil {
		return 0, fmt.Errorf("bad_date_from")
	}
	dt, err := time.Parse("2006-01-02", req.DateTo)
	if err != nil {
		return 0, fmt.Errorf("bad_date_to")
	}
	if dt.Before(df) {
		return 0, fmt.Errorf("bad_period")
	}
	if req.Sex < 0 || req.Sex > 2 {
		return 0, fmt.Errorf("bad_sex")
	}
	if req.Source == "" {
		req.Source = "manual"
	}
	opts, err := req.AnalysisOptions.Normalize()
	if err != nil {
		return 0, err
	}
	eq, err := NormalizeEquipment(req.Equipment)
	if err != nil {
		return 0, err
	}
	var eqID any
	var eqCode, eqName string
	if eq != nil {
		eqID, eqCode, eqName = eq.ID, eq.Code, eq.Name
	}
	var code, name string
	if err := s.db.QueryRow(ctx, `SELECT code, name FROM tests_catalog WHERE id=$1`, req.TestID).Scan(&code, &name); err != nil {
		return 0, fmt.Errorf("test_not_found")
	}
	q := `SELECT id, code, name, age_from, age_to FROM age_ranges WHERE is_active ORDER BY sort_order, age_from`
	args := []any{}
	if len(req.AgeRangeIDs) > 0 {
		q = `SELECT id, code, name, age_from, age_to FROM age_ranges WHERE id = ANY($1) ORDER BY sort_order, age_from`
		args = append(args, req.AgeRangeIDs)
	}
	rows, err := s.db.Query(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	type ar struct {
		id         int64
		code, name string
		from, to   int
	}
	var ranges []ar
	for rows.Next() {
		var a ar
		if err := rows.Scan(&a.id, &a.code, &a.name, &a.from, &a.to); err != nil {
			rows.Close()
			return 0, err
		}
		ranges = append(ranges, a)
	}
	rows.Close()
	if len(ranges) == 0 {
		return 0, fmt.Errorf("no_age_ranges")
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = fmt.Sprintf("%s %s — %s", code, df.Format("02.01.2006"), dt.Format("02.01.2006"))
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var id int64
	err = tx.QueryRow(ctx, `INSERT INTO reports (title, test_id, test_code, test_name, sex, date_from, date_to, source, schedule_id, created_by, analysis_opts,
                equipment_id, equipment_code, equipment_name)
                VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14) RETURNING id`,
		title, req.TestID, code, name, req.Sex, df, dt, req.Source, req.ScheduleID, req.CreatedBy, opts,
		eqID, eqCode, eqName).Scan(&id)
	if err != nil {
		return 0, err
	}
	for _, a := range ranges {
		if _, err := tx.Exec(ctx, `INSERT INTO report_items (report_id, age_range_id, age_range_code, age_range_name, age_from, age_to)
                        VALUES ($1,$2,$3,$4,$5,$6)`, id, a.id, a.code, a.name, a.from, a.to); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit(ctx)
}

// ToObservations преобразует ответ ЛИС в наблюдения (значения без числа пропускаются).
// Анализатор берётся из values[].equipment (старый формат — analyzer), его id — из byEquipment.
func ToObservations(resp *lis.Response) []stats.Observation {
	out := make([]stats.Observation, 0, len(resp.Values))
	ids := resp.EquipmentIDs()
	for _, v := range resp.Values {
		if v.Value == nil {
			continue
		}
		d := v.RequestDate
		if len(d) > 10 {
			d = d[:10]
		}
		out = append(out, stats.Observation{Date: d, Age: v.Age, Sex: v.Sex, Value: *v.Value,
			NormLow: v.NormLow, NormHigh: v.NormHigh, Status: strings.ToLower(strings.TrimSpace(v.NormStatus)),
			Equipment: v.EquipmentName(), EquipmentID: ids[v.EquipmentName()]})
	}
	return out
}

// NormalizeEquipment проверяет выбранный прибор: nil или id=0 — «все приборы».
func NormalizeEquipment(e *lis.EquipmentRef) (*lis.EquipmentRef, error) {
	if e == nil || (e.ID == 0 && strings.TrimSpace(e.Code) == "") {
		return nil, nil
	}
	if e.ID <= 0 {
		return nil, fmt.Errorf("bad_equipment")
	}
	return &lis.EquipmentRef{ID: e.ID, Code: strings.TrimSpace(e.Code), Name: strings.TrimSpace(e.Name)}, nil
}

// LISClient создаёт клиент ЛИС по текущим настройкам.
func LISClient(cfg map[string]string) (*lis.Client, error) {
	if strings.TrimSpace(cfg["lis_api_url"]) == "" {
		return nil, errors.New("lis_url_not_set")
	}
	t := settings.Int(cfg, "lis_timeout_sec", 60)
	c := lis.New(cfg["lis_api_url"], cfg["lis_api_key"], cfg["lis_api_method"], time.Duration(t)*time.Second)
	c.EquipmentByCode = strings.EqualFold(strings.TrimSpace(cfg["lis_equipment_param"]), "code")
	return c, nil
}

// RunResult — итог выполнения отчёта.
type RunResult struct {
	TestCode string
	Rows     int    // суммарное число значений, полученных из ЛИС
	Status   string // done | partial | error
	Error    string
}

// Run выполняет отчёт: по каждому диапазону запрос в ЛИС, статистика, сравнение диапазонов.
// Каждый запрос в ЛИС фиксируется в статистике запросов (kind=lis_stats) от имени
// пользователя из контекста (applog.WithUser).
func (s *Service) Run(ctx context.Context, id int64) (RunResult, error) {
	res := RunResult{Status: "error"}
	cfg, err := s.settings.All(ctx)
	if err != nil {
		return res, err
	}
	p := settings.AnalysisParams(cfg)
	rep, err := s.Get(ctx, id, true)
	if err != nil {
		return res, err
	}
	res.TestCode = rep.TestCode
	uid := applog.UserFrom(ctx)
	if o, e := rep.Options.Normalize(); e == nil {
		p = o.Apply(p)
	}
	_, _ = s.db.Exec(ctx, `UPDATE reports SET status='running', error='' WHERE id=$1`, id)
	cli, cerr := LISClient(cfg)
	df, _ := time.Parse("2006-01-02", rep.DateFrom)
	dt, _ := time.Parse("2006-01-02", rep.DateTo)

	var groups []stats.AgeGroupInput
	var allFlags []stats.Flag
	ok, failed := 0, 0
	for _, it := range rep.Items {
		var obs []stats.Observation
		var ferr error
		if cerr != nil {
			ferr = cerr
		} else {
			start := time.Now()
			resp, _, e := cli.Fetch(ctx, lis.Query{TestCode: rep.TestCode, Sex: rep.Sex, AgeFrom: it.AgeFrom, AgeTo: it.AgeTo, DateFrom: df, DateTo: dt, Equipment: rep.Equipment})
			ev := applog.QueryEvent{UserID: uid, Kind: "lis_stats", TestCode: rep.TestCode, Duration: time.Since(start), Success: e == nil,
				Params: map[string]any{"reportId": id, "sex": rep.Sex, "ageFrom": it.AgeFrom, "ageTo": it.AgeTo, "dateFrom": rep.DateFrom, "dateTo": rep.DateTo}}
			if rep.Equipment != nil {
				ev.Params["equipmentId"] = rep.Equipment.ID
			}
			if e != nil {
				ferr = e
				ev.Error = e.Error()
			} else {
				obs = ToObservations(resp)
				ev.Rows = len(resp.Values)
				res.Rows += len(resp.Values)
			}
			applog.RecordQuery(ev)
		}
		if ferr != nil {
			failed++
			kv := []any{"report", id, "test", rep.TestCode, "sex", rep.Sex, "age", it.AgeRangeCode,
				"age_from", it.AgeFrom, "age_to", it.AgeTo, "date_from", rep.DateFrom, "date_to", rep.DateTo, "err", ferr.Error()}
			var re *lis.RequestError
			if errors.As(ferr, &re) {
				kv = append(kv, re.LogFields()...)
			}
			applog.Warn("lis", "ошибка запроса к API ЛИС", kv...)
			_, _ = s.db.Exec(ctx, `UPDATE report_items SET status='error', error=$2 WHERE id=$1`, it.ID, truncate(ferr.Error(), 1000))
			continue
		}
		ok++
		sum := stats.Describe(obs, p)
		for _, f := range sum.Flags {
			f.Scope = it.AgeRangeCode
			allFlags = append(allFlags, f)
		}
		sj, _ := json.Marshal(sum)
		oj, _ := json.Marshal(obs)
		_, _ = s.db.Exec(ctx, `UPDATE report_items SET status='done', error='', n=$2, stats=$3, observations=$4 WHERE id=$1`, it.ID, sum.N, sj, oj)
		groups = append(groups, stats.AgeGroupInput{Code: it.AgeRangeCode, Name: it.AgeRangeName, Obs: obs})
	}
	ag := stats.CompareAgeGroups(groups, p)
	for _, g := range ag.Groups {
		for _, f := range g.Flags {
			if f.Scope == "" {
				f.Scope = g.Code
			}
			allFlags = append(allFlags, f)
		}
	}
	allFlags = append(allFlags, ag.Flags...)
	if allFlags == nil {
		allFlags = []stats.Flag{}
	}
	status, errText := "done", ""
	switch {
	case ok == 0:
		status = "error"
		errText = "lis_request_failed"
		if cerr != nil {
			errText = cerr.Error()
		}
	case failed > 0:
		status = "partial"
	}
	fj, _ := json.Marshal(allFlags)
	aj, _ := json.Marshal(ag)
	_, err = s.db.Exec(ctx, `UPDATE reports SET status=$2, error=$3, flags=$4, age_groups=$5, finished_at=now() WHERE id=$1`, id, status, errText, fj, aj)
	res.Status, res.Error = status, errText
	if status == "error" {
		applog.Error("report", "отчёт не построен: все запросы к ЛИС завершились ошибкой", "report", id, "test", rep.TestCode, "err", errText)
	}
	return res, err
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

// Get возвращает отчёт; withItems — с позициями (без наблюдений).
func (s *Service) Get(ctx context.Context, id int64, withItems bool) (*Report, error) {
	r, err := scanReport(s.db.QueryRow(ctx, `SELECT `+reportCols+` FROM reports WHERE id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil || !withItems {
		return r, err
	}
	r.Items, err = s.items(ctx, id, false)
	return r, err
}

func (s *Service) items(ctx context.Context, id int64, withObs bool) ([]Item, error) {
	obsCol := `'[]'::jsonb`
	if withObs {
		obsCol = `observations`
	}
	rows, err := s.db.Query(ctx, `SELECT id, age_range_id, age_range_code, age_range_name, age_from, age_to, status, error, n, stats, `+obsCol+`
                FROM report_items WHERE report_id=$1 ORDER BY age_from, id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Item{}
	for rows.Next() {
		var it Item
		var oj []byte
		if err := rows.Scan(&it.ID, &it.AgeRangeID, &it.AgeRangeCode, &it.AgeRangeName, &it.AgeFrom, &it.AgeTo, &it.Status, &it.Error, &it.N, &it.Stats, &oj); err != nil {
			return nil, err
		}
		if withObs {
			_ = json.Unmarshal(oj, &it.Observations)
		}
		// Пока позиция не рассчитана, в БД лежит stats='{}' (значение по умолчанию). Отдаём null,
		// чтобы клиент не принимал пустой объект за готовую статистику (без byDate/flags).
		if it.Status != "done" || len(it.Stats) == 0 || string(it.Stats) == "{}" {
			it.Stats = nil
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// Observations — наблюдения одного диапазона отчёта (для графиков).
func (s *Service) ItemWithObservations(ctx context.Context, reportID, itemID int64) (*Item, error) {
	items, err := s.items(ctx, reportID, true)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].ID == itemID {
			return &items[i], nil
		}
	}
	return nil, ErrNotFound
}

type ListFilter struct {
	TestCode string
	Sex      *int
	Status   string
	Limit    int
	Offset   int
}

func (s *Service) List(ctx context.Context, f ListFilter) ([]Report, int, error) {
	where := []string{"1=1"}
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if f.TestCode != "" {
		add("test_code=$%d", f.TestCode)
	}
	if f.Sex != nil {
		add("sex=$%d", *f.Sex)
	}
	if f.Status != "" {
		add("status=$%d", f.Status)
	}
	w := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM reports WHERE `+w, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	args = append(args, f.Limit, f.Offset)
	rows, err := s.db.Query(ctx, fmt.Sprintf(`SELECT `+reportCols+` FROM reports WHERE %s ORDER BY created_at DESC LIMIT $%d OFFSET $%d`, w, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Report{}
	for rows.Next() {
		r, err := scanReport(rows)
		if err != nil {
			return nil, 0, err
		}
		r.AgeGroups = nil
		out = append(out, *r)
	}
	return out, total, rows.Err()
}

func (s *Service) Delete(ctx context.Context, id int64) error {
	ct, err := s.db.Exec(ctx, `DELETE FROM reports WHERE id=$1`, id)
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// GroupComparison — сравнение одного возрастного диапазона в двух отчётах.
type GroupComparison struct {
	AgeRangeCode string           `json:"ageRangeCode"`
	AgeRangeName string           `json:"ageRangeName"`
	Comparison   stats.Comparison `json:"comparison"`
}

type CompareResult struct {
	A       *Report           `json:"a"`
	B       *Report           `json:"b"`
	Overall stats.Comparison  `json:"overall"`
	Groups  []GroupComparison `json:"groups"`
	Flags   []stats.Flag      `json:"flags"`
	Warning string            `json:"warning,omitempty"`
}

// Compare сравнивает отчёт B (текущий) с отчётом A (базовым) по совпадающим кодам диапазонов.
func (s *Service) Compare(ctx context.Context, aID, bID int64) (*CompareResult, error) {
	cfg, err := s.settings.All(ctx)
	if err != nil {
		return nil, err
	}
	p := settings.AnalysisParams(cfg)
	a, err := s.Get(ctx, aID, false)
	if err != nil {
		return nil, err
	}
	b, err := s.Get(ctx, bID, false)
	if err != nil {
		return nil, err
	}
	ai, err := s.items(ctx, aID, true)
	if err != nil {
		return nil, err
	}
	bi, err := s.items(ctx, bID, true)
	if err != nil {
		return nil, err
	}
	a.AgeGroups, b.AgeGroups = nil, nil
	res := &CompareResult{A: a, B: b, Groups: []GroupComparison{}, Flags: []stats.Flag{}}
	if a.TestCode != b.TestCode || a.Sex != b.Sex {
		res.Warning = "different_test_or_sex"
	}
	am := map[string]Item{}
	for _, it := range ai {
		am[it.AgeRangeCode] = it
	}
	var allA, allB []stats.Observation
	for _, it := range bi {
		x, ok := am[it.AgeRangeCode]
		if !ok || x.Status != "done" || it.Status != "done" {
			continue
		}
		c := stats.Compare(x.Observations, it.Observations, p)
		for _, f := range c.Flags {
			f.Scope = it.AgeRangeCode
			res.Flags = append(res.Flags, f)
		}
		res.Groups = append(res.Groups, GroupComparison{AgeRangeCode: it.AgeRangeCode, AgeRangeName: it.AgeRangeName, Comparison: c})
		allA = append(allA, x.Observations...)
		allB = append(allB, it.Observations...)
	}
	res.Overall = stats.Compare(allA, allB, p)
	for _, f := range res.Overall.Flags {
		f.Scope = "ALL"
		res.Flags = append(res.Flags, f)
	}
	return res, nil
}

// Trend — ряд показателей по последним отчётам с тем же тестом/полом/диапазоном.
// ageCode = "" или "ALL" — объединение всех диапазонов отчёта.
// opts: фильтр выбросов применяется к каждому периоду; дни с N < MinDailyN
// исключаются из расчёта периода.
func (s *Service) Trend(ctx context.Context, testCode string, sex int, ageCode string, limit int, opts AnalysisOptions) (*stats.TrendResult, error) {
	cfg, err := s.settings.All(ctx)
	if err != nil {
		return nil, err
	}
	opts, err = opts.Normalize()
	if err != nil {
		return nil, err
	}
	p := opts.Apply(settings.AnalysisParams(cfg))
	if limit <= 0 || limit > 200 {
		limit = 26
	}
	rows, err := s.db.Query(ctx, `SELECT id, to_char(date_from,'YYYY-MM-DD'), to_char(date_to,'YYYY-MM-DD') FROM reports
                WHERE test_code=$1 AND sex=$2 AND status IN ('done','partial') ORDER BY date_from DESC, id DESC LIMIT $3`, testCode, sex, limit)
	if err != nil {
		return nil, err
	}
	type rr struct {
		id     int64
		df, dt string
	}
	var reps []rr
	for rows.Next() {
		var x rr
		if err := rows.Scan(&x.id, &x.df, &x.dt); err != nil {
			rows.Close()
			return nil, err
		}
		reps = append(reps, x)
	}
	rows.Close()
	in := make([]stats.TrendInput, 0, len(reps))
	seen := map[string]bool{}
	for i := len(reps) - 1; i >= 0; i-- { // по возрастанию дат
		r := reps[i]
		key := r.df + "|" + r.dt
		if seen[key] { // один отчёт на период (последний созданный)
			continue
		}
		seen[key] = true
		items, err := s.items(ctx, r.id, true)
		if err != nil {
			return nil, err
		}
		var obs []stats.Observation
		found := false
		for _, it := range items {
			if it.Status != "done" {
				continue
			}
			if ageCode == "" || ageCode == "ALL" || it.AgeRangeCode == ageCode {
				obs = append(obs, it.Observations...)
				found = true
			}
		}
		if !found {
			continue
		}
		obs = stats.DropSparseDays(obs, p.MinDailyN)
		sum := stats.Describe(obs, p)
		in = append(in, stats.TrendInput{ReportID: r.id, DateFrom: r.df, DateTo: r.dt, N: sum.N, Median: sum.Median, Mean: sum.Mean,
			PctHigh: sum.PctHigh, PctLow: sum.PctLow, BiasIndex: sum.BiasIndex, NormMedian: sum.NormMedian})
	}
	res := stats.AnalyzeTrend(in, p)
	return &res, nil
}
