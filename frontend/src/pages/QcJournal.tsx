import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Pencil, Plus, Save, Trash2, X } from 'lucide-react';
import { api } from '../lib/api';
import type { MonitoringEvent, QcPoint } from '../lib/types';
import { t } from '../i18n';
import { fmt, fmtDate, fmtDateTime } from '../lib/format';
import { useIsAdmin } from '../lib/hooks';
import { useAuth } from '../lib/store';
import Modal from '../components/Modal';
import { CollapsibleSection } from '../components/Collapsible';
import DataTable, { Column } from '../components/DataTable';
import { ErrorBox, Field } from '../components/ui';

/** Виды событий реестра лаборатории (порядок — в выпадающем списке). */
export const QC_EVENT_TYPES = [
  'calibration', 'reagent_lot', 'calibrator_lot', 'control_lot', 'reagent_open', 'maintenance', 'repair',
  'part_replace', 'software_update', 'environment', 'qc', 'other',
];
/** Цвета линий событий на графике по видам. */
const EVENT_COLORS: Record<string, string> = {
  calibration: '#0e9384', reagent_lot: '#dc6803', calibrator_lot: '#b54708', control_lot: '#7847c7', reagent_open: '#f79009',
  maintenance: '#1570ef', repair: '#d92d20', part_replace: '#c11574', software_update: '#475467', environment: '#667085',
  qc: '#12b76a', baseline_reset: '#344054', other: '#98a2b3',
};
export const eventColor = (type: string) => EVENT_COLORS[type] ?? '#98a2b3';
export const eventTypeText = (type: string) => t(`monitoring.eventType_${type}`);
/** Время события на оси X: точное время, иначе — полдень дня события. */
export const eventX = (e: MonitoringEvent) => (e.eventAt ? new Date(e.eventAt).getTime() : new Date(`${e.eventDate}T12:00:00`).getTime());
export const eventWhen = (e: MonitoringEvent) => (e.eventAt ? fmtDateTime(e.eventAt) : fmtDate(e.eventDate));

/** Причины исключения точки контроля (коды совпадают с сервером). */
export const QC_REMOVE_REASONS = [
  'operator_error', 'material_problem', 'sample_problem', 'instrument_error', 'reagent_problem', 'calibration', 'repeat', 'test_entry', 'other',
];
export const reasonText = (r: string) => t(`qc.reason_${r}`);

/** События реестра для теста за период (включая события всего прибора); синтетические события контроля не нужны. */
export function useQcEvents(test: string, from: string, to: string) {
  return useQuery({
    queryKey: ['qc-events', test, from, to], enabled: !!test,
    queryFn: async () => (await api.get<MonitoringEvent[]>('/monitoring/events', { params: { testCode: test, from, to, qc: '0' } })).data ?? [],
  });
}

