import { ReactNode, useState } from 'react';
import { t } from '../i18n';
import type { CheckResult } from '../lib/types';
import { errText } from '../lib/api';

export function Kpi({ label, value, unit, tone }: { label: string; value: ReactNode; unit?: string; tone?: 'ok' | 'bad' | 'warn' | 'med' }) {
  const color = tone === 'ok' ? 'text-ok' : tone === 'bad' ? 'text-bad' : tone === 'warn' ? 'text-[#9a6700]' : tone === 'med' ? 'text-med' : '';
  return (
    <div className="card p-4 min-w-0">
      <div className="label">{label}</div>
      <div className={`num ${color}`}>{value}</div>
      {unit && <div className="text-[12px] text-muted">{unit}</div>}
    </div>
  );
}

export function StatusTag({ status }: { status: string }) {
  const cls = status === 'done' ? 'tag-ok' : status === 'error' ? 'tag-high' : status === 'partial' ? 'tag-low' : 'tag-info';
  return <span className={cls}>{t(`status.${status || 'pending'}`)}</span>;
}

export function PageHeader({ title, sub, actions }: { title: string; sub?: string; actions?: ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-4 mb-5 flex-wrap">
      <div>
        <h1 className="h1">{title}</h1>
        {sub && <p className="sub m-0">{sub}</p>}
      </div>
      {actions && <div className="flex gap-2 flex-wrap">{actions}</div>}
    </div>
  );
}

export function ErrorBox({ error }: { error: unknown }) {
  if (!error) return null;
  return <div className="text-[13px] text-[#b42318] bg-[#fff0f0] rounded-[9px] px-3 py-2 my-2">{errText(error)}</div>;
}

/** Кнопка «Проверить соединение» с выводом результата. */
export function CheckButton({ run, label }: { run: () => Promise<CheckResult>; label: string }) {
  const [busy, setBusy] = useState(false);
  const [res, setRes] = useState<CheckResult | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const click = async () => {
    setBusy(true); setRes(null); setErr(null);
    try { setRes(await run()); } catch (e) { setErr(e); } finally { setBusy(false); }
  };
  return (
    <div className="flex items-center gap-3 flex-wrap">
      <button type="button" className="btn-secondary" disabled={busy} onClick={click}>{busy ? t('common.checking') : label}</button>
      {res && res.ok && (
        <span className="tag-ok">{t('settings.checkOk', { ms: res.elapsedMs ?? 0 })}{res.count != null ? ` · ${t('settings.checkCount', { n: res.count })}` : ''}</span>
      )}
      {res && !res.ok && (
        <span className="text-[13px] text-[#b42318]">
          {t('settings.checkFail')}: {res.error ? (t(`error.${res.error}`) !== `error.${res.error}` ? t(`error.${res.error}`) : res.error) : ''}
          {res.details ? ` — ${res.details}` : ''}
        </span>
      )}
      {err != null && <span className="text-[13px] text-[#b42318]">{errText(err)}</span>}
    </div>
  );
}

export function Field({ label, children, hint }: { label: string; children: ReactNode; hint?: string }) {
  return (
    <label className="field">
      <span>{label}</span>
      {children}
      {hint && <span className="text-[12px] text-muted">{hint}</span>}
    </label>
  );
}
