import { useState, type ReactNode } from 'react';
import { useNavigate, useParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { ArrowLeft, Printer } from 'lucide-react';
import { Bar, CartesianGrid, ComposedChart, Legend, Line, ReferenceLine, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { api } from '../lib/api';
import type { RIGroupResult, RINum, RIPartition, RISet, RIStudy, RITML, RIWarning } from '../lib/types';
import { t, tf } from '../i18n';
import { fmt, fmtDate, fmtDateTime, fmtP, sexLabel } from '../lib/format';
import { ErrorBox, HelpBlock, PageHeader } from '../components/ui';
import { RIStatusIcon } from './RIList';

const n = (v: RINum | undefined, d = 3) => fmt(v ?? null, d);
const ci = (c?: [RINum, RINum]) => (c ? `${n(c[0])}–${n(c[1])}` : '—');

/** Цвет строки по выводу: верхняя граница важнее, при её совпадении — по нижней. */
function rowTone(g: RIGroupResult): string {
  const c = g.compare.conclusion === 'agrees' && ['lis_too_low', 'lis_too_high'].includes(g.compare.conclusionLow) ? g.compare.conclusionLow : g.compare.conclusion;
  if (c === 'lis_too_low') return 'bg-danger-soft';
  if (c === 'lis_too_high') return 'bg-info-soft';
  if (c === 'agrees') return 'bg-success-soft';
  return '';
}

function conclusionTag(c: string) {
  const cls = c === 'lis_too_low' ? 'tag-high' : c === 'lis_too_high' ? 'tag-info' : c === 'agrees' ? 'tag-ok' : 'tag-muted';
  return <span className={cls}>{t(`ri.conclusion.${c}`)}</span>;
}

function warnText(w: RIWarning) {
  const p: Record<string, string | number> = {};
  for (const [k, v] of Object.entries(w.params ?? {})) p[k] = typeof v === 'number' ? fmt(v, 3) : v == null ? '—' : String(v);
  return tf(`ri.warn.${w.code}`, w.code, p);
}

function Section({ title, help, children }: { title: string; help?: string; children: ReactNode }) {
  return (
    <div className="panel grid gap-3">
      <h2 className="h2">{title}</h2>
      {help && <HelpBlock helpKey={help} />}
      {children}
    </div>
  );
}

function Table({ head, children }: { head: ReactNode[]; children: ReactNode }) {
  return (
    <div className="overflow-x-auto">
      <table className="ri-table">
        <thead><tr>{head.map((h, i) => <th key={i}>{h}</th>)}</tr></thead>
        <tbody>{children}</tbody>
      </table>
    </div>
  );
}

/** Главный блок: расчётные P2,5/P97,5 против норм ЛИС. */
function CompareBlock({ set }: { set: RISet }) {
  return (
    <Section title={t('ri.block.compare')} help="ri.help.compare">
      <Table head={[t('ri.th.group'), 'N', t('ri.th.lisNorm'), t('ri.th.p025'), t('ri.th.p975'), t('ri.th.biasHigh'), t('ri.th.pctAbove'), 'p', t('ri.th.conclusion')]}>
        {set.groups.map((g) => {
          const np = g.nonparametric;
          const rel = g.compare.biasHigh != null && g.lis.high ? (100 * g.compare.biasHigh) / g.lis.high : null;
          return (
            <tr key={g.label} className={rowTone(g)}>
              <td className="font-semibold">{g.label}</td>
              <td>{g.n}{g.nCut > 0 && <span className="text-muted" title={t('ri.cutTitle')}> (−{g.nCut})</span>}</td>
              <td>{g.lis.low == null && g.lis.high == null ? '—' : `${n(g.lis.low)}–${n(g.lis.high)}`}{g.lis.spread && <span className="text-warning" title={t('ri.warn.lis_norm_spread')}> *</span>}</td>
              <td>{np ? <>{n(np.low)} <span className="text-muted">({ci(np.lowCi)})</span></> : '—'}</td>
              <td>{np ? <>{n(np.high)} <span className="text-muted">({ci(np.highCi)})</span></> : '—'}</td>
              <td>{g.compare.biasHigh == null ? '—' : <>{g.compare.biasHigh > 0 ? '+' : ''}{n(g.compare.biasHigh)}{rel != null && <span className="text-muted"> ({rel > 0 ? '+' : ''}{fmt(rel, 1)}%)</span>}</>}</td>
              <td>{g.compare.pctAboveHigh == null ? '—' : `${fmt(g.compare.pctAboveHigh, 1)}%`}</td>
              <td>{fmtP(g.compare.pValue)}</td>
              <td>
                <div className="grid gap-1">
                  <span>{t('ri.upper')}: {conclusionTag(g.compare.conclusion)}</span>
                  <span>{t('ri.lower')}: {conclusionTag(g.compare.conclusionLow)}</span>
                </div>
              </td>
            </tr>
          );
        })}
      </Table>
      <div className="flex gap-3 flex-wrap text-[0.8571rem]">
        <span className="px-2 py-0.5 rounded bg-danger-soft">{t('ri.legend.tooLow')}</span>
        <span className="px-2 py-0.5 rounded bg-info-soft">{t('ri.legend.tooHigh')}</span>
        <span className="px-2 py-0.5 rounded bg-success-soft">{t('ri.legend.agrees')}</span>
      </div>
    </Section>
  );
}

function manufTag(c: string) {
  const cls = c === 'manuf_too_low' ? 'tag-high' : c === 'manuf_too_high' ? 'tag-info' : c === 'agrees' ? 'tag-ok' : 'tag-muted';
  return <span className={cls}>{t(`ri.manufConclusion.${c}`)}</span>;
}
const signed = (v: RINum | undefined) => (v == null ? '—' : `${v > 0 ? '+' : ''}${n(v)}`);
const pctN = (v: RINum | undefined) => (v == null ? '—' : `${fmt(v, 1)}%`);

/** Сравнение расчётного РИ с границами производителя (если они заданы хотя бы в одной группе). */
function ManufBlock({ set }: { set: RISet }) {
  if (!set.groups.some((g) => g.manuf)) return null;
  return (
    <Section title={t('ri.block.manuf')} help="ri.help.manuf">
      <Table head={[t('ri.th.group'), 'N', t('ri.th.manufRef'), t('ri.th.lisNorm'), 'P2,5', 'P97,5', t('ri.th.biasLow'), t('ri.th.biasHigh'),
        t('ri.th.pctBelowManuf'), t('ri.th.pctAboveManuf'), 'p', t('ri.th.cutBasis'), t('ri.th.conclusion')]}>
        {set.groups.map((g) => {
          const m = g.manuf;
          const np = g.nonparametric;
          if (!m) return <tr key={g.label}><td className="font-semibold">{g.label}</td><td>{g.n}</td><td colSpan={11} className="text-muted">{t('ri.manufNotSet')}</td></tr>;
          return (
            <tr key={g.label}>
              <td className="font-semibold">{g.label}</td>
              <td>{g.n}{g.nCut > 0 && <span className="text-muted" title={t('ri.cutTitle')}> (−{g.nCut})</span>}</td>
              <td className="font-semibold">{n(m.low)}–{n(m.high)}</td>
              <td className="text-muted">{g.lis.low == null && g.lis.high == null ? '—' : `${n(g.lis.low)}–${n(g.lis.high)}`}</td>
              <td>{np ? n(np.low) : '—'}</td>
              <td>{np ? n(np.high) : '—'}</td>
              <td>{signed(m.biasLow)}</td>
              <td>{signed(m.biasHigh)}</td>
              <td>{pctN(m.pctBelowLow)}</td>
              <td>{pctN(m.pctAboveHigh)}</td>
              <td>{fmtP(m.pValue)}</td>
              <td className="text-[0.8571rem]">{t('ri.lower')}: {t(`ri.cutBasis.${g.cutLowBasis || 'lis'}`)}<br />{t('ri.upper')}: {t(`ri.cutBasis.${g.cutHighBasis || 'lis'}`)}</td>
              <td>
                <div className="grid gap-1">
                  <span>{t('ri.upper')}: {manufTag(m.conclusion)}</span>
                  <span>{t('ri.lower')}: {manufTag(m.conclusionLow)}</span>
                </div>
              </td>
            </tr>
          );
        })}
      </Table>
    </Section>
  );
}

function PartitionBlock({ p }: { p: RIPartition | null }) {
  if (!p) return <Section title={t('ri.block.partition')}><p className="m-0 text-muted">{t('ri.partition.skipped')}</p></Section>;
  return (
    <Section title={t('ri.block.partition')} help="ri.help.partition">
      <div className="flex gap-6 flex-wrap text-[0.9286rem]">
        <span>{t('ri.partition.kw')}: {p.kruskalWallis ? <>H = {fmt(p.kruskalWallis.h, 2)}, df = {p.kruskalWallis.df}, p = {fmtP(p.kruskalWallis.pValue)}</> : '—'}</span>
        <span>{t('ri.partition.sdr')}: {n(p.sdr, 2)}</span>
        <span className="font-semibold">{t('ri.partition.decision')}: <span className={p.decision === 'split' ? 'tag-low' : 'tag-ok'}>{t(`ri.partition.${p.decision}`)}</span></span>
      </div>
      {p.pairs.length > 0 && (
        <Table head={[t('ri.th.pair'), t('ri.th.dunnZ'), t('ri.th.dunnP'), t('ri.th.cohenD'), t('ri.th.hb'), t('ri.th.sdRatio'), t('ri.th.decision')]}>
          {p.pairs.map((x) => (
            <tr key={`${x.a}|${x.b}`} className={x.adjacent ? '' : 'text-muted'}>
              <td>{x.a} ↔ {x.b}{!x.adjacent && ` (${t('ri.partition.notAdjacent')})`}</td>
              <td>{n(x.dunnZ, 2)}</td>
              <td>{fmtP(x.dunnP)}</td>
              <td>{n(x.cohenD, 2)}</td>
              <td>{n(x.hbZ, 2)} / {n(x.hbZCrit, 2)} {x.hbSplit && <span className="tag-low">{t('ri.partition.hbYes')}</span>}</td>
              <td>{n(x.sdRatio, 2)}</td>
              <td>{x.adjacent ? <span className={x.split ? 'tag-low' : 'tag-ok'}>{t(`ri.partition.${x.decision}`)}</span> : '—'}</td>
            </tr>
          ))}
        </Table>
      )}
      {p.lahti.length > 0 && (
        <Table head={[t('ri.th.group'), 'N', t('ri.th.lahtiBelow'), t('ri.th.lahtiAbove'), t('ri.th.lahti')]}>
          {p.lahti.map((l) => (
            <tr key={l.group}>
              <td>{l.group}</td><td>{l.n}{l.smallN && <span className="text-muted"> *</span>}</td>
              <td>{l.pctBelow == null ? '—' : `${fmt(l.pctBelow, 1)}%`}</td>
              <td>{l.pctAbove == null ? '—' : `${fmt(l.pctAbove, 1)}%`}</td>
              <td>{l.split ? <span className="tag-low">{t('ri.partition.lahtiOut')}</span> : <span className="tag-ok">{t('ri.partition.lahtiIn')}</span>}</td>
            </tr>
          ))}
        </Table>
      )}
      {p.reasons.length > 0 && (
        <ul className="m-0 pl-5 text-[0.9286rem]">{p.reasons.map((r) => <li key={r}>{t(`ri.reason.${r}`)}</li>)}</ul>
      )}
    </Section>
  );
}

function NonparamBlock({ set }: { set: RISet }) {
  return (
    <Section title={t('ri.block.nonparam')} help="ri.help.nonparam">
      <Table head={[t('ri.th.group'), t('ri.th.nRaw'), t('ri.th.nCut'), 'N', t('ri.th.median'), 'P2,5', t('ri.th.ci90'), 'P97,5', t('ri.th.ci90'), t('ri.th.ciRatio')]}>
        {set.groups.map((g) => {
          const np = g.nonparametric;
          return (
            <tr key={g.label}>
              <td className="font-semibold">{g.label}</td><td>{g.nRaw}</td><td>{g.nCut}</td><td>{g.n}</td><td>{n(g.median)}</td>
              {np ? <>
                <td>{n(np.low)}</td><td className="text-muted">{ci(np.lowCi)}</td><td>{n(np.high)}</td><td className="text-muted">{ci(np.highCi)}</td>
                <td>{n(np.ciRatio, 2)} {np.reliable ? <span className="tag-ok">{t('ri.reliable')}</span> : <span className="tag-low">{t('ri.unreliable')}</span>}</td>
              </> : <td colSpan={5} className="text-muted">{t('ri.insufficientN', { n: g.n })}</td>}
            </tr>
          );
        })}
      </Table>
    </Section>
  );
}

function ParamBlock({ set }: { set: RISet }) {
  return (
    <Section title={t('ri.block.param')} help="ri.help.param">
      <Table head={[t('ri.th.group'), 'N', t('ri.th.method'), 'λ', t('ri.th.meanSd'), 'P2,5', 'P97,5', t('ri.th.normality'), t('ri.th.tukey')]}>
        {set.groups.map((g) => {
          const p = g.parametric;
          return (
            <tr key={g.label}>
              <td className="font-semibold">{g.label}</td><td>{g.n}</td>
              {p ? <>
                <td>{t(`ri.method.${p.method}`)}</td>
                <td>{p.method === 'boxcox' ? n(p.lambda, 2) : '—'}</td>
                <td>{n(p.mean)} ± {n(p.sd)}</td>
                <td>{n(p.low)}</td><td>{n(p.high)}</td>
                <td>{p.adP == null ? '—' : <>A² = {n(p.ad, 3)}, p = {fmtP(p.adP)} {p.normal ? <span className="tag-ok">{t('ri.normalYes')}</span> : <span className="tag-low">{t('ri.normalNo')}</span>}</>}</td>
                <td>{p.tukeyOut}</td>
              </> : <td colSpan={7} className="text-muted">{t('ri.insufficientN', { n: g.n })}</td>}
            </tr>
          );
        })}
      </Table>
      <p className="m-0 text-[0.8571rem] text-muted">{t('ri.paramNote')}</p>
    </Section>
  );
}

function TMLBlock({ tml, set }: { tml: RITML | null; set: RISet }) {
  if (!tml) return <Section title={t('ri.block.tml')} help="ri.help.tml"><p className="m-0 text-muted">{t('ri.tml.none')}</p></Section>;
  const data = tml.histogram.map((b) => ({ mid: b.mid, label: fmt(b.mid, 3), count: b.count, model: b.model }));
  // Норма ЛИС показывается на гистограмме, только если она одинакова во всех группах
  const highs = Array.from(new Set(set.groups.map((g) => g.lis.high).filter((v): v is number => v != null)));
  const lows = Array.from(new Set(set.groups.map((g) => g.lis.low).filter((v): v is number => v != null)));
  const near = (v: RINum) => {
    if (v == null || data.length === 0) return undefined;
    let best = data[0];
    for (const d of data) if (Math.abs((d.mid ?? 0) - v) < Math.abs((best.mid ?? 0) - v)) best = d;
    return best.label;
  };
  return (
    <Section title={t('ri.block.tml')} help="ri.help.tml">
      <div className="flex gap-6 flex-wrap text-[0.9286rem]">
        <span className="font-semibold">{t('ri.tml.ri')}: {n(tml.low)} – {n(tml.high)}</span>
        <span>{t('ri.tml.share')}: {tml.healthyShare == null ? '—' : `${fmt(tml.healthyShare * 100, 1)}%`}</span>
        <span>{t('ri.tml.window')}: {n(tml.windowLow)} – {n(tml.windowHigh)} (N = {tml.windowN})</span>
        <span>λ = {n(tml.lambda, 2)}</span>
        <span>χ² = {n(tml.chi2, 2)}, df = {tml.df}</span>
        <span>{t('ri.tml.components', { k: tml.components, c: tml.candidates })}</span>
        <span>{tml.suitable ? <span className="tag-ok">{t('ri.tml.suitable')}</span> : <span className="tag-high">{t('ri.tml.unsuitable')}</span>}</span>
      </div>
      <div style={{ height: 340 }}>
        <ResponsiveContainer>
          <ComposedChart data={data} margin={{ top: 10, right: 20, bottom: 0, left: 0 }}>
            <CartesianGrid strokeDasharray="3 3" />
            <XAxis dataKey="label" fontSize={11} interval="preserveStartEnd" />
            <YAxis fontSize={11} allowDecimals={false} />
            <Tooltip formatter={(v: number | string, name: string) => [typeof v === 'number' ? fmt(v, 1) : v, name]} />
            <Legend />
            <Bar dataKey="count" name={t('ri.tml.observed')} fill="#84adff" isAnimationActive={false} />
            <Line dataKey="model" name={t('ri.tml.model')} stroke="#d92d20" strokeWidth={2} dot={false} type="monotone" isAnimationActive={false} />
            {near(tml.low) && <ReferenceLine x={near(tml.low)} stroke="#12b76a" strokeDasharray="5 4" label={{ value: 'P2,5', fontSize: 11, position: 'insideBottomRight' }} />}
            {near(tml.high) && <ReferenceLine x={near(tml.high)} stroke="#12b76a" strokeDasharray="5 4" label={{ value: 'P97,5', fontSize: 11, position: 'insideBottomLeft' }} />}
            {highs.length === 1 && near(highs[0]) && <ReferenceLine x={near(highs[0])} stroke="#dc6803" strokeDasharray="2 3" label={{ value: t('ri.tml.lisHigh'), fontSize: 11, position: 'insideTopRight' }} />}
            {lows.length === 1 && near(lows[0]) && <ReferenceLine x={near(lows[0])} stroke="#dc6803" strokeDasharray="2 3" label={{ value: t('ri.tml.lisLow'), fontSize: 11, position: 'insideTopLeft' }} />}
          </ComposedChart>
        </ResponsiveContainer>
      </div>
      <p className="m-0 text-[0.8571rem] text-muted">{t('ri.tml.note')}</p>
    </Section>
  );
}

function WarningsBlock({ items }: { items: RIWarning[] }) {
  const cls = (l: string) => (l === 'alert' ? 'tag-high' : l === 'warn' ? 'tag-low' : 'tag-info');
  return (
    <Section title={t('ri.block.warnings')}>
      {items.length === 0 ? <p className="m-0 text-muted">{t('ri.noWarnings')}</p> : (
        <ul className="m-0 p-0 list-none grid gap-1.5 text-[0.9286rem]">
          {items.map((w, i) => (
            <li key={i} className="flex gap-2 items-start">
              <span className={cls(w.level)}>{t(`ri.level.${w.level}`)}</span>
              <span>{w.group && <b>{w.group}: </b>}{warnText(w)}</span>
            </li>
          ))}
        </ul>
      )}
    </Section>
  );
}

export default function RIDetail() {
  const { id } = useParams();
  const nav = useNavigate();
  const [setIdx, setSetIdx] = useState(0);
  const q = useQuery({
    queryKey: ['ri-study', id],
    queryFn: async () => (await api.get<RIStudy>(`/ri/studies/${id}`)).data,
    refetchInterval: (query) => (['pending', 'running'].includes(query.state.data?.status ?? '') ? 2500 : false),
  });
  const st = q.data;
  const res = st?.result ?? null;
  const set = res?.sets[Math.min(setIdx, (res?.sets.length ?? 1) - 1)];
  const anLabel = (a: string) => a || t('ri.analyzerNone');
  return (
    <>
      <PageHeader
        title={st ? `${t('ri.detailTitle')}: ${st.testCode} ${st.testName}` : t('ri.detailTitle')}
        sub={st ? t('ri.detailSub', { sex: sexLabel(st.sex), from: fmtDate(st.periodFrom), to: fmtDate(st.periodTo), analyzer: st.analyzer || t('ri.analyzerAll') }) : undefined}
        actions={<>
          <button className="btn-secondary" onClick={() => nav('/ri')}><ArrowLeft className="icon-sm" />{t('ri.back')}</button>
          <button className="btn" disabled={st?.status !== 'done'} onClick={() => window.print()}><Printer className="icon-sm" />{t('ri.print')}</button>
        </>}
      />
      <ErrorBox error={q.error} />
      {q.isLoading && <p className="text-muted">{t('common.loading')}</p>}
      {st && (
        <div className="grid gap-4">
          <div className="flex gap-6 flex-wrap text-[0.9286rem] items-center">
            <RIStatusIcon status={st.status} />
            <span className="text-muted">{t('ri.createdAt')}: {fmtDateTime(st.createdAt)}</span>
            {st.finishedAt && <span className="text-muted">{t('ri.finishedAt')}: {fmtDateTime(st.finishedAt)}</span>}
            {res && <span>{t('ri.totalN')}: <b>{res.totalN}</b></span>}
            {res && <span className="text-muted">{t('ri.paramsLine', { k: res.params.cutFactor, b: res.params.bootstrap, m: res.params.minN })}</span>}
          </div>
          {st.status === 'error' && <div className="text-[0.9286rem] text-danger bg-danger-soft rounded-[9px] px-3 py-2">{tf(`ri.error.${st.error}`, st.error)}</div>}
          {(st.status === 'pending' || st.status === 'running') && <p className="m-0 text-muted">{t('ri.running')}</p>}
          {res && res.sets.length === 0 && <WarningsBlock items={res.warnings} />}
          {res && set && <>
            {res.sets.length > 1 && (
              <div className="flex gap-2 flex-wrap print-hide">
                {res.sets.map((s, i) => (
                  <button key={i} className={i === setIdx ? 'btn btn-sm' : 'btn-secondary btn-sm'} onClick={() => setSetIdx(i)}>
                    {anLabel(s.analyzer)} (N = {s.nRaw})
                  </button>
                ))}
              </div>
            )}
            <h2 className="h2">{t('ri.analyzer')}: {anLabel(set.analyzer)} · N = {set.nRaw}</h2>
            <CompareBlock set={set} />
            <ManufBlock set={set} />
            <PartitionBlock p={set.partition} />
            <NonparamBlock set={set} />
            <ParamBlock set={set} />
            <TMLBlock tml={set.tml} set={set} />
            <WarningsBlock items={[...res.warnings, ...set.warnings]} />
          </>}
        </div>
      )}
    </>
  );
}
