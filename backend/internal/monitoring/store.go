package monitoring

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound — запись не найдена.
var ErrNotFound = errors.New("not_found")

// Store — доступ к таблицам мониторинга.
type Store struct {
	db *pgxpool.Pool
}

func NewStore(db *pgxpool.Pool) *Store { return &Store{db: db} }

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// ---------- конфигурации ----------

const configCols = `id, name, group_id, test_code, sex, age_range_ids, ewma_lambda::float8, cusum_k::float8, cusum_h::float8, min_n,
	to_char(baseline_start,'YYYY-MM-DD'), to_char(baseline_end,'YYYY-MM-DD'), baseline_target::float8, baseline_sigma::float8,
	active, equipment_id, created_by, created_at, updated_at, chart_limits, qc_aliases`

func scanConfig(r pgx.Row) (*Config, error) {
	var c Config
	err := r.Scan(&c.ID, &c.Name, &c.GroupID, &c.TestCode, &c.Sex, &c.AgeRangeIDs, &c.EWMALambda, &c.CUSUMk, &c.CUSUMh, &c.MinN,
		&c.BaselineStart, &c.BaselineEnd, &c.BaselineTarget, &c.BaselineSigma,
		&c.Active, &c.EquipmentID, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt, &c.ChartLimits, &c.QCAliases)
	if c.QCAliases == nil {
		c.QCAliases = []string{}
	}
	if c.AgeRangeIDs == nil {
		c.AgeRangeIDs = []int64{}
	}
	return &c, err
}

