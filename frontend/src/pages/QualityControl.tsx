import { ReactNode, useMemo, useRef, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { useMutation, useQuery } from '@tanstack/react-query';
import {
  CartesianGrid, ComposedChart, Legend, Line, ReferenceLine, ResponsiveContainer, Scatter, Tooltip, XAxis, YAxis,
} from 'recharts';
import { Download, Info, RotateCcw } from 'lucide-react';
import { api } from '../lib/api';
import type { MonitoringEvent, QcPoint, QcRulesResponse, QcStatus, QcSummaryRow, QcTest, WestgardRule } from '../lib/types';
import { t } from '../i18n';
import { fmt, fmtDate, fmtDateTime, fmtSigned, isoDate } from '../lib/format';
import { useIsAdmin } from '../lib/hooks';
import { CollapsibleSection, useCollapsed } from '../components/Collapsible';
import { SearchableTestSelect } from '../components/Pickers';
import DataTable, { Column } from '../components/DataTable';
import { ErrorBox, Field, HelpBlock, PageHeader } from '../components/ui';
import { weekendAreasTime } from '../components/Weekends';
import { dataRangeOf, defaultYScale, usePan, useWheelZoom, XDomain, YScale } from '../components/ChartControls';
import { eventColor, eventTypeText, eventX, QcEventsRegistry, ReasonModal, reasonText, RemovedPointsTable, useQcEvents } from './QcJournal';

/** Цвета уровней контроля (1, 2, 3 …) и статусов. */
const LEVEL_COLORS = ['#1570ef', '#7847c7', '#0e9384', '#dc6803', '#c11574'];
const levelColor = (l: number) => LEVEL_COLORS[(Math.max(1, l) - 1) % LEVEL_COLORS.length];
const S = { warn: '#f79009', reject: '#d92d20', removed: '#98a2b3', mean: '#344054', sd1: '#d0d5dd', sd2: '#fdb022', sd3: '#f04438', series: '#7847c7' };
const DAY = 86_400_000;

const daysAgo = (n: number) => { const d = new Date(); d.setDate(d.getDate() - n); return isoDate(d); };
const dayMs = (s: string) => new Date(`${s.slice(0, 10)}T00:00:00`).getTime();
const levelText = (l: number) => t('qc.level', { n: l });
const statusTag = (s: QcStatus) => (s === 'reject' ? 'tag-high' : s === 'warning' ? 'tag-low' : s === 'ok' ? 'tag-ok' : 'tag-muted');
const statusText = (s: QcStatus) => t(`qc.status_${s}`);
const ruleCond = (c: string) => t(`qc.rule_${c}_cond`);
const ruleHelp = (c: string) => t(`qc.rule_${c}_help`);
const eqKey = (p: { equipmentId: number }) => String(p.equipmentId);

/** Значок «?» с пояснением правила. */
function RuleHint({ code }: { code: string }) {
  const text = `${code}: ${ruleCond(code)}. ${ruleHelp(code)}`;
  return <span title={text} aria-label={text} className="inline-flex text-muted cursor-help"><Info className="w-3 h-3" /></span>;
}

function RuleTags({ codes, levels }: { codes: string[]; levels: Record<string, string> }) {
  if (!codes.length) return <span className="text-muted">—</span>;
  return (
    <span className="inline-flex gap-1 whitespace-nowrap">
      {codes.map((c) => (
        <span key={c} className={`${levels[c] === 'reject' ? 'tag-high' : 'tag-low'} inline-flex items-center gap-1`}>{c}<RuleHint code={c} /></span>
      ))}
    </span>
  );
}

type ChartPoint = QcPoint & { x: number; y: number | null };

/** Маркер точки: цвет уровня; нарушение — обводка цветом уровня правила; исключённая — серый полый кружок. */
function QcDot(props: { cx?: number; cy?: number; payload?: ChartPoint }) {
  const { cx, cy, payload: p } = props;
  if (cx == null || cy == null || !p || !Number.isFinite(cy)) return null;
  if (p.removed) return <circle cx={cx} cy={cy} r={4} fill="#fff" fillOpacity={0.01} stroke={p.removeReason ? S.removed : S.warn} strokeWidth={1.5} style={{ cursor: 'pointer' }} />;
  const c = levelColor(p.levelRank);
  if (p.status === 'reject' || p.status === 'warning') {
    const ring = p.status === 'reject' ? S.reject : S.warn;
    return (
      <g>
        <circle cx={cx} cy={cy} r={7} fill="none" stroke={ring} strokeWidth={2} />
        <circle cx={cx} cy={cy} r={4} fill={c} />
      </g>
    );
  }
  return <circle cx={cx} cy={cy} r={3.5} fill={c} />;
}

function QcTooltip({ active, payload, levels }: { active?: boolean; payload?: { payload: ChartPoint }[]; levels: Record<string, string> }) {
  if (!active || !payload?.length) return null;
  const p = payload[0].payload;
  if (p.pointId == null) return null;
  return (
    <div className="card px-3 py-2 text-[0.8571rem] grid gap-0.5 shadow">
      <b>{fmtDateTime(p.measureDate)}</b>
      <span>{p.equipmentName} · {levelText(p.levelRank)}</span>
      <span>{t('qc.colValue')}: <b>{fmt(p.value, 4)}</b>{p.z != null && <> · z = <b>{fmtSigned(p.z, 2)}</b></>}</span>
      {p.targetMean != null && <span>{t('qc.colTarget')}: {fmt(p.targetMean, 4)} ± {fmt(p.targetSd, 4)}</span>}
      <span className="text-muted">{t('qc.colSeries')}: {p.seriesName || p.seriesId}</span>
      {p.removed && <span className="text-muted">{t('qc.removedPoint')}</span>}
      {p.removed && (
        <span>{t('qc.reason')}: {p.removeReason ? <b>{reasonText(p.removeReason)}</b> : <span className="text-warning">{t('qc.reasonNone')}</span>}
          {p.removeComment ? ` — ${p.removeComment}` : ''}</span>
      )}
      {p.removed && <span className="text-muted text-[0.7857rem]">{t('qc.reasonClickHint')}</span>}
      {p.violations.length > 0 && <span>{t('qc.colRules')}: <RuleTags codes={p.violations} levels={levels} /></span>}
    </div>
  );
}

/** Вертикальные линии смены серии (лота) контроля: первая точка новой серии по уровню. */
function seriesChanges(pts: QcPoint[]) {
  const last = new Map<number, number>();
  const out: { x: number; label: string; key: string; position: 'insideTopLeft' | 'insideTopRight'; dy: number }[] = [];
  for (const p of pts) {
    const prev = last.get(p.levelRank);
    if (prev != null && prev !== p.seriesId) {
      // Подписи соседних линий чередуются слева/справа и по высоте, чтобы не накладывались
      const i = out.length;
      out.push({
        x: new Date(p.measureDate).getTime(), label: `${levelText(p.levelRank)}: ${p.seriesName || p.seriesId}`, key: `${p.levelRank}-${p.pointId}`,
        position: i % 2 === 0 ? 'insideTopLeft' : 'insideTopRight', dy: (Math.floor(i / 2) % 3) * 12,
      });
    }
    last.set(p.levelRank, p.seriesId);
  }
  return out;
}

const xDomain = (from: string, to: string): [number, number] => [dayMs(from), dayMs(to) + DAY];

/** Масштаб графика: колесо — приближение/отдаление по X и Y, перетаскивание — сдвиг; сброс — к исходному виду. */
function useChartZoom(x0: number, x1: number, yRange?: [number, number]) {
  const ref = useRef<HTMLDivElement>(null);
  const [x, setX] = useState<XDomain>(null);
  const [y, setY] = useState<YScale>(defaultYScale);
  // Отдаление не дальше исходного вида: диапазон шире исходного — возврат к нему.
  const clampX = (d: XDomain) => setX(d && d[1] - d[0] < x1 - x0 ? d : null);
  const clampY = (v: YScale) => {
    if (!v.auto && yRange && Number(v.max) - Number(v.min) >= yRange[1] - yRange[0]) setY(defaultYScale);
    else setY(v);
  };
  const xOpts = { value: x, onChange: clampX, dataRange: [x0, x1] as [number, number] };
  useWheelZoom(ref, y, clampY, yRange, xOpts);
  usePan(ref, y, clampY, yRange, xOpts);
  const zoomed = x != null || !y.auto;
  const yDom = (fallback: [number, number] | ['auto', 'auto']): [number | string, number | string] =>
    (y.auto ? fallback : [Number(y.min), Number(y.max)]);
  return { ref, xDom: (x ?? [x0, x1]) as [number, number], yDom, zoomed, yAuto: y.auto, reset: () => { setX(null); setY(defaultYScale); } };
}

/** Строка над графиком: подсказка о масштабе и кнопка сброса. */
function ZoomBar({ zoomed, reset, title }: { zoomed: boolean; reset: () => void; title?: ReactNode }) {
  return (
    <div className="flex items-center gap-2 flex-wrap min-h-[28px]">
      {title}
      <span className="text-[0.7857rem] text-muted ml-auto">{t('qc.zoomHint')}</span>
      <button type="button" className="btn-secondary h-[26px] px-2 text-[0.8571rem]" disabled={!zoomed} onClick={reset}>
        <RotateCcw className="w-3 h-3" />{t('qc.zoomReset')}
      </button>
    </div>
  );
}

/** Вертикальные линии событий реестра (калибровка, смена лота, ремонт …). */
function eventLines(events: MonitoringEvent[]) {
  return events.map((e, i) => (
    <ReferenceLine key={`ev${e.id}`} x={eventX(e)} stroke={eventColor(e.eventType)} strokeWidth={1.5} strokeDasharray="5 2"
      label={{
        value: `◆ ${eventTypeText(e.eventType)}${e.lot ? ` (${e.lot})` : ''}`, position: i % 2 === 0 ? 'insideBottomLeft' : 'insideBottomRight',
        dy: -(Math.floor(i / 2) % 3) * 12, fontSize: 10, fill: eventColor(e.eventType),
      }} />
  ));
}

interface ChartProps {
  pts: QcPoint[]; from: string; to: string; levels: Record<string, string>;
  events: MonitoringEvent[]; onPick: (p: QcPoint) => void;
}
/** Клик по точке графика: payload точки передаётся наружу (причина исключения). */
const pickHandler = (onPick: (p: QcPoint) => void) => (d: unknown) => {
  const p = (d as { payload?: ChartPoint })?.payload;
  if (p && p.pointId != null && p.removed) onPick(p);
};

/** График Леви-Дженнингса в z-шкале: выбранные уровни прибора на одной оси, линии 0, ±1, ±2, ±3 SD. */
function ZChart({ pts, from, to, levels, events, onPick }: ChartProps) {
  const lvls = [...new Set(pts.map((p) => p.levelRank))].sort((a, b) => a - b);
  const data = (l: number): ChartPoint[] => pts.filter((p) => p.levelRank === l)
    .map((p) => ({ ...p, x: new Date(p.measureDate).getTime(), y: p.removed ? removedZ(p) : p.z }))
    .filter((p) => p.y != null);
  const maxAbs = Math.max(4, ...pts.map((p) => Math.abs((p.removed ? removedZ(p) : p.z) ?? 0)));
  const lim = Math.ceil(maxAbs);
  const [x0, x1] = xDomain(from, to);
  const z = useChartZoom(x0, x1, [-lim, lim]);
  return (
    <div className="grid gap-1">
      <ZoomBar zoomed={z.zoomed} reset={z.reset} />
      <div ref={z.ref} style={{ height: 320 }}>
        <ResponsiveContainer>
          <ComposedChart margin={{ top: 14, right: 20, bottom: 0, left: 0 }}>
            <CartesianGrid strokeDasharray="3 3" />
            {weekendAreasTime(z.xDom[0], z.xDom[1], false)}
            <XAxis dataKey="x" type="number" scale="time" domain={z.xDom} allowDataOverflow tickFormatter={tickFmt(z.xDom)} fontSize={11} minTickGap={24} />
            <YAxis dataKey="y" type="number" domain={z.yDom([-lim, lim])} allowDataOverflow fontSize={11}
              {...(z.yAuto ? { tickCount: 2 * lim + 1, allowDecimals: false } : {})} />
            <Tooltip content={<QcTooltip levels={levels} />} cursor={{ strokeDasharray: '3 3' }} />
            <ReferenceLine y={0} stroke={S.mean} />
            {[1, -1].map((v) => <ReferenceLine key={`s1${v}`} y={v} stroke={S.sd1} strokeDasharray="4 4" />)}
            {[2, -2].map((v) => <ReferenceLine key={`s2${v}`} y={v} stroke={S.sd2} strokeDasharray="6 3" />)}
            {[3, -3].map((v) => <ReferenceLine key={`s3${v}`} y={v} stroke={S.sd3} strokeDasharray="6 3" />)}
            {seriesChanges(pts).map((c) => (
              <ReferenceLine key={c.key} x={c.x} stroke={S.series} strokeDasharray="2 3"
                label={{ value: c.label, position: c.position, dy: c.dy, fontSize: 10, fill: S.series }} />
            ))}
            {eventLines(events)}
            {lvls.map((l) => (
              <Scatter key={l} name={levelText(l)} data={data(l)} dataKey="y" fill={levelColor(l)} isAnimationActive={false}
                line={{ stroke: levelColor(l), strokeWidth: 1, strokeOpacity: 0.5 }} shape={<QcDot />} onClick={pickHandler(onPick)} />
            ))}
            <Legend wrapperStyle={{ fontSize: 12 }} />
          </ComposedChart>
        </ResponsiveContainer>
      </div>
    </div>
  );
}

/** Подписи оси времени: при приближении до 3 суток и меньше — с часами. */
const tickFmt = (d: [number, number]) => (v: number) => {
  const dt = new Date(v);
  return d[1] - d[0] <= 3 * DAY ? `${fmtDate(isoDate(dt))} ${String(dt.getHours()).padStart(2, '0')}:${String(dt.getMinutes()).padStart(2, '0')}` : fmtDate(isoDate(dt));
};

/** z исключённой точки — только для отображения (в правилах не участвует). */
function removedZ(p: QcPoint): number | null {
  if (p.targetMean != null && p.targetSd != null && p.targetSd > 0) return (p.value - p.targetMean) / p.targetSd;
  return p.zScore;
}

/** График Леви-Дженнингса в единицах измерения для одного уровня: цель и ±2/±3 SD ступенькой (меняются со сменой серии). */
function ValueChart({ pts, from, to, levels, events, onPick, title, bare }: ChartProps & { title: ReactNode; /** без линий цели и SD */ bare?: boolean }) {
  const data = pts.map((p) => {
    const m = p.targetMean, sd = p.targetSd;
    const ok = !bare && m != null && sd != null;
    return {
      ...p, x: new Date(p.measureDate).getTime(), y: p.value,
      m: bare ? null : m, p2: ok ? m! + 2 * sd! : null, m2: ok ? m! - 2 * sd! : null, p3: ok ? m! + 3 * sd! : null, m3: ok ? m! - 3 * sd! : null,
    };
  });
  const [x0, x1] = xDomain(from, to);
  const range = dataRangeOf(data.flatMap((d) => [d.y, d.p3, d.m3]));
  const pad = range ? (range[1] - range[0]) * 0.05 || Math.abs(range[0]) * 0.05 || 1 : 0;
  const z = useChartZoom(x0, x1, range ? [range[0] - pad, range[1] + pad] : undefined);
  const lvl = pts[0]?.levelRank ?? 1;
  return (
    <div className="grid gap-1">
      <ZoomBar zoomed={z.zoomed} reset={z.reset} title={title} />
      <div ref={z.ref} style={{ height: 270 }}>
        <ResponsiveContainer>
          <ComposedChart data={data} margin={{ top: 14, right: 20, bottom: 0, left: 0 }}>
            <CartesianGrid strokeDasharray="3 3" />
            {weekendAreasTime(z.xDom[0], z.xDom[1], false)}
            <XAxis dataKey="x" type="number" scale="time" domain={z.xDom} allowDataOverflow tickFormatter={tickFmt(z.xDom)} fontSize={11} minTickGap={24} />
            <YAxis type="number" domain={z.yDom(['auto', 'auto'])} allowDataOverflow fontSize={11} />
            <Tooltip content={<QcTooltip levels={levels} />} cursor={{ strokeDasharray: '3 3' }} />
            {!bare && <Line dataKey="m" type="stepAfter" stroke={S.mean} dot={false} isAnimationActive={false} name={t('qc.lineTarget')} connectNulls />}
            {!bare && <Line dataKey="p2" type="stepAfter" stroke={S.sd2} strokeDasharray="6 3" dot={false} isAnimationActive={false} name="±2 SD" connectNulls />}
            {!bare && <Line dataKey="m2" type="stepAfter" stroke={S.sd2} strokeDasharray="6 3" dot={false} isAnimationActive={false} legendType="none" connectNulls />}
            {!bare && <Line dataKey="p3" type="stepAfter" stroke={S.sd3} strokeDasharray="6 3" dot={false} isAnimationActive={false} name="±3 SD" connectNulls />}
            {!bare && <Line dataKey="m3" type="stepAfter" stroke={S.sd3} strokeDasharray="6 3" dot={false} isAnimationActive={false} legendType="none" connectNulls />}
            {seriesChanges(pts).map((c) => (
              <ReferenceLine key={c.key} x={c.x} stroke={S.series} strokeDasharray="2 3"
                label={{ value: c.label, position: c.position, dy: c.dy, fontSize: 10, fill: S.series }} />
            ))}
            {eventLines(events)}
            <Scatter dataKey="y" name={levelText(lvl)} fill={levelColor(lvl)} isAnimationActive={false} shape={<QcDot />} onClick={pickHandler(onPick)} />
            <Legend wrapperStyle={{ fontSize: 12 }} />
          </ComposedChart>
        </ResponsiveContainer>
      </div>
    </div>
  );
}

/** Контроль без цели: только значения уровня во времени, без z-шкалы и линий цели/SD. */
function SimpleValueChart(props: ChartProps & { title: ReactNode }) {
  return <ValueChart {...props} bare />;
}

/** Серия (контрольный материал) на приборе: уровни одного материала имеют разные seriesId, но общее название. */
interface QcSeriesGroup {
  key: string; name: string; pts: QcPoint[]; lvls: number[];
  start: string | null; end: string | null; archived: boolean; noTarget: boolean;
  /** Цель и SD по уровню — по последней точке уровня. */
  targets: { lvl: number; mean: number | null; sd: number | null }[];
}
const seriesKey = (p: QcPoint) => p.seriesName?.trim() || `#${p.seriesId}`;

/**
 * Группировка точек прибора по материалам (сериям).
 * Архивность определяется по полю Active (seriesActive) из ЛИС: 0 → архивная, 1 → действующая;
 * SeriesEnd — дата последнего измерения в серии, для определения архивности не используется.
 * Старые точки без поля Active (null) считаются действующими до повторной загрузки из ЛИС.
 */
function groupSeries(pts: QcPoint[], includeArchived: boolean): { groups: QcSeriesGroup[]; archivedCount: number } {
  // Для каждого seriesId берём признак Active с самой свежей точки, где он заполнен
  // (если серию перевели в архив позже, более ранние точки в БД могли ещё хранить true).
  const seriesActiveById = new Map<number, boolean>();
  for (const p of pts) {
    if (p.seriesActive != null) seriesActiveById.set(p.seriesId, p.seriesActive);
  }
  const isArchPt = (p: QcPoint) => seriesActiveById.get(p.seriesId) === false;
  const archivedSeriesIds = new Set<number>();
  for (const [sid, act] of seriesActiveById) {
    if (!act) archivedSeriesIds.add(sid);
  }
  const filtered = includeArchived ? pts : pts.filter((p) => !isArchPt(p));
  const m = new Map<string, QcPoint[]>();
  for (const p of filtered) {
    const k = seriesKey(p);
    if (!m.has(k)) m.set(k, []);
    m.get(k)!.push(p);
  }
  const groups: QcSeriesGroup[] = [...m.entries()].map(([key, gp]) => {
    const lvls = [...new Set(gp.map((p) => p.levelRank))].sort((a, b) => a - b);
    const starts = gp.map((p) => p.seriesStart).filter((x): x is string => !!x).sort();
    const ends = gp.map((p) => p.seriesEnd).filter((x): x is string => !!x).sort();
    const archived = gp.every(isArchPt);
    return {
      key, name: gp[0].seriesName?.trim() || String(gp[0].seriesId), pts: gp, lvls,
      start: starts[0] ?? null, end: ends[ends.length - 1] ?? null, archived,
      noTarget: gp.every((p) => p.targetMean == null),
      targets: lvls.map((l) => {
        const last = [...gp].reverse().find((p) => p.levelRank === l);
        return { lvl: l, mean: last?.targetMean ?? null, sd: last?.targetSd ?? null };
      }),
    };
  });
  const byOrder = (a: QcSeriesGroup, b: QcSeriesGroup) => {
    if (a.archived !== b.archived) return a.archived ? 1 : -1;
    return (b.pts[b.pts.length - 1]?.measureDate ?? '').localeCompare(a.pts[a.pts.length - 1]?.measureDate ?? '');
  };
  return { groups: groups.sort(byOrder), archivedCount: archivedSeriesIds.size };
}

const seriesRange = (g: QcSeriesGroup) => {
  const s = g.start ? fmtDate(g.start.slice(0, 10)) : '', e = g.end ? fmtDate(g.end.slice(0, 10)) : '';
  if (s && e) return t('qc.seriesDateRange', { start: s, end: e });
  if (s) return t('qc.seriesDateFrom', { start: s });
  if (e) return t('qc.seriesDateTo', { end: e });
  return '';
};

/** Блок одной серии: заголовок (название, даты, цели по уровням), панель и графики только по точкам серии. */
function SeriesBlock({ g, archived, mode, onMode, hidden, onToggle, showEvents, onEvents, evs, from, to, levels, onPick }: {
  g: QcSeriesGroup; archived: boolean; mode: 'z' | 'value'; onMode: (m: 'z' | 'value') => void; hidden: Set<number>; onToggle: (l: number) => void;
  showEvents: boolean; onEvents: (v: boolean) => void; evs: MonitoringEvent[]; from: string; to: string;
  levels: Record<string, string>; onPick: (p: QcPoint) => void;
}) {
  const vis = g.pts.filter((p) => !hidden.has(p.levelRank));
  const shownEvs = showEvents ? evs : [];
  const shownLvls = g.lvls.filter((l) => !hidden.has(l));
  const range = seriesRange(g);
  return (
    <div className={`grid gap-2 rounded-[12px] border p-3 ${archived ? 'border-dashed border-line bg-subtle' : 'border-line'}`}>
      <div className="flex items-center gap-2 flex-wrap">
        <h3 className="font-semibold m-0 break-words">{g.name}</h3>
        <span className={archived ? 'tag-muted' : 'tag-ok'}>{t(archived ? 'qc.seriesArchive' : 'qc.seriesActive')}</span>
        {g.noTarget && <span className="tag-info" title={t('qc.seriesNoTargetHint')}>{t('qc.seriesNoTarget')}</span>}
        {range && <span className="text-[0.8571rem] text-muted">{range}</span>}
      </div>
      {!g.noTarget && (
        <div className="flex gap-x-4 gap-y-1 flex-wrap text-[0.8571rem]">
          {g.targets.map((x) => (
            <span key={x.lvl} className="inline-flex items-center gap-1.5">
              <span className="inline-block w-2.5 h-2.5 rounded-full" style={{ background: levelColor(x.lvl) }} />
              {levelText(x.lvl)}: {x.mean == null ? <span className="text-muted">{t('qc.seriesNoTargetLevel')}</span>
                : t('qc.seriesTargetInfo', { mean: fmt(x.mean, 4), sd: fmt(x.sd, 4) })}
            </span>
          ))}
        </div>
      )}
      <ChartToolbar mode={g.noTarget ? undefined : mode} onMode={onMode} lvls={g.lvls} hidden={hidden} onToggle={onToggle}
        showEvents={showEvents} onEvents={onEvents} eventsN={evs.length} />
      {vis.length === 0 ? <div className="text-muted py-6 text-center">{t('qc.allLevelsHidden')}</div>
        : g.noTarget ? shownLvls.map((l) => (
          <SimpleValueChart key={l} title={<h4 className="font-semibold m-0">{levelText(l)}</h4>}
            pts={g.pts.filter((p) => p.levelRank === l)} from={from} to={to} levels={levels} events={shownEvs} onPick={onPick} />
        )) : mode === 'z'
          ? <ZChart pts={vis} from={from} to={to} levels={levels} events={shownEvs} onPick={onPick} />
          : shownLvls.map((l) => (
            <ValueChart key={l} title={<h4 className="font-semibold m-0">{levelText(l)}</h4>}
              pts={g.pts.filter((p) => p.levelRank === l)} from={from} to={to} levels={levels} events={shownEvs} onPick={onPick} />
          ))}
      <span className="text-[0.8571rem] text-muted">{t('qc.chartCount', { n: g.pts.filter((p) => !p.removed).length, removed: g.pts.filter((p) => p.removed).length })}</span>
    </div>
  );
}

/** Панель управления графиками серии: шкала (только при наличии цели), уровни, события. */
function ChartToolbar({ mode, onMode, lvls, hidden, onToggle, showEvents, onEvents, eventsN }: {
  mode?: 'z' | 'value'; onMode: (m: 'z' | 'value') => void; lvls: number[]; hidden: Set<number>; onToggle: (l: number) => void;
  showEvents: boolean; onEvents: (v: boolean) => void; eventsN: number;
}) {
  return (
    <div className="flex items-center gap-3 flex-wrap">
      {mode && (
        <div className="inline-flex rounded-[9px] border border-line overflow-hidden" role="group" aria-label={t('qc.modeLabel')}>
          {(['z', 'value'] as const).map((m) => (
            <button key={m} type="button" className={`px-3 h-[30px] text-[0.9286rem] ${mode === m ? 'bg-primary-soft text-primary-strong font-medium' : 'text-muted'}`}
              onClick={() => onMode(m)}>{t(`qc.mode_${m}`)}</button>
          ))}
        </div>
      )}
      <span className="text-[0.8571rem] text-muted">{t('qc.levelsLabel')}:</span>
      {lvls.map((l) => {
        const on = !hidden.has(l);
        return (
          <button key={l} type="button" aria-pressed={on} onClick={() => onToggle(l)}
            className={`inline-flex items-center gap-1.5 rounded-[20px] border px-2.5 h-[26px] text-[0.8571rem] ${on ? 'border-line text-ink' : 'border-dashed border-line text-muted line-through'}`}>
            <span className="inline-block w-2.5 h-2.5 rounded-full" style={{ background: on ? levelColor(l) : S.removed }} />{levelText(l)}
          </button>
        );
      })}
      <label className="check-control ml-auto">
        <input type="checkbox" checked={showEvents} onChange={(e) => onEvents(e.target.checked)} />
        <span>{t('qc.showEvents', { n: eventsN })}</span>
      </label>
    </div>
  );
}

export default function QualityControl() {
  const isAdmin = useIsAdmin();
  const [sp, setSp] = useSearchParams();
  const set = (k: string, v: string) => { const n = new URLSearchParams(sp); if (v) n.set(k, v); else n.delete(k); setSp(n, { replace: true }); };
  const from = sp.get('from') || daysAgo(30);
  const to = sp.get('to') || isoDate(new Date());
  const eq = sp.get('eq') || '';
  const mode = sp.get('mode') === 'value' ? 'value' : 'z';
  const showEvents = sp.get('ev') !== '0';
  // Скрытые уровни и шкала — по серии (ключ «прибор|серия»); шкала по умолчанию — из адреса страницы
  const [hiddenLv, setHiddenLv] = useState<Record<string, number[]>>({});
  const toggleLv = (sk: string, l: number) => setHiddenLv((h) => {
    const cur = h[sk] ?? [];
    return { ...h, [sk]: cur.includes(l) ? cur.filter((x) => x !== l) : [...cur, l] };
  });
  const [seriesMode, setSeriesMode] = useState<Record<string, 'z' | 'value'>>({});
  const [showArchived, setShowArchived] = useState<Set<string>>(new Set());
  const toggleArchived = (k: string) => setShowArchived((h) => { const n = new Set(h); if (n.has(k)) n.delete(k); else n.add(k); return n; });
  const [picked, setPicked] = useState<QcPoint | null>(null);
  const [isCollapsed, toggleBlock] = useCollapsed('qc.collapsed');

  const tests = useQuery({ queryKey: ['qc-tests'], queryFn: async () => (await api.get<QcTest[]>('/qc/tests')).data ?? [] });
  const test = sp.get('test') || tests.data?.[0]?.testCode || '';
  const curAliases = tests.data?.find((x) => x.testCode === test)?.qcAliases ?? [];
  const rulesQ = useQuery({ queryKey: ['qc-rules'], queryFn: async () => (await api.get<QcRulesResponse>('/qc/rules')).data });
  const rules: WestgardRule[] = rulesQ.data?.rules ?? [];
  const levels = useMemo(() => Object.fromEntries(rules.map((r) => [r.code, r.level])), [rules]);
  const params = { test_code: test, from, to };
  const points = useQuery({
    queryKey: ['qc-points', params], enabled: !!test,
    queryFn: async () => (await api.get<QcPoint[]>('/qc/points', { params })).data ?? [],
  });
  const summary = useQuery({
    queryKey: ['qc-summary', params], enabled: !!test,
    queryFn: async () => (await api.get<QcSummaryRow[]>('/qc/summary', { params })).data ?? [],
  });
  const events = useQcEvents(test, from, to);
  const [collectMsg, setCollectMsg] = useState('');
  const collect = useMutation({
    mutationFn: async () => (await api.post<{ days: number }>('/qc/collect', { from, to, testCode: test })).data,
    onSuccess: (d) => setCollectMsg(t('qc.collectStarted', { days: d.days })),
  });

  const equipments = useMemo(() => {
    const m = new Map<string, string>();
    for (const r of summary.data ?? []) m.set(eqKey(r), r.equipmentName || String(r.equipmentId));
    return [...m.entries()].sort((a, b) => a[1].localeCompare(b[1]));
  }, [summary.data]);
  const shownPts = useMemo(() => (points.data ?? []).filter((p) => !eq || eqKey(p) === eq), [points.data, eq]);
  const shownRows = useMemo(() => (summary.data ?? []).filter((r) => !eq || eqKey(r) === eq), [summary.data, eq]);
  const byEq = useMemo(() => {
    const m = new Map<string, QcPoint[]>();
    for (const p of shownPts) {
      const k = eqKey(p);
      if (!m.has(k)) m.set(k, []);
      m.get(k)!.push(p);
    }
    return [...m.entries()].sort((a, b) => (a[1][0].equipmentName || '').localeCompare(b[1][0].equipmentName || ''));
  }, [shownPts]);
  const eqName = (id: number) => equipments.find(([k]) => k === String(id))?.[1] ?? `id ${id}`;
  const violated = useMemo(() => [...shownPts].filter((p) => p.violations.length > 0).reverse(), [shownPts]);

  const sumCols: Column<QcSummaryRow>[] = [
    { key: 'eq', title: t('qc.colEquipment'), render: (r) => r.equipmentName || r.equipmentId, value: (r) => r.equipmentName, filterType: 'values' },
    { key: 'lvl', title: t('qc.colLevel'), render: (r) => levelText(r.levelRank), value: (r) => r.levelRank, filterType: 'values' },
    { key: 'n', title: 'N', render: (r) => r.n, value: (r) => r.n, align: 'right', filterType: 'number' },
    { key: 'removed', title: t('qc.colRemoved'), render: (r) => r.removedN || '—', value: (r) => r.removedN, align: 'right', filterType: 'number' },
    { key: 'mean', title: t('qc.colMean'), render: (r) => fmt(r.mean, 4), value: (r) => r.mean, align: 'right', filterType: 'number' },
    { key: 'sd', title: 'SD', render: (r) => fmt(r.sd, 4), value: (r) => r.sd, align: 'right', filterType: 'number' },
    { key: 'cv', title: 'CV, %', render: (r) => fmt(r.cv, 2), value: (r) => r.cv, align: 'right', filterType: 'number' },
    { key: 'target', title: t('qc.colTarget'), render: (r) => (r.targetMean == null ? '—' : `${fmt(r.targetMean, 4)} ± ${fmt(r.targetSd, 4)}`), value: (r) => r.targetMean, align: 'right', filterType: 'number' },
    { key: 'bias', title: t('qc.colBias'), render: (r) => fmtSigned(r.biasPct, 2), value: (r) => r.biasPct, align: 'right', filterType: 'number' },
    { key: 'z', title: t('qc.colMeanZ'), render: (r) => fmtSigned(r.meanZ, 2), value: (r) => r.meanZ, align: 'right', filterType: 'number' },
    { key: 'status', title: t('qc.colStatus'), render: (r) => <span className={statusTag(r.status)}>{statusText(r.status)}</span>, value: (r) => statusText(r.status), filterType: 'values' },
    {
      key: 'viol', title: t('qc.colViolations'), filterType: 'text', value: (r) => Object.keys(r.violations).join(' '),
      render: (r) => (Object.keys(r.violations).length === 0 ? '—' : (
        <span className="inline-flex gap-1 whitespace-nowrap">{Object.entries(r.violations).map(([c, n]) => (
          <span key={c} className={`${levels[c] === 'reject' ? 'tag-high' : 'tag-low'} inline-flex items-center gap-1`}>{c} × {n}<RuleHint code={c} /></span>
        ))}</span>
      )),
    },
    { key: 'last', title: t('qc.colLastViolation'), render: (r) => (r.lastViolation ? `${fmtDate(r.lastViolation)} (${r.lastRules.join(', ')})` : '—'), value: (r) => r.lastViolation, filterType: 'date' },
  ];
  const violCols: Column<QcPoint>[] = [
    { key: 'date', title: t('qc.colDate'), render: (p) => fmtDateTime(p.measureDate), value: (p) => p.measureDay, filterType: 'date' },
    { key: 'eq', title: t('qc.colEquipment'), render: (p) => p.equipmentName, value: (p) => p.equipmentName, filterType: 'values' },
    { key: 'lvl', title: t('qc.colLevel'), render: (p) => levelText(p.levelRank), value: (p) => p.levelRank, filterType: 'values' },
    { key: 'value', title: t('qc.colValue'), render: (p) => fmt(p.value, 4), value: (p) => p.value, align: 'right', filterType: 'number' },
    { key: 'z', title: 'z', render: (p) => fmtSigned(p.z, 2), value: (p) => p.z, align: 'right', filterType: 'number' },
    { key: 'rules', title: t('qc.colRules'), render: (p) => <RuleTags codes={p.violations} levels={levels} />, value: (p) => p.violations.join(' '), filterType: 'text' },
    { key: 'status', title: t('qc.colStatus'), render: (p) => <span className={statusTag(p.status)}>{statusText(p.status)}</span>, value: (p) => statusText(p.status), filterType: 'values' },
    { key: 'series', title: t('qc.colSeries'), render: (p) => p.seriesName || p.seriesId, value: (p) => p.seriesName, filterType: 'values' },
  ];

  const enabledRules = rules.filter((r) => r.enabled);
  const noTests = tests.isSuccess && (tests.data?.length ?? 0) === 0;

  return (
    <>
      <PageHeader title={t('qc.header')} sub={t('qc.sub')}
        actions={isAdmin && test ? (
          <button type="button" className="btn-secondary" disabled={collect.isPending} onClick={() => { setCollectMsg(''); collect.mutate(); }}>
            <Download className="icon-sm" />{t('qc.collect')}
          </button>
        ) : undefined} />
      <ErrorBox error={tests.error || points.error || summary.error || collect.error || rulesQ.error || events.error} />
      {collectMsg && <div className="tag-ok inline-block mb-3">{collectMsg}</div>}
      {noTests ? <div className="card p-5 text-muted">{t('qc.noTests')}</div> : (
        <div className="grid gap-4">
          <div className="card p-4">
            <div className="form-grid grid-cols-1 md:grid-cols-3 xl:grid-cols-5">
              <Field label={t('qc.test')} className="xl:col-span-2"
                hint={curAliases.length ? t('qc.aliasesHint', { codes: curAliases.join(', ') }) : undefined}>
                <SearchableTestSelect value={test}
                  tests={(tests.data ?? []).map((x) => ({ code: x.testCode, name: x.name, suffix: x.points ? '' : t('qc.noPoints') }))}
                  onChange={(code) => { if (!code) return; const n = new URLSearchParams(sp); n.set('test', code); n.delete('eq'); setSp(n, { replace: true }); }} />
              </Field>
              <Field label={t('qc.from')}><input className="input" type="date" value={from} max={to} onChange={(e) => set('from', e.target.value)} /></Field>
              <Field label={t('qc.to')}><input className="input" type="date" value={to} min={from} onChange={(e) => set('to', e.target.value)} /></Field>
              <Field label={t('qc.equipment')}>
                <select className="input" value={eq} onChange={(e) => set('eq', e.target.value)}>
                  <option value="">{t('qc.allEquipment')}</option>
                  {equipments.map(([k, name]) => <option key={k} value={k}>{name}</option>)}
                </select>
              </Field>
            </div>
          </div>

          <HelpBlock title={t('qc.helpTitle')} items={[
            { label: t('qc.helpChartLabel'), text: t('qc.helpChart') },
            ...enabledRules.map((r) => ({ label: `${r.code} — ${t(`qc.level_${r.level}`)}`, text: `${ruleCond(r.code)}. ${ruleHelp(r.code)}` })),
            { label: t('qc.helpRemovedLabel'), text: t('qc.helpRemoved') },
          ]} />

          <CollapsibleSection title={t('qc.summaryTitle')} collapsed={isCollapsed('summary')} onToggle={() => toggleBlock('summary')}>
            <DataTable tableId="qc.summary" columns={sumCols} rows={shownRows} rowKey={(r) => `${r.equipmentId}-${r.levelRank}`}
              loading={summary.isLoading} empty={t('qc.noData')} fill={false} maxHeight={320} />
          </CollapsibleSection>

          {byEq.map(([k, pts]) => {
            const showArch = showArchived.has(k);
            const { groups, archivedCount } = groupSeries(pts, showArch);
            const evs = (events.data ?? []).filter((e) => e.equipmentId == null || String(e.equipmentId) === k);
            const block = (g: QcSeriesGroup) => {
              const sk = `${k}|${g.key}`;
              return (
                <SeriesBlock key={sk} g={g} archived={g.archived} mode={seriesMode[sk] ?? mode} onMode={(m) => setSeriesMode((x) => ({ ...x, [sk]: m }))}
                  hidden={new Set(hiddenLv[sk] ?? [])} onToggle={(l) => toggleLv(sk, l)}
                  showEvents={showEvents} onEvents={(v) => set('ev', v ? '' : '0')} evs={evs} from={from} to={to} levels={levels} onPick={setPicked} />
              );
            };
            return (
              <CollapsibleSection key={k} title={t('qc.chartTitle', { name: pts[0].equipmentName || k })}
                collapsed={isCollapsed(`chart.${k}`)} onToggle={() => toggleBlock(`chart.${k}`)}
                actions={archivedCount > 0 ? (
                  <button type="button" className="btn-secondary btn-sm" aria-expanded={showArch} onClick={() => toggleArchived(k)}>
                    {showArch ? t('qc.hideArchived') : t('qc.showArchived', { n: archivedCount })}
                  </button>
                ) : undefined}>
                {groups.length === 0 ? <div className="text-muted py-4 text-center">{t('qc.noData')}</div> : groups.map(block)}
                <span className="text-[0.8571rem] text-muted">{t('qc.chartCount', { n: pts.filter((p) => !p.removed).length, removed: pts.filter((p) => p.removed).length })}</span>
              </CollapsibleSection>
            );
          })}
          {!points.isLoading && test && byEq.length === 0 && <div className="card p-5 text-muted">{t('qc.noData')}</div>}

          <CollapsibleSection title={t('qc.violationsTitle')} collapsed={isCollapsed('violations')} onToggle={() => toggleBlock('violations')}>
            <DataTable tableId="qc.violations" columns={violCols} rows={violated} rowKey={(p) => p.pointId}
              loading={points.isLoading} empty={t('qc.noViolations')} pageSize={30} />
          </CollapsibleSection>

          <RemovedPointsTable points={shownPts} loading={points.isLoading} onEdit={setPicked}
            collapsed={isCollapsed('removed')} onToggle={() => toggleBlock('removed')} />

          <QcEventsRegistry test={test} events={events.data ?? []} loading={events.isLoading} equipments={equipments} eq={eq} eqName={eqName}
            collapsed={isCollapsed('events')} onToggle={() => toggleBlock('events')} />
          {picked && <ReasonModal point={picked} onClose={() => setPicked(null)} />}
        </div>
      )}
    </>
  );
}
