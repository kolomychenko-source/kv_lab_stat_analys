import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  Bar, BarChart, Brush, CartesianGrid, Cell, ComposedChart, Legend, Line, ReferenceLine, ResponsiveContainer, Scatter, ScatterChart, Tooltip, XAxis, YAxis, ZAxis,
} from 'recharts';
import { api } from '../lib/api';
import { equipmentKey, equipmentLabel } from '../lib/types';
import type { AgeGroupStat, DaySummary, EquipmentSummary, QcDay, QcStatus, Report, ReportItem, ReportQc, Summary } from '../lib/types';
import { QC_COLORS, qcDayMap, ReportQcPanel } from './ReportQc';
import { useAgeRanges, useTests } from '../lib/hooks';
import Modal from '../components/Modal';
import { GroupRow, ManualRefPanel, ManualRefs, useGroupRows } from './ReportManualRef';
import { AgeRangePicker, SexSelect } from '../components/Pickers';
import { weekendAreasTime, weekendBars, withWeekend } from '../components/Weekends';
import { t } from '../i18n';
import { fmt, fmtDate, fmtDateTime, fmtP, sexLabel } from '../lib/format';
import DataTable, { Column } from '../components/DataTable';
import Flags from '../components/Flags';
import { CollapsibleSection, Collapser, useCollapser } from '../components/Collapsible';
import { ActionField, CheckField, ErrorBox, Field, HelpBlock, Kpi, PageHeader, StatusTag } from '../components/ui';
import {
  dataRangeOf, defaultYScale, OutlierFields, OutlierOpts, RefLine, RefLinesEditor, renderRefLines, usePan, useWheelZoom, XDomain, YScale, YScaleControls, yDomain,
} from '../components/ChartControls';
import { FileDown, GitCompare, Play, RefreshCw, RotateCcw, Settings2, TrendingUp, X } from 'lucide-react';

const MEDIAN = '#7847c7';
const dirColor = (d: string) =>
  d === 'higher' || d === 'up' ? '#d92d20' : d === 'lower' || d === 'down' ? '#dc6803' : '#1570ef';
const dayMs = (s: string) => new Date(s.slice(0, 10) + 'T00:00:00').getTime();
const dirTag = (d: string) =>
  d === 'higher' || d === 'up' ? <span className="tag-high">{t(`direction.${d}`)}</span>
    : d === 'lower' || d === 'down' ? <span className="tag-low">{t(`direction.${d}`)}</span>
      : <span className="tag-muted">{t(`direction.${d || 'none'}`)}</span>;

const DAILY_EWMA_LAMBDA = 0.2;

interface DailyPoint extends DaySummary {
  label: string;
  medianIncl: number | null; // медиана неисключённого дня (линия/точки)
  medianExcl: number | null; // медиана исключённого по мин. N дня (серые точки)
  ewma: number | null;
  qcStatus: QcStatus | null; // худший статус контроля дня по приборам (Этап 13.4)
  qcItems: QcDay[];
  qcY: number | null; // позиция маркера контроля на служебной оси
}

/** buildDaily — данные дневного графика: EWMA (λ=0.2) считается только по неисключённым дням. */
function buildDaily(byDate: DaySummary[] | null | undefined, qcDays?: QcDay[]): DailyPoint[] {
  let ewma: number | null = null;
  const qc = qcDayMap(qcDays);
  return (byDate ?? []).map((d) => {
    if (!d.excluded) ewma = ewma == null ? d.median : DAILY_EWMA_LAMBDA * d.median + (1 - DAILY_EWMA_LAMBDA) * ewma;
    const q = qc.get(d.date.slice(0, 10));
    return {
      ...d, label: fmtDate(d.date), medianIncl: d.excluded ? null : d.median, medianExcl: d.excluded ? d.median : null,
      ewma: d.excluded ? null : ewma, qcStatus: q?.status ?? null, qcItems: q?.items ?? [], qcY: q ? 0.03 : null,
    };
  });
}

function DailyTooltip({ active, payload }: { active?: boolean; payload?: { payload: DailyPoint }[] }) {
  const d = payload?.[0]?.payload;
  if (!active || !d) return null;
  return (
    <div className="card p-2 text-[0.8571rem] grid gap-0.5">
      <b>{d.label}{d.excluded && <span className="tag-muted ml-2">{t('report.excluded')}</span>}</b>
      <span>N: {d.n}</span>
      <span>{t('report.dayMedian')}: {fmt(d.median)}</span>
      <span>{t('report.movingMedian')}: {fmt(d.movingMedian)}</span>
      <span>{t('report.ewmaDaily')}: {fmt(d.ewma)}</span>
      <span>{t('report.min')} / {t('report.max')}: {fmt(d.min)} / {fmt(d.max)}</span>
      {d.qcItems.map((q) => (
        <span key={q.equipmentId} style={{ color: QC_COLORS[q.status] }}>
          {t('reportQc.dayQc')} · {q.equipmentName}: {t(`qc.status_${q.status}`)}{q.rules.length > 0 && ` (${q.rules.join(', ')})`}
        </span>
      ))}
    </div>
  );
}

