import { useMemo, useRef, useState, type ReactElement } from 'react';
import { useSearchParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Area, Bar, BarChart, CartesianGrid, Cell, ComposedChart, Legend, Line, LineChart, ReferenceArea, ReferenceLine,
  ResponsiveContainer, Tooltip, XAxis, YAxis,
} from 'recharts';
import {
  AlertTriangle, ArrowDown, ArrowLeft, ArrowUp, Check, CheckCheck, ChevronDown, ChevronRight, Info, Pencil, Plus, Settings2, Trash2,
} from 'lucide-react';
import { api } from '../lib/api';
import type { MonitoringAlert, MonitoringConfig, MonitoringDailyStat, MonitoringEvent } from '../lib/types';
import { t } from '../i18n';
import { fmt, fmtDate, isoDate } from '../lib/format';
import { useAgeRanges, useIsAdmin, useTests } from '../lib/hooks';
import { useAuth } from '../lib/store';
import DataTable, { Column } from '../components/DataTable';
import { ActionField, ErrorBox, Field, HelpBlock, Kpi, PageHeader, Pager } from '../components/ui';
import { dataRangeOf, defaultYScale, usePan, useWheelZoom, YScale, YScaleControls, yDomain } from '../components/ChartControls';
import { useLisEquipment } from '../components/EquipmentPicker';
import MonitoringConfigModal from './MonitoringConfig';

// Цвета графиков
const C = {
  median: '#1570ef', ewma: '#f79009', target: '#344054', low: '#98a2b3', alert: '#d92d20', warn: '#667085',
  rangeOuter: '#b2ccff', rangeInner: '#528bff', pos: '#d92d20', neg: '#1570ef', ok: '#12b76a', event: '#7847c7',
};
const EVENT_TYPES = ['calibration', 'reagent_lot', 'qc', 'maintenance', 'baseline_reset', 'other'];
/** Минимум рабочих дней для расчёта базовой линии (как на сервере). */
const BASELINE_MIN_DAYS = 20;
const PAGE = 30;

const dayMs = (s: string) => new Date(`${s.slice(0, 10)}T00:00:00`).getTime();
const msDay = (v: number) => isoDate(new Date(v));
const daysAgo = (n: number) => { const d = new Date(); d.setDate(d.getDate() - n); return isoDate(d); };
const sexText = (s: string) => t(s === 'M' ? 'monitoring.sexM' : s === 'F' ? 'monitoring.sexF' : 'monitoring.sexBoth');
const alertText = (a: string) => t(`monitoring.alertType_${a}`);
const eventText = (e: string) => t(`monitoring.eventType_${e}`);
const alertTag = (a: string) => (a === 'low_n' ? 'tag-muted' : a.endsWith('_neg') || a.endsWith('_low') || a.endsWith('_down') ? 'tag-low' : 'tag-high');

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
  return events.map((e) => (
    <ReferenceLine key={`ev-${e.id}`} x={dayMs(e.eventDate)} stroke={C.event} strokeDasharray="4 3"
      label={{ value: `▼ ${eventText(e.eventType)}`, position: 'insideTopLeft', fontSize: 10, fill: C.event }} />
  ));
}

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

/** Панель графика с заголовком и необязательной подсказкой. */
function ChartPanel({ title, hint, children }: { title: string; hint?: string; children: React.ReactNode }) {
  return (
    <div className="panel grid gap-2">
      <div className="flex items-center gap-2">
        <h2 className="h2">{title}</h2>
        {hint && <span title={hint} className="text-muted cursor-help"><Info className="icon-sm" /></span>}
      </div>
      {children}
    </div>
  );
}

/** Раскрывающаяся секция. */
function Section({ title, count, open, onToggle, actions, children }: {
  title: string; count?: number; open: boolean; onToggle: () => void; actions?: React.ReactNode; children: React.ReactNode;
}) {
  return (
    <div className="panel grid gap-3">
      <div className="flex items-center justify-between gap-2 flex-wrap">
        <button type="button" className="flex items-center gap-2 h2" onClick={onToggle}>
          {open ? <ChevronDown className="icon-sm" /> : <ChevronRight className="icon-sm" />}
          {title}{count != null && <span className="tag-muted">{count}</span>}
        </button>
        {open && actions}
      </div>
      {open && children}
    </div>
  );
}

