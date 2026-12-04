import { useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { AxiosError } from 'axios';
import { api } from '../lib/api';
import type { ImportResult, LisTest, MonitoringConfig, TestItem } from '../lib/types';
import { t } from '../i18n';
import { fmtDateTime } from '../lib/format';
import { useIsAdmin, useTests } from '../lib/hooks';
import DataTable, { Column } from '../components/DataTable';
import Modal from '../components/Modal';
import { CheckField, ErrorBox, Field, PageHeader } from '../components/ui';
import { Pencil, Plus, Save, Search, Trash2, Upload, X } from 'lucide-react';
import { useLisEquipment } from '../components/EquipmentPicker';
import { useMonitoringGroups } from './MonitoringConfig';

function ImportResultBox({ r }: { r: ImportResult | null }) {
  if (!r) return null;
  return <div className="tag-ok inline-block">{t('tests.importResult', { inserted: r.inserted, updated: r.updated, skipped: r.skipped })}</div>;
}

function TestModal({ item, onClose }: { item: TestItem | null; onClose: () => void }) {
  const qc = useQueryClient();
  const [code, setCode] = useState(item?.code ?? '');
  const [name, setName] = useState(item?.name ?? '');
  const [unit, setUnit] = useState(item?.unit ?? '');
  const [description, setDescription] = useState(item?.description ?? '');
  const [isActive, setIsActive] = useState(item?.isActive ?? true);
  const m = useMutation({
    mutationFn: async () => {
      const body = { code: code.trim(), name: name.trim(), unit: unit.trim(), description, isActive };
      return item ? api.put(`/tests/${item.id}`, body) : api.post('/tests', body);
    },
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['tests'] }); onClose(); },
  });
  return (
    <Modal title={item ? t('tests.edit') : t('tests.new')} onClose={onClose}
      footer={<>
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.cancel')}</button>
        <button className="btn" disabled={!code.trim() || !name.trim() || m.isPending} onClick={() => m.mutate()}><Save className="icon-sm" />{t('common.save')}</button>
      </>}>
      <div className="grid gap-4">
        <div className="form-grid grid-cols-3">
          <Field label={t('tests.code')}><input className="input font-mono" value={code} onChange={(e) => setCode(e.target.value)} /></Field>
          <Field label={t('tests.name')} className="col-span-2"><input className="input" value={name} onChange={(e) => setName(e.target.value)} /></Field>
        </div>
        <Field label={t('tests.unit')}><input className="input" value={unit} onChange={(e) => setUnit(e.target.value)} /></Field>
        <Field label={t('tests.description')}><textarea className="input input-area min-h-[80px]" value={description} onChange={(e) => setDescription(e.target.value)} /></Field>
        <CheckField bare label={t('common.active')} checked={isActive} onChange={setIsActive} />
        <ErrorBox error={m.error} />
      </div>
    </Modal>
  );
}