/** Маркер статуса контроля дня (на служебной оси внизу графика). */
function QcDayDot(props: { cx?: number; cy?: number; payload?: DailyPoint }) {
  const { cx, cy, payload: p } = props;
  if (cx == null || cy == null || !p?.qcStatus) return null;
  return <rect x={cx - 5} y={cy - 5} width={10} height={10} rx={2} fill={QC_COLORS[p.qcStatus] ?? '#98a2b3'} stroke="var(--color-surface)" />;
}

function DailyTrend({ s, qcDays, col }: { s: Summary; qcDays?: QcDay[]; col: Collapser }) {
  const [showQc, setShowQc] = useState(true);
  const hasQc = (qcDays?.length ?? 0) > 0;
  const data = useMemo(() => buildDaily(s.byDate, showQc ? qcDays : undefined), [s.byDate, qcDays, showQc]);
  const [y, setY] = useState<YScale>(defaultYScale);
  const [lines, setLines] = useState<RefLine[]>([]);
  const range = useMemo(() => dataRangeOf(data.flatMap((d) => [d.median, d.movingMedian, d.ewma])), [data]);
  const chartRef = useRef<HTMLDivElement>(null);
  useWheelZoom(chartRef, y, setY, range);
  usePan(chartRef, y, setY, range);
  const excluded = data.filter((d) => d.excluded).length;
  return (
    <CollapsibleSection box="panel grid gap-2" titleClass="h2 m-0" title={t('report.dailyTrend')} collapsed={col.is('dailyTrend')} onToggle={() => col.toggle('dailyTrend')}>
      <div className="text-[0.8571rem] text-muted mb-2">
        {t('report.dailyTrendHint')} · λ={DAILY_EWMA_LAMBDA} · {t('report.zoomHint')} · {t('report.brushHint')}
        {excluded > 0 && <> · {t('report.excludedDays', { n: excluded })}</>}
      </div>
      <HelpBlock helpKey="help.dailyTrend" title={t('help.chartTitle')} />
      <div className="mt-2" />
      <YScaleControls value={y} onChange={setY} dataRange={range} />
      <RefLinesEditor lines={lines} onChange={setLines} />
      {hasQc && (
        <div className="flex flex-wrap gap-3 items-center mb-1 text-[0.8571rem] text-muted">
          <CheckField bare label={t('reportQc.overlay')} checked={showQc} onChange={setShowQc} />
          {showQc && <span>{t('reportQc.overlayLegend')}</span>}
        </div>
      )}
      <div ref={chartRef} style={{ height: 360 }}>
        <ResponsiveContainer>
          <ComposedChart data={data} margin={{ top: 10, right: 20, bottom: 0, left: 0 }}>
            <CartesianGrid strokeDasharray="3 3" />
            <XAxis dataKey="label" fontSize={11} />
            <YAxis fontSize={11} domain={yDomain(y)} allowDataOverflow={!y.auto} />
            {showQc && hasQc && <YAxis yAxisId="qc" hide domain={[0, 1]} />}
            <ZAxis dataKey="n" range={[25, 220]} name="N" />
            <Tooltip content={<DailyTooltip />} />
            <Legend />
            {s.refHigh != null && <ReferenceLine y={s.refHigh} stroke="#d92d20" strokeDasharray="5 4" label={t('report.refHighShort')} />}
            {s.refLow != null && <ReferenceLine y={s.refLow} stroke="#dc6803" strokeDasharray="5 4" label={t('report.refLowShort')} />}
            <ReferenceLine y={s.median} stroke={MEDIAN} strokeDasharray="2 3" label={{ value: t('report.medianPeriod'), fontSize: 11 }} />
            {renderRefLines(lines)}
            <Line dataKey="medianIncl" name={t('report.dayMedian')} stroke="#1570ef" dot={false} connectNulls isAnimationActive={false} />
            <Scatter dataKey="medianIncl" name="N" fill="#1570ef" legendType="none" isAnimationActive={false} />
            {excluded > 0 && <Scatter dataKey="medianExcl" name={t('report.excluded')} fill="#98a2b3" isAnimationActive={false} />}
            <Line dataKey="movingMedian" name={t('report.movingMedian')} stroke="#dc6803" strokeDasharray="6 4" dot={false} connectNulls isAnimationActive={false} />
            <Line dataKey="ewma" name={t('report.ewmaDaily')} stroke="#12b76a" strokeWidth={2} dot={false} connectNulls isAnimationActive={false} />
            {showQc && hasQc && <Scatter yAxisId="qc" dataKey="qcY" name={t('reportQc.dayQc')} fill={QC_COLORS.ok} shape={<QcDayDot />} legendType="square" isAnimationActive={false} />}
            <Brush dataKey="label" height={25} stroke="#1570ef" />
          </ComposedChart>
        </ResponsiveContainer>
      </div>
    </CollapsibleSection>
  );
}

/** Пары [подпись или i18n-ключ подписи, ключ пояснения] для блока «Как читать показатели». */
const KPI_HELP: [string, string][] = [
  ['N', 'help.n'], ['report.median', 'help.median'], ['report.mean', 'help.mean'], ['report.pctHigh', 'help.pctHigh'],
  ['report.pctLow', 'help.pctLow'], ['report.biasIndex', 'help.biasIndex'], ['Q1 / Q3', 'help.q1q3'], ['report.trimmedMean', 'help.trimmedMean'],
  ['report.minMax', 'help.minMax'], ['report.refRange', 'help.refRange'], ['report.normMedian', 'help.normMedian'], ['report.noNorm', 'help.noNorm'],
  ['report.outlierMethod', 'help.outlierSection'],
];

