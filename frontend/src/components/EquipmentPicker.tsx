import { useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api } from '../lib/api';
import { t } from '../i18n';
import type { EquipmentRef, LisEquipment } from '../lib/types';
import { ErrorBox } from './ui';

/** Справочник приборов ЛИС (через бэкенд, метод get_lis_equipment; ответ кэшируется на сервере). */
export function useLisEquipment(onlyActive = true) {
  return useQuery({
    queryKey: ['lis-equipment', onlyActive],
    queryFn: async () => (await api.get<LisEquipment[]>('/lis/equipment', { params: { only_active: onlyActive ? 1 : 0 } })).data,
    staleTime: 5 * 60 * 1000,
  });
}

/**
 * Выбор прибора (анализатора) из справочника ЛИС с поиском по названию и коду.
 * value = null — «Все анализаторы». При совпадающих названиях дополнительно показывается id.
 */
export default function EquipmentPicker({ value, onChange }: { value: EquipmentRef | null; onChange: (v: EquipmentRef | null) => void }) {
  const q = useLisEquipment(true);
  const [search, setSearch] = useState('');
  const items = q.data ?? [];
  const dupNames = useMemo(() => {
    const cnt = new Map<string, number>();
    items.forEach((e) => cnt.set(e.name, (cnt.get(e.name) ?? 0) + 1));
    return new Set([...cnt].filter(([, n]) => n > 1).map(([k]) => k));
  }, [items]);
  const list = useMemo(() => {
    const s = search.trim().toLowerCase();
    return s ? items.filter((e) => e.name.toLowerCase().includes(s) || e.code.toLowerCase().includes(s)) : items;
  }, [items, search]);
  const label = (e: LisEquipment) =>
    `${e.name}${e.code ? ` · ${t('equipment.code')} ${e.code}` : ''}${dupNames.has(e.name) ? ` · id ${e.id}` : ''}`;
  const select = (id: string) => {
    if (!id) { onChange(null); return; }
    const e = items.find((x) => String(x.id) === id);
    if (e) onChange({ id: e.id, code: e.code, name: e.name });
  };
  return (
    <div className="grid gap-2">
      <input className="input" placeholder={t('equipment.search')} value={search} onChange={(e) => setSearch(e.target.value)} />
      <select className="input input-area" size={5} value={value ? String(value.id) : ''} onChange={(e) => select(e.target.value)}>
        <option value="">{t('equipment.all')}</option>
        {/* Выбранный прибор остаётся в списке, даже если не подходит под поиск */}
        {value && !list.some((e) => e.id === value.id) && (
          <option value={String(value.id)}>{value.name || value.code || value.id}</option>
        )}
        {list.map((e) => <option key={e.id} value={String(e.id)}>{label(e)}</option>)}
      </select>
      {q.isLoading && <span className="field-hint">{t('common.loading')}</span>}
      {!q.isLoading && !q.error && items.length === 0 && <span className="field-hint">{t('equipment.empty')}</span>}
      <ErrorBox error={q.error} />
    </div>
  );
}
