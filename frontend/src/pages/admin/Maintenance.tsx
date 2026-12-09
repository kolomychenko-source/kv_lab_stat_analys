import { useEffect, useState } from 'react';
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Play, RefreshCw, RotateCcw, Save, Trash2 } from 'lucide-react';
import { api, errText } from '../../lib/api';
import type { DbStatsResponse, LogsMeta, LogsResponse, MaintenanceJob, MaintenanceStatus, SlowQuery, SystemLog } from '../../lib/types';
import { t } from '../../i18n';
import DataTable, { Column } from '../../components/DataTable';
import Modal from '../../components/Modal';
import Tabs from '../../components/Tabs';
import { ActionField, CheckField, ErrorBox, Field, Kpi, PageHeader, Pager } from '../../components/ui';
import { fmtTs, tr } from './fmt';
import { LevelTag } from './Logs';

type TabId = 'jobs' | 'pgstat' | 'logs';
const LOG_LIMIT = 100;
const LOG_EMPTY = { level: '', module: '', from: '', to: '', q: '' };

const num = (v: number, d = 1) => v.toLocaleString('ru-RU', { maximumFractionDigits: d, minimumFractionDigits: 0 });

/** Страница «Обслуживание БД»: вкладки «Регламентные задания», «Статистика PostgreSQL», «Журнал событий». */
export default function Maintenance() {
  const qc = useQueryClient();
  const [tab, setTab] = useState<TabId>('jobs');
  const st = useQuery({
    queryKey: ['maintenance'],
    queryFn: async () => (await api.get<MaintenanceStatus>('/admin/maintenance')).data,
    // пока какое-либо задание выполняется — обновляем состояние каждые 3 с
    refetchInterval: (q) => (q.state.data?.jobs.some((j) => j.running) ? 3000 : false),
  });
  const db = useQuery({ queryKey: ['db-stats'], queryFn: async () => (await api.get<DbStatsResponse>('/admin/db/stats')).data, enabled: tab === 'pgstat' });
  const [msg, setMsg] = useState<string | null>(null);
  const [open, setOpen] = useState<SlowQuery | null>(null);

  const run = useMutation({
    mutationFn: async (job: string) => (await api.post('/admin/maintenance/run', { job })).data,
    onSuccess: (_d, job) => { setMsg(t('maintenance.started', { job: t(`maintenance.job.${job}`) })); qc.invalidateQueries({ queryKey: ['maintenance'] }); },
    onError: (e) => setMsg(errText(e)),
  });

  const [form, setForm] = useState({ log: '', login: '', query: '', reset: false, monHour: '2', qcHour: '2', qcInterval: '15' });
  useEffect(() => {
    const s = st.data?.settings;
    if (s) setForm({ log: String(s.log_retention_days), login: String(s.login_stats_retention_days), query: String(s.query_stats_retention_days), reset: s.pg_stat_reset_daily,
      monHour: String(s.monitoring_collect_hour ?? 2), qcHour: String(s.qc_collect_hour ?? 2), qcInterval: String(s.qc_collect_interval_min ?? 15) });
  }, [st.data?.settings]);
  const hourOk = (v: string) => /^\d{1,2}$/.test(v) && Number(v) <= 23;
  const intervalOk = (v: string) => /^\d+$/.test(v) && (Number(v) === 0 || (Number(v) >= 5 && Number(v) <= 1440));
  const valid = [form.log, form.login, form.query].every((v) => /^\d+$/.test(v) && Number(v) > 0) && hourOk(form.monHour) && hourOk(form.qcHour) && intervalOk(form.qcInterval);
  const save = useMutation({
    mutationFn: async () => api.put('/admin/settings', {
      log_retention_days: form.log, login_stats_retention_days: form.login, query_stats_retention_days: form.query,
      pg_stat_reset_daily: form.reset ? 'true' : 'false',
      monitoring_collect_hour: String(Number(form.monHour)), qc_collect_hour: String(Number(form.qcHour)),
      qc_collect_interval_min: String(Number(form.qcInterval)),
    }),
    onSuccess: () => { setMsg(t('maintenance.saved')); qc.invalidateQueries({ queryKey: ['maintenance'] }); qc.invalidateQueries({ queryKey: ['settings'] }); },
    onError: (e) => setMsg(errText(e)),
  });

  // задания загрузки данных ЛИС: collect_qc может идти с внутридневным интервалом + ежедневной сверкой;
  // collect_monitoring — ежедневно в настраиваемый час; остальные — фиксированное расписание
  const schedText = (j: MaintenanceJob) => {
    if (j.intervalMin != null && j.intervalMin > 0) {
      return t('maintenance.scheduleInterval', { min: j.intervalMin, hour: String(j.hour ?? 2).padStart(2, '0') });
    }
    return j.hour != null
      ? t('maintenance.scheduleDaily', { hour: String(j.hour).padStart(2, '0') })
      : t(`maintenance.schedule.${j.job}`);
  };
  const jobCols: Column<MaintenanceJob>[] = [
    { key: 'job', value: (j) => t(`maintenance.job.${j.job}`), title: t('maintenance.col.job'), render: (j) => (
      <div className="whitespace-normal min-w-[220px]">
        <div className="font-semibold">{t(`maintenance.job.${j.job}`)}</div>
        <div className="text-muted text-[0.8571rem]">{t(`maintenance.jobHint.${j.job}`)}</div>
      </div>) },
    { key: 'schedule', value: (j) => schedText(j), title: t('maintenance.col.schedule'), render: (j) => (
      <span>{schedText(j)}{!j.enabled && <span className="tag-muted ml-2">{t('maintenance.disabled')}</span>}</span>) },
    { key: 'next', value: (j) => j.nextRunAt, title: t('maintenance.col.next'), render: (j) => (j.nextRunAt ? fmtTs(j.nextRunAt) : '—') },
    { key: 'last', value: (j) => j.lastRunAt, title: t('maintenance.col.last'), render: (j) => (j.lastRunAt ? fmtTs(j.lastRunAt) : t('maintenance.never')) },
    { key: 'status', value: (j) => (j.running ? t('maintenance.status.running') : j.lastStatus ? t(`maintenance.status.${j.lastStatus}`) : ''), title: t('maintenance.col.status'), render: (j) => (
      <div className="whitespace-normal max-w-[360px]">
        {j.running ? <span className="tag-info">{t('maintenance.status.running')}</span>
          : j.lastStatus ? <span className={j.lastStatus === 'ok' ? 'tag-ok' : 'tag-high'}>{t(`maintenance.status.${j.lastStatus}`)}</span> : '—'}
        {!j.running && j.lastRunAt && <span className="text-muted text-[0.8571rem] ml-2">{t('maintenance.duration', { ms: num(j.durationMs, 0) })}</span>}
        {!j.running && j.lastMessage && <div className="text-muted text-[0.8571rem] break-words">{j.lastMessage}</div>}
      </div>) },
    { key: 'act', hideable: false, sortable: false, title: t('common.actions'), align: 'right', render: (j) => (
      <button type="button" className="btn-secondary btn-sm" disabled={j.running || run.isPending} onClick={() => run.mutate(j.job)}>
        <Play className="icon-sm" />{t('maintenance.runNow')}
      </button>) },
  ];

  // ── вкладка «Журнал событий» (содержимое страницы Logs без собственного заголовка) ──
  const [lf, setLf] = useState(LOG_EMPTY);
  const [logOffset, setLogOffset] = useState(0);
  const [openLog, setOpenLog] = useState<SystemLog | null>(null);
  const [cleared, setCleared] = useState<number | null>(null);
  const clear = useMutation({
    mutationFn: async () => (await api.delete<{ deleted: number }>('/admin/logs')).data,
    onSuccess: (d) => {
      setCleared(d?.deleted ?? 0);
      setLogOffset(0);
      qc.invalidateQueries({ queryKey: ['logs'] });
      qc.invalidateQueries({ queryKey: ['logs-meta'] });
    },
  });
  const onClear = () => { setCleared(null); if (confirm(t('logs.confirmClear'))) clear.mutate(); };
  const setLog = (k: keyof typeof LOG_EMPTY, v: string) => { setLf((x) => ({ ...x, [k]: v })); setLogOffset(0); };
  const meta = useQuery({ queryKey: ['logs-meta'], queryFn: async () => (await api.get<LogsMeta>('/admin/logs/meta')).data, enabled: tab === 'logs' });
  const list = useQuery({
    queryKey: ['logs', lf, logOffset],
    placeholderData: keepPreviousData,
    enabled: tab === 'logs',
    queryFn: async () => {
      const params: Record<string, string | number> = { limit: LOG_LIMIT, offset: logOffset };
      if (lf.level) params.min_level = lf.level;
      if (lf.module) params.module = lf.module;
      if (lf.from) params.from = lf.from;
      if (lf.to) params.to = lf.to;
      if (lf.q.trim()) params.q = lf.q.trim();
      return (await api.get<LogsResponse>('/admin/logs', { params })).data;
    },
  });
  const logCols: Column<SystemLog>[] = [
    { key: 'ts', title: t('logs.col.ts'), width: '160px', render: (r) => <span className="whitespace-nowrap">{fmtTs(r.ts)}</span> },
    { key: 'level', value: (r) => r.level, title: t('logs.col.level'), width: '110px', render: (r) => <LevelTag level={r.level} /> },
    { key: 'module', value: (r) => tr(`module.${r.module}`, r.module), title: t('logs.col.module'), width: '120px', render: (r) => tr(`module.${r.module}`, r.module) },
    { key: 'message', filterType: 'text', title: t('logs.col.message'), render: (r) => <span className="break-words">{r.message}</span> },
    { key: 'user', value: (r) => r.username || '', title: t('logs.col.user'), width: '130px', render: (r) => r.username || '—' },
    { key: 'path', value: (r) => r.path || '', filterType: 'text', title: t('logs.col.path'), width: '200px', render: (r) => r.path ? <span className="font-mono text-[0.8571rem]">{r.path}{r.status ? ` · ${r.status}` : ''}</span> : '—' },
  ];
  const m = meta.data;

  const qCols: Column<SlowQuery>[] = [
    { key: 'query', filterType: 'text', title: t('maintenance.q.query'), render: (q) => (
      <button type="button" className="font-mono text-[0.8571rem] text-left text-primary-strong hover:underline truncate block max-w-[520px]"
        title={t('maintenance.q.expand')} onClick={() => setOpen(q)}>{q.query.replace(/\s+/g, ' ').slice(0, 140)}</button>) },
    { key: 'calls', title: t('maintenance.q.calls'), align: 'right', render: (q) => num(q.calls, 0) },
    { key: 'mean', value: (q) => q.mean_exec_time, title: t('maintenance.q.mean'), align: 'right', render: (q) => num(q.mean_exec_time, 2) },
    { key: 'total', value: (q) => q.total_exec_time, title: t('maintenance.q.total'), align: 'right', render: (q) => num(q.total_exec_time, 1) },
    { key: 'rows', title: t('maintenance.q.rows'), align: 'right', render: (q) => num(q.rows, 0) },
  ];

  return (
    <>
      <PageHeader title={t('maintenance.header')} sub={t('maintenance.sub')}
        actions={tab === 'logs' ? (
          <button type="button" className="btn-danger" disabled={clear.isPending} onClick={onClear}>
            <Trash2 className="icon-sm" />{clear.isPending ? t('common.loading') : t('logs.clear')}
          </button>) : undefined} />
      <Tabs<TabId> value={tab} onChange={setTab} items={[
        { key: 'jobs', label: t('maintenance.tab.jobs') },
        { key: 'pgstat', label: t('maintenance.tab.pgstat') },
        { key: 'logs', label: t('maintenance.tab.logs') },
      ]} />
      {msg && tab !== 'logs' && <div className="panel mb-3 text-[0.9286rem]">{msg}</div>}

      {tab === 'jobs' && (
        <>
          <ErrorBox error={st.error} />
          <section className="mb-5">
            <h2 className="h2 mb-2">{t('maintenance.jobsTitle')}</h2>
            <p className="sub m-0 mb-3">{t('maintenance.jobsHint', { tz: st.data?.tz ?? '' })}</p>
            <DataTable tableId="admin.maintenance.jobs" columns={jobCols} rows={st.data?.jobs ?? []} rowKey={(j) => j.job} loading={st.isLoading} fill={false} />
          </section>

          <section className="panel">
            <h2 className="h2 mb-1">{t('maintenance.settingsTitle')}</h2>
            <p className="sub m-0 mb-4">{t('maintenance.settingsHint')}</p>
            <div className="form-grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4">
              <Field label={t('settings.key.log_retention_days')}>
                <input className="input" type="number" min={1} value={form.log} onChange={(e) => setForm({ ...form, log: e.target.value })} />
              </Field>
              <Field label={t('settings.key.login_stats_retention_days')}>
                <input className="input" type="number" min={1} value={form.login} onChange={(e) => setForm({ ...form, login: e.target.value })} />
              </Field>
              <Field label={t('settings.key.query_stats_retention_days')}>
                <input className="input" type="number" min={1} value={form.query} onChange={(e) => setForm({ ...form, query: e.target.value })} />
              </Field>
              <CheckField label={t('settings.key.pg_stat_reset_daily')} checked={form.reset} onChange={(v) => setForm({ ...form, reset: v })}
                hint={t('settings.hint.pg_stat_reset_daily')} />
              <Field label={t('settings.key.monitoring_collect_hour')} hint={t('settings.hint.monitoring_collect_hour')}>
                <input className="input" type="number" min={0} max={23} value={form.monHour} onChange={(e) => setForm({ ...form, monHour: e.target.value })} />
              </Field>
              <Field label={t('settings.key.qc_collect_hour')} hint={t('settings.hint.qc_collect_hour')}>
                <input className="input" type="number" min={0} max={23} value={form.qcHour} onChange={(e) => setForm({ ...form, qcHour: e.target.value })} />
              </Field>
              <Field label={t('settings.key.qc_collect_interval_min')} hint={t('settings.hint.qc_collect_interval_min')}>
                <input className="input" type="number" min={0} max={1440} value={form.qcInterval} onChange={(e) => setForm({ ...form, qcInterval: e.target.value })} />
              </Field>
            </div>
            <div className="mt-4">
              <button type="button" className="btn" disabled={!valid || save.isPending} onClick={() => save.mutate()}>
                <Save className="icon-sm" />{t('common.save')}
              </button>
            </div>
          </section>

        </>
      )}

      {tab === 'pgstat' && (
        <>
          <ErrorBox error={db.error} />
          <section className="mb-5">
            <div className="flex items-start justify-between gap-3 flex-wrap mb-2">
              <div>
                <h2 className="h2">{t('maintenance.dbTitle')}</h2>
                <p className="sub m-0">{t('maintenance.dbHint')}</p>
              </div>
              <button type="button" className="btn-secondary" disabled={db.isFetching} onClick={() => db.refetch()}>
                <RefreshCw className="icon-sm" />{t('common.refresh')}
              </button>
            </div>
            <DataTable tableId="admin.maintenance.queries" columns={qCols} rows={db.data?.items ?? []} rowKey={(q) => q.query} loading={db.isLoading} fill={false} maxHeight={480}
              empty={db.data && !db.data.available ? t('maintenance.pgStatUnavailable') : t('common.empty')} />
          </section>

          {open && (
            <Modal title={t('maintenance.q.full')} onClose={() => setOpen(null)} width="max-w-4xl">
              <pre className="font-mono text-[0.8571rem] whitespace-pre-wrap break-words bg-subtle rounded-[9px] p-3 m-0 max-h-[60vh] overflow-auto">{open.query}</pre>
              <div className="grid grid-cols-2 sm:grid-cols-5 gap-3 mt-3 text-[0.9286rem]">
                <div><div className="label">{t('maintenance.q.calls')}</div>{num(open.calls, 0)}</div>
                <div><div className="label">{t('maintenance.q.mean')}</div>{num(open.mean_exec_time, 2)}</div>
                <div><div className="label">{t('maintenance.q.stddev')}</div>{num(open.stddev_exec_time, 2)}</div>
                <div><div className="label">{t('maintenance.q.total')}</div>{num(open.total_exec_time, 1)}</div>
                <div><div className="label">{t('maintenance.q.rows')}</div>{num(open.rows, 0)}</div>
              </div>
            </Modal>
          )}
        </>
      )}

      {tab === 'logs' && (
        <>
          <ErrorBox error={meta.error || list.error || clear.error} />
          {cleared != null && <div className="tag-ok inline-block mb-3">{t('logs.cleared', { n: cleared })}</div>}
          <div className="grid grid-cols-2 lg:grid-cols-4 gap-3 mb-4">
            <Kpi label={t('logs.kpi.total')} value={m?.total ?? '—'} />
            <Kpi label={t('logs.kpi.errors24h')} value={m?.errors24h ?? '—'} tone={m && m.errors24h > 0 ? 'bad' : 'ok'} />
            <Kpi label={t('logs.kpi.retention')} value={m?.retentionDays ?? '—'} unit={t('logs.kpi.days')} />
            <Kpi label={t('logs.kpi.minLevel')} value={m ? tr(`level.${m.minLevel}`, m.minLevel) : '—'} unit={m?.dropped ? t('logs.kpi.dropped', { n: m.dropped }) : undefined} />
          </div>
          <div className="filter-row">
            <Field label={t('logs.f.level')} className="w-[170px]">
              <select className="input" value={lf.level} onChange={(e) => setLog('level', e.target.value)}>
                <option value="">{t('logs.f.all')}</option>
                {(m?.levels ?? []).map((l) => <option key={l} value={l}>{t('logs.f.fromLevel', { level: tr(`level.${l}`, l) })}</option>)}
              </select>
            </Field>
            <Field label={t('logs.f.module')} className="w-[170px]">
              <select className="input" value={lf.module} onChange={(e) => setLog('module', e.target.value)}>
                <option value="">{t('logs.f.all')}</option>
                {(m?.modules ?? []).map((x) => <option key={x} value={x}>{tr(`module.${x}`, x)}</option>)}
              </select>
            </Field>
            <Field label={t('common.from')} className="w-[160px]"><input className="input" type="date" value={lf.from} onChange={(e) => setLog('from', e.target.value)} /></Field>
            <Field label={t('common.to')} className="w-[160px]"><input className="input" type="date" value={lf.to} onChange={(e) => setLog('to', e.target.value)} /></Field>
            <Field label={t('common.search')} className="flex-1 min-w-[200px]">
              <input className="input" value={lf.q} placeholder={t('logs.f.qPlaceholder')} onChange={(e) => setLog('q', e.target.value)} />
            </Field>
            <ActionField>
              <button type="button" className="btn-secondary" onClick={() => { setLf(LOG_EMPTY); setLogOffset(0); }}><RotateCcw className="icon-sm" />{t('common.reset')}</button>
              <button type="button" className="btn-secondary" onClick={() => { list.refetch(); meta.refetch(); }}><RefreshCw className="icon-sm" />{t('common.refresh')}</button>
            </ActionField>
          </div>
          <DataTable tableId="admin.logs" serverPaged columns={logCols} rows={list.data?.items ?? []} rowKey={(r) => r.id} loading={list.isLoading}
            empty={t('logs.empty')} onRowClick={setOpenLog} maxHeight={560} />
          <Pager total={list.data?.total ?? 0} limit={LOG_LIMIT} offset={logOffset} onChange={setLogOffset} />

          {openLog && (
            <Modal title={t('logs.details', { id: openLog.id })} onClose={() => setOpenLog(null)}>
              <div className="grid gap-2 text-[0.9286rem]">
                <div className="flex gap-2 items-center flex-wrap"><LevelTag level={openLog.level} /><span>{fmtTs(openLog.ts)}</span><span className="text-muted">{tr(`module.${openLog.module}`, openLog.module)}</span></div>
                <div className="font-medium break-words">{openLog.message}</div>
                {openLog.requestId && <div className="text-muted">{t('logs.requestId')}: <span className="font-mono">{openLog.requestId}</span></div>}
                {openLog.path && <div className="text-muted">{t('logs.col.path')}: <span className="font-mono">{openLog.path}{openLog.status ? ` · HTTP ${openLog.status}` : ''}</span></div>}
                {openLog.username && <div className="text-muted">{t('logs.col.user')}: {openLog.username}</div>}
                <pre className="m-0 p-3 rounded-[9px] bg-[#0f172a] text-[#e2e8f0] text-[0.8571rem] leading-[18px] overflow-auto max-h-[360px] whitespace-pre-wrap">
                  {openLog.details == null ? t('logs.noDetails') : JSON.stringify(openLog.details, null, 2)}
                </pre>
              </div>
            </Modal>
          )}
        </>
      )}
    </>
  );
}
