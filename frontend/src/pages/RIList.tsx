import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckCircle2, Clock, Eye, Loader2, Plus, Trash2, XCircle } from 'lucide-react';
import { api } from '../lib/api';
import type { RIStudy } from '../lib/types';
import { t } from '../i18n';
import { fmtDate, fmtDateTime, sexLabel } from '../lib/format';
import { useAuth } from '../lib/store';
import DataTable, { Column } from '../components/DataTable';
import { ErrorBox, HelpBlock, PageHeader } from '../components/ui';
import RICreateModal from './RICreateModal';

/** Иконка статуса исследования. */
export function RIStatusIcon({ status }: { status: string }) {
  const title = t(`status.${status || 'pending'}`);
  if (status === 'done') return <span title={title} className="inline-flex items-center gap-1 text-success"><CheckCircle2 className="icon-sm" />{title}</span>;
  if (status === 'error') return <span title={title} className="inline-flex items-center gap-1 text-danger"><XCircle className="icon-sm" />{title}</span>;
  if (status === 'running') return <span title={title} className="inline-flex items-center gap-1 text-primary-strong"><Loader2 className="icon-sm animate-spin" />{title}</span>;
  return <span title={title} className="inline-flex items-center gap-1 text-muted"><Clock className="icon-sm" />{title}</span>;
}

export default function RIList() {
  const [open, setOpen] = useState(false);
  const nav = useNavigate();
  const qc = useQueryClient();
  const user = useAuth((s) => s.user);
  const q = useQuery({
    queryKey: ['ri-studies'],
    queryFn: async () => (await api.get<{ items: RIStudy[]; total: number }>('/ri/studies')).data,
    refetchInterval: (query) => (query.state.data?.items ?? []).some((r) => r.status === 'pending' || r.status === 'running') ? 3000 : false,
  });
  const del = useMutation({
    mutationFn: async (id: number) => api.delete(`/ri/studies/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['ri-studies'] }),
  });
  const canDelete = (r: RIStudy) => user?.role === 'admin' || (user != null && r.createdBy === user.id);
  const cols: Column<RIStudy>[] = [
    { key: 'id', title: '№', render: (r) => r.id, align: 'right', width: '60px' },
    { key: 'test', title: t('ri.col.test'), render: (r) => <span><span className="font-semibold">{r.testCode}</span> <span className="text-muted">{r.testName}</span></span> },
    { key: 'sex', title: t('ri.col.sex'), render: (r) => sexLabel(r.sex) },
    { key: 'groups', title: t('ri.col.groups'), render: (r) => (r.ageGroups ?? []).map((g) => g.label || `${g.min}–${g.max}`).join(', ') },
    { key: 'period', title: t('ri.col.period'), render: (r) => `${fmtDate(r.periodFrom)} — ${fmtDate(r.periodTo)}` },
    { key: 'analyzer', title: t('ri.col.analyzer'), render: (r) => r.analyzer ? <span>{r.analyzer}{r.equipment?.code ? <span className="text-muted"> ({r.equipment.code})</span> : null}</span> : <span className="text-muted">{t('ri.analyzerAll')}</span> },
    { key: 'created', title: t('ri.col.created'), render: (r) => fmtDateTime(r.createdAt) },
    { key: 'status', title: t('ri.col.status'), render: (r) => <RIStatusIcon status={r.status} /> },
    {
      key: 'actions', title: '', align: 'right', render: (r) => (
        <div className="flex gap-2 justify-end">
          <button className="btn-secondary btn-sm" onClick={(e) => { e.stopPropagation(); nav(`/ri/${r.id}`); }}><Eye className="icon-sm" />{t('ri.open')}</button>
          {canDelete(r) && (
            <button className="btn-danger btn-sm" onClick={(e) => { e.stopPropagation(); if (confirm(t('ri.confirmDelete'))) del.mutate(r.id); }}>
              <Trash2 className="icon-sm" />{t('common.delete')}
            </button>
          )}
        </div>
      ),
    },
  ];
  return (
    <>
      <PageHeader title={t('ri.header')} sub={t('ri.sub')} actions={<button className="btn" onClick={() => setOpen(true)}><Plus className="icon-sm" />{t('ri.new')}</button>} />
      <HelpBlock helpKey="ri.help.list" />
      <div className="mt-3" />
      <ErrorBox error={q.error || del.error} />
      <DataTable columns={cols} rows={q.data?.items ?? []} rowKey={(r) => r.id} loading={q.isLoading} empty={t('ri.empty')} onRowClick={(r) => nav(`/ri/${r.id}`)} />
      {open && <RICreateModal onClose={() => setOpen(false)} />}
    </>
  );
}
