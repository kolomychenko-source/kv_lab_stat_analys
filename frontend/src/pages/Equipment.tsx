import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useSearchParams } from 'react-router-dom';
import { api } from '../lib/api';
import type { EquipmentItem, EquipmentSyncResult } from '../lib/types';
import { t } from '../i18n';
import { useIsAdmin } from '../lib/hooks';
import DataTable, { Column } from '../components/DataTable';
import Modal from '../components/Modal';
import { CheckField, ErrorBox, Field, PageHeader } from '../components/ui';
import { Pencil, Plus, RefreshCw, Save, Search, Trash2, X } from 'lucide-react';

function EquipmentModal({ item, onClose }: { item: EquipmentItem | null; onClose: () => void }) {
  const qc = useQueryClient();
  const [code, setCode] = useState(item?.code ?? '');
  const [name, setName] = useState(item?.name ?? '');
  const [alias, setAlias] = useState(item?.alias ?? '');
  const [model, setModel] = useState(item?.model ?? '');
  const [producer, setProducer] = useState(item?.producer ?? '');
  const [isActive, setIsActive] = useState(item?.isActive ?? true);
  const [notes, setNotes] = useState(item?.notes ?? '');
  const valid = name.trim() !== '';
  const m = useMutation({
    mutationFn: async () => {
      const body = { code: code.trim(), name: name.trim(), alias: alias.trim(), model: model.trim(), producer: producer.trim(), isActive, notes: notes.trim() };
      return item ? api.put(`/equipment/${item.id}`, body) : api.post('/equipment', body);
    },
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['equipment-catalog'] }); onClose(); },
  });
  return (
    <Modal title={item ? t('equipmentCatalog.edit') : t('equipmentCatalog.create')} onClose={onClose}
      footer={<>
        <button type="button" className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.cancel')}</button>
        <button type="button" className="btn" disabled={!valid || m.isPending} onClick={() => m.mutate()}><Save className="icon-sm" />{t('common.save')}</button>
      </>}>
      <div className="grid gap-4">
        <div className="form-grid grid-cols-1 sm:grid-cols-3">
          <Field label={t('equipmentCatalog.code')}><input className="input font-mono" maxLength={64} value={code} onChange={(e) => setCode(e.target.value)} /></Field>
          <Field label={t('equipmentCatalog.name')} className="sm:col-span-2" hint={valid ? undefined : t('equipmentCatalog.nameRequired')}>
            <input className="input" maxLength={255} value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
        </div>
        <div className="form-grid grid-cols-1 sm:grid-cols-3">
          <Field label={t('equipmentCatalog.alias')} hint={t('equipmentCatalog.aliasHint')}><input className="input" maxLength={64} value={alias} onChange={(e) => setAlias(e.target.value)} /></Field>
          <Field label={t('equipmentCatalog.model')}><input className="input" maxLength={255} value={model} onChange={(e) => setModel(e.target.value)} /></Field>
          <Field label={t('equipmentCatalog.producer')}><input className="input" maxLength={255} value={producer} onChange={(e) => setProducer(e.target.value)} /></Field>
        </div>
        <Field label={t('equipmentCatalog.notes')}>
          <textarea className="input input-area" rows={3} maxLength={4000} value={notes} onChange={(e) => setNotes(e.target.value)} />
        </Field>
        <CheckField bare label={t('equipmentCatalog.active')} checked={isActive} onChange={setIsActive} />
        {item?.lisEquipmentId != null && <p className="sub m-0">{t('equipmentCatalog.lisId')}: <span className="font-mono">{item.lisEquipmentId}</span>. {t('equipmentCatalog.syncHint')}</p>}
        <ErrorBox error={m.error} />
      </div>
    </Modal>
  );
}

