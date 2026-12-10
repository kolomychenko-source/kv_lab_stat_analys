export interface User {
  id: number; username: string; displayName: string; email: string;
  authSource: 'local' | 'ldap' | string; role: 'admin' | 'user' | string;
  isActive: boolean; isProtected: boolean; lastLoginAt: string | null; createdAt: string;
}
export interface TestItem { id: number; code: string; name: string; unit: string; description: string; isActive: boolean; createdAt: string }
export interface AgeRange { id: number; code: string; name: string; ageFrom: number; ageTo: number; sortOrder: number; isActive: boolean }
export interface Flag { code: string; level: 'info' | 'warn' | 'alert' | string; scope?: string; params?: Record<string, number> }
export interface DaySummary { date: string; n: number; mean: number; median: number; min: number; max: number; normal: number; high: number; low: number; noNorm: number; movingMedian?: number; excluded?: boolean }
export interface Summary {
  n: number; mean: number; sd: number; cv: number; median: number; q1: number; q3: number; iqr: number; min: number; max: number;
  trimmedMean: number; meanCi: [number, number]; medianCi: [number, number]; refLow?: number; refHigh?: number;
  normal: number; high: number; low: number; noNorm: number; pctNormal: number; pctHigh: number; pctLow: number; biasIndex: number;
  normMedian: number | null; normMean: number | null; refPosition: number | null; sufficient: boolean; byDate: DaySummary[]; flags: Flag[];
  outlierMethod?: string; filteredN?: number; filterLow?: number; filterHigh?: number;
  /** Разбивка по анализаторам; нет в старых отчётах. */
  byEquipment?: EquipmentSummary[];
}
/** EquipmentSummary — статистика одного анализатора в пункте отчёта (key: "id:<id>" | "name:<название>" | ""). */
export interface EquipmentSummary {
  key: string; equipmentId: number; equipment: string; label: string; n: number; median: number; mean: number;
  high: number; low: number; pctHigh: number; pctLow: number; biasIndex: number; medianDiff: number; medianDiffPct: number | null;
}
export interface Observation { date: string; age: number; sex: number; value: number; normLow?: number; normHigh?: number; status: string; equipment?: string; equipmentId?: number }
/** equipmentKey — ключ анализатора наблюдения (как stats.EquipmentKey на backend). */
export const equipmentKey = (o: { equipment?: string; equipmentId?: number }) =>
  o.equipmentId ? `id:${o.equipmentId}` : o.equipment ? `name:${o.equipment}` : '';
export interface ReportItem {
  id: number; ageRangeId: number | null; ageRangeCode: string; ageRangeName: string; ageFrom: number; ageTo: number;
  status: string; error: string; n: number; stats: Summary | null; observations?: Observation[];
}
export interface MW { u: number; z: number; pValue: number; probSuperiority: number }
export interface AgeGroupStat { code: string; name: string; n: number; median: number; normMedian: number | null; pctHigh: number; pctLow: number; biasIndex: number; vsRest: MW | null; direction: string; flags: Flag[] }
export interface AgeGroupsResult { groups: AgeGroupStat[]; kruskalWallis: { h: number; df: number; pValue: number } | null; flags: Flag[] }
export type OutlierMethod = 'none' | 'iqr' | 'mad';
export interface AnalysisOptions { outlierMethod: OutlierMethod | string; outlierK: number; minDailyN: number }
export interface Report {
  id: number; title: string; testId: number | null; testCode: string; testName: string; sex: number; dateFrom: string; dateTo: string;
  status: string; error: string; source: string; scheduleId: number | null; flags: Flag[] | null; ageGroups?: AgeGroupsResult | null;
  createdBy: number | null; createdAt: string; finishedAt: string | null; items?: ReportItem[]; alertCount: number; analysisOpts?: AnalysisOptions;
  /** Прибор, выбранный при создании отчёта (null — все приборы). */
  equipment?: EquipmentRef | null;
}
/** Прибор из справочника ЛИС (GET /api/lis/equipment). */
export interface LisEquipment { id: number; code: string; name: string; model: string; producer: string; removed: boolean; disabled: boolean }
/** Выбранный прибор: id из ЛИС, code и название — для отображения и параметра EquipmentId. */
export interface EquipmentRef { id: number; code?: string; name?: string }
/** Подпись прибора: «название (код N)». */
export const equipmentLabel = (e: EquipmentRef | null | undefined): string =>
  !e ? '' : `${e.name || e.code || e.id}${e.code && e.name ? ` (${e.code})` : ''}`;
