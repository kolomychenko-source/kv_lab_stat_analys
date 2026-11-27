import { NavLink, Outlet, useNavigate } from 'react-router-dom';
import { t } from '../i18n';
import { useAuth } from '../lib/store';

const link = ({ isActive }: { isActive: boolean }) =>
  `block rounded-[9px] px-3 py-2 text-[14px] ${isActive ? 'bg-[#eef4ff] text-[#225bb0] font-semibold' : 'text-ink hover:bg-[#f2f4f7]'}`;

export default function Layout() {
  const { user, logout } = useAuth();
  const nav = useNavigate();
  const isAdmin = user?.role === 'admin';
  return (
    <div className="flex h-full">
      <aside className="w-[230px] shrink-0 bg-white border-r border-line flex flex-col">
        <div className="px-4 py-5">
          <div className="font-bold text-[17px]">{t('app.name')}</div>
          <div className="text-[12px] text-muted">{t('app.tagline')}</div>
        </div>
        <nav className="flex-1 px-3 grid content-start gap-1">
          <NavLink to="/reports" className={link}>{t('nav.reports')}</NavLink>
          <NavLink to="/compare" className={link}>{t('nav.compare')}</NavLink>
          <NavLink to="/trend" className={link}>{t('nav.trend')}</NavLink>
          <NavLink to="/schedules" className={link}>{t('nav.schedules')}</NavLink>
          <div className="label px-3 pt-4 pb-1">{t('nav.catalogs')}</div>
          <NavLink to="/tests" className={link}>{t('nav.tests')}</NavLink>
          <NavLink to="/age-ranges" className={link}>{t('nav.ageRanges')}</NavLink>
          {isAdmin && (
            <>
              <div className="label px-3 pt-4 pb-1">{t('nav.admin')}</div>
              <NavLink to="/admin/settings" className={link}>{t('nav.settings')}</NavLink>
              <NavLink to="/admin/users" className={link}>{t('nav.users')}</NavLink>
              <NavLink to="/admin/logs" className={link}>{t('nav.logs')}</NavLink>
              <NavLink to="/admin/stats" className={link}>{t('nav.statistics')}</NavLink>
            </>
          )}
        </nav>
        <div className="p-4 border-t border-line text-[13px]">
          <div className="font-semibold truncate">{user?.displayName || user?.username}</div>
          <div className="text-muted text-[12px]">{user ? t(`role.${user.role}`) : ''} · {user ? t(`authSource.${user.authSource}`) : ''}</div>
          <button type="button" className="btn-secondary btn-sm mt-2" onClick={() => { logout(); nav('/login'); }}>{t('auth.logout')}</button>
        </div>
      </aside>
      <main className="flex-1 min-w-0 overflow-y-auto">
        <div className="max-w-[1280px] mx-auto px-5 py-7">
          <Outlet />
        </div>
      </main>
    </div>
  );
}
