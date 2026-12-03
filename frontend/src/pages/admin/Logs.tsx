import { useState } from 'react';
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../lib/api';
import type { LogsMeta, LogsResponse, SystemLog } from '../../lib/types';
import { t } from '../../i18n';
import DataTable, { Column } from '../../components/DataTable';
import Modal from '../../components/Modal';
import { ActionField, ErrorBox, Field, Kpi, PageHeader, Pager } from '../../components/ui';
import { fmtTs, tr } from './fmt';
import { RefreshCw, RotateCcw, Trash2 } from 'lucide-react';

const LIMIT = 100;

/** Цветной бейдж уровня журнала. */
export function LevelTag({ level }: { level: string }) {
  const cls = level === 'critical' || level === 'error' ? 'tag-high' : level === 'warning' ? 'tag-low' : level === 'info' ? 'tag-info' : 'tag-muted';
  return <span className={cls}>{tr(`level.${level}`, level)}</span>;
}

const EMPTY = { level: '', module: '', from: '', to: '', q: '' };

/** Журнал системных событий и ошибок (таблица system_logs). */
export default function Logs() {
  const [f, setF] = useState(EMPTY);
  const [offset, setOffset] = useState(0);
  const [open, setOpen] = useState<SystemLog | null>(null);
  const [cleared, setCleared] = useState<number | null>(null);
  const qc = useQueryClient();
  const clear = useMutation({
    mutationFn: async () => (await api.delete<{ deleted: number }>('/admin/logs')).data,
    onSuccess: (d) => {
      setCleared(d?.deleted ?? 0);
      setOffset(0);
      qc.invalidateQueries({ queryKey: ['logs'] });
      qc.invalidateQueries({ queryKey: ['logs-meta'] });
    },
  });
  const onClear = () => { setCleared(null); if (confirm(t('logs.confirmClear'))) clear.mutate(); };
  const set = (k: keyof typeof EMPTY, v: string) => { setF((x) => ({ ...x, [k]: v })); setOffset(0); };

  const meta = useQuery({ queryKey: ['logs-meta'], queryFn: async () => (await api.get<LogsMeta>('/admin/logs/meta')).data });
  const list = useQuery({
    queryKey: ['logs', f, offset],
    placeholderData: keepPreviousData,
    queryFn: async () => {
      const params: Record<string, string | number> = { limit: LIMIT, offset };
      if (f.level) params.min_level = f.level;
      if (f.module) params.module = f.module;
      if (f.from) params.from = f.from;
      if (f.to) params.to = f.to;
      if (f.q.trim()) params.q = f.q.trim();
      return (await api.get<LogsResponse>('/admin/logs', { params })).data;
    },
  });

  const cols: Column<SystemLog>[] = [
    { key: 'ts', title: t('logs.col.ts'), width: '160px', render: (r) => <span className="whitespace-nowrap">{fmtTs(r.ts)}</span> },
    { key: 'level', value: (r) => r.level, title: t('logs.col.level'), width: '110px', render: (r) => <LevelTag level={r.level} /> },
    { key: 'module', value: (r) => tr(`module.${r.module}`, r.module), title: t('logs.col.module'), width: '120px', render: (r) => tr(`module.${r.module}`, r.module) },
    { key: 'message', filterType: 'text', title: t('logs.col.message'), render: (r) => <span className="break-words">{r.message}</span> },
    { key: 'user', value: (r) => r.username || '', title: t('logs.col.user'), width: '130px', render: (r) => r.username || '—' },
    { key: 'path', value: (r) => r.path || '', filterType: 'text', title: t('logs.col.path'), width: '200px', render: (r) => r.path ? <span className="font-mono text-[0.8571rem]">{r.path}{r.status ? ` · ${r.status}` : ''}</span> : '—' },
  ];

  const m = meta.data;
  return (
    <>
      <PageHeader title={t('logs.header')} sub={t('logs.sub')}
        actions={<button type="button" className="btn-danger" disabled={clear.isPending} onClick={onClear}><Trash2 className="icon-sm" />{clear.isPending ? t('common.loading') : t('logs.clear')}</button>} />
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
          <select className="input" value={f.level} onChange={(e) => set('level', e.target.value)}>
            <option value="">{t('logs.f.all')}</option>
            {(m?.levels ?? []).map((l) => <option key={l} value={l}>{t('logs.f.fromLevel', { level: tr(`level.${l}`, l) })}</option>)}
          </select>
        </Field>
        <Field label={t('logs.f.module')} className="w-[170px]">
          <select className="input" value={f.module} onChange={(e) => set('module', e.target.value)}>
            <option value="">{t('logs.f.all')}</option>
            {(m?.modules ?? []).map((x) => <option key={x} value={x}>{tr(`module.${x}`, x)}</option>)}
          </select>
        </Field>
        <Field label={t('common.from')} className="w-[160px]"><input className="input" type="date" value={f.from} onChange={(e) => set('from', e.target.value)} /></Field>
        <Field label={t('common.to')} className="w-[160px]"><input className="input" type="date" value={f.to} onChange={(e) => set('to', e.target.value)} /></Field>
        <Field label={t('common.search')} className="flex-1 min-w-[200px]">
          <input className="input" value={f.q} placeholder={t('logs.f.qPlaceholder')} onChange={(e) => set('q', e.target.value)} />
        </Field>
        <ActionField>
          <button type="button" className="btn-secondary" onClick={() => { setF(EMPTY); setOffset(0); }}><RotateCcw className="icon-sm" />{t('common.reset')}</button>
          <button type="button" className="btn-secondary" onClick={() => { list.refetch(); meta.refetch(); }}><RefreshCw className="icon-sm" />{t('common.refresh')}</button>
        </ActionField>
      </div>
      <DataTable tableId="admin.logs" serverPaged columns={cols} rows={list.data?.items ?? []} rowKey={(r) => r.id} loading={list.isLoading}
        empty={t('logs.empty')} onRowClick={setOpen} maxHeight={560} />
      <Pager total={list.data?.total ?? 0} limit={LIMIT} offset={offset} onChange={setOffset} />

      {open && (
        <Modal title={t('logs.details', { id: open.id })} onClose={() => setOpen(null)}>
          <div className="grid gap-2 text-[0.9286rem]">
            <div className="flex gap-2 items-center flex-wrap"><LevelTag level={open.level} /><span>{fmtTs(open.ts)}</span><span className="text-muted">{tr(`module.${open.module}`, open.module)}</span></div>
            <div className="font-medium break-words">{open.message}</div>
            {open.requestId && <div className="text-muted">{t('logs.requestId')}: <span className="font-mono">{open.requestId}</span></div>}
            {open.path && <div className="text-muted">{t('logs.col.path')}: <span className="font-mono">{open.path}{open.status ? ` · HTTP ${open.status}` : ''}</span></div>}
            {open.username && <div className="text-muted">{t('logs.col.user')}: {open.username}</div>}
            <pre className="m-0 p-3 rounded-[9px] bg-[#0f172a] text-[#e2e8f0] text-[0.8571rem] leading-[18px] overflow-auto max-h-[360px] whitespace-pre-wrap">
              {open.details == null ? t('logs.noDetails') : JSON.stringify(open.details, null, 2)}
            </pre>
          </div>
        </Modal>
      )}
    </>
  );
}
