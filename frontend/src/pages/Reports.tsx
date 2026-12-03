import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../lib/api';
import type { EquipmentRef, Report } from '../lib/types';
import { equipmentLabel } from '../lib/types';
import { t } from '../i18n';
import { fmtDate, fmtDateTime, isoDate, sexLabel } from '../lib/format';
import { useAgeRanges, useIsAdmin, useTests } from '../lib/hooks';
import DataTable, { Column } from '../components/DataTable';
import Modal from '../components/Modal';
import { ActionField, ErrorBox, Field, PageHeader, StatusTag } from '../components/ui';
import { AgeRangePicker, SexSelect, TestPicker } from '../components/Pickers';
import { OutlierFields, OutlierOpts } from '../components/ChartControls';
import EquipmentPicker from '../components/EquipmentPicker';
import { Play, Plus, Trash2, X } from 'lucide-react';

function NewReportModal({ onClose }: { onClose: () => void }) {
  const tests = useTests(true);
  const ranges = useAgeRanges();
  const nav = useNavigate();
  const qc = useQueryClient();
  const today = new Date();
  const weekAgo = new Date(today.getTime() - 7 * 86400000);
  const [testId, setTestId] = useState<number | null>(null);
  const [sex, setSex] = useState(0);
  const [dateFrom, setDateFrom] = useState(isoDate(weekAgo));
  const [dateTo, setDateTo] = useState(isoDate(today));
  const [ageRangeIds, setAgeRangeIds] = useState<number[]>([]);
  const [title, setTitle] = useState('');
  const [equipment, setEquipment] = useState<EquipmentRef | null>(null);
  const [opts, setOpts] = useState<OutlierOpts>({ outlierMethod: 'none', outlierK: 0, minDailyN: 0 });
  const m = useMutation({
    mutationFn: async () => (await api.post<{ id: number }>('/reports', { testId, sex, dateFrom, dateTo, ageRangeIds, title, equipment, ...opts })).data,
    onSuccess: (d) => { qc.invalidateQueries({ queryKey: ['reports'] }); onClose(); nav(`/reports/${d.id}`); },
  });
  return (
    <Modal title={t('reports.new')} onClose={onClose} width="max-w-3xl"
      footer={<>
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.cancel')}</button>
        <button className="btn" disabled={!testId || m.isPending} onClick={() => m.mutate()}><Play className="icon-sm" />{m.isPending ? t('common.loading') : t('reports.run')}</button>
      </>}>
      <div className="grid gap-4">
        <Field label={t('reports.test')}><TestPicker tests={tests.data ?? []} value={testId} onChange={setTestId} /></Field>
        <div className="form-grid grid-cols-3">
          <Field label={t('reports.sex')}><SexSelect value={sex} onChange={setSex} /></Field>
          <Field label={t('reports.dateFrom')}><input type="date" className="input" value={dateFrom} onChange={(e) => setDateFrom(e.target.value)} /></Field>
          <Field label={t('reports.dateTo')}><input type="date" className="input" value={dateTo} onChange={(e) => setDateTo(e.target.value)} /></Field>
        </div>
        <Field label={t('reports.equipment')} hint={t('reports.equipmentHint')}><EquipmentPicker value={equipment} onChange={setEquipment} /></Field>
        <Field label={t('reports.ageRanges')}><AgeRangePicker ranges={ranges.data ?? []} value={ageRangeIds} onChange={setAgeRangeIds} /></Field>
        <div className="form-grid grid-cols-3"><OutlierFields value={opts} onChange={setOpts} /></div>
        <Field label={t('reports.title')} hint={t('reports.titleHint')}><input className="input" value={title} onChange={(e) => setTitle(e.target.value)} /></Field>
        <ErrorBox error={m.error} />
      </div>
    </Modal>
  );
}

