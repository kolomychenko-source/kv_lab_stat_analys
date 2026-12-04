import { useMemo, useRef, useState, type DragEvent, type ReactNode } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import {
  Check, ChevronDown, ChevronRight, ChevronsDownUp, ChevronsUpDown, Folder, FolderOpen, FolderPlus, GripVertical, Inbox, Pencil, Search, Trash2, X,
} from 'lucide-react';
import { api } from '../lib/api';
import type { MonitoringConfig, MonitoringGroup } from '../lib/types';
import { t } from '../i18n';
import { useUiPref } from '../lib/prefs';
import { ErrorBox } from '../components/ui';

/** Выбранный узел дерева: все конфигурации, группа или «без группы». */
export type TreeNode = 'all' | 'none' | number;

/** Ключ группы конфигурации с учётом удалённых групп (такие считаются «без группы»). */
export const nodeOf = (c: MonitoringConfig, groups: MonitoringGroup[]): 'none' | number =>
  (c.groupId && groups.some((g) => g.id === c.groupId) ? c.groupId : 'none');

type Drag = { kind: 'config'; id: number } | { kind: 'group'; id: number } | null;

interface Props {
  configs: MonitoringConfig[];
  groups: MonitoringGroup[];
  isAdmin: boolean;
  node: TreeNode;
  onNode: (n: TreeNode) => void;
  onOpen: (id: number) => void;
  sub: (c: MonitoringConfig) => string;
}

/**
 * Дерево «группы → тесты» для страницы мониторинга.
 * Администратор перетаскивает тест в группу (или в «Без группы»), меняет порядок групп перетаскиванием,
 * создаёт, переименовывает и удаляет группы прямо в дереве.
 */
