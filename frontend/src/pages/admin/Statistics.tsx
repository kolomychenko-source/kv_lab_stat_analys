import { useState } from 'react';
import { keepPreviousData, useQuery } from '@tanstack/react-query';
import { Bar, BarChart, CartesianGrid, Legend, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts';
import { api } from '../../lib/api';
import type { AggRow, LoginEvent, LoginStatsResponse, LoginSummary, QueryEvent, QueryStatsResponse, QuerySummary } from '../../lib/types';
import { t } from '../../i18n';
import DataTable, { Column } from '../../components/DataTable';
import { ActionField, ErrorBox, Field, Kpi, PageHeader, Pager } from '../../components/ui';
import { fmt as fmtNum } from '../../lib/format';
import { fmtTs, tr } from './fmt';
import { RotateCcw } from 'lucide-react';

const LIMIT = 50;
const KINDS = ['lis_stats', 'lis_tests', 'lis_equipment', 'report_build', 'report_rerun', 'compare', 'trend', 'schedule', 'ri_study'];

const clean = (o: Record<string, string | number>) => Object.fromEntries(Object.entries(o).filter(([, v]) => v !== '' && v != null));

function Card({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <section className="card p-4 min-w-0">
      <h2 className="text-[1.0714rem] font-semibold m-0 mb-3">{title}</h2>
      {children}
    </section>
  );
}

function DayChart({ data, keys }: { data: Record<string, unknown>[]; keys: { key: string; name: string; color: string }[] }) {
  if (!data.length) return <div className="text-muted text-[0.9286rem] py-10 text-center">{t('common.empty')}</div>;
  return (
    <ResponsiveContainer width="100%" height={240}>
      <BarChart data={data} margin={{ top: 4, right: 8, bottom: 0, left: -12 }}>
        <CartesianGrid strokeDasharray="3 3" stroke="var(--color-border)" />
        <XAxis dataKey="day" tick={{ fontSize: 11 }} />
        <YAxis allowDecimals={false} tick={{ fontSize: 11 }} />
        <Tooltip />
        <Legend wrapperStyle={{ fontSize: 12 }} />
        {keys.map((k) => <Bar key={k.key} dataKey={k.key} name={k.name} stackId="a" fill={k.color} />)}
      </BarChart>
    </ResponsiveContainer>
  );
}

const OkTag = ({ ok }: { ok: boolean }) => <span className={ok ? 'tag-ok' : 'tag-high'}>{ok ? t('stats.ok') : t('stats.fail')}</span>;

function Logins() {
  const [f, setF] = useState({ from: '', to: '', username: '', success: '' });
  const [offset, setOffset] = useState(0);
  const set = (k: keyof typeof f, v: string) => { setF((x) => ({ ...x, [k]: v })); setOffset(0); };
  const sum = useQuery({
    queryKey: ['stats-logins-sum', f.from, f.to],
    queryFn: async () => (await api.get<LoginSummary>('/admin/stats/logins/summary', { params: clean({ from: f.from, to: f.to }) })).data,
  });
  const list = useQuery({
    queryKey: ['stats-logins', f, offset], placeholderData: keepPreviousData,
    queryFn: async () => (await api.get<LoginStatsResponse>('/admin/stats/logins', { params: clean({ ...f, limit: LIMIT, offset }) })).data,
  });
  const s = sum.data;
  const cols: Column<LoginEvent>[] = [
    { key: 'ts', title: t('stats.col.ts'), width: '160px', render: (r) => fmtTs(r.ts) },
    { key: 'user', value: (r) => r.username || '', title: t('stats.col.user'), render: (r) => r.username || '—' },
    { key: 'ok', value: (r) => r.success, title: t('stats.col.result'), width: '110px', render: (r) => <OkTag ok={r.success} /> },
    { key: 'reason', value: (r) => (r.reason ? tr(`loginReason.${r.reason}`, r.reason) : ''), title: t('stats.col.reason'), render: (r) => r.reason ? tr(`loginReason.${r.reason}`, r.reason) : '—' },
    { key: 'src', value: (r) => r.authSource || '', title: t('stats.col.authSource'), width: '100px', render: (r) => r.authSource ? tr(`authSource.${r.authSource}`, r.authSource) : '—' },
    { key: 'ip', title: t('stats.col.ip'), width: '130px', render: (r) => <span className="font-mono text-[0.8571rem]">{r.ip || '—'}</span> },
  ];
  type U = LoginSummary['byUser'][number];
  const userCols: Column<U>[] = [
    { key: 'u', value: (r) => r.username, title: t('stats.col.user'), render: (r) => r.username },
    { key: 's', value: (r) => r.success, title: t('stats.col.success'), align: 'right', render: (r) => r.success },
    { key: 'f', value: (r: { failed: number }) => r.failed, title: t('stats.col.failed'), align: 'right', render: (r) => r.failed ? <span className="text-bad">{r.failed}</span> : 0 },
    { key: 'l', value: (r) => r.lastSuccess, title: t('stats.col.lastSuccess'), render: (r) => fmtTs(r.lastSuccess) },
  ];
  return (
    <>
      <ErrorBox error={sum.error || list.error} />
      <div className="filter-row">
        <Field label={t('common.from')} className="w-[160px]"><input className="input" type="date" value={f.from} onChange={(e) => set('from', e.target.value)} /></Field>
        <Field label={t('common.to')} className="w-[160px]"><input className="input" type="date" value={f.to} onChange={(e) => set('to', e.target.value)} /></Field>
        <Field label={t('stats.col.user')} className="w-[200px]"><input className="input" value={f.username} onChange={(e) => set('username', e.target.value)} /></Field>
        <Field label={t('stats.col.result')} className="w-[160px]">
          <select className="input" value={f.success} onChange={(e) => set('success', e.target.value)}>
            <option value="">{t('logs.f.all')}</option><option value="true">{t('stats.ok')}</option><option value="false">{t('stats.fail')}</option>
          </select>
        </Field>
        <ActionField><button type="button" className="btn-secondary" onClick={() => { setF({ from: '', to: '', username: '', success: '' }); setOffset(0); }}><RotateCcw className="icon-sm" />{t('common.reset')}</button></ActionField>
      </div>
      <p className="field-hint mt-0 mb-3">{t('stats.periodHint')}</p>
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3 mb-4">
        <Kpi label={t('stats.kpi.loginsTotal')} value={s?.total ?? '—'} />
        <Kpi label={t('stats.kpi.success')} value={s?.success ?? '—'} tone="ok" />
        <Kpi label={t('stats.kpi.failed')} value={s?.failed ?? '—'} tone={s && s.failed > 0 ? 'bad' : undefined} />
        <Kpi label={t('stats.kpi.uniqueUsers')} value={s?.uniqueUsers ?? '—'} />
      </div>
      <div className="grid gap-4 xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)] mb-4">
        <Card title={t('stats.byDay')}>
          <DayChart data={s?.byDay ?? []} keys={[{ key: 'success', name: t('stats.ok'), color: '#12b76a' }, { key: 'failed', name: t('stats.fail'), color: '#f04438' }]} />
        </Card>
        <Card title={t('stats.failedByIp')}>
          <DataTable tableId="stats.failedByIp" columns={[
            { key: 'ip', title: t('stats.col.ip'), render: (r: { ip: string; failed: number }) => <span className="font-mono text-[0.8571rem]">{r.ip || '—'}</span> },
            { key: 'f', value: (r: { failed: number }) => r.failed, title: t('stats.col.failed'), align: 'right', render: (r: { ip: string; failed: number }) => r.failed },
          ]} rows={s?.failedByIp ?? []} rowKey={(r) => r.ip} empty={t('stats.noFailed')} maxHeight={240} />
        </Card>
      </div>
      <Card title={t('stats.byUser')}>
        <DataTable tableId="stats.loginUsers" columns={userCols} rows={s?.byUser ?? []} rowKey={(r) => r.username} loading={sum.isLoading} maxHeight={260} />
      </Card>
      <div className="mt-4">
        <Card title={t('stats.loginEvents')}>
          <DataTable tableId="stats.loginEvents" serverPaged columns={cols} rows={list.data?.items ?? []} rowKey={(r) => r.id} loading={list.isLoading} empty={t('stats.noEvents')} maxHeight={420} />
          <Pager total={list.data?.total ?? 0} limit={LIMIT} offset={offset} onChange={setOffset} />
        </Card>
      </div>
    </>
  );
}

function Queries() {
  const [f, setF] = useState({ from: '', to: '', kind: '', test_code: '', success: '' });
  const [offset, setOffset] = useState(0);
  const set = (k: keyof typeof f, v: string) => { setF((x) => ({ ...x, [k]: v })); setOffset(0); };
  const sum = useQuery({
    queryKey: ['stats-queries-sum', f.from, f.to],
    queryFn: async () => (await api.get<QuerySummary>('/admin/stats/queries/summary', { params: clean({ from: f.from, to: f.to }) })).data,
  });
  const list = useQuery({
    queryKey: ['stats-queries', f, offset], placeholderData: keepPreviousData,
    queryFn: async () => (await api.get<QueryStatsResponse>('/admin/stats/queries', { params: clean({ ...f, limit: LIMIT, offset }) })).data,
  });
  const s = sum.data;
  const kindLabel = (k: string) => tr(`queryKind.${k}`, k);
  const aggCols = (first: string, label: (r: AggRow) => string): Column<AggRow>[] => [
    { key: 'k', value: (r) => label(r), title: first, render: (r) => label(r) },
    { key: 'c', value: (r) => r.count, title: t('stats.col.count'), align: 'right', render: (r) => r.count },
    { key: 'f', value: (r: { failed: number }) => r.failed, title: t('stats.col.failed'), align: 'right', render: (r) => r.failed ? <span className="text-bad">{r.failed}</span> : 0 },
    { key: 'ms', value: (r: { avgMs?: number; durationMs?: number }) => r.avgMs ?? r.durationMs ?? null, title: t('stats.col.avgMs'), align: 'right', render: (r) => fmtNum(r.avgMs, 0) },
    { key: 'r', value: (r) => r.rows, title: t('stats.col.rows'), align: 'right', render: (r) => fmtNum(r.rows, 0) },
  ];
  const cols: Column<QueryEvent>[] = [
    { key: 'ts', title: t('stats.col.ts'), width: '160px', render: (r) => fmtTs(r.ts) },
    { key: 'user', value: (r) => r.username || '', title: t('stats.col.user'), width: '130px', render: (r) => r.username || '—' },
    { key: 'kind', value: (r) => kindLabel(r.kind), title: t('stats.col.kind'), width: '160px', render: (r) => kindLabel(r.kind) },
    { key: 'test', value: (r) => r.testCode || '', title: t('stats.col.test'), width: '110px', render: (r) => <span className="font-mono text-[0.8571rem]">{r.testCode || '—'}</span> },
    { key: 'ms', value: (r: { avgMs?: number; durationMs?: number }) => r.avgMs ?? r.durationMs ?? null, title: t('stats.col.durationMs'), align: 'right', width: '110px', render: (r) => fmtNum(r.durationMs, 0) },
    { key: 'rows', title: t('stats.col.rows'), align: 'right', width: '90px', render: (r) => fmtNum(r.rows, 0) },
    { key: 'ok', value: (r) => r.success, title: t('stats.col.result'), render: (r) => <span className="flex items-center gap-2"><OkTag ok={r.success} />{r.error && <span className="text-[0.8571rem] text-muted break-words">{r.error}</span>}</span> },
  ];
  const days = (s?.byDay ?? []).map((d) => ({ day: d.key, ok: d.count - d.failed, failed: d.failed }));
  return (
    <>
      <ErrorBox error={sum.error || list.error} />
      <div className="filter-row">
        <Field label={t('common.from')} className="w-[160px]"><input className="input" type="date" value={f.from} onChange={(e) => set('from', e.target.value)} /></Field>
        <Field label={t('common.to')} className="w-[160px]"><input className="input" type="date" value={f.to} onChange={(e) => set('to', e.target.value)} /></Field>
        <Field label={t('stats.col.kind')} className="w-[200px]">
          <select className="input" value={f.kind} onChange={(e) => set('kind', e.target.value)}>
            <option value="">{t('logs.f.all')}</option>
            {KINDS.map((k) => <option key={k} value={k}>{kindLabel(k)}</option>)}
          </select>
        </Field>
        <Field label={t('stats.col.test')} className="w-[140px]"><input className="input font-mono" value={f.test_code} onChange={(e) => set('test_code', e.target.value)} /></Field>
        <Field label={t('stats.col.result')} className="w-[160px]">
          <select className="input" value={f.success} onChange={(e) => set('success', e.target.value)}>
            <option value="">{t('logs.f.all')}</option><option value="true">{t('stats.ok')}</option><option value="false">{t('stats.fail')}</option>
          </select>
        </Field>
        <ActionField><button type="button" className="btn-secondary" onClick={() => { setF({ from: '', to: '', kind: '', test_code: '', success: '' }); setOffset(0); }}><RotateCcw className="icon-sm" />{t('common.reset')}</button></ActionField>
      </div>
      <p className="field-hint mt-0 mb-3">{t('stats.periodHint')}</p>
      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3 mb-4">
        <Kpi label={t('stats.kpi.queriesTotal')} value={s?.total ?? '—'} />
        <Kpi label={t('stats.kpi.success')} value={s ? s.total - s.failed : '—'} tone="ok" />
        <Kpi label={t('stats.kpi.errors')} value={s?.failed ?? '—'} tone={s && s.failed > 0 ? 'bad' : undefined} />
        <Kpi label={t('stats.kpi.avgMs')} value={s ? fmtNum(s.avgDurationMs, 0) : '—'} unit={s ? t('stats.kpi.p95', { ms: fmtNum(s.p95DurationMs, 0) }) : undefined} />
      </div>
      <div className="grid gap-4 xl:grid-cols-[minmax(0,2fr)_minmax(0,1fr)] mb-4">
        <Card title={t('stats.byDay')}>
          <DayChart data={days} keys={[{ key: 'ok', name: t('stats.ok'), color: '#2e90fa' }, { key: 'failed', name: t('stats.fail'), color: '#f04438' }]} />
        </Card>
        <Card title={t('stats.byKind')}>
          <DataTable tableId="stats.queryKinds" columns={aggCols(t('stats.col.kind'), (r) => kindLabel(r.key))} rows={s?.byKind ?? []} rowKey={(r) => r.key} maxHeight={240} />
        </Card>
      </div>
      <div className="grid gap-4 xl:grid-cols-2 mb-4">
        <Card title={t('stats.topTests')}>
          <DataTable tableId="stats.queryTests" columns={aggCols(t('stats.col.test'), (r) => r.label ? `${r.key} — ${r.label}` : r.key)} rows={s?.topTests ?? []} rowKey={(r) => r.key} maxHeight={300} />
        </Card>
        <Card title={t('stats.byUser')}>
          <DataTable tableId="stats.queryUsers" columns={aggCols(t('stats.col.user'), (r) => r.label || r.key)} rows={s?.byUser ?? []} rowKey={(r) => r.key} maxHeight={300} />
        </Card>
      </div>
      <Card title={t('stats.queryEvents')}>
        <DataTable tableId="stats.queryEvents" serverPaged columns={cols} rows={list.data?.items ?? []} rowKey={(r) => r.id} loading={list.isLoading} empty={t('stats.noEvents')} maxHeight={420} />
        <Pager total={list.data?.total ?? 0} limit={LIMIT} offset={offset} onChange={setOffset} />
      </Card>
    </>
  );
}

/** Статистика входов и построения запросов. */
export default function Statistics() {
  const [tab, setTab] = useState<'logins' | 'queries'>('logins');
  return (
    <>
      <PageHeader title={t('stats.header')} sub={t('stats.sub')} />
      <div className="flex gap-1 border-b border-line mb-4">
        {(['logins', 'queries'] as const).map((k) => (
          <button key={k} type="button" onClick={() => setTab(k)}
            className={`px-4 h-[38px] -mb-px border-b-2 text-[1rem] ${tab === k ? 'border-brand text-ink font-medium' : 'border-transparent text-muted hover:text-ink'}`}>
            {t(`stats.tab.${k}`)}
          </button>
        ))}
      </div>
      {tab === 'logins' ? <Logins /> : <Queries />}
    </>
  );
}