export default function Reports() {
  const [open, setOpen] = useState(false);
  const [testCode, setTestCode] = useState('');
  const [status, setStatus] = useState('');
  const [selectedIds, setSelectedIds] = useState<Set<number>>(new Set());
  const nav = useNavigate();
  const isAdmin = useIsAdmin();
  const qc = useQueryClient();

  const q = useQuery({
    queryKey: ['reports', testCode, status],
    queryFn: async () => (await api.get<{ items: Report[]; total: number }>('/reports', { params: { test_code: testCode || undefined, status: status || undefined, limit: 200 } })).data,
    refetchInterval: (query) => (query.state.data?.items ?? []).some((r) => r.status === 'pending' || r.status === 'running') ? 3000 : false,
  });

  const del = useMutation({
    mutationFn: async (id: number) => api.delete(`/reports/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['reports'] }),
  });

  const delMany = useMutation({
    mutationFn: async (ids: number[]) => { for (const id of ids) await api.delete(`/reports/${id}`); },
    onSuccess: () => { setSelectedIds(new Set()); qc.invalidateQueries({ queryKey: ['reports'] }); },
  });

  const items = q.data?.items ?? [];
  // Выбирать можно только отчёты, которые разрешено удалять (только администратору)
  const selectableIds = isAdmin ? items.map((r) => r.id) : [];
  const allSelected = selectableIds.length > 0 && selectableIds.every((id) => selectedIds.has(id));
  const someSelected = selectedIds.size > 0 && !allSelected;

  const toggleSelect = (id: number) => setSelectedIds((prev) => {
    const next = new Set(prev); next.has(id) ? next.delete(id) : next.add(id); return next;
  });
  const toggleAll = () => setSelectedIds(allSelected ? new Set() : new Set(selectableIds));

  const cols: Column<Report>[] = [
    { key: 'id', title: '№', render: (r) => r.id, align: 'right', width: '60px' },
    { key: 'title', value: (r) => r.title || r.testCode, title: t('reports.colTitle'), render: (r) => <span className="font-semibold">{r.title || `${r.testCode}`}</span> },
    { key: 'test', value: (r) => `${r.testCode} ${r.testName ?? ''}`.trim(), title: t('reports.colTest'), render: (r) => <span>{r.testCode} <span className="text-muted">{r.testName}</span></span> },
    { key: 'sex', value: (r) => sexLabel(r.sex), title: t('reports.colSex'), render: (r) => sexLabel(r.sex) },
    { key: 'equipment', value: (r) => (r.equipment ? equipmentLabel(r.equipment) : t('equipment.all')), title: t('reports.colEquipment'), render: (r) => r.equipment ? equipmentLabel(r.equipment) : <span className="text-muted">{t('equipment.all')}</span> },
    { key: 'period', value: (r) => r.dateFrom, title: t('reports.colPeriod'), render: (r) => `${fmtDate(r.dateFrom)} — ${fmtDate(r.dateTo)}` },
    { key: 'source', value: (r) => t(`source.${r.source || 'manual'}`), title: t('reports.colSource'), render: (r) => t(`source.${r.source || 'manual'}`) },
    { key: 'status', value: (r) => r.status, title: t('reports.colStatus'), render: (r) => <StatusTag status={r.status} /> },
    { key: 'alerts', value: (r) => r.alertCount, title: t('reports.colAlerts'), render: (r) => r.alertCount > 0 ? <span className="tag-high">{r.alertCount}</span> : <span className="tag-ok">0</span>, align: 'center' },
    { key: 'created', value: (r) => r.createdAt, title: t('reports.colCreated'), render: (r) => fmtDateTime(r.createdAt) },
  ];

  if (isAdmin) {
    // Колонка с чекбоксами: в заголовке «выбрать все», в ячейках — чекбокс строки
    cols.unshift({
      key: '__check', hideable: false, sortable: false,
      title: (
        <input
          type="checkbox"
          checked={allSelected}
          ref={(el) => { if (el) el.indeterminate = someSelected; }}
          onChange={toggleAll}
          onClick={(e) => e.stopPropagation()}
          aria-label={t('common.selected', { n: selectableIds.length })}
          className="cursor-pointer"
        />
      ),
      width: '36px',
      align: 'center',
      render: (r) => (
        <input
          type="checkbox"
          checked={selectedIds.has(r.id)}
          onChange={() => toggleSelect(r.id)}
          onClick={(e) => e.stopPropagation()}
          className="cursor-pointer"
        />
      ),
    });
    // Кнопка удаления строки
    cols.push({
      key: 'actions', hideable: false, sortable: false, title: '', align: 'right', render: (r) => (
        <button className="btn-danger btn-sm" onClick={(e) => { e.stopPropagation(); if (confirm(t('reports.confirmDelete'))) del.mutate(r.id); }}>
          <Trash2 className="icon-sm" />{t('common.delete')}
        </button>
      ),
    });
  }

  return (
    <>
      <PageHeader title={t('reports.header')} sub={t('reports.sub')} actions={<button className="btn" onClick={() => setOpen(true)}><Plus className="icon-sm" />{t('reports.new')}</button>} />
      <div className="filter-row">
        <Field label={t('reports.colTest')} className="w-[220px]">
          <input className="input" placeholder={t('reports.filterTest')} value={testCode} onChange={(e) => setTestCode(e.target.value)} />
        </Field>
        <Field label={t('reports.colStatus')} className="w-[200px]">
          <select className="input" value={status} onChange={(e) => setStatus(e.target.value)}>
            <option value="">{t('reports.allStatuses')}</option>
            {['pending', 'running', 'done', 'partial', 'error'].map((s) => <option key={s} value={s}>{t(`status.${s}`)}</option>)}
          </select>
        </Field>
        <ActionField><span className="control-text">{t('common.total', { n: q.data?.total ?? 0 })}</span></ActionField>
      </div>
      {/* Панель массового удаления */}
      {selectedIds.size > 0 && (
        <div className="flex flex-wrap items-center gap-3 mb-3 px-3 py-2 rounded-card bg-danger-soft border border-danger/30">
          <span className="text-sm font-semibold text-danger">{t('common.selected', { n: selectedIds.size })}</span>
          <button
            className="btn-danger btn-sm"
            disabled={delMany.isPending}
            onClick={() => { if (confirm(t('reports.confirmDeleteMany', { n: selectedIds.size }))) delMany.mutate([...selectedIds]); }}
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
      <DataTable tableId="reports.list" serverPaged columns={cols} rows={items} rowKey={(r) => r.id} loading={q.isLoading} empty={t('reports.empty')} onRowClick={(r) => nav(`/reports/${r.id}`)} />
      {open && <NewReportModal onClose={() => setOpen(false)} />}
    </>
  );
}
