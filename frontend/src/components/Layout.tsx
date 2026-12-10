import { useEffect, useState, type ComponentType } from 'react';
import { NavLink, Outlet, useLocation, useNavigate } from 'react-router-dom';
import {
  Activity, BarChart3, LayoutDashboard, TestTubes, CalendarClock, FileText, FlaskConical, GitCompare, Microscope, LogOut, Menu, Moon, PanelLeftClose,
  PanelLeftOpen, Ruler, ScrollText, Settings, ShieldCheck, Sun, TrendingUp, Users, UsersRound, Wrench, X,
} from 'lucide-react';
import { t } from '../i18n';
import ErrorBoundary from './ErrorBoundary';
import Modal from './Modal';
import { useAuth } from '../lib/store';
import { api } from '../lib/api';

type Icon = ComponentType<{ className?: string }>;
type Item = { to: string; label: string; icon: Icon };

/** Хук состояния, сохраняемого в localStorage. */
function useStored<T extends string>(key: string, def: T, allowed: readonly T[]): [T, (v: T) => void] {
  const [v, setV] = useState<T>(() => {
    try {
      const s = localStorage.getItem(key) as T | null;
      return s && allowed.includes(s) ? s : def;
    } catch {
      return def;
    }
  });
  const set = (x: T) => {
    setV(x);
    try { localStorage.setItem(key, x); } catch { /* приватный режим */ }
  };
  return [v, set];
}

const THEMES = ['light', 'dark'] as const;
const FONT_SIZES = ['12', '14', '16'] as const;
const BOOL = ['true', 'false'] as const;

function NavItem({ item, collapsed, onClick }: { item: Item; collapsed: boolean; onClick?: () => void }) {
  const I = item.icon;
  return (
    <NavLink
      to={item.to}
      onClick={onClick}
      title={collapsed ? item.label : undefined}
      aria-label={collapsed ? item.label : undefined}
      className={({ isActive }) =>
        `group relative flex items-center gap-3 rounded-[9px] h-[36px] text-[1rem] ${collapsed ? 'justify-center px-0' : 'px-3'} ${
          isActive ? 'bg-primary-soft text-primary-strong font-semibold' : 'text-ink hover:bg-subtle'}`}
    >
      <I className="icon-sm" />
      {!collapsed && <span className="truncate">{item.label}</span>}
    </NavLink>
  );
}

