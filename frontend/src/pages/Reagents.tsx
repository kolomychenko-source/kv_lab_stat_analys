import { type ReactNode, useEffect, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { ImagePlus, Plus, Save, Search, Settings2, Trash2, X } from 'lucide-react';
import { api } from '../lib/api';
import { t } from '../i18n';
import { fmtDate, fmtDateTime, isoDate } from '../lib/format';
import { useIsAdmin, useTests } from '../lib/hooks';
import { useAuth } from '../lib/store';
import type { ReagentAnalysis, ReagentCreateResult, ReagentLot, ReagentPhoto, StockCheck, UdfField, UdfType } from '../lib/types';
import { ActionField, CheckField, ErrorBox, Field, HelpBlock, PageHeader } from '../components/ui';
import DataTable, { type Column } from '../components/DataTable';
import Modal from '../components/Modal';
import { SearchableTestSelect } from '../components/Pickers';
import { useLisEquipment } from '../components/EquipmentPicker';

const daysAgo = (n: number) => isoDate(new Date(Date.now() - n * 86400000));
/** Текущее локальное время для input[type=datetime-local]. */
const nowLocal = () => {
  const d = new Date();
  d.setMinutes(d.getMinutes() - d.getTimezoneOffset());
  return d.toISOString().slice(0, 16);
};
const useUdfFields = (all = false) =>
  useQuery({ queryKey: ['reagent-udf', all], queryFn: async () => (await api.get<UdfField[]>('/reagents/udf-fields', { params: all ? { all: 1 } : {} })).data ?? [] });

const warnTone = (w: string) => (['prev_lot_in_stock', 'expired', 'stock_check_error'].includes(w) ? 'tag-high' : w === 'first_registration' ? 'tag-info' : 'tag-low');

function Warnings({ list }: { list: string[] }) {
  if (!list.length) return <span className="tag-ok">{t('reagents.warn_none')}</span>;
  return <div className="flex flex-wrap gap-2">{list.map((w) => <span key={w} className={warnTone(w)}>{t(`reagents.warn_${w}`)}</span>)}</div>;
}

function StockInfo({ s }: { s: StockCheck | null | undefined }) {
  if (!s) return null;
  if (s.status === 'error') return <span className="text-danger">{t('reagents.stockError', { error: s.error ?? '' })}</span>;
  return s.available
    ? <span className="text-danger">{t('reagents.stockAvailable', { lot: s.lot ?? '', n: s.quantity })}</span>
    : <span className="text-success">{t('reagents.stockNone', { lot: s.lot ?? '' })}</span>;
}

/** Изображение, загружаемое с авторизацией (Bearer) через blob URL. */
function AuthImage({ id, className, alt }: { id: number; className?: string; alt: string }) {
  const [src, setSrc] = useState('');
  useEffect(() => {
    let url = '';
    let off = false;
    api.get(`/reagents/photos/${id}`, { responseType: 'blob' }).then((r) => {
      if (off) return;
      url = URL.createObjectURL(r.data as Blob);
      setSrc(url);
    }).catch(() => undefined);
    return () => { off = true; if (url) URL.revokeObjectURL(url); };
  }, [id]);
  return src ? <img src={src} alt={alt} className={className} /> : <div className={`${className} bg-subtle animate-pulse`} />;
}

function Photos({ lot, canEdit, onChanged }: { lot: ReagentLot; canEdit: boolean; onChanged: () => void }) {
  const [full, setFull] = useState<ReagentPhoto | null>(null);
  const [err, setErr] = useState<unknown>(null);
  const [busy, setBusy] = useState(false);
  const upload = async (files: FileList | null) => {
    if (!files?.length) return;
    setErr(null); setBusy(true);
    try {
      for (const f of Array.from(files)) {
        const fd = new FormData();
        fd.append('file', f);
        await api.post(`/reagents/${lot.id}/photos`, fd);
      }
      onChanged();
    } catch (e) { setErr(e); } finally { setBusy(false); }
  };
  const del = async (p: ReagentPhoto) => {
    if (!confirm(t('reagents.confirmDeletePhoto'))) return;
    try { await api.delete(`/reagents/photos/${p.id}`); onChanged(); } catch (e) { setErr(e); }
  };
  const photos = lot.photos ?? [];
  return (
    <div className="grid gap-2">
      <div className="flex flex-wrap gap-2">
        {photos.map((p) => (
          <div key={p.id} className="relative">
            <button type="button" title={t('reagents.photoOpen')} onClick={() => setFull(p)}>
              <AuthImage id={p.id} alt={p.fileName} className="w-24 h-24 object-cover rounded-md border border-line" />
            </button>
            {canEdit && (
              <button type="button" className="absolute top-1 right-1 rounded bg-[var(--color-surface)] p-0.5 text-danger" title={t('reagents.deletePhoto')}
                aria-label={t('reagents.deletePhoto')} onClick={() => del(p)}><Trash2 className="icon-sm" /></button>
            )}
          </div>
        ))}
        {photos.length === 0 && <span className="text-muted">{t('reagents.noPhotos')}</span>}
      </div>
      {canEdit && (
        <label className={`btn-secondary btn-sm w-fit cursor-pointer ${busy ? 'opacity-60 pointer-events-none' : ''}`}>
          <ImagePlus className="icon-sm" />{busy ? t('common.loading') : t('reagents.addPhoto')}
          <input type="file" className="hidden" accept="image/jpeg,image/png,image/webp" capture="environment" multiple
            onChange={(e) => { upload(e.target.files); e.target.value = ''; }} />
        </label>
      )}
      <ErrorBox error={err} />
      {full && (
        <Modal title={full.fileName || t('reagents.photo')} onClose={() => setFull(null)} width="max-w-5xl">
          <AuthImage id={full.id} alt={full.fileName} className="max-w-full max-h-[70vh] mx-auto object-contain" />
        </Modal>
      )}
    </div>
  );
}

const udfText = (f: UdfField | undefined, v: unknown) => {
  if (v == null || v === '') return '—';
  if (f?.fieldType === 'bool') return v ? t('common.yes') : t('common.no');
  if (f?.fieldType === 'date') return fmtDate(String(v));
  return String(v);
};

function LotDetail({ id, onClose, onChanged }: { id: number; onClose: () => void; onChanged: () => void }) {
  const isAdmin = useIsAdmin();
  const uid = useAuth((s) => s.user?.id);
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ['reagent', id], queryFn: async () => (await api.get<ReagentLot>(`/reagents/${id}`)).data });
  const fields = useUdfFields(isAdmin);
  const del = useMutation({ mutationFn: async () => { await api.delete(`/reagents/${id}`); }, onSuccess: () => { onChanged(); onClose(); } });
  const l = q.data;
  const canEdit = !!l && (isAdmin || l.createdBy === uid);
  const row = (label: string, v: ReactNode) => <div className="grid grid-cols-[180px_1fr] gap-2"><span className="text-muted">{label}</span><span className="min-w-0 break-words">{v || '—'}</span></div>;
  return (
    <Modal title={l ? t('reagents.detailTitle', { lot: l.lotNo }) : t('common.loading')} onClose={onClose} width="max-w-3xl"
      footer={<>
        {canEdit && <button className="btn-danger mr-auto" disabled={del.isPending} onClick={() => { if (confirm(t('reagents.confirmDelete'))) del.mutate(); }}><Trash2 className="icon-sm" />{t('reagents.delete')}</button>}
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.close')}</button>
      </>}>
      <ErrorBox error={q.error || del.error} />
      {l && (
        <div className="grid gap-2 text-[0.9286rem]">
          {row(t('reagents.equipment'), l.equipmentName || l.equipmentId)}
          {row(t('reagents.test'), l.testCode || t('reagents.allTests'))}
          {row(t('reagents.reagentName'), l.reagentName)}
          {row(t('reagents.article'), l.manufacturerArticle)}
          {row(t('reagents.lot'), <span className="font-mono">{l.lotNo}</span>)}
          {row(t('reagents.prevLot'), l.prevLotNo ? <span className="font-mono">{l.prevLotNo}{l.lotChanged ? ` → ${l.lotNo}` : ''}</span> : '')}
          {row(t('reagents.lotChanged'), l.lotChanged ? <span className="tag-low">{t('common.yes')}</span> : t('common.no'))}
          {row(t('reagents.packageNo'), l.packageNo)}
          {row(t('reagents.expiry'), l.expiryDate ? fmtDate(l.expiryDate) : '')}
          {row(t('reagents.openedAt'), fmtDateTime(l.openedAt))}
          {(fields.data ?? []).filter((f) => l.udf && f.code in l.udf).map((f) => <div key={f.code}>{row(f.label, udfText(f, l.udf?.[f.code]))}</div>)}
          {row(t('reagents.notes'), l.notes)}
          {l.stockCheck && row(t('reagents.stockCheck'), <StockInfo s={l.stockCheck} />)}
          {row(t('reagents.source'), t(`reagents.source_${l.source}`))}
          {row(t('reagents.createdBy'), `${l.createdByName ?? '—'} · ${fmtDateTime(l.createdAt)}`)}
          <div className="field-label mt-2">{t('reagents.photos')}</div>
          <Photos lot={l} canEdit={canEdit} onChanged={() => { qc.invalidateQueries({ queryKey: ['reagent', id] }); onChanged(); }} />
        </div>
      )}
    </Modal>
  );
}

