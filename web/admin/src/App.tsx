import { useCallback, useEffect, useState } from 'react';
import { AdminLayout } from './components/AdminLayout';
import {
  getMe,
  getSetupStatus,
  logout,
  type AuthResponse,
  type UserView,
} from './lib/api';
import { AuditLogsPage } from './pages/AuditLogsPage';
import { BackupsPage } from './pages/BackupsPage';
import { ContentEditorPage } from './pages/ContentEditorPage';
import { ContentListPage } from './pages/ContentListPage';
import { DashboardPage } from './pages/DashboardPage';
import { ImportPage } from './pages/ImportPage';
import { LoginPage } from './pages/LoginPage';
import { MediaLibraryPage } from './pages/MediaLibraryPage';
import { MenusPage } from './pages/MenusPage';
import { PluginsPage } from './pages/PluginsPage';
import { ProfilePage } from './pages/ProfilePage';
import { SettingsPage } from './pages/SettingsPage';
import { SetupWizardPage } from './pages/SetupWizardPage';
import { ThemesPage } from './pages/ThemesPage';
import { UsersPage } from './pages/UsersPage';
import { WebhooksPage } from './pages/WebhooksPage';

type BootState = 'loading' | 'setup' | 'unauthenticated' | 'authenticated';

function normalizePath(pathname: string): string {
  if (!pathname || pathname === '/admin' || pathname === '/admin/') {
    return '/';
  }
  return pathname.startsWith('/admin/')
    ? pathname.slice('/admin'.length)
    : pathname;
}

function toBrowserPath(routePath: string): string {
  const norm = normalizePath(routePath);
  if (window.location.pathname.startsWith('/admin')) {
    return norm === '/' ? '/admin/' : `/admin${norm}`;
  }
  return norm;
}

/** Full page load, so the login page gets current site settings and the matching security policy. */
function loadLoginPage() {
  window.location.assign(toBrowserPath('/login'));
}

