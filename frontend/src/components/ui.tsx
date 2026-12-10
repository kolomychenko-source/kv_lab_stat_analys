import { ReactNode, useState } from 'react';
import { t } from '../i18n';
import type { CheckResult } from '../lib/types';
import { errText } from '../lib/api';
import { CheckCircle, ChevronLeft, ChevronRight, HelpCircle, Info } from 'lucide-react';

export function Kpi({ label, value, unit, tone, help, onClick, title }: { label: string; value: ReactNode; unit?: string; tone?: 'ok' | 'bad' | 'warn' | 'med'; /** Пояснение (всплывающая подсказка у иконки). */ help?: string;
  /** Клик по карточке (переход к данным); карточка становится доступной с клавиатуры. */ onClick?: () => void; title?: string }) {
  const color = tone === 'ok' ? 'text-ok' : tone === 'bad' ? 'text-bad' : tone === 'warn' ? 'text-warning' : tone === 'med' ? 'text-med' : '';
  return (
    <div className={`card p-4 min-w-0 ${onClick ? 'kpi-click' : ''}`} title={title} {...clickProps(onClick)}>
      <div className="label flex items-center gap-1">
        <span className="truncate">{label}</span>
        {help && <span title={help} aria-label={help} className="print-hide inline-flex shrink-0 cursor-help text-muted hover:text-ink"><Info className="w-[14px] h-[14px]" /></span>}
      </div>
      <div className={`num ${color}`}>{value}</div>
      {unit && <div className="text-[0.8571rem] text-muted">{unit}</div>}
    </div>
  );
}

/** Свойства кликабельного блока-«кнопки» (div с role=button: внутри могут быть свои кнопки). */
export function clickProps(onClick?: () => void) {
  if (!onClick) return {};
  return {
    role: 'button' as const, tabIndex: 0, onClick,
    onKeyDown: (e: { key: string; preventDefault: () => void; target: EventTarget; currentTarget: EventTarget }) => {
      if (e.target === e.currentTarget && (e.key === 'Enter' || e.key === ' ')) { e.preventDefault(); onClick(); }
    },
  };
}

/** HelpBlock — раскрывающееся пояснение «Как читать…» (текст по i18n-ключу или списком пунктов). */
export function HelpBlock({ helpKey, items, title }: { helpKey?: string; items?: { label: string; text: string }[]; title?: string }) {
  return (
    <details className="print-hide card px-4 py-2 text-[0.9286rem]">
      <summary className="cursor-pointer select-none flex items-center gap-2 text-primary-strong font-medium">
        <HelpCircle className="icon-sm" />{title ?? t('help.sectionTitle')}
        <span className="text-muted font-normal text-[0.8571rem]">({t('help.sectionToggle')})</span>
      </summary>
      <div className="grid gap-1 pt-2 text-muted">
        {helpKey && <p className="m-0">{t(helpKey)}</p>}
        {items?.map((x) => <p key={x.label} className="m-0"><b className="text-ink">{x.label}</b> — {x.text}</p>)}
      </div>
    </details>
  );
}

export function StatusTag({ status }: { status: string }) {
  const cls = status === 'done' ? 'tag-ok' : status === 'error' ? 'tag-high' : status === 'partial' ? 'tag-low' : 'tag-info';
  return <span className={cls}>{t(`status.${status || 'pending'}`)}</span>;
}

export function PageHeader({ title, sub, actions }: { title: string; sub?: ReactNode; actions?: ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-4 mb-5 flex-wrap">
      <div>
        <h1 className="h1">{title}</h1>
        {sub && <p className="sub m-0">{sub}</p>}
      </div>
      {actions && <div className="print-hide flex gap-2 flex-wrap">{actions}</div>}
    </div>
  );
}

export function ErrorBox({ error }: { error: unknown }) {
  if (!error) return null;
  return <div className="text-[0.9286rem] text-danger bg-danger-soft rounded-[9px] px-3 py-2 my-2">{errText(error)}</div>;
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
      <button type="button" className="btn-secondary" disabled={busy} onClick={click}><CheckCircle className="icon-sm" />{busy ? t('common.checking') : label}</button>
      {res && res.ok && (
        <span className="tag-ok">{t('settings.checkOk', { ms: res.elapsedMs ?? 0 })}{res.count != null ? ` · ${t('settings.checkCount', { n: res.count })}` : ''}</span>
      )}
      {res && !res.ok && (
        <span className="text-[0.9286rem] text-danger">
          {t('settings.checkFail')}: {res.error ? (t(`error.${res.error}`) !== `error.${res.error}` ? t(`error.${res.error}`) : res.error) : ''}
          {res.details ? ` — ${res.details}` : ''}
        </span>
      )}
      {res && res.ok && res.qcChecked && (res.qcOk
        ? <span className="tag-ok">{t('settings.checkQcOk', { n: res.qcCount ?? 0 })}</span>
        : <span className="text-[0.9286rem] text-danger">{t('settings.checkQcFail')}{res.qcError ? ` — ${res.qcError}` : ''}</span>)}
      {err != null && <span className="text-[0.9286rem] text-danger">{errText(err)}</span>}
    </div>
  );
}

/** Поле формы: label сверху (фиксированной высоты), контрол, подсказка снизу. */
export function Field({ label, children, hint, className = '' }: { label: ReactNode; children: ReactNode; hint?: ReactNode; className?: string }) {
  return (
    <label className={`field ${className}`}>
      <span className="field-label">{label}</span>
      {children}
      {hint && <span className="field-hint">{hint}</span>}
    </label>
  );
}

/** Ячейка строки формы без подписи (кнопки, текст) — с пустым label, чтобы быть на уровне полей. */
export function ActionField({ children, className = '' }: { children: ReactNode; className?: string }) {
  return (
    <div className={`field ${className}`}>
      <span className="field-label" aria-hidden="true">&nbsp;</span>
      <div className="flex items-center gap-2 flex-wrap">{children}</div>
    </div>
  );
}

/** Чекбокс, выровненный с полями ввода в строке формы. */
export function CheckField({ label, checked, onChange, disabled, hint, className = '', bare }: {
  label: ReactNode; checked: boolean; onChange: (v: boolean) => void; disabled?: boolean; hint?: ReactNode; className?: string;
  /** bare — без пустой подписи сверху (отдельная строка формы). */ bare?: boolean;
}) {
  return (
    <div className={`field ${className}`}>
      {!bare && <span className="field-label" aria-hidden="true">&nbsp;</span>}
      <label className="check-control">
        <input type="checkbox" checked={checked} disabled={disabled} onChange={(e) => onChange(e.target.checked)} />
        <span>{label}</span>
      </label>
      {hint && <span className="field-hint">{hint}</span>}
    </div>
  );
}

/** Пагинация: «Показано X–Y из N», кнопки назад/вперёд. */
export function Pager({ total, limit, offset, onChange }: { total: number; limit: number; offset: number; onChange: (offset: number) => void }) {
  if (total <= 0) return null;
  const from = offset + 1, to = Math.min(offset + limit, total);
  return (
    <div className="flex items-center justify-end gap-2 mt-2 text-[0.9286rem] text-muted">
      <span>{t('common.shown', { from, to, total })}</span>
      <button type="button" className="btn-secondary btn-sm" disabled={offset === 0} onClick={() => onChange(Math.max(0, offset - limit))}><ChevronLeft className="icon-sm" />{t('common.prev')}</button>
      <button type="button" className="btn-secondary btn-sm" disabled={to >= total} onClick={() => onChange(offset + limit)}><ChevronRight className="icon-sm" />{t('common.next')}</button>
    </div>
  );
}
