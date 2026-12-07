import { Suspense, useEffect, useState, type ReactNode } from 'react';
import { Outlet, NavLink, useNavigate, Link } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { BookOpen, Users, Hash, UserCog, User, LogOut, Languages, Menu, X, Bell, Home } from 'lucide-react';
import { useAuthStore, useCan, useFeatures } from '../store';
import api from '../api';
import { APP_ROUTES, API_ROUTES } from '../constants/routes';
import { featureNav } from '../features/registry';
import type { NavItem, NavSection } from '../features/types';
import { useNotificationCount } from '../hooks/useNotifications';
import { cn } from '../lib/cn';
import { Spinner } from '../ui';

const navLinkClass = ({ isActive }: { isActive: boolean }) =>
  cn(
    'flex items-center gap-3 px-3 py-2 text-sm transition-colors rounded-md mx-2',
    isActive ? 'bg-violet-600 text-white font-medium' : 'text-slate-400 hover:bg-slate-700 hover:text-slate-100',
  );

const coreNav: NavItem[] = [
  { to: APP_ROUTES.JOURNAL, label: 'timeline', ns: 'translation', icon: <BookOpen size={17} />, section: 'overview', order: 10 },
  { to: APP_ROUTES.PERSONS, label: 'persons', ns: 'translation', icon: <Users size={17} />, section: 'records', order: 50 },
  { to: APP_ROUTES.HASHTAGS, label: 'hashtags', ns: 'translation', icon: <Hash size={17} />, section: 'records', order: 60 },
  { to: APP_ROUTES.FAMILY, label: 'nav', ns: 'family', icon: <Home size={17} />, section: 'settings', order: 10 },
  { to: APP_ROUTES.PROFILE, label: 'profile', ns: 'translation', icon: <User size={17} />, section: 'settings', order: 20 },
];

const sections: NavSection[] = ['overview', 'organize', 'care', 'records', 'settings'];

const Brand = () => (
  <div className="flex flex-col gap-0" style={{ fontFamily: 'var(--font-display)' }}>
    <span className="text-[10px] font-medium tracking-[0.35em] uppercase text-violet-400 ml-[6px] mb-[-2px]">Family</span>
    <span className="text-4xl font-bold text-white leading-none" style={{ letterSpacing: '-0.02em' }}>
      Journal
    </span>
  </div>
);

const NavLabel = ({ item }: { item: NavItem }) => {
  const { t } = useTranslation(item.ns);
  return <span className="truncate">{t(item.label)}</span>;
};

const NavLinks = ({ onNavigate }: { onNavigate?: () => void }) => {
  const { t } = useTranslation();
  const can = useCan();
  const user = useAuthStore((s) => s.user);
  const items = [...coreNav, ...featureNav].filter((i) => !i.cap || can(i.cap));
  if (user?.role === 'admin') {
    items.push({ to: APP_ROUTES.ADMIN, label: 'admin', ns: 'translation', icon: <UserCog size={17} />, section: 'settings', order: 90 });
  }
  return (
    <div className="flex flex-col py-2 gap-0.5">
      {sections.map((section) => {
        const list = items.filter((i) => i.section === section).sort((a, b) => (a.order ?? 50) - (b.order ?? 50));
        if (list.length === 0) return null;
        return (
          <div key={section} className="mb-2">
            {section !== 'overview' && (
              <div className="px-5 pt-2 pb-1 text-[10px] font-semibold uppercase tracking-widest text-slate-500">{t(`nav_section_${section}`)}</div>
            )}
            {list.map((item) => (
              <NavLink key={item.to} to={item.to} end={item.to === '/'} className={navLinkClass} onClick={onNavigate}>
                {item.icon}
                <NavLabel item={item} />
              </NavLink>
            ))}
          </div>
        );
      })}
    </div>
  );
};

const BellLink = ({ className, onNavigate }: { className?: string; onNavigate?: () => void }) => {
  const { t } = useTranslation();
  const count = useNotificationCount();
  return (
    <Link to={APP_ROUTES.NOTIFICATIONS} onClick={onNavigate} className={cn('relative p-2 rounded-md text-slate-300 hover:text-white hover:bg-slate-700 transition-colors', className)} aria-label={t('notifications')}>
      <Bell size={20} />
      {count > 0 && (
        <span className="absolute -top-0.5 -right-0.5 min-w-[18px] h-[18px] px-1 rounded-full bg-rose-500 text-white text-[10px] font-semibold flex items-center justify-center">
          {count > 99 ? '99+' : count}
        </span>
      )}
    </Link>
  );
};

