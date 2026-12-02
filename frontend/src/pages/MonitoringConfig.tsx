import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Calculator, Download, Play, Save, Trash2, X } from 'lucide-react';
import { api } from '../lib/api';
import type { EquipmentRef, MonitoringConfig, MonitoringGroup, MonitoringSex } from '../lib/types';
import { t } from '../i18n';
import { fmt, fmtDate, isoDate } from '../lib/format';
import { useAgeRanges, useIsAdmin, useTests } from '../lib/hooks';
import Modal from '../components/Modal';
import { ActionField, CheckField, ErrorBox, Field } from '../components/ui';
import EquipmentPicker, { useLisEquipment } from '../components/EquipmentPicker';
import { TestPicker } from '../components/Pickers';

/** Допустимые диапазоны параметров (сервер проверяет то же самое). */
const LIMITS = {
  ewmaLambda: [0.05, 0.5],
  cusumK: [0.25, 1],
  cusumH: [3, 10],
  minN: [10, 100],
} as const;

type NumKey = keyof typeof LIMITS;
const parseNum = (s: string) => Number(s.replace(',', '.'));
const inRange = (k: NumKey, s: string) => {
  const v = parseNum(s);
  return s.trim() !== '' && Number.isFinite(v) && v >= LIMITS[k][0] && v <= LIMITS[k][1] && (k !== 'minN' || Number.isInteger(v));
};
/** Список групп мониторинга (общий кэш для страницы и модалок). */
export const useMonitoringGroups = () =>
  useQuery({ queryKey: ['monitoring-groups'], queryFn: async () => (await api.get<MonitoringGroup[]>('/monitoring/groups')).data ?? [] });

const daysAgo = (n: number) => { const d = new Date(); d.setDate(d.getDate() - n); return isoDate(d); };

/**
 * Модалка создания/редактирования конфигурации мониторинга PBRTQC.
 * Для сохранённой конфигурации доступны пересчёт базовой линии и ручной сбор данных.
 */
