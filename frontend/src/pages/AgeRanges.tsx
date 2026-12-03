import { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '../lib/api';
import type { AgeRange } from '../lib/types';
import { t } from '../i18n';
import { useAgeRanges, useIsAdmin } from '../lib/hooks';
import DataTable, { Column } from '../components/DataTable';
import Modal from '../components/Modal';
import { CheckField, ErrorBox, Field, PageHeader } from '../components/ui';
import { Pencil, Plus, Save, Trash2, X } from 'lucide-react';

function AgeRangeModal({ item, nextOrder, onClose }: { item: AgeRange | null; nextOrder: number; onClose: () => void }) {
  const qc = useQueryClient();
  const [code, setCode] = useState(item?.code ?? '');
  const [name, setName] = useState(item?.name ?? '');
  const [ageFrom, setAgeFrom] = useState(String(item?.ageFrom ?? 0));
  const [ageTo, setAgeTo] = useState(String(item?.ageTo ?? 120));
  const [sortOrder, setSortOrder] = useState(String(item?.sortOrder ?? nextOrder));
  const [isActive, setIsActive] = useState(item?.isActive ?? true);
  const from = Number(ageFrom), to = Number(ageTo);
  const valid = code.trim() !== '' && name.trim() !== '' && Number.isInteger(from) && Number.isInteger(to) && from >= 0 && to >= from && to <= 150;
  const m = useMutation({
    mutationFn: async () => {
      const body = { code: code.trim(), name: name.trim(), ageFrom: from, ageTo: to, sortOrder: Number(sortOrder) || 0, isActive };
      return item ? api.put(`/age-ranges/${item.id}`, body) : api.post('/age-ranges', body);
    },
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['age-ranges'] }); onClose(); },
  });
  const autoName = () => { if (!name.trim()) setName(t('ageRanges.autoName', { from: ageFrom, to: ageTo })); };
  return (
    <Modal title={item ? t('ageRanges.edit') : t('ageRanges.new')} onClose={onClose}
      footer={<>
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.cancel')}</button>
        <button className="btn" disabled={!valid || m.isPending} onClick={() => m.mutate()}><Save className="icon-sm" />{t('common.save')}</button>
      </>}>
      <div className="grid gap-4">
        <div className="form-grid grid-cols-3">
          <Field label={t('ageRanges.code')} hint={t('ageRanges.codeHint')}><input className="input font-mono" value={code} onChange={(e) => setCode(e.target.value)} /></Field>
          <Field label={t('ageRanges.name')} className="col-span-2"><input className="input" value={name} onChange={(e) => setName(e.target.value)} /></Field>
        </div>
        <div className="form-grid grid-cols-3">
          <Field label={t('ageRanges.ageFrom')}><input className="input" type="number" min={0} max={150} value={ageFrom} onChange={(e) => setAgeFrom(e.target.value)} onBlur={autoName} /></Field>
          <Field label={t('ageRanges.ageTo')}><input className="input" type="number" min={0} max={150} value={ageTo} onChange={(e) => setAgeTo(e.target.value)} onBlur={autoName} /></Field>
          <Field label={t('ageRanges.sortOrder')}><input className="input" type="number" value={sortOrder} onChange={(e) => setSortOrder(e.target.value)} /></Field>
        </div>
        <p className="sub m-0">{t('ageRanges.inclusiveHint')}</p>
        <CheckField bare label={t('common.active')} checked={isActive} onChange={setIsActive} />
        <ErrorBox error={m.error} />
      </div>
    </Modal>
  );
}

export default function AgeRanges() {
  const isAdmin = useIsAdmin();
  const qc = useQueryClient();
  const q = useAgeRanges();
  const [edit, setEdit] = useState<AgeRange | null | undefined>(undefined);
  const del = useMutation({
    mutationFn: async (id: number) => api.delete(`/age-ranges/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['age-ranges'] }),
  });
  const rows = [...(q.data ?? [])].sort((a, b) => a.sortOrder - b.sortOrder || a.ageFrom - b.ageFrom);
  const nextOrder = rows.length ? Math.max(...rows.map((r) => r.sortOrder)) + 10 : 10;
  const cols: Column<AgeRange>[] = [
    { key: 'code', title: t('ageRanges.code'), render: (x) => <span className="font-mono font-semibold">{x.code}</span>, width: '140px' },
    { key: 'name', title: t('ageRanges.name'), render: (x) => x.name },
    { key: 'range', value: (x) => x.ageFrom, title: t('ageRanges.range'), render: (x) => t('ageRanges.rangeValue', { from: x.ageFrom, to: x.ageTo }) },
    { key: 'order', value: (x) => x.sortOrder, title: t('ageRanges.sortOrder'), render: (x) => x.sortOrder, align: 'right' },
    { key: 'active', value: (x) => x.isActive, title: t('common.active'), render: (x) => x.isActive ? <span className="tag-ok">{t('common.yes')}</span> : <span className="tag-info">{t('common.no')}</span>, align: 'center' },
  ];
  if (isAdmin) cols.push({
    key: 'actions', hideable: false, sortable: false, title: '', align: 'right', render: (x) => (
      <span className="flex gap-2 justify-end">
        <button className="btn-secondary btn-sm" onClick={(e) => { e.stopPropagation(); setEdit(x); }}><Pencil className="icon-sm" />{t('common.edit')}</button>
        <button className="btn-danger btn-sm" onClick={(e) => { e.stopPropagation(); if (confirm(t('ageRanges.confirmDelete'))) del.mutate(x.id); }}><Trash2 className="icon-sm" />{t('common.delete')}</button>
      </span>
    ),
  });
  return (
    <>
      <PageHeader title={t('ageRanges.header')} sub={t('ageRanges.sub')}
        actions={isAdmin ? <button className="btn" onClick={() => setEdit(null)}><Plus className="icon-sm" />{t('ageRanges.new')}</button> : undefined} />
      <ErrorBox error={q.error || del.error} />
      <DataTable tableId="ageRanges.list" columns={cols} rows={rows} rowKey={(x) => x.id} loading={q.isLoading} empty={t('ageRanges.empty')} onRowClick={isAdmin ? (x) => setEdit(x) : undefined} />
      {edit !== undefined && <AgeRangeModal item={edit} nextOrder={nextOrder} onClose={() => setEdit(undefined)} />}
    </>
  );
}