export function App() {
  const [bootState, setBootState] = useState<BootState>('loading');
  const [user, setUser] = useState<UserView | null>(null);
  const [totpSetupRequired, setTotpSetupRequired] = useState(false);
  const [siteTitle, setSiteTitle] = useState('ZeroBlocks');
  const [siteURL, setSiteURL] = useState('');
  const [turnstileEnabled, setTurnstileEnabled] = useState(false);
  const [turnstileSiteKey, setTurnstileSiteKey] = useState('');
  const [currentPath, setCurrentPath] = useState(() =>
    normalizePath(window.location.pathname),
  );

  const navigate = useCallback((path: string, replace = false) => {
    const next = normalizePath(path);
    const browserPath = toBrowserPath(next);
    if (replace) {
      window.history.replaceState(null, '', browserPath);
    } else if (window.location.pathname !== browserPath) {
      window.history.pushState(null, '', browserPath);
    }
    setCurrentPath(next);
  }, []);

  useEffect(() => {
    const onPopState = () => {
      setCurrentPath(normalizePath(window.location.pathname));
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  useEffect(() => {
    const controller = new AbortController();

    async function bootstrap() {
      try {
        const status = await getSetupStatus(controller.signal);
        setSiteTitle(status.site_title || 'ZeroBlocks');
        setSiteURL(status.site_url || '');
        setTurnstileEnabled(Boolean(status.turnstile_enabled));
        setTurnstileSiteKey(status.turnstile_site_key || '');

        if (status.needs_setup) {
          setBootState('setup');
          navigate('/setup', true);
          return;
        }

        try {
          const me = await getMe(controller.signal);
          setUser(me.user);
          setTotpSetupRequired(Boolean(me.totp_setup_required));
          setBootState('authenticated');
          const p = normalizePath(window.location.pathname);
          if (p === '/setup' || p === '/login') {
            navigate('/', true);
          }
        } catch {
          setBootState('unauthenticated');
          navigate('/login', true);
        }
      } catch {
        if (!controller.signal.aborted) {
          setBootState('unauthenticated');
        }
      }
    }

    void bootstrap();
    return () => controller.abort();
  }, [navigate]);

  function handleAuthSuccess(auth: AuthResponse) {
    setUser(auth.user);
    setTotpSetupRequired(Boolean(auth.totp_setup_required));
    setBootState('authenticated');
    navigate('/', true);
  }

  function handleSetupComplete(
    auth: AuthResponse,
    nextTitle: string,
    nextURL: string,
  ) {
    setSiteTitle(nextTitle);
    setSiteURL(nextURL);
    setUser(auth.user);
    setBootState('authenticated');
    navigate('/', true);
  }

  async function handleLogout() {
    try {
      await logout();
    } finally {
      loadLoginPage();
    }
  }

  if (bootState === 'loading') {
    return (
      <main className="flex min-h-screen items-center justify-center bg-slate-50 text-sm text-slate-500">
        Loading ZeroBlocks...
      </main>
    );
  }

  if (bootState === 'setup') {
    return (
      <SetupWizardPage
        onComplete={handleSetupComplete}
        onRestored={loadLoginPage}
      />
    );
  }

  if (bootState === 'unauthenticated' || !user) {
    return (
      <LoginPage
        siteTitle={siteTitle}
        turnstileEnabled={turnstileEnabled}
        turnstileSiteKey={turnstileSiteKey}
        onSuccess={handleAuthSuccess}
      />
    );
  }

  function renderPage() {
    if (!user) return null;

    if (totpSetupRequired) {
      return (
        <ProfilePage
          key="enroll"
          user={user}
          totpSetupRequired
          onUserUpdated={(updated) => {
            setUser(updated);
            if (updated.totp_enabled) setTotpSetupRequired(false);
          }}
        />
      );
    }

    switch (currentPath) {
      case '/':
        return (
          <DashboardPage
            user={user}
            siteTitle={siteTitle}
            onNavigate={navigate}
          />
        );
      case '/profile':
        return <ProfilePage user={user} onUserUpdated={setUser} />;
      case '/users':
        if (user.role !== 'admin') {
          return <AccessDenied />;
        }
        return <UsersPage currentUser={user} />;
      case '/settings':
        if (user.role !== 'admin') {
          return <AccessDenied />;
        }
        return (
          <SettingsPage
            onSiteMetaUpdated={(title, url) => {
              setSiteTitle(title);
              setSiteURL(url);
            }}
          />
        );
      case '/posts':
        if (user.role === 'subscriber') return <AccessDenied />;
        return <ContentListPage type="post" user={user} onNavigate={navigate} />;
      case '/pages':
        if (user.role !== 'admin' && user.role !== 'editor') return <AccessDenied />;
        return <ContentListPage type="page" user={user} onNavigate={navigate} />;
      case '/media':
        if (user.role === 'subscriber') return <AccessDenied />;
        return <MediaLibraryPage user={user} />;
      case '/menus':
        if (user.role !== 'admin' && user.role !== 'editor') return <AccessDenied />;
        return <MenusPage />;
      case '/themes':
        if (user.role !== 'admin' && user.role !== 'editor') return <AccessDenied />;
        return <ThemesPage user={user} />;
      case '/import':
        if (user.role !== 'admin') return <AccessDenied />;
        return <ImportPage />;
      case '/plugins':
        if (user.role !== 'admin') return <AccessDenied />;
        return <PluginsPage />;
      case '/webhooks':
        if (user.role !== 'admin') return <AccessDenied />;
        return <WebhooksPage />;
      case '/backups':
        if (user.role !== 'admin') return <AccessDenied />;
        return <BackupsPage />;
      case '/audit-logs':
        if (user.role !== 'admin') return <AccessDenied />;
        return <AuditLogsPage />;
      default:
        if (currentPath.startsWith('/posts/')) {
          if (user.role === 'subscriber') return <AccessDenied />;
          const id = currentPath.slice('/posts/'.length);
          return <ContentEditorPage type="post" contentId={id} user={user} onNavigate={navigate} />;
        }
        if (currentPath.startsWith('/pages/')) {
          if (user.role !== 'admin' && user.role !== 'editor') return <AccessDenied />;
          const id = currentPath.slice('/pages/'.length);
          return <ContentEditorPage type="page" contentId={id} user={user} onNavigate={navigate} />;
        }
        return (
          <DashboardPage
            user={user}
            siteTitle={siteTitle}
            onNavigate={navigate}
          />
        );
    }
  }

  return (
    <AdminLayout
      siteTitle={siteTitle}
      siteURL={siteURL}
      user={user}
      currentPath={currentPath}
      onNavigate={navigate}
      onLogout={handleLogout}
    >
      {renderPage()}
    </AdminLayout>
  );
}

function AccessDenied() {
  return (
    <div className="rounded-2xl border border-rose-200 bg-rose-50 p-6 text-sm text-rose-700">
      Administrator privileges are required to view this page.
    </div>
  );
}
