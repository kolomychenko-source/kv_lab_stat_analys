import { useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { Pencil, Plus, Save, Trash2, X } from 'lucide-react';
import { api } from '../lib/api';
import type { MonitoringGroup } from '../lib/types';
import { t } from '../i18n';
import Modal from '../components/Modal';
import { ActionField, ErrorBox, Field } from '../components/ui';
import { useMonitoringGroups } from './MonitoringConfig';

/** Модалка администратора: список групп мониторинга с добавлением, правкой и удалением. */
export default function MonitoringGroupsModal({ onClose }: { onClose: () => void }) {
  const qc = useQueryClient();
  const groups = useMonitoringGroups();
  const [edit, setEdit] = useState<MonitoringGroup | null>(null);
  const [name, setName] = useState('');
  const [sortOrder, setSortOrder] = useState('0');

  const refresh = () => {
    qc.invalidateQueries({ queryKey: ['monitoring-groups'] });
    qc.invalidateQueries({ queryKey: ['monitoring-configs'] });
  };
  const reset = () => { setEdit(null); setName(''); setSortOrder('0'); };
  const startEdit = (g: MonitoringGroup) => { setEdit(g); setName(g.name); setSortOrder(String(g.sortOrder)); };

  const save = useMutation({
    mutationFn: async () => {
      const body = { name: name.trim(), sortOrder: Number.parseInt(sortOrder, 10) || 0 };
      return edit
        ? (await api.put<MonitoringGroup>(`/monitoring/groups/${edit.id}`, body)).data
        : (await api.post<MonitoringGroup>('/monitoring/groups', body)).data;
    },
    onSuccess: () => { reset(); refresh(); },
  });
  const del = useMutation({
    mutationFn: async (id: number) => { await api.delete(`/monitoring/groups/${id}`); },
    onSuccess: (_, id) => { if (edit?.id === id) reset(); refresh(); },
  });
  const list = groups.data ?? [];

  return (
    <Modal title={t('monitoring.groupsTitle')} onClose={onClose}
      footer={<button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.close')}</button>}>
      <div className="grid gap-4">
        <div className="form-grid grid-cols-3">
          <Field label={t('monitoring.groupName')}>
            <input className="input" value={name} maxLength={200} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field label={t('monitoring.groupSortOrder')}>
            <input className="input" type="number" step="1" value={sortOrder} onChange={(e) => setSortOrder(e.target.value)} />
          </Field>
          <ActionField>
            <div className="flex gap-2">
              <button className="btn" disabled={!name.trim() || save.isPending} onClick={() => save.mutate()}>
                {edit ? <Save className="icon-sm" /> : <Plus className="icon-sm" />}
                {edit ? t('common.save') : t('monitoring.addGroup')}
              </button>
              {edit && <button className="btn-secondary" onClick={reset}><X className="icon-sm" /></button>}
            </div>
          </ActionField>
        </div>
        <ErrorBox error={save.error || del.error} />
        <div className="card overflow-auto max-h-[50vh]">
          {groups.isLoading ? <div className="p-4 sub">{t('common.loading')}</div>
            : list.length === 0 ? <div className="p-4 sub">{t('monitoring.groupsEmpty')}</div> : (
              <table className="ri-table">
                <thead className="sticky top-0 bg-surface">
                  <tr><th>{t('monitoring.groupName')}</th><th className="text-right">{t('monitoring.groupSortOrder')}</th><th /></tr>
                </thead>
                <tbody>
                  {list.map((g) => (
                    <tr key={g.id} className={edit?.id === g.id ? 'bg-subtle' : ''}>
                      <td>{g.name}</td>
                      <td className="text-right">{g.sortOrder}</td>
                      <td className="text-right">
                        <button className="btn-icon" title={t('monitoring.editGroup')} onClick={() => startEdit(g)}><Pencil className="icon-sm" /></button>
                        <button className="btn-icon" title={t('monitoring.deleteGroup')} disabled={del.isPending}
                          onClick={() => { if (confirm(t('monitoring.confirmDeleteGroup'))) del.mutate(g.id); }}><Trash2 className="icon-sm" /></button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
        </div>
      </div>
    </Modal>
  );
}
