import { ReactNode, useLayoutEffect, useRef, useState } from 'react';
import { t } from '../i18n';

export interface Column<T> {
  key: string;
  title: ReactNode;
  render: (row: T) => ReactNode;
  align?: 'left' | 'right' | 'center';
  width?: string;
}

interface Props<T> {
  columns: Column<T>[];
  rows: T[];
  rowKey: (row: T) => string | number;
  loading?: boolean;
  empty?: string;
  onRowClick?: (row: T) => void;
  /** fill=true — таблица растягивается до низа экрана; иначе maxHeight. */
  fill?: boolean;
  maxHeight?: number;
}

/** Таблица: мягкая прокрутка, закреплённый заголовок, растягивается до низа экрана, пустое состояние по центру. */
export default function DataTable<T>({ columns, rows, rowKey, loading, empty, onRowClick, fill = true, maxHeight = 420 }: Props<T>) {
  const ref = useRef<HTMLDivElement>(null);
  const [h, setH] = useState<number | undefined>(undefined);
  useLayoutEffect(() => {
    if (!fill) return;
    const calc = () => {
      if (!ref.current) return;
      const top = ref.current.getBoundingClientRect().top;
      setH(Math.max(240, window.innerHeight - top - 24));
    };
    calc();
    window.addEventListener('resize', calc);
    return () => window.removeEventListener('resize', calc);
  }, [fill, rows.length]);
  return (
    <div
      ref={ref}
      className="card overflow-auto relative"
      style={{ height: fill ? h : undefined, maxHeight: fill ? undefined : maxHeight, scrollBehavior: 'smooth' }}
    >
      <table className="w-full border-collapse text-[0.9286rem]">
        <thead className="sticky top-0 z-10 bg-[var(--color-table-head)]">
          <tr>
            {columns.map((c) => (
              <th key={c.key} style={{ width: c.width }}
                className={`px-[10px] py-[9px] border-b border-line text-muted font-semibold whitespace-nowrap text-${c.align ?? 'left'}`}>
                {c.title}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={rowKey(r)} onClick={onRowClick ? () => onRowClick(r) : undefined}
              className={onRowClick ? 'cursor-pointer hover:bg-[var(--color-table-row-hover)]' : ''}>
              {columns.map((c) => (
                <td key={c.key} className={`px-[10px] py-[8px] border-b border-line whitespace-nowrap text-${c.align ?? 'left'}`}>{c.render(r)}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      {(loading || rows.length === 0) && (
        <div className="absolute inset-0 top-[40px] flex items-center justify-center text-muted pointer-events-none">
          {loading ? t('common.loading') : empty ?? t('common.empty')}
        </div>
      )}
    </div>
  );
}