/** RecalcModal — новый отчёт на основе текущего с изменёнными параметрами. */
function RecalcModal({ r, onClose }: { r: Report; onClose: () => void }) {
  const tests = useTests();
  const ranges = useAgeRanges();
  const nav = useNavigate();
  const qc = useQueryClient();
  const [sex, setSex] = useState(r.sex);
  const [dateFrom, setDateFrom] = useState(r.dateFrom.slice(0, 10));
  const [dateTo, setDateTo] = useState(r.dateTo.slice(0, 10));
  const [ageRangeIds, setAgeRangeIds] = useState<number[]>(
    Array.from(new Set((r.items ?? []).map((i) => i.ageRangeId).filter((x): x is number => x != null))),
  );
  const [title, setTitle] = useState('');
  const [opts, setOpts] = useState<OutlierOpts>({
    outlierMethod: r.analysisOpts?.outlierMethod || 'none', outlierK: r.analysisOpts?.outlierK ?? 0, minDailyN: r.analysisOpts?.minDailyN ?? 0,
  });
  const test = (tests.data ?? []).find((x) => x.id === r.testId);
  const m = useMutation({
    mutationFn: async () => (await api.post<{ id: number }>('/reports', { testId: r.testId, sex, dateFrom, dateTo, ageRangeIds, title, ...opts })).data,
    onSuccess: (d) => { qc.invalidateQueries({ queryKey: ['reports'] }); onClose(); nav(`/reports/${d.id}`); },
  });
  return (
    <Modal title={t('report.recalcTitle')} onClose={onClose} width="max-w-3xl"
      footer={<>
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.cancel')}</button>
        <button className="btn" disabled={!r.testId || !dateFrom || !dateTo || m.isPending} onClick={() => m.mutate()}>
          <Play className="icon-sm" />{m.isPending ? t('common.loading') : t('reports.run')}
        </button>
      </>}>
      <div className="grid gap-4">
        <p className="sub m-0">{t('report.recalcHint')}</p>
        <Field label={t('reports.test')}>
          <input className="input" readOnly value={`${r.testCode} — ${test?.name ?? r.testName}${test?.unit ? ` (${test.unit})` : ''}`} />
        </Field>
        {!r.testId && <ErrorBox error={{ message: t('report.recalcNoTest') }} />}
        <div className="form-grid grid-cols-3">
          <Field label={t('reports.sex')}><SexSelect value={sex} onChange={setSex} /></Field>
          <Field label={t('reports.dateFrom')}><input type="date" className="input" value={dateFrom} onChange={(e) => setDateFrom(e.target.value)} /></Field>
          <Field label={t('reports.dateTo')}><input type="date" className="input" value={dateTo} onChange={(e) => setDateTo(e.target.value)} /></Field>
        </div>
        <Field label={t('reports.ageRanges')}><AgeRangePicker ranges={ranges.data ?? []} value={ageRangeIds} onChange={setAgeRangeIds} /></Field>
        <div className="form-grid grid-cols-3"><OutlierFields value={opts} onChange={setOpts} /></div>
        <Field label={t('reports.title')} hint={t('reports.titleHint')}><input className="input" value={title} onChange={(e) => setTitle(e.target.value)} /></Field>
        <ErrorBox error={m.error} />
      </div>
    </Modal>
  );
}

/** AgeGroupsChart — столбчатый график медианы по возрастным группам. */
function AgeGroupsChart({ groups, manual, col }: { groups: AgeGroupStat[]; /** Ручные границы по группам (если показ включён). */ manual?: GroupRow[]; col: Collapser }) {
  const [y, setY] = useState<YScale>(defaultYScale);
  const [lines, setLines] = useState<RefLine[]>([]);
  const ref = useRef<HTMLDivElement>(null);
  const data = useMemo(() => groups.map((g) => {
    const m = manual?.find((r) => r.code === g.code)?.manual;
    return { ...g, manLow: m?.low ?? null, manHigh: m?.high ?? null };
  }), [groups, manual]);
  const range = useMemo(() => dataRangeOf(data.flatMap((g) => [g.median, g.manLow, g.manHigh])), [data]);
  useWheelZoom(ref, y, setY, range);
  usePan(ref, y, setY, range);
  return (
    <CollapsibleSection box="panel grid gap-2" titleClass="h2 m-0" className="mb-4" title={t('report.ageGroupsChart')} collapsed={col.is('ageGroupsChart')} onToggle={() => col.toggle('ageGroupsChart')}>
      <div className="text-[0.8571rem] text-muted mb-2">{t('report.ageGroupsChartHint')} · {t('report.zoomHint')}</div>
      <HelpBlock helpKey="help.ageGroupsChart" title={t('help.ageGroupsChartTitle')} />
      <div className="mt-2" />
      <YScaleControls value={y} onChange={setY} dataRange={range} />
      <RefLinesEditor lines={lines} onChange={setLines} />
      <div ref={ref} style={{ height: 320 }}>
        <ResponsiveContainer>
          <ComposedChart data={data} margin={{ top: 10, right: 20, bottom: 0, left: 0 }}>
            <CartesianGrid strokeDasharray="3 3" />
            <XAxis dataKey="name" fontSize={11} />
            <YAxis fontSize={11} domain={yDomain(y)} allowDataOverflow={!y.auto} />
            <Tooltip formatter={(v: number) => fmt(v)} />
            <Legend />
            {renderRefLines(lines)}
            <Bar dataKey="median" name={t('report.median')} isAnimationActive={false}>
              {groups.map((g, i) => <Cell key={i} fill={dirColor(g.direction)} />)}
            </Bar>
            {manual && <Line dataKey="manLow" name={t('manualRef.chartLow')} stroke="#12b76a" strokeDasharray="6 3" strokeWidth={2} dot={{ r: 4 }} connectNulls={false} isAnimationActive={false} />}
            {manual && <Line dataKey="manHigh" name={t('manualRef.chartHigh')} stroke="#7847c7" strokeDasharray="6 3" strokeWidth={2} dot={{ r: 4 }} connectNulls={false} isAnimationActive={false} />}
          </ComposedChart>
        </ResponsiveContainer>
      </div>
      <div className="mt-2 text-[0.8571rem] text-muted flex flex-wrap gap-3">
        <span className="flex items-center gap-1"><span className="inline-block w-3 h-3 rounded-sm" style={{ background: '#d92d20' }} />{t('direction.higher')}</span>
        <span className="flex items-center gap-1"><span className="inline-block w-3 h-3 rounded-sm" style={{ background: '#dc6803' }} />{t('direction.lower')}</span>
        <span className="flex items-center gap-1"><span className="inline-block w-3 h-3 rounded-sm" style={{ background: '#1570ef' }} />{t('direction.none')}</span>
      </div>
    </CollapsibleSection>
  );
}

