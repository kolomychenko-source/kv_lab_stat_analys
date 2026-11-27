import { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '../lib/api';
import type { AgeRange } from '../lib/types';
import { t } from '../i18n';
import { useAgeRanges, useIsAdmin } from '../lib/hooks';
import DataTable, { Column } from '../components/DataTable';
import Modal from '../components/Modal';
import { ErrorBox, Field, PageHeader } from '../components/ui';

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
        <button className="btn-secondary" onClick={onClose}>{t('common.cancel')}</button>
        <button className="btn" disabled={!valid || m.isPending} onClick={() => m.mutate()}>{t('common.save')}</button>
      </>}>
      <div className="grid gap-4">
        <div className="grid grid-cols-3 gap-3">
          <Field label={t('ageRanges.code')} hint={t('ageRanges.codeHint')}><input className="input font-mono" value={code} onChange={(e) => setCode(e.target.value)} /></Field>
          <div className="col-span-2"><Field label={t('ageRanges.name')}><input className="input" value={name} onChange={(e) => setName(e.target.value)} /></Field></div>
        </div>
        <div className="grid grid-cols-3 gap-3">
          <Field label={t('ageRanges.ageFrom')}><input className="input" type="number" min={0} max={150} value={ageFrom} onChange={(e) => setAgeFrom(e.target.value)} onBlur={autoName} /></Field>
          <Field label={t('ageRanges.ageTo')}><input className="input" type="number" min={0} max={150} value={ageTo} onChange={(e) => setAgeTo(e.target.value)} onBlur={autoName} /></Field>
          <Field label={t('ageRanges.sortOrder')}><input className="input" type="number" value={sortOrder} onChange={(e) => setSortOrder(e.target.value)} /></Field>
        </div>
        <p className="sub m-0">{t('ageRanges.inclusiveHint')}</p>
        <label className="flex items-center gap-2 text-[14px]"><input type="checkbox" checked={isActive} onChange={(e) => setIsActive(e.target.checked)} /> {t('common.active')}</label>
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
    { key: 'range', title: t('ageRanges.range'), render: (x) => t('ageRanges.rangeValue', { from: x.ageFrom, to: x.ageTo }) },
    { key: 'order', title: t('ageRanges.sortOrder'), render: (x) => x.sortOrder, align: 'right' },
    { key: 'active', title: t('common.active'), render: (x) => x.isActive ? <span className="tag-ok">{t('common.yes')}</span> : <span className="tag-info">{t('common.no')}</span>, align: 'center' },
  ];
  if (isAdmin) cols.push({
    key: 'actions', title: '', align: 'right', render: (x) => (
      <span className="flex gap-2 justify-end">
        <button className="btn-secondary btn-sm" onClick={(e) => { e.stopPropagation(); setEdit(x); }}>{t('common.edit')}</button>
        <button className="btn-danger btn-sm" onClick={(e) => { e.stopPropagation(); if (confirm(t('ageRanges.confirmDelete'))) del.mutate(x.id); }}>{t('common.delete')}</button>
      </span>
    ),
  });
  return (
    <>
      <PageHeader title={t('ageRanges.header')} sub={t('ageRanges.sub')}
        actions={isAdmin ? <button className="btn" onClick={() => setEdit(null)}>{t('ageRanges.new')}</button> : undefined} />
      <ErrorBox error={q.error || del.error} />
      <DataTable columns={cols} rows={rows} rowKey={(x) => x.id} loading={q.isLoading} empty={t('ageRanges.empty')} onRowClick={isAdmin ? (x) => setEdit(x) : undefined} />
      {edit !== undefined && <AgeRangeModal item={edit} nextOrder={nextOrder} onClose={() => setEdit(undefined)} />}
    </>
  );
}
