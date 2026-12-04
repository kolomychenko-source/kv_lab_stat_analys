import { useMemo, useRef, useState, type ReactElement } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Area, Bar, BarChart, CartesianGrid, Cell, ComposedChart, Legend, Line, LineChart, ReferenceArea, ReferenceLine,
  ResponsiveContainer, Scatter, ScatterChart, Tooltip, XAxis, YAxis,
} from 'recharts';
import {
  AlertTriangle, ArrowLeft, Calculator, Check, CheckCheck, ChevronDown, ChevronRight, Filter, Info, PanelRightClose, PanelRightOpen, Pencil, Plus,
  Trash2, X,
} from 'lucide-react';
import { api } from '../lib/api';
import type {
  AlertSeverity, ChartLimit, MonitoringAlert, MonitoringConfig, MonitoringDailyStat, MonitoringEvent, MonitoringRawValue, MonitoringSeries, MonitoringSeriesBaseline,
} from '../lib/types';
import { t } from '../i18n';
import { fmt, fmtDate, isoDate } from '../lib/format';
import { useAgeRanges, useIsAdmin } from '../lib/hooks';
import { useAuth } from '../lib/store';
import DataTable, { Column } from '../components/DataTable';
import { ActionField, ErrorBox, Field, HelpBlock, Kpi, PageHeader } from '../components/ui';
import Tabs from '../components/Tabs';
import { weekendAreasTime, weekendBars, withWeekend } from '../components/Weekends';
import { useUiPref } from '../lib/prefs';
import { dataRangeOf, defaultYScale, usePan, useWheelZoom, YScale, YScaleControls, yDomain } from '../components/ChartControls';
import { useLisEquipment } from '../components/EquipmentPicker';
import MonitoringConfigModal, { useMonitoringGroups } from './MonitoringConfig';
import MonitoringBaselineModal from './MonitoringBaselineModal';
import ChartLimitsEditor, { limitLines, limitOf, limitValues } from './MonitoringChartLimits';
import MonitoringTree, { nodeOf, type TreeNode } from './MonitoringTree';

// Цвета графиков
const C = {
  median: '#1570ef', ewma: '#f79009', target: '#344054', low: '#98a2b3', alert: '#d92d20', warn: '#667085',
  rangeOuter: '#b2ccff', rangeInner: '#528bff', pos: '#d92d20', neg: '#1570ef', ok: '#12b76a', event: '#7847c7',
};
const EVENT_TYPES = ['calibration', 'reagent_lot', 'calibrator_lot', 'control_lot', 'reagent_open', 'qc', 'maintenance', 'repair',
  'part_replace', 'software_update', 'environment', 'baseline_reset', 'other'];
/** Минимум рабочих дней для расчёта базовой линии (как на сервере). */
const BASELINE_MIN_DAYS = 5;
const PAGE = 30;

const dayMs = (s: string) => new Date(`${s.slice(0, 10)}T00:00:00`).getTime();
const msDay = (v: number) => isoDate(new Date(v));
const daysAgo = (n: number) => { const d = new Date(); d.setDate(d.getDate() - n); return isoDate(d); };
const sexText = (s: string) => t(s === 'M' ? 'monitoring.sexM' : s === 'F' ? 'monitoring.sexF' : 'monitoring.sexBoth');
const alertText = (a: string) => t(`monitoring.alertType_${a}`);
const eventText = (e: string) => t(`monitoring.eventType_${e}`);
const SEVERITIES: AlertSeverity[] = ['critical', 'warning', 'info'];
const sevTag = (s: AlertSeverity | undefined) => (s === 'critical' ? 'tag-high' : s === 'warning' ? 'tag-low' : 'tag-muted');
const sevText = (s: AlertSeverity | undefined) => t(`monitoring.severity_${s ?? 'info'}`);
const sevOf = (a: MonitoringAlert): AlertSeverity => a.severity ?? (a.alertType === 'low_n' ? 'info' : 'warning');
const ALERT_TYPES = ['cusum_pos', 'cusum_neg', 'ewma_high', 'ewma_low', 'trend_up', 'trend_down', 'low_n'];
/** Заголовок колонки с иконкой-подсказкой (title). */
const hintTitle = (label: string, hint: string) => (
  <span className="inline-flex items-center gap-1">{label}<span title={hint} className="text-muted cursor-help"><Info className="w-3 h-3" /></span></span>
);
const alertTag = (a: string) => (a === 'low_n' ? 'tag-muted' : a.endsWith('_neg') || a.endsWith('_low') || a.endsWith('_down') ? 'tag-low' : 'tag-high');

/** Фильтр строк таблицы по датам (внутри применённого периода) — для панели над DataTable. */
interface DateRange { from: string; to: string }
const NO_RANGE: DateRange = { from: '', to: '' };
const inRange = (d: string, r: DateRange) => (!r.from || d >= r.from) && (!r.to || d <= r.to);
function TableDateFilter({ value, onChange, min, max }: { value: DateRange; onChange: (r: DateRange) => void; min: string; max: string }) {
  return (
    <span className="inline-flex items-center gap-1 flex-wrap" title={t('monitoring.tableDatesHint')}>
      <span className="text-[0.8571rem] text-muted">{t('monitoring.tableDates')}:</span>
      <input type="date" className="input w-auto h-[32px]" aria-label={t('monitoring.tableDateFrom')} title={t('monitoring.tableDateFrom')}
        value={value.from} min={min} max={value.to || max} onChange={(e) => onChange({ ...value, from: e.target.value })} />
      <span className="text-muted">—</span>
      <input type="date" className="input w-auto h-[32px]" aria-label={t('monitoring.tableDateTo')} title={t('monitoring.tableDateTo')}
        value={value.to} min={value.from || min} max={max} onChange={(e) => onChange({ ...value, to: e.target.value })} />
      {(value.from || value.to) && (
        <button type="button" className="btn-icon" title={t('common.reset')} aria-label={t('common.reset')} onClick={() => onChange(NO_RANGE)}><X className="icon-sm" /></button>
      )}
    </span>
  );
}

/** Точка графика: суточная статистика + вычисленные поля. */
interface Point {
  x: number; date: string; n: number; low: boolean;
  median: number | null; ewma: number | null; trimmedMean: number | null;
  p10: number | null; p25: number | null; p75: number | null; p90: number | null;
  cusumPos: number; cusumNeg: number; alerts: MonitoringAlert[];
}

const xAxisProps = {
  dataKey: 'x', type: 'number' as const, scale: 'time' as const, domain: ['dataMin', 'dataMax'] as [string, string],
  tickFormatter: (v: number) => fmtDate(msDay(v)), fontSize: 11, minTickGap: 24,
};

/** Вертикальные маркеры событий на оси X. */
function eventLines(events: MonitoringEvent[]) {
  return events.map((e) => {
    const col = e.eventType === 'qc_violation' ? C.alert : C.event; // отбраковка контроля — красным
    return (
      <ReferenceLine key={`ev-${e.id}`} x={dayMs(e.eventDate)} stroke={col} strokeDasharray="4 3"
        label={{ value: `▼ ${eventText(e.eventType)}`, position: 'insideTopLeft', fontSize: 10, fill: col }} />
    );
  });
}
/** Синтетическое событие из данных контроля качества (не хранится в БД, не удаляется). */
const isQcEvent = (e: MonitoringEvent) => e.source === 'qc' || e.id < 0;
/** Описание события контроля: уровни, правила, смена серии. */
function qcEventText(e: MonitoringEvent) {
  const lv = (e.qcLevels ?? []).join(', ');
  if (e.eventType === 'qc_lot_change') return t('monitoring.qcLotChangeText', { level: lv, prev: e.qcPrevLot || '—', lot: e.lot || '—' });
  return t('monitoring.qcViolationText', { levels: lv || '—', rules: (e.qcRules ?? []).join(', ') || '—' });
}
const qcTag = (s: string | null | undefined) => (s === 'reject' ? 'tag-high' : 'tag-low');

function PointTooltip({ active, payload }: { active?: boolean; payload?: { payload: Point }[] }) {
  if (!active || !payload?.length) return null;
  const p = payload[0].payload;
  return (
    <div className="card px-3 py-2 text-[0.8571rem] grid gap-0.5">
      <b>{fmtDate(p.date)}</b>
      <span>{t('monitoring.legendMedian')}: {fmt(p.median, 3)}</span>
      <span>{t('monitoring.legendEWMA')}: {fmt(p.ewma, 3)}</span>
      {p.p25 != null && <span>{t('monitoring.legendIQR')}: {fmt(p.p25, 3)} – {fmt(p.p75, 3)}</span>}
      {p.p10 != null && <span>{t('monitoring.legendRange')}: {fmt(p.p10, 3)} – {fmt(p.p90, 3)}</span>}
      <span>{t('monitoring.legendCusumPos')}: {fmt(p.cusumPos, 2)} · {t('monitoring.legendCusumNeg')}: {fmt(p.cusumNeg, 2)}</span>
      <span className={p.low ? 'text-muted' : ''}>{t('monitoring.tooltipN', { n: p.n })}</span>
      {p.alerts.map((a) => <span key={a.id} className="text-danger">⚠ {alertText(a.alertType)}</span>)}
    </div>
  );
}

/** Подзаголовок графика внутри секции (например, «Мужчины») и необязательная подсказка. */
function ChartPanel({ title, hint, children }: { title?: string; hint?: string; children: React.ReactNode }) {
  return (
    <div className="grid gap-2 min-w-0">
      {(title || hint) && (
        <div className="flex items-center gap-2">
          {title && <h3 className="font-semibold m-0">{title}</h3>}
          {hint && <span title={hint} className="text-muted cursor-help"><Info className="icon-sm" /></span>}
        </div>
      )}
      {children}
    </div>
  );
}

/** Сворачиваемая секция страницы: заголовок, счётчик, действия и кнопка «Свернуть/Развернуть». */
function Section({ title, count, open, onToggle, actions, hint, children }: {
  title: string; count?: number; open: boolean; onToggle: () => void; actions?: React.ReactNode; hint?: string; children: React.ReactNode;
}) {
  return (
    <div className="panel grid gap-3">
      <div className="flex items-center justify-between gap-2 flex-wrap">
        <div className="flex items-center gap-2">
          <button type="button" className="flex items-center gap-2 h2" onClick={onToggle}>
            {open ? <ChevronDown className="icon-sm" /> : <ChevronRight className="icon-sm" />}
            {title}{count != null && <span className="tag-muted">{count}</span>}
          </button>
          {hint && <span title={hint} className="text-muted cursor-help"><Info className="icon-sm" /></span>}
        </div>
        <div className="flex items-center gap-2 flex-wrap">
          {open && actions}
          <button type="button" className="btn-secondary btn-sm" onClick={onToggle}>
            {open ? t('monitoring.collapseSection') : t('monitoring.expandSection')}
          </button>
        </div>
      </div>
      {open && children}
    </div>
  );
}

/** Серия данных одного пола (для конфигурации «оба пола» — две серии: M и F). */
interface Series { sex: string; title?: string; points: Point[]; baseline: MonitoringSeriesBaseline | null }

const sexTitle = (s: string) => t(s === 'M' ? 'monitoring.males' : s === 'F' ? 'monitoring.females' : 'monitoring.sexBoth');