export interface Comparison {
  nA: number; nB: number; medianA: number; medianB: number; deltaMedian: number; deltaMedianPct: number; meanA: number; meanB: number; deltaMeanPct: number;
  pctHighA: number; pctHighB: number; pctLowA: number; pctLowB: number; biasIndexA: number; biasIndexB: number; deltaBiasIndex: number;
  hlShift: number | null; mannWhitney: MW | null; significant: boolean; direction: string; flags: Flag[];
}
export interface CompareResult { a: Report; b: Report; overall: Comparison; groups: { ageRangeCode: string; ageRangeName: string; comparison: Comparison }[]; flags: Flag[]; warning?: string }
export interface TrendPoint {
  reportId: number; dateFrom: string; dateTo: string; n: number; median: number; mean: number; pctHigh: number; pctLow: number; biasIndex: number; normMedian: number | null;
  z: number | null; shiftPct: number | null; ewma: number | null; ucl: number | null; lcl: number | null; cusumPos: number | null; cusumNeg: number | null; isBaseline: boolean; violations: string[];
}
export interface TrendResult { points: TrendPoint[]; baselineMean: number | null; baselineSd: number | null; baselineN: number; lambda: number; cusumK: number; cusumH: number; flags: Flag[] }
export interface Schedule {
  id: number; name: string; testId: number; testCode: string; testName: string; sex: number; ageRangeIds: number[]; periodType: string; cronExpr: string;
  isActive: boolean; nextRunAt: string | null; lastRunAt: string | null; lastStatus: string; lastReportId: number | null; createdAt: string;
}
export interface SettingItem { key: string; value: string; isSecret: boolean; isSet: boolean }
export interface CheckResult {
  ok: boolean; error?: string; details?: string; elapsedMs?: number; count?: number;
  /** Проверка метода контроля качества ЛИС (только для проверки ЛИС). */
  qcChecked?: boolean; qcOk?: boolean; qcCount?: number; qcError?: string;
}
export interface LisTest { lisId: number; code: string; name: string; unit: string; removed: boolean; inCatalog: boolean }
export interface ImportResult { inserted: number; updated: number; skipped: number }


// --- Журнал событий, статистика, экспорт логов (КВАНИТОРИГ) ---
export interface LogExportConfig { enabled: boolean; hasToken: boolean; basePath: string; endpoints: string[] }
export interface SystemLog {
  id: number; ts: string; level: string; module: string; message: string; details: unknown;
  requestId?: string; userId?: number | null; username?: string; path?: string; status?: number | null;
}
export interface Paged<T> { items: T[]; total: number; limit: number; offset: number }
export type LogsResponse = Paged<SystemLog>;
export interface LogsMeta { levels: string[]; modules: string[]; retentionDays: number; loginRetentionDays: number; queryRetentionDays: number; minLevel: string; total: number; errors24h: number; dropped: number }
export interface LoginEvent { id: number; ts: string; username: string; userId: number | null; success: boolean; reason: string; authSource: string; ip: string; userAgent: string }
export type LoginStatsResponse = Paged<LoginEvent>;
export interface LoginSummary {
  total: number; success: number; failed: number; uniqueUsers: number;
  byDay: { day: string; success: number; failed: number }[];
  byUser: { username: string; success: number; failed: number; lastSuccess: string | null; lastFailure: string | null; authSource: string }[];
  failedByIp: { ip: string; failed: number }[];
}
export interface QueryEvent { id: number; ts: string; userId: number | null; username: string; kind: string; testCode: string; params: unknown; durationMs: number; rows: number; success: boolean; error: string }
export type QueryStatsResponse = Paged<QueryEvent>;
export interface AggRow { key: string; label?: string; count: number; failed: number; avgMs: number; rows: number }
export interface QuerySummary { total: number; failed: number; avgDurationMs: number; p95DurationMs: number; totalRows: number; byKind: AggRow[]; byDay: AggRow[]; topTests: AggRow[]; byUser: AggRow[] }
export interface LogExportToken { token: string }