// ListConfigs — все конфигурации (onlyActive — только активные).
func (s *Store) ListConfigs(ctx context.Context, onlyActive bool) ([]Config, error) {
	q := `SELECT ` + configCols + ` FROM monitoring_configs`
	if onlyActive {
		q += ` WHERE active`
	}
	rows, err := s.db.Query(ctx, q+` ORDER BY COALESCE(NULLIF(name, ''), test_code), id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Config{}
	for rows.Next() {
		c, err := scanConfig(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (s *Store) GetConfig(ctx context.Context, id int) (*Config, error) {
	c, err := scanConfig(s.db.QueryRow(ctx, `SELECT `+configCols+` FROM monitoring_configs WHERE id=$1`, id))
	return c, notFound(err)
}

// ConfigInput — редактируемые поля конфигурации.
type ConfigInput struct {
	Name           string   `json:"name"`
	GroupID        *int     `json:"groupId"`
	TestCode       string   `json:"testCode"`
	Sex            string   `json:"sex"`
	AgeRangeIDs    []int64  `json:"ageRangeIds"`
	EWMALambda     *float64 `json:"ewmaLambda"`
	CUSUMk         *float64 `json:"cusumK"`
	CUSUMh         *float64 `json:"cusumH"`
	MinN           *int     `json:"minN"`
	BaselineStart  *string  `json:"baselineStart"`
	BaselineEnd    *string  `json:"baselineEnd"`
	BaselineTarget *float64 `json:"baselineTarget"`
	BaselineSigma  *float64 `json:"baselineSigma"`
	Active         *bool    `json:"active"`
	EquipmentID    *int64   `json:"equipmentId"`
	QCAliases      []string `json:"qcAliases"`
}

// Normalize проверяет и дополняет значения по умолчанию. Ошибка — машинный код.
func (in *ConfigInput) Normalize() error {
	in.TestCode = strings.TrimSpace(in.TestCode)
	if in.TestCode == "" {
		return errors.New("test_code_required")
	}
	in.Name = strings.TrimSpace(in.Name)
	if len([]rune(in.Name)) > 200 {
		return errors.New("too_long")
	}
	if in.GroupID != nil && *in.GroupID <= 0 {
		in.GroupID = nil
	}
	switch in.Sex {
	case "":
		in.Sex = SexBoth
	case SexMale, SexFemale, SexBoth:
	default:
		return errors.New("bad_sex")
	}
	def := func(p **float64, v float64) {
		if *p == nil {
			*p = &v
		}
	}
	def(&in.EWMALambda, 0.2)
	def(&in.CUSUMk, 0.5)
	def(&in.CUSUMh, 5)
	if in.MinN == nil {
		v := 20
		in.MinN = &v
	}
	if in.Active == nil {
		v := true
		in.Active = &v
	}
	if *in.EWMALambda <= 0 || *in.EWMALambda > 1 {
		return errors.New("bad_ewma_lambda")
	}
	if *in.CUSUMk < 0 || *in.CUSUMk >= 10 {
		return errors.New("bad_cusum_k")
	}
	if *in.CUSUMh <= 0 || *in.CUSUMh >= 100 {
		return errors.New("bad_cusum_h")
	}
	if *in.MinN < 1 || *in.MinN > 100000 {
		return errors.New("bad_min_n")
	}
	if in.BaselineSigma != nil && *in.BaselineSigma <= 0 {
		return errors.New("bad_baseline_sigma")
	}
	for _, p := range []*string{in.BaselineStart, in.BaselineEnd} {
		if p != nil && *p != "" {
			if _, err := time.Parse("2006-01-02", *p); err != nil {
				return errors.New("bad_date")
			}
		}
	}
	if in.BaselineStart != nil && *in.BaselineStart == "" {
		in.BaselineStart = nil
	}
	if in.BaselineEnd != nil && *in.BaselineEnd == "" {
		in.BaselineEnd = nil
	}
	if in.BaselineStart != nil && in.BaselineEnd != nil && *in.BaselineStart > *in.BaselineEnd {
		return errors.New("bad_period")
	}
	if in.EquipmentID != nil && *in.EquipmentID <= 0 {
		in.EquipmentID = nil
	}
	if in.AgeRangeIDs == nil {
		in.AgeRangeIDs = []int64{}
	}
	al, err := NormalizeQCAliases(in.TestCode, in.QCAliases)
	if err != nil {
		return err
	}
	in.QCAliases = al
	return nil
}

// MaxQCAliases — предел числа алиасов контроля в конфигурации.
const MaxQCAliases = 20

// NormalizeQCAliases — алиасы без пустых, дублей (без учёта регистра) и собственного кода теста.
func NormalizeQCAliases(own string, in []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{strings.ToLower(strings.TrimSpace(own)): true}
	for _, a := range in {
		a = strings.TrimSpace(a)
		k := strings.ToLower(a)
		if a == "" || seen[k] {
			continue
		}
		if len([]rune(a)) > 100 {
			return nil, errors.New("too_long")
		}
		seen[k] = true
		out = append(out, a)
	}
	if len(out) > MaxQCAliases {
		return nil, errors.New("too_many_aliases")
	}
	return out, nil
}

func (s *Store) CreateConfig(ctx context.Context, in ConfigInput, by *int64) (int, error) {
	var id int
	err := s.db.QueryRow(ctx, `INSERT INTO monitoring_configs (test_code, sex, age_range_ids, ewma_lambda, cusum_k, cusum_h, min_n,
		baseline_start, baseline_end, baseline_target, baseline_sigma, active, equipment_id, created_by, name, group_id, qc_aliases)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8::date,$9::date,$10,$11,$12,$13,$14,$15,$16,$17) RETURNING id`,
		in.TestCode, in.Sex, in.AgeRangeIDs, *in.EWMALambda, *in.CUSUMk, *in.CUSUMh, *in.MinN,
		in.BaselineStart, in.BaselineEnd, in.BaselineTarget, in.BaselineSigma, *in.Active, in.EquipmentID, by,
		in.Name, in.GroupID, qcAliasesArg(in.QCAliases)).Scan(&id)
	return id, err
}

func (s *Store) UpdateConfig(ctx context.Context, id int, in ConfigInput) error {
	ct, err := s.db.Exec(ctx, `UPDATE monitoring_configs SET test_code=$2, sex=$3, age_range_ids=$4, ewma_lambda=$5, cusum_k=$6,
		cusum_h=$7, min_n=$8, baseline_start=$9::date, baseline_end=$10::date, baseline_target=$11, baseline_sigma=$12,
		active=$13, equipment_id=$14, name=$15, group_id=$16, qc_aliases=$17, updated_at=now() WHERE id=$1`,
		id, in.TestCode, in.Sex, in.AgeRangeIDs, *in.EWMALambda, *in.CUSUMk, *in.CUSUMh, *in.MinN,
		in.BaselineStart, in.BaselineEnd, in.BaselineTarget, in.BaselineSigma, *in.Active, in.EquipmentID,
		in.Name, in.GroupID, qcAliasesArg(in.QCAliases))
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func qcAliasesArg(a []string) []string {
	if a == nil {
		return []string{}
	}
	return a
}

func (s *Store) DeleteConfig(ctx context.Context, id int) error {
	ct, err := s.db.Exec(ctx, `DELETE FROM monitoring_configs WHERE id=$1`, id)
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ---------- возрастные группы ----------

// AgeRange — возрастная группа справочника.
type AgeRange struct {
	ID   int64
	From int
	To   int
}

// AgeRanges возвращает группы по id (пустой ids — все активные группы справочника).
func (s *Store) AgeRanges(ctx context.Context, ids []int64) ([]AgeRange, error) {
	q := `SELECT id, age_from, age_to FROM age_ranges WHERE is_active ORDER BY sort_order, age_from`
	args := []any{}
	if len(ids) > 0 {
		q = `SELECT id, age_from, age_to FROM age_ranges WHERE id = ANY($1) ORDER BY sort_order, age_from`
		args = append(args, ids)
	}
	rows, err := s.db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AgeRange
	for rows.Next() {
		var a AgeRange
		if err := rows.Scan(&a.ID, &a.From, &a.To); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ---------- суточная статистика ----------

const statCols = `id, config_id, to_char(stat_date,'YYYY-MM-DD'), sex, age_range_id, equipment_id, equipment_name, n, mean_val::float8, median_val::float8,
	trimmed_mean::float8, sd_val::float8, iqr_val::float8, p10::float8, p25::float8, p75::float8, p90::float8,
	val_min::float8, val_max::float8, ewma::float8, cusum_pos::float8, cusum_neg::float8, created_at`

func scanStat(r pgx.Row) (*DailyStat, error) {
	var d DailyStat
	err := r.Scan(&d.ID, &d.ConfigID, &d.StatDate, &d.Sex, &d.AgeRangeID, &d.EquipmentID, &d.EquipmentName, &d.N, &d.Mean, &d.Median, &d.TrimmedMean,
		&d.SD, &d.IQR, &d.P10, &d.P25, &d.P75, &d.P90, &d.ValMin, &d.ValMax, &d.EWMA, &d.CUSUMPos, &d.CUSUMNeg, &d.CreatedAt)
	return &d, err
}

// UpsertStat сохраняет точку (повторный сбор за ту же дату перезаписывает её).
func (s *Store) UpsertStat(ctx context.Context, d DailyStat) error {
	_, err := s.db.Exec(ctx, `INSERT INTO monitoring_daily_stats (config_id, stat_date, sex, age_range_id, n, mean_val, median_val,
		trimmed_mean, sd_val, iqr_val, p10, p25, p75, p90, val_min, val_max, ewma, cusum_pos, cusum_neg, equipment_id, equipment_name)
		VALUES ($1,$2::date,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21)
		ON CONFLICT (config_id, stat_date, sex, (COALESCE(age_range_id, -1)), (COALESCE(equipment_id, -1))) DO UPDATE SET
		equipment_name=EXCLUDED.equipment_name, n=EXCLUDED.n, mean_val=EXCLUDED.mean_val, median_val=EXCLUDED.median_val, trimmed_mean=EXCLUDED.trimmed_mean,
		sd_val=EXCLUDED.sd_val, iqr_val=EXCLUDED.iqr_val, p10=EXCLUDED.p10, p25=EXCLUDED.p25, p75=EXCLUDED.p75,
		p90=EXCLUDED.p90, val_min=EXCLUDED.val_min, val_max=EXCLUDED.val_max, ewma=EXCLUDED.ewma,
		cusum_pos=EXCLUDED.cusum_pos, cusum_neg=EXCLUDED.cusum_neg, created_at=now()`,
		d.ConfigID, d.StatDate, d.Sex, d.AgeRangeID, d.N, d.Mean, d.Median, d.TrimmedMean, d.SD, d.IQR,
		d.P10, d.P25, d.P75, d.P90, d.ValMin, d.ValMax, d.EWMA, d.CUSUMPos, d.CUSUMNeg, d.EquipmentID, d.EquipmentName)
	return err
}

// PrevStats — до limit последних точек серии строго раньше date, от новых к старым.
func (s *Store) PrevStats(ctx context.Context, cfgID int, k SeriesKey, date string, limit int) ([]DailyStat, error) {
	return s.queryStats(ctx, `SELECT `+statCols+` FROM monitoring_daily_stats
		WHERE config_id=$1 AND sex=$2 AND COALESCE(age_range_id,-1)=COALESCE($3::bigint,-1)
		AND COALESCE(equipment_id,-1)=COALESCE($4::bigint,-1) AND stat_date < $5::date
		ORDER BY stat_date DESC LIMIT $6`, cfgID, k.Sex, k.AgeRangeID, k.EquipmentID, date, limit)
}

// SeriesStatsFrom — точки серии с датой > after (по возрастанию даты).
func (s *Store) SeriesStatsFrom(ctx context.Context, cfgID int, k SeriesKey, after string) ([]DailyStat, error) {
	return s.queryStats(ctx, `SELECT `+statCols+` FROM monitoring_daily_stats
		WHERE config_id=$1 AND sex=$2 AND COALESCE(age_range_id,-1)=COALESCE($3::bigint,-1)
		AND COALESCE(equipment_id,-1)=COALESCE($4::bigint,-1) AND stat_date > $5::date
		ORDER BY stat_date`, cfgID, k.Sex, k.AgeRangeID, k.EquipmentID, after)
}

// ResetCUSUMUntil обнуляет CUSUM серии по дату конца базового периода включительно: внутри базового периода
// (и до него) CUSUM не накапливается, а значения, посчитанные от прежней базовой линии, устарели.
func (s *Store) ResetCUSUMUntil(ctx context.Context, cfgID int, k SeriesKey, end string) error {
	_, err := s.db.Exec(ctx, `UPDATE monitoring_daily_stats SET cusum_pos=0, cusum_neg=0
		WHERE config_id=$1 AND sex=$2 AND COALESCE(age_range_id,-1)=COALESCE($3::bigint,-1)
		AND COALESCE(equipment_id,-1)=COALESCE($4::bigint,-1) AND stat_date <= $5::date
		AND (cusum_pos<>0 OR cusum_neg<>0)`, cfgID, k.Sex, k.AgeRangeID, k.EquipmentID, end)
	return err
}

func (s *Store) queryStats(ctx context.Context, q string, args ...any) ([]DailyStat, error) {
	rows, err := s.db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DailyStat
	for rows.Next() {
		d, err := scanStat(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// RecentEquipment — приборы (id → название), у которых в серии пола были точки с n > 0
// в интервале [since, before). Нужны, чтобы отметить «нет данных» у прибора, пропавшего из выгрузки.
func (s *Store) RecentEquipment(ctx context.Context, cfgID int, sex, since, before string) (map[int64]string, error) {
	rows, err := s.db.Query(ctx, `SELECT equipment_id, max(equipment_name) FROM monitoring_daily_stats
		WHERE config_id=$1 AND equipment_id IS NOT NULL AND stat_date >= $2::date AND stat_date < $3::date
		AND sex=$4 AND age_range_id IS NULL AND n > 0 GROUP BY equipment_id`, cfgID, since, before, sex)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

// LastStatDate — последняя дата суточной статистики конфигурации ("" — данных нет).
func (s *Store) LastStatDate(ctx context.Context, cfgID int) (string, error) {
	var d string
	err := s.db.QueryRow(ctx, `SELECT COALESCE(to_char(max(stat_date),'YYYY-MM-DD'),'') FROM monitoring_daily_stats
		WHERE config_id=$1`, cfgID).Scan(&d)
	return d, err
}

// DeviceDates — даты (> after), на которые у пола есть точки отдельных приборов.
func (s *Store) DeviceDates(ctx context.Context, cfgID int, sex, after string) (map[string]bool, error) {
	rows, err := s.db.Query(ctx, `SELECT DISTINCT to_char(stat_date,'YYYY-MM-DD') FROM monitoring_daily_stats
		WHERE config_id=$1 AND equipment_id IS NOT NULL AND stat_date > $2::date AND sex=$3`, cfgID, after, sex)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, err
		}
		out[d] = true
	}
	return out, rows.Err()
}

// ---------- базовые линии серий ----------

const baselineCols = `config_id, sex, age_range_id, equipment_id, equipment_name, to_char(baseline_start,'YYYY-MM-DD'),
	to_char(baseline_end,'YYYY-MM-DD'), target::float8, sigma::float8, days, updated_at`

// Baselines — базовые линии всех серий конфигурации.
func (s *Store) Baselines(ctx context.Context, cfgID int) ([]SeriesBaseline, error) {
	rows, err := s.db.Query(ctx, `SELECT `+baselineCols+` FROM monitoring_baselines WHERE config_id=$1
		ORDER BY equipment_id NULLS FIRST, sex, age_range_id NULLS FIRST`, cfgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SeriesBaseline{}
	for rows.Next() {
		var b SeriesBaseline
		if err := rows.Scan(&b.ConfigID, &b.Sex, &b.AgeRangeID, &b.EquipmentID, &b.EquipmentName, &b.Start, &b.End,
			&b.Target, &b.Sigma, &b.Days, &b.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// BaselineMap — базовые линии конфигурации по ключу серии.
func (s *Store) BaselineMap(ctx context.Context, cfgID int) (map[string]SeriesBaseline, error) {
	list, err := s.Baselines(ctx, cfgID)
	if err != nil {
		return nil, err
	}
	m := make(map[string]SeriesBaseline, len(list))
	for _, b := range list {
		m[b.Key().id()] = b
	}
	return m, nil
}

// UpsertBaseline сохраняет базовую линию серии.
func (s *Store) UpsertBaseline(ctx context.Context, b SeriesBaseline) error {
	_, err := s.db.Exec(ctx, `INSERT INTO monitoring_baselines (config_id, sex, age_range_id, equipment_id, equipment_name,
		baseline_start, baseline_end, target, sigma, days) VALUES ($1,$2,$3,$4,$5,$6::date,$7::date,$8,$9,$10)
		ON CONFLICT (config_id, sex, (COALESCE(age_range_id, -1)), (COALESCE(equipment_id, -1))) DO UPDATE SET
		equipment_name=EXCLUDED.equipment_name, baseline_start=EXCLUDED.baseline_start, baseline_end=EXCLUDED.baseline_end,
		target=EXCLUDED.target, sigma=EXCLUDED.sigma, days=EXCLUDED.days, updated_at=now()`,
		b.ConfigID, b.Sex, b.AgeRangeID, b.EquipmentID, b.EquipmentName, b.Start, b.End, b.Target, b.Sigma, b.Days)
	return err
}

// ListSeries — серии конфигурации по сохранённой статистике с их базовыми линиями.
func (s *Store) ListSeries(ctx context.Context, cfgID int) ([]Series, error) {
	rows, err := s.db.Query(ctx, `SELECT sex, age_range_id, equipment_id, max(equipment_name),
		to_char(min(stat_date),'YYYY-MM-DD'), to_char(max(stat_date),'YYYY-MM-DD'), count(*), COALESCE(sum(n),0)
		FROM monitoring_daily_stats WHERE config_id=$1 GROUP BY sex, age_range_id, equipment_id
		ORDER BY equipment_id NULLS LAST, sex, age_range_id NULLS FIRST`, cfgID)
	if err != nil {
		return nil, err
	}
	out := []Series{}
	for rows.Next() {
		var x Series
		if err := rows.Scan(&x.Sex, &x.AgeRangeID, &x.EquipmentID, &x.EquipmentName, &x.FirstDate, &x.LastDate,
			&x.Points, &x.TotalN); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, x)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	bm, err := s.BaselineMap(ctx, cfgID)
	if err != nil {
		return nil, err
	}
	for i := range out {
		k := SeriesKey{Sex: out[i].Sex, AgeRangeID: out[i].AgeRangeID, EquipmentID: out[i].EquipmentID}
		if b, ok := bm[k.id()]; ok {
			b := b
			out[i].Baseline = &b
		}
	}
	return out, nil
}

// StatFilter — фильтр выборки суточной статистики.
type StatFilter struct {
	ConfigID   int
	From, To   string // YYYY-MM-DD, пусто — без границы
	Sex        string
	AgeRangeID *int64 // nil — все; указатель на 0 — только агрегированная строка (age_range_id IS NULL)
	// EquipmentID: nil — все строки; указатель на 0 — только сводная по приборам (equipment_id IS NULL).
	EquipmentID *int64
}

// equipmentCond — условие фильтра по прибору (nil — без фильтра, 0 — сводная строка).
func equipmentCond(col string, id *int64, add func(string, any)) (string, bool) {
	if id == nil {
		return "", false
	}
	if *id == 0 {
		return col + " IS NULL", true
	}
	add(col+" = $%d", *id)
	return "", false
}

func (s *Store) ListStats(ctx context.Context, f StatFilter) ([]DailyStat, error) {
	where := []string{"config_id=$1"}
	args := []any{f.ConfigID}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if f.From != "" {
		add("stat_date >= $%d::date", f.From)
	}
	if f.To != "" {
		add("stat_date <= $%d::date", f.To)
	}
	if f.Sex != "" {
		add("sex = $%d", f.Sex)
	}
	if f.AgeRangeID != nil {
		if *f.AgeRangeID == 0 {
			where = append(where, "age_range_id IS NULL")
		} else {
			add("age_range_id = $%d", *f.AgeRangeID)
		}
	}
	if c, ok := equipmentCond("equipment_id", f.EquipmentID, add); ok {
		where = append(where, c)
	}
	rows, err := s.db.Query(ctx, `SELECT `+statCols+` FROM monitoring_daily_stats WHERE `+strings.Join(where, " AND ")+
		` ORDER BY stat_date, sex, equipment_id NULLS FIRST, age_range_id NULLS FIRST LIMIT 50000`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DailyStat{}
	for rows.Next() {
		d, err := scanStat(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// ---------- тревоги ----------

const alertCols = `a.id, a.config_id, to_char(a.stat_date,'YYYY-MM-DD') AS stat_day, a.alert_type, a.sex, a.age_range_id,
	a.equipment_id, a.equipment_name, a.value::float8,
	a.threshold_val::float8, a.message, a.acknowledged, a.ack_by, a.ack_at, a.created_at`

// ReplaceAlerts заменяет неподтверждённые тревоги точки (config, date, серия) новым набором;
// подтверждённые тревоги того же типа не дублируются.
func (s *Store) ReplaceAlerts(ctx context.Context, cfgID int, date string, k SeriesKey, equipName string, alerts []Alert) error {
	sex, ageRangeID, eq := k.Sex, k.AgeRangeID, k.EquipmentID
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM monitoring_alerts WHERE config_id=$1 AND stat_date=$2::date AND sex=$3
		AND COALESCE(age_range_id,-1)=COALESCE($4::bigint,-1) AND COALESCE(equipment_id,-1)=COALESCE($5::bigint,-1)
		AND NOT acknowledged`, cfgID, date, sex, ageRangeID, eq); err != nil {
		return err
	}
	for _, a := range alerts {
		if _, err := tx.Exec(ctx, `INSERT INTO monitoring_alerts (config_id, stat_date, alert_type, sex, age_range_id, value,
			threshold_val, message, equipment_id, equipment_name)
			SELECT $1,$2::date,$3,$4,$5,$6,$7,$8,$9,$10
			WHERE NOT EXISTS (SELECT 1 FROM monitoring_alerts WHERE config_id=$1 AND stat_date=$2::date AND alert_type=$3
				AND sex=$4 AND COALESCE(age_range_id,-1)=COALESCE($5::bigint,-1)
				AND COALESCE(equipment_id,-1)=COALESCE($9::bigint,-1) AND acknowledged)`,
			cfgID, date, a.AlertType, sex, ageRangeID, a.Value, a.ThresholdVal, a.Message, eq, equipName); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// AlertFilter — фильтр тревог.
type AlertFilter struct {
	ConfigID int // 0 — все конфигурации
	From, To string
	Ack      *bool
	// Severities — фильтр по уровням (машинные коды); пусто — все.
	Severities []string
	// EquipmentID: nil — все; 0 — только сводная строка; > 0 — прибор.
	EquipmentID *int64
}

// ListAlerts — тревоги по фильтру; сортировка: уровень (critical → info), затем дата и id по убыванию.
func (s *Store) ListAlerts(ctx context.Context, f AlertFilter) ([]Alert, error) {
	where := []string{"TRUE"}
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if f.ConfigID > 0 {
		add("a.config_id = $%d", f.ConfigID)
	}
	if f.From != "" {
		add("a.stat_date >= $%d::date", f.From)
	}
	if f.To != "" {
		add("a.stat_date <= $%d::date", f.To)
	}
	if f.Ack != nil {
		add("a.acknowledged = $%d", *f.Ack)
	}
	if c, ok := equipmentCond("a.equipment_id", f.EquipmentID, add); ok {
		where = append(where, c)
	}
	outer := "TRUE"
	if len(f.Severities) > 0 {
		// Предфильтр по типам (индекс config_id, alert_type), точный уровень — во внешнем запросе
		add("a.alert_type = ANY($%d)", alertTypesFor(f.Severities))
		args = append(args, f.Severities)
		outer = fmt.Sprintf("x.severity = ANY($%d)", len(args))
	}
	q := `SELECT * FROM (SELECT ` + alertCols + `, ` + severitySQL + ` AS severity
		FROM monitoring_alerts a LEFT JOIN monitoring_baselines bl ON bl.config_id = a.config_id AND bl.sex = a.sex
			AND COALESCE(bl.age_range_id,-1) = COALESCE(a.age_range_id,-1)
			AND COALESCE(bl.equipment_id,-1) = COALESCE(a.equipment_id,-1)
		WHERE ` + strings.Join(where, " AND ") + `) x WHERE ` + outer + `
		ORDER BY CASE x.severity WHEN 'critical' THEN 0 WHEN 'warning' THEN 1 ELSE 2 END, x.stat_day DESC, x.id DESC LIMIT 5000`
	rows, err := s.db.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Alert{}
	for rows.Next() {
		var a Alert
		if err := rows.Scan(&a.ID, &a.ConfigID, &a.StatDate, &a.AlertType, &a.Sex, &a.AgeRangeID, &a.EquipmentID, &a.EquipmentName, &a.Value, &a.ThresholdVal,
			&a.Message, &a.Acknowledged, &a.AckBy, &a.AckAt, &a.CreatedAt, &a.Severity); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

func (s *Store) AckAlert(ctx context.Context, id int64, by int64) error {
	ct, err := s.db.Exec(ctx, `UPDATE monitoring_alerts SET acknowledged=TRUE, ack_by=$2, ack_at=now() WHERE id=$1`, id, by)
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ---------- события ----------

const eventCols = `id, config_id, test_code, equipment_id, to_char(event_date,'YYYY-MM-DD'), event_at, event_type, lot,
	description, source, external_system, external_id, created_by, created_at`

func scanEvent(r pgx.Row) (*Event, error) {
	var e Event
	err := r.Scan(&e.ID, &e.ConfigID, &e.TestCode, &e.EquipmentID, &e.EventDate, &e.EventAt, &e.EventType, &e.Lot,
		&e.Description, &e.Source, &e.ExternalSystem, &e.ExternalID, &e.CreatedBy, &e.CreatedAt)
	return &e, err
}

// EventInput — данные события (ручной ввод, внешняя система или система).
type EventInput struct {
	ConfigID       *int       `json:"configId"`
	TestCode       string     `json:"testCode"`
	EquipmentID    *int64     `json:"equipmentId"`
	EventDate      string     `json:"eventDate"` // YYYY-MM-DD; если пусто — из eventAt или сегодня
	EventAt        *time.Time `json:"eventAt"`   // RFC 3339
	EventType      string     `json:"eventType"`
	Lot            string     `json:"lot"`
	Description    string     `json:"description"`
	ExternalSystem string     `json:"externalSystem"`
	ExternalID     string     `json:"externalId"`
	Source         string     `json:"-"`
}

// Normalize проверяет событие. loc — часовой пояс для даты из eventAt. Ошибка — машинный код.
func (in *EventInput) Normalize(loc *time.Location) error {
	in.TestCode = strings.TrimSpace(in.TestCode)
	in.EventType = strings.TrimSpace(in.EventType)
	if in.EventType == "recalibration" {
		in.EventType = EventCalibration
	}
	if !EventTypes[in.EventType] {
		return errors.New("bad_event_type")
	}
	if in.ConfigID != nil && *in.ConfigID <= 0 {
		in.ConfigID = nil
	}
	if in.EquipmentID != nil && *in.EquipmentID <= 0 {
		return errors.New("bad_equipment")
	}
	// Без конфигурации и теста событие относится ко всему прибору (ремонт, ТО, обновление ПО).
	if in.ConfigID == nil && in.TestCode == "" && in.EquipmentID == nil {
		return errors.New("test_code_required")
	}
	if loc == nil {
		loc = time.UTC
	}
	in.EventDate = strings.TrimSpace(in.EventDate)
	switch {
	case in.EventDate != "":
		if _, err := time.Parse("2006-01-02", in.EventDate); err != nil {
			return errors.New("bad_date")
		}
	case in.EventAt != nil:
		in.EventDate = in.EventAt.In(loc).Format("2006-01-02")
	default:
		in.EventDate = time.Now().In(loc).Format("2006-01-02")
	}
	if len(in.Lot) > 200 || len(in.Description) > 4000 || len(in.ExternalSystem) > 200 || len(in.ExternalID) > 200 {
		return errors.New("too_long")
	}
	switch in.Source {
	case "":
		in.Source = "manual"
	case "manual", "external", "system":
	default:
		return errors.New("bad_source")
	}
	return nil
}

func nz(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}

// CreateEvent сохраняет событие. Для событий внешних систем с externalId повтор не создаёт дубль,
// а обновляет существующее событие; created=false в этом случае.
func (s *Store) CreateEvent(ctx context.Context, in EventInput, by *int64) (id int64, created bool, err error) {
	extSys := nz(in.ExternalSystem)
	extID := nz(in.ExternalID)
	if extID != nil && extSys == nil {
		v := ""
		extSys = &v
	}
	q := `INSERT INTO monitoring_events (config_id, test_code, equipment_id, event_date, event_at, event_type, lot, description,
		source, external_system, external_id, created_by) VALUES ($1,$2,$3,$4::date,$5,$6,$7,$8,$9,$10,$11,$12)`
	if extID != nil {
		q += ` ON CONFLICT (external_system, external_id) WHERE external_id IS NOT NULL DO UPDATE SET
			config_id=EXCLUDED.config_id, test_code=EXCLUDED.test_code, equipment_id=EXCLUDED.equipment_id,
			event_date=EXCLUDED.event_date, event_at=EXCLUDED.event_at, event_type=EXCLUDED.event_type,
			lot=EXCLUDED.lot, description=EXCLUDED.description`
	}
	q += ` RETURNING id, (xmax = 0)`
	err = s.db.QueryRow(ctx, q, in.ConfigID, nz(in.TestCode), in.EquipmentID, in.EventDate, in.EventAt, in.EventType,
		nz(in.Lot), nz(in.Description), in.Source, extSys, extID, by).Scan(&id, &created)
	return id, created, err
}

func (s *Store) GetEvent(ctx context.Context, id int64) (*Event, error) {
	e, err := scanEvent(s.db.QueryRow(ctx, `SELECT `+eventCols+` FROM monitoring_events WHERE id=$1`, id))
	return e, notFound(err)
}

// UpdateEvent изменяет ручное событие реестра (тип, дату/время, прибор, тест, лот, описание).
func (s *Store) UpdateEvent(ctx context.Context, id int64, in EventInput) error {
	ct, err := s.db.Exec(ctx, `UPDATE monitoring_events SET config_id=$2, test_code=$3, equipment_id=$4, event_date=$5::date,
		event_at=$6, event_type=$7, lot=$8, description=$9 WHERE id=$1`,
		id, in.ConfigID, nz(in.TestCode), in.EquipmentID, in.EventDate, in.EventAt, in.EventType, nz(in.Lot), nz(in.Description))
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) DeleteEvent(ctx context.Context, id int64) error {
	ct, err := s.db.Exec(ctx, `DELETE FROM monitoring_events WHERE id=$1`, id)
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// EventFilter — фильтр событий.
type EventFilter struct {
	ConfigID    int    // события конфигурации и события с её кодом теста/прибором
	TestCode    string // без конфигурации: по коду теста
	EquipmentID *int64 // без конфигурации: по прибору (события без прибора тоже попадают)
	From, To    string
}

// ListEvents — события для графика. Для конфигурации берутся события, привязанные к ней, и
// события по тому же коду теста: без прибора — всегда, с прибором — если прибор конфигурации
// не задан или совпадает.
func (s *Store) ListEvents(ctx context.Context, f EventFilter) ([]Event, error) {
	where := []string{"TRUE"}
	args := []any{}
	add := func(cond string, v ...any) {
		idx := make([]any, len(v))
		for i := range v {
			args = append(args, v[i])
			idx[i] = len(args)
		}
		where = append(where, fmt.Sprintf(cond, idx...))
	}
	if f.ConfigID > 0 {
		cfg, err := s.GetConfig(ctx, f.ConfigID)
		if err != nil {
			return nil, err
		}
		// События всего прибора (без теста) — для конфигурации с этим прибором или без прибора.
		add(`(config_id = $%d OR (config_id IS NULL AND test_code = $%d
			AND (equipment_id IS NULL OR $%d::bigint IS NULL OR equipment_id = $%d::bigint))
			OR (config_id IS NULL AND test_code IS NULL AND ($%d::bigint IS NULL OR equipment_id = $%d::bigint)))`,
			cfg.ID, cfg.TestCode, cfg.EquipmentID, cfg.EquipmentID, cfg.EquipmentID, cfg.EquipmentID)
	} else {
		if f.TestCode != "" {
			// События теста и события всего прибора (без теста)
			add("(test_code = $%d OR (test_code IS NULL AND config_id IS NULL))", f.TestCode)
		}
		if f.EquipmentID != nil {
			add("(equipment_id IS NULL OR equipment_id = $%d)", *f.EquipmentID)
		}
	}
	if f.From != "" {
		add("event_date >= $%d::date", f.From)
	}
	if f.To != "" {
		add("event_date <= $%d::date", f.To)
	}
	rows, err := s.db.Query(ctx, `SELECT `+eventCols+` FROM monitoring_events WHERE `+strings.Join(where, " AND ")+
		` ORDER BY event_date, event_at NULLS LAST, id LIMIT 5000`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Event{}
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}
