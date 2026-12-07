import { Fragment, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Calculator, Copy, Download, Play, Plus, Save, Trash2, X } from 'lucide-react';
import { api } from '../lib/api';
import type { EquipmentRef, MonitoringBaselineResult, MonitoringConfig, MonitoringGroup, MonitoringSeriesBaseline, MonitoringSex } from '../lib/types';
import { t } from '../i18n';
import { fmt, fmtDate, isoDate } from '../lib/format';
import { useAgeRanges, useIsAdmin, useTests } from '../lib/hooks';
import Modal from '../components/Modal';
import { ActionField, CheckField, ErrorBox, Field } from '../components/ui';
import EquipmentPicker, { useLisEquipment } from '../components/EquipmentPicker';
import { MultiTestPicker, TestPicker } from '../components/Pickers';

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
/** Коды алиасов QC из строки «код1, код2; код3» (без пустых и дублей). */
const parseAliases = (s: string) => [...new Set(s.split(/[,;\s]+/).map((x) => x.trim()).filter(Boolean))];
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
  // Отметка тестов, для которых уже есть хотя бы одна конфигурация
  const allConfigs = useQuery({
    queryKey: ['monitoring-configs'],
    queryFn: async () => (await api.get<MonitoringConfig[]>('/monitoring/configs')).data,
  });
  const configured = useMemo(() => {
    const m = new Map<string, number>();
    for (const c of allConfigs.data ?? []) {
      const k = c.testCode.trim().toLowerCase();
      if (k) m.set(k, (m.get(k) ?? 0) + 1);
    }
    return m;
  }, [allConfigs.data]);
  const [name, setName] = useState(config?.name ?? '');
  const [groupId, setGroupId] = useState<number | null>(config?.groupId ?? null);
  const [testCode, setTestCode] = useState(config?.testCode ?? '');
  const [sex, setSex] = useState<MonitoringSex>(config?.sex ?? 'both');
  const [ageIds, setAgeIds] = useState<number[]>(config?.ageRangeIds ?? []);
  const [eq, setEq] = useState<EquipmentRef | null>(config?.equipmentId ? { id: config.equipmentId } : null);
  // Алиасы контроля качества: коды тестов ЛИС, контрольные данные которых относятся к этому тесту
  const [aliases, setAliases] = useState((config?.qcAliases ?? []).join(', '));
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
  // Пакетное создание: одна конфигурация на каждый выбранный тест (только для новой конфигурации)
  const [multi, setMulti] = useState(false);
  const [multiIds, setMultiIds] = useState<number[]>([]);
  const [progress, setProgress] = useState<{ done: number; total: number } | null>(null);
  const [batchErrors, setBatchErrors] = useState<string[]>([]);
  const [blResult, setBlResult] = useState<MonitoringBaselineResult | null>(null);
  // Базовые линии ведутся по сериям: пол × возрастная группа × анализатор
  const baselines = useQuery({
    enabled: !!cur,
    queryKey: ['monitoring-baselines', cur?.id],
    // Сначала анализаторы, сводный ряд — в конце
    queryFn: async () => ((await api.get<MonitoringSeriesBaseline[]>(`/monitoring/configs/${cur!.id}/baselines`)).data ?? [])
      .sort((a, b) => (a.equipmentId == null ? 1 : 0) - (b.equipmentId == null ? 1 : 0) || (a.equipmentId ?? 0) - (b.equipmentId ?? 0)
        || b.sex.localeCompare(a.sex) || (a.ageRangeId ?? -1) - (b.ageRangeId ?? -1)),
  });
  const ageName = (id: number | null) => (id == null ? t('monitoring.ageRangeAggregate') : ranges.data?.find((r) => r.id === id)?.name ?? `id ${id}`);
  const eqName = (id: number | null, name?: string) => (id == null ? t('monitoring.equipCombined') : equipment.data?.find((e) => e.id === id)?.name || name || `id ${id}`);
  const sexName = (sx: string) => t(sx === 'M' ? 'monitoring.sexM' : sx === 'F' ? 'monitoring.sexF' : 'monitoring.sexBoth');
  /** Группировка серий по анализатору (порядок групп — как во входном списке). */
  const byEquipment = <T extends { equipmentId: number | null; equipmentName: string }>(list: T[]) => {
    const m = new Map<string, { id: number | null; name: string; items: T[] }>();
    list.forEach((x) => {
      const k = String(x.equipmentId ?? 'all');
      if (!m.has(k)) m.set(k, { id: x.equipmentId, name: x.equipmentName, items: [] });
      m.get(k)!.items.push(x);
    });
    return [...m.values()];
  };

  // Подпись выбранного прибора берём из справочника ЛИС (в конфигурации хранится только id)
  const eqRef: EquipmentRef | null = eq && !eq.name ? (() => {
    const e = equipment.data?.find((x) => x.id === eq.id);
    return e ? { id: e.id, code: e.code, name: e.name } : eq;
  })() : eq;

  const bad = (Object.keys(LIMITS) as NumKey[]).filter((k) => !inRange(k, vals[k]));
  const isMulti = multi && !cur;
  const valid = bad.length === 0 && (isMulti ? multiIds.length > 0 : name.trim() !== '' && testCode.trim() !== '');
  // Тест выбирается из справочника; код, которого нет в справочнике, сохраняется как есть
  const catalogTest = tests.data?.find((x) => x.code === testCode.trim());
  const pickTest = (id: number | null) => {
    const x = tests.data?.find((v) => v.id === id);
    if (!x) return;
    // Название подставляется из теста, если пустое или совпадало с названием предыдущего выбранного теста
    const prev = tests.data?.find((v) => v.code === testCode.trim());
    if (!name.trim() || (prev && name.trim() === prev.name)) setName(x.name);
    setTestCode(x.code);
  };
  const refresh = () => {
    qc.invalidateQueries({ queryKey: ['monitoring-configs'] });
    qc.invalidateQueries({ queryKey: ['monitoring-stats'] });
    qc.invalidateQueries({ queryKey: ['monitoring-alerts'] });
    qc.invalidateQueries({ queryKey: ['monitoring-events'] });
    qc.invalidateQueries({ queryKey: ['monitoring-series'] });
    qc.invalidateQueries({ queryKey: ['monitoring-baselines'] });
  };

  /**
   * Переход к новой конфигурации без закрытия окна.
   * copy=true — поля текущей формы остаются (кроме теста и названия), новая запись создаётся при сохранении.
   */
  const startNew = (copy: boolean) => {
    setCur(null);
    setBlResult(null);
    save.reset(); del.reset(); baseline.reset(); run.reset(); batch.reset();
    setBatchErrors([]); setMultiIds([]);
    setMsg(copy ? t('monitoring.newFromCopyHint') : '');
    if (copy) return;
    setName(''); setTestCode(''); setSex('both'); setAgeIds([]); setEq(null); setAliases(''); setActive(true);
    setVals({ ewmaLambda: '0.2', cusumK: '0.5', cusumH: '5', minN: '20' });
    setBlFrom(daysAgo(60)); setBlTo(daysAgo(1));
  };
  /** Общие поля конфигурации (без названия и теста). */
  const commonBody = () => ({
    groupId, sex, ageRangeIds: ageIds,
    ewmaLambda: parseNum(vals.ewmaLambda), cusumK: parseNum(vals.cusumK), cusumH: parseNum(vals.cusumH), minN: parseNum(vals.minN),
    active, equipmentId: eq?.id ?? null, qcAliases: parseAliases(aliases),
    baselineStart: null, baselineEnd: null, baselineTarget: null, baselineSigma: null,
  });
  const batch = useMutation({
    mutationFn: async () => {
      const list = (tests.data ?? []).filter((x) => multiIds.includes(x.id));
      const errors: string[] = [];
      const okIds: number[] = [];
      setProgress({ done: 0, total: list.length });
      setBatchErrors([]);
      // Последовательно: сервер проверяет каждую конфигурацию отдельно, ошибка одной не прерывает остальные
      for (let i = 0; i < list.length; i++) {
        const x = list[i];
        try {
          await api.post<MonitoringConfig>('/monitoring/configs', { ...commonBody(), name: x.name.trim() || x.code, testCode: x.code.trim() });
          okIds.push(x.id);
        } catch (e) {
          const err = e as { response?: { data?: { error?: string } }; message?: string };
          const code = err.response?.data?.error;
          errors.push(`${x.code} — ${x.name}: ${code ? t(`error.${code}`) : err.message ?? ''}`);
        }
        setProgress({ done: i + 1, total: list.length });
      }
      return { ok: okIds, errors, total: list.length };
    },
    onSuccess: (r) => {
      setBatchErrors(r.errors);
      setMultiIds((ids) => ids.filter((id) => !r.ok.includes(id)));
      setMsg(t('monitoring.batchResult', { ok: r.ok.length, total: r.total, failed: r.errors.length }));
      refresh();
    },
    onSettled: () => setProgress(null),
  });
  const save = useMutation({
    mutationFn: async () => {
      const body = {
        name: name.trim(), groupId, testCode: testCode.trim(), sex, ageRangeIds: ageIds,
        ewmaLambda: parseNum(vals.ewmaLambda), cusumK: parseNum(vals.cusumK), cusumH: parseNum(vals.cusumH), minN: parseNum(vals.minN),
        active, equipmentId: eq?.id ?? null, qcAliases: parseAliases(aliases),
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
    mutationFn: async () => (await api.post<MonitoringBaselineResult>(`/monitoring/configs/${cur!.id}/baseline`, { from: blFrom, to: blTo })).data,
    onSuccess: (r) => {
      setBlResult(r);
      setMsg(t('monitoring.baselineRecalcResult', { saved: r.saved, total: r.series.length, recomputed: r.recomputed }));
      refresh();
    },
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
  const busy = save.isPending || del.isPending || baseline.isPending || run.isPending || batch.isPending;

  return (
    <Modal title={cur ? `${t('monitoring.editConfig')}: ${cur.name}` : t('monitoring.addConfig')} onClose={onClose} width="max-w-4xl"
      footer={<>
        {isAdmin && cur && (
          <div className="mr-auto flex-1 min-w-0 flex flex-wrap gap-2">
            {/* Только иконки: подписи — во всплывающих подсказках */}
            <button className="btn-danger px-2.5" disabled={busy} title={t('monitoring.deleteConfig')} aria-label={t('monitoring.deleteConfig')}
              onClick={() => { if (confirm(t('monitoring.confirmDeleteConfig'))) del.mutate(); }}>
              <Trash2 className="icon-sm" />
            </button>
            <button className="btn-secondary px-2.5" disabled={busy} title={`${t('monitoring.newConfig')} — ${t('monitoring.newConfigHint')}`}
              aria-label={t('monitoring.newConfig')} onClick={() => startNew(false)}>
              <Plus className="icon-sm" />
            </button>
            <button className="btn-secondary px-2.5" disabled={busy} title={`${t('monitoring.copyConfig')} — ${t('monitoring.copyConfigHint')}`}
              aria-label={t('monitoring.copyConfig')} onClick={() => startNew(true)}>
              <Copy className="icon-sm" />
            </button>
          </div>
        )}
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.close')}</button>
        {isAdmin && (
          <button className="btn" disabled={!valid || busy} onClick={() => { setMsg(''); if (isMulti) batch.mutate(); else save.mutate(); }}>
            <Save className="icon-sm" />
            {progress ? t('monitoring.batchProgress', { done: progress.done, total: progress.total })
              : save.isPending ? t('common.loading')
              : isMulti ? t('monitoring.batchSave', { n: multiIds.length }) : t('common.save')}
          </button>
        )}
      </>}>
      <div className="grid gap-4">
        {isAdmin && !cur && (
          <div className="flex gap-4 flex-wrap" role="radiogroup" aria-label={t('monitoring.createMode')}>
            <label className="check-control"><input type="radio" checked={!multi} disabled={busy} onChange={() => setMulti(false)} /><span>{t('monitoring.createSingle')}</span></label>
            <label className="check-control"><input type="radio" checked={multi} disabled={busy} onChange={() => setMulti(true)} /><span>{t('monitoring.createMulti')}</span></label>
          </div>
        )}
        {isAdmin && (isMulti ? (
          <Field label={t('monitoring.pickTests')} hint={t('monitoring.pickTestsHint')}>
            <MultiTestPicker tests={tests.data ?? []} value={multiIds} onChange={setMultiIds} marks={configured} />
          </Field>
        ) : (
          <Field label={t('monitoring.pickTest')} hint={testCode.trim() && !catalogTest && !tests.isLoading
            ? <span className="text-warning">{t('monitoring.testNotInCatalog', { code: testCode.trim() })}</span> : t('monitoring.pickTestHint')}>
            <TestPicker tests={tests.data ?? []} value={catalogTest?.id ?? null} onChange={pickTest} marks={configured} />
          </Field>
        ))}
        <div className="form-grid grid-cols-2">
          {isMulti ? (
            <Field label={t('monitoring.name')}><span className="sub">{t('monitoring.batchNameHint')}</span></Field>
          ) : (
            <Field label={t('monitoring.name')} hint={t('monitoring.nameHint')}>
              <input className="input" value={name} maxLength={200} disabled={!isAdmin} onChange={(e) => setName(e.target.value)} />
            </Field>
          )}
          <Field label={t('monitoring.group')}>
            <select className="input" value={groupId ?? ''} disabled={!isAdmin}
              onChange={(e) => setGroupId(e.target.value ? Number(e.target.value) : null)}>
              <option value="">{t('monitoring.noGroup')}</option>
              {(groups.data ?? []).map((g) => <option key={g.id} value={g.id}>{g.name}</option>)}
            </select>
          </Field>
        </div>
        <div className="form-grid grid-cols-3">
          {isMulti ? <div /> : (
            <Field label={t('monitoring.testCode')} hint={t('monitoring.testCodeHint')}>
              <input className="input font-mono" value={testCode} disabled={!isAdmin} onChange={(e) => setTestCode(e.target.value)} />
            </Field>
          )}
          <Field label={t('monitoring.sex')}>
            <select className="input" value={sex} disabled={!isAdmin} onChange={(e) => setSex(e.target.value as MonitoringSex)}>
              <option value="both">{t('monitoring.sexBoth')}</option>
              <option value="M">{t('monitoring.sexM')}</option>
              <option value="F">{t('monitoring.sexF')}</option>
            </select>
          </Field>
          <CheckField label={t('monitoring.active')} checked={active} disabled={!isAdmin} onChange={setActive} />
        </div>
        <Field label={t('monitoring.qcAliases')} hint={parseAliases(aliases).length > 20
          ? <span className="text-danger">{t('error.too_many_aliases')}</span> : t('monitoring.qcAliasesHint')}>
          <input className="input font-mono" value={aliases} disabled={!isAdmin} maxLength={1000}
            placeholder={t('monitoring.qcAliasesPlaceholder')} onChange={(e) => setAliases(e.target.value)} />
        </Field>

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
        <ErrorBox error={save.error || del.error || batch.error} />
        {progress && (
          <div className="grid gap-1">
            <span className="text-[0.8571rem] text-muted">{t('monitoring.batchProgress', { done: progress.done, total: progress.total })}</span>
            <div className="h-1.5 rounded bg-subtle overflow-hidden">
              <div className="h-full bg-brand transition-all" style={{ width: `${progress.total ? (progress.done / progress.total) * 100 : 0}%` }} />
            </div>
          </div>
        )}
        {batchErrors.length > 0 && (
          <div className="grid gap-0.5 text-[0.8571rem] max-h-[160px] overflow-auto">
            <span className="font-medium text-danger">{t('monitoring.batchErrorsTitle', { n: batchErrors.length })}</span>
            {batchErrors.map((e, i) => <span key={i} className="text-muted break-words">{e}</span>)}
          </div>
        )}

        <div className="card p-4 grid gap-3 min-w-0">
          <h3 className="h2">{t('monitoring.baselineSection')}</h3>
          <p className="sub m-0">{t('monitoring.tooltipBaseline')}</p>
          {!cur ? <span className="sub">{t('monitoring.saveFirst')}</span> : (baselines.data ?? []).length === 0 ? (
            <span className="tag-muted w-fit">{t('monitoring.baselineNotSet')}</span>
          ) : (
            <div className="overflow-auto max-h-[260px] min-w-0">
              <table className="ri-table">
                <thead><tr>
                  <th>{t('monitoring.sex')}</th><th>{t('monitoring.colAgeRange')}</th>
                  <th>{t('monitoring.baselinePeriod')}</th><th className="text-right">{t('monitoring.colDays')}</th>
                  <th className="text-right">μ₀</th><th className="text-right">σ</th>
                </tr></thead>
                <tbody>
                  {byEquipment(baselines.data ?? []).map((g) => (
                    <Fragment key={String(g.id ?? 'all')}>
                      <tr className="bg-[var(--color-table-row-hover)]">
                        <td colSpan={6} className="font-semibold">
                          {eqName(g.id, g.name)}
                          {g.id == null && <span className="tag-muted ml-2">{t('monitoring.equipReferenceTag')}</span>}
                          <span className="text-muted font-normal ml-2">({g.items.length})</span>
                        </td>
                      </tr>
                      {g.items.map((b) => (
                        <tr key={`${b.sex}-${b.ageRangeId ?? 'all'}`}>
                          <td className="pl-5">{sexName(b.sex)}</td><td>{ageName(b.ageRangeId)}</td>
                          <td>{fmtDate(b.baselineStart)} — {fmtDate(b.baselineEnd)}</td><td className="text-right">{b.days}</td>
                          <td className="text-right font-semibold">{fmt(b.target, 3)}</td><td className="text-right">{fmt(b.sigma, 3)}</td>
                        </tr>
                      ))}
                    </Fragment>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {isAdmin && cur && (
            <div className="form-grid grid-cols-[minmax(0,1fr)_minmax(0,1fr)_auto]">
              <Field label={t('monitoring.baselineFrom')}><input type="date" className="input" value={blFrom} onChange={(e) => setBlFrom(e.target.value)} /></Field>
              <Field label={t('monitoring.baselineTo')}><input type="date" className="input" value={blTo} onChange={(e) => setBlTo(e.target.value)} /></Field>
              <ActionField>
                <button className="btn-secondary" disabled={busy || !blFrom || !blTo || blFrom > blTo} onClick={() => { setMsg(''); baseline.mutate(); }}>
                  <Calculator className="icon-sm" />{baseline.isPending ? t('common.loading') : t('monitoring.recalcRun')}
                </button>
              </ActionField>
            </div>
          )}
          <ErrorBox error={baseline.error || baselines.error} />
          {blResult && blResult.series.some((x) => x.status !== 'ok') && (
            <div className="grid gap-1 text-[0.8571rem] max-h-[160px] overflow-auto">
              <span className="font-medium">{t('monitoring.baselineSkippedTitle')}</span>
              {byEquipment(blResult.series.filter((x) => x.status !== 'ok')).map((g) => (
                <div key={String(g.id ?? 'all')} className="grid gap-0.5">
                  <span className="font-medium">{eqName(g.id, g.name)}</span>
                  {g.items.map((x) => (
                    <span key={`${x.sex}-${x.ageRangeId ?? 'all'}`} className="text-muted pl-4">
                      {sexName(x.sex)} · {ageName(x.ageRangeId)}: {t(`monitoring.baselineStatus_${x.status}`, { days: x.days })}
                    </span>
                  ))}
                </div>
              ))}
            </div>
          )}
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
