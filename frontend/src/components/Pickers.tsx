import { useMemo, useRef, useState } from 'react';
import { t } from '../i18n';
import type { AgeRange, TestItem } from '../lib/types';

/** Выбор теста из справочника с поиском по коду/названию. */
export function TestPicker({ tests, value, onChange, marks }: {
  tests: TestItem[]; value: number | null; onChange: (id: number | null) => void;
  /** Отметки тестов: код в нижнем регистре → число уже созданных записей (например, конфигураций мониторинга). */
  marks?: Map<string, number>;
}) {
  const [q, setQ] = useState('');
  const [hideMarked, setHideMarked] = useState(false);
  const markOf = (x: TestItem) => marks?.get(x.code.trim().toLowerCase()) ?? 0;
  const list = useMemo(() => {
    const s = q.trim().toLowerCase();
    let act = tests.filter((x) => x.isActive || x.id === value);
    if (marks && hideMarked) act = act.filter((x) => x.id === value || !(marks.get(x.code.trim().toLowerCase()) ?? 0));
    return s ? act.filter((x) => x.code.toLowerCase().includes(s) || x.name.toLowerCase().includes(s)) : act;
  }, [tests, q, value, marks, hideMarked]);
  return (
    <div className="grid gap-2">
      <div className="flex gap-3 items-center flex-wrap">
        <input className="input flex-1 min-w-[200px]" placeholder={t('picker.testSearch')} value={q} onChange={(e) => setQ(e.target.value)} />
        {marks && (
          <label className="check-control">
            <input type="checkbox" checked={hideMarked} onChange={(e) => setHideMarked(e.target.checked)} />
            <span>{t('picker.hideConfigured')}</span>
          </label>
        )}
      </div>
      {/* Собственный список вместо <select>: в <option> браузеры не переносят длинные названия */}
      <div role="listbox" className="border border-line rounded-md overflow-y-auto max-h-[220px] text-[0.9286rem]">
        {list.map((x) => {
          const n = markOf(x);
          const sel = x.id === value;
          return (
            <div key={x.id} role="option" aria-selected={sel} onClick={() => onChange(x.id)}
              className={`px-3 py-1.5 cursor-pointer select-none break-words ${sel ? 'bg-primary-soft text-primary-strong font-medium' : n ? 'text-muted hover:bg-subtle' : 'hover:bg-subtle'}`}>
              {n ? '✓ ' : ''}{x.code} — {x.name}{x.unit ? ` (${x.unit})` : ''}{n ? ` · ${t('picker.configuredCount', { n })}` : ''}
            </div>
          );
        })}
        {list.length === 0 && <div className="px-3 py-2 text-muted">{t('picker.noTests')}</div>}
      </div>
      {marks && <span className="text-[0.8571rem] text-muted">{t('picker.configuredHint')}</span>}
    </div>
  );
}

/** Выбор диапазонов возрастов (пусто = все активные). */
export function AgeRangePicker({ ranges, value, onChange }: { ranges: AgeRange[]; value: number[]; onChange: (ids: number[]) => void }) {
  const act = ranges.filter((r) => r.isActive);
  const toggle = (id: number) => onChange(value.includes(id) ? value.filter((x) => x !== id) : [...value, id]);
  return (
    <div className="grid gap-1">
      <div className="flex flex-wrap gap-2">
        {act.map((r) => (
          <label key={r.id} className={`cursor-pointer rounded-[20px] border px-3 py-1 text-[0.9286rem] ${value.includes(r.id) ? 'border-brand bg-primary-soft text-primary-strong' : 'border-line text-ink'}`}>
            <input type="checkbox" className="hidden" checked={value.includes(r.id)} onChange={() => toggle(r.id)} />
            {r.name} <span className="text-muted">({r.ageFrom}–{r.ageTo})</span>
          </label>
        ))}
      </div>
      <span className="text-[0.8571rem] text-muted">{t('picker.ageRangesHint')}</span>
    </div>
  );
}

export function SexSelect({ value, onChange }: { value: number; onChange: (v: number) => void }) {
  return (
    <select className="input" value={value} onChange={(e) => onChange(Number(e.target.value))}>
      {[0, 1, 2].map((s) => <option key={s} value={s}>{t(`sex.${s}`)}</option>)}
    </select>
  );
}

