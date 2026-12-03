package monitoring

import (
	"fmt"
	"math"
	"strings"
)

// Уровни тревог (машинные коды; подписи — в интерфейсе через i18n).
const (
	SeverityCritical = "critical"
	SeverityWarning  = "warning"
	SeverityInfo     = "info"
)

// CriticalEWMASigma — отклонение EWMA от μ0 (в σ), начиная с которого EWMA-тревога критическая.
const CriticalEWMASigma = 3.0

// Severities — допустимые уровни в порядке убывания важности.
var Severities = []string{SeverityCritical, SeverityWarning, SeverityInfo}

// ValidSeverity сообщает, известен ли уровень.
func ValidSeverity(s string) bool {
	for _, x := range Severities {
		if x == s {
			return true
		}
	}
	return false
}

// SeverityRank — порядок сортировки: critical=0, warning=1, info=2, неизвестный=3.
func SeverityRank(s string) int {
	for i, x := range Severities {
		if x == s {
			return i
		}
	}
	return len(Severities)
}

// Severity вычисляет уровень тревоги по типу.
//   - cusum_pos/cusum_neg — critical (CUSUM превысил h);
//   - ewma_high/ewma_low — critical, если |EWMA−μ0| > 3σ (известны value, μ0, σ) или в ту же точку
//     есть CUSUM-тревога того же направления (escalated); иначе warning;
//   - trend_up/trend_down — warning; low_n — info.
func Severity(alertType string, value, target, sigma *float64, escalated bool) string {
	switch alertType {
	case AlertCUSUMPos, AlertCUSUMNeg:
		return SeverityCritical
	case AlertLowN:
		return SeverityInfo
	case AlertEWMAHigh, AlertEWMALow:
		if escalated {
			return SeverityCritical
		}
		if value != nil && target != nil && sigma != nil && *sigma > 0 && !math.IsNaN(*value) &&
			math.Abs(*value-*target) > CriticalEWMASigma**sigma {
			return SeverityCritical
		}
		return SeverityWarning
	default:
		return SeverityWarning
	}
}

// cusumPair — CUSUM-тревога того же направления, что и EWMA-тревога.
func cusumPair(ewmaType string) string {
	if ewmaType == AlertEWMAHigh {
		return AlertCUSUMPos
	}
	if ewmaType == AlertEWMALow {
		return AlertCUSUMNeg
	}
	return ""
}

// ApplySeverity заполняет Severity у набора тревог одной точки (с учётом эскалации EWMA при CUSUM того же направления).
func ApplySeverity(alerts []Alert, target, sigma *float64) {
	has := map[string]bool{}
	for _, a := range alerts {
		has[a.AlertType] = true
	}
	for i := range alerts {
		p := cusumPair(alerts[i].AlertType)
		alerts[i].Severity = Severity(alerts[i].AlertType, alerts[i].Value, target, sigma, p != "" && has[p])
	}
}

// severitySQL — то же правило в SQL (алиас a — monitoring_alerts, bl — monitoring_baselines серии тревоги).
// μ0/σ берутся из текущей базовой линии серии.
const severitySQL = `CASE
	WHEN a.alert_type IN ('cusum_pos','cusum_neg') THEN 'critical'
	WHEN a.alert_type = 'low_n' THEN 'info'
	WHEN a.alert_type IN ('ewma_high','ewma_low') AND (
		(bl.sigma > 0 AND a.value IS NOT NULL AND abs(a.value - bl.target) > 3 * bl.sigma)
		OR EXISTS (SELECT 1 FROM monitoring_alerts b WHERE b.config_id = a.config_id AND b.stat_date = a.stat_date
			AND b.sex IS NOT DISTINCT FROM a.sex AND b.age_range_id IS NOT DISTINCT FROM a.age_range_id
			AND b.equipment_id IS NOT DISTINCT FROM a.equipment_id
			AND b.alert_type = CASE a.alert_type WHEN 'ewma_high' THEN 'cusum_pos' ELSE 'cusum_neg' END)
	) THEN 'critical'
	ELSE 'warning' END`

// alertTypesFor — типы тревог, которые могут иметь указанные уровни (предфильтр по индексу alert_type).
func alertTypesFor(sev []string) []string {
	set := map[string]bool{}
	for _, s := range sev {
		switch s {
		case SeverityCritical:
			set[AlertCUSUMPos], set[AlertCUSUMNeg], set[AlertEWMAHigh], set[AlertEWMALow] = true, true, true, true
		case SeverityWarning:
			set[AlertEWMAHigh], set[AlertEWMALow], set[AlertTrendUp], set[AlertTrendDown] = true, true, true, true
		case SeverityInfo:
			set[AlertLowN] = true
		}
	}
	out := []string{}
	for _, t := range []string{AlertCUSUMPos, AlertCUSUMNeg, AlertEWMAHigh, AlertEWMALow, AlertTrendUp, AlertTrendDown, AlertLowN} {
		if set[t] {
			out = append(out, t)
		}
	}
	return out
}

// ParseSeverities разбирает список уровней через запятую; пусто — без фильтра.
func ParseSeverities(v string) ([]string, error) {
	var out []string
	for _, p := range strings.Split(v, ",") {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if !ValidSeverity(p) {
			return nil, fmt.Errorf("bad_severity")
		}
		out = append(out, p)
	}
	return out, nil
}
