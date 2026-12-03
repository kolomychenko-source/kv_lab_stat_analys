import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../lib/api';
import type { Schedule } from '../lib/types';
import { t } from '../i18n';
import { fmtDateTime, sexLabel } from '../lib/format';
import { useAgeRanges, useIsAdmin, useTests } from '../lib/hooks';
import DataTable, { Column } from '../components/DataTable';
import Modal from '../components/Modal';
import { CheckField, ErrorBox, Field, PageHeader, StatusTag } from '../components/ui';
import { AgeRangePicker, SexSelect, TestPicker } from '../components/Pickers';
import { FileText, Pencil, Play, Plus, Save, Trash2, X } from 'lucide-react';

export const PERIOD_TYPES = ['prev_week', 'prev_month', 'last_7_days', 'last_14_days', 'last_30_days'];
const CRON_PRESETS = [
  { expr: '0 6 * * 1', key: 'schedules.cronWeekly' },
  { expr: '0 6 1 * *', key: 'schedules.cronMonthly' },
  { expr: '0 6 * * *', key: 'schedules.cronDaily' },
];

function ScheduleModal({ item, onClose }: { item: Schedule | null; onClose: () => void }) {
  const tests = useTests(true);
  const ranges = useAgeRanges();
  const qc = useQueryClient();
  const [name, setName] = useState(item?.name ?? '');
  const [testId, setTestId] = useState<number | null>(item?.testId ?? null);
  const [sex, setSex] = useState(item?.sex ?? 0);
  const [ageRangeIds, setAgeRangeIds] = useState<number[]>(item?.ageRangeIds ?? []);
  const [periodType, setPeriodType] = useState(item?.periodType ?? 'prev_week');
  const [cronExpr, setCronExpr] = useState(item?.cronExpr ?? '0 6 * * 1');
  const [isActive, setIsActive] = useState(item?.isActive ?? true);
  const m = useMutation({
    mutationFn: async () => {
      const body = { name: name.trim(), testId, sex, ageRangeIds, periodType, cronExpr: cronExpr.trim(), isActive };
      return item ? api.put(`/schedules/${item.id}`, body) : api.post('/schedules', body);
    },
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['schedules'] }); onClose(); },
  });
  return (
    <Modal title={item ? t('schedules.edit') : t('schedules.new')} onClose={onClose} width="max-w-3xl"
      footer={<>
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.cancel')}</button>
        <button className="btn" disabled={!testId || !name.trim() || m.isPending} onClick={() => m.mutate()}><Save className="icon-sm" />{m.isPending ? t('common.loading') : t('common.save')}</button>
      </>}>
      <div className="grid gap-4">
        <Field label={t('schedules.name')}><input className="input" value={name} onChange={(e) => setName(e.target.value)} /></Field>
        <Field label={t('reports.test')}><TestPicker tests={tests.data ?? []} value={testId} onChange={setTestId} /></Field>
        <div className="form-grid grid-cols-2">
          <Field label={t('reports.sex')}><SexSelect value={sex} onChange={setSex} /></Field>
          <Field label={t('schedules.periodType')}>
            <select className="input" value={periodType} onChange={(e) => setPeriodType(e.target.value)}>
              {PERIOD_TYPES.map((p) => <option key={p} value={p}>{t(`period.${p}`)}</option>)}
            </select>
          </Field>
        </div>
        <Field label={t('reports.ageRanges')}><AgeRangePicker ranges={ranges.data ?? []} value={ageRangeIds} onChange={setAgeRangeIds} /></Field>
        <Field label={t('schedules.cron')} hint={t('schedules.cronHint')}>
          <input className="input font-mono" value={cronExpr} onChange={(e) => setCronExpr(e.target.value)} />
        </Field>
        <div className="flex gap-2 flex-wrap -mt-2">
          {CRON_PRESETS.map((p) => (
            <button type="button" key={p.expr} className="btn-secondary btn-sm" onClick={() => setCronExpr(p.expr)}>{t(p.key)}</button>
          ))}
        </div>
        <CheckField bare label={t('common.active')} checked={isActive} onChange={setIsActive} />
        <ErrorBox error={m.error} />
      </div>
    </Modal>
  );
}