/** Значение для input type=datetime-local в локальном времени. */
const localInput = (d: Date) => {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`;
};

/** Модалка добавления/правки события реестра. */
function EventModal({ ev, test, equipments, defaultEq, onClose }: {
  ev: MonitoringEvent | null; test: string; equipments: [string, string][]; defaultEq: string; onClose: () => void;
}) {
  const qc = useQueryClient();
  const [at, setAt] = useState(ev ? localInput(new Date(ev.eventAt ?? `${ev.eventDate}T12:00:00`)) : localInput(new Date()));
  const [type, setType] = useState(ev?.eventType ?? 'calibration');
  const [eq, setEq] = useState(ev ? (ev.equipmentId ? String(ev.equipmentId) : '') : defaultEq);
  const [scope, setScope] = useState<'test' | 'equipment'>(ev && !ev.testCode && !ev.configId ? 'equipment' : 'test');
  const [lot, setLot] = useState(ev?.lot ?? '');
  const [desc, setDesc] = useState(ev?.description ?? '');
  const save = useMutation({
    mutationFn: async () => {
      const body = {
        configId: scope === 'test' ? ev?.configId ?? null : null,
        testCode: scope === 'test' ? (ev?.testCode || test) : '',
        equipmentId: eq ? Number(eq) : null,
        eventAt: new Date(at).toISOString(), eventType: type, lot: lot.trim(), description: desc.trim(),
      };
      return ev ? (await api.put(`/monitoring/events/${ev.id}`, body)).data : (await api.post('/monitoring/events', body)).data;
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ['qc-events'] });
      qc.invalidateQueries({ queryKey: ['monitoring-events'] });
      onClose();
    },
  });
  const valid = !!at && !Number.isNaN(new Date(at).getTime()) && (scope === 'test' || !!eq);
  return (
    <Modal title={ev ? t('qc.eventEdit') : t('qc.eventAdd')} onClose={onClose}
      footer={<>
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.close')}</button>
        <button className="btn" disabled={!valid || save.isPending} onClick={() => save.mutate()}>
          <Save className="icon-sm" />{save.isPending ? t('common.loading') : t('common.save')}
        </button>
      </>}>
      <div className="grid gap-4">
        <div className="form-grid grid-cols-2">
          <Field label={t('qc.eventAt')}><input className="input" type="datetime-local" value={at} onChange={(e) => setAt(e.target.value)} /></Field>
          <Field label={t('monitoring.eventType')}>
            <select className="input" value={type} onChange={(e) => setType(e.target.value)}>
              {[...QC_EVENT_TYPES, ...(QC_EVENT_TYPES.includes(type) ? [] : [type])].map((x) => <option key={x} value={x}>{eventTypeText(x)}</option>)}
            </select>
          </Field>
          <Field label={t('qc.equipment')}>
            <select className="input" value={eq} onChange={(e) => setEq(e.target.value)}>
              <option value="">{t('monitoring.eventNoEquipment')}</option>
              {equipments.map(([k, name]) => <option key={k} value={k}>{name}</option>)}
              {eq && !equipments.some(([k]) => k === eq) && <option value={eq}>id {eq}</option>}
            </select>
          </Field>
          <Field label={t('qc.eventScope')} hint={scope === 'equipment' && !eq ? <span className="text-danger">{t('qc.eventScopeNeedEq')}</span> : undefined}>
            <div className="flex gap-4 flex-wrap pt-1">
              <label className="check-control"><input type="radio" checked={scope === 'test'} onChange={() => setScope('test')} /><span>{t('qc.eventScope_test', { code: ev?.testCode || test })}</span></label>
              <label className="check-control"><input type="radio" checked={scope === 'equipment'} onChange={() => setScope('equipment')} /><span>{t('qc.eventScope_equipment')}</span></label>
            </div>
          </Field>
        </div>
        <Field label={t('monitoring.eventLot')}><input className="input" value={lot} maxLength={200} onChange={(e) => setLot(e.target.value)} /></Field>
        <Field label={t('monitoring.eventDescription')}>
          <textarea className="input input-area" rows={3} maxLength={4000} value={desc} onChange={(e) => setDesc(e.target.value)} />
        </Field>
        <ErrorBox error={save.error} />
      </div>
    </Modal>
  );
}

/** Реестр событий лаборатории по тесту (и событий всего прибора) за период. */
export function QcEventsRegistry({ test, events, loading, equipments, eq, eqName, collapsed = false, onToggle }: {
  collapsed?: boolean; onToggle?: () => void;
  test: string; events: MonitoringEvent[]; loading: boolean; equipments: [string, string][]; eq: string; eqName: (id: number) => string;
}) {
  const qc = useQueryClient();
  const isAdmin = useIsAdmin();
  const uid = useAuth((s) => s.user?.id);
  const [modal, setModal] = useState<{ ev: MonitoringEvent | null } | null>(null);
  const del = useMutation({
    mutationFn: async (id: number) => { await api.delete(`/monitoring/events/${id}`); },
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['qc-events'] }); qc.invalidateQueries({ queryKey: ['monitoring-events'] }); },
  });
  const canEdit = (e: MonitoringEvent) => (e.source ?? 'manual') === 'manual' && (isAdmin || e.createdBy === uid);
  const rows = [...events].filter((e) => !eq || e.equipmentId == null || String(e.equipmentId) === eq).reverse();
  const cols: Column<MonitoringEvent>[] = [
    { key: 'at', title: t('qc.eventAt'), render: eventWhen, value: (e) => e.eventDate, filterType: 'date' },
    {
      key: 'type', title: t('monitoring.colType'), value: (e) => eventTypeText(e.eventType), filterType: 'values',
      render: (e) => <span className="inline-flex items-center gap-1.5"><span className="inline-block w-2.5 h-2.5 rounded-full" style={{ background: eventColor(e.eventType) }} />{eventTypeText(e.eventType)}</span>,
    },
    { key: 'eq', title: t('qc.colEquipment'), render: (e) => (e.equipmentId ? eqName(e.equipmentId) : t('monitoring.eventNoEquipment')), value: (e) => (e.equipmentId ? eqName(e.equipmentId) : ''), filterType: 'values' },
    { key: 'scope', title: t('qc.eventScope'), render: (e) => (e.testCode || e.configId ? (e.testCode ?? test) : t('qc.eventScope_equipment')), value: (e) => (e.testCode ? 'test' : 'equipment'), filterType: 'values' },
    { key: 'lot', title: t('monitoring.eventLot'), render: (e) => e.lot || '—', value: (e) => e.lot ?? '', filterType: 'text' },
    { key: 'desc', title: t('monitoring.eventDescription'), render: (e) => e.description || '—', value: (e) => e.description ?? '', filterType: 'text' },
    { key: 'src', title: t('qc.eventSource'), render: (e) => t(`qc.eventSource_${e.source ?? 'manual'}`), value: (e) => e.source ?? 'manual', filterType: 'values' },
    {
      key: 'act', title: '', sortable: false,
      render: (e) => (canEdit(e) ? (
        <span className="inline-flex gap-1">
          <button className="btn-icon" title={t('common.edit')} onClick={() => setModal({ ev: e })}><Pencil className="icon-sm" /></button>
          <button className="btn-icon" title={t('common.delete')} disabled={del.isPending}
            onClick={() => { if (confirm(t('qc.eventConfirmDelete'))) del.mutate(e.id); }}><Trash2 className="icon-sm" /></button>
        </span>
      ) : null),
    },
  ];
  return (
    <CollapsibleSection title={t('qc.eventsTitle')} collapsed={collapsed} onToggle={() => onToggle?.()}
      actions={<button className="btn-secondary" disabled={!test} onClick={() => setModal({ ev: null })}><Plus className="icon-sm" />{t('qc.eventAdd')}</button>}>
      <p className="sub m-0">{t('qc.eventsHint')}</p>
      <ErrorBox error={del.error} />
      <DataTable tableId="qc.events" columns={cols} rows={rows} rowKey={(e) => e.id} loading={loading} empty={t('qc.eventsEmpty')} pageSize={20} />
      {modal && <EventModal ev={modal.ev} test={test} equipments={equipments} defaultEq={eq} onClose={() => setModal(null)} />}
    </CollapsibleSection>
  );
}

/** Модалка причины исключения точки контроля. */
export function ReasonModal({ point, onClose }: { point: QcPoint; onClose: () => void }) {
  const qc = useQueryClient();
  const [reason, setReason] = useState(point.removeReason ?? '');
  const [comment, setComment] = useState(point.removeComment ?? '');
  const save = useMutation({
    mutationFn: async (clear: boolean) => {
      await api.put(`/qc/points/${point.pointId}/reason`, clear ? { reason: '' } : { reason, comment: comment.trim() });
    },
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['qc-points'] }); onClose(); },
  });
  const valid = !!reason && (reason !== 'other' || comment.trim() !== '');
  return (
    <Modal title={t('qc.reasonTitle')} onClose={onClose}
      footer={<>
        {point.removeReason && (
          <button className="btn-danger mr-auto" disabled={save.isPending} onClick={() => save.mutate(true)}><Trash2 className="icon-sm" />{t('qc.reasonClear')}</button>
        )}
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.close')}</button>
        <button className="btn" disabled={!valid || save.isPending} onClick={() => save.mutate(false)}><Save className="icon-sm" />{t('common.save')}</button>
      </>}>
      <div className="grid gap-4">
        <div className="text-[0.9286rem] grid gap-0.5">
          <b>{fmtDateTime(point.measureDate)} · {point.equipmentName} · {t('qc.level', { n: point.levelRank })}</b>
          <span>{t('qc.colValue')}: {fmt(point.value, 4)} · {t('qc.colSeries')}: {point.seriesName || point.seriesId}</span>
          {!point.removed && <span className="text-warning">{t('qc.reasonNotRemoved')}</span>}
        </div>
        <Field label={t('qc.reason')}>
          <select className="input" value={reason} onChange={(e) => setReason(e.target.value)}>
            <option value="">{t('qc.reasonPick')}</option>
            {QC_REMOVE_REASONS.map((r) => <option key={r} value={r}>{reasonText(r)}</option>)}
          </select>
        </Field>
        <Field label={t('qc.reasonComment')} hint={reason === 'other' && !comment.trim() ? <span className="text-danger">{t('qc.reasonCommentRequired')}</span> : undefined}>
          <textarea className="input input-area" rows={3} maxLength={1000} value={comment} onChange={(e) => setComment(e.target.value)} />
        </Field>
        <ErrorBox error={save.error} />
      </div>
    </Modal>
  );
}

/** Таблица исключённых точек с причинами. */
export function RemovedPointsTable({ points, loading, onEdit, collapsed = false, onToggle }: {
  points: QcPoint[]; loading: boolean; onEdit: (p: QcPoint) => void; collapsed?: boolean; onToggle?: () => void;
}) {
  const rows = points.filter((p) => p.removed).reverse();
  const cols: Column<QcPoint>[] = [
    { key: 'date', title: t('qc.colDate'), render: (p) => fmtDateTime(p.measureDate), value: (p) => p.measureDay, filterType: 'date' },
    { key: 'eq', title: t('qc.colEquipment'), render: (p) => p.equipmentName, value: (p) => p.equipmentName, filterType: 'values' },
    { key: 'lvl', title: t('qc.colLevel'), render: (p) => t('qc.level', { n: p.levelRank }), value: (p) => p.levelRank, filterType: 'values' },
    { key: 'value', title: t('qc.colValue'), render: (p) => fmt(p.value, 4), value: (p) => p.value, align: 'right', filterType: 'number' },
    { key: 'series', title: t('qc.colSeries'), render: (p) => p.seriesName || p.seriesId, value: (p) => p.seriesName, filterType: 'values' },
    {
      key: 'reason', title: t('qc.reason'), filterType: 'values', value: (p) => (p.removeReason ? reasonText(p.removeReason) : t('qc.reasonNone')),
      render: (p) => (p.removeReason ? reasonText(p.removeReason) : <span className="tag-low">{t('qc.reasonNone')}</span>),
    },
    { key: 'comment', title: t('qc.reasonComment'), render: (p) => p.removeComment || '—', value: (p) => p.removeComment ?? '', filterType: 'text' },
    { key: 'by', title: t('qc.reasonBy'), render: (p) => (p.removeReasonAt ? `${p.removeReasonBy ?? '—'}, ${fmtDateTime(p.removeReasonAt)}` : '—'), value: (p) => p.removeReasonBy ?? '', filterType: 'values' },
    { key: 'act', title: '', sortable: false, render: (p) => <button className="btn-icon" title={t('qc.reasonEdit')} onClick={() => onEdit(p)}><Pencil className="icon-sm" /></button> },
  ];
  return (
    <CollapsibleSection title={t('qc.removedTitle')} collapsed={collapsed} onToggle={() => onToggle?.()}>
      <p className="sub m-0">{t('qc.removedHint')}</p>
      <DataTable tableId="qc.removed" columns={cols} rows={rows} rowKey={(p) => p.pointId} loading={loading} empty={t('qc.removedEmpty')} pageSize={20} />
    </CollapsibleSection>
  );
}