function UdfInput({ f, value, onChange }: { f: UdfField; value: unknown; onChange: (v: unknown) => void }) {
  switch (f.fieldType as UdfType) {
    case 'bool': return <CheckField bare label={f.label} checked={!!value} onChange={onChange} />;
    case 'number': return <input className="input" type="number" step="any" value={value == null ? '' : String(value)} onChange={(e) => onChange(e.target.value === '' ? null : Number(e.target.value))} />;
    case 'date': return <input className="input" type="date" value={String(value ?? '')} onChange={(e) => onChange(e.target.value || null)} />;
    case 'select': return (
      <select className="input" value={String(value ?? '')} onChange={(e) => onChange(e.target.value || null)}>
        <option value="">—</option>
        {f.options.map((o) => <option key={o} value={o}>{o}</option>)}
      </select>
    );
    default: return <input className="input" value={String(value ?? '')} maxLength={500} onChange={(e) => onChange(e.target.value)} />;
  }
}

function RegisterModal({ onClose, onSaved }: { onClose: () => void; onSaved: () => void }) {
  const equipment = useLisEquipment(true);
  const tests = useTests(true);
  const fields = useUdfFields();
  const [eqId, setEqId] = useState('');
  const [testCode, setTestCode] = useState('');
  const [name, setName] = useState('');
  const [article, setArticle] = useState('');
  const [lot, setLot] = useState('');
  const [pkg, setPkg] = useState('');
  const [expiry, setExpiry] = useState('');
  const [opened, setOpened] = useState(nowLocal());
  const [notes, setNotes] = useState('');
  const [udf, setUdf] = useState<Record<string, unknown>>({});
  const [check, setCheck] = useState<ReagentAnalysis | null>(null);
  const [created, setCreated] = useState<ReagentCreateResult | null>(null);
  const qc = useQueryClient();
  const eq = equipment.data?.find((e) => String(e.id) === eqId);
  const valid = !!eqId && !!lot.trim() && (!!name.trim() || !!article.trim());
  const missingUdf = (fields.data ?? []).filter((f) => f.required && (f.fieldType === 'bool' ? udf[f.code] !== true : udf[f.code] == null || udf[f.code] === ''));
  const body = () => ({
    equipmentId: Number(eqId), equipmentName: eq?.name ?? '', testCode, reagentName: name.trim(), manufacturerArticle: article.trim(),
    lotNo: lot.trim(), packageNo: pkg.trim(), expiryDate: expiry, openedAt: opened ? new Date(opened).toISOString() : null,
    notes: notes.trim(), udf, source: 'web',
  });
  // Любое изменение ключевых полей сбрасывает результат предварительной проверки
  useEffect(() => { setCheck(null); }, [eqId, testCode, name, article, lot, expiry]);
  const doCheck = useMutation({
    mutationFn: async () => (await api.get<ReagentAnalysis>('/reagents/check', { params: {
      equipment_id: eqId, test_code: testCode, reagent_name: name.trim(), article: article.trim(), lot: lot.trim(), expiry_date: expiry,
    } })).data,
    onSuccess: setCheck,
  });
  const save = useMutation({
    mutationFn: async () => (await api.post<ReagentCreateResult>('/reagents', body())).data,
    onSuccess: (r) => { setCreated(r); onSaved(); },
  });
  const testOpts = useMemo(() => (tests.data ?? []).map((x) => ({ code: x.code, name: x.name, unit: x.unit })), [tests.data]);

  if (created) {
    return (
      <Modal title={t('reagents.savedTitle', { lot: created.lot.lotNo })} onClose={onClose} width="max-w-3xl"
        footer={<button className="btn" onClick={onClose}>{t('common.close')}</button>}>
        <div className="grid gap-3 text-[0.9286rem]">
          <Warnings list={created.warnings} />
          {created.lot.lotChanged && created.previous && <div>{t('reagents.lotChangedText', { prev: created.previous.lotNo, lot: created.lot.lotNo })}</div>}
          {created.stockCheck && <StockInfo s={created.stockCheck} />}
          {created.lot.lotChanged && <div className="tag-low w-fit">{t('reagents.needQcReminder')}</div>}
          <div className="field-label">{t('reagents.photos')}</div>
          <Photos lot={created.lot} canEdit onChanged={async () => {
            const l = (await api.get<ReagentLot>(`/reagents/${created.lot.id}`)).data;
            setCreated({ ...created, lot: l });
            qc.invalidateQueries({ queryKey: ['reagents'] });
          }} />
        </div>
      </Modal>
    );
  }
  return (
    <Modal title={t('reagents.register')} onClose={onClose} width="max-w-4xl"
      footer={<>
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.cancel')}</button>
        <button className="btn-secondary" disabled={!valid || doCheck.isPending} onClick={() => doCheck.mutate()}><Search className="icon-sm" />{t('reagents.check')}</button>
        <button className="btn" disabled={!valid || missingUdf.length > 0 || save.isPending} onClick={() => save.mutate()}><Save className="icon-sm" />{t('reagents.save')}</button>
      </>}>
      <div className="grid gap-4">
        <div className="form-grid grid-cols-1 md:grid-cols-2">
          <Field label={`${t('reagents.equipment')} *`}>
            <select className="input" value={eqId} onChange={(e) => setEqId(e.target.value)}>
              <option value="">{t('reagents.pickEquipment')}</option>
              {(equipment.data ?? []).map((e) => <option key={e.id} value={e.id}>{e.name}{e.code ? ` (${e.code})` : ''}</option>)}
            </select>
          </Field>
          <Field label={t('reagents.test')} hint={testCode ? undefined : t('reagents.testHint')}>
            <SearchableTestSelect tests={testOpts} value={testCode} onChange={setTestCode} allLabel={t('reagents.allTests')} />
          </Field>
          <Field label={t('reagents.reagentName')} hint={t('reagents.nameHint')}>
            <input className="input" value={name} maxLength={200} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field label={t('reagents.article')}>
            <input className="input font-mono" value={article} maxLength={100} onChange={(e) => setArticle(e.target.value)} />
          </Field>
          <Field label={`${t('reagents.lot')} *`}>
            <input className="input font-mono" value={lot} maxLength={100} onChange={(e) => setLot(e.target.value)} />
          </Field>
          <Field label={t('reagents.packageNo')}>
            <input className="input font-mono" value={pkg} maxLength={100} onChange={(e) => setPkg(e.target.value)} />
          </Field>
          <Field label={t('reagents.expiry')}>
            <input className="input" type="date" value={expiry} onChange={(e) => setExpiry(e.target.value)} />
          </Field>
          <Field label={t('reagents.openedAt')}>
            <input className="input" type="datetime-local" value={opened} max={nowLocal()} onChange={(e) => setOpened(e.target.value)} />
          </Field>
          {(fields.data ?? []).map((f) => (
            <Field key={f.code} label={`${f.label}${f.required ? ' *' : ''}`}>
              <UdfInput f={f} value={udf[f.code]} onChange={(v) => setUdf({ ...udf, [f.code]: v })} />
            </Field>
          ))}
        </div>
        <Field label={t('reagents.notes')}>
          <textarea className="input input-area" rows={2} maxLength={2000} value={notes} onChange={(e) => setNotes(e.target.value)} />
        </Field>
        {missingUdf.length > 0 && <span className="field-hint text-warning">{t('reagents.udfMissing', { fields: missingUdf.map((f) => f.label).join(', ') })}</span>}
        {check && (
          <div className="card p-3 grid gap-2 text-[0.9286rem]">
            <b>{t('reagents.checkTitle')}</b>
            <Warnings list={check.warnings} />
            {check.previous && <div>{t('reagents.prevRegistration', { lot: check.previous.lotNo, at: fmtDateTime(check.previous.openedAt) })}</div>}
            <StockInfo s={check.stockCheck} />
          </div>
        )}
        <ErrorBox error={doCheck.error || save.error || equipment.error} />
      </div>
    </Modal>
  );
}

