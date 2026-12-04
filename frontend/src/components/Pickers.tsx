import { useMemo, useState } from 'react';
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
      {/* Пустой вариант нужен, иначе React при value=null подсвечивает первый тест,
          а клик по нему не вызывает onChange и тест фактически не выбирается. */}
      <select className="input input-area" size={6} value={value ?? ''} onChange={(e) => onChange(e.target.value ? Number(e.target.value) : null)}>
        <option value="" disabled className="text-muted">{t('picker.selectTest')}</option>
        {list.map((x) => {
          const n = markOf(x);
          return (
            <option key={x.id} value={x.id} className={n ? 'text-muted' : undefined}>
              {n ? '✓ ' : ''}{x.code} — {x.name}{x.unit ? ` (${x.unit})` : ''}{n ? ` · ${t('picker.configuredCount', { n })}` : ''}
            </option>
          );
        })}
      </select>
      {list.length === 0 && <span className="text-[0.8571rem] text-muted">{t('picker.noTests')}</span>}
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