export default function Equipment() {
  const isAdmin = useIsAdmin();
  const qc = useQueryClient();
  const [sp, setSp] = useSearchParams();
  const search = sp.get('search') ?? '';
  const onlyActive = sp.get('only_active') === '1';
  const [text, setText] = useState(search);
  const setParam = (k: string, v: string) => {
    const p = new URLSearchParams(sp);
    if (v) p.set(k, v); else p.delete(k);
    setSp(p, { replace: true });
  };
  // Поиск уходит в query-параметр с задержкой, чтобы не дёргать API на каждый символ.
  useEffect(() => {
    const h = setTimeout(() => { if (text.trim() !== search) setParam('search', text.trim()); }, 300);
    return () => clearTimeout(h);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [text]);
  const q = useQuery({
    queryKey: ['equipment-catalog', search, onlyActive],
    queryFn: async () => (await api.get<EquipmentItem[]>('/equipment', { params: { ...(search ? { search } : {}), only_active: onlyActive ? 1 : 0 } })).data,
  });
  const [edit, setEdit] = useState<EquipmentItem | null | undefined>(undefined);
  const [syncRes, setSyncRes] = useState<EquipmentSyncResult | null>(null);
  const del = useMutation({
    mutationFn: async (id: number) => api.delete(`/equipment/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['equipment-catalog'] }),
  });
  const sync = useMutation({
    mutationFn: async () => (await api.post<EquipmentSyncResult>('/equipment/sync')).data,
    onSuccess: (r) => { setSyncRes(r); qc.invalidateQueries({ queryKey: ['equipment-catalog'] }); },
  });
  const rows = q.data ?? [];
  const cols: Column<EquipmentItem>[] = [
    { key: 'code', title: t('equipmentCatalog.code'), render: (x) => <span className="font-mono font-semibold">{x.code || '—'}</span>, value: (x) => x.code, width: '140px' },
    { key: 'name', title: t('equipmentCatalog.name'), render: (x) => x.name, value: (x) => x.name, wrap: true },
    { key: 'alias', title: t('equipmentCatalog.alias'), render: (x) => x.alias || <span className="text-muted">—</span>, value: (x) => x.alias },
    { key: 'model', title: t('equipmentCatalog.model'), render: (x) => x.model || <span className="text-muted">—</span>, value: (x) => x.model, wrap: true },
    { key: 'producer', title: t('equipmentCatalog.producer'), render: (x) => x.producer || <span className="text-muted">—</span>, value: (x) => x.producer, wrap: true },
    { key: 'active', title: t('equipmentCatalog.active'), value: (x) => x.isActive, align: 'center',
      render: (x) => x.isActive ? <span className="tag-ok">{t('common.yes')}</span> : <span className="tag-info">{t('common.no')}</span> },
    { key: 'source', title: t('equipmentCatalog.source'), value: (x) => (x.lisEquipmentId != null ? 'lis' : 'local'),
      render: (x) => x.lisEquipmentId != null ? <span className="tag-info" title={`${t('equipmentCatalog.lisId')}: ${x.lisEquipmentId}`}>{t('equipmentCatalog.sourceLis')}</span> : <span className="text-muted">{t('equipmentCatalog.sourceLocal')}</span> },
  ];
  if (isAdmin) cols.push({
    key: 'actions', hideable: false, sortable: false, title: '', align: 'right', render: (x) => (
      <span className="flex gap-2 justify-end">
        <button type="button" className="btn-secondary btn-sm" title={t('common.edit')} aria-label={t('common.edit')} onClick={(e) => { e.stopPropagation(); setEdit(x); }}><Pencil className="icon-sm" /></button>
        <button type="button" className="btn-danger btn-sm" title={t('common.delete')} aria-label={t('common.delete')}
          onClick={(e) => { e.stopPropagation(); if (confirm(t('equipmentCatalog.confirmDelete', { name: x.name }))) del.mutate(x.id); }}><Trash2 className="icon-sm" /></button>
      </span>
    ),
  });
  return (
    <>
      <PageHeader title={t('equipmentCatalog.header')} sub={t('equipmentCatalog.sub')}
        actions={isAdmin ? <>
          <button type="button" className="btn-secondary" disabled={sync.isPending} onClick={() => { setSyncRes(null); sync.mutate(); }}>
            <RefreshCw className={`icon-sm ${sync.isPending ? 'animate-spin' : ''}`} />{t('equipmentCatalog.sync')}
          </button>
          <button type="button" className="btn" onClick={() => setEdit(null)}><Plus className="icon-sm" />{t('equipmentCatalog.new')}</button>
        </> : undefined} />
      <div className="filter-row mb-3">
        <Field label={t('common.search')} className="w-full sm:w-[320px]">
          <div className="relative">
            <Search className="icon-sm absolute left-2 top-1/2 -translate-y-1/2 text-muted pointer-events-none" />
            <input className="input pl-8" value={text} placeholder={t('equipmentCatalog.search')} onChange={(e) => setText(e.target.value)} />
          </div>
        </Field>
        <div className="flex gap-1 self-end" role="radiogroup" aria-label={t('equipmentCatalog.onlyActive')}>
          <button type="button" role="radio" aria-checked={!onlyActive} className={!onlyActive ? 'btn btn-sm' : 'btn-secondary btn-sm'} onClick={() => setParam('only_active', '')}>{t('equipmentCatalog.all')}</button>
          <button type="button" role="radio" aria-checked={onlyActive} className={onlyActive ? 'btn btn-sm' : 'btn-secondary btn-sm'} onClick={() => setParam('only_active', '1')}>{t('equipmentCatalog.onlyActive')}</button>
        </div>
        <span className="self-end text-muted text-[0.9286rem] pb-1">{t('equipmentCatalog.total', { n: rows.length })}</span>
      </div>
      {syncRes && <div className="card p-3 mb-3 text-[0.9286rem]">{t('equipmentCatalog.syncDone', { inserted: syncRes.inserted, updated: syncRes.updated, skipped: syncRes.skipped })}</div>}
      <ErrorBox error={q.error || del.error || sync.error} />
      <DataTable tableId="equipment.catalog" columns={cols} rows={rows} rowKey={(x) => x.id} loading={q.isLoading} empty={t('equipmentCatalog.empty')}
        onRowClick={isAdmin ? (x) => setEdit(x) : undefined} />
      {edit !== undefined && <EquipmentModal item={edit} onClose={() => setEdit(undefined)} />}
    </>
  );
}
