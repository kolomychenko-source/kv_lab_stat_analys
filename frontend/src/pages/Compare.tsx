import { useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { api } from '../lib/api';
import type { CompareResult, Comparison, Report } from '../lib/types';
import { t } from '../i18n';
import { fmt, fmtDate, fmtP, fmtSigned, sexLabel } from '../lib/format';
import DataTable, { Column } from '../components/DataTable';
import Flags from '../components/Flags';
import { ActionField, ErrorBox, Field, Kpi, PageHeader } from '../components/ui';
import { GitCompare } from 'lucide-react';

const label = (r: Report) => `№${r.id} · ${r.testCode} · ${sexLabel(r.sex)} · ${fmtDate(r.dateFrom)}—${fmtDate(r.dateTo)}${r.title ? ` · ${r.title}` : ''}`;
const dirTag = (d: string) =>
  d === 'up' ? <span className="tag-high">{t('direction.up')}</span>
    : d === 'down' ? <span className="tag-low">{t('direction.down')}</span>
      : <span className="tag-muted">{t('direction.none')}</span>;

type Row = { key: string; name: string; c: Comparison };

export default function Compare() {
  const [sp, setSp] = useSearchParams();
  const [a, setA] = useState(sp.get('a') ?? '');
  const [b, setB] = useState(sp.get('b') ?? '');
  const list = useQuery({
    queryKey: ['reports', 'done-list'],
    queryFn: async () => ((await api.get<{ items: Report[] }>('/reports', { params: { limit: 500 } })).data.items ?? []).filter((r) => r.status === 'done' || r.status === 'partial'),
  });
  const ra = list.data?.find((r) => String(r.id) === a);
  const candidates = (list.data ?? []).filter((r) => !ra || (r.testCode === ra.testCode && r.sex === ra.sex && String(r.id) !== a));
  const cmp = useQuery({
    queryKey: ['compare', sp.get('a'), sp.get('b')],
    queryFn: async () => (await api.get<CompareResult>('/reports/compare', { params: { a: sp.get('a'), b: sp.get('b') } })).data,
    enabled: !!sp.get('a') && !!sp.get('b'),
  });
  const res = cmp.data;
  const rows: Row[] = res ? [{ key: '__all', name: t('compare.overall'), c: res.overall }, ...(res.groups ?? []).map((g) => ({ key: g.ageRangeCode, name: g.ageRangeName, c: g.comparison }))] : [];
  const cols: Column<Row>[] = [
    { key: 'name', title: t('compare.group'), render: (r) => <b>{r.name}</b> },
    { key: 'n', value: (r) => r.c.nB, title: 'N (A / B)', render: (r) => `${r.c.nA} / ${r.c.nB}`, align: 'right' },
    { key: 'med', value: (r) => r.c.medianB, title: t('compare.medianAB'), render: (r) => `${fmt(r.c.medianA)} → ${fmt(r.c.medianB)}`, align: 'right' },
    { key: 'dmed', value: (r) => r.c.deltaMedianPct, title: t('compare.deltaMedianPct'), render: (r) => `${fmtSigned(r.c.deltaMedianPct)}%`, align: 'right' },
    { key: 'hl', value: (r) => r.c.hlShift, title: t('compare.hlShift'), render: (r) => fmt(r.c.hlShift), align: 'right' },
    { key: 'high', value: (r) => r.c.pctHighB, title: t('compare.pctHighAB'), render: (r) => `${fmt(r.c.pctHighA, 1)} → ${fmt(r.c.pctHighB, 1)}`, align: 'right' },
    { key: 'low', value: (r) => r.c.pctLowB, title: t('compare.pctLowAB'), render: (r) => `${fmt(r.c.pctLowA, 1)} → ${fmt(r.c.pctLowB, 1)}`, align: 'right' },
    { key: 'bi', value: (r) => r.c.deltaBiasIndex, title: t('compare.deltaBias'), render: (r) => fmtSigned(r.c.deltaBiasIndex), align: 'right' },
    { key: 'p', value: (r) => r.c.mannWhitney?.pValue ?? null, title: 'p (MW)', render: (r) => fmtP(r.c.mannWhitney?.pValue), align: 'right' },
    { key: 'dir', value: (r) => r.c.direction, title: t('compare.direction'), render: (r) => <span>{dirTag(r.c.direction)} {r.c.significant && <span className="tag-info">{t('compare.significant')}</span>}</span> },
  ];
  return (
    <>
      <PageHeader title={t('compare.header')} sub={t('compare.sub')} />
      <div className="panel form-grid md:grid-cols-[1fr_1fr_auto] mb-4">
        <Field label={t('compare.reportA')}>
          <select className="input" value={a} onChange={(e) => { setA(e.target.value); setB(''); }}>
            <option value="">—</option>
            {(list.data ?? []).map((r) => <option key={r.id} value={r.id}>{label(r)}</option>)}
          </select>
        </Field>
        <Field label={t('compare.reportB')} hint={t('compare.sameTestHint')}>
          <select className="input" value={b} onChange={(e) => setB(e.target.value)} disabled={!a}>
            <option value="">—</option>
            {candidates.map((r) => <option key={r.id} value={r.id}>{label(r)}</option>)}
          </select>
        </Field>
        <ActionField><button className="btn" disabled={!a || !b} onClick={() => setSp({ a, b })}><GitCompare className="icon-sm" />{t('compare.run')}</button></ActionField>
      </div>
      <ErrorBox error={list.error || cmp.error} />
      {cmp.isLoading && cmp.fetchStatus !== 'idle' && <div className="sub">{t('common.loading')}</div>}
      {res && (
        <div className="grid gap-4">
          {res.warning && <div className="tag-low w-fit">{t(`compare.warning.${res.warning}`)}</div>}
          <div className="sub">
            A: <Link to={`/reports/${res.a.id}`}>{label(res.a)}</Link><br />
            B: <Link to={`/reports/${res.b.id}`}>{label(res.b)}</Link>
          </div>
          <div className="grid grid-cols-2 md:grid-cols-4 gap-3">
            <Kpi label={t('compare.deltaMedianPct')} value={`${fmtSigned(res.overall.deltaMedianPct)}%`} tone={res.overall.significant ? 'bad' : 'ok'} unit={`${fmt(res.overall.medianA)} → ${fmt(res.overall.medianB)}`} />
            <Kpi label={t('compare.deltaMeanPct')} value={`${fmtSigned(res.overall.deltaMeanPct)}%`} />
            <Kpi label={t('compare.deltaBias')} value={fmtSigned(res.overall.deltaBiasIndex)} unit={`${fmt(res.overall.biasIndexA, 1)} → ${fmt(res.overall.biasIndexB, 1)}`} />
            <Kpi label="p (Mann–Whitney)" value={fmtP(res.overall.mannWhitney?.pValue)} tone={res.overall.significant ? 'bad' : undefined} />
          </div>
          <div className="panel"><h2 className="h2 mb-3">{t('compare.flags')}</h2><Flags flags={[...(res.flags ?? []), ...(res.overall.flags ?? [])]} /></div>
          <DataTable tableId="compare.groups" columns={cols} rows={rows} rowKey={(r) => r.key} fill={false} maxHeight={480} />
        </div>
      )}
    </>
  );
}