/** Регламентное задание (раздел «Обслуживание БД»). */
export interface MaintenanceJob {
  job: 'cleanup_logs' | 'vacuum_analyze' | 'reindex' | 'pg_stat_reset' | string;
  cron: string; enabled: boolean; nextRunAt: string | null; running: boolean;
  lastRunAt: string | null; lastStatus: '' | 'ok' | 'error' | string; lastMessage: string; durationMs: number;
  /** Час ежедневного запуска (задания загрузки данных ЛИС: collect_monitoring, collect_qc). */
  hour?: number;
  /** Интервал внутридневного запуска в минутах (collect_qc; 0 или отсутствует — только раз в сутки). */
  intervalMin?: number;
}
export interface MaintenanceStatus {
  jobs: MaintenanceJob[]; tz: string; pgStat: boolean;
  settings: { log_retention_days: number; login_stats_retention_days: number; query_stats_retention_days: number; pg_stat_reset_daily: boolean;
    monitoring_collect_hour?: number; qc_collect_hour?: number; qc_collect_interval_min?: number };
}
export interface SlowQuery { query: string; calls: number; mean_exec_time: number; total_exec_time: number; stddev_exec_time: number; rows: number }
export interface DbStatsResponse { available: boolean; items: SlowQuery[] }

// ---- Референсные интервалы (РИ-1 прямой метод, РИ-2 косвенный TML) ----
export type RINum = number | null;
export interface RIAgeGroup { min: number; max: number; label: string; manufLow?: number | null; manufHigh?: number | null }
export interface RIWarning { level: 'info' | 'warn' | 'alert' | string; code: string; group?: string; params?: Record<string, string | number | null> }
export interface RINonparam { low: RINum; high: RINum; lowCi: [RINum, RINum]; highCi: [RINum, RINum]; ciRatio: RINum; reliable: boolean; bootstrap: number }
export interface RIParametric { method: 'boxcox' | 'horn_pesce' | string; lambda: RINum; shift: RINum; mean: RINum; sd: RINum; low: RINum; high: RINum; ad: RINum; adP: RINum; normal: boolean; tukeyOut: number }
export type RIConclusion = 'lis_too_low' | 'lis_too_high' | 'agrees' | 'insufficient' | 'no_norm';
export interface RICompare {
  biasLow: RINum; biasHigh: RINum; nAboveHigh: number; nBelowLow: number; pctAboveHigh: RINum; pctBelowLow: RINum;
  chi2: RINum; pValue: RINum; pctAboveCalcHigh: RINum; conclusion: RIConclusion | string; conclusionLow: RIConclusion | string;
}
export interface RIGroupResult {
  label: string; min: number; max: number; unit: string; nRaw: number; nCut: number; n: number;
  median: RINum; mean: RINum; sd: RINum; insufficient: boolean;
  lis: { low: RINum; high: RINum; spread: boolean; noNormN: number };
  nonparametric: RINonparam | null; parametric: RIParametric | null; compare: RICompare;
  /** Сравнение с границами производителя (null — не заданы). */
  manuf?: RIManufCompare | null; cutLowBasis?: 'manuf' | 'lis' | 'none' | string; cutHighBasis?: 'manuf' | 'lis' | 'none' | string;
}
export interface RIManufCompare {
  low: RINum; high: RINum; biasLow: RINum; biasHigh: RINum; nAboveHigh: number; nBelowLow: number;
  pctAboveHigh: RINum; pctBelowLow: RINum; chi2: RINum; pValue: RINum; conclusion: string; conclusionLow: string;
}
export interface RIPairTest { a: string; b: string; adjacent: boolean; dunnZ: RINum; dunnP: RINum; cohenD: RINum; hbZ: RINum; hbZCrit: RINum; sdRatio: RINum; hbSplit: boolean; split: boolean; decision: string }
export interface RIPartition {
  kruskalWallis: { h: number; df: number; pValue: number } | null; sdr: RINum; pairs: RIPairTest[];
  lahti: { group: string; n: number; pctBelow: RINum; pctAbove: RINum; split: boolean; smallN: boolean }[];
  decision: 'split' | 'merge' | string; reasons: string[];
}
export interface RIHistBin { lo: RINum; hi: RINum; mid: RINum; count: number; model: RINum }
export interface RITML {
  n: number; lambda: RINum; shift: RINum; mu: RINum; sigma: RINum; healthyMean: RINum; healthyShare: RINum;
  windowLow: RINum; windowHigh: RINum; windowN: number; low: RINum; high: RINum; chi2: RINum; df: number;
  candidates: number; components: number; histogram: RIHistBin[]; suitable: boolean;
}
export interface RISet { analyzer: string; nRaw: number; groups: RIGroupResult[]; partition: RIPartition | null; tml: RITML | null; warnings: RIWarning[] }
export interface RIResult { params: { cutFactor: number; bootstrap: number; seed: number; minN: number }; totalN: number; analyzers: string[]; sets: RISet[]; warnings: RIWarning[] }
export interface RIStudy {
  id: number; testCode: string; testName: string; sex: number; ageGroups: RIAgeGroup[]; analyzer: string | null; equipment?: EquipmentRef | null;
  periodFrom: string; periodTo: string; status: 'pending' | 'running' | 'done' | 'error' | string; error: string;
  createdBy: number | null; createdAt: string; finishedAt: string | null; result?: RIResult | null;
}

