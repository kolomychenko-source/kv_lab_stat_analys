import { useMemo } from 'react';
import { useQueries } from '@tanstack/react-query';
import { Bar, BarChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { ClipboardCopy, RotateCcw } from 'lucide-react';
import { api } from '../lib/api';
import type { Observation, ReportItem } from '../lib/types';
import { t } from '../i18n';
import { fmt } from '../lib/format';
import DataTable, { Column } from '../components/DataTable';
import { HelpBlock } from '../components/ui';

/** Ручные границы одной группы в виде строк из полей ввода. */
export interface ManualBound { low: string; high: string }
export type ManualRefs = Record<string, ManualBound>;

/** Распознаёт число из поля ввода (допускается запятая). */
export const parseNum = (s: string | undefined): number | null => {
  if (s == null || s.trim() === '') return null;
  const v = Number(s.replace(',', '.'));
  return Number.isFinite(v) ? v : null;
};

/** Ручные границы группы, если заданы корректно (хотя бы одна; при обеих — low < high). */
export function manualOf(m: ManualBound | undefined): { low: number | null; high: number | null } | null {
  const low = parseNum(m?.low);
  const high = parseNum(m?.high);
  if (low == null && high == null) return null;
  if (low != null && high != null && low >= high) return null;
  return { low, high };
}

const median = (xs: number[]): number | null => {
  if (!xs.length) return null;
  const s = [...xs].sort((a, b) => a - b);
  const m = s.length >> 1;
  return s.length % 2 ? s[m] : (s[m - 1] + s[m]) / 2;
};

interface Shares { n: number; withNorm: number; normal: number; high: number; low: number; pctNormal: number | null; pctHigh: number | null; pctLow: number | null }

/** Доли в норме / выше / ниже. Знаменатель — наблюдения, для которых граница определена. */
function shares(values: Observation[], low: (o: Observation) => number | null | undefined, high: (o: Observation) => number | null | undefined): Shares {
  let withNorm = 0, normal = 0, hi = 0, lo = 0;
  for (const o of values) {
    const l = low(o), h = high(o);
    if (l == null && h == null) continue;
    withNorm++;
    if (h != null && o.value > h) hi++;
    else if (l != null && o.value < l) lo++;
    else normal++;
  }
  const pct = (k: number) => (withNorm ? (k / withNorm) * 100 : null);
  return { n: values.length, withNorm, normal, high: hi, low: lo, pctNormal: pct(normal), pctHigh: pct(hi), pctLow: pct(lo) };
}

export interface GroupRow {
  code: string; name: string; n: number; filtered: number;
  lisLow: number | null; lisHigh: number | null; manual: { low: number | null; high: number | null } | null;
  lis: Shares; man: Shares | null;
}

/**
 * useGroupRows — загружает наблюдения позиций отчёта (тот же кэш, что и у вкладки позиции)
 * и считает попадание в норму по нормам ЛИС и по ручным границам. Выбросы исключаются
 * по границам фильтра отчёта (stats.filterLow/filterHigh), как в остальных графиках.
 */
export function useGroupRows(reportId: number, items: ReportItem[], manual: ManualRefs, enabled: boolean): { rows: GroupRow[]; loading: boolean } {
  const done = items.filter((i) => i.status === 'done');
  const qs = useQueries({
    queries: done.map((it) => ({
      queryKey: ['report-item', reportId, it.id],
      queryFn: async () => (await api.get<ReportItem>(`/reports/${reportId}/items/${it.id}`)).data,
      enabled,
    })),
  });
  const loading = enabled && qs.some((q) => q.isLoading);
  const dataKey = qs.map((q) => q.dataUpdatedAt).join(',');
  const base = useMemo(() => done.map((it, i) => {
    const full = qs[i]?.data;
    const s = it.stats;
    const all = full?.observations ?? [];
    const fl = s?.filterLow, fh = s?.filterHigh;
    const obs = all.filter((o) => !((fl != null && o.value < fl) || (fh != null && o.value > fh)));
    return {
      code: it.ageRangeCode || String(it.id), name: it.ageRangeName || t('report.allAges'), obs, filtered: all.length - obs.length,
      lisLow: median(obs.filter((o) => o.normLow != null).map((o) => o.normLow!)),
      lisHigh: median(obs.filter((o) => o.normHigh != null).map((o) => o.normHigh!)),
      lis: shares(obs, (o) => o.normLow, (o) => o.normHigh),
    };
  // eslint-disable-next-line react-hooks/exhaustive-deps
  }), [dataKey, items]);
  const rows = useMemo(() => base.map((b) => {
    const m = manualOf(manual[b.code]);
    return {
      code: b.code, name: b.name, n: b.obs.length, filtered: b.filtered, lisLow: b.lisLow, lisHigh: b.lisHigh, manual: m, lis: b.lis,
      man: m ? shares(b.obs, () => m.low, () => m.high) : null,
    };
  }), [base, manual]);
  return { rows, loading };
}

const pp = (a: number | null | undefined, b: number | null | undefined) => {
  if (a == null || b == null) return '—';
  const d = b - a;
  return `${d > 0 ? '+' : ''}${fmt(d, 1)} ${t('manualRef.pp')}`;
};
const pct = (v: number | null | undefined) => (v == null ? '—' : `${fmt(v, 1)}%`);

/** ManualRefPanel — редактор ручного референса по группам и сравнение с нормами ЛИС. */
export function ManualRefPanel({ rows, loading, manual, onChange, showOnChart, onShowOnChart, onOpen }: {
  rows: GroupRow[]; loading: boolean; manual: ManualRefs; onChange: (m: ManualRefs) => void;
  showOnChart: boolean; onShowOnChart: (v: boolean) => void; onOpen: () => void;
}) {
  const set = (code: string, k: keyof ManualBound, v: string) => onChange({ ...manual, [code]: { low: manual[code]?.low ?? '', high: manual[code]?.high ?? '', [k]: v } });
  const copyLis = () => {
    const m: ManualRefs = {};
    for (const r of rows) m[r.code] = { low: r.lisLow != null ? String(+r.lisLow.toFixed(4)) : '', high: r.lisHigh != null ? String(+r.lisHigh.toFixed(4)) : '' };
    onChange(m);
  };
  const invalid = (code: string) => {
    const m = manual[code];
    const l = parseNum(m?.low), h = parseNum(m?.high);
    return (!!m?.low?.trim() && l == null) || (!!m?.high?.trim() && h == null) || (l != null && h != null && l >= h);
  };
  const withManual = rows.filter((r) => r.man);
  const chartData = withManual.map((r) => ({
    name: r.name, lisNormal: r.lis.pctNormal, manNormal: r.man?.pctNormal, lisHigh: r.lis.pctHigh, manHigh: r.man?.pctHigh, lisLow: r.lis.pctLow, manLow: r.man?.pctLow,
  }));
  const diffOrNull = (a: number | null | undefined, b: number | null | undefined) => (a == null || b == null ? null : b - a);
  const cols: Column<GroupRow>[] = [
    { key: 'name', title: t('report.ageGroup'), render: (r) => <b>{r.name}</b> },
    { key: 'n', title: 'N', align: 'right', render: (r) => r.n },
    { key: 'lisRef', value: (r) => r.lisLow, title: t('manualRef.lisRef'), align: 'right', render: (r) => `${fmt(r.lisLow)} – ${fmt(r.lisHigh)}` },
    { key: 'manRef', value: (r) => r.manual?.low ?? null, title: t('manualRef.manRef'), align: 'right', render: (r) => (r.manual ? `${fmt(r.manual.low)} – ${fmt(r.manual.high)}` : '—') },
    { key: 'lisN', value: (r) => r.lis.pctNormal, title: t('manualRef.lisNormal'), align: 'right', render: (r) => pct(r.lis.pctNormal) },
    { key: 'manN', value: (r) => r.man?.pctNormal ?? null, title: t('manualRef.manNormal'), align: 'right', render: (r) => pct(r.man?.pctNormal) },
    { key: 'dN', value: (r) => diffOrNull(r.lis.pctNormal, r.man?.pctNormal), title: t('manualRef.deltaNormal'), align: 'right', render: (r) => <b>{pp(r.lis.pctNormal, r.man?.pctNormal)}</b> },
    { key: 'hi', value: (r) => r.lis.pctHigh, title: t('manualRef.highLisMan'), align: 'right', render: (r) => `${pct(r.lis.pctHigh)} / ${pct(r.man?.pctHigh)}` },
    { key: 'dH', value: (r) => diffOrNull(r.lis.pctHigh, r.man?.pctHigh), title: t('manualRef.deltaHigh'), align: 'right', render: (r) => pp(r.lis.pctHigh, r.man?.pctHigh) },
    { key: 'lo', value: (r) => r.lis.pctLow, title: t('manualRef.lowLisMan'), align: 'right', render: (r) => `${pct(r.lis.pctLow)} / ${pct(r.man?.pctLow)}` },
    { key: 'dL', value: (r) => diffOrNull(r.lis.pctLow, r.man?.pctLow), title: t('manualRef.deltaLow'), align: 'right', render: (r) => pp(r.lis.pctLow, r.man?.pctLow) },
  ];
  return (
    <details className="panel mb-4" onToggle={(e) => { if ((e.currentTarget as HTMLDetailsElement).open) onOpen(); }}>
      <summary className="cursor-pointer select-none"><span className="h2">{t('manualRef.title')}</span> <span className="sub">({t('manualRef.optional')})</span></summary>
      <div className="grid gap-3 mt-3">
        <p className="sub m-0">{t('manualRef.hint')}</p>
        <HelpBlock helpKey="help.manualRef" title={t('help.manualRefTitle')} />
        {loading && <div className="sub">{t('common.loading')}</div>}
        <div className="print-hide flex flex-wrap gap-2 items-center">
          <button type="button" className="btn-secondary" onClick={copyLis} disabled={!rows.length}><ClipboardCopy className="icon-sm" />{t('manualRef.copyLis')}</button>
          <button type="button" className="btn-secondary" onClick={() => onChange({})}><RotateCcw className="icon-sm" />{t('common.reset')}</button>
          <label className="flex items-center gap-2 text-[0.9286rem]">
            <input type="checkbox" checked={showOnChart} onChange={(e) => onShowOnChart(e.target.checked)} />{t('manualRef.showOnChart')}
          </label>
        </div>
        <div className="print-hide overflow-x-auto">
          <table className="text-[0.9286rem]">
            <thead><tr className="text-left text-muted">
              <th className="pr-3 py-1">{t('report.ageGroup')}</th><th className="pr-3">{t('manualRef.lisRef')}</th>
              <th className="pr-3">{t('manualRef.low')}</th><th className="pr-3">{t('manualRef.high')}</th><th />
            </tr></thead>
            <tbody>
              {rows.map((r) => (
                <tr key={r.code}>
                  <td className="pr-3 py-1 font-semibold">{r.name}</td>
                  <td className="pr-3 text-muted">{fmt(r.lisLow)} – {fmt(r.lisHigh)}</td>
                  <td className="pr-3"><input className="input input-sm w-[110px]" inputMode="decimal" value={manual[r.code]?.low ?? ''} onChange={(e) => set(r.code, 'low', e.target.value)} /></td>
                  <td className="pr-3"><input className="input input-sm w-[110px]" inputMode="decimal" value={manual[r.code]?.high ?? ''} onChange={(e) => set(r.code, 'high', e.target.value)} /></td>
                  <td>{invalid(r.code) && <span className="tag-high">{t('manualRef.invalid')}</span>}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {withManual.length === 0 ? <div className="sub">{t('manualRef.empty')}</div> : (
          <>
            <div style={{ height: 300 }}>
              <ResponsiveContainer>
                <BarChart data={chartData} margin={{ top: 10, right: 20, bottom: 0, left: 0 }}>
                  <CartesianGrid strokeDasharray="3 3" />
                  <XAxis dataKey="name" fontSize={11} />
                  <YAxis fontSize={11} domain={[0, 100]} unit="%" />
                  <Tooltip formatter={(v: number) => `${fmt(v, 1)}%`} />
                  <Legend />
                  <Bar dataKey="lisNormal" name={t('manualRef.lisNormal')} fill="#98a2b3" isAnimationActive={false} />
                  <Bar dataKey="manNormal" name={t('manualRef.manNormal')} fill="#12b76a" isAnimationActive={false} />
                  <Bar dataKey="lisHigh" name={t('manualRef.lisHigh')} fill="#fda29b" isAnimationActive={false} />
                  <Bar dataKey="manHigh" name={t('manualRef.manHigh')} fill="#d92d20" isAnimationActive={false} />
                  <Bar dataKey="lisLow" name={t('manualRef.lisLow')} fill="#fec84b" isAnimationActive={false} />
                  <Bar dataKey="manLow" name={t('manualRef.manLow')} fill="#dc6803" isAnimationActive={false} />
                </BarChart>
              </ResponsiveContainer>
            </div>
            <DataTable tableId="report.manualRef" columns={cols} rows={rows} rowKey={(r) => r.code} fill={false} maxHeight={360} />
          </>
        )}
      </div>
    </details>
  );
}
