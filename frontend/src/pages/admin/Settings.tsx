import { useEffect, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useBlocker } from 'react-router-dom';
import { api } from '../../lib/api';
import type { CheckResult, SettingItem } from '../../lib/types';
import { t } from '../../i18n';
import PasswordInput from '../../components/PasswordInput';
import Tabs from '../../components/Tabs';
import { CheckButton, CheckField, ErrorBox, Field, PageHeader } from '../../components/ui';
import MonitoringSection from './MonitoringSection';
import QcRulesSection from './QcRulesSection';
import { Save } from 'lucide-react';

/** Значение-заглушка секрета, которое отдаёт бэкенд (не перезаписывает сохранённый секрет). */
const MASK = '*'.repeat(8);

type Kind = 'text' | 'number' | 'bool' | 'secret' | 'select';
interface Def { key: string; kind: Kind; mono?: boolean; step?: string; options?: string[] }

const SECTIONS: { id: string; defs: Def[]; check?: 'lis' | 'ldap' | 'stock'; gridClass?: string }[] = [
  {
    id: 'lis', check: 'lis', defs: [
      { key: 'lis_api_url', kind: 'text', mono: true },
      { key: 'lis_api_key', kind: 'secret' },
      { key: 'lis_api_method', kind: 'text', mono: true },
      { key: 'lis_tests_method', kind: 'text', mono: true },
      { key: 'lis_equipment_method', kind: 'text', mono: true },
      { key: 'lis_qc_method', kind: 'text', mono: true },
      { key: 'lis_timeout_sec', kind: 'number' },
      { key: 'lis_test_code', kind: 'text', mono: true },
    ],
  },
  {
    id: 'ldap', check: 'ldap', defs: [
      { key: 'ldap_enabled', kind: 'bool' },
      { key: 'ldap_host', kind: 'text', mono: true },
      { key: 'ldap_port', kind: 'number' },
      { key: 'ldap_use_tls', kind: 'bool' },
      { key: 'ldap_base_dn', kind: 'text', mono: true },
      { key: 'ldap_bind_dn', kind: 'text', mono: true },
      { key: 'ldap_bind_password', kind: 'secret' },
      { key: 'ldap_user_filter', kind: 'text', mono: true },
      { key: 'ldap_auto_create', kind: 'bool' },
    ],
  },
  {
    id: 'analysis', defs: [
      { key: 'analysis_min_n', kind: 'number' },
      { key: 'analysis_bias_index_threshold', kind: 'number', step: '0.5' },
      { key: 'analysis_shift_threshold_pct', kind: 'number', step: '0.5' },
      { key: 'analysis_p_value', kind: 'number', step: '0.001' },
      { key: 'analysis_ewma_lambda', kind: 'number', step: '0.05' },
      { key: 'analysis_baseline_points', kind: 'number' },
    ],
  },
  {
    id: 'qc_state', defs: [
      { key: 'qc_max_gap_hours', kind: 'number' },
      { key: 'qc_collect_interval_min', kind: 'number' },
    ],
  },
  {
    id: 'reagents', check: 'stock', defs: [
      { key: 'reagent_stock_check_enabled', kind: 'bool' },
      { key: 'reagent_stock_check_url', kind: 'text', mono: true },
      { key: 'reagent_stock_check_token', kind: 'secret' },
      { key: 'reagent_stock_check_extra_params', kind: 'text', mono: true },
      { key: 'reagent_stock_check_lot_param', kind: 'text', mono: true },
      { key: 'reagent_stock_check_field_quantity', kind: 'text', mono: true },
      { key: 'reagent_stock_check_field_available', kind: 'text', mono: true },
      { key: 'reagent_stock_check_method', kind: 'select', options: ['', 'GET', 'POST'] },
      { key: 'reagent_stock_check_params_in', kind: 'select', options: ['', 'query', 'form', 'json'] },
      { key: 'reagent_stock_check_auth_type', kind: 'select', options: ['', 'bearer', 'header', 'basic', 'none'] },
      { key: 'reagent_stock_check_auth_header', kind: 'text', mono: true },
      { key: 'reagent_stock_check_auth_login', kind: 'text' },
      { key: 'reagent_photo_max_mb', kind: 'number' },
    ],
  },
  {
    id: 'logging', gridClass: 'form-grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4', defs: [
      { key: 'log_db_min_level', kind: 'select', options: ['debug', 'info', 'warning', 'error', 'critical'] },
      { key: 'log_retention_days', kind: 'number' },
      { key: 'login_stats_retention_days', kind: 'number' },
      { key: 'query_stats_retention_days', kind: 'number' },
    ],
  },
];

type TabId = 'lis' | 'ldap' | 'analysis' | 'reagents' | 'system';

const TABS: { key: TabId; sectionIds: string[] }[] = [
  { key: 'lis', sectionIds: ['lis'] },
  { key: 'ldap', sectionIds: ['ldap'] },
  { key: 'analysis', sectionIds: ['analysis', 'qc_state'] },
  { key: 'reagents', sectionIds: ['reagents'] },
  { key: 'system', sectionIds: ['logging'] },
];