// ---------------------------------------------------------------------------------------------

function ConfigView({ cfg, onBack, onEdit }: { cfg: MonitoringConfig; onBack: () => void; onEdit: () => void }) {
  const isAdmin = useIsAdmin();
  const uid = useAuth((s) => s.user?.id);
  const qc = useQueryClient();
  const tests = useTests();
  const ranges = useAgeRanges();
  const equipment = useLisEquipment(true);

  // Фильтр: черновик и применённые значения
  const [age, setAge] = useState('all');
  const [from, setFrom] = useState(daysAgo(60));
  const [to, setTo] = useState(daysAgo(0));
  const [applied, setApplied] = useState({ age: 'all', from: daysAgo(60), to: daysAgo(0) });

  const stats = useQuery({
    queryKey: ['monitoring-stats', cfg.id, applied],
    queryFn: async () => (await api.get<MonitoringDailyStat[]>('/monitoring/stats', {
      params: { configId: cfg.id, from: applied.from, to: applied.to, sex: cfg.sex, ageRangeId: applied.age },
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

  const ageId = applied.age === 'all' ? null : Number(applied.age);
  const sameGroup = (a: MonitoringAlert) => (a.ageRangeId ?? null) === ageId;
  const periodAlerts = useMemo(() => (alerts.data ?? []).filter(sameGroup), [alerts.data, ageId]); // eslint-disable-line react-hooks/exhaustive-deps
  const periodEvents = useMemo(
    () => (events.data ?? []).filter((e) => e.eventDate.slice(0, 10) >= applied.from && e.eventDate.slice(0, 10) <= applied.to),
    [events.data, applied],
  );

  const points: Point[] = useMemo(() => {
    const byDay = new Map<string, MonitoringAlert[]>();
    periodAlerts.forEach((a) => { const d = a.statDate.slice(0, 10); byDay.set(d, [...(byDay.get(d) ?? []), a]); });
    return (stats.data ?? [])
      .filter((s) => (s.ageRangeId ?? null) === ageId)
      .map((s) => {
        const d = s.statDate.slice(0, 10);
        return {
          x: dayMs(d), date: d, n: s.n, low: s.n < cfg.minN, median: s.median, ewma: s.ewma, trimmedMean: s.trimmedMean,
          p10: s.p10, p25: s.p25, p75: s.p75, p90: s.p90, cusumPos: s.cusumPos, cusumNeg: s.cusumNeg, alerts: byDay.get(d) ?? [],
        };
      })
      .sort((a, b) => a.x - b.x);
  }, [stats.data, periodAlerts, ageId, cfg.minN]);

  const mu = cfg.baselineTarget, sigma = cfg.baselineSigma;
  const hasBaseline = mu != null && sigma != null && sigma > 0;
  const okDays = points.filter((p) => !p.low && p.median != null).length;

  // Масштаб/сдвиг по Y (колесо мыши и перетаскивание)
  const [yMed, setYMed] = useState<YScale>(defaultYScale);
  const [yRange, setYRange] = useState<YScale>(defaultYScale);
  const medRef = useRef<HTMLDivElement>(null);
  const rangeRef = useRef<HTMLDivElement>(null);
  const medRange = useMemo(() => dataRangeOf([
    ...points.flatMap((p) => [p.median, p.ewma]),
    ...(hasBaseline ? [mu! - 3 * sigma!, mu! + 3 * sigma!] : []),
  ]), [points, hasBaseline, mu, sigma]);
  const rangeRange = useMemo(() => dataRangeOf(points.flatMap((p) => [p.p10, p.p90, p.median])), [points]);
  useWheelZoom(medRef, yMed, setYMed, medRange);
  usePan(medRef, yMed, setYMed, medRange);
  useWheelZoom(rangeRef, yRange, setYRange, rangeRange);
  usePan(rangeRef, yRange, setYRange, rangeRange);

  // CUSUM на сервере считается по z-оценкам (в единицах σ) — порог ±h без пересчёта
  const cusumData = useMemo(() => points.map((p) => ({ ...p, cusumNegPlot: -p.cusumNeg })), [points]);

  const invalidateAlerts = () => qc.invalidateQueries({ queryKey: ['monitoring-alerts', cfg.id] });
  const ack = useMutation({
    mutationFn: async (id: number) => { await api.post(`/monitoring/alerts/${id}/ack`); },
    onSuccess: invalidateAlerts,
  });
  const ackAll = useMutation({
    mutationFn: async () => { for (const a of openAlerts.data ?? []) await api.post(`/monitoring/alerts/${a.id}/ack`); },
    onSettled: invalidateAlerts,
  });

  // События: добавление и удаление
  const [evDate, setEvDate] = useState(daysAgo(0));
  const [evType, setEvType] = useState('calibration');
  const [evLot, setEvLot] = useState('');
  const [evDesc, setEvDesc] = useState('');
  const [evForm, setEvForm] = useState(false);
  const addEvent = useMutation({
    mutationFn: async () => (await api.post<MonitoringEvent>('/monitoring/events', {
      configId: cfg.id, testCode: cfg.testCode, equipmentId: cfg.equipmentId, eventDate: evDate, eventType: evType,
      lot: evLot.trim(), description: evDesc.trim(),
    })).data,
    onSuccess: () => { setEvLot(''); setEvDesc(''); setEvForm(false); qc.invalidateQueries({ queryKey: ['monitoring-events', cfg.id] }); },
  });
  const delEvent = useMutation({
    mutationFn: async (id: number) => { await api.delete(`/monitoring/events/${id}`); },
    onSuccess: () => qc.invalidateQueries({ queryKey: ['monitoring-events', cfg.id] }),
  });

  // Таблица: сортировка по дате и пагинация
  const [desc, setDesc] = useState(true);
  const [offset, setOffset] = useState(0);
  const tableRows = useMemo(() => (desc ? [...points].reverse() : points), [points, desc]);
  const [alertsOpen, setAlertsOpen] = useState(false);
  const [eventsOpen, setEventsOpen] = useState(false);

  const testName = tests.data?.find((x) => x.code === cfg.testCode)?.name;
  const eqName = cfg.equipmentId ? (equipment.data?.find((e) => e.id === cfg.equipmentId)?.name ?? `id ${cfg.equipmentId}`) : t('monitoring.allEquipment');
  const cfgRanges = (ranges.data ?? []).filter((r) => cfg.ageRangeIds?.includes(r.id));
  const filterRanges = cfgRanges.length ? cfgRanges : (ranges.data ?? []).filter((r) => r.isActive);
  const ageNames = cfgRanges.length ? cfgRanges.map((r) => r.name).join(', ') : t('monitoring.ageRangesAll');

  const medianDot = (props: { cx?: number; cy?: number; payload?: Point; index?: number }): ReactElement => {
    const { cx, cy, payload, index } = props;
    if (cx == null || cy == null || payload?.median == null) return <g key={`d-${index}`} />;
    const hasAlert = payload.alerts.some((a) => a.alertType !== 'low_n');
    return <circle key={`d-${index}`} cx={cx} cy={cy} r={hasAlert ? 4.5 : 3}
      fill={payload.low ? C.low : hasAlert ? C.alert : C.median} stroke="#fff" strokeWidth={1} />;
  };

  const dayCols: Column<Point>[] = [
    {
      key: 'date', align: 'left',
      title: <button type="button" className="flex items-center gap-1" title={desc ? t('monitoring.sortAsc') : t('monitoring.sortDesc')}
        onClick={() => { setDesc(!desc); setOffset(0); }}>{t('monitoring.colDate')}{desc ? <ArrowDown className="w-3 h-3" /> : <ArrowUp className="w-3 h-3" />}</button>,
      render: (p) => fmtDate(p.date),
    },
    { key: 'n', title: t('monitoring.colN'), align: 'right', render: (p) => <span className={p.low ? 'text-muted' : ''} title={p.low ? t('monitoring.tooltipMinN') : undefined}>{p.n}</span> },
    { key: 'median', title: t('monitoring.colMedian'), align: 'right', render: (p) => fmt(p.median, 3) },
    { key: 'tm', title: t('monitoring.colTrimmed'), align: 'right', render: (p) => fmt(p.trimmedMean, 3) },
    { key: 'ewma', title: t('monitoring.colEwma'), align: 'right', render: (p) => fmt(p.ewma, 3) },
    { key: 'cp', title: t('monitoring.colCusumPos'), align: 'right', render: (p) => fmt(p.cusumPos, 2) },
    { key: 'cn', title: t('monitoring.colCusumNeg'), align: 'right', render: (p) => fmt(p.cusumNeg, 2) },
    {
      key: 'alerts', title: t('monitoring.colAlerts'),
      render: (p) => <div className="flex gap-1 flex-wrap">{p.alerts.map((a) => <span key={a.id} className={alertTag(a.alertType)}>{alertText(a.alertType)}</span>)}</div>,
    },
  ];
  const alertCols: Column<MonitoringAlert>[] = [
    { key: 'date', title: t('monitoring.colDate'), render: (a) => fmtDate(a.statDate) },
    { key: 'type', title: t('monitoring.colType'), render: (a) => <span className={alertTag(a.alertType)}>{alertText(a.alertType)}</span> },
    { key: 'value', title: t('monitoring.colValue'), align: 'right', render: (a) => fmt(a.value, 3) },
    { key: 'thr', title: t('monitoring.colThreshold'), align: 'right', render: (a) => fmt(a.threshold, 3) },
    { key: 'status', title: t('monitoring.colStatus'), render: (a) => (a.acknowledged ? <span className="tag-ok">{t('monitoring.alertAcked')}</span> : <span className="tag-high">{t('monitoring.statusActive')}</span>) },
    {
      key: 'act', title: '', align: 'right',
      render: (a) => (isAdmin && !a.acknowledged ? (
        <button className="btn-secondary btn-sm" disabled={ack.isPending} onClick={() => ack.mutate(a.id)}><Check className="icon-sm" />{t('monitoring.alertAck')}</button>
      ) : null),
    },
  ];
  const eventCols: Column<MonitoringEvent>[] = [
    { key: 'date', title: t('monitoring.colDate'), render: (e) => fmtDate(e.eventDate) },
    { key: 'type', title: t('monitoring.colType'), render: (e) => <span className="tag-info">{eventText(e.eventType)}</span> },
    { key: 'lot', title: t('monitoring.colLot'), render: (e) => e.lot || '—' },
    { key: 'desc', title: t('monitoring.eventDescription'), render: (e) => <span className="whitespace-normal">{e.description || '—'}</span> },
    { key: 'src', title: t('monitoring.colSource'), render: (e) => t(`monitoring.source_${e.source ?? 'manual'}`) },
    {
      key: 'act', title: '', align: 'right',
      render: (e) => ((isAdmin || (uid != null && e.createdBy === uid)) ? (
        <button className="btn-icon" title={t('monitoring.deleteEvent')} disabled={delEvent.isPending}
          onClick={() => { if (confirm(t('monitoring.confirmDeleteEvent'))) delEvent.mutate(e.id); }}><Trash2 className="icon-sm" /></button>
      ) : null),
    },
  ];

  const openN = (openAlerts.data ?? []).length;
  const loading = stats.isLoading;

  return (
    <div className="grid gap-4">
      <PageHeader
        title={`${cfg.testCode}${testName ? ` — ${testName}` : ''}`}
        sub={`${t('monitoring.sex')}: ${sexText(cfg.sex)} · ${t('monitoring.ageRanges')}: ${ageNames} · ${t('monitoring.equipment')}: ${eqName}${cfg.active ? '' : ` · ${t('monitoring.inactive')}`}`}
        actions={<>
          <button className="btn-secondary" onClick={onBack}><ArrowLeft className="icon-sm" />{t('monitoring.back')}</button>
          {isAdmin && <button className="btn-secondary" onClick={onEdit}><Pencil className="icon-sm" />{t('monitoring.editConfig')}</button>}
        </>}
      />

      <div className="panel">
        <div className="form-grid grid-cols-5">
          <Field label={t('monitoring.sex')}><input className="input" disabled value={sexText(cfg.sex)} /></Field>
          <Field label={t('monitoring.ageRangeFilter')}>
            <select className="input" value={age} onChange={(e) => setAge(e.target.value)}>
              <option value="all">{t('monitoring.ageRangeAggregate')}</option>
              {filterRanges.map((r) => <option key={r.id} value={String(r.id)}>{r.name}</option>)}
            </select>
          </Field>
          <Field label={t('monitoring.dateFrom')}><input type="date" className="input" value={from} onChange={(e) => setFrom(e.target.value)} /></Field>
          <Field label={t('monitoring.dateTo')}><input type="date" className="input" value={to} onChange={(e) => setTo(e.target.value)} /></Field>
          <ActionField>
            <button className="btn" disabled={!from || !to || from > to} onClick={() => { setApplied({ age, from, to }); setOffset(0); }}>{t('monitoring.apply')}</button>
          </ActionField>
        </div>
      </div>

      {openN > 0 && (
        <div className="flex items-center gap-3 flex-wrap rounded-[9px] px-4 py-3 bg-danger-soft text-danger">
          <AlertTriangle className="icon-sm" />
          <b>{t('monitoring.alertsActive', { n: openN })}</b>
          {isAdmin && (
            <>
              <button className="btn-secondary btn-sm" onClick={() => setAlertsOpen(true)}>{t('monitoring.show')}</button>
              <button className="btn-secondary btn-sm" disabled={ackAll.isPending} onClick={() => ackAll.mutate()}>
                <CheckCheck className="icon-sm" />{t('monitoring.alertAckAll')}
              </button>
            </>
          )}
        </div>
      )}
      <ErrorBox error={stats.error || alerts.error || events.error || ackAll.error || ack.error} />

      <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
        <Kpi label={t('monitoring.baselineTarget')} value={hasBaseline ? fmt(mu, 3) : '—'} help={t('monitoring.tooltipBaseline')} />
        <Kpi label={t('monitoring.baselineSigma')} value={hasBaseline ? fmt(sigma, 3) : '—'} />
        <Kpi label={t('monitoring.minN')} value={cfg.minN} help={t('monitoring.tooltipMinN')} />
        <Kpi label={t('monitoring.alertsTitle')} value={openN} tone={openN > 0 ? 'bad' : 'ok'} />
      </div>
      {!hasBaseline && (
        <div className="panel flex items-center gap-3 flex-wrap">
          <span className="tag-low">{t('monitoring.baselineNotSet')}</span>
          <span className="sub">{t('monitoring.collectingStatus', { n: Math.min(okDays, BASELINE_MIN_DAYS), min: BASELINE_MIN_DAYS })}</span>
        </div>
      )}

      {!loading && points.length === 0 ? (
        <div className="panel text-center text-muted py-10">{t('monitoring.noStats')}</div>
      ) : (
        <>
          <ChartPanel title={t('monitoring.chartMedian')} hint={t('monitoring.tooltipEwma')}>
            <HelpBlock helpKey="monitoring.tooltipBaseline" />
            <YScaleControls value={yMed} onChange={setYMed} dataRange={medRange} />
            <div ref={medRef} style={{ height: 360 }}>
              <ResponsiveContainer>
                <ComposedChart data={points} margin={{ top: 18, right: 20, bottom: 0, left: 0 }}>
                  <CartesianGrid strokeDasharray="3 3" />
                  <XAxis {...xAxisProps} />
                  <YAxis fontSize={11} domain={yDomain(yMed)} allowDataOverflow={!yMed.auto} />
                  <Tooltip content={<PointTooltip />} />
                  <Legend />
                  {hasBaseline && <ReferenceArea y1={mu! - 3 * sigma!} y2={mu! + 3 * sigma!} fill={C.alert} fillOpacity={0.08} ifOverflow="hidden" />}
                  {hasBaseline && <ReferenceArea y1={mu! - 2 * sigma!} y2={mu! + 2 * sigma!} fill={C.warn} fillOpacity={0.15} ifOverflow="hidden" />}
                  {hasBaseline && <ReferenceLine y={mu!} stroke={C.target} strokeDasharray="6 4" label={{ value: t('monitoring.legendTarget'), position: 'right', fontSize: 11 }} />}
                  {eventLines(periodEvents)}
                  <Line dataKey="median" name={t('monitoring.legendMedian')} stroke={C.median} strokeWidth={1.5} dot={medianDot} connectNulls isAnimationActive={false} />
                  <Line dataKey="ewma" name={t('monitoring.legendEWMA')} stroke={C.ewma} strokeWidth={2} dot={false} connectNulls isAnimationActive={false} />
                </ComposedChart>
              </ResponsiveContainer>
            </div>
            {hasBaseline && (
              <div className="flex gap-4 flex-wrap text-[0.8571rem] text-muted">
                <span className="flex items-center gap-1"><span className="inline-block w-3 h-3 rounded-sm" style={{ background: C.warn, opacity: 0.35 }} />{t('monitoring.legendWarning')}</span>
                <span className="flex items-center gap-1"><span className="inline-block w-3 h-3 rounded-sm" style={{ background: C.alert, opacity: 0.25 }} />{t('monitoring.legendAlert')}</span>
                <span className="flex items-center gap-1"><span className="inline-block w-3 h-3 rounded-full" style={{ background: C.low }} />{t('monitoring.tooltipMinN')}</span>
              </div>
            )}
          </ChartPanel>

          <ChartPanel title={t('monitoring.chartRange')}>
            <YScaleControls value={yRange} onChange={setYRange} dataRange={rangeRange} />
            <div ref={rangeRef} style={{ height: 300 }}>
              <ResponsiveContainer>
                <ComposedChart data={points} margin={{ top: 10, right: 20, bottom: 0, left: 0 }}>
                  <CartesianGrid strokeDasharray="3 3" />
                  <XAxis {...xAxisProps} />
                  <YAxis fontSize={11} domain={yDomain(yRange)} allowDataOverflow={!yRange.auto} />
                  <Tooltip content={<PointTooltip />} />
                  <Legend />
                  <Area dataKey={(p: Point) => (p.p10 != null && p.p90 != null ? [p.p10, p.p90] : null)} name={t('monitoring.legendRange')}
                    stroke="none" fill={C.rangeOuter} fillOpacity={0.5} connectNulls isAnimationActive={false} />
                  <Area dataKey={(p: Point) => (p.p25 != null && p.p75 != null ? [p.p25, p.p75] : null)} name={t('monitoring.legendIQR')}
                    stroke="none" fill={C.rangeInner} fillOpacity={0.5} connectNulls isAnimationActive={false} />
                  <Line dataKey="median" name={t('monitoring.legendMedian')} stroke={C.target} strokeWidth={1} dot={false} connectNulls isAnimationActive={false} />
                  {eventLines(periodEvents)}
                </ComposedChart>
              </ResponsiveContainer>
            </div>
          </ChartPanel>

          <div className="grid gap-4 xl:grid-cols-2">
            <ChartPanel title={t('monitoring.chartCusum')} hint={t('monitoring.tooltipCusum')}>
              <span className="text-[0.8571rem] text-muted">{t('monitoring.cusumUnitsHint')}</span>
              <div style={{ height: 280 }}>
                <ResponsiveContainer>
                  <LineChart data={cusumData} margin={{ top: 18, right: 20, bottom: 0, left: 0 }}>
                    <CartesianGrid strokeDasharray="3 3" />
                    <XAxis {...xAxisProps} />
                    <YAxis fontSize={11} domain={[(min: number) => Math.min(min, -cfg.cusumH * 1.2), (max: number) => Math.max(max, cfg.cusumH * 1.2)]}
                      tickFormatter={(v: number) => fmt(v, 1)} />
                    <Tooltip content={<PointTooltip />} />
                    <Legend />
                    <ReferenceLine y={cfg.cusumH} stroke={C.alert} strokeDasharray="6 4" label={{ value: `${t('monitoring.legendCusumThreshold')} +${fmt(cfg.cusumH, 1)}`, position: 'insideTopRight', fontSize: 10, fill: C.alert }} />
                    <ReferenceLine y={-cfg.cusumH} stroke={C.alert} strokeDasharray="6 4" label={{ value: `−${fmt(cfg.cusumH, 1)}`, position: 'insideBottomRight', fontSize: 10, fill: C.alert }} />
                    <ReferenceLine y={0} stroke={C.target} />
                    {eventLines(periodEvents)}
                    <Line dataKey="cusumPos" name={t('monitoring.legendCusumPos')} stroke={C.pos} strokeWidth={1.5} dot={false} isAnimationActive={false} />
                    <Line dataKey="cusumNegPlot" name={t('monitoring.legendCusumNeg')} stroke={C.neg} strokeWidth={1.5} dot={false} isAnimationActive={false} />
                  </LineChart>
                </ResponsiveContainer>
              </div>
            </ChartPanel>

            <ChartPanel title={t('monitoring.chartN')} hint={t('monitoring.tooltipMinN')}>
              <div style={{ height: 280 }}>
                <ResponsiveContainer>
                  <BarChart data={points} margin={{ top: 18, right: 20, bottom: 0, left: 0 }}>
                    <CartesianGrid strokeDasharray="3 3" />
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
            </ChartPanel>
          </div>

          <div className="panel grid gap-2">
            <DataTable columns={dayCols} rows={tableRows.slice(offset, offset + PAGE)} rowKey={(p) => p.date} loading={loading}
              empty={t('monitoring.noStats')} fill={false} maxHeight={520} />
            <Pager total={tableRows.length} limit={PAGE} offset={offset} onChange={setOffset} />
          </div>
        </>
      )}

      <Section title={t('monitoring.alertsTitle')} count={periodAlerts.length} open={alertsOpen} onToggle={() => setAlertsOpen(!alertsOpen)}
        actions={isAdmin && openN > 0 ? (
          <button className="btn-secondary btn-sm" disabled={ackAll.isPending} onClick={() => ackAll.mutate()}><CheckCheck className="icon-sm" />{t('monitoring.alertAckAll')}</button>
        ) : undefined}>
        <DataTable columns={alertCols} rows={periodAlerts} rowKey={(a) => a.id} loading={alerts.isLoading} empty={t('monitoring.noAlerts')} fill={false} maxHeight={360} />
      </Section>

      <Section title={t('monitoring.eventsTitle')} count={(events.data ?? []).length} open={eventsOpen} onToggle={() => setEventsOpen(!eventsOpen)}
        actions={<button className="btn-secondary btn-sm" onClick={() => setEvForm(!evForm)}><Plus className="icon-sm" />{t('monitoring.addEvent')}</button>}>
        {evForm && (
          <div className="card p-3 grid gap-2">
            <div className="form-grid grid-cols-5">
              <Field label={t('monitoring.eventDate')}><input type="date" className="input" value={evDate} onChange={(e) => setEvDate(e.target.value)} /></Field>
              <Field label={t('monitoring.eventType')}>
                <select className="input" value={evType} onChange={(e) => setEvType(e.target.value)}>
                  {EVENT_TYPES.map((x) => <option key={x} value={x}>{eventText(x)}</option>)}
                </select>
              </Field>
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
        <DataTable columns={eventCols} rows={[...(events.data ?? [])].reverse()} rowKey={(e) => e.id} loading={events.isLoading}
          empty={t('monitoring.noEvents')} fill={false} maxHeight={360} />
      </Section>
    </div>
  );
}

// ---------------------------------------------------------------------------------------------

/** Страница «Мониторинг» (PBRTQC): список конфигураций и графики выбранной. */
export default function Monitoring() {
  const isAdmin = useIsAdmin();
  const [params, setParams] = useSearchParams();
  const tests = useTests();
  const equipment = useLisEquipment(true);
  const configs = useQuery({
    queryKey: ['monitoring-configs'],
    queryFn: async () => (await api.get<MonitoringConfig[]>('/monitoring/configs')).data,
  });
  const [modal, setModal] = useState<{ cfg: MonitoringConfig | null } | null>(null);

  const selId = Number(params.get('id')) || null;
  const list = configs.data ?? [];
  const selected = selId ? list.find((c) => c.id === selId) ?? null : null;
  const select = (id: number | null) => setParams(id ? { id: String(id) } : {});
  const testName = (code: string) => tests.data?.find((x) => x.code === code)?.name;
  const eqName = (id: number | null) => (id ? equipment.data?.find((e) => e.id === id)?.name ?? `id ${id}` : t('monitoring.allEquipment'));
  const label = (c: MonitoringConfig) => `${c.testCode}${testName(c.testCode) ? ` — ${testName(c.testCode)}` : ''} · ${sexText(c.sex)}${c.equipmentId ? ` · ${eqName(c.equipmentId)}` : ''}`;

  const cols: Column<MonitoringConfig>[] = [
    { key: 'test', title: t('monitoring.testCode'), render: (c) => <span><b className="font-mono">{c.testCode}</b>{testName(c.testCode) ? ` — ${testName(c.testCode)}` : ''}</span> },
    { key: 'sex', title: t('monitoring.sex'), render: (c) => sexText(c.sex) },
    { key: 'eq', title: t('monitoring.equipment'), render: (c) => eqName(c.equipmentId) },
    {
      key: 'bl', title: t('monitoring.baselineSection'),
      render: (c) => (c.baselineTarget != null && c.baselineSigma != null
        ? `μ₀ ${fmt(c.baselineTarget, 3)} · σ ${fmt(c.baselineSigma, 3)}`
        : <span className="tag-muted">{t('monitoring.baselineNotSet')}</span>),
    },
    { key: 'active', title: t('monitoring.active'), render: (c) => (c.active ? <span className="tag-ok">{t('monitoring.active')}</span> : <span className="tag-muted">{t('monitoring.inactive')}</span>) },
    {
      key: 'act', title: '', align: 'right',
      render: (c) => (isAdmin ? (
        <button className="btn-icon" title={t('monitoring.editConfig')} onClick={(e) => { e.stopPropagation(); setModal({ cfg: c }); }}><Pencil className="icon-sm" /></button>
      ) : null),
    },
  ];

  const modalEl = modal && (
    <MonitoringConfigModal config={modal.cfg} onClose={() => setModal(null)} onSaved={(c) => setModal({ cfg: c })} />
  );

  if (selected) {
    return (
      <>
        <ConfigView key={selected.id} cfg={selected} onBack={() => select(null)} onEdit={() => setModal({ cfg: selected })} />
        {modalEl}
      </>
    );
  }

  return (
    <div className="grid gap-4">
      <PageHeader title={t('monitoring.title')} sub={t('monitoring.sub')}
        actions={isAdmin ? <button className="btn" onClick={() => setModal({ cfg: null })}><Plus className="icon-sm" />{t('monitoring.addConfig')}</button> : undefined} />
      <ErrorBox error={configs.error} />
      <div className="panel">
        <div className="form-grid grid-cols-3">
          <Field label={t('monitoring.selectConfig')} className="col-span-2">
            <select className="input" value="" onChange={(e) => select(Number(e.target.value) || null)} disabled={!list.length}>
              <option value="">{list.length ? t('monitoring.selectConfig') : t('monitoring.noConfigs')}</option>
              {list.map((c) => <option key={c.id} value={c.id}>{label(c)}</option>)}
            </select>
          </Field>
          {isAdmin && (
            <ActionField>
              <button className="btn-secondary" onClick={() => document.getElementById('mon-configs')?.scrollIntoView({ behavior: 'smooth' })}>
                <Settings2 className="icon-sm" />{t('monitoring.manageConfigs')}
              </button>
            </ActionField>
          )}
        </div>
      </div>
      <div id="mon-configs" className="grid gap-2">
        <h2 className="h2">{t('monitoring.configsTitle')}</h2>
        <DataTable columns={cols} rows={list} rowKey={(c) => c.id} loading={configs.isLoading} empty={t('monitoring.noConfigs')}
          onRowClick={(c) => select(c.id)} />
      </div>
      {modalEl}
    </div>
  );
}
