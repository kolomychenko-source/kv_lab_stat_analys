// Package monitoring — мониторинг PBRTQC (Patient-Based Real-Time Quality Control):
// ежесуточный сбор результатов пациентов из ЛИС, описательная статистика, EWMA и CUSUM
// по суточной медиане, тревоги (CUSUM, EWMA, тренд 7 точек, мало данных) и события
// лаборатории (калибровка, новый лот, постановка контроля), в том числе из внешних систем.
package monitoring

import (
	"fmt"
	"time"
)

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
	EventReagentLot    = "reagent_lot"    // новый лот реагента
	EventCalibratorLot = "calibrator_lot" // новый лот калибратора
	EventControlLot    = "control_lot"    // новый лот контрольного материала
	EventReagentOpen   = "reagent_open"   // вскрыта новая упаковка/флакон реагента того же лота
	EventQC            = "qc"             // поставлен контроль
	EventMaintenance   = "maintenance"    // плановое техническое обслуживание (ТО, промывка, чистка)
	EventRepair        = "repair"         // ремонт / устранение неисправности
	EventPartReplace   = "part_replace"   // замена узла/расходника (лампа, электрод, кюветы, иглы)
	EventSoftware      = "software_update"
	EventEnvironment   = "environment"    // условия: электропитание, температура, вода
	EventBaselineReset = "baseline_reset" // пересчёт базовой линии μ0/σ
	EventOther         = "other"
)

// EventTypes — допустимые виды событий.
var EventTypes = map[string]bool{EventCalibration: true, EventReagentLot: true, EventCalibratorLot: true,
	EventControlLot: true, EventReagentOpen: true, EventQC: true, EventMaintenance: true, EventRepair: true,
	EventPartReplace: true, EventSoftware: true, EventEnvironment: true, EventBaselineReset: true, EventOther: true}

// TrendRun — число точек подряд по одну сторону от μ0 для тревоги «тренд».
const TrendRun = 7

// EWMALimitSigma — граница EWMA: μ0 ± EWMALimitSigma·σ.
const EWMALimitSigma = 2.0

// TrimFrac — доля, отбрасываемая с каждого хвоста для усечённого среднего.
const TrimFrac = 0.05

