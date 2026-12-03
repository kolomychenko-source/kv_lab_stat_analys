import type { ReactNode } from 'react';

export interface TabItem<K extends string> {
  key: K;
  label: ReactNode;
  /** Счётчик/бейдж справа от названия (например, число открытых тревог). */
  badge?: ReactNode;
}

/** Горизонтальные вкладки в общем стиле приложения (подчёркивание активной вкладки). */
export default function Tabs<K extends string>({ items, value, onChange, className = 'mb-4' }: {
  items: TabItem<K>[];
  value: K;
  onChange: (k: K) => void;
  className?: string;
}) {
  return (
    <div role="tablist" className={`flex flex-wrap gap-1 border-b border-line ${className}`}>
      {items.map((it) => (
        <button key={it.key} type="button" role="tab" aria-selected={value === it.key} onClick={() => onChange(it.key)}
          className={`px-4 h-[38px] -mb-px border-b-2 text-[1rem] inline-flex items-center gap-2 ${value === it.key ? 'border-brand text-ink font-medium' : 'border-transparent text-muted hover:text-ink'}`}>
          {it.label}
          {it.badge}
        </button>
      ))}
    </div>
  );
}