const BottomActions = ({ onLogout, onToggleLanguage }: { onLogout: () => void; onToggleLanguage: () => void }) => {
  const { t, i18n } = useTranslation();
  const btn = 'flex items-center gap-3 px-3 py-2 text-sm text-slate-400 hover:bg-slate-700 hover:text-slate-100 transition-colors rounded-md mx-2';
  return (
    <div className="flex flex-col border-t border-slate-700 py-2 gap-0.5">
      <button onClick={onToggleLanguage} className={btn}>
        <Languages size={17} />
        <span>{i18n.language === 'de' ? 'Deutsch' : 'English'}</span>
      </button>
      <button onClick={onLogout} className={btn}>
        <LogOut size={17} />
        <span>{t('logout')}</span>
      </button>
    </div>
  );
};

const SidebarHeader = ({ children }: { children?: ReactNode }) => {
  const family = useAuthStore((s) => s.user?.family);
  return (
    <div className="px-5 pt-6 pb-4 border-b-2 border-violet-600 flex-shrink-0 bg-slate-900/60">
      <div className="flex items-start justify-between gap-2">
        <Link to={APP_ROUTES.ROOT} className="block">
          <Brand />
        </Link>
        {children}
      </div>
      {family && <div className="mt-2 text-xs text-slate-400 truncate">{family.name}</div>}
    </div>
  );
};

export const Layout = () => {
  const { i18n } = useTranslation();
  const navigate = useNavigate();
  const { user, setUser } = useAuthStore();
  const loadFeatures = useFeatures((s) => s.load);
  const [drawerOpen, setDrawerOpen] = useState(false);

  useEffect(() => {
    void loadFeatures();
  }, [loadFeatures]);

  // Use the language saved in the profile.
  useEffect(() => {
    if (user?.locale && user.locale !== i18n.language) {
      void i18n.changeLanguage(user.locale);
    }
    // only when the stored preference changes
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [user?.locale]);

  const handleLogout = async () => {
    try {
      await api.post(API_ROUTES.AUTH_LOGOUT);
    } catch (err) {
      // 401: the session has already ended. Any other failure keeps the session valid,
      // so the user stays logged in and can try again.
      const status = (err as { response?: { status?: number } } | null)?.response?.status;
      if (status !== 401) {
        window.alert(i18n.t('logout_failed'));
        return;
      }
    }
    setUser(null);
    navigate(APP_ROUTES.AUTH_LOGIN);
  };

  const toggleLanguage = async () => {
    const next = i18n.language === 'de' ? 'en' : 'de';
    await i18n.changeLanguage(next);
    try {
      const res = await api.put(API_ROUTES.AUTH_PROFILE, { locale: next });
      if (user) setUser({ ...user, ...res.data });
    } catch {
      /* language still changes locally */
    }
  };

  return (
    <div className="min-h-screen flex flex-col md:flex-row bg-slate-50">
      {/* Mobile top bar */}
      <div className="md:hidden sticky top-0 z-30 flex items-center justify-between bg-slate-800 px-4 py-3 flex-shrink-0">
        <Link to={APP_ROUTES.ROOT} className="block">
          <Brand />
        </Link>
        <div className="flex items-center gap-1">
          <BellLink />
          <button onClick={() => setDrawerOpen(true)} className="p-2 text-slate-300 hover:text-violet-400 rounded transition-colors" aria-label="Open menu">
            <Menu size={24} />
          </button>
        </div>
      </div>

      {/* Mobile drawer */}
      <div className="md:hidden">
        <div
          onClick={() => setDrawerOpen(false)}
          className={cn('fixed inset-0 z-40 bg-black/50 transition-opacity duration-300', drawerOpen ? 'opacity-100 pointer-events-auto' : 'opacity-0 pointer-events-none')}
          aria-hidden="true"
        />
        <div
          className={cn(
            'fixed inset-y-0 left-0 z-50 w-72 bg-slate-800 text-slate-300 flex flex-col shadow-2xl transition-transform duration-300 ease-in-out',
            drawerOpen ? 'translate-x-0' : '-translate-x-full',
          )}
        >
          <SidebarHeader>
            <button onClick={() => setDrawerOpen(false)} className="p-1.5 text-slate-400 hover:text-violet-400 rounded transition-colors" aria-label="Close menu">
              <X size={22} />
            </button>
          </SidebarHeader>
          <div className="flex-1 overflow-y-auto">
            <NavLinks onNavigate={() => setDrawerOpen(false)} />
          </div>
          <BottomActions onLogout={handleLogout} onToggleLanguage={toggleLanguage} />
        </div>
      </div>

      {/* Desktop sidebar */}
      <nav className="hidden md:flex sticky top-0 h-screen bg-slate-800 text-slate-300 md:w-[var(--sidebar-width)] flex-shrink-0 flex-col">
        <SidebarHeader>
          <BellLink />
        </SidebarHeader>
        <div className="flex-1 overflow-y-auto">
          <NavLinks />
        </div>
        <BottomActions onLogout={handleLogout} onToggleLanguage={toggleLanguage} />
      </nav>

      <main className="flex-1 min-w-0 p-4 md:p-8">
        <Suspense fallback={<Spinner />}>
          <Outlet />
        </Suspense>
      </main>
    </div>
  );
};
