import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Info, RotateCcw, Save } from 'lucide-react';
import { api } from '../../lib/api';
import type { QcRuleLevel, QcRulesResponse, WestgardRule } from '../../lib/types';
import { t } from '../../i18n';
import { ErrorBox } from '../../components/ui';

/** Настройки → «Контроль качества»: включение правил Вестгарда и их уровень, с пояснением «?» у каждого правила. */
export default function QcRulesSection({ onDirty }: { onDirty?: (dirty: boolean) => void }) {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ['qc-rules'], queryFn: async () => (await api.get<QcRulesResponse>('/qc/rules')).data });
  const [rules, setRules] = useState<WestgardRule[]>([]);
  const [saved, setSaved] = useState(false);
  useEffect(() => { if (q.data) { setRules(q.data.rules); onDirty?.(false); } }, [q.data]); // eslint-disable-line react-hooks/exhaustive-deps

  const upd = (code: string, patch: Partial<WestgardRule>) => {
    setRules((rs) => rs.map((r) => (r.code === code ? { ...r, ...patch } : r)));
    setSaved(false);
    onDirty?.(true);
  };
  const save = useMutation({
    mutationFn: async () => (await api.put<QcRulesResponse>('/qc/rules', { rules })).data,
    onSuccess: (d) => {
      qc.setQueryData(['qc-rules'], d);
      qc.invalidateQueries({ queryKey: ['qc-points'] });
      qc.invalidateQueries({ queryKey: ['qc-summary'] });
      setSaved(true);
      onDirty?.(false);
    },
  });

  return (
    <section className="card p-5">
      <h2 className="text-[1.1429rem] font-semibold m-0 mb-1">{t('settings.section.qc')}</h2>
      <p className="sub m-0 mb-4">{t('settings.sectionHint.qc')}</p>
      <ErrorBox error={q.error || save.error} />
      <div className="overflow-x-auto">
        <table className="w-full text-[0.9286rem]">
          <thead>
            <tr className="text-muted text-left">
              <th className="font-medium py-1 pr-3">{t('qc.ruleEnabled')}</th>
              <th className="font-medium py-1 pr-3">{t('qc.ruleCode')}</th>
              <th className="font-medium py-1 pr-3">{t('qc.ruleCondition')}</th>
              <th className="font-medium py-1 pr-3">{t('qc.ruleLevel')}</th>
            </tr>
          </thead>
          <tbody>
            {rules.map((r) => {
              const help = t(`qc.rule_${r.code}_help`);
              const def = q.data?.defaults.find((d) => d.code === r.code);
              return (
                <tr key={r.code} className="border-t border-line align-top">
                  <td className="py-2 pr-3"><input type="checkbox" aria-label={r.code} checked={r.enabled} onChange={(e) => upd(r.code, { enabled: e.target.checked })} /></td>
                  <td className="py-2 pr-3 font-mono whitespace-nowrap">
                    <span className="inline-flex items-center gap-1">{r.code}
                      <span title={help} aria-label={help} className="inline-flex text-muted cursor-help"><Info className="w-[14px] h-[14px]" /></span>
                    </span>
                  </td>
                  <td className="py-2 pr-3">
                    {t(`qc.rule_${r.code}_cond`)}
                    {def && <div className="text-[0.8571rem] text-muted">{t('qc.ruleDefault', { state: def.enabled ? t(`qc.level_${def.level}`) : t('qc.ruleOff') })}</div>}
                  </td>
                  <td className="py-2 pr-3">
                    <select className="input input-sm" value={r.level} disabled={!r.enabled} onChange={(e) => upd(r.code, { level: e.target.value as QcRuleLevel })}>
                      <option value="warning">{t('qc.level_warning')}</option>
                      <option value="reject">{t('qc.level_reject')}</option>
                    </select>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      <div className="mt-4 pt-4 border-t border-line flex items-center gap-2 flex-wrap">
        <button type="button" className="btn" disabled={save.isPending || q.isLoading} onClick={() => save.mutate()}><Save className="icon-sm" />{t('common.save')}</button>
        <button type="button" className="btn-secondary" disabled={!q.data} onClick={() => { if (q.data) { setRules(q.data.defaults); setSaved(false); } }}>
          <RotateCcw className="icon-sm" />{t('qc.rulesReset')}
        </button>
        {saved && <span className="tag-ok">{t('settings.saved')}</span>}
      </div>
    </section>
  );
}