function CsvImportModal({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient();
  const [csv, setCsv] = useState('');
  const [res, setRes] = useState<ImportResult | null>(null);
  const m = useMutation({
    mutationFn: async () => (await api.post<ImportResult>('/tests/import', { csv })).data,
    onSuccess: (d) => { setRes(d); qc.invalidateQueries({ queryKey: ['tests'] }); },
  });
  const onFile = async (f: File | undefined) => { if (f) setCsv(await f.text()); };
  return (
    <Modal title={t('tests.importCsv')} onClose={onClose}
      footer={<>
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.close')}</button>
        <button className="btn" disabled={!csv.trim() || m.isPending} onClick={() => m.mutate()}><Upload className="icon-sm" />{t('tests.import')}</button>
      </>}>
      <div className="grid gap-3">
        <p className="sub m-0">{t('tests.csvHint')}</p>
        <input type="file" accept=".csv,.txt" onChange={(e) => onFile(e.target.files?.[0])} />
        <textarea className="input input-area font-mono min-h-[200px]" placeholder={'10-22F;Ферритин;нг/мл'} value={csv} onChange={(e) => setCsv(e.target.value)} />
        <ImportResultBox r={res} />
        <ErrorBox error={m.error} />
      </div>
    </Modal>
  );
}

/** Поиск тестов в ЛИС (метод get_lis_tests) по неполному коду или названию и добавление в справочник. */
function LisSearchModal({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient();
  const [search, setSearch] = useState('');
  const [items, setItems] = useState<LisTest[] | null>(null);
  const [sel, setSel] = useState<Set<number>>(new Set());
  const [res, setRes] = useState<ImportResult | null>(null);
  const find = useMutation({
    mutationFn: async () => (await api.get<LisTest[]>('/lis/tests', { params: { search: search.trim() } })).data ?? [],
    onSuccess: (d) => { setItems(d); setSel(new Set()); setRes(null); },
  });
  const add = useMutation({
    mutationFn: async () => {
      const list = (items ?? []).filter((x) => sel.has(x.lisId)).map((x) => ({ lisId: x.lisId, code: x.code, name: x.name, unit: x.unit }));
      return (await api.post<ImportResult>('/tests/import-lis', { items: list })).data;
    },
    onSuccess: (d) => {
      setRes(d);
      qc.invalidateQueries({ queryKey: ['tests'] });
      setItems((prev) => (prev ?? []).map((x) => (sel.has(x.lisId) ? { ...x, inCatalog: true } : x)));
      setSel(new Set());
    },
  });
  const toggle = (id: number) => setSel((s) => { const n = new Set(s); if (n.has(id)) n.delete(id); else n.add(id); return n; });
  const selectable = (items ?? []).filter((x) => !x.inCatalog);
  const allSel = selectable.length > 0 && selectable.every((x) => sel.has(x.lisId));
  const details = (find.error as AxiosError<{ details?: string }> | null)?.response?.data?.details;
  const cols: Column<LisTest>[] = [
    {
      key: 'sel', hideable: false, sortable: false, title: <input type="checkbox" checked={allSel} disabled={!selectable.length}
        onChange={() => setSel(allSel ? new Set() : new Set(selectable.map((x) => x.lisId)))} />, width: '36px',
      render: (x) => <input type="checkbox" disabled={x.inCatalog} checked={sel.has(x.lisId)} onChange={() => toggle(x.lisId)} onClick={(e) => e.stopPropagation()} />,
    },
    { key: 'code', title: t('tests.code'), render: (x) => <span className="font-mono">{x.code}</span> },
    { key: 'name', value: (x) => x.name, title: t('tests.name'), wrap: true, render: (x) => <span className="whitespace-normal break-words">{x.name}</span> },
    { key: 'unit', value: (x) => x.unit || '', title: t('tests.unit'), render: (x) => x.unit || '—' },
    { key: 'lisId', title: 'ID ЛИС', render: (x) => <span className="text-muted">{x.lisId}</span>, align: 'right' },
    {
      key: 'state', hideable: false, sortable: false, title: '', render: (x) => (
        <span className="flex gap-1 flex-wrap">
          {x.removed && <span className="tag-high">{t('tests.removedInLis')}</span>}
          {x.inCatalog && <span className="tag-ok">{t('tests.inCatalog')}</span>}
        </span>
      ),
    },
  ];
  return (
    <Modal title={t('tests.findInLis')} onClose={onClose} width="max-w-5xl" tabs
      footer={<>
        <span className="mr-auto self-center text-[0.9286rem] text-muted">{t('tests.selected', { n: sel.size })}</span>
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.close')}</button>
        <button className="btn" disabled={!sel.size || add.isPending} onClick={() => add.mutate()}><Plus className="icon-sm" />{t('tests.addSelected')}</button>
      </>}>
      <div className="flex flex-col h-full gap-3">
        <form className="flex gap-2 items-start flex-wrap" onSubmit={(e) => { e.preventDefault(); if (search.trim().length >= 2) find.mutate(); }}>
          <input className="input flex-1 min-w-[200px]" autoFocus placeholder={t('tests.lisSearchPh')} value={search} onChange={(e) => setSearch(e.target.value)} />
          <button className="btn" disabled={search.trim().length < 2 || find.isPending}><Search className="icon-sm" />{find.isPending ? t('common.loading') : t('common.search')}</button>
          {selectable.length > 0 && (
            <button type="button" className="btn-secondary"
              onClick={() => setSel(allSel ? new Set() : new Set(selectable.map((x) => x.lisId)))}>
              {allSel ? t('tests.clearSelection') : t('tests.selectAll', { n: selectable.length })}
            </button>
          )}
        </form>
        <span className="text-[0.8571rem] text-muted">{t('tests.lisSearchHint')}</span>
        <ErrorBox error={find.error || add.error} />
        {details && <div className="text-[0.8571rem] text-muted break-all">{details}</div>}
        <ImportResultBox r={res} />
        <div className="flex-1 min-h-0">
          <DataTable tableId="tests.lisSearch" columns={cols} rows={items ?? []} rowKey={(x) => x.lisId} loading={find.isPending}
            empty={items == null ? t('tests.lisSearchStart') : t('tests.lisNothing')} onRowClick={(x) => !x.inCatalog && toggle(x.lisId)} fill="parent" />
        </div>
      </div>
    </Modal>
  );
}

export default function Tests() {
  const isAdmin = useIsAdmin();
  const qc = useQueryClient();
  const q = useTests();
  const [filter, setFilter] = useState('');
  const [edit, setEdit] = useState<TestItem | null | undefined>(undefined);
  const [csvOpen, setCsvOpen] = useState(false);
  const [lisOpen, setLisOpen] = useState(false);
  const del = useMutation({
    mutationFn: async (id: number) => api.delete(`/tests/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['tests'] }),
  });
  const [eqFilter, setEqFilter] = useState('');
  const [groupFilter, setGroupFilter] = useState('');
  // Конфигурации мониторинга: по ним определяем анализаторы и группы тестов
  const configs = useQuery({
    queryKey: ['monitoring-configs'],
    queryFn: async () => (await api.get<MonitoringConfig[]>('/monitoring/configs')).data ?? [],
  });
  const groups = useMonitoringGroups();
  const equipment = useLisEquipment(false);
  const usedEquipment = useMemo(() => {
    const ids = [...new Set((configs.data ?? []).map((c) => c.equipmentId).filter((x): x is number => x != null))];
    return ids.map((id) => ({ id, name: equipment.data?.find((e) => e.id === id)?.name || `id ${id}` }))
      .sort((a, b) => a.name.localeCompare(b.name));
  }, [configs.data, equipment.data]);
  /** Коды тестов (в нижнем регистре), прошедшие фильтры по анализатору и группе; null — фильтры не заданы. */
  const allowedCodes = useMemo(() => {
    if (!eqFilter && !groupFilter) return null;
    const set = new Set<string>();
    for (const c of configs.data ?? []) {
      if (eqFilter && String(c.equipmentId ?? '') !== eqFilter) continue;
      if (groupFilter && (groupFilter === 'none' ? c.groupId != null : String(c.groupId ?? '') !== groupFilter)) continue;
      set.add(c.testCode.trim().toLowerCase());
    }
    return set;
  }, [configs.data, eqFilter, groupFilter]);
  /** Группы мониторинга по коду теста (нижний регистр): имена групп; «Без группы» — для конфигураций без группы. */
  const groupsByCode = useMemo(() => {
    const names = new Map((groups.data ?? []).map((g) => [g.id, g.name]));
    const m = new Map<string, string[]>();
    for (const c of configs.data ?? []) {
      const code = c.testCode.trim().toLowerCase();
      const name = c.groupId != null ? (names.get(c.groupId) ?? `#${c.groupId}`) : t('monitoring.noGroup');
      const arr = m.get(code) ?? [];
      if (!arr.includes(name)) arr.push(name);
      m.set(code, arr);
    }
    for (const arr of m.values()) arr.sort((a, b) => a.localeCompare(b));
    return m;
  }, [configs.data, groups.data]);
  const groupsOf = (x: TestItem) => groupsByCode.get(x.code.trim().toLowerCase()) ?? [];
  const s = filter.trim().toLowerCase();
  const rows = (q.data ?? []).filter((x) => (!s || x.code.toLowerCase().includes(s) || x.name.toLowerCase().includes(s))
    && (!allowedCodes || allowedCodes.has(x.code.trim().toLowerCase())));
  const cols: Column<TestItem>[] = [
    { key: 'code', title: t('tests.code'), render: (x) => <span className="font-mono font-semibold">{x.code}</span>, width: '160px' },
    { key: 'name', title: t('tests.name'), render: (x) => x.name },
    { key: 'unit', value: (x) => x.unit || '', title: t('tests.unit'), render: (x) => x.unit || '—' },
    {
      key: 'group', title: t('tests.col.group'), wrap: true, value: (x) => groupsOf(x).join(', '), render: (x) => {
        const g = groupsOf(x);
        return g.length ? <div className="flex flex-wrap gap-1">{g.map((n) => <span key={n} className="tag-info">{n}</span>)}</div> : <span className="text-muted">—</span>;
      },
    },
    { key: 'active', value: (x) => x.isActive, title: t('common.active'), render: (x) => x.isActive ? <span className="tag-ok">{t('common.yes')}</span> : <span className="tag-info">{t('common.no')}</span>, align: 'center' },
    { key: 'created', value: (x) => x.createdAt, title: t('reports.colCreated'), render: (x) => fmtDateTime(x.createdAt) },
  ];
  if (isAdmin) cols.push({
    key: 'actions', hideable: false, sortable: false, title: '', align: 'right', render: (x) => (
      <span className="flex gap-2 justify-end">
        <button className="btn-secondary btn-sm" onClick={(e) => { e.stopPropagation(); setEdit(x); }}><Pencil className="icon-sm" />{t('common.edit')}</button>
        <button className="btn-danger btn-sm" onClick={(e) => { e.stopPropagation(); if (confirm(t('tests.confirmDelete'))) del.mutate(x.id); }}><Trash2 className="icon-sm" />{t('common.delete')}</button>
      </span>
    ),
  });
  return (
    <>
      <PageHeader title={t('tests.header')} sub={t('tests.sub')}
        actions={isAdmin ? <>
          <button className="btn-secondary" onClick={() => setLisOpen(true)}><Search className="icon-sm" />{t('tests.findInLis')}</button>
          <button className="btn-secondary" onClick={() => setCsvOpen(true)}><Upload className="icon-sm" />{t('tests.importCsv')}</button>
          <button className="btn" onClick={() => setEdit(null)}><Plus className="icon-sm" />{t('tests.new')}</button>
        </> : undefined} />
      <div className="filter-row">
        <input className="input w-[320px]" placeholder={t('picker.testSearch')} value={filter} onChange={(e) => setFilter(e.target.value)} />
        <select className="input w-[240px]" value={eqFilter} title={t('tests.filterEquipmentHint')} onChange={(e) => setEqFilter(e.target.value)}>
          <option value="">{t('tests.filterAllEquipment')}</option>
          {usedEquipment.map((e) => <option key={e.id} value={e.id}>{e.name}</option>)}
        </select>
        <select className="input w-[220px]" value={groupFilter} title={t('tests.filterGroupHint')} onChange={(e) => setGroupFilter(e.target.value)}>
          <option value="">{t('tests.filterAllGroups')}</option>
          {(groups.data ?? []).map((g) => <option key={g.id} value={g.id}>{g.name}</option>)}
          <option value="none">{t('monitoring.noGroup')}</option>
        </select>
        <span className="control-text">{t('common.total', { n: rows.length })}</span>
      </div>
      <ErrorBox error={q.error || del.error || configs.error} />
      <DataTable tableId="tests.catalog" columns={cols} rows={rows} rowKey={(x) => x.id} loading={q.isLoading} empty={t('tests.empty')} onRowClick={isAdmin ? (x) => setEdit(x) : undefined} />
      {edit !== undefined && <TestModal item={edit} onClose={() => setEdit(undefined)} />}
      {csvOpen && <CsvImportModal onClose={() => setCsvOpen(false)} />}
      {lisOpen && <LisSearchModal onClose={() => setLisOpen(false)} />}
    </>
  );
}
