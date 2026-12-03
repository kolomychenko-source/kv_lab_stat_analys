// Package monitoring — мониторинг PBRTQC (Patient-Based Real-Time Quality Control):
// ежесуточный сбор результатов пациентов из ЛИС, описательная статистика, EWMA и CUSUM
// по суточной медиане, тревоги (CUSUM, EWMA, тренд 7 точек, мало данных) и события
// лаборатории (калибровка, новый лот, постановка контроля), в том числе из внешних систем.
package monitoring

import "time"

// Пол в конфигурации и суточной статистике.
const (
	SexMale   = "M"
	SexFemale = "F"
	SexBoth   = "both"
)

// Виды тревог.
const (
	AlertCUSUMPos  = "cusum_pos"
	AlertCUSUMNeg  = "cusum_neg"
	AlertEWMAHigh  = "ewma_high"
	AlertEWMALow   = "ewma_low"
	AlertTrendUp   = "trend_up"
	AlertTrendDown = "trend_down"
	AlertLowN      = "low_n"
)

// Виды событий.
const (
	EventCalibration   = "calibration"    // калибровка / перекалибровка
	EventReagentLot    = "reagent_lot"    // новый лот реагента/калибратора
	EventQC            = "qc"             // поставлен контроль
	EventMaintenance   = "maintenance"    // обслуживание прибора
	EventBaselineReset = "baseline_reset" // пересчёт базовой линии μ0/σ
	EventOther         = "other"
)

// EventTypes — допустимые виды событий.
var EventTypes = map[string]bool{EventCalibration: true, EventReagentLot: true, EventQC: true,
	EventMaintenance: true, EventBaselineReset: true, EventOther: true}

// TrendRun — число точек подряд по одну сторону от μ0 для тревоги «тренд».
const TrendRun = 7

// EWMALimitSigma — граница EWMA: μ0 ± EWMALimitSigma·σ.
const EWMALimitSigma = 2.0

// TrimFrac — доля, отбрасываемая с каждого хвоста для усечённого среднего.
const TrimFrac = 0.05

// Config — конфигурация мониторинга теста.
type Config struct {
	ID             int       `json:"id"`
	Name           string    `json:"name"` // читаемое название (показывается вместо кода теста)
	GroupID        *int      `json:"groupId"`
	TestCode       string    `json:"testCode"`
	Sex            string    `json:"sex"` // M, F, both
	AgeRangeIDs    []int64   `json:"ageRangeIds"`
	EWMALambda     float64   `json:"ewmaLambda"`
	CUSUMk         float64   `json:"cusumK"`
	CUSUMh         float64   `json:"cusumH"`
	MinN           int       `json:"minN"`
	BaselineStart  *string   `json:"baselineStart"`
	BaselineEnd    *string   `json:"baselineEnd"`
	BaselineTarget *float64  `json:"baselineTarget"`
	BaselineSigma  *float64  `json:"baselineSigma"`
	Active         bool      `json:"active"`
	EquipmentID    *int64    `json:"equipmentId"`
	CreatedBy      *int64    `json:"createdBy"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// HasBaseline — заданы ли μ0 и σ (> 0), без них CUSUM и тревоги EWMA/тренда не считаются.
func (c Config) HasBaseline() bool {
	return c.BaselineTarget != nil && c.BaselineSigma != nil && *c.BaselineSigma > 0
}

// DailyStat — точка суточной статистики.
type DailyStat struct {
	ID          int64     `json:"id"`
	ConfigID    int       `json:"configId"`
	StatDate    string    `json:"statDate"`
	Sex         string    `json:"sex"`
	AgeRangeID  *int64    `json:"ageRangeId"`
	N           int       `json:"n"`
	Mean        *float64  `json:"mean"`
	Median      *float64  `json:"median"`
	TrimmedMean *float64  `json:"trimmedMean"`
	SD          *float64  `json:"sd"`
	IQR         *float64  `json:"iqr"`
	P10         *float64  `json:"p10"`
	P25         *float64  `json:"p25"`
	P75         *float64  `json:"p75"`
	P90         *float64  `json:"p90"`
	ValMin      *float64  `json:"valMin"`
	ValMax      *float64  `json:"valMax"`
	EWMA        *float64  `json:"ewma"`
	CUSUMPos    float64   `json:"cusumPos"`
	CUSUMNeg    float64   `json:"cusumNeg"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Alert — тревога.
type Alert struct {
	ID        int64  `json:"id"`
	ConfigID  int    `json:"configId"`
	StatDate  string `json:"statDate"`
	AlertType string `json:"alertType"`
	// Severity — уровень critical|warning|info; вычисляется из типа (в БД не хранится).
	Severity     string     `json:"severity"`
	Sex          *string    `json:"sex"`
	AgeRangeID   *int64     `json:"ageRangeId"`
	Value        *float64   `json:"value"`
	ThresholdVal *float64   `json:"threshold"`
	Message      *string    `json:"message"`
	Acknowledged bool       `json:"acknowledged"`
	AckBy        *int64     `json:"ackBy"`
	AckAt        *time.Time `json:"ackAt"`
	CreatedAt    time.Time  `json:"createdAt"`
}

// Event — событие лаборатории (отображается на графике).
type Event struct {
	ID             int64      `json:"id"`
	ConfigID       *int       `json:"configId"`
	TestCode       *string    `json:"testCode"`
	EquipmentID    *int64     `json:"equipmentId"`
	EventDate      string     `json:"eventDate"`
	EventAt        *time.Time `json:"eventAt"`
	EventType      string     `json:"eventType"`
	Lot            *string    `json:"lot"`
	Description    *string    `json:"description"`
	Source         string     `json:"source"` // manual | external | system
	ExternalSystem *string    `json:"externalSystem"`
	ExternalID     *string    `json:"externalId"`
	CreatedBy      *int64     `json:"createdBy"`
	CreatedAt      time.Time  `json:"createdAt"`
}

// Group — виртуальная группа конфигураций мониторинга.
type Group struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	SortOrder int       `json:"sortOrder"`
	CreatedBy *int64    `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
}

// GroupInput — данные для создания/обновления группы.
type GroupInput struct {
	Name      string `json:"name"`
	SortOrder *int   `json:"sortOrder"`
}

// RawValue — одиночный результат пациента с референсными пределами.
type RawValue struct {
	ID         int64    `json:"id"`
	ConfigID   int      `json:"configId"`
	StatDate   string   `json:"statDate"`
	Sex        string   `json:"sex"`
	Age        int      `json:"age"`
	AgeRangeID *int64   `json:"ageRangeId"`
	Value      float64  `json:"value"`
	RefLow     *float64 `json:"refLow"`
	RefHigh    *float64 `json:"refHigh"`
	NormStatus *string  `json:"normStatus"`
}