export default function MonitoringTree({ configs, groups, isAdmin, node, onNode, onOpen, sub }: Props) {
  const qc = useQueryClient();
  const [collapsed, setCollapsed] = useUiPref<string[]>('monitoring.treeCollapsed', []);
  const [q, setQ] = useState('');
  const [newName, setNewName] = useState('');
  const [rename, setRename] = useState<{ id: number; name: string } | null>(null);
  const drag = useRef<Drag>(null);
  const [over, setOver] = useState<string | null>(null);

  const refresh = () => {
    qc.invalidateQueries({ queryKey: ['monitoring-groups'] });
    qc.invalidateQueries({ queryKey: ['monitoring-configs'] });
  };

  const move = useMutation({
    mutationFn: async ({ id, groupId }: { id: number; groupId: number | null }) =>
      (await api.put<MonitoringConfig>(`/monitoring/configs/${id}/group`, { groupId })).data,
    onMutate: ({ id, groupId }) => {
      const prev = qc.getQueryData<MonitoringConfig[]>(['monitoring-configs']);
      qc.setQueryData<MonitoringConfig[]>(['monitoring-configs'], (l) => l?.map((c) => (c.id === id ? { ...c, groupId } : c)));
      return { prev };
    },
    onError: (_e, _v, ctx) => { if (ctx?.prev) qc.setQueryData(['monitoring-configs'], ctx.prev); },
    onSettled: () => qc.invalidateQueries({ queryKey: ['monitoring-configs'] }),
  });
  const reorder = useMutation({
    mutationFn: async (ids: number[]) => (await api.put<MonitoringGroup[]>('/monitoring/groups/order', { ids })).data,
    onMutate: (ids) => {
      const prev = qc.getQueryData<MonitoringGroup[]>(['monitoring-groups']);
      qc.setQueryData<MonitoringGroup[]>(['monitoring-groups'], (l) =>
        l && ids.map((id, i) => ({ ...l.find((g) => g.id === id)!, sortOrder: (i + 1) * 10 })).filter((g) => g.id));
      return { prev };
    },
    onError: (_e, _v, ctx) => { if (ctx?.prev) qc.setQueryData(['monitoring-groups'], ctx.prev); },
    onSettled: () => qc.invalidateQueries({ queryKey: ['monitoring-groups'] }),
  });
  const create = useMutation({
    mutationFn: async (name: string) => {
      const sortOrder = groups.reduce((m, g) => Math.max(m, g.sortOrder), 0) + 10;
      return (await api.post<MonitoringGroup>('/monitoring/groups', { name, sortOrder })).data;
    },
    onSuccess: () => { setNewName(''); refresh(); },
  });
  const save = useMutation({
    mutationFn: async ({ id, name }: { id: number; name: string }) => {
      const g = groups.find((x) => x.id === id);
      return (await api.put<MonitoringGroup>(`/monitoring/groups/${id}`, { name, sortOrder: g?.sortOrder ?? 0 })).data;
    },
    onSuccess: () => { setRename(null); refresh(); },
  });
  const del = useMutation({
    mutationFn: async (id: number) => { await api.delete(`/monitoring/groups/${id}`); },
    onSuccess: (_, id) => { if (node === id) onNode('all'); refresh(); },
  });

  // Тесты по узлам с учётом поиска
  const needle = q.trim().toLowerCase();
  const byNode = useMemo(() => {
    const m = new Map<'none' | number, MonitoringConfig[]>();
    for (const c of configs) {
      if (needle && !`${c.name} ${c.testCode}`.toLowerCase().includes(needle)) continue;
      const k = nodeOf(c, groups);
      m.set(k, [...(m.get(k) ?? []), c]);
    }
    for (const l of m.values()) l.sort((a, b) => (a.name || a.testCode).localeCompare(b.name || b.testCode, 'ru'));
    return m;
  }, [configs, groups, needle]);

  const isOpen = (k: string) => !!needle || !collapsed.includes(k);
  const toggle = (k: string) => setCollapsed(collapsed.includes(k) ? collapsed.filter((x) => x !== k) : [...collapsed, k]);
  const allKeys = [...groups.map((g) => String(g.id)), 'none'];

  // ---- перетаскивание ----
  const start = (e: DragEvent, d: NonNullable<Drag>) => {
    drag.current = d;
    e.dataTransfer.effectAllowed = 'move';
    e.dataTransfer.setData('text/plain', `${d.kind}:${d.id}`); // нужно Firefox для старта перетаскивания
  };
  const end = () => { drag.current = null; setOver(null); };
  /** Можно ли бросить текущий элемент на узел target. */
  const canDrop = (target: 'none' | number) => {
    const d = drag.current;
    if (!d) return false;
    if (d.kind === 'group') return typeof target === 'number' && target !== d.id;
    const c = configs.find((x) => x.id === d.id);
    return !!c && nodeOf(c, groups) !== target;
  };
  const dropProps = (target: 'none' | number) => (isAdmin ? {
    onDragOver: (e: DragEvent) => {
      if (!canDrop(target)) return;
      e.preventDefault();
      e.dataTransfer.dropEffect = 'move';
      if (over !== String(target)) setOver(String(target));
    },
    onDragLeave: (e: DragEvent) => {
      if (!e.currentTarget.contains(e.relatedTarget as Node | null) && over === String(target)) setOver(null);
    },
    onDrop: (e: DragEvent) => {
      e.preventDefault();
      const d = drag.current;
      const ok = canDrop(target); // до end(): canDrop читает drag.current
      end();
      if (!d || !ok) return;
      if (d.kind === 'config') {
        move.mutate({ id: d.id, groupId: target === 'none' ? null : target });
        if (target !== 'none' && collapsed.includes(String(target))) toggle(String(target));
      } else if (typeof target === 'number') {
        // группа встаёт перед целевой (или после, если тащим сверху вниз)
        const ids = groups.map((g) => g.id).filter((id) => id !== d.id);
        const from = groups.findIndex((g) => g.id === d.id);
        const to = groups.findIndex((g) => g.id === target);
        const at = ids.indexOf(target) + (from < to ? 1 : 0);
        ids.splice(at, 0, d.id);
        reorder.mutate(ids);
      }
    },
  } : {});

  const leaf = (c: MonitoringConfig) => (
    <li key={c.id}>
      <div
        role="button" tabIndex={0}
        draggable={isAdmin}
        onDragStart={(e) => start(e, { kind: 'config', id: c.id })}
        onDragEnd={end}
        onClick={() => onOpen(c.id)}
        onKeyDown={(e) => { if (e.key === 'Enter') onOpen(c.id); }}
        title={isAdmin ? t('monitoring.treeDragTest') : undefined}
        className={`group flex items-start gap-1.5 pl-7 pr-2 py-1.5 rounded-md cursor-pointer hover:bg-subtle ${move.isPending && move.variables?.id === c.id ? 'opacity-60' : ''}`}
      >
        {isAdmin && <GripVertical className="w-3.5 h-3.5 mt-[3px] text-muted opacity-0 group-hover:opacity-100 shrink-0 cursor-grab" />}
        {/* Карточка: название переносится (до 2 строк), под ним — код теста и параметры серии */}
        <div className="flex-1 min-w-0">
          <div className="font-medium line-clamp-2 leading-snug break-words" title={c.name || c.testCode}>{c.name || c.testCode}</div>
          <div className="flex items-center gap-1 mt-0.5 text-[0.75rem] text-muted flex-wrap">
            {c.name && <span className="font-mono">{c.testCode}</span>}
            {c.sex !== 'both' && <span className="tag-info py-0 px-1">{t(c.sex === 'M' ? 'monitoring.sexM' : 'monitoring.sexF')}</span>}
            {c.equipmentId && <span className="tag-info py-0 px-1 break-words" title={t('monitoring.equipRestricted')}>⚙ {sub(c).split(' · ').slice(1).join(' · ')}</span>}
            {!c.active && <span className="tag-muted py-0 px-1">{t('monitoring.inactive')}</span>}
          </div>
        </div>
      </div>
    </li>
  );

  const folder = (key: 'none' | number, title: ReactNode, g?: MonitoringGroup) => {
    const k = String(key);
    const items = byNode.get(key) ?? [];
    const total = configs.filter((c) => nodeOf(c, groups) === key).length;
    if (needle && !items.length) return null;
    const open = isOpen(k);
    const editing = g && rename?.id === g.id;
    return (
      <li key={k} {...dropProps(key)} className={`rounded-lg ${over === k ? 'bg-primary-soft outline outline-1 outline-brand' : ''}`}>
        <div
          draggable={isAdmin && !!g && !editing}
          onDragStart={(e) => g && start(e, { kind: 'group', id: g.id })}
          onDragEnd={end}
          className={`group flex items-center gap-1 px-1 py-1 rounded-md ${node === key ? 'bg-subtle font-semibold' : 'hover:bg-subtle'}`}
        >
          <button type="button" className="btn-icon p-0.5" onClick={() => toggle(k)} title={open ? t('monitoring.treeCollapse') : t('monitoring.treeExpand')}>
            {open ? <ChevronDown className="icon-sm" /> : <ChevronRight className="icon-sm" />}
          </button>
          {editing ? (
            <form className="flex flex-1 items-center gap-1" onSubmit={(e) => { e.preventDefault(); if (rename.name.trim()) save.mutate({ id: g.id, name: rename.name.trim() }); }}>
              <input className="input py-0.5" autoFocus value={rename.name} maxLength={200}
                onChange={(e) => setRename({ id: g.id, name: e.target.value })} onKeyDown={(e) => { if (e.key === 'Escape') setRename(null); }} />
              <button type="submit" className="btn-icon" title={t('common.save')} disabled={!rename.name.trim() || save.isPending}><Check className="icon-sm" /></button>
              <button type="button" className="btn-icon" title={t('common.cancel')} onClick={() => setRename(null)}><X className="icon-sm" /></button>
            </form>
          ) : (
            <>
              <button type="button" className="flex flex-1 min-w-0 items-center gap-1.5 text-left" onClick={() => onNode(node === key ? 'all' : key)}
                title={t('monitoring.treeFilterHint')}>
                {g ? (open ? <FolderOpen className="icon-sm text-brand shrink-0" /> : <Folder className="icon-sm text-brand shrink-0" />) : <Inbox className="icon-sm text-muted shrink-0" />}
                <span className="truncate">{title}</span>
                <span className="text-[0.8571rem] text-muted font-normal">({needle ? `${items.length}/${total}` : total})</span>
              </button>
              {isAdmin && g && (
                <span className="flex opacity-0 group-hover:opacity-100 focus-within:opacity-100">
                  <GripVertical className="w-3.5 h-3.5 text-muted self-center cursor-grab" aria-label={t('monitoring.treeDragGroup')} />
                  <button type="button" className="btn-icon p-0.5" title={t('monitoring.editGroup')} onClick={() => setRename({ id: g.id, name: g.name })}><Pencil className="icon-sm" /></button>
                  <button type="button" className="btn-icon p-0.5" title={t('monitoring.deleteGroup')} disabled={del.isPending}
                    onClick={() => { if (confirm(t('monitoring.confirmDeleteGroup'))) del.mutate(g.id); }}><Trash2 className="icon-sm" /></button>
                </span>
              )}
            </>
          )}
        </div>
        {open && (
          items.length
            ? <ul className="grid">{items.map(leaf)}</ul>
            : <div className="pl-8 py-1 text-[0.8571rem] text-muted">{isAdmin ? t('monitoring.treeDropHere') : t('monitoring.treeEmptyGroup')}</div>
        )}
      </li>
    );
  };

  const hasUngrouped = configs.some((c) => nodeOf(c, groups) === 'none');

  return (
    <div className="panel grid gap-2 content-start">
      <div className="flex items-center gap-2">
        <h2 className="h2 m-0 flex-1">{t('monitoring.treeTitle')}</h2>
        <button type="button" className="btn-icon" title={t('monitoring.treeExpandAll')} onClick={() => setCollapsed([])}><ChevronsUpDown className="icon-sm" /></button>
        <button type="button" className="btn-icon" title={t('monitoring.treeCollapseAll')} onClick={() => setCollapsed(allKeys)}><ChevronsDownUp className="icon-sm" /></button>
      </div>
      <div className="relative">
        <Search className="icon-sm absolute left-2 top-1/2 -translate-y-1/2 text-muted pointer-events-none" />
        <input className="input pl-7" value={q} placeholder={t('monitoring.treeSearch')} onChange={(e) => setQ(e.target.value)} />
      </div>
      {isAdmin && (
        <form className="flex gap-1" onSubmit={(e) => { e.preventDefault(); if (newName.trim()) create.mutate(newName.trim()); }}>
          <input className="input" value={newName} maxLength={200} placeholder={t('monitoring.groupName')} onChange={(e) => setNewName(e.target.value)} />
          <button type="submit" className="btn-secondary shrink-0" title={t('monitoring.addGroup')} disabled={!newName.trim() || create.isPending}>
            <FolderPlus className="icon-sm" />
          </button>
        </form>
      )}
      <ErrorBox error={move.error || reorder.error || create.error || save.error || del.error} />
      <button type="button" className={`text-left px-2 py-1 rounded-md ${node === 'all' ? 'bg-subtle font-semibold' : 'hover:bg-subtle'}`} onClick={() => onNode('all')}>
        {t('monitoring.allGroups')} <span className="text-[0.8571rem] text-muted font-normal">({configs.length})</span>
      </button>
      <ul className="grid gap-0.5">
        {groups.map((g) => folder(g.id, g.name, g))}
        {(hasUngrouped || isAdmin) && folder('none', t('monitoring.noGroup'))}
      </ul>
      {needle && ![...byNode.values()].some((l) => l.length) && <div className="text-muted text-[0.9286rem] px-2">{t('monitoring.treeNothing')}</div>}
      {isAdmin && <p className="text-[0.8571rem] text-muted m-0">{t('monitoring.treeHint')}</p>}
    </div>
  );
}
