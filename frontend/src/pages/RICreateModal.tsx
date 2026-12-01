import { useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Play, Plus, Trash2, X } from 'lucide-react';
import { api } from '../lib/api';
import type { RIAgeGroup } from '../lib/types';
import { t } from '../i18n';
import { fmtDate, isoDate } from '../lib/format';
import { useTests } from '../lib/hooks';
import Modal from '../components/Modal';
import { ErrorBox, Field } from '../components/ui';
import { TestPicker } from '../components/Pickers';

// Возрастные группы по умолчанию (женщины — с границей ~50 лет для постменопаузы)
const DEFAULT_GROUPS: Record<number, RIAgeGroup[]> = {
  2: [
    { min: 18, max: 29, label: '18–29' }, { min: 30, max: 39, label: '30–39' }, { min: 40, max: 49, label: '40–49' },
    { min: 50, max: 59, label: '50–59' }, { min: 60, max: 120, label: '60+' },
  ],
  1: [
    { min: 18, max: 29, label: '18–29' }, { min: 30, max: 44, label: '30–44' }, { min: 45, max: 59, label: '45–59' },
    { min: 60, max: 120, label: '60+' },
  ],
};

const cloneGroups = (sex: number) => DEFAULT_GROUPS[sex].map((g) => ({ ...g }));

/** Проверка групп на клиенте (сервер проверяет то же самое). */
function groupsError(groups: RIAgeGroup[]): string | null {
  if (groups.length === 0 || groups.length > 10) return t('ri.form.groupsCount');
  for (const g of groups) {
    if (!Number.isFinite(g.min) || !Number.isFinite(g.max) || g.min < 0 || g.max > 120 || g.min > g.max) return t('ri.form.groupsBad');
  }
  for (let i = 0; i < groups.length; i++)
    for (let j = i + 1; j < groups.length; j++)
      if (groups[i].min <= groups[j].max && groups[j].min <= groups[i].max) return t('ri.form.groupsOverlap');
  return null;
}

export default function RICreateModal({ onClose }: { onClose: () => void }) {
  const tests = useTests(true);
  const nav = useNavigate();
  const qc = useQueryClient();
  const [testId, setTestId] = useState<number | null>(null);
  const [sex, setSex] = useState(2);
  const [months, setMonths] = useState(12);
  const [periodTo, setPeriodTo] = useState(isoDate(new Date()));
  const [groups, setGroups] = useState<RIAgeGroup[]>(cloneGroups(2));
  const [analyzer, setAnalyzer] = useState('');

  // Начало периода: конец минус N месяцев плюс один день (период включительно)
  const periodFrom = (() => {
    const d = new Date(`${periodTo}T00:00:00`);
    if (Number.isNaN(d.getTime())) return '';
    d.setMonth(d.getMonth() - months);
    d.setDate(d.getDate() + 1);
    return isoDate(d);
  })();

  const changeSex = (v: number) => { setSex(v); setGroups(cloneGroups(v)); };
  const setGroup = (i: number, patch: Partial<RIAgeGroup>) => setGroups(groups.map((g, k) => (k === i ? { ...g, ...patch } : g)));
  const gErr = groupsError(groups);
  const test = tests.data?.find((x) => x.id === testId);

  const m = useMutation({
    mutationFn: async () => (await api.post<{ id: number; status: string }>('/ri/studies', {
      testCode: test?.code, sex, periodFrom, periodTo, analyzer: analyzer.trim() || null,
      ageGroups: groups.map((g) => ({ ...g, label: g.label.trim() || (g.max >= 120 ? `${g.min}+` : `${g.min}–${g.max}`) })),
    })).data,
    onSuccess: (d) => { qc.invalidateQueries({ queryKey: ['ri-studies'] }); onClose(); nav(`/ri/${d.id}`); },
  });

  return (
    <Modal title={t('ri.new')} onClose={onClose} width="max-w-3xl"
      footer={<>
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.cancel')}</button>
        <button className="btn" disabled={!test || !!gErr || !periodFrom || m.isPending} onClick={() => m.mutate()}>
          <Play className="icon-sm" />{m.isPending ? t('common.loading') : t('ri.run')}
        </button>
      </>}>
      <div className="grid gap-4">
        <Field label={t('ri.form.test')}><TestPicker tests={tests.data ?? []} value={testId} onChange={setTestId} /></Field>
        <div className="form-grid grid-cols-3">
          <Field label={t('ri.form.sex')}>
            <select className="input" value={sex} onChange={(e) => changeSex(Number(e.target.value))}>
              <option value={2}>{t('sex.2')}</option>
              <option value={1}>{t('sex.1')}</option>
            </select>
          </Field>
          <Field label={t('ri.form.months')} hint={t('ri.form.periodHint', { from: fmtDate(periodFrom), to: fmtDate(periodTo) })}>
            <select className="input" value={months} onChange={(e) => setMonths(Number(e.target.value))}>
              {Array.from({ length: 24 }, (_, i) => i + 1).map((n) => <option key={n} value={n}>{t('ri.form.monthsN', { n })}</option>)}
            </select>
          </Field>
          <Field label={t('ri.form.periodTo')}><input type="date" className="input" value={periodTo} onChange={(e) => setPeriodTo(e.target.value)} /></Field>
        </div>
        <Field label={t('ri.form.analyzer')} hint={t('ri.form.analyzerHint')}>
          <input className="input" value={analyzer} onChange={(e) => setAnalyzer(e.target.value)} placeholder={t('ri.form.analyzerPlaceholder')} />
        </Field>
        <div className="grid gap-2">
          <div className="flex items-center justify-between gap-2">
            <span className="field-label">{t('ri.form.groups')}</span>
            <div className="flex gap-2">
              <button type="button" className="btn-secondary btn-sm" onClick={() => setGroups(cloneGroups(sex))}>{t('ri.form.groupsDefault')}</button>
              <button type="button" className="btn-secondary btn-sm" disabled={groups.length >= 10}
                onClick={() => setGroups([...groups, { min: 18, max: 120, label: '' }])}><Plus className="icon-sm" />{t('ri.form.groupAdd')}</button>
            </div>
          </div>
          <table className="w-full text-[0.9286rem]">
            <thead><tr className="text-muted text-left">
              <th className="font-medium py-1">{t('ri.form.ageMin')}</th><th className="font-medium py-1">{t('ri.form.ageMax')}</th>
              <th className="font-medium py-1">{t('ri.form.groupLabel')}</th><th />
            </tr></thead>
            <tbody>
              {groups.map((g, i) => (
                <tr key={i}>
                  <td className="pr-2 py-1"><input type="number" min={0} max={120} className="input input-sm" value={g.min} onChange={(e) => setGroup(i, { min: Number(e.target.value) })} /></td>
                  <td className="pr-2 py-1"><input type="number" min={0} max={120} className="input input-sm" value={g.max} onChange={(e) => setGroup(i, { max: Number(e.target.value) })} /></td>
                  <td className="pr-2 py-1"><input className="input input-sm" value={g.label} onChange={(e) => setGroup(i, { label: e.target.value })} /></td>
                  <td className="py-1 text-right">
                    <button type="button" className="btn-icon" title={t('common.delete')} disabled={groups.length <= 1}
                      onClick={() => setGroups(groups.filter((_, k) => k !== i))}><Trash2 className="icon-sm" /></button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {gErr && <div className="text-[0.9286rem] text-danger">{gErr}</div>}
          <span className="field-hint">{t('ri.form.groupsHint')}</span>
        </div>
        <ErrorBox error={m.error} />
      </div>
    </Modal>
  );
}