function MedianChart({ points, baseline, events, limit }: {
  points: Point[]; baseline: MonitoringSeriesBaseline | null; events: MonitoringEvent[]; limit: ChartLimit | null;
}) {
  const mu = baseline?.target ?? null, sigma = baseline?.sigma ?? null;
  const hasBaseline = mu != null && sigma != null && sigma > 0;
  const [y, setY] = useState<YScale>(defaultYScale);
  const ref = useRef<HTMLDivElement>(null);
  const range = useMemo(() => dataRangeOf([
    ...points.flatMap((p) => [p.median, p.ewma]),
    ...(hasBaseline ? [mu! - 3 * sigma!, mu! + 3 * sigma!] : []),
    ...limitValues(limit),
  ]), [points, hasBaseline, mu, sigma, limit]);
  useWheelZoom(ref, y, setY, range);
  usePan(ref, y, setY, range);
  const medianDot = (props: { cx?: number; cy?: number; payload?: Point; index?: number }): ReactElement => {
    const { cx, cy, payload, index } = props;
    if (cx == null || cy == null || payload?.median == null) return <g key={`d-${index}`} />;
    const hasAlert = payload.alerts.some((a) => a.alertType !== 'low_n');
    return <circle key={`d-${index}`} cx={cx} cy={cy} r={hasAlert ? 4.5 : 3}
      fill={payload.low ? C.low : hasAlert ? C.alert : C.median} stroke="#fff" strokeWidth={1} />;
  };
  return (
    <>
      <YScaleControls value={y} onChange={setY} dataRange={range} />
      <div ref={ref} style={{ height: 340 }}>
        <ResponsiveContainer>
          <ComposedChart data={points} margin={{ top: 18, right: 20, bottom: 0, left: 0 }}>
            <CartesianGrid strokeDasharray="3 3" />
            {weekendAreasTime(points[0]?.x, points[points.length - 1]?.x)}
            <XAxis {...xAxisProps} />
            <YAxis fontSize={11} domain={yDomain(y)} allowDataOverflow={!y.auto} />
            <Tooltip content={<PointTooltip />} />
            <Legend />
            {hasBaseline && <ReferenceArea y1={mu! - 3 * sigma!} y2={mu! + 3 * sigma!} fill={C.alert} fillOpacity={0.08} ifOverflow="hidden" />}
            {hasBaseline && <ReferenceArea y1={mu! - 2 * sigma!} y2={mu! + 2 * sigma!} fill={C.warn} fillOpacity={0.15} ifOverflow="hidden" />}
            {hasBaseline && <ReferenceLine y={mu!} stroke={C.target} strokeDasharray="6 4" label={{ value: t('monitoring.legendTarget'), position: 'right', fontSize: 11 }} />}
            {limitLines(limit)}
            {eventLines(events)}
            <Line dataKey="median" name={t('monitoring.legendMedian')} stroke={C.median} strokeWidth={1.5} dot={medianDot} connectNulls isAnimationActive={false} />
            <Line dataKey="ewma" name={t('monitoring.legendEWMA')} stroke={C.ewma} strokeWidth={2} dot={false} connectNulls isAnimationActive={false} />
          </ComposedChart>
        </ResponsiveContainer>
      </div>
    </>
  );
}

function RangeChart({ points, events }: { points: Point[]; events: MonitoringEvent[] }) {
  const [y, setY] = useState<YScale>(defaultYScale);
  const ref = useRef<HTMLDivElement>(null);
  const range = useMemo(() => dataRangeOf(points.flatMap((p) => [p.p10, p.p90, p.median])), [points]);
  useWheelZoom(ref, y, setY, range);
  usePan(ref, y, setY, range);
  return (
    <>
      <YScaleControls value={y} onChange={setY} dataRange={range} />
      <div ref={ref} style={{ height: 300 }}>
        <ResponsiveContainer>
          <ComposedChart data={points} margin={{ top: 10, right: 20, bottom: 0, left: 0 }}>
            <CartesianGrid strokeDasharray="3 3" />
            {weekendAreasTime(points[0]?.x, points[points.length - 1]?.x)}
            <XAxis {...xAxisProps} />
            <YAxis fontSize={11} domain={yDomain(y)} allowDataOverflow={!y.auto} />
            <Tooltip content={<PointTooltip />} />
            <Legend />
            <Area dataKey={(p: Point) => (p.p10 != null && p.p90 != null ? [p.p10, p.p90] : null)} name={t('monitoring.legendRange')}
              stroke="none" fill={C.rangeOuter} fillOpacity={0.5} connectNulls isAnimationActive={false} />
            <Area dataKey={(p: Point) => (p.p25 != null && p.p75 != null ? [p.p25, p.p75] : null)} name={t('monitoring.legendIQR')}
              stroke="none" fill={C.rangeInner} fillOpacity={0.5} connectNulls isAnimationActive={false} />
            <Line dataKey="median" name={t('monitoring.legendMedian')} stroke={C.target} strokeWidth={1} dot={false} connectNulls isAnimationActive={false} />
            {eventLines(events)}
          </ComposedChart>
        </ResponsiveContainer>
      </div>
    </>
  );
}

/**
 * Подсказка над картой серии, когда CUSUM/EWMA-тревоги не могут копиться: нет базовой линии (μ₀, σ) или
 * в отображаемых данных нет дней после конца базового периода. Кнопка открывает расчёт базовой линии.
 */
function BaselineNotice({ baseline, points, onCreate }: { baseline: MonitoringSeriesBaseline | null; points: Point[]; onCreate?: () => void }) {
  const last = points[points.length - 1]?.date;
  const noBaseline = !baseline || !(baseline.sigma > 0);
  const end = baseline?.baselineEnd?.slice(0, 10) ?? '';
  const noAfter = !noBaseline && !!last && end >= last;
  if (!noBaseline && !noAfter) return null;
  return (
    <div className="grid gap-2 rounded-[9px] px-3 py-2 bg-subtle text-[0.8571rem]">
      <span className="tag-low w-fit">{noBaseline ? t('monitoring.baselineNotSet') : t('monitoring.cusumNoAfterTag')}</span>
      <span className="sub">{noBaseline ? t('monitoring.cusumNoBaselineText') : t('monitoring.cusumNoAfterText', { date: fmtDate(end) })}</span>
      {onCreate ? (
        <button type="button" className="btn-secondary btn-sm w-fit" onClick={onCreate}>
          <Calculator className="icon-sm" />{noBaseline ? t('monitoring.baselineCreate') : t('monitoring.baselineChangePeriod')}
        </button>
      ) : <span className="text-muted">{t('monitoring.baselineAskAdmin')}</span>}
    </div>
  );
}

function CusumChart({ points, cfg, events, baseline }: { points: Point[]; cfg: MonitoringConfig; events: MonitoringEvent[]; baseline: MonitoringSeriesBaseline | null }) {
  // CUSUM на сервере считается по z-оценкам (в единицах σ) — порог ±h без пересчёта
  const data = useMemo(() => points.map((p) => ({ ...p, cusumNegPlot: -p.cusumNeg })), [points]);
  // Базовый период: внутри него CUSUM не накапливается (это эталон), отсчёт — со следующего дня
  const x0 = points[0]?.x, x1 = points[points.length - 1]?.x;
  const bl = baseline && x0 != null && x1 != null
    ? { a: Math.max(dayMs(baseline.baselineStart), x0), b: Math.min(dayMs(baseline.baselineEnd), x1) } : null;
  return (
    <div style={{ height: 280 }}>
      <ResponsiveContainer>
        <LineChart data={data} margin={{ top: 18, right: 20, bottom: 0, left: 0 }}>
          <CartesianGrid strokeDasharray="3 3" />
          {weekendAreasTime(points[0]?.x, points[points.length - 1]?.x)}
          <XAxis {...xAxisProps} />
          <YAxis fontSize={11} domain={[(min: number) => Math.min(min, -cfg.cusumH * 1.2), (max: number) => Math.max(max, cfg.cusumH * 1.2)]}
            tickFormatter={(v: number) => fmt(v, 1)} />
          <Tooltip content={<PointTooltip />} />
          <Legend />
          <ReferenceLine y={cfg.cusumH} stroke={C.alert} strokeDasharray="6 4" label={{ value: `${t('monitoring.legendCusumThreshold')} +${fmt(cfg.cusumH, 1)}`, position: 'insideTopRight', fontSize: 10, fill: C.alert }} />
          <ReferenceLine y={-cfg.cusumH} stroke={C.alert} strokeDasharray="6 4" label={{ value: `−${fmt(cfg.cusumH, 1)}`, position: 'insideBottomRight', fontSize: 10, fill: C.alert }} />
          <ReferenceLine y={0} stroke={C.target} />
          {bl && bl.a <= bl.b && <ReferenceArea x1={bl.a} x2={bl.b} fill={C.event} fillOpacity={0.08} ifOverflow="hidden"
            label={{ value: t('monitoring.baselinePeriodArea'), position: 'insideTopLeft', fontSize: 10, fill: C.event }} />}
          {eventLines(events)}
          <Line dataKey="cusumPos" name={t('monitoring.legendCusumPos')} stroke={C.pos} strokeWidth={1.5} dot={false} isAnimationActive={false} />
          <Line dataKey="cusumNegPlot" name={t('monitoring.legendCusumNeg')} stroke={C.neg} strokeWidth={1.5} dot={false} isAnimationActive={false} />
        </LineChart>
      </ResponsiveContainer>
    </div>
  );
}

function NChart({ points, cfg }: { points: Point[]; cfg: MonitoringConfig }) {
  return (
    <div style={{ height: 260 }}>
      <ResponsiveContainer>
        <BarChart data={withWeekend(points, (p) => p.date)} margin={{ top: 18, right: 20, bottom: 0, left: 0 }}>
          <CartesianGrid strokeDasharray="3 3" />
          {weekendBars('date')}
          <XAxis dataKey="date" tickFormatter={(v: string) => fmtDate(v)} fontSize={11} minTickGap={24} />
          <YAxis fontSize={11} allowDecimals={false} domain={[0, (max: number) => Math.max(max, cfg.minN * 1.2)]} />
          <Tooltip content={<PointTooltip />} />
          <ReferenceLine y={cfg.minN} stroke={C.warn} strokeDasharray="6 4" label={{ value: `${t('monitoring.legendMinN')} ${cfg.minN}`, position: 'insideTopRight', fontSize: 10 }} />
          <Bar dataKey="n" name={t('monitoring.legendN')} isAnimationActive={false}>
            {points.map((p) => <Cell key={p.date} fill={p.low ? C.low : C.ok} />)}
          </Bar>
        </BarChart>
      </ResponsiveContainer>
    </div>
  );
}

// ---------- Результаты пациентов (сырые значения) ----------

const RAW_PAGE = 50;
/** Предел точек на одном scatter-графике: SVG с десятками тысяч точек тормозит. */
const SCATTER_MAX = 4000;
const normKey = (s?: string | null) => {
  const v = (s ?? '').trim().toLowerCase();
  return v === 'normal' || v === 'high' || v === 'low' ? v : '';
};
const NORM_COLOR: Record<string, string> = { normal: '#12b76a', high: '#f79009', low: '#1570ef', '': '#98a2b3' };
const normText = (s?: string | null) => {
  const k = normKey(s);
  return t(k === 'normal' ? 'monitoring.normStatusNorm' : k === 'high' ? 'monitoring.normStatusHigh' : k === 'low' ? 'monitoring.normStatusLow' : 'monitoring.normStatusUnknown');
};
const normTag = (s?: string | null) => {
  const k = normKey(s);
  return k === 'normal' ? 'tag-ok' : k === 'high' ? 'tag-high' : k === 'low' ? 'tag-low' : 'tag-muted';
};
const sexIcon = (s: string) => (s === 'M' ? '♂' : s === 'F' ? '♀' : '—');
const refText = (lo?: number | null, hi?: number | null) => (lo == null && hi == null ? '—' : `${fmt(lo ?? null, 3)} – ${fmt(hi ?? null, 3)}`);

function median(xs: number[]): number | null {
  if (!xs.length) return null;
  const a = [...xs].sort((x, y) => x - y);
  const m = Math.floor(a.length / 2);
  return a.length % 2 ? a[m] : (a[m - 1] + a[m]) / 2;
}

/** Медиана референса по срезу; null, если референс есть меньше чем у половины результатов. */
function refMedian(rows: MonitoringRawValue[], key: 'refLow' | 'refHigh'): number | null {
  const xs = rows.map((r) => r[key]).filter((v): v is number => v != null && Number.isFinite(v));
  return xs.length * 2 > rows.length ? median(xs) : null;
}