function ItemView({ report, item, col }: { report: Report; item: ReportItem; col: Collapser }) {
  const reportId = report.id;
  // stats может быть null (позиция в очереди/выполняется) или неполным объектом — защищаемся от отсутствующих массивов.
  const s = item.stats;
  const byDate = s?.byDate ?? [];
  const obs = useQuery({
    queryKey: ['report-item', reportId, item.id],
    queryFn: async () => (await api.get<ReportItem>(`/reports/${reportId}/items/${item.id}`)).data,
    enabled: item.status === 'done',
  });
  const [qcThr, setQcThr] = useState('2');
  const qcq = useQuery({
    queryKey: ['report-qc', reportId, item.id, qcThr],
    queryFn: async () => (await api.get<ReportQc>(`/reports/${reportId}/qc`, { params: { item_id: item.id, threshold_pct: qcThr } })).data,
    enabled: item.status === 'done' && report.status === 'done',
  });
  const [dateFrom, setDateFrom] = useState('');
  const [dateTo, setDateTo] = useState('');
  const [scY, setScY] = useState<YScale>(defaultYScale);
  const [barY, setBarY] = useState<YScale>(defaultYScale);
  const [scLines, setScLines] = useState<RefLine[]>([]);
  const [scX, setScX] = useState<XDomain>(null);
  const [eqFilter, setEqFilter] = useState('');
  const allPoints = useMemo(() => (obs.data?.observations ?? []).map((o) => ({ x: dayMs(o.date), y: o.value, status: o.status, age: o.age, eq: equipmentKey(o) })), [obs.data]);
  const points = useMemo(() => {
    const lo = dateFrom ? dayMs(dateFrom) : -Infinity;
    const hi = dateTo ? dayMs(dateTo) : Infinity;
    return allPoints.filter((p) => p.x >= lo && p.x <= hi && (!eqFilter || p.eq === eqFilter));
  }, [allPoints, dateFrom, dateTo, eqFilter]);
  const isOutlier = (y: number) => !!s && ((s.filterLow != null && y < s.filterLow) || (s.filterHigh != null && y > s.filterHigh));
  const byStatus = (st: string) => points.filter((p) => !isOutlier(p.y) && (st === 'other' ? !['high', 'low', 'normal'].includes(p.status) : p.status === st));
  const outliers = points.filter((p) => isOutlier(p.y));
  const xMin = points.length ? Math.min(...points.map((p) => p.x)) : undefined;
  const xMax = points.length ? Math.max(...points.map((p) => p.x)) : undefined;
  const dates = byDate.map((d) => d.date.slice(0, 10));
  const minDate = dates[0] ?? '';
  const maxDate = dates[dates.length - 1] ?? '';
  const scRange = dataRangeOf(allPoints.map((p) => p.y));
  const eqList: EquipmentSummary[] = s?.byEquipment ?? [];
  const eqLabel = (e: EquipmentSummary) => e.label || t('report.equipmentNone');
  const barRange = dataRangeOf([0, ...byDate.map((d) => d.normal + d.high + d.low + d.noNorm)]);
  const scRef = useRef<HTMLDivElement>(null);
  const barRef = useRef<HTMLDivElement>(null);
  const scXRange = dataRangeOf(points.map((p) => p.x));
  const scXOpts = { value: scX, onChange: setScX, dataRange: scXRange };
  useWheelZoom(scRef, scY, setScY, scRange, scXOpts);
  usePan(scRef, scY, setScY, scRange, scXOpts);
  useWheelZoom(barRef, barY, setBarY, barRange);
  usePan(barRef, barY, setBarY, barRange);

  if (item.status === 'error') return <ErrorBox error={{ message: item.error || t('status.error') }} />;
  if (item.status === 'pending' || item.status === 'running') return <div className="sub">{t('report.itemInProgress')}</div>;
  if (!s || s.n == null) return <div className="sub">{t('report.noStats')}</div>;

  const eqCols: Column<EquipmentSummary>[] = [
    { key: 'label', value: (e) => eqLabel(e), title: t('report.equipment'), render: (e) => eqLabel(e) },
    { key: 'n', title: 'N', render: (e) => e.n, align: 'right' },
    { key: 'median', title: t('report.median'), render: (e) => fmt(e.median), align: 'right' },
    { key: 'mean', title: t('report.mean'), render: (e) => fmt(e.mean), align: 'right' },
    { key: 'pctHigh', title: t('report.pctHigh'), render: (e) => <span className="text-bad">{fmt(e.pctHigh, 1)}%</span>, align: 'right' },
    { key: 'pctLow', title: t('report.pctLow'), render: (e) => <span className="text-warning">{fmt(e.pctLow, 1)}%</span>, align: 'right' },
    { key: 'bias', value: (e: EquipmentSummary | AgeGroupStat) => e.biasIndex, title: t('report.biasIndex'), render: (e) => fmt(e.biasIndex, 1), align: 'right' },
    { key: 'diff', value: (e) => e.medianDiff, title: t('report.equipmentMedianDiff'), render: (e) => `${e.medianDiff > 0 ? '+' : ''}${fmt(e.medianDiff)}`, align: 'right' },
    { key: 'diffPct', value: (e) => e.medianDiffPct, title: t('report.equipmentMedianDiffPct'), render: (e) => e.medianDiffPct == null ? '—' : `${e.medianDiffPct > 0 ? '+' : ''}${fmt(e.medianDiffPct, 1)}%`, align: 'right' },
  ];

  const dayCols: Column<DaySummary>[] = [
    { key: 'date', title: t('report.colDate'), render: (d) => <>{fmtDate(d.date)}{d.excluded && <span className="tag-muted ml-2">{t('report.excluded')}</span>}</> },
    { key: 'n', title: 'N', render: (d) => d.n, align: 'right' },
    { key: 'median', title: t('report.median'), render: (d) => fmt(d.median), align: 'right' },
    { key: 'mm', value: (d) => d.movingMedian, title: t('report.movingMedian'), render: (d) => fmt(d.movingMedian), align: 'right' },
    { key: 'mean', title: t('report.mean'), render: (d) => fmt(d.mean), align: 'right' },
    { key: 'min', title: t('report.min'), render: (d) => fmt(d.min), align: 'right' },
    { key: 'max', title: t('report.max'), render: (d) => fmt(d.max), align: 'right' },
    { key: 'normal', title: t('report.normal'), render: (d) => d.normal, align: 'right' },
    { key: 'high', title: t('report.high'), render: (d) => <span className="text-bad">{d.high}</span>, align: 'right' },
    { key: 'low', title: t('report.low'), render: (d) => <span className="text-warning">{d.low}</span>, align: 'right' },
  ];

  return (
    <div className="grid gap-4">
      {!s.sufficient && <div className="tag-low w-fit">{t('report.insufficient')}</div>}
      <HelpBlock items={KPI_HELP.map(([label, key]) => ({ label: label.startsWith('report.') ? t(label) : label, text: t(key) }))} />
      <div className="grid grid-cols-2 md:grid-cols-4 xl:grid-cols-6 gap-3">
        <Kpi label="N" value={s.n} help={t('help.n')} />
        <Kpi label={t('report.median')} help={t('help.median')} value={fmt(s.median)} tone="med" unit={`${t('report.ci95')}: ${fmt(s.medianCi?.[0])} – ${fmt(s.medianCi?.[1])}`} />
        <Kpi label={t('report.mean')} help={t('help.mean')} value={fmt(s.mean)} unit={`SD ${fmt(s.sd)} · CV ${fmt(s.cv, 1)}%`} />
        <Kpi label={t('report.pctHigh')} help={t('help.pctHigh')} value={`${fmt(s.pctHigh, 1)}%`} tone={s.pctHigh > s.pctLow ? 'bad' : undefined} unit={`${s.high} ${t('report.ofN', { n: s.n })}`} />
        <Kpi label={t('report.pctLow')} help={t('help.pctLow')} value={`${fmt(s.pctLow, 1)}%`} tone={s.pctLow > s.pctHigh ? 'warn' : undefined} unit={`${s.low} ${t('report.ofN', { n: s.n })}`} />
        <Kpi label={t('report.biasIndex')} help={t('help.biasIndex')} value={fmt(s.biasIndex, 1)} tone={Math.abs(s.biasIndex) >= 20 ? 'bad' : 'ok'} unit={t('report.biasIndexHint')} />
      </div>
      <div className="grid grid-cols-2 md:grid-cols-4 xl:grid-cols-6 gap-3">
        <Kpi label="Q1 / Q3" help={t('help.q1q3')} value={`${fmt(s.q1)} / ${fmt(s.q3)}`} />
        <Kpi label={t('report.trimmedMean')} help={t('help.trimmedMean')} value={fmt(s.trimmedMean)} />
        <Kpi label={t('report.minMax')} help={t('help.minMax')} value={`${fmt(s.min)} – ${fmt(s.max)}`} />
        <Kpi label={t('report.refRange')} help={t('help.refRange')} value={s.refLow != null || s.refHigh != null ? `${fmt(s.refLow)} – ${fmt(s.refHigh)}` : '—'} />
        <Kpi label={t('report.normMedian')} help={t('help.normMedian')} value={fmt(s.normMedian, 3)} unit={t('report.normMedianHint')} />
        <Kpi label={t('report.noNorm')} help={t('help.noNorm')} value={s.noNorm} />
      </div>
      {s.outlierMethod && s.outlierMethod !== 'none' && (
        <div className="grid grid-cols-2 md:grid-cols-4 xl:grid-cols-6 gap-3">
          <Kpi label={t('report.outlierMethod')} help={t('help.outlierSection')} value={t(`outlierMethod.${s.outlierMethod}`)} />
          <Kpi label={t('report.filteredN')} help={t('help.outlierSection')} value={s.filteredN ?? 0} tone={(s.filteredN ?? 0) > 0 ? 'warn' : undefined} unit={t('report.ofN', { n: s.n + (s.filteredN ?? 0) })} />
          <Kpi label={t('report.filterBounds')} value={s.filterLow != null ? `${fmt(s.filterLow)} – ${fmt(s.filterHigh)}` : '—'} />
        </div>
      )}
      <CollapsibleSection box="panel grid gap-2" titleClass="h2 m-0" title={t('report.flags')} collapsed={col.is('flags')} onToggle={() => col.toggle('flags')}><Flags flags={s.flags} /></CollapsibleSection>
      <div className="grid gap-4 lg:grid-cols-[1.35fr_1fr]">
        <CollapsibleSection box="panel grid gap-2" titleClass="h2 m-0" className="content-start" title={t('report.scatter')} collapsed={col.is('scatter')} onToggle={() => col.toggle('scatter')}>
          <div className="print-hide filter-row mb-2">
            <Field label={t('report.dateFrom')}>
              <input type="date" className="input" min={minDate} max={dateTo || maxDate} value={dateFrom} onChange={(e) => setDateFrom(e.target.value)} />
            </Field>
            <Field label={t('report.dateTo')}>
              <input type="date" className="input" min={dateFrom || minDate} max={maxDate} value={dateTo} onChange={(e) => setDateTo(e.target.value)} />
            </Field>
            {eqList.length > 1 && (
              <Field label={t('report.equipmentFilter')}>
                <select className="input" value={eqFilter} onChange={(e) => setEqFilter(e.target.value)}>
                  <option value="">{t('report.equipmentAll')}</option>
                  {eqList.map((e) => <option key={e.key} value={e.key}>{eqLabel(e)} (N = {e.n})</option>)}
                </select>
              </Field>
            )}
            {(dateFrom || dateTo || scX) && <ActionField><button className="btn-secondary" onClick={() => { setDateFrom(''); setDateTo(''); setScX(null); }}><RotateCcw className="icon-sm" />{t('report.resetRange')}</button></ActionField>}
          </div>
          <div className="text-[0.8571rem] text-muted mb-2">{t('report.zoomHint')} · {t('chart.weekendLegend')}</div>
          <YScaleControls value={scY} onChange={setScY} dataRange={scRange} />
          <RefLinesEditor lines={scLines} onChange={setScLines} />
          <div ref={scRef} style={{ height: 340 }}>
            <ResponsiveContainer>
              <ScatterChart margin={{ top: 10, right: 20, bottom: 10, left: 0 }}>
                <CartesianGrid strokeDasharray="3 3" />
                {weekendAreasTime(scX?.[0] ?? xMin, scX?.[1] ?? xMax)}
                <XAxis dataKey="x" type="number" domain={scX ?? ['dataMin', 'dataMax']} allowDataOverflow={!!scX} tickFormatter={(v) => new Date(v).toLocaleDateString('ru-RU')} />
                <YAxis dataKey="y" type="number" domain={yDomain(scY)} allowDataOverflow={!scY.auto} />
                <Tooltip formatter={(v: number, n: string) => (n === 'x' ? new Date(v).toLocaleDateString('ru-RU') : fmt(v))} />
                <Legend />
                {s.refHigh != null && <ReferenceLine y={s.refHigh} stroke="#d92d20" strokeDasharray="5 4" label={t('report.refHighShort')} />}
                {s.refLow != null && <ReferenceLine y={s.refLow} stroke="#dc6803" strokeDasharray="5 4" label={t('report.refLowShort')} />}
                <ReferenceLine y={s.median} stroke={MEDIAN} strokeWidth={2} label={t('report.median')} />
                <ReferenceLine y={s.mean} stroke="#1570ef" strokeDasharray="2 3" label={t('report.mean')} />
                {renderRefLines(scLines)}
                <Scatter name={t('report.normal')} data={byStatus('normal')} fill="#12b76a" />
                <Scatter name={t('report.high')} data={byStatus('high')} fill="#d92d20" />
                <Scatter name={t('report.low')} data={byStatus('low')} fill="#dc6803" />
                <Scatter name={t('report.noNormShort')} data={byStatus('other')} fill="#98a2b3" />
                {outliers.length > 0 && <Scatter name={t('report.filteredN')} data={outliers} fill="var(--color-surface)" stroke="var(--color-text)" />}
              </ScatterChart>
            </ResponsiveContainer>
          </div>
          {obs.isLoading && <div className="sub">{t('common.loading')}</div>}
        </CollapsibleSection>
        <CollapsibleSection box="panel grid gap-2" titleClass="h2 m-0" className="content-start" title={t('report.byDateChart')} collapsed={col.is('byDate')} onToggle={() => col.toggle('byDate')}>
          <div className="text-[0.8571rem] text-muted mb-2">{t('report.zoomHint')} · {t('chart.weekendLegend')}</div>
          <YScaleControls value={barY} onChange={setBarY} dataRange={barRange} />
          <div ref={barRef} style={{ height: 340 }}>
            <ResponsiveContainer>
              <BarChart data={withWeekend(byDate.map((d) => ({ ...d, label: fmtDate(d.date) })), (d) => d.date)}>
                <CartesianGrid strokeDasharray="3 3" />
                {weekendBars('label')}
                <XAxis dataKey="label" />
                <YAxis allowDecimals={false} domain={yDomain(barY)} allowDataOverflow={!barY.auto} />
                <Tooltip />
                <Legend />
                <Bar dataKey="normal" stackId="a" fill="#12b76a" name={t('report.normal')} />
                <Bar dataKey="high" stackId="a" fill="#d92d20" name={t('report.high')} />
                <Bar dataKey="low" stackId="a" fill="#dc6803" name={t('report.low')} />
                <Bar dataKey="noNorm" stackId="a" fill="#98a2b3" name={t('report.noNormShort')} />
              </BarChart>
            </ResponsiveContainer>
          </div>
        </CollapsibleSection>
      </div>
      {eqList.length > 0 && (
        <CollapsibleSection box="panel grid gap-2" titleClass="h2 m-0" title={t('report.byEquipment')} collapsed={col.is('byEquipment')} onToggle={() => col.toggle('byEquipment')}>
          <div className="text-[0.8571rem] text-muted mb-2">{t('report.byEquipmentHint')}</div>
          <DataTable tableId="report.equipment" columns={eqCols} rows={eqList} rowKey={(e) => e.key} fill={false} maxHeight={320} />
        </CollapsibleSection>
      )}
      {byDate.length >= 3 && <DailyTrend s={s} qcDays={qcq.data?.days} col={col} />}
      <ReportQcPanel r={report} data={qcq.data} error={qcq.error} loading={qcq.isLoading} itemName={item.ageRangeName || t('report.allAges')}
        threshold={qcThr} onThreshold={(v) => { const n = Number(v); if (n > 0 && n <= 100) setQcThr(String(n)); }} />
      <CollapsibleSection box="panel grid gap-2" titleClass="h2 m-0" title={t('report.daysTable')} collapsed={col.is('days')} onToggle={() => col.toggle('days')}>
        <DataTable tableId="report.days" columns={dayCols} rows={byDate} rowKey={(d) => d.date} fill={false} maxHeight={360} />
      </CollapsibleSection>
    </div>
  );
}

