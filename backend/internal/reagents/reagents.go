// Package reagents — учёт вскрытия (постановки на прибор) упаковок реагентов: лот, складской номер, артикул
// производителя, срок годности, фото, дополнительные (UDF) атрибуты, признак смены лота и проверка склада.
package reagents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNotFound — запись не найдена.
var ErrNotFound = errors.New("not_found")

// Источники регистрации.
const (
	SourceWeb    = "web"
	SourceMobile = "mobile"
	SourceAPI    = "api"
)

// Типы UDF-полей.
var UDFTypes = map[string]bool{"text": true, "number": true, "date": true, "bool": true, "select": true}

// ExpirySoonDays — за сколько дней до окончания срока годности выдаётся предупреждение.
const ExpirySoonDays = 14

// Lot — регистрация вскрытия упаковки реагента.
type Lot struct {
	ID                  int64           `json:"id"`
	EquipmentID         int64           `json:"equipmentId"`
	EquipmentName       string          `json:"equipmentName"`
	TestCode            *string         `json:"testCode"`
	ReagentName         string          `json:"reagentName"`
	ManufacturerArticle string          `json:"manufacturerArticle"`
	LotNo               string          `json:"lotNo"`
	PackageNo           string          `json:"packageNo"`
	ExpiryDate          *string         `json:"expiryDate"`
	OpenedAt            time.Time       `json:"openedAt"`
	Notes               string          `json:"notes"`
	UDF                 map[string]any  `json:"udf"`
	PrevLotNo           *string         `json:"prevLotNo"`
	LotChanged          bool            `json:"lotChanged"`
	StockCheck          json.RawMessage `json:"stockCheck"`
	Source              string          `json:"source"`
	EventID             *int64          `json:"eventId"`
	CreatedBy           *int64          `json:"createdBy"`
	CreatedByName       *string         `json:"createdByName"`
	CreatedAt           time.Time       `json:"createdAt"`
	Photos              []Photo         `json:"photos"`
}