function RawTooltip({ active, payload }: { active?: boolean; payload?: { payload: MonitoringRawValue }[] }) {
  if (!active || !payload?.length) return null;
  const r = payload[0].payload;
  return (
    <div className="card px-3 py-2 text-[0.8571rem] grid gap-0.5">
      <b>{fmtDate(r.statDate)}</b>
      <span>{t('monitoring.colSex')}: {sexIcon(r.sex)} {sexText(r.sex)}</span>
      <span>{t('monitoring.scatterAge')}: {r.age}</span>
      <span>{t('monitoring.scatterValue')}: {fmt(r.value, 3)}</span>
      <span>{t('monitoring.colRefRange')}: {refText(r.refLow, r.refHigh)}</span>
      <span>{t('monitoring.colNormStatus')}: {normText(r.normStatus)}</span>
    </div>
  );
}

function RawScatter({ rows, title }: { rows: MonitoringRawValue[]; title?: string }) {
  const [y, setY] = useState<YScale>(defaultYScale);
  const ref = useRef<HTMLDivElement>(null);
  // Равномерная выборка для больших срезов (детерминированная — без «прыжков» при перерисовке)
  const shown = useMemo(() => {
    if (rows.length <= SCATTER_MAX) return rows;
    const step = rows.length / SCATTER_MAX;
    return Array.from({ length: SCATTER_MAX }, (_, i) => rows[Math.floor(i * step)]);
  }, [rows]);
  const lo = useMemo(() => refMedian(rows, 'refLow'), [rows]);
  const hi = useMemo(() => refMedian(rows, 'refHigh'), [rows]);
  const range = useMemo(() => dataRangeOf([...rows.map((r) => r.value), lo, hi]), [rows, lo, hi]);
  useWheelZoom(ref, y, setY, range);
  usePan(ref, y, setY, range);
  return (
    <ChartPanel title={title}>
      <YScaleControls value={y} onChange={setY} dataRange={range} />
      <div ref={ref} style={{ height: 320 }}>
        <ResponsiveContainer>
          <ScatterChart margin={{ top: 18, right: 20, bottom: 10, left: 0 }}>
            <CartesianGrid strokeDasharray="3 3" />
            <XAxis dataKey="age" type="number" name={t('monitoring.scatterAge')} fontSize={11} domain={['dataMin', 'dataMax']} allowDecimals={false}
              label={{ value: t('monitoring.scatterAge'), position: 'insideBottomRight', offset: -4, fontSize: 11 }} />
            <YAxis dataKey="value" type="number" name={t('monitoring.scatterValue')} fontSize={11} domain={yDomain(y)} allowDataOverflow={!y.auto} />
            <Tooltip content={<RawTooltip />} cursor={{ strokeDasharray: '3 3' }} />
            {lo != null && <ReferenceLine y={lo} stroke={NORM_COLOR.low} strokeDasharray="6 4" ifOverflow="extendDomain"
              label={{ value: `${t('monitoring.scatterRefLow')} ${fmt(lo, 3)}`, position: 'insideBottomRight', fontSize: 10, fill: NORM_COLOR.low }} />}
            {hi != null && <ReferenceLine y={hi} stroke={NORM_COLOR.high} strokeDasharray="6 4" ifOverflow="extendDomain"
              label={{ value: `${t('monitoring.scatterRefHigh')} ${fmt(hi, 3)}`, position: 'insideTopRight', fontSize: 10, fill: NORM_COLOR.high }} />}
            <Scatter data={shown} isAnimationActive={false} shape="circle">
              {shown.map((r) => <Cell key={r.id} fill={NORM_COLOR[normKey(r.normStatus)]} fillOpacity={0.7} />)}
            </Scatter>
          </ScatterChart>
        </ResponsiveContainer>
      </div>
      {shown.length < rows.length && <span className="text-[0.8571rem] text-muted">{t('monitoring.scatterSampled', { n: shown.length, total: rows.length })}</span>}
    </ChartPanel>
  );
}

/** Точка графика «результаты по дням»: x — день (мс) со смещением внутри суток, чтобы точки одного дня не сливались. */
type DayRawPoint = MonitoringRawValue & { x: number };
const DAY_MS = 86_400_000;
/** Детерминированное смещение точки в пределах ±0,3 суток (по id — без «прыжков» при перерисовке). */
const jitter = (id: number) => ((((id * 2654435761) >>> 0) % 1000) / 1000 - 0.5) * 0.6 * DAY_MS;

/** Scatter «день × результат» одного пола в одной возрастной группе + линия суточной медианы. */
function RawDayScatter({ rows, title, from, to }: { rows: MonitoringRawValue[]; title: string; from: string; to: string }) {
  const [y, setY] = useState<YScale>(defaultYScale);
  const ref = useRef<HTMLDivElement>(null);
  const points = useMemo<DayRawPoint[]>(() => {
    const src = rows.length <= SCATTER_MAX ? rows
      : Array.from({ length: SCATTER_MAX }, (_, i) => rows[Math.floor(i * (rows.length / SCATTER_MAX))]);
    return src.map((r) => ({ ...r, x: dayMs(r.statDate) + jitter(r.id) }));
  }, [rows]);
  // Суточная медиана — по всем результатам дня (не по выборке)
  const medians = useMemo(() => {
    const byDay = new Map<string, number[]>();
    rows.forEach((r) => {
      const d = r.statDate.slice(0, 10);
      const arr = byDay.get(d);
      if (arr) arr.push(r.value); else byDay.set(d, [r.value]);
    });
    return [...byDay.entries()].sort(([a], [b]) => a.localeCompare(b))
      .map(([d, xs]) => ({ x: dayMs(d), date: d, median: median(xs), n: xs.length }));
  }, [rows]);
  const lo = useMemo(() => refMedian(rows, 'refLow'), [rows]);
  const hi = useMemo(() => refMedian(rows, 'refHigh'), [rows]);
  const range = useMemo(() => dataRangeOf([...rows.map((r) => r.value), lo, hi]), [rows, lo, hi]);
  useWheelZoom(ref, y, setY, range);
  usePan(ref, y, setY, range);
  const x0 = dayMs(from) - DAY_MS / 2, x1 = dayMs(to) + DAY_MS / 2;
  // Метки оси X: ~8 равных шагов по целым дням периода
  const ticks = useMemo(() => {
    const a = dayMs(from), b = dayMs(to);
    const step = Math.max(1, Math.ceil((b - a) / DAY_MS / 8)) * DAY_MS;
    const out: number[] = [];
    for (let v = a; v <= b + 1; v += step) out.push(dayMs(msDay(v)));
    return out;
  }, [from, to]);
  return (
    <ChartPanel title={title}>
      <YScaleControls value={y} onChange={setY} dataRange={range} />
      <div ref={ref} style={{ height: 300 }}>
        <ResponsiveContainer>
          <ScatterChart margin={{ top: 18, right: 20, bottom: 0, left: 0 }}>
            <CartesianGrid strokeDasharray="3 3" />
            {weekendAreasTime(dayMs(from), dayMs(to))}
            <XAxis dataKey="x" type="number" scale="time" domain={[x0, x1]} allowDataOverflow name={t('monitoring.colDate')} ticks={ticks}
              tickFormatter={(v: number) => fmtDate(msDay(v))} fontSize={11} minTickGap={24} />
            <YAxis dataKey="value" type="number" name={t('monitoring.scatterValue')} fontSize={11} domain={yDomain(y)} allowDataOverflow={!y.auto} />
            <Tooltip content={<DayRawTooltip />} cursor={{ strokeDasharray: '3 3' }} />
            {lo != null && <ReferenceLine y={lo} stroke={NORM_COLOR.low} strokeDasharray="6 4" ifOverflow="extendDomain"
              label={{ value: `${t('monitoring.scatterRefLow')} ${fmt(lo, 3)}`, position: 'insideBottomRight', fontSize: 10, fill: NORM_COLOR.low }} />}
            {hi != null && <ReferenceLine y={hi} stroke={NORM_COLOR.high} strokeDasharray="6 4" ifOverflow="extendDomain"
              label={{ value: `${t('monitoring.scatterRefHigh')} ${fmt(hi, 3)}`, position: 'insideTopRight', fontSize: 10, fill: NORM_COLOR.high }} />}
            <Scatter data={points} isAnimationActive={false} shape="circle">
              {points.map((r) => <Cell key={r.id} fill={NORM_COLOR[normKey(r.normStatus)]} fillOpacity={0.6} />)}
            </Scatter>
            <Scatter data={medians.map((m) => ({ ...m, value: m.median }))} name={t('monitoring.dayChartMedian')} isAnimationActive={false}
              fill={C.target} line={{ stroke: C.target, strokeWidth: 1.5 }} shape="diamond" />
          </ScatterChart>
        </ResponsiveContainer>
      </div>
      <span className="text-[0.8571rem] text-muted">
        {t('monitoring.dayChartCount', { n: rows.length, days: medians.length })}
        {points.length < rows.length && ` · ${t('monitoring.scatterSampled', { n: points.length, total: rows.length })}`}
      </span>
    </ChartPanel>
  );
}

/** Подсказка: для точки пациента — карточка результата, для точки медианы — день, медиана и N. */
function DayRawTooltip({ active, payload }: { active?: boolean; payload?: { payload: DayRawPoint | { date: string; median: number | null; n: number } }[] }) {
  if (!active || !payload?.length) return null;
  const p = payload[0].payload;
  if ('id' in p) return <RawTooltip active payload={[{ payload: p }]} />;
  return (
    <div className="card px-3 py-2 text-[0.8571rem] grid gap-0.5">
      <b>{fmtDate(p.date)}</b>
      <span>{t('monitoring.dayChartMedian')}: {fmt(p.median, 3)}</span>
      <span>{t('monitoring.tooltipN', { n: p.n })}</span>
    </div>
  );
}

/** Графики «результаты по дням»: по каждой возрастной группе — два графика (мужчины и женщины). */
function RawByAgeDays({ rows, from, to, ageNames, sexes }: {
  rows: MonitoringRawValue[]; from: string; to: string; ageNames: Map<number, string>; sexes: string[];
}) {
  const groups = useMemo(() => {
    const ids = [...new Set(rows.map((r) => r.ageRangeId ?? null))];
    // Порядок — как в справочнике возрастных групп; результаты без группы — в конце
    const order = [...ageNames.keys()];
    ids.sort((a, b) => (a == null ? 1 : b == null ? -1 : (order.indexOf(a) + 1 || 1e9) - (order.indexOf(b) + 1 || 1e9)));
    return ids.map((id) => ({
      id,
      name: id == null ? t('monitoring.dayChartNoAge') : ageNames.get(id) ?? `id ${id}`,
      sexes: sexes.map((sx) => ({ sex: sx, rows: rows.filter((r) => (r.ageRangeId ?? null) === id && r.sex === sx) })),
    }));
  }, [rows, ageNames, sexes]);
  return (
    <div className="grid gap-4">
      {groups.map((g) => (
        <div key={g.id ?? 'none'} className="grid gap-2 rounded-[9px] border border-line p-3">
          <h3 className="font-semibold m-0">{t('monitoring.dayChartAgeGroup', { name: g.name })}</h3>
          <div className={`grid gap-4 ${g.sexes.length > 1 ? 'xl:grid-cols-2' : ''}`}>
            {g.sexes.map((s) => (s.rows.length ? (
              <RawDayScatter key={s.sex} rows={s.rows} from={from} to={to} title={sexTitle(s.sex)} />
            ) : (
              <ChartPanel key={s.sex} title={sexTitle(s.sex)}>
                <div className="text-center text-muted py-6">{t('monitoring.dayChartEmpty')}</div>
              </ChartPanel>
            )))}
          </div>
        </div>
      ))}
    </div>
  );
}

