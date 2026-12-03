import { useCallback, useEffect, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from './api';
import { useAuth } from './store';

/**
 * Персональные настройки интерфейса (хранятся в профиле на сервере: /api/me/ui-prefs).
 * Загружаются один раз, изменения сохраняются с задержкой ~500 мс; localStorage — запасной кэш
 * (быстрый старт и работа при недоступном сервере).
 */
const SAVE_DELAY = 500;
const lsKey = (uid: number | undefined, key: string) => `uipref:${uid ?? 0}:${key}`;

function readLocal<T>(uid: number | undefined, key: string): T | undefined {
  try {
    const s = localStorage.getItem(lsKey(uid, key));
    return s == null ? undefined : (JSON.parse(s) as T);
  } catch {
    return undefined;
  }
}
function writeLocal(uid: number | undefined, key: string, v: unknown) {
  try {
    if (v === undefined) localStorage.removeItem(lsKey(uid, key));
    else localStorage.setItem(lsKey(uid, key), JSON.stringify(v));
  } catch { /* переполнение/запрет хранилища — не критично */ }
}

/** Все настройки текущего пользователя (ключ → значение). */
export function useUiPrefsAll() {
  const uid = useAuth((s) => s.user?.id);
  return useQuery({
    queryKey: ['ui-prefs', uid],
    queryFn: async () => (await api.get<Record<string, unknown>>('/me/ui-prefs')).data ?? {},
    enabled: uid != null,
    staleTime: Infinity,
    retry: 1,
  });
}

/**
 * Одна настройка: [значение, установить, сбросить].
 * set(undefined) или reset() — удаляет настройку (возврат к значению по умолчанию).
 */
export function useUiPref<T>(key: string, def: T): [T, (v: T | undefined) => void, () => void] {
  const uid = useAuth((s) => s.user?.id);
  const qc = useQueryClient();
  const all = useUiPrefsAll();
  const [local, setLocal] = useState<T | undefined>(() => readLocal<T>(uid, key));
  const touched = useRef(false);
  const timer = useRef<number | undefined>(undefined);

  // Значение с сервера приоритетнее кэша, пока пользователь сам ничего не менял
  useEffect(() => {
    if (!all.data || touched.current) return;
    const srv = all.data[key] as T | undefined;
    setLocal(srv);
    writeLocal(uid, key, srv);
  }, [all.data, key, uid]);

  useEffect(() => () => window.clearTimeout(timer.current), []);

  const set = useCallback((v: T | undefined) => {
    touched.current = true;
    setLocal(v);
    writeLocal(uid, key, v);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => {
      const req = v === undefined
        ? api.delete(`/me/ui-prefs/${encodeURIComponent(key)}`)
        : api.put(`/me/ui-prefs/${encodeURIComponent(key)}`, JSON.stringify(v), { headers: { 'Content-Type': 'application/json' } });
      req.then(() => {
        qc.setQueryData<Record<string, unknown>>(['ui-prefs', uid], (old) => {
          const n = { ...(old ?? {}) };
          if (v === undefined) delete n[key]; else n[key] = v;
          return n;
        });
      }).catch(() => { /* остаётся в localStorage; повторим при следующем изменении */ });
    }, SAVE_DELAY);
  }, [key, uid, qc]);

  const reset = useCallback(() => set(undefined), [set]);
  return [local === undefined ? def : local, set, reset];
}

// ---------- настройки таблиц ----------

export type NumOp = 'eq' | 'ne' | 'gt' | 'ge' | 'lt' | 'le' | 'between';
export type ColumnFilter =
  | { kind: 'values'; excluded: string[] }
  | { kind: 'number'; op: NumOp; a: string; b?: string }
  | { kind: 'text'; q: string }
  | { kind: 'date'; from?: string; to?: string };
export interface SortState { key: string; dir: 'asc' | 'desc' }
export interface TablePrefs {
  order?: string[];
  hidden?: string[];
  sort?: SortState | null;
  filters?: Record<string, ColumnFilter>;
}

/** Настройки таблицы по tableId (без tableId — только в памяти страницы). */
export function useTablePrefs(tableId: string | undefined): [TablePrefs, (p: TablePrefs) => void] {
  const [saved, setSaved] = useUiPref<TablePrefs>(`table.${tableId ?? '_'}`, {});
  const [mem, setMem] = useState<TablePrefs>({});
  const set = useCallback((p: TablePrefs) => {
    const empty = !p.order?.length && !p.hidden?.length && !p.sort && !Object.keys(p.filters ?? {}).length;
    if (tableId) setSaved(empty ? undefined : p); else setMem(p);
  }, [tableId, setSaved]);
  return [tableId ? saved : mem, set];
}