// ---------- Мониторинг PBRTQC ----------
export type MonitoringSex = 'M' | 'F' | 'both';
export interface MonitoringConfig {
  id: number;
  /** Читаемое название; если пусто — показываем код теста. */
  name: string;
  groupId?: number | null;
  testCode: string;
  sex: MonitoringSex;
  ageRangeIds: number[] | null;
  ewmaLambda: number;
  cusumK: number;
  cusumH: number;
  minN: number;
  baselineStart: string | null;
  baselineEnd: string | null;
  baselineTarget: number | null;
  baselineSigma: number | null;
  active: boolean;
  equipmentId: number | null;
  /** Алиасы контроля качества: коды тестов ЛИС, контрольные данные которых объединяются с этим тестом (≤20). */
  qcAliases?: string[];
  /** Произвольные границы «мин–макс» графиков по полу (сохраняются в конфигурации). */
  chartLimits?: ChartLimits;
  createdBy: number | null;
  createdAt: string;
  updatedAt: string;
}

/** Граница графика: любое значение может быть не задано. */
export interface ChartLimit { min: number | null; max: number | null }
/** compare — «Сравнение анализаторов», median — контрольная карта медианы. */
export type ChartLimitKind = 'compare' | 'median';
export type ChartLimits = Partial<Record<ChartLimitKind, Partial<Record<'M' | 'F', ChartLimit>>>>;

export interface MonitoringGroup { id: number; name: string; sortOrder: number; createdBy?: number | null; createdAt: string }