/** Секция «Результаты пациентов»: scatter возраст × значение по полу, графики по дням для возрастных групп и таблица. */
function RawValuesBlock({ cfg, from, to, age, ageNames, equipmentId, eqLabel, enabled = true }: {
  cfg: MonitoringConfig; from: string; to: string; age: string; ageNames: Map<number, string>;
  /** Анализатор; undefined — результаты всех анализаторов. */
  equipmentId?: number; eqLabel: (id: number | null | undefined, name?: string) => string; enabled?: boolean;
}) {
  const raw = useQuery({
    enabled,
    queryKey: ['monitoring-raw', cfg.id, from, to, age, equipmentId ?? 'all'],
    queryFn: async () => (await api.get<MonitoringRawValue[]>('/monitoring/raw', {
      params: { configId: cfg.id, from, to, ageRangeId: age === 'all' ? undefined : age, equipmentId },
    })).data ?? [],
  });
  const rows = raw.data ?? [];
  const [range, setRange] = useState<DateRange>(NO_RANGE);
  const tableRows = useMemo(() => (range.from || range.to ? rows.filter((r) => inRange(r.statDate.slice(0, 10), range)) : rows), [rows, range]);
  const bySex = useMemo(() => ['M', 'F'].map((sx) => ({ sex: sx, rows: rows.filter((r) => r.sex === sx) })).filter((g) => g.rows.length > 0), [rows]);
  const cols: Column<MonitoringRawValue>[] = [
    { key: 'date', title: t('monitoring.colDate'), value: (r) => r.statDate.slice(0, 10), render: (r) => fmtDate(r.statDate) },
    { key: 'sex', title: t('monitoring.colSex'), value: (r) => sexText(r.sex), render: (r) => <span title={sexText(r.sex)} className="text-[1.1rem]">{sexIcon(r.sex)}</span> },
    { key: 'age', title: t('monitoring.colAge'), align: 'right', render: (r) => r.age },
    { key: 'eq', title: t('monitoring.equipment'), value: (r) => (r.equipmentId != null ? eqLabel(r.equipmentId, r.equipmentName) : t('monitoring.equipUnknown')), render: (r) => (r.equipmentId != null ? eqLabel(r.equipmentId, r.equipmentName) : <span className="text-muted">{t('monitoring.equipUnknown')}</span>) },
    { key: 'ar', title: t('monitoring.colAgeRange'), value: (r) => (r.ageRangeId != null ? ageNames.get(r.ageRangeId) ?? `id ${r.ageRangeId}` : ''), render: (r) => (r.ageRangeId != null ? ageNames.get(r.ageRangeId) ?? `id ${r.ageRangeId}` : '—') },
    { key: 'value', title: t('monitoring.colValue'), align: 'right', render: (r) => <b>{fmt(r.value, 3)}</b> },
    { key: 'ref', title: t('monitoring.colRefRange'), align: 'right', value: (r) => r.refLow, render: (r) => refText(r.refLow, r.refHigh) },
    { key: 'st', title: t('monitoring.colNormStatus'), value: (r) => normText(r.normStatus), render: (r) => <span className={normTag(r.normStatus)}>{normText(r.normStatus)}</span> },
  ];
  return (
    <div className="grid gap-3">
      <ErrorBox error={raw.error} />
      {!raw.isLoading && rows.length === 0 ? (
        <div className="text-center text-muted py-6">{t('monitoring.rawValuesEmpty')}</div>
      ) : (
        <>
          <div className="flex gap-4 flex-wrap text-[0.8571rem] text-muted">
            {(['normal', 'high', 'low', ''] as const).map((k) => (
              <span key={k || 'none'} className="flex items-center gap-1">
                <span className="inline-block w-3 h-3 rounded-full" style={{ background: NORM_COLOR[k] }} />
                {k ? normText(k) : t('monitoring.scatterLegendNoData')}
              </span>
            ))}
          </div>
          <div className={`grid gap-4 ${bySex.length > 1 ? 'xl:grid-cols-2' : ''}`}>
            {bySex.map((g) => (
              <RawScatter key={g.sex} rows={g.rows} title={t(g.sex === 'M' ? 'monitoring.chartScatterM' : 'monitoring.chartScatterF')} />
            ))}
          </div>
          <div className="flex items-center gap-2 mt-2">
            <h3 className="font-semibold m-0">{t('monitoring.dayChartsTitle')}</h3>
            <span title={t('monitoring.dayChartsHint')} className="text-muted cursor-help"><Info className="icon-sm" /></span>
          </div>
          <RawByAgeDays rows={rows} from={from} to={to} ageNames={ageNames} sexes={cfg.sex === 'both' ? ['M', 'F'] : [cfg.sex]} />
          {rows.length >= RAW_LIMIT && <span className="tag-low w-fit">{t('monitoring.rawTruncated', { n: RAW_LIMIT })}</span>}
          <DataTable tableId="monitoring.raw" columns={cols} rows={tableRows} rowKey={(r) => r.id} loading={raw.isLoading} pageSize={RAW_PAGE}
            empty={t('monitoring.rawValuesEmpty')} fill={false} maxHeight={520}
            toolbar={<TableDateFilter value={range} onChange={setRange} min={from} max={to} />} />
        </>
      )}
    </div>
  );
}
/** Предел строк, который отдаёт сервер (monitoring.MaxRawRows). */
const RAW_LIMIT = 50000;

// ---------------------------------------------------------------------------------------------

type SectionKey = 'alerts' | 'compare' | 'median' | 'range' | 'cusum' | 'n' | 'days';
const SECTIONS_DEFAULT: Record<SectionKey, boolean> = {
  alerts: false, compare: true, median: true, range: true, cusum: true, n: true, days: true,
};
/** Цвета линий анализаторов на графике сравнения. */
const EQ_COLORS = ['#1570ef', '#f79009', '#12b76a', '#d92d20', '#7847c7', '#0e9384', '#c11574', '#6172f3'];

/** Подсказка графика сравнения: по каждому анализатору — суточная медиана и N за этот день. */
function CompareTooltip({ active, payload, label, minN }: {
  active?: boolean; label?: number; minN: number;
  payload?: { dataKey?: unknown; name?: string; value?: number | null; color?: string; payload: Record<string, number | null> }[];
}) {
  if (!active || !payload?.length) return null;
  const row = payload[0].payload;
  return (
    <div className="card px-3 py-2 text-[0.8571rem] grid gap-0.5">
      <b>{fmtDate(msDay(Number(label)))}</b>
      <span className="text-muted">{t('monitoring.compareTooltipTitle')}</span>
      {payload.map((p) => {
        const n = row[`${String(p.dataKey)}__n`];
        return (
          <span key={String(p.dataKey)} style={{ color: p.color }}>
            {p.name}: <b>{fmt(p.value ?? null, 3)}</b>
            {n != null && <span className="text-muted"> · N = {n}{n < minN ? ` (< ${minN})` : ''}</span>}
          </span>
        );
      })}
    </div>
  );
}

/** Строка сравнения анализаторов (одна серия: пол × анализатор в выбранной возрастной группе). */
interface CompareRow {
  key: string; sex: string; eq: number | null; days: number; n: number; median: number | null; dev: number | null;
  ewma: number | null; shift: number | null; cusumPos: number; cusumNeg: number; baseline: MonitoringSeriesBaseline | null; open: number;
  pts: MonitoringDailyStat[];
}
/** Вкладки страницы конфигурации; активная хранится в URL (?tab=), вместе с ?id= конфигурации. */
type TabKey = 'control' | 'events' | 'raw';
const TAB_KEYS: TabKey[] = ['control', 'events', 'raw'];

/** Строка таблицы по дням (для «оба пола» — отдельная строка на каждый пол). */
interface DayRow extends Point { sex: string }

