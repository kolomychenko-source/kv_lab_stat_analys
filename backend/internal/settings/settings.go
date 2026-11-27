// Package settings — системные настройки (таблица system_settings) с шифрованием секретов.
package settings

import (
	"context"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/secret"
	"github.com/kolomychenko-source/kv_lab_stat_analys/backend/internal/stats"
)

// Mask — значение-заглушка для секретов при отдаче в UI.
const Mask = "********"

type Item struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	IsSecret bool   `json:"isSecret"`
	IsSet    bool   `json:"isSet"`
}

type Store struct {
	db  *pgxpool.Pool
	box *secret.Box
}

func New(db *pgxpool.Pool, box *secret.Box) *Store { return &Store{db: db, box: box} }

// All возвращает все настройки с расшифрованными значениями (только для бэкенда).
func (s *Store) All(ctx context.Context) (map[string]string, error) {
	rows, err := s.db.Query(ctx, `SELECT key, value, is_secret FROM system_settings`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		var sec bool
		if err := rows.Scan(&k, &v, &sec); err != nil {
			return nil, err
		}
		if sec && v != "" {
			if dv, err := s.box.Decrypt(v); err == nil {
				v = dv
			} else {
				v = ""
			}
		}
		out[k] = v
	}
	return out, rows.Err()
}

// Public возвращает настройки для UI: секреты замаскированы.
func (s *Store) Public(ctx context.Context) ([]Item, error) {
	rows, err := s.db.Query(ctx, `SELECT key, value, is_secret FROM system_settings ORDER BY key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Item
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.Key, &it.Value, &it.IsSecret); err != nil {
			return nil, err
		}
		it.IsSet = it.Value != ""
		if it.IsSecret {
			if it.IsSet {
				it.Value = Mask
			}
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// Update сохраняет переданные ключи. Для секретов значение Mask означает «не менять».
// Неизвестные ключи игнорируются.
func (s *Store) Update(ctx context.Context, values map[string]string) error {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for k, v := range values {
		var sec bool
		if err := tx.QueryRow(ctx, `SELECT is_secret FROM system_settings WHERE key=$1`, k).Scan(&sec); err != nil {
			continue
		}
		if sec {
			if v == Mask {
				continue
			}
			if v != "" {
				if v, err = s.box.Encrypt(v); err != nil {
					return err
				}
			}
		} else {
			v = strings.TrimSpace(v)
		}
		if _, err := tx.Exec(ctx, `UPDATE system_settings SET value=$2, updated_at=now() WHERE key=$1`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// Merge накладывает значения из формы на сохранённые (для проверки соединения до сохранения).
func Merge(saved map[string]string, form map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range saved {
		out[k] = v
	}
	for k, v := range form {
		if v == Mask {
			continue
		}
		out[k] = v
	}
	return out
}

func Int(m map[string]string, k string, def int) int {
	if v, err := strconv.Atoi(strings.TrimSpace(m[k])); err == nil {
		return v
	}
	return def
}

func Float(m map[string]string, k string, def float64) float64 {
	if v, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(m[k]), ",", "."), 64); err == nil {
		return v
	}
	return def
}

func Bool(m map[string]string, k string) bool {
	v := strings.ToLower(strings.TrimSpace(m[k]))
	return v == "true" || v == "1" || v == "yes"
}

// AnalysisParams собирает пороги анализа из настроек.
func AnalysisParams(m map[string]string) stats.Params {
	d := stats.DefaultParams()
	return stats.Params{
		MinN:               Int(m, "analysis_min_n", d.MinN),
		BiasIndexThreshold: Float(m, "analysis_bias_index_threshold", d.BiasIndexThreshold),
		ShiftThresholdPct:  Float(m, "analysis_shift_threshold_pct", d.ShiftThresholdPct),
		PValue:             Float(m, "analysis_p_value", d.PValue),
		EWMALambda:         Float(m, "analysis_ewma_lambda", d.EWMALambda),
		BaselinePoints:     Int(m, "analysis_baseline_points", d.BaselinePoints),
	}
}
