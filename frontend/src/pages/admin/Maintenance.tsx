import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Play, RefreshCw, Save } from 'lucide-react';
import { api, errText } from '../../lib/api';
import type { DbStatsResponse, MaintenanceJob, MaintenanceStatus, SlowQuery } from '../../lib/types';
import { t } from '../../i18n';
import DataTable, { Column } from '../../components/DataTable';
import Modal from '../../components/Modal';
import { CheckField, ErrorBox, Field, PageHeader } from '../../components/ui';
import { fmtTs } from './fmt';

const num = (v: number, d = 1) => v.toLocaleString('ru-RU', { maximumFractionDigits: d, minimumFractionDigits: 0 });

/** Страница «Обслуживание БД»: регламентные задания, медленные запросы PostgreSQL, сроки хранения. */
export default function Maintenance() {
  const qc = useQueryClient();
  const st = useQuery({
    queryKey: ['maintenance'],
    queryFn: async () => (await api.get<MaintenanceStatus>('/admin/maintenance')).data,
    // пока какое-либо задание выполняется — обновляем состояние каждые 3 с
    refetchInterval: (q) => (q.state.data?.jobs.some((j) => j.running) ? 3000 : false),
  });
  const db = useQuery({ queryKey: ['db-stats'], queryFn: async () => (await api.get<DbStatsResponse>('/admin/db/stats')).data });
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
      <PageHeader title={t('maintenance.header')} sub={t('maintenance.sub')} />
      <ErrorBox error={st.error || db.error} />
      {msg && <div className="panel mb-3 text-[0.9286rem]">{msg}</div>}

      <section className="mb-5">
        <h2 className="h2 mb-2">{t('maintenance.jobsTitle')}</h2>
        <p className="sub m-0 mb-3">{t('maintenance.jobsHint', { tz: st.data?.tz ?? '' })}</p>
        <DataTable tableId="admin.maintenance.jobs" columns={jobCols} rows={st.data?.jobs ?? []} rowKey={(j) => j.job} loading={st.isLoading} fill={false} />
      </section>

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
  );
}
