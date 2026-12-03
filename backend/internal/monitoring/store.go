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
	active, equipment_id, created_by, created_at, updated_at`

func scanConfig(r pgx.Row) (*Config, error) {
	var c Config
	err := r.Scan(&c.ID, &c.Name, &c.GroupID, &c.TestCode, &c.Sex, &c.AgeRangeIDs, &c.EWMALambda, &c.CUSUMk, &c.CUSUMh, &c.MinN,
		&c.BaselineStart, &c.BaselineEnd, &c.BaselineTarget, &c.BaselineSigma,
		&c.Active, &c.EquipmentID, &c.CreatedBy, &c.CreatedAt, &c.UpdatedAt)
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
	return nil
}

func (s *Store) CreateConfig(ctx context.Context, in ConfigInput, by *int64) (int, error) {
	var id int
	err := s.db.QueryRow(ctx, `INSERT INTO monitoring_configs (test_code, sex, age_range_ids, ewma_lambda, cusum_k, cusum_h, min_n,
		baseline_start, baseline_end, baseline_target, baseline_sigma, active, equipment_id, created_by, name, group_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8::date,$9::date,$10,$11,$12,$13,$14,$15,$16) RETURNING id`,
		in.TestCode, in.Sex, in.AgeRangeIDs, *in.EWMALambda, *in.CUSUMk, *in.CUSUMh, *in.MinN,
		in.BaselineStart, in.BaselineEnd, in.BaselineTarget, in.BaselineSigma, *in.Active, in.EquipmentID, by,
		in.Name, in.GroupID).Scan(&id)
	return id, err
}

func (s *Store) UpdateConfig(ctx context.Context, id int, in ConfigInput) error {
	ct, err := s.db.Exec(ctx, `UPDATE monitoring_configs SET test_code=$2, sex=$3, age_range_ids=$4, ewma_lambda=$5, cusum_k=$6,
		cusum_h=$7, min_n=$8, baseline_start=$9::date, baseline_end=$10::date, baseline_target=$11, baseline_sigma=$12,
		active=$13, equipment_id=$14, name=$15, group_id=$16, updated_at=now() WHERE id=$1`,
		id, in.TestCode, in.Sex, in.AgeRangeIDs, *in.EWMALambda, *in.CUSUMk, *in.CUSUMh, *in.MinN,
		in.BaselineStart, in.BaselineEnd, in.BaselineTarget, in.BaselineSigma, *in.Active, in.EquipmentID,
		in.Name, in.GroupID)
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Store) DeleteConfig(ctx context.Context, id int) error {
	ct, err := s.db.Exec(ctx, `DELETE FROM monitoring_configs WHERE id=$1`, id)
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// SetBaseline сохраняет рассчитанные μ0/σ и период.
func (s *Store) SetBaseline(ctx context.Context, id int, from, to time.Time, target, sigma float64) error {
	ct, err := s.db.Exec(ctx, `UPDATE monitoring_configs SET baseline_start=$2, baseline_end=$3, baseline_target=$4,
		baseline_sigma=$5, updated_at=now() WHERE id=$1`, id, from, to, target, sigma)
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

const statCols = `id, config_id, to_char(stat_date,'YYYY-MM-DD'), sex, age_range_id, n, mean_val::float8, median_val::float8,
	trimmed_mean::float8, sd_val::float8, iqr_val::float8, p10::float8, p25::float8, p75::float8, p90::float8,
	val_min::float8, val_max::float8, ewma::float8, cusum_pos::float8, cusum_neg::float8, created_at`

func scanStat(r pgx.Row) (*DailyStat, error) {
	var d DailyStat
	err := r.Scan(&d.ID, &d.ConfigID, &d.StatDate, &d.Sex, &d.AgeRangeID, &d.N, &d.Mean, &d.Median, &d.TrimmedMean,
		&d.SD, &d.IQR, &d.P10, &d.P25, &d.P75, &d.P90, &d.ValMin, &d.ValMax, &d.EWMA, &d.CUSUMPos, &d.CUSUMNeg, &d.CreatedAt)
	return &d, err
}

// UpsertStat сохраняет точку (повторный сбор за ту же дату перезаписывает её).
func (s *Store) UpsertStat(ctx context.Context, d DailyStat) error {
	_, err := s.db.Exec(ctx, `INSERT INTO monitoring_daily_stats (config_id, stat_date, sex, age_range_id, n, mean_val, median_val,
		trimmed_mean, sd_val, iqr_val, p10, p25, p75, p90, val_min, val_max, ewma, cusum_pos, cusum_neg)
		VALUES ($1,$2::date,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19)
		ON CONFLICT (config_id, stat_date, sex, (COALESCE(age_range_id, -1))) DO UPDATE SET
		n=EXCLUDED.n, mean_val=EXCLUDED.mean_val, median_val=EXCLUDED.median_val, trimmed_mean=EXCLUDED.trimmed_mean,
		sd_val=EXCLUDED.sd_val, iqr_val=EXCLUDED.iqr_val, p10=EXCLUDED.p10, p25=EXCLUDED.p25, p75=EXCLUDED.p75,
		p90=EXCLUDED.p90, val_min=EXCLUDED.val_min, val_max=EXCLUDED.val_max, ewma=EXCLUDED.ewma,
		cusum_pos=EXCLUDED.cusum_pos, cusum_neg=EXCLUDED.cusum_neg, created_at=now()`,
		d.ConfigID, d.StatDate, d.Sex, d.AgeRangeID, d.N, d.Mean, d.Median, d.TrimmedMean, d.SD, d.IQR,
		d.P10, d.P25, d.P75, d.P90, d.ValMin, d.ValMax, d.EWMA, d.CUSUMPos, d.CUSUMNeg)
	return err
}

// PrevStats — до limit последних точек серии строго раньше date, от новых к старым.
func (s *Store) PrevStats(ctx context.Context, cfgID int, sex string, ageRangeID *int64, date string, limit int) ([]DailyStat, error) {
	rows, err := s.db.Query(ctx, `SELECT `+statCols+` FROM monitoring_daily_stats
		WHERE config_id=$1 AND sex=$2 AND COALESCE(age_range_id,-1)=COALESCE($3::bigint,-1) AND stat_date < $4::date
		ORDER BY stat_date DESC LIMIT $5`, cfgID, sex, ageRangeID, date, limit)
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

// StatFilter — фильтр выборки суточной статистики.
type StatFilter struct {
	ConfigID   int
	From, To   string // YYYY-MM-DD, пусто — без границы
	Sex        string
	AgeRangeID *int64 // nil — все; указатель на 0 — только агрегированная строка (age_range_id IS NULL)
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
	rows, err := s.db.Query(ctx, `SELECT `+statCols+` FROM monitoring_daily_stats WHERE `+strings.Join(where, " AND ")+
		` ORDER BY stat_date, sex, age_range_id NULLS FIRST LIMIT 20000`, args...)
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

const alertCols = `a.id, a.config_id, to_char(a.stat_date,'YYYY-MM-DD') AS stat_day, a.alert_type, a.sex, a.age_range_id, a.value::float8,
	a.threshold_val::float8, a.message, a.acknowledged, a.ack_by, a.ack_at, a.created_at`

// ReplaceAlerts заменяет неподтверждённые тревоги точки (config, date, sex, age) новым набором;
// подтверждённые тревоги того же типа не дублируются.
func (s *Store) ReplaceAlerts(ctx context.Context, cfgID int, date, sex string, ageRangeID *int64, alerts []Alert) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM monitoring_alerts WHERE config_id=$1 AND stat_date=$2::date AND sex=$3
		AND COALESCE(age_range_id,-1)=COALESCE($4::bigint,-1) AND NOT acknowledged`, cfgID, date, sex, ageRangeID); err != nil {
		return err
	}
	for _, a := range alerts {
		if _, err := tx.Exec(ctx, `INSERT INTO monitoring_alerts (config_id, stat_date, alert_type, sex, age_range_id, value, threshold_val, message)
			SELECT $1,$2::date,$3,$4,$5,$6,$7,$8
			WHERE NOT EXISTS (SELECT 1 FROM monitoring_alerts WHERE config_id=$1 AND stat_date=$2::date AND alert_type=$3
				AND sex=$4 AND COALESCE(age_range_id,-1)=COALESCE($5::bigint,-1) AND acknowledged)`,
			cfgID, date, a.AlertType, sex, ageRangeID, a.Value, a.ThresholdVal, a.Message); err != nil {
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
	outer := "TRUE"
	if len(f.Severities) > 0 {
		// Предфильтр по типам (индекс config_id, alert_type), точный уровень — во внешнем запросе
		add("a.alert_type = ANY($%d)", alertTypesFor(f.Severities))
		args = append(args, f.Severities)
		outer = fmt.Sprintf("x.severity = ANY($%d)", len(args))
	}
	q := `SELECT * FROM (SELECT ` + alertCols + `, ` + severitySQL + ` AS severity
		FROM monitoring_alerts a JOIN monitoring_configs c ON c.id = a.config_id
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
		if err := rows.Scan(&a.ID, &a.ConfigID, &a.StatDate, &a.AlertType, &a.Sex, &a.AgeRangeID, &a.Value, &a.ThresholdVal,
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
	if in.ConfigID == nil && in.TestCode == "" {
		return errors.New("test_code_required")
	}
	if in.EquipmentID != nil && *in.EquipmentID <= 0 {
		return errors.New("bad_equipment")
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
		add(`(config_id = $%d OR (config_id IS NULL AND test_code = $%d
			AND (equipment_id IS NULL OR $%d::bigint IS NULL OR equipment_id = $%d::bigint)))`,
			cfg.ID, cfg.TestCode, cfg.EquipmentID, cfg.EquipmentID)
	} else {
		if f.TestCode != "" {
			add("test_code = $%d", f.TestCode)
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