// Photo — метаданные фото (содержимое отдаётся отдельным запросом).
type Photo struct {
	ID        int64     `json:"id"`
	LotID     int64     `json:"lotId"`
	Mime      string    `json:"mime"`
	FileName  string    `json:"fileName"`
	Size      int       `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
}

// UDFField — описание дополнительного атрибута.
type UDFField struct {
	ID        int       `json:"id"`
	Code      string    `json:"code"`
	Label     string    `json:"label"`
	FieldType string    `json:"fieldType"`
	Options   []string  `json:"options"`
	Required  bool      `json:"required"`
	SortOrder int       `json:"sortOrder"`
	Active    bool      `json:"active"`
	CreatedAt time.Time `json:"createdAt"`
}

// LotInput — данные регистрации (веб, мобильное приложение, внешний API).
type LotInput struct {
	EquipmentID         int64          `json:"equipmentId"`
	EquipmentName       string         `json:"equipmentName"`
	TestCode            string         `json:"testCode"`
	ReagentName         string         `json:"reagentName"`
	ManufacturerArticle string         `json:"manufacturerArticle"`
	LotNo               string         `json:"lotNo"`
	PackageNo           string         `json:"packageNo"`
	ExpiryDate          string         `json:"expiryDate"` // YYYY-MM-DD, необязательно
	OpenedAt            *time.Time     `json:"openedAt"`   // RFC 3339; пусто — сейчас
	Notes               string         `json:"notes"`
	UDF                 map[string]any `json:"udf"`
	Source              string         `json:"source"`
}

// Normalize проверяет поля и UDF-значения по активным описаниям. Ошибка — машинный код.
func (in *LotInput) Normalize(fields []UDFField, now time.Time) error {
	in.EquipmentName = strings.TrimSpace(in.EquipmentName)
	in.TestCode = strings.TrimSpace(in.TestCode)
	in.ReagentName = strings.TrimSpace(in.ReagentName)
	in.ManufacturerArticle = strings.TrimSpace(in.ManufacturerArticle)
	in.LotNo = strings.TrimSpace(in.LotNo)
	in.PackageNo = strings.TrimSpace(in.PackageNo)
	in.ExpiryDate = strings.TrimSpace(in.ExpiryDate)
	in.Notes = strings.TrimSpace(in.Notes)
	if in.EquipmentID <= 0 {
		return errors.New("equipment_required")
	}
	if in.LotNo == "" {
		return errors.New("lot_required")
	}
	if in.ReagentName == "" && in.ManufacturerArticle == "" && in.TestCode == "" {
		return errors.New("reagent_required")
	}
	for _, v := range []string{in.EquipmentName, in.TestCode, in.ReagentName, in.ManufacturerArticle, in.LotNo, in.PackageNo} {
		if len([]rune(v)) > 200 {
			return errors.New("too_long")
		}
	}
	if len([]rune(in.Notes)) > 4000 {
		return errors.New("too_long")
	}
	if in.ExpiryDate != "" {
		if _, err := time.Parse("2006-01-02", in.ExpiryDate); err != nil {
			return errors.New("bad_date")
		}
	}
	if in.OpenedAt == nil || in.OpenedAt.IsZero() {
		t := now
		in.OpenedAt = &t
	}
	if in.OpenedAt.After(now.Add(10 * time.Minute)) {
		return errors.New("opened_in_future")
	}
	switch in.Source {
	case "":
		in.Source = SourceWeb
	case SourceWeb, SourceMobile, SourceAPI:
	default:
		return errors.New("bad_source")
	}
	udf, err := NormalizeUDF(fields, in.UDF)
	if err != nil {
		return err
	}
	in.UDF = udf
	return nil
}

// NormalizeUDF оставляет значения только активных полей, приводит типы и проверяет обязательность.
func NormalizeUDF(fields []UDFField, in map[string]any) (map[string]any, error) {
	out := map[string]any{}
	for _, f := range fields {
		if !f.Active {
			continue
		}
		v, ok := in[f.Code]
		s := ""
		if ok && v != nil {
			s = strings.TrimSpace(fmt.Sprint(v))
		}
		if s == "" {
			if f.Required {
				return nil, fmt.Errorf("udf_required:%s", f.Code)
			}
			continue
		}
		switch f.FieldType {
		case "number":
			n, err := strconv.ParseFloat(strings.ReplaceAll(s, ",", "."), 64)
			if err != nil {
				return nil, fmt.Errorf("udf_bad_value:%s", f.Code)
			}
			out[f.Code] = n
		case "date":
			if _, err := time.Parse("2006-01-02", s); err != nil {
				return nil, fmt.Errorf("udf_bad_value:%s", f.Code)
			}
			out[f.Code] = s
		case "bool":
			b, err := strconv.ParseBool(s)
			if err != nil {
				return nil, fmt.Errorf("udf_bad_value:%s", f.Code)
			}
			if !b && f.Required {
				return nil, fmt.Errorf("udf_required:%s", f.Code)
			}
			out[f.Code] = b
		case "select":
			found := false
			for _, o := range f.Options {
				found = found || o == s
			}
			if !found {
				return nil, fmt.Errorf("udf_bad_value:%s", f.Code)
			}
			out[f.Code] = s
		default:
			if len([]rune(s)) > 1000 {
				return nil, errors.New("too_long")
			}
			out[f.Code] = s
		}
	}
	return out, nil
}

// Normalize проверяет описание UDF-поля.
func (f *UDFField) Normalize() error {
	f.Code = strings.ToLower(strings.TrimSpace(f.Code))
	f.Label = strings.TrimSpace(f.Label)
	if f.Code == "" || f.Label == "" {
		return errors.New("udf_code_label_required")
	}
	for _, r := range f.Code {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_') {
			return errors.New("udf_bad_code")
		}
	}
	if len(f.Code) > 50 || len([]rune(f.Label)) > 200 {
		return errors.New("too_long")
	}
	if f.FieldType == "" {
		f.FieldType = "text"
	}
	if !UDFTypes[f.FieldType] {
		return errors.New("udf_bad_type")
	}
	opts := []string{}
	for _, o := range f.Options {
		if o = strings.TrimSpace(o); o != "" {
			opts = append(opts, o)
		}
	}
	if f.FieldType == "select" && len(opts) == 0 {
		return errors.New("udf_options_required")
	}
	f.Options = opts
	return nil
}

// ReagentKey — ключ реагента на приборе для определения смены лота: прибор + тест + артикул (или название).
func ReagentKey(testCode, article, name string) (string, string) {
	k := strings.ToLower(strings.TrimSpace(article))
	if k == "" {
		k = strings.ToLower(strings.TrimSpace(name))
	}
	return strings.ToLower(strings.TrimSpace(testCode)), k
}

// Store — доступ к таблицам reagent_*.
type Store struct{ db *pgxpool.Pool }

func NewStore(db *pgxpool.Pool) *Store { return &Store{db: db} }

const lotCols = `l.id, l.equipment_id, l.equipment_name, l.test_code, l.reagent_name, l.manufacturer_article, l.lot_no,
	l.package_no, to_char(l.expiry_date,'YYYY-MM-DD'), l.opened_at, l.notes, l.udf, l.prev_lot_no, l.lot_changed,
	l.stock_check, l.source, l.event_id, l.created_by, NULLIF(COALESCE(NULLIF(u.display_name,''), u.username),''), l.created_at`

func scanLot(r pgx.Row) (*Lot, error) {
	var l Lot
	var udf []byte
	var sc []byte
	err := r.Scan(&l.ID, &l.EquipmentID, &l.EquipmentName, &l.TestCode, &l.ReagentName, &l.ManufacturerArticle, &l.LotNo,
		&l.PackageNo, &l.ExpiryDate, &l.OpenedAt, &l.Notes, &udf, &l.PrevLotNo, &l.LotChanged, &sc, &l.Source,
		&l.EventID, &l.CreatedBy, &l.CreatedByName, &l.CreatedAt)
	if err != nil {
		return nil, err
	}
	l.UDF = map[string]any{}
	_ = json.Unmarshal(udf, &l.UDF)
	if len(sc) > 0 {
		l.StockCheck = sc
	}
	l.Photos = []Photo{}
	return &l, nil
}

// Filter — выборка регистраций.
type Filter struct {
	EquipmentID *int64
	TestCode    string
	Lot         string
	From, To    string // YYYY-MM-DD по дате вскрытия (UTC-день не важен: границы включительно по opened_at::date)
	Limit       int
}

// MaxList — предел записей в списке.
const MaxList = 2000

// List — регистрации от новых к старым с метаданными фото.
func (s *Store) List(ctx context.Context, f Filter) ([]Lot, error) {
	where := []string{"TRUE"}
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if f.EquipmentID != nil {
		add("l.equipment_id = $%d", *f.EquipmentID)
	}
	if f.TestCode != "" {
		add("lower(l.test_code) = lower($%d)", f.TestCode)
	}
	if f.Lot != "" {
		add("lower(l.lot_no) LIKE '%%' || lower($%d) || '%%'", f.Lot)
	}
	if f.From != "" {
		add("l.opened_at >= $%d::date", f.From)
	}
	if f.To != "" {
		add("l.opened_at < $%d::date + 1", f.To)
	}
	limit := f.Limit
	if limit <= 0 || limit > MaxList {
		limit = MaxList
	}
	rows, err := s.db.Query(ctx, `SELECT `+lotCols+` FROM reagent_lots l LEFT JOIN users u ON u.id = l.created_by WHERE `+
		strings.Join(where, " AND ")+fmt.Sprintf(` ORDER BY l.opened_at DESC, l.id DESC LIMIT %d`, limit), args...)
	if err != nil {
		return nil, err
	}
	out := []Lot{}
	idx := map[int64]int{}
	for rows.Next() {
		l, err := scanLot(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		idx[l.ID] = len(out)
		out = append(out, *l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	ids := make([]int64, 0, len(out))
	for _, l := range out {
		ids = append(ids, l.ID)
	}
	ph, err := s.photos(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, p := range ph {
		i := idx[p.LotID]
		out[i].Photos = append(out[i].Photos, p)
	}
	return out, nil
}

func (s *Store) photos(ctx context.Context, lotIDs []int64) ([]Photo, error) {
	rows, err := s.db.Query(ctx, `SELECT id, lot_id, mime, file_name, size_bytes, created_at FROM reagent_lot_photos
		WHERE lot_id = ANY($1) ORDER BY id`, lotIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Photo{}
	for rows.Next() {
		var p Photo
		if err := rows.Scan(&p.ID, &p.LotID, &p.Mime, &p.FileName, &p.Size, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Get — регистрация с фото.
func (s *Store) Get(ctx context.Context, id int64) (*Lot, error) {
	l, err := scanLot(s.db.QueryRow(ctx, `SELECT `+lotCols+` FROM reagent_lots l LEFT JOIN users u ON u.id = l.created_by
		WHERE l.id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	ph, err := s.photos(ctx, []int64{id})
	if err != nil {
		return nil, err
	}
	l.Photos = ph
	return l, nil
}