// Config — конфигурация мониторинга теста.
type Config struct {
	ID             int      `json:"id"`
	Name           string   `json:"name"` // читаемое название (показывается вместо кода теста)
	GroupID        *int     `json:"groupId"`
	TestCode       string   `json:"testCode"`
	Sex            string   `json:"sex"` // M, F, both
	AgeRangeIDs    []int64  `json:"ageRangeIds"`
	EWMALambda     float64  `json:"ewmaLambda"`
	CUSUMk         float64  `json:"cusumK"`
	CUSUMh         float64  `json:"cusumH"`
	MinN           int      `json:"minN"`
	BaselineStart  *string  `json:"baselineStart"`
	BaselineEnd    *string  `json:"baselineEnd"`
	BaselineTarget *float64 `json:"baselineTarget"`
	BaselineSigma  *float64 `json:"baselineSigma"`
	Active         bool     `json:"active"`
	EquipmentID    *int64   `json:"equipmentId"`
	// ChartLimits — сохранённые границы «мин–макс» графиков (сравнение анализаторов, карта медианы) по полу.
	ChartLimits ChartLimits `json:"chartLimits"`
	// QCAliases — коды тестов, данные контроля качества которых применяются к тесту конфигурации
	// (дубли теста: глюкоза в сыворотке / в плазме — один контроль).
	QCAliases []string  `json:"qcAliases"`
	CreatedBy *int64    `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// HasBaseline — заданы ли μ0 и σ (> 0), без них CUSUM и тревоги EWMA/тренда не считаются.
func (c Config) HasBaseline() bool {
	return c.BaselineTarget != nil && c.BaselineSigma != nil && *c.BaselineSigma > 0
}

// DailyStat — точка суточной статистики.
type DailyStat struct {
	ID         int64  `json:"id"`
	ConfigID   int    `json:"configId"`
	StatDate   string `json:"statDate"`
	Sex        string `json:"sex"`
	AgeRangeID *int64 `json:"ageRangeId"`
	// EquipmentID — прибор серии; nil — сводная строка по всем приборам.
	EquipmentID   *int64    `json:"equipmentId"`
	EquipmentName string    `json:"equipmentName"`
	N             int       `json:"n"`
	Mean          *float64  `json:"mean"`
	Median        *float64  `json:"median"`
	TrimmedMean   *float64  `json:"trimmedMean"`
	SD            *float64  `json:"sd"`
	IQR           *float64  `json:"iqr"`
	P10           *float64  `json:"p10"`
	P25           *float64  `json:"p25"`
	P75           *float64  `json:"p75"`
	P90           *float64  `json:"p90"`
	ValMin        *float64  `json:"valMin"`
	ValMax        *float64  `json:"valMax"`
	EWMA          *float64  `json:"ewma"`
	CUSUMPos      float64   `json:"cusumPos"`
	CUSUMNeg      float64   `json:"cusumNeg"`
	CreatedAt     time.Time `json:"createdAt"`
}

// Alert — тревога.
type Alert struct {
	ID        int64  `json:"id"`
	ConfigID  int    `json:"configId"`
	StatDate  string `json:"statDate"`
	AlertType string `json:"alertType"`
	// Severity — уровень critical|warning|info; вычисляется из типа (в БД не хранится).
	Severity      string     `json:"severity"`
	Sex           *string    `json:"sex"`
	AgeRangeID    *int64     `json:"ageRangeId"`
	EquipmentID   *int64     `json:"equipmentId"`
	EquipmentName string     `json:"equipmentName"`
	Value         *float64   `json:"value"`
	ThresholdVal  *float64   `json:"threshold"`
	Message       *string    `json:"message"`
	Acknowledged  bool       `json:"acknowledged"`
	AckBy         *int64     `json:"ackBy"`
	AckAt         *time.Time `json:"ackAt"`
	CreatedAt     time.Time  `json:"createdAt"`
	// Контроль качества того же прибора в тот же день (вычисляется на чтении): warning | reject; nil — нарушений нет
	// или контроль не ставился. SeverityBase — исходный уровень, если он повышен из-за отбраковки контроля.
	QCStatus     *string  `json:"qcStatus,omitempty"`
	QCRules      []string `json:"qcRules,omitempty"`
	SeverityBase string   `json:"severityBase,omitempty"`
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
	// Поля синтетических событий контроля качества (source = qc).
	EquipmentName string   `json:"equipmentName,omitempty"`
	QCStatus      *string  `json:"qcStatus,omitempty"`
	QCRules       []string `json:"qcRules,omitempty"`
	QCLevels      []int    `json:"qcLevels,omitempty"`
	QCPrevLot     *string  `json:"qcPrevLot,omitempty"`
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
	ID            int64    `json:"id"`
	ConfigID      int      `json:"configId"`
	StatDate      string   `json:"statDate"`
	Sex           string   `json:"sex"`
	Age           int      `json:"age"`
	AgeRangeID    *int64   `json:"ageRangeId"`
	EquipmentID   *int64   `json:"equipmentId"`
	EquipmentName string   `json:"equipmentName"`
	Value         float64  `json:"value"`
	RefLow        *float64 `json:"refLow"`
	RefHigh       *float64 `json:"refHigh"`
	NormStatus    *string  `json:"normStatus"`
	// DoneAt — дата и время выполнения результата (done_date из ЛИС), nil — не передано.
	DoneAt *time.Time `json:"doneAt"`
	// SampleNo — номер пробы (nil — ЛИС не передала); Unit — единица измерения.
	SampleNo *string `json:"sampleNo"`
	Unit     *string `json:"unit"`
	// ActivationDate — дата активации пробы из ЛИС (activation_date, без часового пояса, как есть).
	ActivationDate *string `json:"activationDate"`
}

// SeriesKey — ключ серии: пол (M/F) × возрастная группа (nil — все выбранные) × прибор (nil — сводно).
type SeriesKey struct {
	Sex         string
	AgeRangeID  *int64
	EquipmentID *int64
}

// id — строковое представление ключа (для map).
func (k SeriesKey) id() string {
	a, e := int64(-1), int64(-1)
	if k.AgeRangeID != nil {
		a = *k.AgeRangeID
	}
	if k.EquipmentID != nil {
		e = *k.EquipmentID
	}
	return fmt.Sprintf("%s|%d|%d", k.Sex, a, e)
}

// SeriesBaseline — базовая линия серии.
type SeriesBaseline struct {
	ConfigID      int       `json:"configId"`
	Sex           string    `json:"sex"`
	AgeRangeID    *int64    `json:"ageRangeId"`
	EquipmentID   *int64    `json:"equipmentId"`
	EquipmentName string    `json:"equipmentName"`
	Start         string    `json:"baselineStart"`
	End           string    `json:"baselineEnd"`
	Target        float64   `json:"target"`
	Sigma         float64   `json:"sigma"`
	Days          int       `json:"days"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// Key — ключ серии базовой линии.
func (b SeriesBaseline) Key() SeriesKey {
	return SeriesKey{Sex: b.Sex, AgeRangeID: b.AgeRangeID, EquipmentID: b.EquipmentID}
}

// Series — серия конфигурации (по сохранённой статистике) с её базовой линией.
type Series struct {
	Sex           string          `json:"sex"`
	AgeRangeID    *int64          `json:"ageRangeId"`
	EquipmentID   *int64          `json:"equipmentId"`
	EquipmentName string          `json:"equipmentName"`
	FirstDate     string          `json:"firstDate"`
	LastDate      string          `json:"lastDate"`
	Points        int             `json:"points"`
	TotalN        int64           `json:"totalN"`
	Baseline      *SeriesBaseline `json:"baseline"`
}

// Статусы расчёта базовой линии серии.
const (
	BaselineOK           = "ok"
	BaselineInsufficient = "insufficient"
	BaselineZeroSigma    = "zero_sigma"
)

// BaselineSeriesResult — результат пересчёта базовой линии одной серии.
type BaselineSeriesResult struct {
	Sex           string   `json:"sex"`
	AgeRangeID    *int64   `json:"ageRangeId"`
	EquipmentID   *int64   `json:"equipmentId"`
	EquipmentName string   `json:"equipmentName"`
	Days          int      `json:"days"`
	Target        *float64 `json:"target"`
	Sigma         *float64 `json:"sigma"`
	Status        string   `json:"status"`
}

// BaselineResult — результат пересчёта базовых линий конфигурации.
type BaselineResult struct {
	ConfigID   int                    `json:"configId"`
	From       string                 `json:"from"`
	To         string                 `json:"to"`
	Saved      int                    `json:"saved"`
	Recomputed int                    `json:"recomputed"`
	Series     []BaselineSeriesResult `json:"series"`
	// LastDataDate — последняя дата собранной суточной статистики конфигурации ("" — данных нет).
	LastDataDate string `json:"lastDataDate"`
	// Warning — предупреждение: WarnNoDataAfterPeriod, если после конца периода нет собранных дней
	// (CUSUM/EWMA будут накапливаться только по новым дням).
	Warning string `json:"warning,omitempty"`
}

// WarnNoDataAfterPeriod — после периода базовой линии нет собранных суточных данных.
const WarnNoDataAfterPeriod = "no_data_after_period"

// afterPeriodWarning возвращает WarnNoDataAfterPeriod, если последняя собранная дата не позже конца периода.
func afterPeriodWarning(lastDataDate, to string) string {
	if lastDataDate == "" || lastDataDate <= to {
		return WarnNoDataAfterPeriod
	}
	return ""
}