const TYPES: UdfType[] = ['text', 'number', 'date', 'bool', 'select'];

/** Управление дополнительными полями (UDF) реагентов — только администратор. */
function UdfModal({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient();
  const list = useUdfFields(true);
  const empty: UdfField = { id: 0, code: '', label: '', fieldType: 'text', options: [], required: false, sortOrder: 0, active: true };
  const [f, setF] = useState<UdfField>(empty);
  const [opts, setOpts] = useState('');
  const refresh = () => qc.invalidateQueries({ queryKey: ['reagent-udf'] });
  const save = useMutation({
    mutationFn: async () => {
      const body = { ...f, options: f.fieldType === 'select' ? opts.split('\n').map((x) => x.trim()).filter(Boolean) : [] };
      return f.id ? (await api.put(`/reagents/udf-fields/${f.id}`, body)).data : (await api.post('/reagents/udf-fields', body)).data;
    },
    onSuccess: () => { setF(empty); setOpts(''); refresh(); },
  });
  const del = useMutation({ mutationFn: async (id: number) => { await api.delete(`/reagents/udf-fields/${id}`); }, onSuccess: refresh });
  const edit = (x: UdfField) => { setF(x); setOpts((x.options ?? []).join('\n')); };
  const cols: Column<UdfField>[] = [
    { key: 'sortOrder', title: '№', render: (x) => x.sortOrder, align: 'right', filterType: 'none' },
    { key: 'code', title: t('reagents.udfCode'), render: (x) => <span className="font-mono">{x.code}</span>, filterType: 'none' },
    { key: 'label', title: t('reagents.udfLabel'), render: (x) => x.label, filterType: 'none', wrap: true },
    { key: 'type', title: t('reagents.udfType'), render: (x) => t(`reagents.udfType_${x.fieldType}`), value: (x) => x.fieldType, filterType: 'none' },
    { key: 'required', title: t('reagents.udfRequired'), render: (x) => (x.required ? t('common.yes') : '—'), filterType: 'none' },
    { key: 'active', title: t('reagents.udfActive'), render: (x) => (x.active ? t('common.yes') : <span className="text-muted">{t('common.no')}</span>), filterType: 'none' },
    { key: 'act', title: '', sortable: false, hideable: false, render: (x) => (
      <button type="button" className="btn-danger btn-sm px-2" title={t('reagents.udfDelete')} aria-label={t('reagents.udfDelete')}
        onClick={(e) => { e.stopPropagation(); if (confirm(t('reagents.udfConfirmDelete'))) del.mutate(x.id); }}><Trash2 className="icon-sm" /></button>
    ) },
  ];
  return (
    <Modal title={t('reagents.udfTitle')} onClose={onClose} width="max-w-4xl" footer={<button className="btn-secondary" onClick={onClose}>{t('common.close')}</button>}>
      <div className="grid gap-4">
        <span className="field-hint">{t('reagents.udfHint')}</span>
        <DataTable tableId="reagents.udf" columns={cols} rows={list.data ?? []} rowKey={(x) => x.id} loading={list.isLoading}
          empty={t('reagents.udfEmpty')} fill={false} maxHeight={260} onRowClick={edit} />
        <div className="card p-3 grid gap-3">
          <b>{f.id ? t('reagents.udfEdit', { code: f.code }) : t('reagents.udfNew')}</b>
          <div className="form-grid grid-cols-1 md:grid-cols-4">
            <Field label={t('reagents.udfCode')} hint={t('reagents.udfCodeHint')}>
              <input className="input font-mono" value={f.code} maxLength={50} disabled={!!f.id} onChange={(e) => setF({ ...f, code: e.target.value })} />
            </Field>
            <Field label={t('reagents.udfLabel')} className="md:col-span-2">
              <input className="input" value={f.label} maxLength={200} onChange={(e) => setF({ ...f, label: e.target.value })} />
            </Field>
            <Field label={t('reagents.udfType')}>
              <select className="input" value={f.fieldType} onChange={(e) => setF({ ...f, fieldType: e.target.value as UdfType })}>
                {TYPES.map((x) => <option key={x} value={x}>{t(`reagents.udfType_${x}`)}</option>)}
              </select>
            </Field>
            <Field label={t('reagents.udfSort')}>
              <input className="input" type="number" value={f.sortOrder} onChange={(e) => setF({ ...f, sortOrder: Number(e.target.value) || 0 })} />
            </Field>
            <CheckField label={t('reagents.udfRequired')} checked={f.required} onChange={(v) => setF({ ...f, required: v })} />
            <CheckField label={t('reagents.udfActive')} checked={f.active} onChange={(v) => setF({ ...f, active: v })} />
            <ActionField>
              {f.id ? <button className="btn-secondary" onClick={() => { setF(empty); setOpts(''); }}>{t('common.cancel')}</button> : null}
              <button className="btn" disabled={!f.code.trim() || !f.label.trim() || save.isPending} onClick={() => save.mutate()}><Save className="icon-sm" />{t('common.save')}</button>
            </ActionField>
          </div>
          {f.fieldType === 'select' && (
            <Field label={t('reagents.udfOptions')} hint={t('reagents.udfOptionsHint')}>
              <textarea className="input input-area" rows={4} value={opts} onChange={(e) => setOpts(e.target.value)} />
            </Field>
          )}
          <ErrorBox error={save.error || del.error || list.error} />
        </div>
      </div>
    </Modal>
  );
}

export default function Reagents() {
  const isAdmin = useIsAdmin();
  const qc = useQueryClient();
  const equipment = useLisEquipment(false);
  const tests = useTests();
  const [eqId, setEqId] = useState('');
  const [testCode, setTestCode] = useState('');
  const [lot, setLot] = useState('');
  const [from, setFrom] = useState(daysAgo(90));
  const [to, setTo] = useState(isoDate(new Date()));
  const [modal, setModal] = useState<'register' | 'udf' | null>(null);
  const [detail, setDetail] = useState<number | null>(null);
  const params = { equipment_id: eqId || undefined, test_code: testCode || undefined, lot: lot.trim() || undefined, from, to, limit: 1000 };
  const list = useQuery({ queryKey: ['reagents', params], queryFn: async () => (await api.get<ReagentLot[]>('/reagents', { params })).data ?? [] });
  const refresh = () => { qc.invalidateQueries({ queryKey: ['reagents'] }); qc.invalidateQueries({ queryKey: ['dashboard'] }); };
  const testOpts = useMemo(() => (tests.data ?? []).map((x) => ({ code: x.code, name: x.name, unit: x.unit })), [tests.data]);
  const cols: Column<ReagentLot>[] = [
    { key: 'openedAt', title: t('reagents.openedAt'), render: (l) => fmtDateTime(l.openedAt), value: (l) => l.openedAt, filterType: 'none' },
    { key: 'eq', title: t('reagents.equipment'), render: (l) => l.equipmentName || l.equipmentId, value: (l) => l.equipmentName, filterType: 'values' },
    { key: 'test', title: t('reagents.test'), render: (l) => l.testCode || <span className="text-muted">{t('reagents.allTests')}</span>, value: (l) => l.testCode ?? '', filterType: 'values' },
    { key: 'name', title: t('reagents.reagentName'), render: (l) => l.reagentName, value: (l) => l.reagentName, filterType: 'text', wrap: true },
    { key: 'article', title: t('reagents.article'), render: (l) => <span className="font-mono">{l.manufacturerArticle}</span>, value: (l) => l.manufacturerArticle, filterType: 'text' },
    { key: 'lot', title: t('reagents.lot'), render: (l) => <span className="font-mono">{l.lotNo}</span>, value: (l) => l.lotNo, filterType: 'text' },
    { key: 'changed', title: t('reagents.lotChanged'), render: (l) => l.lotChanged ? <span className="tag-low" title={l.prevLotNo ?? ''}>{t('reagents.changedFrom', { lot: l.prevLotNo ?? '' })}</span> : '—', value: (l) => (l.lotChanged ? t('common.yes') : t('common.no')), filterType: 'values' },
    { key: 'stock', title: t('reagents.stockCheck'), render: (l) => l.stockCheck ? (l.stockCheck.status === 'error' ? <span className="tag-muted">{t('reagents.stockErrShort')}</span> : l.stockCheck.available ? <span className="tag-high">{t('reagents.stockInStockShort')}</span> : <span className="tag-ok">{t('reagents.stockNoneShort')}</span>) : '—', value: (l) => l.stockCheck?.status ?? '', filterType: 'none' },
    { key: 'pkg', title: t('reagents.packageNo'), render: (l) => l.packageNo || '—', filterType: 'text' },
    { key: 'expiry', title: t('reagents.expiry'), render: (l) => fmtDate(l.expiryDate), value: (l) => l.expiryDate, filterType: 'date' },
    { key: 'photos', title: t('reagents.photos'), render: (l) => l.photos?.length || '—', value: (l) => l.photos?.length ?? 0, align: 'right', filterType: 'none' },
    { key: 'source', title: t('reagents.source'), render: (l) => t(`reagents.source_${l.source}`), value: (l) => l.source, filterType: 'values' },
    { key: 'author', title: t('reagents.createdBy'), render: (l) => l.createdByName ?? '—', value: (l) => l.createdByName ?? '', filterType: 'values' },
  ];
  return (
    <>
      <PageHeader title={t('reagents.header')} sub={t('reagents.sub')}
        actions={<>
          {isAdmin && <button className="btn-secondary" onClick={() => setModal('udf')}><Settings2 className="icon-sm" />{t('reagents.udfButton')}</button>}
          <button className="btn" onClick={() => setModal('register')}><Plus className="icon-sm" />{t('reagents.register')}</button>
        </>} />
      <div className="grid gap-4">
        <HelpBlock title={t('reagents.helpTitle')} items={[
          { label: t('reagents.helpKeyLabel'), text: t('reagents.helpKey') },
          { label: t('reagents.helpStockLabel'), text: t('reagents.helpStock') },
          { label: t('reagents.helpQcLabel'), text: t('reagents.helpQc') },
        ]} />
        <div className="card p-4">
          <div className="form-grid grid-cols-1 md:grid-cols-3 xl:grid-cols-5">
            <Field label={t('reagents.equipment')}>
              <select className="input" value={eqId} onChange={(e) => setEqId(e.target.value)}>
                <option value="">{t('reagents.allEquipment')}</option>
                {(equipment.data ?? []).map((e) => <option key={e.id} value={e.id}>{e.name}{e.code ? ` (${e.code})` : ''}</option>)}
              </select>
            </Field>
            <Field label={t('reagents.test')}>
              <SearchableTestSelect tests={testOpts} value={testCode} onChange={setTestCode} allLabel={t('reagents.anyTest')} />
            </Field>
            <Field label={t('reagents.lot')}><input className="input font-mono" value={lot} onChange={(e) => setLot(e.target.value)} /></Field>
            <Field label={t('reagents.from')}><input className="input" type="date" value={from} max={to} onChange={(e) => setFrom(e.target.value)} /></Field>
            <Field label={t('reagents.to')}><input className="input" type="date" value={to} min={from} onChange={(e) => setTo(e.target.value)} /></Field>
          </div>
        </div>
        <ErrorBox error={list.error} />
        <DataTable tableId="reagents.list" columns={cols} rows={list.data ?? []} rowKey={(l) => l.id} loading={list.isLoading}
          empty={t('reagents.empty')} onRowClick={(l) => setDetail(l.id)} />
      </div>
      {modal === 'register' && <RegisterModal onClose={() => setModal(null)} onSaved={refresh} />}
      {modal === 'udf' && <UdfModal onClose={() => setModal(null)} />}
      {detail != null && <LotDetail id={detail} onClose={() => setDetail(null)} onChanged={refresh} />}
    </>
  );
}

