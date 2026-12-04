import { ReactNode, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { ArrowDown, ArrowUp, ChevronDown, ChevronUp, Columns3, Filter, FilterX, RotateCcw, X } from 'lucide-react';
import { t } from '../i18n';
import { ColumnFilter, NumOp, SortState, TablePrefs, useTablePrefs } from '../lib/prefs';
import { Pager } from './ui';

export type FilterType = 'values' | 'number' | 'date' | 'text' | 'none';
type Val = string | number | boolean | null | undefined;

export interface Column<T> {
  /** Стабильный ключ: по нему сохраняются порядок, видимость, сортировка и фильтры. */
  key: string;
  title: ReactNode;
  render: (row: T) => ReactNode;
  align?: 'left' | 'right' | 'center';
  width?: string;
  /** Значение для фильтра и сортировки. Не задано — берётся row[key], если это число/строка/логическое. */
  value?: (row: T) => Val;
  /** Тип фильтра; по умолчанию определяется по данным (числа → number, даты YYYY-MM-DD → date, иначе values). */
  filterType?: FilterType;
  /** Можно ли сортировать (по умолчанию — если есть значение). */
  sortable?: boolean;
  /** Можно ли скрыть колонку (по умолчанию да). */
  hideable?: boolean;
  /** Текст заголовка для меню колонок (если title — не строка). */
  label?: string;
  /** Переносить длинный текст в ячейке вместо горизонтальной прокрутки. */
  wrap?: boolean;
}

interface Props<T> {
  columns: Column<T>[];
  rows: T[];
  rowKey: (row: T) => string | number;
  loading?: boolean;
  empty?: string;
  onRowClick?: (row: T) => void;
  /** fill=true — таблица растягивается до низа экрана; 'parent' — на всю высоту родителя (flex/grid); false — maxHeight. */
  fill?: boolean | 'parent';
  maxHeight?: number;
  /** Идентификатор таблицы: включает сохранение настроек (колонки, сортировка, фильтры) в профиле пользователя. */
  tableId?: string;
  /** Размер страницы для пагинации внутри таблицы (после фильтров и сортировки). */
  pageSize?: number;
  /** Данные — одна страница с сервера: показываем подсказку, что фильтры колонок действуют только на неё. */
  serverPaged?: boolean;
  /** Дополнительные элементы в панели над таблицей (слева). */
  toolbar?: ReactNode;
  /** Сообщает отфильтрованные/отсортированные строки (например, для «подтвердить видимые»). */
  onVisibleRowsChange?: (rows: T[]) => void;
}

const ISO_DATE = /^\d{4}-\d{2}-\d{2}/;
const strOf = (v: Val) => (v == null ? '' : typeof v === 'boolean' ? (v ? t('common.yes') : t('common.no')) : String(v));
const collator = new Intl.Collator('ru', { numeric: true, sensitivity: 'base' });

function accessor<T>(c: Column<T>): (r: T) => Val {
  if (c.value) return c.value;
  return (r: T) => {
    const v = (r as Record<string, unknown>)?.[c.key];
    return typeof v === 'string' || typeof v === 'number' || typeof v === 'boolean' ? v : undefined;
  };
}

function detectType<T>(c: Column<T>, rows: T[], get: (r: T) => Val): FilterType {
  if (c.filterType) return c.filterType;
  let seen = 0, nums = 0, dates = 0;
  for (const r of rows) {
    const v = get(r);
    if (v == null || v === '') continue;
    seen++;
    if (typeof v === 'number') nums++;
    else if (typeof v === 'string' && ISO_DATE.test(v)) dates++;
    if (seen >= 200) break;
  }
  if (!seen) return c.value ? 'values' : 'none';
  if (nums === seen) return 'number';
  if (dates === seen) return 'date';
  return 'values';
}

function passes(f: ColumnFilter, v: Val): boolean {
  switch (f.kind) {
    case 'values': return !f.excluded.includes(strOf(v));
    case 'text': return !f.q.trim() || strOf(v).toLowerCase().includes(f.q.trim().toLowerCase());
    case 'date': {
      const d = typeof v === 'string' ? v.slice(0, 10) : '';
      if (!d) return !f.from && !f.to;
      return (!f.from || d >= f.from) && (!f.to || d <= f.to);
    }
    case 'number': {
      const a = Number(f.a.replace(',', '.')), b = Number((f.b ?? '').replace(',', '.'));
      if (f.a.trim() === '' || !Number.isFinite(a)) return true;
      const x = typeof v === 'number' ? v : Number(v);
      if (v == null || v === '' || !Number.isFinite(x)) return false;
      switch (f.op) {
        case 'eq': return x === a;
        case 'ne': return x !== a;
        case 'gt': return x > a;
        case 'ge': return x >= a;
        case 'lt': return x < a;
        case 'le': return x <= a;
        case 'between': return !Number.isFinite(b) || (f.b ?? '').trim() === '' ? x >= a : x >= Math.min(a, b) && x <= Math.max(a, b);
      }
    }
  }
  return true;
}

function cmp(a: Val, b: Val): number {
  const an = a == null || a === '', bn = b == null || b === '';
  if (an || bn) return an && bn ? 0 : an ? 1 : -1; // пустые — в конце
  if (typeof a === 'number' && typeof b === 'number') return a - b;
  return collator.compare(String(a), String(b));
}

/** Всплывающее окно, привязанное к элементу (через портал, чтобы не обрезалось прокруткой таблицы). */
function Popover({ anchor, onClose, children, align = 'left' }: { anchor: HTMLElement; onClose: () => void; children: ReactNode; align?: 'left' | 'right' }) {
  const ref = useRef<HTMLDivElement>(null);
  const r = anchor.getBoundingClientRect();
  const [pos, setPos] = useState({ top: r.bottom + 4, left: align === 'right' ? r.right : r.left });
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const w = el.offsetWidth, h = el.offsetHeight;
    let left = align === 'right' ? r.right - w : r.left;
    left = Math.max(8, Math.min(left, window.innerWidth - w - 8));
    let top = r.bottom + 4;
    if (top + h > window.innerHeight - 8) top = Math.max(8, r.top - h - 4);
    setPos({ top, left });
  }, []); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    const down = (e: MouseEvent) => {
      if (!ref.current?.contains(e.target as Node) && !anchor.contains(e.target as Node)) onClose();
    };
    const key = (e: KeyboardEvent) => e.key === 'Escape' && onClose();
    document.addEventListener('mousedown', down);
    document.addEventListener('keydown', key);
    window.addEventListener('resize', onClose);
    return () => {
      document.removeEventListener('mousedown', down);
      document.removeEventListener('keydown', key);
      window.removeEventListener('resize', onClose);
    };
  }, [anchor, onClose]);
  return createPortal(
    <div ref={ref} className="card fixed z-[60] p-3 grid gap-2 text-[0.9286rem] font-normal text-ink normal-case"
      style={{ top: pos.top, left: pos.left, minWidth: 240, maxWidth: 360 }} onClick={(e) => e.stopPropagation()}>
      {children}
    </div>,
    document.body,
  );
}