// Previous — последняя регистрация того же реагента на приборе до момента before (nil — не было).
func (s *Store) Previous(ctx context.Context, equipmentID int64, testCode, article, name string, before time.Time, exclude int64) (*Lot, error) {
	tc, key := ReagentKey(testCode, article, name)
	l, err := scanLot(s.db.QueryRow(ctx, `SELECT `+lotCols+` FROM reagent_lots l LEFT JOIN users u ON u.id = l.created_by
		WHERE l.equipment_id=$1 AND lower(COALESCE(l.test_code,''))=$2
		AND (CASE WHEN l.manufacturer_article <> '' THEN lower(l.manufacturer_article) ELSE lower(l.reagent_name) END)=$3
		AND l.opened_at <= $4 AND l.id <> $5 ORDER BY l.opened_at DESC, l.id DESC LIMIT 1`,
		equipmentID, tc, key, before, exclude))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return l, err
}

// Create сохраняет регистрацию (prev/lotChanged/stockCheck вычисляются вызывающим).
func (s *Store) Create(ctx context.Context, in LotInput, prev *Lot, stock json.RawMessage, by *int64) (int64, error) {
	udf, _ := json.Marshal(in.UDF)
	var prevLot *string
	changed := false
	if prev != nil {
		p := prev.LotNo
		prevLot = &p
		changed = !strings.EqualFold(strings.TrimSpace(prev.LotNo), in.LotNo)
	}
	var exp *string
	if in.ExpiryDate != "" {
		exp = &in.ExpiryDate
	}
	var tc *string
	if in.TestCode != "" {
		tc = &in.TestCode
	}
	var sc any
	if len(stock) > 0 {
		sc = []byte(stock)
	}
	var id int64
	err := s.db.QueryRow(ctx, `INSERT INTO reagent_lots (equipment_id, equipment_name, test_code, reagent_name,
		manufacturer_article, lot_no, package_no, expiry_date, opened_at, notes, udf, prev_lot_no, lot_changed, stock_check,
		source, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8::date,$9,$10,$11,$12,$13,$14,$15,$16) RETURNING id`,
		in.EquipmentID, in.EquipmentName, tc, in.ReagentName, in.ManufacturerArticle, in.LotNo, in.PackageNo, exp,
		*in.OpenedAt, in.Notes, udf, prevLot, changed, sc, in.Source, by).Scan(&id)
	return id, err
}

