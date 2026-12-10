package monitoring

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ---------- группы конфигураций ----------

// Normalize проверяет данные группы. Ошибка — машинный код.
func (in *GroupInput) Normalize() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return errors.New("group_name_required")
	}
	if len([]rune(in.Name)) > 200 {
		return errors.New("too_long")
	}
	if in.SortOrder == nil {
		v := 0
		in.SortOrder = &v
	}
	return nil
}

// ListGroups — все группы по порядку сортировки и названию.
func (s *Store) ListGroups(ctx context.Context) ([]Group, error) {
	rows, err := s.db.Query(ctx, `SELECT id, name, sort_order, created_by, created_at FROM monitoring_groups ORDER BY sort_order, name, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Group{}
	for rows.Next() {
		var g Group
		if err := rows.Scan(&g.ID, &g.Name, &g.SortOrder, &g.CreatedBy, &g.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// GetGroup — группа по id.
func (s *Store) GetGroup(ctx context.Context, id int) (*Group, error) {
	var g Group
	err := s.db.QueryRow(ctx, `SELECT id, name, sort_order, created_by, created_at FROM monitoring_groups WHERE id=$1`, id).
		Scan(&g.ID, &g.Name, &g.SortOrder, &g.CreatedBy, &g.CreatedAt)
	return &g, notFound(err)
}

func (s *Store) CreateGroup(ctx context.Context, in GroupInput, by *int64) (int, error) {
	var id int
	err := s.db.QueryRow(ctx, `INSERT INTO monitoring_groups (name, sort_order, created_by) VALUES ($1,$2,$3) RETURNING id`,
		in.Name, *in.SortOrder, by).Scan(&id)
	return id, err
}

func (s *Store) UpdateGroup(ctx context.Context, id int, in GroupInput) error {
	ct, err := s.db.Exec(ctx, `UPDATE monitoring_groups SET name=$2, sort_order=$3 WHERE id=$1`, id, in.Name, *in.SortOrder)
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// DeleteGroup удаляет группу; конфигурации группы становятся «без группы» (ON DELETE SET NULL).
func (s *Store) DeleteGroup(ctx context.Context, id int) error {
	ct, err := s.db.Exec(ctx, `DELETE FROM monitoring_groups WHERE id=$1`, id)
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// SetConfigGroup переносит конфигурацию в группу (groupID == nil — «без группы»).
// Несуществующая конфигурация или группа → ErrNotFound.
func (s *Store) SetConfigGroup(ctx context.Context, cfgID int, groupID *int) error {
	ct, err := s.db.Exec(ctx, `UPDATE monitoring_configs SET group_id=$2, updated_at=now()
                WHERE id=$1 AND ($2::int IS NULL OR EXISTS (SELECT 1 FROM monitoring_groups WHERE id=$2))`, cfgID, groupID)
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// ReorderGroups задаёт порядок групп: sort_order = позиция×10 в переданном списке.
// Группы, не попавшие в список, сохраняют прежний порядок и идут после.
func (s *Store) ReorderGroups(ctx context.Context, ids []int) error {
	if len(ids) == 0 {
		return nil
	}
	seen := make(map[int]bool, len(ids))
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return errors.New("bad_group_order")
		}
		seen[id] = true
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	for i, id := range ids {
		ct, err := tx.Exec(ctx, `UPDATE monitoring_groups SET sort_order=$2 WHERE id=$1`, id, (i+1)*10)
		if err != nil {
			return err
		}
		if ct.RowsAffected() == 0 {
			return ErrNotFound
		}
	}
	// остальные группы — после упорядоченных, с сохранением их относительного порядка
	if _, err := tx.Exec(ctx, `UPDATE monitoring_groups SET sort_order = sort_order + $2 WHERE NOT (id = ANY($1))`,
		ids, (len(ids)+1)*10); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ---------- сырые значения пациентов ----------

// UpsertRawValues сохраняет срез значений за дату и пол (сначала удаляет старые за ту же дату и пол).
func (s *Store) UpsertRawValues(ctx context.Context, cfgID int, date, sex string, values []RawValue) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `DELETE FROM monitoring_raw_values WHERE config_id=$1 AND stat_date=$2::date AND sex=$3`,
		cfgID, date, sex); err != nil {
		return err
	}
	if len(values) > 0 {
		rows := make([][]any, len(values))
		for i, v := range values {
			rows[i] = []any{cfgID, date, sex, v.Age, v.AgeRangeID, v.Value, v.RefLow, v.RefHigh, v.NormStatus, v.EquipmentID, v.EquipmentName, v.DoneAt, v.SampleNo, v.Unit, v.ActivationDate}
		}
		// Вставка пачками по chunk строк (ограничение числа параметров запроса).
		b := &strings.Builder{}
		args := make([]any, 0, len(rows)*15)
		b.WriteString(`INSERT INTO monitoring_raw_values (config_id, stat_date, sex, age, age_range_id, value, ref_low, ref_high, norm_status, equipment_id, equipment_name, done_at, sample_no, unit, activation_date) VALUES `)
		const chunk = 500
		flush := func() error {
			if len(args) == 0 {
				return nil
			}
			q := strings.TrimSuffix(b.String(), ",")
			_, err := tx.Exec(ctx, q, args...)
			b.Reset()
			b.WriteString(`INSERT INTO monitoring_raw_values (config_id, stat_date, sex, age, age_range_id, value, ref_low, ref_high, norm_status, equipment_id, equipment_name, done_at, sample_no, unit, activation_date) VALUES `)
			args = args[:0]
			return err
		}
		for i, r := range rows {
			n := len(args)
			fmt.Fprintf(b, "($%d,$%d::date,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d,$%d),", n+1, n+2, n+3, n+4, n+5, n+6, n+7, n+8, n+9, n+10, n+11, n+12, n+13, n+14, n+15)
			args = append(args, r...)
			if (i+1)%chunk == 0 {
				if err := flush(); err != nil {
					return err
				}
			}
		}
		if err := flush(); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// MaxRawRows — предел числа сырых значений в одном ответе.
const MaxRawRows = 50000

// ListRawValues — сырые значения для scatter/таблицы. from/to: YYYY-MM-DD (пусто — без границы).
// sex пустой — оба пола. ageRangeID nil — все. equipmentID: nil — все приборы, 0 — без прибора.
func (s *Store) ListRawValues(ctx context.Context, cfgID int, from, to, sex string, ageRangeID, equipmentID *int64) ([]RawValue, error) {
	where := []string{"config_id=$1"}
	args := []any{cfgID}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, fmt.Sprintf(cond, len(args)))
	}
	if from != "" {
		add("stat_date >= $%d::date", from)
	}
	if to != "" {
		add("stat_date <= $%d::date", to)
	}
	if sex != "" {
		add("sex = $%d", sex)
	}
	if ageRangeID != nil {
		add("age_range_id = $%d", *ageRangeID)
	}
	if c, ok := equipmentCond("equipment_id", equipmentID, add); ok {
		where = append(where, c)
	}
	rows, err := s.db.Query(ctx, `SELECT id, config_id, to_char(stat_date,'YYYY-MM-DD'), sex, age, age_range_id, value::float8,
                ref_low::float8, ref_high::float8, norm_status, equipment_id, equipment_name, done_at, sample_no, unit, activation_date FROM monitoring_raw_values WHERE `+strings.Join(where, " AND ")+
		fmt.Sprintf(` ORDER BY stat_date DESC, sex, age, id LIMIT %d`, MaxRawRows), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RawValue{}
	for rows.Next() {
		var v RawValue
		if err := rows.Scan(&v.ID, &v.ConfigID, &v.StatDate, &v.Sex, &v.Age, &v.AgeRangeID, &v.Value,
			&v.RefLow, &v.RefHigh, &v.NormStatus, &v.EquipmentID, &v.EquipmentName, &v.DoneAt, &v.SampleNo, &v.Unit, &v.ActivationDate); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