const NUM_OPS: NumOp[] = ['eq', 'ne', 'gt', 'ge', 'lt', 'le', 'between'];

/** Окно фильтра колонки (как в Excel): список значений, условие по числу, диапазон дат или «содержит». */
function FilterPopup({ type, values, filter, onApply, onClose, anchor }: {
  type: FilterType; values: string[]; filter?: ColumnFilter; onApply: (f: ColumnFilter | undefined) => void; onClose: () => void; anchor: HTMLElement;
}) {
  const [q, setQ] = useState('');
  const [excluded, setExcluded] = useState<Set<string>>(new Set(filter?.kind === 'values' ? filter.excluded : []));
  const [op, setOp] = useState<NumOp>(filter?.kind === 'number' ? filter.op : 'ge');
  const [a, setA] = useState(filter?.kind === 'number' ? filter.a : '');
  const [b, setB] = useState(filter?.kind === 'number' ? filter.b ?? '' : '');
  const [text, setText] = useState(filter?.kind === 'text' ? filter.q : '');
  const [from, setFrom] = useState(filter?.kind === 'date' ? filter.from ?? '' : '');
  const [to, setTo] = useState(filter?.kind === 'date' ? filter.to ?? '' : '');
  const shown = useMemo(() => {
    const s = q.trim().toLowerCase();
    return s ? values.filter((v) => (v || t('table.blank')).toLowerCase().includes(s)) : values;
  }, [values, q]);

  const apply = () => {
    if (type === 'values') onApply(excluded.size ? { kind: 'values', excluded: [...excluded] } : undefined);
    else if (type === 'number') onApply(a.trim() ? { kind: 'number', op, a, b: op === 'between' ? b : undefined } : undefined);
    else if (type === 'date') onApply(from || to ? { kind: 'date', from: from || undefined, to: to || undefined } : undefined);
    else onApply(text.trim() ? { kind: 'text', q: text } : undefined);
    onClose();
  };
  const toggle = (v: string) => {
    const n = new Set(excluded);
    if (n.has(v)) n.delete(v); else n.add(v);
    setExcluded(n);
  };

  return (
    <Popover anchor={anchor} onClose={onClose}>
      {type === 'values' && (
        <>
          <input className="input" autoFocus placeholder={t('table.search')} value={q} onChange={(e) => setQ(e.target.value)} />
          <div className="flex gap-2">
            <button type="button" className="btn-secondary btn-sm" onClick={() => { const n = new Set(excluded); shown.forEach((v) => n.delete(v)); setExcluded(n); }}>{t('table.selectAll')}</button>
            <button type="button" className="btn-secondary btn-sm" onClick={() => { const n = new Set(excluded); shown.forEach((v) => n.add(v)); setExcluded(n); }}>{t('table.clearAll')}</button>
          </div>
          <div className="max-h-[260px] overflow-auto grid gap-1 pr-1">
            {shown.map((v) => (
              <label key={v} className="check-control">
                <input type="checkbox" checked={!excluded.has(v)} onChange={() => toggle(v)} />
                <span className="truncate">{v || <i className="text-muted">{t('table.blank')}</i>}</span>
              </label>
            ))}
            {shown.length === 0 && <span className="text-muted">{t('common.empty')}</span>}
          </div>
        </>
      )}
      {type === 'number' && (
        <>
          <select className="input" value={op} onChange={(e) => setOp(e.target.value as NumOp)}>
            {NUM_OPS.map((o) => <option key={o} value={o}>{t(`table.op_${o}`)}</option>)}
          </select>
          <input className="input" autoFocus inputMode="decimal" placeholder={op === 'between' ? t('table.from') : t('table.value')} value={a}
            onChange={(e) => setA(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && apply()} />
          {op === 'between' && <input className="input" inputMode="decimal" placeholder={t('table.to')} value={b}
            onChange={(e) => setB(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && apply()} />}
        </>
      )}
      {type === 'date' && (
        <>
          <label className="grid gap-1"><span className="text-muted">{t('table.from')}</span><input type="date" className="input" value={from} onChange={(e) => setFrom(e.target.value)} /></label>
          <label className="grid gap-1"><span className="text-muted">{t('table.to')}</span><input type="date" className="input" value={to} onChange={(e) => setTo(e.target.value)} /></label>
        </>
      )}
      {type === 'text' && (
        <input className="input" autoFocus placeholder={t('table.contains')} value={text} onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => e.key === 'Enter' && apply()} />
      )}
      <div className="flex gap-2 justify-end">
        <button type="button" className="btn-secondary btn-sm" onClick={() => { onApply(undefined); onClose(); }}><FilterX className="icon-sm" />{t('table.clearFilter')}</button>
        <button type="button" className="btn btn-sm" onClick={apply}>{t('table.apply')}</button>
      </div>
    </Popover>
  );
}

/** Меню настройки колонок: видимость и порядок. */
function ColumnsMenu<T>({ columns, prefs, onChange, onReset, anchor, onClose }: {
  columns: Column<T>[]; prefs: TablePrefs; onChange: (p: TablePrefs) => void; onReset: () => void; anchor: HTMLElement; onClose: () => void;
}) {
  const hidden = new Set(prefs.hidden ?? []);
  const move = (i: number, d: number) => {
    const keys = columns.map((c) => c.key);
    const j = i + d;
    if (j < 0 || j >= keys.length) return;
    [keys[i], keys[j]] = [keys[j], keys[i]];
    onChange({ ...prefs, order: keys });
  };
  const [drag, setDrag] = useState<number | null>(null);
  const drop = (to: number) => {
    if (drag == null || drag === to) return;
    const keys = columns.map((c) => c.key);
    const [k] = keys.splice(drag, 1);
    keys.splice(to, 0, k);
    onChange({ ...prefs, order: keys });
    setDrag(null);
  };
  return (
    <Popover anchor={anchor} onClose={onClose} align="right">
      <b>{t('table.columnsTitle')}</b>
      <span className="text-[0.8571rem] text-muted">{t('table.columnsHint')}</span>
      <div className="max-h-[320px] overflow-auto grid gap-1">
        {columns.map((c, i) => {
          const name = c.label ?? (typeof c.title === 'string' ? c.title : c.key);
          const canHide = c.hideable !== false;
          return (
            <div key={c.key} draggable onDragStart={() => setDrag(i)} onDragOver={(e) => e.preventDefault()} onDrop={() => drop(i)}
              className={`flex items-center gap-2 rounded-[6px] px-1 ${drag === i ? 'bg-subtle' : ''}`}>
              <label className="check-control flex-1 cursor-grab">
                <input type="checkbox" disabled={!canHide} checked={!hidden.has(c.key)} onChange={() => {
                  const n = new Set(hidden);
                  if (n.has(c.key)) n.delete(c.key); else n.add(c.key);
                  onChange({ ...prefs, hidden: [...n] });
                }} />
                <span className="truncate">{name || '—'}</span>
              </label>
              <button type="button" className="btn-icon" title={t('table.moveUp')} disabled={i === 0} onClick={() => move(i, -1)}><ChevronUp className="icon-sm" /></button>
              <button type="button" className="btn-icon" title={t('table.moveDown')} disabled={i === columns.length - 1} onClick={() => move(i, 1)}><ChevronDown className="icon-sm" /></button>
            </div>
          );
        })}
      </div>
      <button type="button" className="btn-secondary btn-sm w-fit" onClick={onReset}><RotateCcw className="icon-sm" />{t('table.resetColumns')}</button>
    </Popover>
  );
}

/**
 * Таблица: закреплённый заголовок, растягивается до низа экрана, пустое состояние по центру.
 * Фильтры в заголовках (как в Excel), сортировка по клику на заголовок, настройка колонок;
 * с tableId настройки сохраняются в профиле пользователя.
 */
export default function DataTable<T>({
  columns, rows, rowKey, loading, empty, onRowClick, fill = true, maxHeight = 420, tableId, pageSize, serverPaged, toolbar, onVisibleRowsChange,
}: Props<T>) {
  const ref = useRef<HTMLDivElement>(null);
  const [h, setH] = useState<number | undefined>(undefined);
  const [prefs, setPrefs] = useTablePrefs(tableId);
  const [offset, setOffset] = useState(0);
  const [popup, setPopup] = useState<{ key: string; el: HTMLElement } | null>(null);
  const [colsMenu, setColsMenu] = useState<HTMLElement | null>(null);

  // Порядок колонок: сохранённый порядок, новые колонки — на своих местах в конце
  const ordered = useMemo(() => {
    const order = prefs.order ?? [];
    const pos = new Map(order.map((k, i) => [k, i]));
    return [...columns].map((c, i) => ({ c, i })).sort((x, y) => {
      const a = pos.get(x.c.key), b = pos.get(y.c.key);
      if (a != null && b != null) return a - b;
      if (a != null) return -1;
      if (b != null) return 1;
      return x.i - y.i;
    }).map((x) => x.c);
  }, [columns, prefs.order]);
  const hidden = useMemo(() => new Set(prefs.hidden ?? []), [prefs.hidden]);
  const visible = ordered.filter((c) => c.hideable === false || !hidden.has(c.key));

  const meta = useMemo(() => {
    const m = new Map<string, { get: (r: T) => Val; type: FilterType }>();
    for (const c of columns) {
      const get = accessor(c);
      m.set(c.key, { get, type: detectType(c, rows, get) });
    }
    return m;
  }, [columns, rows]);

  const filters = prefs.filters ?? {};
  const activeFilters = Object.entries(filters).filter(([k]) => meta.has(k));
  const sort: SortState | null = prefs.sort && meta.has(prefs.sort.key) ? prefs.sort : null;

  const processed = useMemo(() => {
    let out = rows;
    if (activeFilters.length) {
      out = out.filter((r) => activeFilters.every(([k, f]) => passes(f, meta.get(k)!.get(r))));
    }
    if (sort) {
      const get = meta.get(sort.key)!.get;
      const dir = sort.dir === 'asc' ? 1 : -1;
      out = [...out].sort((a, b) => {
        const va = get(a), vb = get(b);
        const empty = (va == null || va === '') !== (vb == null || vb === '');
        return empty ? cmp(va, vb) : cmp(va, vb) * dir;
      });
    }
    return out;
  }, [rows, activeFilters, sort, meta]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => { onVisibleRowsChange?.(processed); }, [processed]); // eslint-disable-line react-hooks/exhaustive-deps
  useEffect(() => {
    if (pageSize && offset >= processed.length && offset > 0) setOffset(0);
  }, [processed.length, pageSize, offset]);
  const pageRows = pageSize ? processed.slice(offset, offset + pageSize) : processed;

  useLayoutEffect(() => {
    if (fill !== true) return;
    const calc = () => {
      if (!ref.current) return;
      const top = ref.current.getBoundingClientRect().top;
      setH(Math.max(240, window.innerHeight - top - (pageSize ? 64 : 24)));
    };
    calc();
    window.addEventListener('resize', calc);
    return () => window.removeEventListener('resize', calc);
  }, [fill, rows.length, pageSize]);

  const setFilter = (key: string, f: ColumnFilter | undefined) => {
    const n = { ...filters };
    if (f) n[key] = f; else delete n[key];
    setPrefs({ ...prefs, filters: n });
    setOffset(0);
  };
  const cycleSort = (key: string) => {
    const next: SortState | null = sort?.key !== key ? { key, dir: 'asc' } : sort.dir === 'asc' ? { key, dir: 'desc' } : null;
    setPrefs({ ...prefs, sort: next });
  };
  const distinct = (key: string) => {
    const get = meta.get(key)!.get;
    const s = new Set<string>();
    rows.forEach((r) => s.add(strOf(get(r))));
    // текущие исключённые значения оставляем в списке, даже если их нет в данных
    const f = filters[key];
    if (f?.kind === 'values') f.excluded.forEach((v) => s.add(v));
    return [...s].sort((a, b) => cmp(a, b));
  };

  const showToolbar = tableId != null || toolbar != null || serverPaged;
  const filtered = activeFilters.length > 0;

  const table = (
    <div ref={ref} className={`card overflow-auto relative ${fill === 'parent' ? 'flex-1 min-h-0' : ''}`}
      style={{ height: fill === true ? h : undefined, maxHeight: fill ? undefined : maxHeight, scrollBehavior: 'smooth' }}>
      <table className="w-full border-collapse text-[0.9286rem]">
        <thead className="sticky top-0 z-10 bg-[var(--color-table-head)]">
          <tr>
            {visible.map((c) => {
              const m = meta.get(c.key)!;
              const canSort = c.sortable ?? m.type !== 'none';
              const canFilter = m.type !== 'none';
              const isF = !!filters[c.key];
              const align = c.align ?? 'left';
              return (
                <th key={c.key} style={{ width: c.width }}
                  className={`px-[10px] py-[9px] border-b border-line text-muted font-semibold whitespace-nowrap text-${align}`}>
                  <span className={`inline-flex items-center gap-1 ${align === 'right' ? 'flex-row-reverse' : ''}`}>
                    <span className={canSort ? 'cursor-pointer select-none hover:text-ink' : ''} title={canSort ? t('table.sortHint') : undefined}
                      onClick={canSort ? () => cycleSort(c.key) : undefined}>{c.title}</span>
                    {sort?.key === c.key && (sort.dir === 'asc' ? <ArrowUp className="w-3 h-3 text-brand" /> : <ArrowDown className="w-3 h-3 text-brand" />)}
                    {canFilter && (
                      <button type="button" title={isF ? t('table.filterActive') : t('table.filter')}
                        className={`inline-flex items-center justify-center w-5 h-5 rounded-[4px] hover:bg-subtle ${isF ? 'text-brand bg-primary-soft' : 'text-muted opacity-60 hover:opacity-100'}`}
                        onClick={(e) => { e.stopPropagation(); setPopup(popup?.key === c.key ? null : { key: c.key, el: e.currentTarget }); }}>
                        <Filter className="w-3 h-3" />
                      </button>
                    )}
                  </span>
                </th>
              );
            })}
          </tr>
        </thead>
        <tbody>
          {pageRows.map((r) => (
            <tr key={rowKey(r)} onClick={onRowClick ? () => onRowClick(r) : undefined}
              className={onRowClick ? 'cursor-pointer hover:bg-[var(--color-table-row-hover)]' : ''}>
              {visible.map((c) => (
                <td key={c.key} className={`px-[10px] py-[8px] border-b border-line ${c.wrap ? 'whitespace-normal break-words' : 'whitespace-nowrap'} text-${c.align ?? 'left'}`}>{c.render(r)}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      {(loading || pageRows.length === 0) && (
        <div className="absolute inset-0 top-[40px] flex items-center justify-center text-muted pointer-events-none">
          {loading ? t('common.loading') : rows.length > 0 && filtered ? t('table.noMatches') : empty ?? t('common.empty')}
        </div>
      )}
    </div>
  );

  const popupCol = popup && meta.get(popup.key);
  return (
    <div className={fill === 'parent' ? 'flex flex-col gap-2 min-w-0 h-full' : 'grid gap-2 min-w-0'}>
      {showToolbar && (
        <div className="print-hide flex items-center gap-2 flex-wrap">
          {toolbar}
          {serverPaged && <span className="text-[0.8571rem] text-muted">{t('table.serverPagedHint')}</span>}
          <div className="ml-auto flex items-center gap-2 flex-wrap">
            {filtered && <span className="text-[0.8571rem] text-muted">{t('table.shownOf', { n: processed.length, total: rows.length })}</span>}
            {filtered && (
              <button type="button" className="btn-secondary btn-sm" onClick={() => { setPrefs({ ...prefs, filters: {} }); setOffset(0); }}>
                <X className="icon-sm" />{t('table.resetFilters')}
              </button>
            )}
            <button type="button" className="btn-secondary btn-sm" onClick={(e) => setColsMenu(colsMenu ? null : e.currentTarget)}>
              <Columns3 className="icon-sm" />{t('table.columns')}
            </button>
          </div>
        </div>
      )}
      {table}
      {pageSize != null && <Pager total={processed.length} limit={pageSize} offset={offset} onChange={setOffset} />}
      {popup && popupCol && (
        <FilterPopup key={popup.key} anchor={popup.el} type={popupCol.type} values={popupCol.type === 'values' ? distinct(popup.key) : []}
          filter={filters[popup.key]} onApply={(f) => setFilter(popup.key, f)} onClose={() => setPopup(null)} />
      )}
      {colsMenu && (
        <ColumnsMenu columns={ordered} prefs={prefs} anchor={colsMenu} onClose={() => setColsMenu(null)} onChange={setPrefs}
          onReset={() => setPrefs({ ...prefs, order: undefined, hidden: undefined, sort: null })} />
      )}
    </div>
  );
}
