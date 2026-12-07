import { FormEvent, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { api } from '../lib/api';
import { useAuth } from '../lib/store';
import type { User } from '../lib/types';
import { t } from '../i18n';
import PasswordInput from '../components/PasswordInput';
import { ErrorBox, Field } from '../components/ui';
import { LogIn } from 'lucide-react';

export default function Login() {
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState<unknown>(null);
  const setAuth = useAuth((s) => s.setAuth);
  const nav = useNavigate();

  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setBusy(true); setErr(null);
    try {
      const r = await api.post<{ token: string; user: User }>('/auth/login', { username, password });
      setAuth(r.data.token, r.data.user);
      nav('/dashboard');
    } catch (ex) { setErr(ex); } finally { setBusy(false); }
  };

  return (
    <div className="h-full flex items-center justify-center p-4">
      <form onSubmit={submit} className="panel w-full max-w-sm grid gap-4">
        <div>
          <h1 className="h1">{t('app.name')}</h1>
          <p className="sub m-0">{t('login.subtitle')}</p>
        </div>
        <Field label={t('login.username')}>
          <input className="input" value={username} autoComplete="username" autoFocus onChange={(e) => setUsername(e.target.value)} />
        </Field>
        <Field label={t('login.password')}>
          <PasswordInput value={password} onChange={setPassword} autoComplete="current-password" />
        </Field>
        <ErrorBox error={err} />
        <button className="btn justify-center" disabled={busy || !username || !password}><LogIn className="icon-sm" />{busy ? t('common.loading') : t('login.submit')}</button>
        <p className="sub m-0">{t('login.hint')}</p>
      </form>
    </div>
  );
}
