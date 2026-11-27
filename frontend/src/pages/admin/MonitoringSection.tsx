import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../lib/api';
import type { CheckResult, LogExportConfig } from '../../lib/types';
import { t } from '../../i18n';
import { ActionField, CheckButton, CheckField, ErrorBox, Field } from '../../components/ui';

const EyeIcon = ({ open }: { open: boolean }) => open ? (
  <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"><path d="M17.94 17.94A10.07 10.07 0 0 1 12 20c-7 0-11-8-11-8a18.45 18.45 0 0 1 5.06-5.94" /><path d="M9.9 4.24A9.12 9.12 0 0 1 12 4c7 0 11 8 11 8a18.5 18.5 0 0 1-2.16 3.19" /><path d="M1 1l22 22" /></svg>
) : (
  <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2"><path d="M1 12s4-8 11-8 11 8 11 8-4 8-11 8-11-8-11-8z" /><circle cx="12" cy="12" r="3" /></svg>
);

async function copyText(text: string) {
  try { await navigator.clipboard.writeText(text); return true; } catch {
    const ta = document.createElement('textarea');
    ta.value = text; document.body.appendChild(ta); ta.select();
    const ok = document.execCommand('copy'); document.body.removeChild(ta); return ok;
  }
}

/** Раздел «Мониторинг»: подключение к внешней системе мониторинга КВАНИТОРИГ (pull-контракт log-export). */
export default function MonitoringSection() {
  const qc = useQueryClient();
  const cfg = useQuery({ queryKey: ['log-export'], queryFn: async () => (await api.get<LogExportConfig>('/admin/log-export')).data });
  const [token, setToken] = useState<string | null>(null);
  const [show, setShow] = useState(false);
  const [copied, setCopied] = useState('');
  const toggle = useMutation({
    mutationFn: async (enabled: boolean) => (await api.put<LogExportConfig>('/admin/log-export', { enabled })).data,
    onSuccess: (d) => { qc.setQueryData(['log-export'], d); qc.invalidateQueries({ queryKey: ['settings'] }); },
  });
  const reveal = useMutation({
    mutationFn: async () => (await api.get<{ token: string }>('/admin/log-export/token')).data.token,
    onSuccess: (tok) => { setToken(tok); setShow(true); },
  });
  const rotate = useMutation({
    mutationFn: async () => (await api.post<{ token: string }>('/admin/log-export/token/rotate')).data.token,
    onSuccess: (tok) => { setToken(tok); setShow(true); qc.invalidateQueries({ queryKey: ['log-export'] }); },
  });
  const getToken = async () => token ?? (await reveal.mutateAsync());
  const flash = (k: string) => { setCopied(k); window.setTimeout(() => setCopied(''), 1500); };

  const base = `${window.location.origin}${cfg.data?.basePath ?? '/api/v1/log-export'}`;
  const shownToken = show && token ? token : '•'.repeat(24);
  const curl = (tok: string) => [
    `# ${t('monitoring.curlInfo')}`,
    `curl -H "Authorization: Bearer ${tok}" \\\n  ${base}/info`,
    `# ${t('monitoring.curlStatus')}`,
    `curl -H "Authorization: Bearer ${tok}" \\\n  ${base}/status`,
    `# ${t('monitoring.curlLogs')}`,
    `curl -H "Authorization: Bearer ${tok}" \\\n  "${base}/logs?days=7&filter=errors&limit=100"`,
  ].join('\n');
  const enabled = !!cfg.data?.enabled;
  const check = async () => (await api.post<CheckResult>('/admin/log-export/test')).data;

  return (
    <section className="card p-5">
      <h2 className="text-[16px] font-semibold m-0 mb-1">{t('settings.section.monitoring')}</h2>
      <p className="sub m-0 mb-4">{t('settings.sectionHint.monitoring')}</p>
      <ErrorBox error={cfg.error || toggle.error || reveal.error || rotate.error} />
      <div className="form-grid grid-cols-1 md:grid-cols-[minmax(0,240px)_minmax(0,1fr)_auto]">
        <CheckField label={t('monitoring.enabled')} checked={enabled} disabled={cfg.isLoading || toggle.isPending}
          onChange={(v) => toggle.mutate(v)} hint={enabled ? t('monitoring.enabledHint') : t('monitoring.disabledHint')} />
        <Field label={t('monitoring.token')} hint={cfg.data?.hasToken ? t('monitoring.tokenHint') : t('monitoring.tokenNotSet')}>
          <div className="relative">
            <input className="input font-mono pr-10" readOnly value={cfg.data?.hasToken ? shownToken : ''} placeholder={t('monitoring.tokenNotSet')} />
            <button type="button" className="absolute right-2 top-1/2 -translate-y-1/2 text-muted hover:text-ink p-1 disabled:opacity-40"
              disabled={!cfg.data?.hasToken || reveal.isPending}
              title={show ? t('common.hideSecret') : t('common.showSecret')} aria-label={show ? t('common.hideSecret') : t('common.showSecret')}
              onClick={() => { if (show) setShow(false); else if (token) setShow(true); else reveal.mutate(); }}>
              <EyeIcon open={show} />
            </button>
          </div>
        </Field>
        <ActionField>
          <button type="button" className="btn-secondary" disabled={!cfg.data?.hasToken}
            onClick={async () => { if (await copyText(await getToken())) flash('token'); }}>
            {copied === 'token' ? t('monitoring.copied') : t('monitoring.copy')}
          </button>
          <button type="button" className="btn-secondary" disabled={rotate.isPending}
            onClick={() => { if (!cfg.data?.hasToken || confirm(t('monitoring.rotateConfirm'))) rotate.mutate(); }}>
            {cfg.data?.hasToken ? t('monitoring.rotate') : t('monitoring.generate')}
          </button>
        </ActionField>
      </div>

      <div className="form-grid grid-cols-1 md:grid-cols-[minmax(0,1fr)_auto] mt-3">
        <Field label={t('monitoring.url')} hint={t('monitoring.urlHint')}>
          <input className="input font-mono" readOnly value={base} />
        </Field>
        <ActionField>
          <button type="button" className="btn-secondary" onClick={async () => { if (await copyText(base)) flash('url'); }}>
            {copied === 'url' ? t('monitoring.copied') : t('monitoring.copy')}
          </button>
        </ActionField>
      </div>

      <div className="mt-4">
        <div className="flex items-center justify-between gap-2 mb-1">
          <span className="field-label">{t('monitoring.curlExample')}</span>
          <button type="button" className="btn-secondary btn-sm" disabled={!cfg.data?.hasToken}
            onClick={async () => { if (await copyText(curl(await getToken()))) flash('curl'); }}>
            {copied === 'curl' ? t('monitoring.copied') : t('monitoring.copyCurl')}
          </button>
        </div>
        <pre className="m-0 p-3 rounded-[9px] bg-[#0f172a] text-[#e2e8f0] text-[12px] leading-[18px] overflow-x-auto whitespace-pre">{curl(show && token ? token : '<TOKEN>')}</pre>
        <p className="field-hint mt-2 mb-0">{t('monitoring.contractHint')}</p>
      </div>

      <div className="mt-4 pt-4 border-t border-line">
        <CheckButton run={check} label={t('monitoring.check')} />
      </div>
    </section>
  );
}