export default function Settings() {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ['settings'], queryFn: async () => (await api.get<SettingItem[]>('/admin/settings')).data ?? [] });
  const [form, setForm] = useState<Record<string, string>>({});
  const [saved, setSaved] = useState(false);
  const meta = useMemo(() => Object.fromEntries((q.data ?? []).map((s) => [s.key, s])), [q.data]);

  useEffect(() => {
    if (q.data) setForm(Object.fromEntries(q.data.map((s) => [s.key, s.value])));
  }, [q.data]);

  const [tab, setTab] = useState<TabId>('lis');
  const [qcDirty, setQcDirty] = useState(false);
  const isDirty = useMemo(() => {
    if (!q.data) return false;
    return q.data.some((s) => (form[s.key] ?? '') !== (s.value ?? ''));
  }, [form, q.data]);
  const hasUnsaved = isDirty || qcDirty;

  // Уход со страницы внутри приложения
  const blocker = useBlocker(({ currentLocation, nextLocation }) => hasUnsaved && currentLocation.pathname !== nextLocation.pathname);
  useEffect(() => {
    if (blocker.state === 'blocked') {
      if (window.confirm(t('settings.unsavedConfirm'))) blocker.proceed();
      else blocker.reset();
    }
  }, [blocker.state]); // eslint-disable-line react-hooks/exhaustive-deps

  // Закрытие/перезагрузка вкладки браузера
  useEffect(() => {
    if (!hasUnsaved) return;
    const handler = (e: BeforeUnloadEvent) => { e.preventDefault(); };
    window.addEventListener('beforeunload', handler);
    return () => window.removeEventListener('beforeunload', handler);
  }, [hasUnsaved]);

  const handleTabChange = (newTab: TabId) => {
    if (newTab === tab) return;
    if (hasUnsaved && !window.confirm(t('settings.unsavedConfirm'))) return;
    setTab(newTab);
  };

  const set = (k: string, v: string) => { setForm((f) => ({ ...f, [k]: v })); setSaved(false); };

  const save = useMutation({
    // Настройки экспорта журнала (раздел «Мониторинг») и правила Вестгарда (раздел «Контроль качества»)
    // управляются отдельно и в общий PUT не попадают.
    mutationFn: async () => (await api.put<SettingItem[]>('/admin/settings',
      Object.fromEntries(Object.entries(form).filter(([k]) => !k.startsWith('log_export_') && k !== 'qc_westgard_rules')))).data,
    onSuccess: (d) => { qc.setQueryData(['settings'], d); qc.invalidateQueries({ queryKey: ['maintenance'] }); setSaved(true); },
  });

  const check = (kind: 'lis' | 'ldap' | 'stock') => async () => (await api.post<CheckResult>(`/admin/settings/test-${kind}`, form)).data;

  const renderField = (d: Def) => {
    const v = form[d.key] ?? '';
    const label = t(`settings.key.${d.key}`);
    const hintKey = `settings.hint.${d.key}`;
    const hint = t(hintKey) !== hintKey ? t(hintKey) : undefined;
    if (d.kind === 'bool') {
      return <CheckField key={d.key} label={label} hint={hint} checked={v === 'true'} onChange={(c) => set(d.key, c ? 'true' : 'false')} />;
    }
    if (d.kind === 'select') {
      return (
        <Field key={d.key} label={label} hint={hint}>
          <select className="input" value={v} onChange={(e) => set(d.key, e.target.value)}>
            {(d.options ?? []).map((o) => <option key={o} value={o}>{t(`settings.opt.${d.key}.${o}`)}</option>)}
          </select>
        </Field>
      );
    }
    if (d.kind === 'secret') {
      const isSet = meta[d.key]?.isSet;
      return (
        <Field key={d.key} label={label} hint={isSet ? t('settings.secretSet') : t('settings.secretNotSet')}>
          <PasswordInput value={v} onChange={(x) => set(d.key, x)}
            placeholder={isSet ? MASK : ''} />
        </Field>
      );
    }
    return (
      <Field key={d.key} label={label} hint={hint}>
        <input className={`input ${d.mono ? 'font-mono' : ''}`} type={d.kind === 'number' ? 'number' : 'text'} step={d.step}
          value={v} onChange={(e) => set(d.key, e.target.value)} />
      </Field>
    );
  };

  return (
    <>
      <PageHeader title={t('settings.header')} sub={t('settings.sub')}
        actions={<button className="btn" disabled={save.isPending || q.isLoading} onClick={() => save.mutate()}><Save className="icon-sm" />{t('common.save')}</button>} />
      <ErrorBox error={q.error || save.error} />
      {saved && <div className="tag-ok inline-block mb-3">{t('settings.saved')}</div>}
      <Tabs items={TABS.map((tb) => ({ key: tb.key, label: t(`settings.tab.${tb.key}`) }))} value={tab} onChange={handleTabChange} />
      {q.isLoading ? <div className="text-muted">{t('common.loading')}</div> : (
        <div className="grid gap-5">
          {SECTIONS.filter((s) => TABS.find((tb) => tb.key === tab)!.sectionIds.includes(s.id)).map((s) => (
            <section key={s.id} className="card p-5">
              <h2 className="text-[1.1429rem] font-semibold m-0 mb-1">{t(`settings.section.${s.id}`)}</h2>
              <p className="sub m-0 mb-4">{t(`settings.sectionHint.${s.id}`)}</p>
              <div className={s.gridClass ?? 'form-grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3'}>{s.defs.map(renderField)}</div>
              {s.check && (
                <div className="mt-4 pt-4 border-t border-line">
                  <CheckButton run={check(s.check)} label={t('settings.check')} />
                </div>
              )}
            </section>
          ))}
          {tab === 'analysis' && <QcRulesSection onDirty={setQcDirty} />}
          {tab === 'system' && <MonitoringSection />}
        </div>
      )}
    </>
  );
}
