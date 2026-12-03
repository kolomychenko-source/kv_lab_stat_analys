import { useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { useMutation, useQuery } from '@tanstack/react-query';
import {
  CartesianGrid, ComposedChart, Legend, Line, ReferenceLine, ResponsiveContainer, Scatter, Tooltip, XAxis, YAxis,
} from 'recharts';
import { Download, Info } from 'lucide-react';
import { api } from '../lib/api';
import type { QcPoint, QcRulesResponse, QcStatus, QcSummaryRow, QcTest, WestgardRule } from '../lib/types';
import { t } from '../i18n';
import { fmt, fmtDate, fmtDateTime, fmtSigned, isoDate } from '../lib/format';
import { useIsAdmin } from '../lib/hooks';
import DataTable, { Column } from '../components/DataTable';
import { ActionField, ErrorBox, Field, HelpBlock, PageHeader } from '../components/ui';
import { weekendAreasTime } from '../components/Weekends';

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
  if (p.removed) return <circle cx={cx} cy={cy} r={4} fill="none" stroke={S.removed} strokeWidth={1.5} />;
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
      {p.violations.length > 0 && <span>{t('qc.colRules')}: <RuleTags codes={p.violations} levels={levels} /></span>}
    </div>
  );
}

/** Вертикальные линии смены серии (лота) контроля: первая точка новой серии по уровню. */
function seriesChanges(pts: QcPoint[]) {
  const last = new Map<number, number>();
  const out: { x: number; label: string; key: string }[] = [];
  for (const p of pts) {
    const prev = last.get(p.levelRank);
    if (prev != null && prev !== p.seriesId) {
      out.push({ x: new Date(p.measureDate).getTime(), label: `${levelText(p.levelRank)}: ${p.seriesName || p.seriesId}`, key: `${p.levelRank}-${p.pointId}` });
    }
    last.set(p.levelRank, p.seriesId);
  }
  return out;
}

const xDomain = (from: string, to: string): [number, number] => [dayMs(from), dayMs(to) + DAY];

/** График Леви-Дженнингса в z-шкале: все уровни прибора на одной оси, линии 0, ±1, ±2, ±3 SD. */
function ZChart({ pts, from, to, levels }: { pts: QcPoint[]; from: string; to: string; levels: Record<string, string> }) {
  const lvls = [...new Set(pts.map((p) => p.levelRank))].sort((a, b) => a - b);
  const data = (l: number): ChartPoint[] => pts.filter((p) => p.levelRank === l)
    .map((p) => ({ ...p, x: new Date(p.measureDate).getTime(), y: p.removed ? removedZ(p) : p.z }))
    .filter((p) => p.y != null);
  const maxAbs = Math.max(4, ...pts.map((p) => Math.abs((p.removed ? removedZ(p) : p.z) ?? 0)));
  const lim = Math.ceil(maxAbs);
  const [x0, x1] = xDomain(from, to);
  return (
    <div style={{ height: 300 }}>
      <ResponsiveContainer>
        <ComposedChart margin={{ top: 14, right: 20, bottom: 0, left: 0 }}>
          <CartesianGrid strokeDasharray="3 3" />
          {weekendAreasTime(x0, x1, false)}
          <XAxis dataKey="x" type="number" scale="time" domain={[x0, x1]} allowDataOverflow tickFormatter={(v: number) => fmtDate(isoDate(new Date(v)))} fontSize={11} minTickGap={24} />
          <YAxis dataKey="y" type="number" domain={[-lim, lim]} fontSize={11} tickCount={2 * lim + 1} allowDecimals={false} />
          <Tooltip content={<QcTooltip levels={levels} />} cursor={{ strokeDasharray: '3 3' }} />
          <ReferenceLine y={0} stroke={S.mean} />
          {[1, -1].map((v) => <ReferenceLine key={`s1${v}`} y={v} stroke={S.sd1} strokeDasharray="4 4" />)}
          {[2, -2].map((v) => <ReferenceLine key={`s2${v}`} y={v} stroke={S.sd2} strokeDasharray="6 3" />)}
          {[3, -3].map((v) => <ReferenceLine key={`s3${v}`} y={v} stroke={S.sd3} strokeDasharray="6 3" />)}
          {seriesChanges(pts).map((c) => (
            <ReferenceLine key={c.key} x={c.x} stroke={S.series} strokeDasharray="2 3"
              label={{ value: c.label, position: 'insideTopLeft', fontSize: 10, fill: S.series }} />
          ))}
          {lvls.map((l) => (
            <Scatter key={l} name={levelText(l)} data={data(l)} dataKey="y" fill={levelColor(l)} isAnimationActive={false}
              line={{ stroke: levelColor(l), strokeWidth: 1, strokeOpacity: 0.5 }} shape={<QcDot />} />
          ))}
          <Legend wrapperStyle={{ fontSize: 12 }} />
        </ComposedChart>
      </ResponsiveContainer>
    </div>
  );
}