export default function Schedules() {
  const isAdmin = useIsAdmin();
  const nav = useNavigate();
  const qc = useQueryClient();
  const [edit, setEdit] = useState<Schedule | null | undefined>(undefined);
  const q = useQuery({ queryKey: ['schedules'], queryFn: async () => (await api.get<Schedule[]>('/schedules')).data ?? [] });
  const ranges = useAgeRanges();
  const del = useMutation({
    mutationFn: async (id: number) => api.delete(`/schedules/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['schedules'] }),
  });
  const run = useMutation({
    mutationFn: async (id: number) => (await api.post<{ reportId: number }>(`/schedules/${id}/run`)).data,
    onSuccess: (d) => { qc.invalidateQueries({ queryKey: ['schedules'] }); qc.invalidateQueries({ queryKey: ['reports'] }); nav(`/reports/${d.reportId}`); },
  });
  const rangeNames = (ids: number[]) => {
    if (!ids?.length) return t('report.allAges');
    const m = new Map((ranges.data ?? []).map((r) => [r.id, r.name]));
    return ids.map((id) => m.get(id) ?? `#${id}`).join(', ');
  };
  const cols: Column<Schedule>[] = [
    { key: 'name', title: t('schedules.name'), render: (s) => <span className="font-semibold">{s.name}</span> },
    { key: 'test', value: (s) => `${s.testCode} ${s.testName ?? ''}`.trim(), title: t('reports.colTest'), render: (s) => <span>{s.testCode} <span className="text-muted">{s.testName}</span></span> },
    { key: 'sex', value: (s) => sexLabel(s.sex), title: t('reports.colSex'), render: (s) => sexLabel(s.sex) },
    { key: 'ages', value: (s) => rangeNames(s.ageRangeIds), title: t('reports.ageRanges'), render: (s) => <span className="text-[0.9286rem]">{rangeNames(s.ageRangeIds)}</span> },
    { key: 'period', value: (s) => t(`period.${s.periodType}`), title: t('schedules.periodType'), render: (s) => t(`period.${s.periodType}`) },
    { key: 'cron', value: (s) => s.cronExpr, title: t('schedules.cron'), render: (s) => <code>{s.cronExpr}</code> },
    { key: 'active', value: (s) => s.isActive, title: t('common.active'), render: (s) => s.isActive ? <span className="tag-ok">{t('common.yes')}</span> : <span className="tag-info">{t('common.no')}</span>, align: 'center' },
    { key: 'next', value: (s) => s.nextRunAt, title: t('schedules.nextRun'), render: (s) => fmtDateTime(s.nextRunAt) },
    {
      key: 'last', value: (s) => s.lastRunAt, title: t('schedules.lastRun'), render: (s) => s.lastRunAt
        ? <span className="flex items-center gap-2">{fmtDateTime(s.lastRunAt)} {s.lastStatus && <StatusTag status={s.lastStatus} />}</span>
        : '—',
    },
  ];
  cols.push({
    key: 'actions', hideable: false, sortable: false, title: '', align: 'right', render: (s) => (
      <span className="flex gap-2 justify-end">
        {s.lastReportId && <button className="btn-secondary btn-sm" onClick={(e) => { e.stopPropagation(); nav(`/reports/${s.lastReportId}`); }}><FileText className="icon-sm" />{t('schedules.lastReport')}</button>}
        {isAdmin && <>
          <button className="btn-secondary btn-sm" disabled={run.isPending} onClick={(e) => { e.stopPropagation(); run.mutate(s.id); }}><Play className="icon-sm" />{t('schedules.runNow')}</button>
          <button className="btn-secondary btn-sm" onClick={(e) => { e.stopPropagation(); setEdit(s); }}><Pencil className="icon-sm" />{t('common.edit')}</button>
          <button className="btn-danger btn-sm" onClick={(e) => { e.stopPropagation(); if (confirm(t('schedules.confirmDelete'))) del.mutate(s.id); }}><Trash2 className="icon-sm" />{t('common.delete')}</button>
        </>}
      </span>
    ),
  });
  return (
    <>
      <PageHeader title={t('schedules.header')} sub={t('schedules.sub')}
        actions={isAdmin ? <button className="btn" onClick={() => setEdit(null)}><Plus className="icon-sm" />{t('schedules.new')}</button> : undefined} />
      <ErrorBox error={q.error || del.error || run.error} />
      <DataTable tableId="schedules.list" columns={cols} rows={q.data ?? []} rowKey={(s) => s.id} loading={q.isLoading} empty={t('schedules.empty')} />
      {edit !== undefined && <ScheduleModal item={edit} onClose={() => setEdit(undefined)} />}
    </>
  );
}
