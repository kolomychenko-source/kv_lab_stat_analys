package monitoring

import (
	"context"
	"encoding/json"
	"errors"
	"math"
)

// Limit — произвольная граница «мин–макс» на графике; любое значение может быть не задано.
type Limit struct {
	Min *float64 `json:"min"`
	Max *float64 `json:"max"`
}

// ChartLimits — сохранённые границы графиков конфигурации по полу (ключи "M", "F").
// Compare — график «Сравнение анализаторов», Median — контрольная карта медианы.
type ChartLimits struct {
	Compare map[string]Limit `json:"compare,omitempty"`
	Median  map[string]Limit `json:"median,omitempty"`
}

// ErrBadLimits — неверные границы (не M/F, нечисловое значение, мин > макс).
var ErrBadLimits = errors.New("bad_chart_limits")

func normLimits(m map[string]Limit) (map[string]Limit, error) {
	out := map[string]Limit{}
	for k, l := range m {
		if k != "M" && k != "F" {
			return nil, ErrBadLimits
		}
		for _, v := range []*float64{l.Min, l.Max} {
			if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0)) {
				return nil, ErrBadLimits
			}
		}
		if l.Min != nil && l.Max != nil && *l.Min > *l.Max {
			return nil, ErrBadLimits
		}
		if l.Min != nil || l.Max != nil {
			out[k] = l
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// Normalize проверяет границы и убирает пустые записи.
func (c *ChartLimits) Normalize() error {
	var err error
	if c.Compare, err = normLimits(c.Compare); err != nil {
		return err
	}
	c.Median, err = normLimits(c.Median)
	return err
}

// SetChartLimits сохраняет границы графиков конфигурации.
func (s *Store) SetChartLimits(ctx context.Context, cfgID int, l ChartLimits) error {
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	ct, err := s.db.Exec(ctx, `UPDATE monitoring_configs SET chart_limits=$2, updated_at=now() WHERE id=$1`, cfgID, b)
	if err == nil && ct.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}