function ConfigView({ cfg, onBack, onEdit }: { cfg: MonitoringConfig; onBack: () => void; onEdit: () => void }) {
  const isAdmin = useIsAdmin();
  const uid = useAuth((s) => s.user?.id);
  const qc = useQueryClient();
  const ranges = useAgeRanges();
  const equipment = useLisEquipment(true);
  const groups = useMonitoringGroups();
  const [params, setParams] = useSearchParams();
  const tabParam = params.get('tab') as TabKey | null;
  const tab: TabKey = tabParam && TAB_KEYS.includes(tabParam) ? tabParam : 'control';
  const setTab = (k: TabKey) => setParams((prev) => {
    const next = new URLSearchParams(prev);
    if (k === 'control') next.delete('tab'); else next.set('tab', k);
    return next;
  }, { replace: true });

  // Тревоги: уровни и видимость информационных (персональная настройка пользователя)
  const [showInfo, setShowInfo] = useUiPref<boolean>('monitoring.showInfoAlerts', false);
  const [level, setLevel] = useState<'all' | AlertSeverity>('all');
  const [visibleAlerts, setVisibleAlerts] = useState<MonitoringAlert[]>([]);

  // Фильтр: черновик и применённые значения
  const [age, setAge] = useState('all');
  const [from, setFrom] = useState(daysAgo(60));
  const [to, setTo] = useState(daysAgo(0));
  const [applied, setApplied] = useState({ age: 'all', from: daysAgo(60), to: daysAgo(0) });
  const pending = age !== applied.age || from !== applied.from || to !== applied.to;
  const [filtersCollapsed, setFiltersCollapsed] = useUiPref<boolean>('monitoring.filtersCollapsed', false);

  // Пол в запрос не передаём: для «оба пола» сервер хранит отдельные ряды M и F, делим на клиенте
  const stats = useQuery({
    queryKey: ['monitoring-stats', cfg.id, applied],
    queryFn: async () => (await api.get<MonitoringDailyStat[]>('/monitoring/stats', {
      params: { configId: cfg.id, from: applied.from, to: applied.to, ageRangeId: applied.age },
    })).data,
  });
  const alerts = useQuery({
    queryKey: ['monitoring-alerts', cfg.id, applied.from, applied.to],
    queryFn: async () => (await api.get<MonitoringAlert[]>('/monitoring/alerts', { params: { configId: cfg.id, from: applied.from, to: applied.to } })).data,
  });
  const openAlerts = useQuery({
    queryKey: ['monitoring-alerts', cfg.id, 'open'],
    queryFn: async () => (await api.get<MonitoringAlert[]>('/monitoring/alerts', { params: { configId: cfg.id, ack: false } })).data,
  });
  const events = useQuery({
    queryKey: ['monitoring-events', cfg.id],
    queryFn: async () => (await api.get<MonitoringEvent[]>('/monitoring/events', { params: { configId: cfg.id } })).data,
  });

  const seriesQ = useQuery({
    queryKey: ['monitoring-series', cfg.id],
    queryFn: async () => (await api.get<MonitoringSeries[]>(`/monitoring/configs/${cfg.id}/series`)).data ?? [],
  });

  // Анализаторы: каждый ведётся отдельной серией со своей базовой линией и тревогами.
  // Сводный ряд (equipmentId = null) — справочный, если в данных есть приборы.
  const eqLabel = (id: number | null | undefined, name?: string) => (id == null ? t('monitoring.equipCombined')
    : equipment.data?.find((e) => e.id === id)?.name || name || `id ${id}`);
  const devices = useMemo(() => {
    const m = new Map<number, string>();
    if (cfg.equipmentId) m.set(cfg.equipmentId, '');
    (seriesQ.data ?? []).forEach((s) => { if (s.equipmentId != null && (!m.has(s.equipmentId) || !m.get(s.equipmentId))) m.set(s.equipmentId, s.equipmentName); });
    return [...m].map(([id, name]) => ({ id, name }));
  }, [seriesQ.data, cfg.equipmentId]);
  const hasCombined = !cfg.equipmentId && (seriesQ.data ?? []).some((s) => s.equipmentId == null);
  const [eqSel, setEqSel] = useState<number | null>(null); // null — не выбран: первый анализатор; 0 — сводный ряд
  const selValid = eqSel != null && (eqSel === 0 ? hasCombined || devices.length === 0 : devices.some((d) => d.id === eqSel));
  const eqEff = cfg.equipmentId ?? (selValid ? eqSel! : devices[0]?.id ?? 0);
  const eqKey: number | null = eqEff === 0 ? null : eqEff;
  const showEqSelect = !cfg.equipmentId && (devices.length > 1 || (devices.length === 1 && hasCombined));
  const combinedRef = eqKey == null && devices.length > 0;

  const ageId = applied.age === 'all' ? null : Number(applied.age);
  const sameGroup = (a: MonitoringAlert) => (a.ageRangeId ?? null) === ageId && (a.equipmentId ?? null) === eqKey;
  const periodAlerts = useMemo(() => (alerts.data ?? []).filter(sameGroup), [alerts.data, ageId, eqKey]); // eslint-disable-line react-hooks/exhaustive-deps
  // Таблица тревог: информационные скрыты по умолчанию, затем фильтр уровня; порядок — с сервера (уровень, дата)
  const shownAlerts = useMemo(() => periodAlerts.filter((a) => {
    const sv = sevOf(a);
    return (showInfo || sv !== 'info') && (level === 'all' || sv === level);
  }), [periodAlerts, showInfo, level]);
  // Открытые тревоги без информационных: только они попадают в баннер и KPI
  const openReal = useMemo(() => (openAlerts.data ?? []).filter((a) => sevOf(a) !== 'info'), [openAlerts.data]);
  const openCritical = openReal.filter((a) => sevOf(a) === 'critical').length;
  const periodEvents = useMemo(
    () => (events.data ?? []).filter((e) => e.eventDate.slice(0, 10) >= applied.from && e.eventDate.slice(0, 10) <= applied.to
      && (e.equipmentId == null || eqKey == null || e.equipmentId === eqKey)),
    [events.data, applied, eqKey],
  );

  // Серии по полу: для «оба пола» — M и F (плюс старые сводные ряды 'both', если они остались в базе)
  const series: Series[] = useMemo(() => {
    const rows = (stats.data ?? []).filter((s) => (s.ageRangeId ?? null) === ageId && (s.equipmentId ?? null) === eqKey);
    const sexes = cfg.sex === 'both' ? ['M', 'F', 'both'].filter((sx) => sx !== 'both' || rows.some((r) => r.sex === 'both')) : [cfg.sex];
    const many = sexes.length > 1;
    return sexes.map((sx) => {
      const byDay = new Map<string, MonitoringAlert[]>();
      periodAlerts.filter((a) => (a.sex ?? cfg.sex) === sx).forEach((a) => {
        const d = a.statDate.slice(0, 10);
        byDay.set(d, [...(byDay.get(d) ?? []), a]);
      });
      const points = rows.filter((s) => s.sex === sx).map((s) => {
        const d = s.statDate.slice(0, 10);
        return {
          x: dayMs(d), date: d, n: s.n, low: s.n < cfg.minN, median: s.median, ewma: s.ewma, trimmedMean: s.trimmedMean,
          p10: s.p10, p25: s.p25, p75: s.p75, p90: s.p90, cusumPos: s.cusumPos, cusumNeg: s.cusumNeg, alerts: byDay.get(d) ?? [],
        };
      }).sort((a, b) => a.x - b.x);
      const baseline = (seriesQ.data ?? []).find((x) => x.sex === sx && (x.ageRangeId ?? null) === ageId && (x.equipmentId ?? null) === eqKey)?.baseline ?? null;
      return { sex: sx, title: many ? sexTitle(sx) : undefined, points, baseline };
    }).filter((s) => !many || s.points.length > 0 || s.sex !== 'both');
  }, [stats.data, seriesQ.data, periodAlerts, ageId, eqKey, cfg.minN, cfg.sex]);
  const allPoints = useMemo<DayRow[]>(() => series.flatMap((s) => s.points.map((p) => ({ ...p, sex: s.sex }))), [series]);
  const multiSex = series.length > 1;
  // Полы для произвольных границ графиков (мин–макс)
  const limitSexes = cfg.sex === 'both' ? ['M', 'F'] : [cfg.sex];

  // Базовая линия — своя у каждой серии (пол × возраст × анализатор)
  const hasBaseline = series.length > 0 && series.every((s) => s.baseline != null && s.baseline.sigma > 0);
  const blText = (f: (b: MonitoringSeriesBaseline) => number) => (series.some((s) => s.baseline)
    ? series.map((s) => `${multiSex ? `${sexIcon(s.sex)} ` : ''}${s.baseline ? fmt(f(s.baseline), 3) : '—'}`).join(' · ') : '—');
  const okDays = Math.max(0, ...series.map((s) => s.points.filter((p) => !p.low && p.median != null).length));

  const invalidateAlerts = () => qc.invalidateQueries({ queryKey: ['monitoring-alerts', cfg.id] });
  const ack = useMutation({
    mutationFn: async (id: number) => { await api.post(`/monitoring/alerts/${id}/ack`); },
    onSuccess: invalidateAlerts,
  });
  // Подтверждение списком: баннер — все открытые критические и предупреждения; секция — только видимые в таблице
  const ackMany = useMutation({
    mutationFn: async (list: MonitoringAlert[]) => { for (const a of list) await api.post(`/monitoring/alerts/${a.id}/ack`); },
    onSettled: invalidateAlerts,
  });
  const visibleOpen = visibleAlerts.filter((a) => !a.acknowledged);

  // События: добавление и удаление
  const [evDate, setEvDate] = useState(daysAgo(0));
  const [evType, setEvType] = useState('calibration');
  const [evLot, setEvLot] = useState('');
  const [evDesc, setEvDesc] = useState('');
  const [evForm, setEvForm] = useState(false);
  const [evEq, setEvEq] = useState<number | null>(null);
  const addEvent = useMutation({
    mutationFn: async () => (await api.post<MonitoringEvent>('/monitoring/events', {
      configId: cfg.id, testCode: cfg.testCode, equipmentId: cfg.equipmentId ?? evEq, eventDate: evDate, eventType: evType,
      lot: evLot.trim(), description: evDesc.trim(),
    })).data,
    onSuccess: () => { setEvLot(''); setEvDesc(''); setEvForm(false); qc.invalidateQueries({ queryKey: ['monitoring-events', cfg.id] }); },
  });
  const delEvent = useMutation({
    mutationFn: async (id: number) => { await api.delete(`/monitoring/events/${id}`); },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['monitoring-events', cfg.id] }),
  });

  // Таблица по дням: по умолчанию новые сверху; сортировка, фильтры и страницы — в DataTable
  const [dayRange, setDayRange] = useState<DateRange>(NO_RANGE);
  const tableRows = useMemo(() => allPoints.filter((p) => inRange(p.date, dayRange))
    .sort((p, q) => q.x - p.x || p.sex.localeCompare(q.sex)), [allPoints, dayRange]);
  const [open, setOpen] = useState(SECTIONS_DEFAULT);
  const [blModal, setBlModal] = useState(false);
  const openBl = isAdmin ? () => setBlModal(true) : undefined;
  const toggle = (k: SectionKey) => setOpen((o) => ({ ...o, [k]: !o[k] }));

  const eqName = cfg.equipmentId ? eqLabel(cfg.equipmentId) : t('monitoring.allEquipment');

  // Сравнение анализаторов в выбранной возрастной группе: медиана периода, отклонение от общей медианы,
  // последние EWMA/CUSUM и сдвиг EWMA от собственной базовой линии (в σ)
  const compare = useMemo(() => {
    const rows = (stats.data ?? []).filter((s) => (s.ageRangeId ?? null) === ageId);
    const sexes = cfg.sex === 'both' ? ['M', 'F'] : [cfg.sex];
    const keys: (number | null)[] = [...devices.map((d) => d.id), ...(hasCombined ? [null] : [])];
    return sexes.map((sx) => {
      const own = rows.filter((r) => r.sex === sx);
      const items: CompareRow[] = keys.map((k) => {
        const pts = own.filter((r) => (r.equipmentId ?? null) === k).sort((a, b) => a.statDate.localeCompare(b.statDate));
        const good = pts.filter((p) => p.n >= cfg.minN && p.median != null);
        const last = [...pts].reverse().find((p) => p.ewma != null) ?? pts[pts.length - 1];
        const bl = (seriesQ.data ?? []).find((x) => x.sex === sx && (x.ageRangeId ?? null) === ageId && (x.equipmentId ?? null) === k)?.baseline ?? null;
        const ewma = last?.ewma ?? null;
        return {
          key: `${sx}-${k ?? 'all'}`, sex: sx, eq: k, days: good.length, n: pts.reduce((a, p) => a + p.n, 0), median: median(good.map((p) => p.median!)), dev: null,
          ewma, shift: ewma != null && bl && bl.sigma > 0 ? (ewma - bl.target) / bl.sigma : null, cusumPos: last?.cusumPos ?? 0, cusumNeg: last?.cusumNeg ?? 0,
          baseline: bl, open: openReal.filter((a) => (a.sex ?? sx) === sx && (a.equipmentId ?? null) === k && (a.ageRangeId ?? null) === ageId).length, pts,
        };
      }).filter((x) => x.pts.length > 0);
      const ref = items.find((x) => x.eq == null)?.median ?? median(items.filter((x) => x.eq != null && x.median != null).map((x) => x.median!));
      items.forEach((x) => { x.dev = ref != null && Math.abs(ref) > 1e-12 && x.median != null && x.eq != null ? ((x.median - ref) / ref) * 100 : null; });
      const byDay = new Map<number, Record<string, number | null>>();
      items.forEach((x) => x.pts.forEach((p) => {
        const d = dayMs(p.statDate.slice(0, 10));
        const o = byDay.get(d) ?? { x: d };
        o[x.key] = p.n >= cfg.minN ? p.median : null;
        o[`${x.key}__n`] = p.n;
        byDay.set(d, o);
      }));
      return { sex: sx, items, ref, chart: [...byDay.values()].sort((a, b) => (a.x as number) - (b.x as number)) };
    }).filter((g) => g.items.length > 0);
  }, [stats.data, seriesQ.data, openReal, devices, hasCombined, ageId, cfg.sex, cfg.minN]);
  // Строки сгруппированы по анализатору (сводный ряд — последним), внутри — по полу
  const compareRows = useMemo(() => {
    const order = (eq: number | null) => (eq == null ? Number.MAX_SAFE_INTEGER : devices.findIndex((d) => d.id === eq));
    return compare.flatMap((g) => g.items).sort((a, b) => order(a.eq) - order(b.eq) || b.sex.localeCompare(a.sex));
  }, [compare, devices]);
  const showCompare = devices.length > 1;
  const compareMultiSex = compare.length > 1;
  const compareCols: Column<CompareRow>[] = [
    {
      key: 'eq', title: t('monitoring.equipment'), value: (r) => eqLabel(r.eq), filterType: 'text',
      render: (r) => (
        <span className={`inline-flex items-center gap-2 ${r.eq === eqKey ? 'font-semibold' : ''}`}>
          {eqLabel(r.eq)}{r.eq == null && devices.length > 0 && <span className="tag-muted">{t('monitoring.equipReferenceTag')}</span>}
        </span>
      ),
    },
    ...(compareMultiSex ? [{ key: 'sex', title: t('monitoring.colSex'), value: (r: CompareRow) => sexText(r.sex), render: (r: CompareRow) => <span title={sexText(r.sex)}>{sexIcon(r.sex)}</span> }] : []),
    { key: 'days', title: hintTitle(t('monitoring.colDays'), t('monitoring.compareHint_days')), label: t('monitoring.colDays'), align: 'right', render: (r) => r.days },
    { key: 'n', title: t('monitoring.colN'), align: 'right', render: (r) => r.n },
    { key: 'median', title: hintTitle(t('monitoring.colPeriodMedian'), t('monitoring.compareHint_median')), label: t('monitoring.colPeriodMedian'), align: 'right', render: (r) => fmt(r.median, 3) },
    {
      key: 'dev', title: hintTitle(t('monitoring.colDevPct'), t('monitoring.compareHint_dev')), label: t('monitoring.colDevPct'), align: 'right',
      render: (r) => (r.dev == null ? '—' : <span className={Math.abs(r.dev) >= 5 ? 'text-danger font-semibold' : ''}>{r.dev > 0 ? '+' : ''}{fmt(r.dev, 1)}%</span>),
    },
    { key: 'ewma', title: t('monitoring.colEwma'), align: 'right', render: (r) => fmt(r.ewma, 3) },
    {
      key: 'shift', title: hintTitle(t('monitoring.colShiftSigma'), t('monitoring.compareHint_shift')), label: t('monitoring.colShiftSigma'), align: 'right',
      render: (r) => (r.shift == null ? '—' : <span className={Math.abs(r.shift) >= 2 ? 'text-danger font-semibold' : ''}>{r.shift > 0 ? '+' : ''}{fmt(r.shift, 2)}</span>),
    },
    { key: 'cp', title: t('monitoring.colCusumPos'), value: (r) => r.cusumPos, align: 'right', render: (r) => <span className={r.cusumPos > cfg.cusumH ? 'text-danger font-semibold' : ''}>{fmt(r.cusumPos, 2)}</span> },
    { key: 'cn', title: t('monitoring.colCusumNeg'), value: (r) => r.cusumNeg, align: 'right', render: (r) => <span className={r.cusumNeg > cfg.cusumH ? 'text-danger font-semibold' : ''}>{fmt(r.cusumNeg, 2)}</span> },
    {
      key: 'bl', title: t('monitoring.baselineSection'), value: (r) => r.baseline?.target ?? null, align: 'right',
      render: (r) => (r.baseline ? `μ₀ ${fmt(r.baseline.target, 3)} · σ ${fmt(r.baseline.sigma, 3)}` : <span className="tag-muted">{t('monitoring.baselineNotSet')}</span>),
    },
    { key: 'open', title: t('monitoring.colOpenAlerts'), align: 'right', render: (r) => (r.open > 0 ? <span className="tag-high">{r.open}</span> : '0') },
  ];
  const cfgRanges = (ranges.data ?? []).filter((r) => cfg.ageRangeIds?.includes(r.id));
  const filterRanges = cfgRanges.length ? cfgRanges : (ranges.data ?? []).filter((r) => r.isActive);
  const ageNames = cfgRanges.length ? cfgRanges.map((r) => r.name).join(', ') : t('monitoring.ageRangesAll');
  const ageNameMap = useMemo(() => new Map((ranges.data ?? []).map((r) => [r.id, r.name])), [ranges.data]);
  const groupName = cfg.groupId ? groups.data?.find((g) => g.id === cfg.groupId)?.name : undefined;

  const dayCols: Column<DayRow>[] = [
    { key: 'date', align: 'left', title: t('monitoring.colDate'), render: (p) => fmtDate(p.date) },
    ...(multiSex ? [{ key: 'sex', title: t('monitoring.colSex'), value: (p: DayRow) => sexText(p.sex), render: (p: DayRow) => <span title={sexText(p.sex)}>{sexIcon(p.sex)}</span> }] : []),
    { key: 'n', title: hintTitle(t('monitoring.colN'), t('monitoring.colHint_n')), label: t('monitoring.colN'), align: 'right', render: (p) => <span className={p.low ? 'text-muted' : ''} title={p.low ? t('monitoring.tooltipMinN') : undefined}>{p.n}</span> },
    { key: 'median', title: hintTitle(t('monitoring.colMedian'), t('monitoring.colHint_median')), label: t('monitoring.colMedian'), align: 'right', render: (p) => fmt(p.median, 3) },
    { key: 'tm', title: hintTitle(t('monitoring.colTrimmed'), t('monitoring.colHint_trimmed')), label: t('monitoring.colTrimmed'), value: (p) => p.trimmedMean, align: 'right', render: (p) => fmt(p.trimmedMean, 3) },
    { key: 'ewma', title: hintTitle(t('monitoring.colEwma'), t('monitoring.colHint_ewma')), label: t('monitoring.colEwma'), align: 'right', render: (p) => fmt(p.ewma, 3) },
    { key: 'cp', title: hintTitle(t('monitoring.colCusumPos'), `${t('monitoring.colHint_cusumPos')} h = ${fmt(cfg.cusumH, 2)}`), label: t('monitoring.colCusumPos'), value: (p) => p.cusumPos, align: 'right', render: (p) => <span className={p.cusumPos > cfg.cusumH ? 'text-danger font-semibold' : ''}>{fmt(p.cusumPos, 2)}</span> },
    { key: 'cn', title: hintTitle(t('monitoring.colCusumNeg'), `${t('monitoring.colHint_cusumNeg')} h = ${fmt(cfg.cusumH, 2)}`), label: t('monitoring.colCusumNeg'), value: (p) => p.cusumNeg, align: 'right', render: (p) => <span className={p.cusumNeg > cfg.cusumH ? 'text-danger font-semibold' : ''}>{fmt(p.cusumNeg, 2)}</span> },
    {
      key: 'alerts', title: t('monitoring.colAlerts'), value: (p) => p.alerts.map((a) => alertText(a.alertType)).join(', '), filterType: 'text',
      render: (p) => <div className="flex gap-1 flex-wrap">{p.alerts.map((a) => <span key={a.id} className={sevTag(sevOf(a))}>{alertText(a.alertType)}</span>)}</div>,
    },
  ];
  // Ссылка в раздел «Контроль качества»: тест конфигурации, прибор, неделя до даты
  const qcLink = (eq: number | null | undefined, day: string) => {
    const d = day.slice(0, 10);
    const from = new Date(`${d}T00:00:00`); from.setDate(from.getDate() - 7);
    const q = new URLSearchParams({ test: cfg.testCode, from: isoDate(from), to: d });
    if (eq != null) q.set('eq', String(eq));
    return `/qc?${q}`;
  };
  const alertCols: Column<MonitoringAlert>[] = [
    { key: 'date', title: t('monitoring.colDate'), value: (a) => a.statDate.slice(0, 10), render: (a) => fmtDate(a.statDate) },
    { key: 'severity', title: t('monitoring.colSeverity'), value: (a) => sevText(sevOf(a)), sortable: false, render: (a) => <span className={sevTag(sevOf(a))}>{sevText(sevOf(a))}</span> },
    ...(multiSex ? [{ key: 'sex', title: t('monitoring.colSex'), value: (a: MonitoringAlert) => (a.sex ? sexText(a.sex) : ''), render: (a: MonitoringAlert) => (a.sex ? <span title={sexText(a.sex)}>{sexIcon(a.sex)}</span> : '—') }] : []),
    { key: 'type', title: t('monitoring.colType'), value: (a) => alertText(a.alertType), render: (a) => <span className={alertTag(a.alertType)}>{alertText(a.alertType)}</span> },
    {
      key: 'qc', title: hintTitle(t('monitoring.colQc'), t('monitoring.colHint_qc')), label: t('monitoring.colQc'),
      value: (a) => (a.qcStatus ? `${t(`qc.status_${a.qcStatus}`)} ${(a.qcRules ?? []).join(', ')}` : ''),
      render: (a) => (a.qcStatus ? (
        <div className="whitespace-normal">
          <Link to={qcLink(a.equipmentId, a.statDate)} className={qcTag(a.qcStatus)} title={t('monitoring.qcOpen')}>
            {t(`qc.status_${a.qcStatus}`)}{a.qcRules?.length ? `: ${a.qcRules.join(', ')}` : ''}
          </Link>
          {a.severityBase && <div className="text-muted text-[0.8571rem]">{t('monitoring.qcEscalated', { base: sevText(a.severityBase as AlertSeverity) })}</div>}
        </div>
      ) : <span className="text-muted">—</span>),
    },
    { key: 'value', title: t('monitoring.colValue'), align: 'right', render: (a) => fmt(a.value, 3) },
    { key: 'thr', title: t('monitoring.colThreshold'), align: 'right', value: (a) => a.threshold, render: (a) => fmt(a.threshold, 3) },
    { key: 'status', title: t('monitoring.colStatus'), value: (a) => (a.acknowledged ? t('monitoring.alertAcked') : t('monitoring.statusActive')), render: (a) => (a.acknowledged ? <span className="tag-ok">{t('monitoring.alertAcked')}</span> : <span className="tag-high">{t('monitoring.statusActive')}</span>) },
    {
      key: 'act', title: '', align: 'right', hideable: false, sortable: false,
      render: (a) => (isAdmin && !a.acknowledged ? (
        <button className="btn-secondary btn-sm" disabled={ack.isPending} onClick={() => ack.mutate(a.id)}><Check className="icon-sm" />{t('monitoring.alertAck')}</button>
      ) : null),
    },
  ];
  const eventCols: Column<MonitoringEvent>[] = [
    { key: 'date', title: t('monitoring.colDate'), value: (e) => e.eventDate.slice(0, 10), render: (e) => fmtDate(e.eventDate) },
    { key: 'type', title: t('monitoring.colType'), value: (e) => eventText(e.eventType), render: (e) => <span className={e.eventType === 'qc_violation' ? 'tag-high' : 'tag-info'}>{eventText(e.eventType)}</span> },
    { key: 'eq', title: t('monitoring.equipment'), value: (e) => (e.equipmentId != null ? eqLabel(e.equipmentId) : t('monitoring.eventNoEquipment')), render: (e) => (e.equipmentId != null ? eqLabel(e.equipmentId) : <span className="text-muted">{t('monitoring.eventNoEquipment')}</span>) },
    { key: 'lot', title: t('monitoring.colLot'), value: (e) => e.lot || '', render: (e) => e.lot || '—' },
    {
      key: 'desc', title: t('monitoring.eventDescription'), value: (e) => (isQcEvent(e) ? qcEventText(e) : e.description || ''), filterType: 'text',
      render: (e) => (isQcEvent(e)
        ? <Link to={qcLink(e.equipmentId, e.eventDate)} className="whitespace-normal inline-block min-w-[240px] text-primary-strong hover:underline" title={t('monitoring.qcOpen')}>{qcEventText(e)}</Link>
        : <span className="whitespace-normal">{e.description || '—'}</span>),
    },
    { key: 'src', title: t('monitoring.colSource'), value: (e) => t(`monitoring.source_${e.source ?? 'manual'}`), render: (e) => t(`monitoring.source_${e.source ?? 'manual'}`) },
    {
      key: 'act', title: '', align: 'right', hideable: false, sortable: false,
      render: (e) => (!isQcEvent(e) && (isAdmin || (uid != null && e.createdBy === uid)) ? (
        <button className="btn-icon" title={t('monitoring.deleteEvent')} disabled={delEvent.isPending}
          onClick={() => { if (confirm(t('monitoring.confirmDeleteEvent'))) delEvent.mutate(e.id); }}><Trash2 className="icon-sm" /></button>
      ) : null),
    },
  ];

  const openN = openReal.length;
  const loading = stats.isLoading;
  const noStats = !loading && allPoints.length === 0;
  const seriesGrid = multiSex ? 'grid gap-4 xl:grid-cols-2' : 'grid gap-4';
  const perSeries = (render: (s: Series) => React.ReactNode, hint?: string) => (
    noStats ? <div className="text-center text-muted py-6">{t('monitoring.noStats')}</div> : (
      <div className={seriesGrid}>
        {/* Ключ с анализатором: при переключении графики пересоздаются (сбрасывается ручной масштаб/сдвиг оси) */}
        {series.map((s) => (
          <ChartPanel key={`${s.sex}-${eqEff}`} hint={hint}
            title={showEqSelect ? [s.title, eqLabel(eqKey)].filter(Boolean).join(' · ') : s.title}>{render(s)}</ChartPanel>
        ))}
        <span className={`flex items-center gap-1 text-[0.8571rem] text-muted ${multiSex ? 'xl:col-span-2' : ''}`}>
          <span className="inline-block w-3 h-3 rounded-sm" style={{ background: '#98a2b3', opacity: 0.35 }} />{t('monitoring.weekendLegend')}
        </span>
      </div>
    )
  );

  const mainContent = (
    <>
      {tab === 'control' && <>
        {openN > 0 && (
          <div className="flex items-center gap-3 flex-wrap rounded-[9px] px-4 py-3 bg-danger-soft text-danger">
            <AlertTriangle className="icon-sm" />
            <b>{t('monitoring.alertsActive', { n: openN })}</b>
            {openCritical > 0 && <span className="tag-high">{sevText('critical')}: {openCritical}</span>}
            <button className="btn-secondary btn-sm" onClick={() => setOpen((o) => ({ ...o, alerts: true }))}>{t('monitoring.show')}</button>
            {isAdmin && (
              <button className="btn-secondary btn-sm" title={t('monitoring.alertAckAllHint')} disabled={ackMany.isPending} onClick={() => ackMany.mutate(openReal)}>
                <CheckCheck className="icon-sm" />{t('monitoring.alertAckAll')}
              </button>
            )}
          </div>
        )}

        <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
          <Kpi label={t('monitoring.baselineTarget')} value={blText((b) => b.target)} help={t('monitoring.tooltipBaseline')} />
          <Kpi label={t('monitoring.baselineSigma')} value={blText((b) => b.sigma)} />
          <Kpi label={t('monitoring.minN')} value={cfg.minN} help={t('monitoring.tooltipMinN')} />
          <Kpi label={t('monitoring.alertsTitle')} value={openN} tone={openN > 0 ? 'bad' : 'ok'} help={t('monitoring.alertAckAllHint')} />
        </div>
        {(showEqSelect || cfg.equipmentId) && (
          <div className={`panel flex items-center gap-3 flex-wrap ${combinedRef ? '' : 'py-2'}`}>
            <span className={combinedRef ? 'tag-low' : 'tag-info'}>{t('monitoring.equipment')}: {eqLabel(eqKey)}</span>
            <span className="sub">{t(combinedRef ? 'monitoring.equipCombinedNote' : 'monitoring.equipSeriesNote')}</span>
          </div>
        )}
        {!hasBaseline && (
          <div className="panel flex items-center gap-3 flex-wrap">
            <span className="tag-low">{t('monitoring.baselineNotSet')}</span>
            <span className="sub flex-1 min-w-[200px]">{okDays >= BASELINE_MIN_DAYS ? t('monitoring.baselineNeedRecalc')
              : t('monitoring.collectingStatus', { n: okDays, min: BASELINE_MIN_DAYS })}</span>
            {openBl && <button type="button" className="btn-secondary btn-sm" onClick={openBl}><Calculator className="icon-sm" />{t('monitoring.baselineCreate')}</button>}
          </div>
        )}

        {/* 1. Тревоги */}
        <Section title={t('monitoring.sectionAlerts')} count={shownAlerts.length} open={open.alerts} onToggle={() => toggle('alerts')}
          actions={isAdmin && visibleOpen.length > 0 ? (
            <button className="btn-secondary btn-sm" title={t('monitoring.alertAckVisibleHint')} disabled={ackMany.isPending} onClick={() => ackMany.mutate(visibleOpen)}>
              <CheckCheck className="icon-sm" />{t('monitoring.alertAckVisible', { n: visibleOpen.length })}
            </button>
          ) : undefined}>
          <HelpBlock title={t('monitoring.alertsHelpTitle')} items={[
            { label: t('monitoring.colSeverity'), text: t('monitoring.alertHelp_levels') },
            ...ALERT_TYPES.map((k) => ({ label: alertText(k), text: t(`monitoring.alertHelp_${k}`) })),
            { label: t('monitoring.alertHelpActionsLabel'), text: t('monitoring.alertHelp_actions') },
          ]} />
          <DataTable tableId="monitoring.alerts" columns={alertCols} rows={shownAlerts} rowKey={(a) => a.id} loading={alerts.isLoading}
            empty={t('monitoring.noAlerts')} fill={false} maxHeight={360} onVisibleRowsChange={setVisibleAlerts}
            toolbar={<>
              <select className="input w-auto h-[32px]" value={level} aria-label={t('monitoring.levelFilter')} title={t('monitoring.levelFilter')}
                onChange={(e) => setLevel(e.target.value as 'all' | AlertSeverity)}>
                <option value="all">{t('monitoring.levelAll')}</option>
                {SEVERITIES.filter((sv) => showInfo || sv !== 'info').map((sv) => <option key={sv} value={sv}>{sevText(sv)}</option>)}
              </select>
              <label className="check-control text-[0.9286rem]">
                <input type="checkbox" checked={showInfo} onChange={(e) => { setShowInfo(e.target.checked); if (!e.target.checked && level === 'info') setLevel('all'); }} />
                {t('monitoring.showInfoAlerts')}
              </label>
            </>} />
        </Section>

        {/* 1a. Сравнение анализаторов */}
        {showCompare && (
          <Section title={t('monitoring.sectionCompare')} count={compareRows.filter((r) => r.eq != null).length} open={open.compare} onToggle={() => toggle('compare')}
            hint={t('monitoring.compareHint')}>
            <HelpBlock title={t('monitoring.compareHelpTitle')} items={(['why', 'dev', 'shift', 'combined', 'react'] as const).map((k) => ({
              label: t(`monitoring.compareHelpLabel_${k}`), text: t(`monitoring.compareHelp_${k}`),
            }))} />
            {compare.length > 0 && <ChartLimitsEditor cfg={cfg} kind="compare" sexes={limitSexes} canEdit={isAdmin} />}
            {compare.length === 0 ? <div className="text-center text-muted py-6">{t('monitoring.noStats')}</div> : (
              <div className={compareMultiSex ? 'grid gap-4 xl:grid-cols-2' : 'grid gap-4'}>
                {compare.map((g) => (
                  <ChartPanel key={g.sex} title={`${compareMultiSex ? `${sexTitle(g.sex)} · ` : ''}${t('monitoring.compareChartTitle')}`} hint={t('monitoring.compareChartHint')}>
                    <span className="text-[0.8571rem] text-muted">{t('monitoring.compareChartCaption', { minN: cfg.minN })}</span>
                    <div style={{ height: 300 }}>
                      <ResponsiveContainer>
                        <LineChart data={g.chart} margin={{ top: 10, right: 20, bottom: 0, left: 0 }}>
                          <CartesianGrid strokeDasharray="3 3" />
                          {weekendAreasTime(g.chart[0]?.x as number | undefined, g.chart[g.chart.length - 1]?.x as number | undefined)}
                          <XAxis {...xAxisProps} />
                          <YAxis fontSize={11} domain={['auto', 'auto']} tickFormatter={(v: number) => fmt(v, 2)}
                            label={{ value: t('monitoring.compareAxisMedian'), angle: -90, position: 'insideLeft', fontSize: 11, dy: 50 }} />
                          <Tooltip content={<CompareTooltip minN={cfg.minN} />} />
                          <Legend />
                          {limitLines(limitOf(cfg, 'compare', g.sex))}
                          {eventLines(periodEvents)}
                          {g.items.map((x, i) => (
                            <Line key={x.key} dataKey={x.key} name={eqLabel(x.eq)} isAnimationActive={false} connectNulls
                              stroke={x.eq == null ? C.target : EQ_COLORS[i % EQ_COLORS.length]} strokeDasharray={x.eq == null ? '6 4' : undefined}
                              strokeWidth={x.eq === eqKey ? 2.5 : 1.5} dot={false} />
                          ))}
                        </LineChart>
                      </ResponsiveContainer>
                    </div>
                  </ChartPanel>
                ))}
              </div>
            )}
            <DataTable tableId="monitoring.equipCompare" columns={compareCols} rows={compareRows} rowKey={(r) => r.key} loading={loading || seriesQ.isLoading}
              empty={t('monitoring.noStats')} fill={false} maxHeight={360} onRowClick={(r) => setEqSel(r.eq ?? 0)} />
            <span className="text-[0.8571rem] text-muted">{t('monitoring.compareRowClickHint')}</span>
          </Section>
        )}

        {/* 2. Контрольная карта медианы */}
        <Section title={t('monitoring.sectionMedian')} open={open.median} onToggle={() => toggle('median')} hint={t('monitoring.tooltipEwma')}>
          <HelpBlock helpKey="monitoring.tooltipBaseline" />
          {!noStats && <ChartLimitsEditor cfg={cfg} kind="median" sexes={limitSexes} canEdit={isAdmin} />}
          {perSeries((s) => <MedianChart points={s.points} baseline={s.baseline} events={periodEvents} limit={limitOf(cfg, 'median', s.sex)} />)}
          {hasBaseline && !noStats && (
            <div className="flex gap-4 flex-wrap text-[0.8571rem] text-muted">
              <span className="flex items-center gap-1"><span className="inline-block w-3 h-3 rounded-sm" style={{ background: C.warn, opacity: 0.35 }} />{t('monitoring.legendWarning')}</span>
              <span className="flex items-center gap-1"><span className="inline-block w-3 h-3 rounded-sm" style={{ background: C.alert, opacity: 0.25 }} />{t('monitoring.legendAlert')}</span>
              <span className="flex items-center gap-1"><span className="inline-block w-3 h-3 rounded-full" style={{ background: C.low }} />{t('monitoring.tooltipMinN')}</span>
            </div>
          )}
        </Section>

        {/* 3. Диапазон */}
        <Section title={t('monitoring.sectionRange')} open={open.range} onToggle={() => toggle('range')}>
          <HelpBlock title={t('monitoring.rangeHelpTitle')} items={(['iqr', 'p1090', 'shift', 'wide', 'narrow', 'compare'] as const).map((k) => ({
            label: t(`monitoring.rangeHelpLabel_${k}`), text: t(`monitoring.rangeHelp_${k}`),
          }))} />
          {perSeries((s) => <RangeChart points={s.points} events={periodEvents} />)}
        </Section>

        {/* 4. CUSUM */}
        <Section title={t('monitoring.sectionCusum')} open={open.cusum} onToggle={() => toggle('cusum')} hint={t('monitoring.tooltipCusum')}>
          <HelpBlock title={t('monitoring.cusumHelpTitle')} items={(['what', 'pos_neg', 'k', 'h', 'reset', 'react'] as const).map((k) => ({
            label: t(`monitoring.cusumHelpLabel_${k}`, { k: fmt(cfg.cusumK, 2), h: fmt(cfg.cusumH, 2) }), text: t(`monitoring.cusumHelp_${k}`),
          }))} />
          <span className="text-[0.8571rem] text-muted">{t('monitoring.cusumUnitsHint')}</span>
          {perSeries((s) => <>
            <BaselineNotice baseline={s.baseline} points={s.points} onCreate={openBl} />
            <CusumChart points={s.points} cfg={cfg} events={periodEvents} baseline={s.baseline} />
          </>)}
        </Section>

        {/* 5. Количество результатов */}
        <Section title={t('monitoring.sectionN')} open={open.n} onToggle={() => toggle('n')} hint={t('monitoring.tooltipMinN')}>
          {perSeries((s) => <NChart points={s.points} cfg={cfg} />)}
        </Section>

        {/* 6. Таблица по дням */}
        <Section title={t('monitoring.statTableTitle')} count={tableRows.length} open={open.days} onToggle={() => toggle('days')}>
          <DataTable tableId="monitoring.days" columns={dayCols} rows={tableRows} rowKey={(p) => `${p.date}-${p.sex}`} loading={loading}
            pageSize={PAGE} empty={t('monitoring.noStats')} fill={false} maxHeight={520}
            toolbar={<TableDateFilter value={dayRange} onChange={setDayRange} min={applied.from} max={applied.to} />} />
        </Section>
      </>}

      {tab === 'events' && (
        <div className="panel grid gap-3">
          <div className="flex items-center justify-between gap-2 flex-wrap">
            <h2 className="h2 m-0">{t('monitoring.eventsTitle')}</h2>
            <button className="btn-secondary btn-sm" onClick={() => { if (!evForm) setEvEq(eqKey); setEvForm(!evForm); }}><Plus className="icon-sm" />{t('monitoring.addEvent')}</button>
          </div>
          {evForm && (
            <div className="card p-3 grid gap-2">
              <div className={`form-grid ${cfg.equipmentId || !devices.length ? 'grid-cols-5' : 'grid-cols-6'}`}>
                <Field label={t('monitoring.eventDate')}><input type="date" className="input" value={evDate} onChange={(e) => setEvDate(e.target.value)} /></Field>
                <Field label={t('monitoring.eventType')}>
                  <select className="input" value={evType} onChange={(e) => setEvType(e.target.value)}>
                    {EVENT_TYPES.map((x) => <option key={x} value={x}>{eventText(x)}</option>)}
                  </select>
                </Field>
                {!cfg.equipmentId && devices.length > 0 && (
                  <Field label={t('monitoring.equipment')}>
                    <select className="input" value={evEq ?? ''} onChange={(e) => setEvEq(e.target.value ? Number(e.target.value) : null)}>
                      <option value="">{t('monitoring.eventNoEquipment')}</option>
                      {devices.map((d) => <option key={d.id} value={d.id}>{eqLabel(d.id, d.name)}</option>)}
                    </select>
                  </Field>
                )}
                <Field label={t('monitoring.eventLot')}><input className="input" value={evLot} maxLength={100} onChange={(e) => setEvLot(e.target.value)} /></Field>
                <Field label={t('monitoring.eventDescription')}><input className="input" value={evDesc} maxLength={1000} onChange={(e) => setEvDesc(e.target.value)} /></Field>
                <ActionField>
                  <button className="btn" disabled={!evDate || addEvent.isPending} onClick={() => addEvent.mutate()}><Plus className="icon-sm" />{t('common.add')}</button>
                </ActionField>
              </div>
              <ErrorBox error={addEvent.error} />
            </div>
          )}
          <ErrorBox error={delEvent.error} />
          <DataTable tableId="monitoring.events" columns={eventCols} rows={[...(events.data ?? [])].reverse()} rowKey={(e) => e.id} loading={events.isLoading}
            empty={t('monitoring.noEvents')} fill={false} maxHeight={560} />
        </div>
      )}

      {/* Результаты пациентов: запрос к серверу выполняется только при открытой вкладке */}
      {tab === 'raw' && (
        <div className="panel grid gap-3">
          <h2 className="h2 m-0">{t('monitoring.rawValuesTitle')}</h2>
          <RawValuesBlock key={`${applied.from}-${applied.to}-${applied.age}-${eqEff}`} cfg={cfg} from={applied.from} to={applied.to} age={applied.age}
            ageNames={ageNameMap} equipmentId={eqKey ?? undefined} eqLabel={eqLabel} enabled={tab === 'raw'} />
        </div>
      )}
    </>
  );

  return (
    <div className="grid gap-4">
      <PageHeader
        title={cfg.name || cfg.testCode}
        sub={<>
          {cfg.name && <span className="font-mono text-[0.8571rem] mr-2">{cfg.testCode}</span>}
          {`${t('monitoring.sex')}: ${sexText(cfg.sex)} · ${t('monitoring.ageRanges')}: ${ageNames} · ${t('monitoring.equipment')}: ${eqName}`}
          {groupName ? ` · ${t('monitoring.group')}: ${groupName}` : ''}
          {cfg.active ? '' : ` · ${t('monitoring.inactive')}`}
        </>}
        actions={<>
          <button className="btn-secondary" onClick={onBack}><ArrowLeft className="icon-sm" />{t('monitoring.back')}</button>
          {isAdmin && <button className="btn-secondary" onClick={onEdit}><Pencil className="icon-sm" />{t('monitoring.editConfig')}</button>}
        </>}
      />

      <div className="flex flex-col lg:flex-row gap-4 items-stretch lg:items-start">
      <div className="flex-1 min-w-0 grid gap-4 content-start">
      <Tabs<TabKey> value={tab} onChange={setTab} className=""
        items={[
          { key: 'control', label: t('monitoring.tabControl'), badge: openN > 0 ? <span className={openCritical > 0 ? 'tag-high' : 'tag-low'}>{openN}</span> : undefined },
          { key: 'events', label: t('monitoring.tabEvents'), badge: <span className="tag-muted">{(events.data ?? []).length}</span> },
          { key: 'raw', label: t('monitoring.tabRaw') },
        ]} />
      <ErrorBox error={stats.error || alerts.error || events.error || ackMany.error || ack.error} />
      {mainContent}
      </div>

      {/* Панель фильтров справа: прилипает при прокрутке, сворачивается (состояние — в профиле пользователя) */}
      {filtersCollapsed ? (
        <aside className="order-first lg:order-none lg:sticky lg:top-0 shrink-0">
          <button type="button" className="btn-secondary lg:flex-col lg:h-auto lg:py-3 lg:px-2 w-full lg:w-auto" title={t('monitoring.filtersExpand')}
            aria-label={t('monitoring.filtersExpand')} onClick={() => setFiltersCollapsed(false)}>
            <PanelRightOpen className="icon-sm" />
            <Filter className="icon-sm" />
            {pending && <span className="inline-block w-2 h-2 rounded-full bg-danger" title={t('monitoring.filtersPending')} />}
          </button>
        </aside>
      ) : (
        <aside className="panel order-first lg:order-none lg:sticky lg:top-0 shrink-0 w-full lg:w-[260px] lg:max-h-[calc(100vh-90px)] lg:overflow-y-auto">
          <div className="flex items-center justify-between gap-2 mb-2">
            <span className="h2 m-0 inline-flex items-center gap-2"><Filter className="icon-sm" />{t('monitoring.filtersTitle')}</span>
            <button type="button" className="btn-icon" title={t('monitoring.filtersCollapse')} aria-label={t('monitoring.filtersCollapse')}
              onClick={() => setFiltersCollapsed(true)}><PanelRightClose className="icon-sm" /></button>
          </div>
        <div className="grid gap-3">
          <Field label={t('monitoring.sex')}><input className="input" disabled value={sexText(cfg.sex)} /></Field>
          {showEqSelect && (
            <Field label={t('monitoring.equipment')} hint={t('monitoring.equipSelectHint')}>
              <select className="input" value={eqEff} onChange={(e) => setEqSel(Number(e.target.value))}>
                {devices.map((d) => <option key={d.id} value={d.id}>{eqLabel(d.id, d.name)}</option>)}
                {hasCombined && <option value={0}>{t('monitoring.equipCombinedOption')}</option>}
              </select>
            </Field>
          )}
          <Field label={t('monitoring.ageRangeFilter')}>
            <select className="input" value={age} onChange={(e) => setAge(e.target.value)}>
              <option value="all">{t('monitoring.ageRangeAggregate')}</option>
              {filterRanges.map((r) => <option key={r.id} value={String(r.id)}>{r.name}</option>)}
            </select>
          </Field>
          <Field label={t('monitoring.dateFrom')}><input type="date" className="input" value={from} onChange={(e) => setFrom(e.target.value)} /></Field>
          <Field label={t('monitoring.dateTo')}><input type="date" className="input" value={to} onChange={(e) => setTo(e.target.value)} /></Field>
          {pending && <span className="text-[0.8571rem] text-warning">{t('monitoring.filtersPending')}</span>}
          <button className="btn w-full justify-center" disabled={!from || !to || from > to}
            onClick={() => { setApplied({ age, from, to }); setDayRange(NO_RANGE); }}>{t('monitoring.apply')}</button>
        </div>
        </aside>
      )}
      </div>
      {blModal && <MonitoringBaselineModal cfg={cfg} series={seriesQ.data ?? []} onClose={() => setBlModal(false)} />}
    </div>
  );
}

