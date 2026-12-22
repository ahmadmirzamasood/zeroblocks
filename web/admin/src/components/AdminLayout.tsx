import { useEffect, useState, type ReactNode } from 'react';
import type { UserView } from '../lib/api';
import {
  IconArchive,
  IconDashboard,
  IconExternalLink,
  IconFileText,
  IconImage,
  IconLayers,
  IconMenu,
  IconPalette,
  IconPanelLeft,
  IconPlus,
  IconPuzzle,
  IconSearch,
  IconSettings,
  IconShield,
  IconUpload,
  IconUsers,
  IconWebhook,
} from './Icons';

export interface AdminLayoutProps {
  siteTitle: string;
  siteURL: string;
  user: UserView;
  currentPath: string;
  onNavigate: (path: string) => void;
  onLogout: () => Promise<void>;
  children: ReactNode;
}

interface NavItem {
  label: string;
  path: string;
  icon: ReactNode;
  group: 'workspace' | 'publishing' | 'system';
  adminOnly?: boolean;
  editorOnly?: boolean;
}

const GROUP_LABELS: Record<NavItem['group'], string> = {
  workspace: 'Workspace',
  publishing: 'Publishing',
  system: 'System',
};

export function AdminLayout({
  siteTitle,
  siteURL,
  user,
  currentPath,
  onNavigate,
  onLogout,
  children,
}: AdminLayoutProps) {
  const [collapsed, setCollapsed] = useState(false);
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [newMenuOpen, setNewMenuOpen] = useState(false);
  const [profileMenuOpen, setProfileMenuOpen] = useState(false);
  const [cmdOpen, setCmdOpen] = useState(false);
  const [cmdQuery, setCmdQuery] = useState('');

  const navItems: NavItem[] = [
    { label: 'Dashboard', path: '/', icon: <IconDashboard />, group: 'workspace' },
    { label: 'Posts', path: '/posts', icon: <IconFileText />, group: 'workspace' },
    { label: 'Pages', path: '/pages', icon: <IconLayers />, group: 'workspace', editorOnly: true },
    { label: 'Media', path: '/media', icon: <IconImage />, group: 'workspace' },
    { label: 'Menus', path: '/menus', icon: <IconMenu />, group: 'publishing', editorOnly: true },
    { label: 'Themes', path: '/themes', icon: <IconPalette />, group: 'publishing', editorOnly: true },
    { label: 'Import', path: '/import', icon: <IconUpload />, group: 'publishing', adminOnly: true },
    { label: 'Plugins', path: '/plugins', icon: <IconPuzzle />, group: 'system', adminOnly: true },
    { label: 'Webhooks', path: '/webhooks', icon: <IconWebhook />, group: 'system', adminOnly: true },
    { label: 'Backups', path: '/backups', icon: <IconArchive />, group: 'system', adminOnly: true },
    { label: 'Audit Logs', path: '/audit-logs', icon: <IconShield />, group: 'system', adminOnly: true },
    { label: 'Users', path: '/users', icon: <IconUsers />, group: 'system', adminOnly: true },
    { label: 'Settings', path: '/settings', icon: <IconSettings />, group: 'system', adminOnly: true },
  ];

  const isEditorPlus = user.role === 'admin' || user.role === 'editor';
  const visibleNav = navItems.filter((item) => {
    if (item.adminOnly && user.role !== 'admin') return false;
    if (item.editorOnly && !isEditorPlus) return false;
    return true;
  });

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setCmdOpen((prev) => !prev);
      } else if (e.key === 'Escape') {
        setCmdOpen(false);
        setNewMenuOpen(false);
        setProfileMenuOpen(false);
        setMobileNavOpen(false);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const cmdActions = [
    ...visibleNav.map((n) => ({ label: `Go to ${n.label}`, path: n.path })),
    { label: 'My Profile & Security', path: '/profile' },
  ].filter((a) => a.label.toLowerCase().includes(cmdQuery.trim().toLowerCase()));

  const initials = (user.display_name || user.username).slice(0, 2).toUpperCase();
  const activeNav = visibleNav.find((item) =>
    item.path === '/' ? currentPath === '/' : currentPath.startsWith(item.path),
  );

  function renderNavList(isMobile = false) {
    const groups: NavItem['group'][] = ['workspace', 'publishing', 'system'];
    return groups.map((groupKey) => {
      const groupItems = visibleNav.filter((item) => item.group === groupKey);
      if (groupItems.length === 0) return null;
      return (
        <div key={groupKey} className="space-y-0.5">
          {(!collapsed || isMobile) && (
            <div className="px-2.5 pb-1 pt-2 text-xs font-medium text-slate-400">
              {GROUP_LABELS[groupKey]}
            </div>
          )}
          {groupItems.map((item) => {
            const active =
              item.path === '/'
                ? currentPath === '/'
                : currentPath.startsWith(item.path);
            return (
              <button
                key={item.path}
                type="button"
                aria-current={active ? 'page' : undefined}
                onClick={() => {
                  onNavigate(item.path);
                  if (isMobile) setMobileNavOpen(false);
                }}
                title={collapsed && !isMobile ? item.label : undefined}
                className={`flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-sm font-medium transition-colors duration-150 ${
                  active
                    ? 'bg-slate-900 text-white shadow-[0_1px_2px_0_rgb(15_23_42/0.12)]'
                    : 'text-slate-600 hover:bg-slate-100/80 hover:text-slate-900'
                } ${collapsed && !isMobile ? 'justify-center' : 'justify-start'}`}
              >
                <span className="shrink-0" aria-hidden="true">
                  {item.icon}
                </span>
                {(!collapsed || isMobile) && (
                  <span className="truncate">{item.label}</span>
                )}
              </button>
            );
          })}
        </div>
      );
    });
  }

  return (
    <div className="flex min-h-screen bg-[var(--zb-bg)] text-slate-900">
      <a
        href="#main-content"
        className="sr-only focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-50 focus:rounded-lg focus:bg-slate-900 focus:px-3 focus:py-2 focus:text-xs focus:font-medium focus:text-white"
      >
        Skip to content
      </a>

      {/* Desktop Collapsible Left Sidebar */}
      <aside
        className={`hidden shrink-0 flex-col border-e border-slate-200/90 bg-white transition-[width] duration-200 ease-out motion-reduce:transition-none md:flex ${
          collapsed ? 'w-16' : 'w-60'
        }`}
      >
        <div className="flex h-14 items-center justify-between border-b border-slate-200/80 px-3">
          {!collapsed && (
            <button
              type="button"
              onClick={() => onNavigate('/')}
              className="flex items-center gap-2.5 truncate text-start font-semibold tracking-tight text-slate-900"
            >
              <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-slate-900 text-xs font-bold text-white shadow-xs">
                ZB
              </span>
              <span className="truncate text-sm">{siteTitle || 'ZeroBlocks'}</span>
            </button>
          )}
          <button
            type="button"
            onClick={() => setCollapsed((c) => !c)}
            title={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
            aria-label={collapsed ? 'Expand sidebar' : 'Collapse sidebar'}
            className="rounded-lg p-1.5 text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-900"
          >
            <IconPanelLeft />
          </button>
        </div>

        <nav className="flex-1 space-y-2 overflow-y-auto overscroll-contain p-2.5" aria-label="Primary navigation">
          {renderNavList(false)}
        </nav>

        {!collapsed && (
          <div className="border-t border-slate-200/80 px-3.5 py-3 text-xs text-slate-500">
            ZeroBlocks Studio
          </div>
        )}
      </aside>

      {/* Mobile Drawer Navigation */}
      {mobileNavOpen && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Navigation menu"
          className="fixed inset-0 z-40 flex bg-slate-950/40 backdrop-blur-xs md:hidden"
          onClick={() => setMobileNavOpen(false)}
        >
          <aside
            className="flex h-full w-64 flex-col border-e border-slate-200 bg-white shadow-xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex h-14 items-center justify-between border-b border-slate-200 px-3">
              <span className="flex items-center gap-2 font-semibold text-slate-900">
                <span className="flex h-7 w-7 items-center justify-center rounded-lg bg-slate-900 text-xs font-bold text-white">
                  ZB
                </span>
                <span className="truncate text-sm">{siteTitle || 'ZeroBlocks'}</span>
              </span>
              <button
                type="button"
                aria-label="Close navigation menu"
                onClick={() => setMobileNavOpen(false)}
                className="rounded-lg px-2 py-1 text-xs font-medium text-slate-600 hover:bg-slate-100"
              >
                Close
              </button>
            </div>
            <nav className="flex-1 space-y-2 overflow-y-auto overscroll-contain p-2.5" aria-label="Mobile navigation">
              {renderNavList(true)}
            </nav>
          </aside>
        </div>
      )}

      {/* Main Column */}
      <div className="flex min-w-0 flex-1 flex-col">
        {/* Top Studio Bar */}
        <header className="sticky top-0 z-20 flex h-14 items-center justify-between gap-3 border-b border-slate-200/90 bg-white/90 px-4 backdrop-blur-sm sm:px-6">
          <div className="flex min-w-0 items-center gap-2.5">
            <button
              type="button"
              aria-label="Open navigation menu"
              onClick={() => setMobileNavOpen(true)}
              className="rounded-lg border border-slate-200 bg-white p-1.5 text-slate-600 hover:bg-slate-50 md:hidden"
            >
              <IconPanelLeft />
            </button>

            {activeNav && (
              <span className="hidden text-xs font-medium text-slate-500 lg:inline">
                {GROUP_LABELS[activeNav.group]} /{' '}
                <span className="text-slate-900">{activeNav.label}</span>
              </span>
            )}

            {/* + New dropdown */}
            <div className="relative">
              <button
                type="button"
                aria-expanded={newMenuOpen}
                aria-haspopup="menu"
                onClick={() => {
                  setNewMenuOpen((o) => !o);
                  setProfileMenuOpen(false);
                }}
                className="zb-btn-primary px-3 py-1.5"
              >
                <IconPlus className="h-3.5 w-3.5" aria-hidden="true" />
                <span>New</span>
              </button>
              {newMenuOpen && (
                <div
                  role="menu"
                  className="absolute start-0 mt-1.5 w-44 rounded-xl border border-slate-200 bg-white p-1 shadow-lg"
                >
                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      setNewMenuOpen(false);
                      onNavigate('/posts/new');
                    }}
                    className="flex w-full items-center justify-between rounded-lg px-3 py-2 text-start text-xs text-slate-700 hover:bg-slate-100"
                  >
                    <span>New Post</span>
                  </button>
                  {isEditorPlus && (
                    <button
                      type="button"
                      role="menuitem"
                      onClick={() => {
                        setNewMenuOpen(false);
                        onNavigate('/pages/new');
                      }}
                      className="flex w-full items-center justify-between rounded-lg px-3 py-2 text-start text-xs text-slate-700 hover:bg-slate-100"
                    >
                      <span>New Page</span>
                    </button>
                  )}
                  {user.role === 'admin' && (
                    <button
                      type="button"
                      role="menuitem"
                      onClick={() => {
                        setNewMenuOpen(false);
                        onNavigate('/users');
                      }}
                      className="flex w-full items-center justify-between rounded-lg px-3 py-2 text-start text-xs text-slate-700 hover:bg-slate-100"
                    >
                      <span>New User</span>
                    </button>
                  )}
                </div>
              )}
            </div>

            <a
              href={siteURL || '/'}
              target="_blank"
              rel="noreferrer"
              className="zb-btn-secondary"
            >
              <span>Visit Site</span>
              <IconExternalLink className="h-3.5 w-3.5 text-slate-400" aria-hidden="true" />
            </a>
          </div>

          <div className="flex items-center gap-2">
            {/* Cmd+K Quick Jump */}
            <button
              type="button"
              onClick={() => setCmdOpen(true)}
              aria-label="Quick Jump command palette"
              className="inline-flex items-center gap-2 rounded-lg border border-slate-200 bg-slate-50/80 px-2.5 py-1.5 text-xs text-slate-600 transition-colors hover:border-slate-300 hover:bg-slate-100 hover:text-slate-900"
            >
              <IconSearch className="h-3.5 w-3.5 text-slate-400" aria-hidden="true" />
              <span className="hidden sm:inline">Quick Jump…</span>
              <kbd className="rounded border border-slate-200 bg-white px-1.5 py-0.5 font-mono text-xs text-slate-500">
                ⌘K
              </kbd>
            </button>

            {/* Profile menu */}
            <div className="relative">
              <button
                type="button"
                aria-expanded={profileMenuOpen}
                aria-haspopup="menu"
                aria-label="Account menu"
                onClick={() => {
                  setProfileMenuOpen((o) => !o);
                  setNewMenuOpen(false);
                }}
                className="flex items-center gap-2 rounded-lg border border-slate-200 bg-white px-2 py-1 text-xs font-medium text-slate-700 transition-colors hover:border-slate-300 hover:bg-slate-50"
              >
                <span className="flex h-6 w-6 items-center justify-center rounded-full bg-slate-900 text-xs font-semibold text-white">
                  {initials}
                </span>
                <span className="hidden max-w-28 truncate sm:inline">
                  {user.display_name || user.username}
                </span>
              </button>
              {profileMenuOpen && (
                <div
                  role="menu"
                  className="absolute end-0 mt-1.5 w-56 rounded-xl border border-slate-200 bg-white p-1.5 shadow-lg"
                >
                  <div className="border-b border-slate-100 px-2.5 py-2">
                    <div className="truncate text-xs font-semibold text-slate-900">
                      {user.display_name || user.username}
                    </div>
                    <div className="truncate text-xs text-slate-500">{user.email}</div>
                    <span className="mt-1.5 inline-block rounded-md bg-slate-100 px-1.5 py-0.5 text-xs font-medium capitalize text-slate-700">
                      {user.role}
                    </span>
                  </div>
                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      setProfileMenuOpen(false);
                      onNavigate('/profile');
                    }}
                    className="mt-1 block w-full rounded-lg px-2.5 py-1.5 text-start text-xs text-slate-700 hover:bg-slate-100"
                  >
                    Profile & Security
                  </button>
                  <button
                    type="button"
                    role="menuitem"
                    onClick={() => {
                      setProfileMenuOpen(false);
                      void onLogout();
                    }}
                    className="block w-full rounded-lg px-2.5 py-1.5 text-start text-xs text-rose-600 hover:bg-rose-50"
                  >
                    Sign Out
                  </button>
                </div>
              )}
            </div>
          </div>
        </header>

        <main id="main-content" className="mx-auto w-full max-w-6xl flex-1 p-4 sm:p-6">
          {children}
        </main>
      </div>

      {/* Cmd+K Command Palette */}
      {cmdOpen && (
        <div
          role="dialog"
          aria-modal="true"
          aria-label="Quick Jump command palette"
          className="fixed inset-0 z-50 flex items-start justify-center bg-slate-950/40 px-4 pt-24 backdrop-blur-xs"
          onClick={() => setCmdOpen(false)}
        >
          <div
            className="w-full max-w-lg overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center gap-2 border-b border-slate-200 px-4 py-3">
              <IconSearch className="h-4 w-4 text-slate-400" aria-hidden="true" />
              <input
                type="text"
                autoFocus
                aria-label="Jump to a section"
                value={cmdQuery}
                onChange={(e) => setCmdQuery(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && cmdActions[0]) {
                    setCmdOpen(false);
                    setCmdQuery('');
                    onNavigate(cmdActions[0].path);
                  }
                }}
                placeholder="Jump to a section…"
                className="w-full rounded bg-transparent px-1 py-0.5 text-sm text-slate-900 placeholder:text-slate-400 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900"
              />
              <kbd className="rounded border border-slate-200 bg-slate-50 px-1.5 py-0.5 font-mono text-xs text-slate-500">
                ESC
              </kbd>
            </div>
            <div className="max-h-72 overflow-y-auto overscroll-contain p-2">
              {cmdActions.length === 0 ? (
                <p className="px-3 py-6 text-center text-xs text-slate-500">
                  No matching commands.
                </p>
              ) : (
                cmdActions.map((action) => (
                  <button
                    key={action.path}
                    type="button"
                    onClick={() => {
                      setCmdOpen(false);
                      setCmdQuery('');
                      onNavigate(action.path);
                    }}
                    className="flex w-full items-center justify-between rounded-lg px-3 py-2 text-start text-sm text-slate-700 hover:bg-slate-100"
                  >
                    <span>{action.label}</span>
                    <span className="font-mono text-xs text-slate-400">{action.path}</span>
                  </button>
                ))
              )}
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