/** Выбор нескольких тестов из справочника (чекбоксы) с поиском. value — id выбранных тестов. */
export function MultiTestPicker({ tests, value, onChange, marks }: {
  tests: TestItem[]; value: number[]; onChange: (ids: number[]) => void; marks?: Map<string, number>;
}) {
  const [q, setQ] = useState('');
  const [hideMarked, setHideMarked] = useState(false);
  const markOf = (x: TestItem) => marks?.get(x.code.trim().toLowerCase()) ?? 0;
  const list = useMemo(() => {
    const s = q.trim().toLowerCase();
    let act = tests.filter((x) => x.isActive || value.includes(x.id));
    if (marks && hideMarked) act = act.filter((x) => value.includes(x.id) || !(marks.get(x.code.trim().toLowerCase()) ?? 0));
    return s ? act.filter((x) => x.code.toLowerCase().includes(s) || x.name.toLowerCase().includes(s)) : act;
  }, [tests, q, value, marks, hideMarked]);
  const toggle = (id: number) => onChange(value.includes(id) ? value.filter((x) => x !== id) : [...value, id]);
  const allShown = list.length > 0 && list.every((x) => value.includes(x.id));
  const toggleShown = () => {
    const ids = new Set(list.map((x) => x.id));
    onChange(allShown ? value.filter((x) => !ids.has(x)) : [...new Set([...value, ...ids])]);
  };
  return (
    <div className="grid gap-2">
      <div className="flex gap-3 items-center flex-wrap">
        <input className="input flex-1 min-w-[200px]" placeholder={t('picker.testSearch')} value={q} onChange={(e) => setQ(e.target.value)} />
        {marks && (
          <label className="check-control">
            <input type="checkbox" checked={hideMarked} onChange={(e) => setHideMarked(e.target.checked)} />
            <span>{t('picker.hideConfigured')}</span>
          </label>
        )}
        <button type="button" className="btn-secondary btn-sm" disabled={!list.length} onClick={toggleShown}>
          {allShown ? t('picker.unselectShown') : t('picker.selectShown', { n: list.length })}
        </button>
      </div>
      <div className="border border-line rounded-md overflow-y-auto max-h-[260px] text-[0.9286rem]">
        {list.map((x) => {
          const n = markOf(x);
          const sel = value.includes(x.id);
          return (
            <label key={x.id} className={`flex items-start gap-2 px-3 py-1.5 cursor-pointer select-none break-words ${sel ? 'bg-primary-soft' : 'hover:bg-subtle'} ${n && !sel ? 'text-muted' : ''}`}>
              <input type="checkbox" className="mt-[3px]" checked={sel} onChange={() => toggle(x.id)} />
              <span className="min-w-0">{x.code} — {x.name}{x.unit ? ` (${x.unit})` : ''}{n ? ` · ${t('picker.configuredCount', { n })}` : ''}</span>
            </label>
          );
        })}
        {list.length === 0 && <div className="px-3 py-2 text-muted">{t('picker.noTests')}</div>}
      </div>
      <span className="text-[0.8571rem] text-muted">{t('picker.multiSelected', { n: value.length })}</span>
    </div>
  );
}

/**
 * Выпадающий список тестов с поиском по коду и названию (комбобокс).
 * value — код теста; пустая строка — ничего не выбрано (или «все», если задан allLabel).
 */
export interface TestOption { code: string; name: string; unit?: string; /** Пометка после названия (например, «нет точек»). */ suffix?: string }

export function SearchableTestSelect({ tests, value, onChange, allLabel, placeholder, className }: {
  tests: TestOption[]; value: string; onChange: (code: string) => void;
  /** Подпись пункта «без выбора» (например, «Все тесты»); не задана — пункт не показывается. */
  allLabel?: string;
  placeholder?: string;
  className?: string;
}) {
  const [q, setQ] = useState('');
  const [open, setOpen] = useState(false);
  const [hi, setHi] = useState(0);
  const listRef = useRef<HTMLDivElement>(null);
  const cur = tests.find((x) => x.code === value);
  const label = cur ? `${cur.code} — ${cur.name}` : value ? value : (allLabel ?? '');
  type Opt = { code: string; text: string };
  const opts = useMemo<Opt[]>(() => {
    const s = q.trim().toLowerCase();
    const found = tests.filter((x) => !s || x.code.toLowerCase().includes(s) || x.name.toLowerCase().includes(s))
      .map((x) => ({ code: x.code, text: `${x.code} — ${x.name}${x.unit ? ` (${x.unit})` : ''}${x.suffix ? ` — ${x.suffix}` : ''}` }));
    return allLabel != null && !s ? [{ code: '', text: allLabel }, ...found] : found;
  }, [tests, q, allLabel]);
  const pick = (o: Opt | undefined) => {
    if (!o) return;
    onChange(o.code);
    setOpen(false);
    setQ('');
  };
  const move = (d: number) => {
    const n = Math.max(0, Math.min(opts.length - 1, hi + d));
    setHi(n);
    listRef.current?.children[n]?.scrollIntoView({ block: 'nearest' });
  };
  return (
    <div className={`relative ${className ?? ''}`}>
      <input className="input w-full" role="combobox" aria-expanded={open}
        placeholder={open ? (label || placeholder || t('picker.testSearch')) : (placeholder ?? t('picker.selectTest'))}
        value={open ? q : label}
        onFocus={() => { setOpen(true); setQ(''); setHi(0); }}
        onBlur={() => window.setTimeout(() => setOpen(false), 150)}
        onChange={(e) => { setQ(e.target.value); setHi(0); setOpen(true); }}
        onKeyDown={(e) => {
          if (e.key === 'ArrowDown') { e.preventDefault(); if (!open) setOpen(true); else move(1); }
          else if (e.key === 'ArrowUp') { e.preventDefault(); move(-1); }
          else if (e.key === 'Enter') { e.preventDefault(); if (open) pick(opts[hi]); }
          else if (e.key === 'Escape') { setOpen(false); (e.target as HTMLInputElement).blur(); }
        }} />
      {open && (
        <div ref={listRef} role="listbox"
          className="absolute z-50 left-0 right-0 mt-1 max-h-60 overflow-y-auto rounded-md border border-line bg-[var(--color-surface)] shadow-lg text-[0.9286rem]">
          {opts.map((o, i) => (
            <div key={o.code || '__all'} role="option" aria-selected={o.code === value}
              onMouseDown={(e) => { e.preventDefault(); pick(o); }} onMouseEnter={() => setHi(i)}
              className={`px-3 py-1.5 cursor-pointer break-words ${i === hi ? 'bg-subtle' : ''} ${o.code === value ? 'text-primary-strong font-medium' : ''}`}>
              {o.text}
            </div>
          ))}
          {opts.length === 0 && <div className="px-3 py-2 text-muted">{t('picker.noTests')}</div>}
        </div>
      )}
    </div>
  );
}