// ---------------------------------------------------------------------------------------------

/** Страница «Мониторинг» (PBRTQC): дерево групп/тестов, таблица конфигураций и графики выбранной. */
export default function Monitoring() {
  const isAdmin = useIsAdmin();
  const [params, setParams] = useSearchParams();
  const equipment = useLisEquipment(true);
  const groups = useMonitoringGroups();
  const configs = useQuery({
    queryKey: ['monitoring-configs'],
    queryFn: async () => (await api.get<MonitoringConfig[]>('/monitoring/configs')).data,
  });
  const [modal, setModal] = useState<{ cfg: MonitoringConfig | null } | null>(null);
  const [node, setNode] = useState<TreeNode>('all');

  const selId = Number(params.get('id')) || null;
  const all = configs.data ?? [];
  const groupList = groups.data ?? [];
  const groupName = (id?: number | null) => (id ? groupList.find((g) => g.id === id)?.name : undefined);
  const list = node === 'all' ? all : all.filter((c) => nodeOf(c, groupList) === node);
  const selected = selId ? all.find((c) => c.id === selId) ?? null : null;
  const select = (id: number | null) => setParams(id ? { id: String(id) } : {});
  const eqName = (id: number | null) => (id ? equipment.data?.find((e) => e.id === id)?.name ?? `id ${id}` : t('monitoring.allEquipment'));
  const subLabel = (c: MonitoringConfig) => `${sexText(c.sex)}${c.equipmentId ? ` · ${eqName(c.equipmentId)}` : ''}`;
  const cols: Column<MonitoringConfig>[] = [
    {
      key: 'name', title: t('monitoring.name'), value: (c) => `${c.name || c.testCode} ${c.name ? c.testCode : ''}`.trim(), filterType: 'text',
      render: (c) => (
        <div className="grid">
          <b>{c.name || c.testCode}</b>
          {c.name && <span className="font-mono text-[0.8571rem] text-muted">{c.testCode}</span>}
        </div>
      ),
    },
    { key: 'group', title: t('monitoring.group'), value: (c) => groupName(c.groupId) ?? t('monitoring.noGroup'), render: (c) => groupName(c.groupId) ?? <span className="text-muted">{t('monitoring.noGroup')}</span> },
    { key: 'sex', title: t('monitoring.sex'), value: (c) => sexText(c.sex), render: (c) => sexText(c.sex) },
    { key: 'eq', title: t('monitoring.equipment'), value: (c) => eqName(c.equipmentId), render: (c) => eqName(c.equipmentId) },
    { key: 'active', title: t('monitoring.active'), value: (c) => c.active, render: (c) => (c.active ? <span className="tag-ok">{t('monitoring.active')}</span> : <span className="tag-muted">{t('monitoring.inactive')}</span>) },
    {
      key: 'act', title: '', align: 'right', hideable: false, sortable: false,
      render: (c) => (isAdmin ? (
        <button className="btn-icon" title={t('monitoring.editConfig')} onClick={(e) => { e.stopPropagation(); setModal({ cfg: c }); }}><Pencil className="icon-sm" /></button>
      ) : null),
    },
  ];

  const modalEl = (
    <>
      {modal && <MonitoringConfigModal config={modal.cfg} onClose={() => setModal(null)} onSaved={(c) => setModal({ cfg: c })} />}
    </>
  );

  if (selected) {
    return (
      <>
        <ConfigView key={selected.id} cfg={selected} onBack={() => select(null)} onEdit={() => setModal({ cfg: selected })} />
        {modalEl}
      </>
    );
  }

  const tableTitle = node === 'all' ? t('monitoring.treeTableAll') : node === 'none' ? t('monitoring.noGroup') : t('monitoring.treeTableGroup', { name: groupName(node) });

  return (
    <div className="grid gap-4">
      <PageHeader title={t('monitoring.title')} sub={t('monitoring.sub')}
        actions={isAdmin ? <button className="btn" onClick={() => setModal({ cfg: null })}><Plus className="icon-sm" />{t('monitoring.addConfig')}</button> : undefined} />
      <ErrorBox error={configs.error || groups.error} />
      <div className="grid gap-4 lg:grid-cols-[minmax(18rem,22rem)_minmax(0,1fr)] items-start">
        <div className="lg:sticky lg:top-0">
          <MonitoringTree configs={all} groups={groupList} isAdmin={isAdmin} node={node} onNode={setNode} onOpen={select} sub={subLabel} />
        </div>
        <div className="grid gap-2 min-w-0">
          <h2 className="h2">{tableTitle}</h2>
          <DataTable tableId="monitoring.configs" columns={cols} rows={list} rowKey={(c) => c.id} loading={configs.isLoading} empty={t('monitoring.noConfigs')}
            onRowClick={(c) => select(c.id)} />
        </div>
      </div>
      {modalEl}
    </div>
  );
}