/** Одиночный результат пациента (для scatter-графика и таблицы). */
export interface MonitoringRawValue {
  id: number;
  configId: number;
  statDate: string;
  sex: 'M' | 'F';
  age: number;
  ageRangeId?: number | null;
  value: number;
  refLow?: number | null;
  refHigh?: number | null;
  /** normal / high / low из ЛИС; пусто — нет данных. */
  normStatus?: string | null;
  /** Анализатор результата; null — прибор в ЛИС не определён. */
  equipmentId?: number | null;
  equipmentName?: string;
  /** Дата и время выполнения результата в ЛИС (done_date), если передано. */
  doneAt?: string | null;
}

export interface MonitoringDailyStat {
  id: number;
  configId: number;
  statDate: string;
  sex: string;
  ageRangeId: number | null;
  n: number;
  mean: number | null;
  median: number | null;
  trimmedMean: number | null;
  sd: number | null;
  iqr: number | null;
  p10: number | null;
  p25: number | null;
  p75: number | null;
  p90: number | null;
  valMin: number | null;
  valMax: number | null;
  ewma: number | null;
  cusumPos: number;
  cusumNeg: number;
  /** Анализатор серии; null — сводный ряд по всем анализаторам (справочный). */
  equipmentId?: number | null;
  equipmentName?: string;
  createdAt: string;
}

export type AlertSeverity = 'critical' | 'warning' | 'info';

export interface MonitoringAlert {
  id: number;
  configId: number;
  statDate: string;
  alertType: string;
  severity: AlertSeverity;
  sex: string | null;
  ageRangeId: number | null;
  value: number | null;
  threshold: number | null;
  message: string | null;
  acknowledged: boolean;
  ackBy: number | null;
  ackAt: string | null;
  equipmentId?: number | null;
  equipmentName?: string;
  createdAt: string;
  /** Контроль качества того же прибора в тот же день: warning | reject (нет поля — нарушений нет / не ставился). */
  qcStatus?: 'warning' | 'reject' | string;
  qcRules?: string[];
  /** Исходный уровень, если он повышен из-за отбраковки контроля. */
  severityBase?: AlertSeverity | string;
}

/** Базовая линия серии (пол × возрастная группа × анализатор). */
export interface MonitoringSeriesBaseline {
  configId: number;
  sex: string;
  ageRangeId: number | null;
  equipmentId: number | null;
  equipmentName: string;
  baselineStart: string;
  baselineEnd: string;
  target: number;
  sigma: number;
  days: number;
  updatedAt: string;
}

/** Серия конфигурации по сохранённой статистике. */
export interface MonitoringSeries {
  sex: string;
  ageRangeId: number | null;
  equipmentId: number | null;
  equipmentName: string;
  firstDate: string;
  lastDate: string;
  points: number;
  totalN: number;
  baseline: MonitoringSeriesBaseline | null;
}

export type BaselineStatus = 'ok' | 'insufficient' | 'zero_sigma';
export interface MonitoringBaselineResult {
  configId: number;
  from: string;
  to: string;
  saved: number;
  recomputed: number;
  series: {
    sex: string; ageRangeId: number | null; equipmentId: number | null; equipmentName: string;
    days: number; target: number | null; sigma: number | null; status: BaselineStatus;
  }[];
  /** Последняя дата собранной суточной статистики ('' — данных нет). */
  lastDataDate: string;
  /** no_data_after_period — после конца периода нет собранных дней (CUSUM/EWMA копятся только по новым дням). */
  warning?: 'no_data_after_period';
}

export interface MonitoringEvent {
  id: number;
  configId: number | null;
  testCode?: string | null;
  equipmentId?: number | null;
  eventDate: string;
  /** Точное время события (ISO), если известно. */
  eventAt?: string | null;
  eventType: string;
  lot?: string | null;
  description: string | null;
  source?: string;
  createdBy: number | null;
  createdAt: string;
  /** Поля синтетических событий контроля качества (source = 'qc', id < 0). */
  equipmentName?: string;
  qcStatus?: string;
  qcRules?: string[];
  qcLevels?: number[];
  qcPrevLot?: string | null;
}

// ---------- Контроль качества (get_lis_qc_data) ----------