export default function MonitoringConfigModal({ config, onClose, onSaved }: {
  config: MonitoringConfig | null;
  onClose: () => void;
  onSaved?: (c: MonitoringConfig) => void;
}) {
  const isAdmin = useIsAdmin();
  const qc = useQueryClient();
  const ranges = useAgeRanges();
  const equipment = useLisEquipment(true);
  const [cur, setCur] = useState<MonitoringConfig | null>(config);
  const tests = useTests();
  const groups = useMonitoringGroups();
  const [name, setName] = useState(config?.name ?? '');
  const [groupId, setGroupId] = useState<number | null>(config?.groupId ?? null);
  const [testCode, setTestCode] = useState(config?.testCode ?? '');
  const [sex, setSex] = useState<MonitoringSex>(config?.sex ?? 'both');
  const [ageIds, setAgeIds] = useState<number[]>(config?.ageRangeIds ?? []);
  const [eq, setEq] = useState<EquipmentRef | null>(config?.equipmentId ? { id: config.equipmentId } : null);
  const [vals, setVals] = useState<Record<NumKey, string>>({
    ewmaLambda: String(config?.ewmaLambda ?? 0.2),
    cusumK: String(config?.cusumK ?? 0.5),
    cusumH: String(config?.cusumH ?? 5),
    minN: String(config?.minN ?? 20),
  });
  const [active, setActive] = useState(config?.active ?? true);
  const [blFrom, setBlFrom] = useState(config?.baselineStart?.slice(0, 10) ?? daysAgo(60));
  const [blTo, setBlTo] = useState(config?.baselineEnd?.slice(0, 10) ?? daysAgo(1));
  const [runMode, setRunMode] = useState<'day' | 'range'>('day');
  const [runDate, setRunDate] = useState(daysAgo(1));
  const [runFrom, setRunFrom] = useState(daysAgo(30));
  const [runTo, setRunTo] = useState(daysAgo(1));
  const [msg, setMsg] = useState('');

  // Подпись выбранного прибора берём из справочника ЛИС (в конфигурации хранится только id)
  const eqRef: EquipmentRef | null = eq && !eq.name ? (() => {
    const e = equipment.data?.find((x) => x.id === eq.id);
    return e ? { id: e.id, code: e.code, name: e.name } : eq;
  })() : eq;

  const bad = (Object.keys(LIMITS) as NumKey[]).filter((k) => !inRange(k, vals[k]));
  const valid = name.trim() !== '' && testCode.trim() !== '' && bad.length === 0;
  // Тест выбирается из справочника; код, которого нет в справочнике, сохраняется как есть
  const catalogTest = tests.data?.find((x) => x.code === testCode.trim());
  const pickTest = (id: number | null) => {
    const x = tests.data?.find((v) => v.id === id);
    if (!x) return;
    setTestCode(x.code);
    if (!name.trim()) setName(x.name);
  };
  const refresh = () => {
    qc.invalidateQueries({ queryKey: ['monitoring-configs'] });
    qc.invalidateQueries({ queryKey: ['monitoring-stats'] });
    qc.invalidateQueries({ queryKey: ['monitoring-alerts'] });
    qc.invalidateQueries({ queryKey: ['monitoring-events'] });
  };

  const save = useMutation({
    mutationFn: async () => {
      const body = {
        name: name.trim(), groupId, testCode: testCode.trim(), sex, ageRangeIds: ageIds,
        ewmaLambda: parseNum(vals.ewmaLambda), cusumK: parseNum(vals.cusumK), cusumH: parseNum(vals.cusumH), minN: parseNum(vals.minN),
        active, equipmentId: eq?.id ?? null,
        // Базовая линия пересчитывается отдельной кнопкой — сохраняем текущие значения
        baselineStart: cur?.baselineStart ?? null, baselineEnd: cur?.baselineEnd ?? null,
        baselineTarget: cur?.baselineTarget ?? null, baselineSigma: cur?.baselineSigma ?? null,
      };
      return cur
        ? (await api.put<MonitoringConfig>(`/monitoring/configs/${cur.id}`, body)).data
        : (await api.post<MonitoringConfig>('/monitoring/configs', body)).data;
    },
    onSuccess: (c) => { setCur(c); setMsg(t('monitoring.saved')); refresh(); onSaved?.(c); },
  });
  const del = useMutation({
    mutationFn: async () => { await api.delete(`/monitoring/configs/${cur!.id}`); },
    onSuccess: () => { refresh(); onClose(); },
  });
  const baseline = useMutation({
    mutationFn: async () => (await api.post<MonitoringConfig>(`/monitoring/configs/${cur!.id}/baseline`, { from: blFrom, to: blTo })).data,
    onSuccess: (c) => { setCur(c); setMsg(t('monitoring.baselineRecalcSuccess')); refresh(); onSaved?.(c); },
  });
  const run = useMutation({
    mutationFn: async () => (await api.post<{ ok?: boolean; date?: string; status?: string; days?: number }>(
      `/monitoring/configs/${cur!.id}/run`, runMode === 'day' ? { date: runDate } : { from: runFrom, to: runTo })).data,
    onSuccess: (r) => {
      setMsg(r.status === 'started' ? t('monitoring.collectStarted', { days: r.days ?? 0 }) : t('monitoring.collectDone', { date: fmtDate(r.date ?? runDate) }));
      refresh();
    },
  });

  const numField = (k: NumKey, label: string, hint: string, step: string) => (
    <Field label={label} hint={!inRange(k, vals[k]) ? <span className="text-danger">{t('monitoring.rangeError')} ({hint})</span> : hint}>
      <input className="input" type="number" step={step} min={LIMITS[k][0]} max={LIMITS[k][1]} disabled={!isAdmin}
        value={vals[k]} onChange={(e) => setVals({ ...vals, [k]: e.target.value })} />
    </Field>
  );
  const toggleAge = (id: number) => setAgeIds(ageIds.includes(id) ? ageIds.filter((x) => x !== id) : [...ageIds, id]);
  const busy = save.isPending || del.isPending || baseline.isPending || run.isPending;

  return (
    <Modal title={cur ? t('monitoring.editConfig') : t('monitoring.addConfig')} onClose={onClose} width="max-w-3xl"
      footer={<>
        {isAdmin && cur && (
          <button className="btn-danger mr-auto" disabled={busy}
            onClick={() => { if (confirm(t('monitoring.confirmDeleteConfig'))) del.mutate(); }}>
            <Trash2 className="icon-sm" />{t('monitoring.deleteConfig')}
          </button>
        )}
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.close')}</button>
        {isAdmin && (
          <button className="btn" disabled={!valid || busy} onClick={() => { setMsg(''); save.mutate(); }}>
            <Save className="icon-sm" />{save.isPending ? t('common.loading') : t('common.save')}
          </button>
        )}
      </>}>
      <div className="grid gap-4">
        {isAdmin && (
          <Field label={t('monitoring.pickTest')} hint={testCode.trim() && !catalogTest && !tests.isLoading
            ? <span className="text-warning">{t('monitoring.testNotInCatalog', { code: testCode.trim() })}</span> : t('monitoring.pickTestHint')}>
            <TestPicker tests={tests.data ?? []} value={catalogTest?.id ?? null} onChange={pickTest} />
          </Field>
        )}
        <div className="form-grid grid-cols-2">
          <Field label={t('monitoring.name')} hint={t('monitoring.nameHint')}>
            <input className="input" value={name} maxLength={200} disabled={!isAdmin} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field label={t('monitoring.group')}>
            <select className="input" value={groupId ?? ''} disabled={!isAdmin}
              onChange={(e) => setGroupId(e.target.value ? Number(e.target.value) : null)}>
              <option value="">{t('monitoring.noGroup')}</option>
              {(groups.data ?? []).map((g) => <option key={g.id} value={g.id}>{g.name}</option>)}
            </select>
          </Field>
        </div>
        <div className="form-grid grid-cols-3">
          <Field label={t('monitoring.testCode')} hint={t('monitoring.testCodeHint')}>
            <input className="input font-mono" value={testCode} disabled={!isAdmin} onChange={(e) => setTestCode(e.target.value)} />
          </Field>
          <Field label={t('monitoring.sex')}>
            <select className="input" value={sex} disabled={!isAdmin} onChange={(e) => setSex(e.target.value as MonitoringSex)}>
              <option value="both">{t('monitoring.sexBoth')}</option>
              <option value="M">{t('monitoring.sexM')}</option>
              <option value="F">{t('monitoring.sexF')}</option>
            </select>
          </Field>
          <CheckField label={t('monitoring.active')} checked={active} disabled={!isAdmin} onChange={setActive} />
        </div>

        <div className="field">
          <span className="field-label">{t('monitoring.ageRanges')}</span>
          <div className="flex flex-wrap gap-2">
            {(ranges.data ?? []).filter((r) => r.isActive || ageIds.includes(r.id)).map((r) => (
              <label key={r.id} className="check-control">
                <input type="checkbox" checked={ageIds.includes(r.id)} disabled={!isAdmin} onChange={() => toggleAge(r.id)} />
                <span>{r.name}</span>
              </label>
            ))}
          </div>
          <span className="field-hint">{t('monitoring.ageRangesHint')}</span>
        </div>

        <Field label={t('monitoring.equipment')}>
          {isAdmin ? <EquipmentPicker value={eqRef} onChange={setEq} /> : <span>{eqRef ? (eqRef.name ?? eqRef.id) : t('monitoring.allEquipment')}</span>}
        </Field>

        <div className="form-grid grid-cols-4">
          {numField('ewmaLambda', t('monitoring.ewmaLambda'), t('monitoring.ewmaLambdaHint'), '0.05')}
          {numField('cusumK', t('monitoring.cusumK'), t('monitoring.cusumKHint'), '0.05')}
          {numField('cusumH', t('monitoring.cusumH'), t('monitoring.cusumHHint'), '0.5')}
          {numField('minN', t('monitoring.minN'), t('monitoring.minNHint'), '1')}
        </div>
        <ErrorBox error={save.error || del.error} />

        <div className="card p-4 grid gap-3">
          <h3 className="h2">{t('monitoring.baselineSection')}</h3>
          <p className="sub m-0">{t('monitoring.tooltipBaseline')}</p>
          {cur?.baselineTarget != null && cur?.baselineSigma != null ? (
            <div className="form-grid grid-cols-3">
              <Field label={t('monitoring.baselinePeriod')}><span>{fmtDate(cur.baselineStart)} — {fmtDate(cur.baselineEnd)}</span></Field>
              <Field label={t('monitoring.baselineTarget')}><span className="font-semibold">{fmt(cur.baselineTarget, 3)}</span></Field>
              <Field label={t('monitoring.baselineSigma')}><span className="font-semibold">{fmt(cur.baselineSigma, 3)}</span></Field>
            </div>
          ) : <span className="tag-muted w-fit">{t('monitoring.baselineNotSet')}</span>}
          {isAdmin && cur && (
            <div className="form-grid grid-cols-3">
              <Field label={t('monitoring.baselineFrom')}><input type="date" className="input" value={blFrom} onChange={(e) => setBlFrom(e.target.value)} /></Field>
              <Field label={t('monitoring.baselineTo')}><input type="date" className="input" value={blTo} onChange={(e) => setBlTo(e.target.value)} /></Field>
              <ActionField>
                <button className="btn-secondary" disabled={busy || !blFrom || !blTo || blFrom > blTo} onClick={() => { setMsg(''); baseline.mutate(); }}>
                  <Calculator className="icon-sm" />{baseline.isPending ? t('common.loading') : t('monitoring.recalcRun')}
                </button>
              </ActionField>
            </div>
          )}
          <ErrorBox error={baseline.error} />
        </div>

        {isAdmin && (
          <div className="card p-4 grid gap-3">
            <h3 className="h2">{t('monitoring.collectSection')}</h3>
            {!cur ? <span className="sub">{t('monitoring.saveFirst')}</span> : (
              <>
                <div className="flex gap-4 flex-wrap">
                  <label className="check-control"><input type="radio" checked={runMode === 'day'} onChange={() => setRunMode('day')} /><span>{t('monitoring.collectModeDay')}</span></label>
                  <label className="check-control"><input type="radio" checked={runMode === 'range'} onChange={() => setRunMode('range')} /><span>{t('monitoring.collectModeRange')}</span></label>
                </div>
                <div className="form-grid grid-cols-3">
                  {runMode === 'day' ? (
                    <Field label={t('monitoring.runCollectDate')}><input type="date" className="input" value={runDate} onChange={(e) => setRunDate(e.target.value)} /></Field>
                  ) : (
                    <>
                      <Field label={t('monitoring.dateFrom')}><input type="date" className="input" value={runFrom} onChange={(e) => setRunFrom(e.target.value)} /></Field>
                      <Field label={t('monitoring.dateTo')}><input type="date" className="input" value={runTo} onChange={(e) => setRunTo(e.target.value)} /></Field>
                    </>
                  )}
                  <ActionField>
                    <button className="btn-secondary" disabled={busy || (runMode === 'range' && (!runFrom || !runTo || runFrom > runTo))}
                      onClick={() => { setMsg(''); run.mutate(); }}>
                      {runMode === 'day' ? <Download className="icon-sm" /> : <Play className="icon-sm" />}
                      {run.isPending ? t('common.loading') : t('monitoring.collectRun')}
                    </button>
                  </ActionField>
                </div>
              </>
            )}
            <ErrorBox error={run.error} />
          </div>
        )}
        {msg && <div className="tag-ok w-fit">{msg}</div>}
      </div>
    </Modal>
  );
}
