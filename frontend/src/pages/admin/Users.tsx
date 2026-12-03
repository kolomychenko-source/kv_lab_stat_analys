import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api } from '../../lib/api';
import type { User } from '../../lib/types';
import { t } from '../../i18n';
import { fmtDateTime } from '../../lib/format';
import { useAuth } from '../../lib/store';
import DataTable, { Column } from '../../components/DataTable';
import Modal from '../../components/Modal';
import PasswordInput from '../../components/PasswordInput';
import { CheckField, ErrorBox, Field, PageHeader } from '../../components/ui';
import { Pencil, Plus, Save, Trash2, X } from 'lucide-react';

function UserModal({ item, onClose }: { item: User | null; onClose: () => void }) {
  const qc = useQueryClient();
  const [username, setUsername] = useState(item?.username ?? '');
  const [displayName, setDisplayName] = useState(item?.displayName ?? '');
  const [email, setEmail] = useState(item?.email ?? '');
  const [authSource, setAuthSource] = useState(item?.authSource ?? 'local');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState(item?.role ?? 'user');
  const [isActive, setIsActive] = useState(item?.isActive ?? true);
  const isLocal = authSource === 'local';
  const needPassword = !item && isLocal;
  const valid = username.trim() !== '' && (!needPassword || password.length >= 8) && (password === '' || password.length >= 8);
  const m = useMutation({
    mutationFn: async () => {
      const body = { username: username.trim(), displayName: displayName.trim(), email: email.trim(), authSource, password: isLocal ? password : '', role, isActive };
      return item ? api.put(`/admin/users/${item.id}`, body) : api.post('/admin/users', body);
    },
    onSuccess: () => { qc.invalidateQueries({ queryKey: ['users'] }); onClose(); },
  });
  return (
    <Modal title={item ? t('users.edit') : t('users.new')} onClose={onClose}
      footer={<>
        <button className="btn-secondary" onClick={onClose}><X className="icon-sm" />{t('common.cancel')}</button>
        <button className="btn" disabled={!valid || m.isPending} onClick={() => m.mutate()}><Save className="icon-sm" />{t('common.save')}</button>
      </>}>
      <div className="grid gap-4">
        {item?.isProtected && <div className="tag-info inline-block">{t('users.protectedHint')}</div>}
        <div className="form-grid grid-cols-2">
          <Field label={t('users.username')} hint={item ? t('users.usernameFixed') : undefined}>
            <input className="input font-mono" value={username} disabled={!!item} onChange={(e) => setUsername(e.target.value)} autoComplete="off" />
          </Field>
          <Field label={t('users.authSource')}>
            <select className="input" value={authSource} disabled={!!item} onChange={(e) => setAuthSource(e.target.value)}>
              <option value="local">{t('authSource.local')}</option>
              <option value="ldap">{t('authSource.ldap')}</option>
            </select>
          </Field>
        </div>
        <div className="form-grid grid-cols-2">
          <Field label={t('users.displayName')}><input className="input" value={displayName} onChange={(e) => setDisplayName(e.target.value)} /></Field>
          <Field label={t('users.email')}><input className="input" type="email" value={email} onChange={(e) => setEmail(e.target.value)} /></Field>
        </div>
        {isLocal ? (
          <Field label={item ? t('users.newPassword') : t('users.password')} hint={item ? t('users.passwordKeepHint') : t('users.passwordHint')}>
            <PasswordInput value={password} onChange={setPassword} />
          </Field>
        ) : <p className="sub m-0">{t('users.ldapHint')}</p>}
        <div className="form-grid grid-cols-2">
          <Field label={t('users.role')}>
            <select className="input" value={role} disabled={item?.isProtected} onChange={(e) => setRole(e.target.value)}>
              <option value="user">{t('role.user')}</option>
              <option value="admin">{t('role.admin')}</option>
            </select>
          </Field>
          <CheckField label={t('common.active')} checked={isActive} disabled={item?.isProtected} onChange={setIsActive} />
        </div>
        <ErrorBox error={m.error} />
      </div>
    </Modal>
  );
}

export default function Users() {
  const qc = useQueryClient();
  const me = useAuth((s) => s.user);
  const q = useQuery({ queryKey: ['users'], queryFn: async () => (await api.get<User[]>('/admin/users')).data ?? [] });
  const [edit, setEdit] = useState<User | null | undefined>(undefined);
  const [filter, setFilter] = useState('');
  const del = useMutation({
    mutationFn: async (id: number) => api.delete(`/admin/users/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: ['users'] }),
  });
  const s = filter.trim().toLowerCase();
  const rows = (q.data ?? []).filter((u) => !s || u.username.toLowerCase().includes(s) || u.displayName.toLowerCase().includes(s) || u.email.toLowerCase().includes(s));
  const cols: Column<User>[] = [
    { key: 'username', title: t('users.username'), render: (u) => <span className="font-mono font-semibold">{u.username}</span> },
    { key: 'displayName', value: (u) => u.displayName || '', title: t('users.displayName'), render: (u) => u.displayName || '—' },
    { key: 'email', value: (u) => u.email || '', title: t('users.email'), render: (u) => u.email || '—' },
    { key: 'source', value: (u) => t(`authSource.${u.authSource}`), title: t('users.authSource'), render: (u) => t(`authSource.${u.authSource}`) },
    { key: 'role', value: (u) => t(`role.${u.role}`), title: t('users.role'), render: (u) => <span className={u.role === 'admin' ? 'tag-low' : 'tag-info'}>{t(`role.${u.role}`)}</span> },
    { key: 'active', value: (u) => u.isActive, title: t('common.active'), align: 'center', render: (u) => u.isActive ? <span className="tag-ok">{t('common.yes')}</span> : <span className="tag-high">{t('common.no')}</span> },
    { key: 'last', value: (u) => u.lastLoginAt, title: t('users.lastLogin'), render: (u) => u.lastLoginAt ? fmtDateTime(u.lastLoginAt) : '—' },
    {
      key: 'actions', hideable: false, sortable: false, title: '', align: 'right', render: (u) => (
        <span className="flex gap-2 justify-end">
          <button className="btn-secondary btn-sm" onClick={(e) => { e.stopPropagation(); setEdit(u); }}><Pencil className="icon-sm" />{t('common.edit')}</button>
          <button className="btn-danger btn-sm" disabled={u.isProtected || u.id === me?.id}
            title={u.isProtected ? t('users.protectedHint') : undefined}
            onClick={(e) => { e.stopPropagation(); if (confirm(t('users.confirmDelete', { name: u.username }))) del.mutate(u.id); }}><Trash2 className="icon-sm" />{t('common.delete')}</button>
        </span>
      ),
    },
  ];
  return (
    <>
      <PageHeader title={t('users.header')} sub={t('users.sub')} actions={<button className="btn" onClick={() => setEdit(null)}><Plus className="icon-sm" />{t('users.new')}</button>} />
      <div className="filter-row">
        <input className="input w-[320px]" placeholder={t('users.search')} value={filter} onChange={(e) => setFilter(e.target.value)} />
        <span className="control-text">{t('common.total', { n: rows.length })}</span>
      </div>
      <ErrorBox error={q.error || del.error} />
      <DataTable tableId="admin.users" columns={cols} rows={rows} rowKey={(u) => u.id} loading={q.isLoading} empty={t('users.empty')} onRowClick={(u) => setEdit(u)} />
      {edit !== undefined && <UserModal item={edit} onClose={() => setEdit(undefined)} />}
    </>
  );
}