/** z исключённой точки — только для отображения (в правилах не участвует). */
function removedZ(p: QcPoint): number | null {
  if (p.targetMean != null && p.targetSd != null && p.targetSd > 0) return (p.value - p.targetMean) / p.targetSd;
  return p.zScore;
}

/** График Леви-Дженнингса в единицах измерения для одного уровня: цель и ±2/±3 SD ступенькой (меняются со сменой серии). */
function ValueChart({ pts, from, to, levels }: { pts: QcPoint[]; from: string; to: string; levels: Record<string, string> }) {
  const data = pts.map((p) => {
    const m = p.targetMean, sd = p.targetSd;
    const ok = m != null && sd != null;
    return {
      ...p, x: new Date(p.measureDate).getTime(), y: p.value,
      m, p2: ok ? m! + 2 * sd! : null, m2: ok ? m! - 2 * sd! : null, p3: ok ? m! + 3 * sd! : null, m3: ok ? m! - 3 * sd! : null,
    };
  });
  const [x0, x1] = xDomain(from, to);
  const lvl = pts[0]?.levelRank ?? 1;
  return (
    <div style={{ height: 260 }}>
      <ResponsiveContainer>
        <ComposedChart data={data} margin={{ top: 14, right: 20, bottom: 0, left: 0 }}>
          <CartesianGrid strokeDasharray="3 3" />
          {weekendAreasTime(x0, x1, false)}
          <XAxis dataKey="x" type="number" scale="time" domain={[x0, x1]} allowDataOverflow tickFormatter={(v: number) => fmtDate(isoDate(new Date(v)))} fontSize={11} minTickGap={24} />
          <YAxis type="number" domain={['auto', 'auto']} fontSize={11} />
          <Tooltip content={<QcTooltip levels={levels} />} cursor={{ strokeDasharray: '3 3' }} />
          <Line dataKey="m" type="stepAfter" stroke={S.mean} dot={false} isAnimationActive={false} name={t('qc.lineTarget')} connectNulls />
          <Line dataKey="p2" type="stepAfter" stroke={S.sd2} strokeDasharray="6 3" dot={false} isAnimationActive={false} name="±2 SD" connectNulls />
          <Line dataKey="m2" type="stepAfter" stroke={S.sd2} strokeDasharray="6 3" dot={false} isAnimationActive={false} legendType="none" connectNulls />
          <Line dataKey="p3" type="stepAfter" stroke={S.sd3} strokeDasharray="6 3" dot={false} isAnimationActive={false} name="±3 SD" connectNulls />
          <Line dataKey="m3" type="stepAfter" stroke={S.sd3} strokeDasharray="6 3" dot={false} isAnimationActive={false} legendType="none" connectNulls />
          {seriesChanges(pts).map((c) => (
            <ReferenceLine key={c.key} x={c.x} stroke={S.series} strokeDasharray="2 3"
              label={{ value: c.label, position: 'insideTopLeft', fontSize: 10, fill: S.series }} />
          ))}
          <Scatter dataKey="y" name={levelText(lvl)} fill={levelColor(lvl)} isAnimationActive={false} shape={<QcDot />} />
          <Legend wrapperStyle={{ fontSize: 12 }} />
        </ComposedChart>
      </ResponsiveContainer>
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

  const tests = useQuery({ queryKey: ['qc-tests'], queryFn: async () => (await api.get<QcTest[]>('/qc/tests')).data ?? [] });
  const test = sp.get('test') || tests.data?.[0]?.testCode || '';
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
      <ErrorBox error={tests.error || points.error || summary.error || collect.error || rulesQ.error} />
      {collectMsg && <div className="tag-ok inline-block mb-3">{collectMsg}</div>}
      {noTests ? <div className="card p-5 text-muted">{t('qc.noTests')}</div> : (
        <div className="grid gap-4">
          <div className="card p-4">
            <div className="form-grid grid-cols-1 md:grid-cols-3 xl:grid-cols-6">
              <Field label={t('qc.test')} className="xl:col-span-2">
                <select className="input" value={test} onChange={(e) => { const n = new URLSearchParams(sp); n.set('test', e.target.value); n.delete('eq'); setSp(n, { replace: true }); }}>
                  {(tests.data ?? []).map((x) => <option key={x.testCode} value={x.testCode}>{x.name} ({x.testCode}){x.points ? '' : ` — ${t('qc.noPoints')}`}</option>)}
                </select>
              </Field>
              <Field label={t('qc.from')}><input className="input" type="date" value={from} max={to} onChange={(e) => set('from', e.target.value)} /></Field>
              <Field label={t('qc.to')}><input className="input" type="date" value={to} min={from} onChange={(e) => set('to', e.target.value)} /></Field>
              <Field label={t('qc.equipment')}>
                <select className="input" value={eq} onChange={(e) => set('eq', e.target.value)}>
                  <option value="">{t('qc.allEquipment')}</option>
                  {equipments.map(([k, name]) => <option key={k} value={k}>{name}</option>)}
                </select>
              </Field>
              <ActionField>
                <div className="inline-flex rounded-[9px] border border-line overflow-hidden" role="group">
                  {(['z', 'value'] as const).map((m) => (
                    <button key={m} type="button" className={`px-3 h-[34px] text-[0.9286rem] ${mode === m ? 'bg-primary-soft text-primary-strong font-medium' : 'text-muted'}`}
                      onClick={() => set('mode', m === 'z' ? '' : m)}>{t(`qc.mode_${m}`)}</button>
                  ))}
                </div>
              </ActionField>
            </div>
          </div>

          <HelpBlock title={t('qc.helpTitle')} items={[
            { label: t('qc.helpChartLabel'), text: t('qc.helpChart') },
            ...enabledRules.map((r) => ({ label: `${r.code} — ${t(`qc.level_${r.level}`)}`, text: `${ruleCond(r.code)}. ${ruleHelp(r.code)}` })),
            { label: t('qc.helpRemovedLabel'), text: t('qc.helpRemoved') },
          ]} />

          <section className="card p-4 grid gap-2">
            <h2 className="text-[1.1429rem] font-semibold m-0">{t('qc.summaryTitle')}</h2>
            <DataTable tableId="qc.summary" columns={sumCols} rows={shownRows} rowKey={(r) => `${r.equipmentId}-${r.levelRank}`}
              loading={summary.isLoading} empty={t('qc.noData')} />
          </section>

          {byEq.map(([k, pts]) => {
            const lvls = [...new Set(pts.map((p) => p.levelRank))].sort((a, b) => a - b);
            return (
              <section key={k} className="card p-4 grid gap-2">
                <h2 className="text-[1.1429rem] font-semibold m-0">{t('qc.chartTitle', { name: pts[0].equipmentName || k })}</h2>
                {mode === 'z'
                  ? <ZChart pts={pts} from={from} to={to} levels={levels} />
                  : lvls.map((l) => (
                    <div key={l} className="grid gap-1">
                      <h3 className="font-semibold m-0">{levelText(l)}</h3>
                      <ValueChart pts={pts.filter((p) => p.levelRank === l)} from={from} to={to} levels={levels} />
                    </div>
                  ))}
                <span className="text-[0.8571rem] text-muted">{t('qc.chartCount', { n: pts.filter((p) => !p.removed).length, removed: pts.filter((p) => p.removed).length })}</span>
              </section>
            );
          })}
          {!points.isLoading && test && byEq.length === 0 && <div className="card p-5 text-muted">{t('qc.noData')}</div>}

          <section className="card p-4 grid gap-2">
            <h2 className="text-[1.1429rem] font-semibold m-0">{t('qc.violationsTitle')}</h2>
            <DataTable tableId="qc.violations" columns={violCols} rows={violated} rowKey={(p) => p.pointId}
              loading={points.isLoading} empty={t('qc.noViolations')} pageSize={30} />
          </section>
        </div>
      )}
    </>
  );
}
