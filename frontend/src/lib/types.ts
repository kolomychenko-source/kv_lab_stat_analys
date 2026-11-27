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
}
export interface Observation { date: string; age: number; sex: number; value: number; normLow?: number; normHigh?: number; status: string }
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
}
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
export interface CheckResult { ok: boolean; error?: string; details?: string; elapsedMs?: number; count?: number }
export interface LisTest { lisId: number; code: string; name: string; unit: string; removed: boolean; inCatalog: boolean }
export interface ImportResult { inserted: number; updated: number; skipped: number }
