import { useEffect, useState } from 'react';
import { Navigate, Route, Routes } from 'react-router-dom';
import { useAuth } from './lib/store';
import { api } from './lib/api';
import type { User } from './lib/types';
import { t } from './i18n';
import Layout from './components/Layout';
import Login from './pages/Login';
import Reports from './pages/Reports';
import ReportDetail from './pages/ReportDetail';
import Compare from './pages/Compare';
import Trend from './pages/Trend';
import Schedules from './pages/Schedules';
import Tests from './pages/Tests';
import Equipment from './pages/Equipment';
import AgeRanges from './pages/AgeRanges';
import RIList from './pages/RIList';
import RIDetail from './pages/RIDetail';
import Monitoring from './pages/Monitoring';
import QualityControl from './pages/QualityControl';
import Dashboard from './pages/Dashboard';
import Reagents from './pages/Reagents';
import Logs from './pages/admin/Logs';
import Statistics from './pages/admin/Statistics';
import Settings from './pages/admin/Settings';
import Users from './pages/admin/Users';
import Maintenance from './pages/admin/Maintenance';

function AdminOnly({ children }: { children: JSX.Element }) {
  const user = useAuth((s) => s.user);
  return user?.role === 'admin' ? children : <Navigate to="/dashboard" replace />;
}

export default function App() {
  const { token, user, setUser, logout } = useAuth();
  const [checking, setChecking] = useState(!!token && !user);

  useEffect(() => {
    if (!token || user) { setChecking(false); return; }
    setChecking(true);
    api.get<{ user: User }>('/auth/me')
      .then((r) => setUser(r.data.user))
      .catch(() => logout())
      .finally(() => setChecking(false));
  }, [token, user, setUser, logout]);

  if (!token) {
    return (
      <Routes>
        <Route path="/login" element={<Login />} />
        <Route path="*" element={<Navigate to="/login" replace />} />
      </Routes>
    );
  }
  if (checking || !user) return <div className="h-full flex items-center justify-center text-muted">{t('common.loading')}</div>;

  return (
    <Routes>
      <Route path="/login" element={<Navigate to="/dashboard" replace />} />
      <Route element={<Layout />}>
        <Route path="/dashboard" element={<Dashboard />} />
        <Route path="/reports" element={<Reports />} />
        <Route path="/reports/:id" element={<ReportDetail />} />
        <Route path="/compare" element={<Compare />} />
        <Route path="/trend" element={<Trend />} />
        <Route path="/schedules" element={<Schedules />} />
        <Route path="/ri" element={<RIList />} />
        <Route path="/ri/:id" element={<RIDetail />} />
        <Route path="/monitoring" element={<Monitoring />} />
        <Route path="/qc" element={<QualityControl />} />
        <Route path="/reagents" element={<Reagents />} />
        <Route path="/tests" element={<Tests />} />
        <Route path="/equipment" element={<Equipment />} />
        <Route path="/age-ranges" element={<AgeRanges />} />
        <Route path="/admin/settings" element={<AdminOnly><Settings /></AdminOnly>} />
        <Route path="/admin/users" element={<AdminOnly><Users /></AdminOnly>} />
        <Route path="/admin/logs" element={<AdminOnly><Logs /></AdminOnly>} />
        <Route path="/admin/stats" element={<AdminOnly><Statistics /></AdminOnly>} />
        <Route path="/admin/maintenance" element={<AdminOnly><Maintenance /></AdminOnly>} />
        <Route path="*" element={<Navigate to="/dashboard" replace />} />
      </Route>
    </Routes>
  );
}