export type QcStatus = 'ok' | 'warning' | 'reject' | 'removed' | 'no_target';
export type QcRuleLevel = 'warning' | 'reject';

export interface QcTest {
  testCode: string;
  name: string;
  configIds: number[];
  groupId: number | null;
  points: number;
  lastMeasure: string | null;
  /** Алиасы контроля качества из конфигураций мониторинга. */
  qcAliases?: string[];
}

export interface QcPoint {
  pointId: number;
  seriesId: number;
  seriesName: string;
  seriesStart: string | null;
  seriesEnd: string | null;
  /** Признак действующей серии из ЛИС (Active: 1 → true, 0 → false; null — старые записи до загрузки поля). */
  seriesActive?: boolean | null;
  pointIndex: number;
  levelRank: number;
  qcMethod: string;
  equipmentId: number;
  equipmentName: string;
  testCode: string;
  testId: number;
  testName: string;
  measureDate: string;
  measureDay: string;
  value: number;
  targetMean: number | null;
  targetSd: number | null;
  targetCv: number | null;
  zScore: number | null;
  deviationPct: number | null;
  removed: boolean;
  /** z = (x − цель) / SD цели; null для исключённых и точек без цели. */
  z: number | null;
  /** Коды сработавших включённых правил Вестгарда. */
  violations: string[];
  status: QcStatus;
  /** Причина исключения точки (код), указанная в нашей системе. */
  removeReason?: string | null;
  removeComment?: string;
  removeReasonAt?: string;
  removeReasonBy?: string;
}

export interface QcSummaryRow {
  equipmentId: number;
  equipmentName: string;
  levelRank: number;
  n: number;
  removedN: number;
  mean: number | null;
  sd: number | null;
  cv: number | null;
  targetMean: number | null;
  targetSd: number | null;
  biasPct: number | null;
  meanZ: number | null;
  lastMeasure: string | null;
  seriesIds: number[];
  status: QcStatus;
  violations: Record<string, number>;
  lastViolation: string | null;
  lastRules: string[];
}

export interface WestgardRule {
  code: string;
  enabled: boolean;
  level: QcRuleLevel;
}

export interface QcRulesResponse {
  rules: WestgardRule[];
  defaults: WestgardRule[];
}

// ---------- Контроль качества в отчёте за период (Этап 13.4) ----------

export interface QcDay {
  equipmentId: number;
  equipmentName: string;
  day: string;
  status: QcStatus;
  rules: string[];
  levels: number[];
  n: number;
}

export interface QcLotChange {
  equipmentId: number;
  equipmentName: string;
  day: string;
  levelRank: number;
  seriesId: number;
  seriesName: string;
  prevSeriesId: number;
  prevSeriesName: string;
}

export type QcVerdict = 'confirmed' | 'patient_only' | 'qc_only' | 'opposite' | 'none' | 'no_qc' | 'no_patients' | 'single';

export interface QcCompareRow {
  equipmentId: number;
  equipmentName: string;
  qcN: number;
  qcBiasPct: number | null;
  qcMeanZ: number | null;
  qcRelPct: number | null;
  qcStatus: QcStatus;
  patientN: number;
  patientMedian: number | null;
  patientRelPct: number | null;
  verdict: QcVerdict;
}

export interface ReportQc {
  testCode: string;
  monitored: boolean;
  from: string;
  to: string;
  equipmentId: number | null;
  thresholdPct: number;
  points: number;
  removedN: number;
  summary: QcSummaryRow[];
  days: QcDay[];
  lotChanges: QcLotChange[];
  comparison: QcCompareRow[];
}