export default function Layout() {
  const { user, logout } = useAuth();
  const nav = useNavigate();
  const loc = useLocation();
  const isAdmin = user?.role === 'admin';
  const [theme, setTheme] = useStored('theme', 'light', THEMES);
  const [font, setFont] = useStored('font-size', '14', FONT_SIZES);
  const [collapsedS, setCollapsedS] = useStored('sidebar-collapsed', 'false', BOOL);
  const collapsed = collapsedS === 'true';
  const [mobileOpen, setMobileOpen] = useState(false);
  const [showLogoutConfirm, setShowLogoutConfirm] = useState(false);
  // версия приложения из /api/health — запрашивается один раз при монтировании
  const [version, setVersion] = useState('');
  useEffect(() => {
    let alive = true;
    api.get<{ version?: string }>('/health').then((r) => { if (alive && r.data?.version) setVersion(r.data.version); }).catch(() => {});
    return () => { alive = false; };
  }, []);

  useEffect(() => { document.documentElement.classList.toggle('dark', theme === 'dark'); }, [theme]);
  useEffect(() => { document.documentElement.style.setProperty('--font-size-base', `${font}px`); }, [font]);
  useEffect(() => { setMobileOpen(false); }, [loc.pathname]);

  const main: Item[] = [
    { to: '/dashboard', label: t('nav.dashboard'), icon: LayoutDashboard },
    { to: '/reports', label: t('nav.reports'), icon: FileText },
    { to: '/compare', label: t('nav.compare'), icon: GitCompare },
    { to: '/trend', label: t('nav.trend'), icon: TrendingUp },
    { to: '/schedules', label: t('nav.schedules'), icon: CalendarClock },
    { to: '/ri', label: t('nav.ri'), icon: Ruler },
    { to: '/monitoring', label: t('nav.monitoring'), icon: Activity },
    { to: '/qc', label: t('nav.qc'), icon: ShieldCheck },
    { to: '/reagents', label: t('nav.reagents'), icon: TestTubes },
  ];
  const catalogs: Item[] = [
    { to: '/tests', label: t('nav.tests'), icon: FlaskConical },
    { to: '/equipment', label: t('nav.equipment'), icon: Microscope },
    { to: '/age-ranges', label: t('nav.ageRanges'), icon: UsersRound },
  ];
  const admin: Item[] = [
    { to: '/admin/settings', label: t('nav.settings'), icon: Settings },
    { to: '/admin/users', label: t('nav.users'), icon: Users },
    { to: '/admin/logs', label: t('nav.logs'), icon: ScrollText },
    { to: '/admin/stats', label: t('nav.statistics'), icon: BarChart3 },
    { to: '/admin/maintenance', label: t('nav.maintenance'), icon: Wrench },
  ];

  // На мобильных меню всегда развёрнуто (выезжает поверх контента).
  const renderSidebar = (c: boolean, mobile: boolean) => (
    <>
      <div className={`flex items-center gap-2 h-[56px] shrink-0 border-b border-line ${c ? 'justify-center px-2' : 'px-4'}`}>
        <ShieldCheck className="w-5 h-5 text-brand shrink-0" />
        {!c && (
          <div className="min-w-0 flex-1">
            <div className="font-bold text-[1.0714rem] leading-tight truncate">{t('app.name')}</div>
            <div className="text-[0.8571rem] text-muted truncate">{t('app.tagline')}</div>
          </div>
        )}
        {mobile && (
          <button type="button" className="btn-icon" aria-label={t('layout.closeMenu')} onClick={() => setMobileOpen(false)}>
            <X className="icon-sm" />
          </button>
        )}
      </div>
      <nav className={`flex-1 overflow-y-auto overflow-x-hidden py-3 grid content-start gap-1 ${c ? 'px-2' : 'px-3'}`}>
        {main.map((i) => <NavItem key={i.to} item={i} collapsed={c} />)}
        {c ? <div className="border-t border-line my-2" /> : <div className="label px-3 pt-4 pb-1">{t('nav.catalogs')}</div>}
        {catalogs.map((i) => <NavItem key={i.to} item={i} collapsed={c} />)}
        {isAdmin && (
          <>
            {c ? <div className="border-t border-line my-2" /> : <div className="label px-3 pt-4 pb-1">{t('nav.admin')}</div>}
            {admin.map((i) => <NavItem key={i.to} item={i} collapsed={c} />)}
          </>
        )}
      </nav>
      <div className={`border-t border-line text-[0.9286rem] ${c ? 'p-2 grid gap-1 justify-items-center' : 'p-3'}`}>
        {!c && (
          <>
            <div className="font-semibold truncate">{user?.displayName || user?.username}</div>
            <div className="text-muted text-[0.8571rem] truncate">{user ? t(`role.${user.role}`) : ''} · {user ? t(`authSource.${user.authSource}`) : ''}</div>
          </>
        )}
        <div className={`flex items-center gap-1 ${c ? 'flex-col' : 'mt-2 justify-between'}`}>
          <button type="button" className={c ? 'btn-icon' : 'btn-secondary btn-sm'} title={t('auth.logout')} aria-label={t('auth.logout')}
            onClick={() => setShowLogoutConfirm(true)}>
            <LogOut className="icon-sm" />{!c && t('auth.logout')}
          </button>
          {!mobile && (
            <button type="button" className="btn-icon" title={c ? t('layout.expand') : t('layout.collapse')}
              aria-label={c ? t('layout.expand') : t('layout.collapse')} onClick={() => setCollapsedS(c ? 'false' : 'true')}>
              {c ? <PanelLeftOpen className="icon-sm" /> : <PanelLeftClose className="icon-sm" />}
            </button>
          )}
        </div>
        {version && <div className={`text-muted text-[0.7857rem] ${c ? 'text-center' : 'mt-2'}`} title={`v${version}`}>v{version}</div>}
      </div>
    </>
  );

  return (
    <div className="flex h-full">
      <aside
        className={`print-hide hidden md:flex shrink-0 flex-col bg-sidebar border-r border-line transition-[width] duration-200 ease-in-out ${collapsed ? 'w-[56px]' : 'w-[230px]'}`}
      >
        {renderSidebar(collapsed, false)}
      </aside>
      {mobileOpen && (
        <div className="md:hidden fixed inset-0 z-40 flex">
          <div className="absolute inset-0 bg-[var(--color-overlay)]" onClick={() => setMobileOpen(false)} />
          <aside className="relative w-[260px] max-w-[85vw] h-full flex flex-col bg-sidebar border-r border-line">
            {renderSidebar(false, true)}
          </aside>
        </div>
      )}
      <div className="flex-1 min-w-0 flex flex-col">
        <header className="print-hide h-[56px] shrink-0 flex items-center gap-2 px-3 bg-header border-b border-line">
          <button type="button" className="btn-icon md:hidden" aria-label={t('layout.openMenu')} onClick={() => setMobileOpen(true)}>
            <Menu className="icon-sm" />
          </button>
          <div className="md:hidden font-semibold truncate">{t('app.name')}</div>
          <div className="flex-1" />
          <div className="flex items-center gap-[2px]" role="group" aria-label={t('layout.fontSize')}>
            {FONT_SIZES.map((f) => (
              <button key={f} type="button" aria-pressed={font === f} title={t(`layout.font.${f}`)} aria-label={t(`layout.font.${f}`)}
                onClick={() => setFont(f)}
                className={`h-[28px] min-w-[30px] px-1 rounded-[7px] font-semibold ${font === f ? 'bg-primary-soft text-primary-strong' : 'text-muted hover:bg-subtle hover:text-ink'}`}>
                <span style={{ fontSize: f === '12' ? 11 : f === '14' ? 13 : 15 }}>{f === '12' ? 'A−' : f === '14' ? 'A' : 'A+'}</span>
              </button>
            ))}
          </div>
          <button type="button" className="btn-icon" onClick={() => setTheme(theme === 'dark' ? 'light' : 'dark')}
            title={theme === 'dark' ? t('layout.themeLight') : t('layout.themeDark')}
            aria-label={theme === 'dark' ? t('layout.themeLight') : t('layout.themeDark')}>
            {theme === 'dark' ? <Sun className="icon-sm" /> : <Moon className="icon-sm" />}
          </button>
        </header>
        <main className="flex-1 min-w-0 overflow-auto">
          <div className="px-3 py-3 md:px-4 md:py-4">
            <ErrorBoundary resetKey={loc.pathname}>
              <Outlet />
            </ErrorBoundary>
          </div>
        </main>
      </div>
      {showLogoutConfirm && (
        <Modal title={t('auth.logoutConfirmTitle')} width="max-w-md" onClose={() => setShowLogoutConfirm(false)}
          footer={<>
            <button type="button" className="btn-secondary btn-sm" onClick={() => setShowLogoutConfirm(false)}>{t('common.cancel')}</button>
            <button type="button" className="btn btn-sm" autoFocus onClick={() => { setShowLogoutConfirm(false); logout(); nav('/login'); }}>
              <LogOut className="icon-sm" />{t('auth.logout')}
            </button>
          </>}>
          <p>{t('auth.logoutConfirmText')}</p>
        </Modal>
      )}
    </div>
  );
}