export default function ReportDetail() {
  const { id } = useParams();
  const qc = useQueryClient();
  const q = useQuery({
    queryKey: ['report', id],
    queryFn: async () => (await api.get<Report>(`/reports/${id}`)).data,
    refetchInterval: (query) => (['pending', 'running'].includes(query.state.data?.status ?? '') ? 2500 : false),
  });
  const rerun = useMutation({
    mutationFn: async () => api.post(`/reports/${id}/rerun`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['report', id] }),
  });
  const [sel, setSel] = useState<number | null>(null);
  const [recalc, setRecalc] = useState(false);
  const [manual, setManual] = useState<ManualRefs>({});
  const [showManual, setShowManual] = useState(true);
  const [manualOpen, setManualOpen] = useState(false);
  const col = useCollapser('report.collapsed');
  const r = q.data;
  const groupRows = useGroupRows(Number(id), r?.items ?? [], manual, manualOpen && r?.status === 'done');
  const docTitle = r ? (r.title || `${r.testCode} — ${r.testName}`) : '';
  useEffect(() => {
    if (!docTitle) return;
    const prev = document.title;
    // Заголовок вкладки используется браузером как имя PDF-файла при печати.
    document.title = `${docTitle} · ${fmtDate(r?.dateFrom)}—${fmtDate(r?.dateTo)}`;
    return () => { document.title = prev; };
  }, [docTitle, r?.dateFrom, r?.dateTo]);
  useEffect(() => {
    if (r?.items?.length && (sel == null || !r.items.some((i) => i.id === sel))) setSel(r.items[0].id);
  }, [r, sel]);

  if (q.isLoading) return <div className="sub">{t('common.loading')}</div>;
  if (q.error || !r) return <ErrorBox error={q.error ?? new Error(t('error.not_found'))} />;
  const busy = r.status === 'pending' || r.status === 'running';
  const item = r.items?.find((i) => i.id === sel);
  const ag = r.ageGroups;

  const agCols: Column<AgeGroupStat>[] = [
    { key: 'name', title: t('report.ageGroup'), render: (g) => <b>{g.name}</b> },
    { key: 'n', title: 'N', render: (g) => g.n, align: 'right' },
    { key: 'median', title: t('report.median'), render: (g) => fmt(g.median), align: 'right' },
    { key: 'normMedian', title: t('report.normMedian'), render: (g) => fmt(g.normMedian, 3), align: 'right' },
    { key: 'pctHigh', title: t('report.pctHigh'), render: (g) => `${fmt(g.pctHigh, 1)}%`, align: 'right' },
    { key: 'pctLow', title: t('report.pctLow'), render: (g) => `${fmt(g.pctLow, 1)}%`, align: 'right' },
    { key: 'bias', value: (e: EquipmentSummary | AgeGroupStat) => e.biasIndex, title: t('report.biasIndex'), render: (g) => fmt(g.biasIndex, 1), align: 'right' },
    { key: 'p', value: (g) => g.vsRest?.pValue ?? null, title: t('report.pVsRest'), render: (g) => fmtP(g.vsRest?.pValue), align: 'right' },
    { key: 'ps', value: (g) => g.vsRest?.probSuperiority ?? null, title: t('report.probSup'), render: (g) => fmt(g.vsRest?.probSuperiority, 2), align: 'right' },
    { key: 'dir', value: (g) => g.direction, title: t('report.direction'), render: (g) => dirTag(g.direction) },
  ];

  return (
    <>
      <PageHeader
        title={r.title || `${r.testCode} — ${r.testName}`}
        sub={`${r.testCode} ${r.testName} · ${sexLabel(r.sex)} · ${fmtDate(r.dateFrom)} — ${fmtDate(r.dateTo)}${r.equipment ? ` · ${t('reports.equipment')}: ${equipmentLabel(r.equipment)}` : ''} · ${t(`source.${r.source || 'manual'}`)} · ${fmtDateTime(r.createdAt)}`}
        actions={<>
          <Link className="btn-secondary" to={`/compare?a=${r.id}`}><GitCompare className="icon-sm" />{t('report.compareWith')}</Link>
          <Link className="btn-secondary" to={`/trend?test_code=${encodeURIComponent(r.testCode)}&sex=${r.sex}`}><TrendingUp className="icon-sm" />{t('report.toTrend')}</Link>
          <button className="btn-secondary" disabled={busy} onClick={() => window.print()} title={t('report.pdfHint')}><FileDown className="icon-sm" />{t('report.pdf')}</button>
          <button className="btn-secondary" disabled={!r.testId} onClick={() => setRecalc(true)} title={t('report.recalcHint')}><Settings2 className="icon-sm" />{t('report.recalc')}</button>
          <button className="btn" disabled={busy || rerun.isPending} onClick={() => rerun.mutate()}><RefreshCw className="icon-sm" />{t('report.rerun')}</button>
        </>}
      />
      {recalc && <RecalcModal r={r} onClose={() => setRecalc(false)} />}
      <div className="flex items-center gap-3 mb-4"><StatusTag status={r.status} />{busy && <span className="sub">{t('report.inProgress')}</span>}</div>
      <ErrorBox error={rerun.error} />
      {r.error && <ErrorBox error={{ message: r.error }} />}
      <CollapsibleSection box="panel grid gap-2" titleClass="h2 m-0" className="mb-4" title={t('report.overallFlags')} collapsed={col.is('overallFlags')} onToggle={() => col.toggle('overallFlags')}>
        <Flags flags={r.flags} />
      </CollapsibleSection>
      {ag && (ag.groups?.length ?? 0) > 0 && (
        <>
        <CollapsibleSection box="panel grid gap-3" titleClass="h2 m-0" className="mb-4" title={t('report.ageGroupsTitle')}
          collapsed={col.is('ageGroups')} onToggle={() => col.toggle('ageGroups')}
          actions={ag.kruskalWallis && <span className="sub">{t('report.kw', { h: fmt(ag.kruskalWallis.h, 2), df: ag.kruskalWallis.df, p: fmtP(ag.kruskalWallis.pValue) })}</span>}>
          <p className="sub m-0">{t('report.ageGroupsHint')}</p>
          <HelpBlock helpKey="help.ageGroups" title={t('help.ageGroupsTitle')} />
          <DataTable tableId="report.ageGroups" columns={agCols} rows={ag.groups ?? []} rowKey={(g) => g.code} fill={false} maxHeight={320} />
          <Flags flags={ag.flags} emptyOk={false} />
        </CollapsibleSection>
        {(ag.groups?.length ?? 0) >= 2 && <AgeGroupsChart col={col} groups={ag.groups!} manual={showManual && groupRows.rows.some((g) => g.manual) ? groupRows.rows : undefined} />}
        {r.status === 'done' && <ManualRefPanel rows={groupRows.rows} loading={groupRows.loading} manual={manual} onChange={setManual} showOnChart={showManual} onShowOnChart={setShowManual} onOpen={() => setManualOpen(true)} />}
        </>
      )}
      {r.items && r.items.length > 0 && (
        <>
          <div className="flex gap-2 flex-wrap mb-4">
            {r.items.map((i) => (
              <button key={i.id} onClick={() => setSel(i.id)}
                className={`rounded-[9px] px-3 py-2 text-[0.9286rem] border ${sel === i.id ? 'border-brand bg-primary-soft text-primary-strong font-semibold' : 'border-line bg-surface'}`}>
                {i.ageRangeName || t('report.allAges')} <span className="text-muted">({i.ageFrom}–{i.ageTo}) · N={i.n}</span>{' '}
                <StatusTag status={i.status} />
              </button>
            ))}
          </div>
          {item && <ItemView key={item.id} report={r} item={item} col={col} />}
        </>
      )}
    </>
  );
}