// ---------- Дашборд (Этап 14) ----------
export type Light = 'green' | 'yellow' | 'red' | 'grey';
export type DashReason = 'no_qc_gap' | 'qc_rejected' | 'lot_no_qc' | 'qc_warning' | 'qc_overdue' | string;
export interface DashCell {
  equipmentId: number; equipmentName: string; light: Light; reasons: DashReason[];
  lastQcAt: string | null; lastQcStatus?: string; lastQcRules: string[]; lastQcLevels: number[];
  hoursSinceQc: number | null; lotChangedAt: string | null; results: number; unconfirmed: number;
}
export interface DashTest { testCode: string; name: string; qcAliases: string[]; light: Light; cells: DashCell[] }
export interface DashReject { testCode: string; qcTestCode: string; equipmentId: number; equipmentName: string; at: string; rules: string[]; levels: number[]; resolved: boolean }
export interface DashLotChange {
  id: number; equipmentId: number; equipmentName: string; testCode: string; reagentName: string; lotNo: string; prevLotNo: string;
  openedAt: string; needsQc: boolean; testsNoQc: string[];
}
export interface UnconfirmedRow {
  testCode: string; name: string; equipmentId: number; equipmentName: string; results: number; unconfirmed: number;
  noQcGap: number; qcRejected: number; lotNoQc: number; first: string | null; last: string | null;
}
export interface Dashboard {
  generatedAt: string; days: number; since: string; maxGapHours: number;
  equipment: { id: number; name: string }[]; tests: DashTest[]; lights: Partial<Record<Light, number>>;
  rejects: DashReject[]; lotChanges: DashLotChange[];
  unconfirmed: { results: number; unconfirmed: number; noDoneAt: number; byReason: Record<string, number>; rows: UnconfirmedRow[] };
}
export type UnconfirmedReason = 'no_qc_gap' | 'qc_rejected' | 'lot_no_qc';
/** Строка GET /api/dashboard/unconfirmed — результат пациента без подтверждения контролем. */
export interface UnconfirmedItem {
  doneAt: string; testCode: string; name: string; equipmentId: number; equipmentName: string;
  sampleNo: string | null; activationDate: string | null; value: number; unit?: string; sex: string; age: number; reason: UnconfirmedReason;
}
export interface UnconfirmedPage { items: UnconfirmedItem[]; total: number; page: number; pageSize: number }
export interface DashboardResponse { dashboard: Dashboard; alerts: { counts: { critical: number; warning: number }; items: MonitoringAlert[] } }

// ---------- Реагенты (Этап 14) ----------
export type UdfType = 'text' | 'number' | 'date' | 'bool' | 'select';
export interface UdfField { id: number; code: string; label: string; fieldType: UdfType; options: string[]; required: boolean; sortOrder: number; active: boolean; createdAt?: string }
export interface ReagentPhoto { id: number; lotId: number; mime: string; fileName: string; size: number; createdAt: string }
export interface StockCheck { status: 'ok' | 'error' | 'disabled' | string; lot?: string; available: boolean; quantity: number; packages?: unknown; error?: string; checkedAt: string }
export interface ReagentLot {
  id: number; equipmentId: number; equipmentName: string; testCode: string | null; reagentName: string; manufacturerArticle: string;
  lotNo: string; packageNo: string; expiryDate: string | null; openedAt: string; notes: string; udf: Record<string, unknown> | null;
  prevLotNo: string | null; lotChanged: boolean; stockCheck: StockCheck | null; source: string; eventId: number | null;
  createdBy: number | null; createdByName: string | null; createdAt: string; photos: ReagentPhoto[] | null;
}
export interface ReagentAnalysis { previous: ReagentLot | null; lotChanged: boolean; stockCheck: StockCheck | null; warnings: string[] }
export interface ReagentCreateResult extends ReagentAnalysis { lot: ReagentLot }

/** Запись локального справочника анализаторов (GET /api/equipment). */
export interface EquipmentItem {
  id: number; lisEquipmentId: number | null; code: string; name: string; alias: string; model: string; producer: string;
  isActive: boolean; notes: string; createdAt: string; updatedAt: string;
}

/** Итог синхронизации справочника анализаторов с ЛИС (POST /api/equipment/sync). */
export interface EquipmentSyncResult { inserted: number; updated: number; skipped: number }
