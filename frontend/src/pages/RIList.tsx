import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { CheckCircle2, Clock, Eye, Loader2, Plus, Trash2, X, XCircle } from 'lucide-react';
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
  const [selectedIds, setSelectedIds] = useState<Set<number>>(new Set());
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

  const delMany = useMutation({
    mutationFn: async (ids: number[]) => { for (const id of ids) await api.delete(`/ri/studies/${id}`); },
    onSuccess: () => { setSelectedIds(new Set()); qc.invalidateQueries({ queryKey: ['ri-studies'] }); },
  });

  const canDelete = (r: RIStudy) => user?.role === 'admin' || (user != null && r.createdBy === user.id);

  const items = q.data?.items ?? [];
  // Выбирать можно только те исследования, которые текущий пользователь вправе удалить
  const selectableIds = items.filter(canDelete).map((r) => r.id);
  const allSelected = selectableIds.length > 0 && selectableIds.every((id) => selectedIds.has(id));
  const someSelected = selectedIds.size > 0 && !allSelected;

  const toggleSelect = (id: number) => setSelectedIds((prev) => {
    const next = new Set(prev); next.has(id) ? next.delete(id) : next.add(id); return next;
  });
  const toggleAll = () => setSelectedIds(allSelected ? new Set() : new Set(selectableIds));

  const cols: Column<RIStudy>[] = [
    // Колонка с чекбоксами: в заголовке «выбрать все», в ячейках — чекбокс для строк, доступных удалению
    {
      key: '__check', hideable: false, sortable: false,
      title: (
        <input
          type="checkbox"
          checked={allSelected}
          ref={(el) => { if (el) el.indeterminate = someSelected; }}
          onChange={toggleAll}
          onClick={(e) => e.stopPropagation()}
          className="cursor-pointer"
          disabled={selectableIds.length === 0}
        />
      ),
      width: '36px',
      align: 'center',
      render: (r) => canDelete(r) ? (
        <input
          type="checkbox"
          checked={selectedIds.has(r.id)}
          onChange={() => toggleSelect(r.id)}
          onClick={(e) => e.stopPropagation()}
          className="cursor-pointer"
        />
      ) : null,
    },
    { key: 'id', title: '№', render: (r) => r.id, align: 'right', width: '60px' },
    { key: 'test', value: (r) => `${r.testCode} ${r.testName ?? ''}`.trim(), title: t('ri.col.test'), render: (r) => <span><span className="font-semibold">{r.testCode}</span> <span className="text-muted">{r.testName}</span></span> },
    { key: 'sex', value: (r) => sexLabel(r.sex), title: t('ri.col.sex'), render: (r) => sexLabel(r.sex) },
    { key: 'groups', value: (r) => (r.ageGroups ?? []).map((g) => g.label || `${g.min}–${g.max}`).join(', '), title: t('ri.col.groups'), render: (r) => (r.ageGroups ?? []).map((g) => g.label || `${g.min}–${g.max}`).join(', ') },
    { key: 'period', value: (r) => r.periodFrom, title: t('ri.col.period'), render: (r) => `${fmtDate(r.periodFrom)} — ${fmtDate(r.periodTo)}` },
    { key: 'analyzer', value: (r) => r.analyzer || '', title: t('ri.col.analyzer'), render: (r) => r.analyzer ? <span>{r.analyzer}{r.equipment?.code ? <span className="text-muted"> ({r.equipment.code})</span> : null}</span> : <span className="text-muted">{t('ri.analyzerAll')}</span> },
    { key: 'created', value: (r) => r.createdAt, title: t('ri.col.created'), render: (r) => fmtDateTime(r.createdAt) },
    { key: 'status', value: (r) => r.status, title: t('ri.col.status'), render: (r) => <RIStatusIcon status={r.status} /> },
    {
      key: 'actions', hideable: false, sortable: false, title: '', align: 'right', render: (r) => (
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
      {/* Панель массового удаления */}
      {selectedIds.size > 0 && (
        <div className="flex flex-wrap items-center gap-3 mb-3 px-3 py-2 rounded-card bg-danger-soft border border-danger/30">
          <span className="text-sm font-semibold text-danger">{t('common.selected', { n: selectedIds.size })}</span>
          <button
            className="btn-danger btn-sm"
            disabled={delMany.isPending}
            onClick={() => { if (confirm(t('ri.confirmDeleteMany', { n: selectedIds.size }))) delMany.mutate([...selectedIds]); }}
          >
            <Trash2 className="icon-sm" />{t('common.deleteSelected')}
          </button>
          <button className="btn-secondary btn-sm" onClick={() => setSelectedIds(new Set())}>
            <X className="icon-sm" />{t('common.clearSelection')}
          </button>
          {delMany.isPending && <span className="text-muted text-sm">{t('common.loading')}</span>}
        </div>
      )}
      <ErrorBox error={q.error || del.error || delMany.error} />
      <DataTable tableId="ri.list" columns={cols} rows={items} rowKey={(r) => r.id} loading={q.isLoading} empty={t('ri.empty')} onRowClick={(r) => nav(`/ri/${r.id}`)} />
      {open && <RICreateModal onClose={() => setOpen(false)} />}
    </>
  );
}