// SetEvent связывает регистрацию с событием лаборатории.
func (s *Store) SetEvent(ctx context.Context, id, eventID int64) error {
	_, err := s.db.Exec(ctx, `UPDATE reagent_lots SET event_id=$2 WHERE id=$1`, id, eventID)
	return err
}

// Delete удаляет регистрацию (фото — каскадно); возвращает связанное событие для удаления.
func (s *Store) Delete(ctx context.Context, id int64) (*int64, error) {
	var ev *int64
	err := s.db.QueryRow(ctx, `DELETE FROM reagent_lots WHERE id=$1 RETURNING event_id`, id).Scan(&ev)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	return ev, err
}

// AddPhoto сохраняет фото.
func (s *Store) AddPhoto(ctx context.Context, lotID int64, mime, name string, data []byte) (int64, error) {
	var id int64
	err := s.db.QueryRow(ctx, `INSERT INTO reagent_lot_photos (lot_id, mime, file_name, size_bytes, data)
		SELECT $1,$2,$3,$4,$5 WHERE EXISTS (SELECT 1 FROM reagent_lots WHERE id=$1) RETURNING id`,
		lotID, mime, name, len(data), data).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// PhotoData — содержимое фото.
func (s *Store) PhotoData(ctx context.Context, id int64) (mime string, data []byte, lotID int64, err error) {
	err = s.db.QueryRow(ctx, `SELECT mime, data, lot_id FROM reagent_lot_photos WHERE id=$1`, id).Scan(&mime, &data, &lotID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return
}

// DeletePhoto удаляет фото.
func (s *Store) DeletePhoto(ctx context.Context, id int64) error {
	ct, err := s.db.Exec(ctx, `DELETE FROM reagent_lot_photos WHERE id=$1`, id)
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ---------- UDF ----------

// UDFFields — описания дополнительных атрибутов (onlyActive — только активные).
func (s *Store) UDFFields(ctx context.Context, onlyActive bool) ([]UDFField, error) {
	q := `SELECT id, code, label, field_type, options, required, sort_order, active, created_at FROM reagent_udf_fields`
	if onlyActive {
		q += ` WHERE active`
	}
	rows, err := s.db.Query(ctx, q+` ORDER BY sort_order, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []UDFField{}
	for rows.Next() {
		var f UDFField
		var opts []byte
		if err := rows.Scan(&f.ID, &f.Code, &f.Label, &f.FieldType, &opts, &f.Required, &f.SortOrder, &f.Active, &f.CreatedAt); err != nil {
			return nil, err
		}
		f.Options = []string{}
		_ = json.Unmarshal(opts, &f.Options)
		out = append(out, f)
	}
	return out, rows.Err()
}

// SaveUDF создаёт (id=0) или изменяет поле.
func (s *Store) SaveUDF(ctx context.Context, f UDFField) (int, error) {
	opts, _ := json.Marshal(f.Options)
	if f.ID == 0 {
		var id int
		err := s.db.QueryRow(ctx, `INSERT INTO reagent_udf_fields (code, label, field_type, options, required, sort_order, active)
			VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, f.Code, f.Label, f.FieldType, opts, f.Required, f.SortOrder, f.Active).Scan(&id)
		return id, err
	}
	ct, err := s.db.Exec(ctx, `UPDATE reagent_udf_fields SET code=$2, label=$3, field_type=$4, options=$5, required=$6,
		sort_order=$7, active=$8 WHERE id=$1`, f.ID, f.Code, f.Label, f.FieldType, opts, f.Required, f.SortOrder, f.Active)
	if err == nil && ct.RowsAffected() == 0 {
		return 0, ErrNotFound
	}
	return f.ID, err
}

// DeleteUDF удаляет описание поля (значения в регистрациях сохраняются как есть).
func (s *Store) DeleteUDF(ctx context.Context, id int) error {
	ct, err := s.db.Exec(ctx, `DELETE FROM reagent_udf_fields WHERE id=$1`, id)
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ---------- для дашборда / контроля качества ----------

// Opening — вскрытие с новым лотом для проверки «смена лота без контроля».
type Opening struct {
	ID            int64     `json:"id"`
	EquipmentID   int64     `json:"equipmentId"`
	EquipmentName string    `json:"equipmentName"`
	TestCode      *string   `json:"testCode"`
	ReagentName   string    `json:"reagentName"`
	LotNo         string    `json:"lotNo"`
	PrevLotNo     *string   `json:"prevLotNo"`
	LotChanged    bool      `json:"lotChanged"`
	OpenedAt      time.Time `json:"openedAt"`
}

// Openings — вскрытия с opened_at >= since (по возрастанию времени).
func (s *Store) Openings(ctx context.Context, since time.Time) ([]Opening, error) {
	rows, err := s.db.Query(ctx, `SELECT id, equipment_id, equipment_name, test_code, reagent_name, lot_no, prev_lot_no,
		lot_changed, opened_at FROM reagent_lots WHERE opened_at >= $1 ORDER BY opened_at, id LIMIT 10000`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Opening{}
	for rows.Next() {
		var o Opening
		if err := rows.Scan(&o.ID, &o.EquipmentID, &o.EquipmentName, &o.TestCode, &o.ReagentName, &o.LotNo, &o.PrevLotNo,
			&o.LotChanged, &o.OpenedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}
