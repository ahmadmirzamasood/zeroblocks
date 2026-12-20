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
  adminOnly?: boolean;
  editorOnly?: boolean;
  badge?: string;
}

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
  const [newMenuOpen, setNewMenuOpen] = useState(false);
  const [profileMenuOpen, setProfileMenuOpen] = useState(false);
  const [cmdOpen, setCmdOpen] = useState(false);
  const [cmdQuery, setCmdQuery] = useState('');

  const navItems: NavItem[] = [
    { label: 'Dashboard', path: '/', icon: <IconDashboard /> },
    { label: 'Posts', path: '/posts', icon: <IconFileText /> },
    { label: 'Pages', path: '/pages', icon: <IconLayers />, editorOnly: true },
    { label: 'Media', path: '/media', icon: <IconImage /> },
    { label: 'Menus', path: '/menus', icon: <IconMenu />, editorOnly: true },
    { label: 'Themes', path: '/themes', icon: <IconPalette />, editorOnly: true },
    { label: 'Import', path: '/import', icon: <IconUpload />, adminOnly: true },
    { label: 'Plugins', path: '/plugins', icon: <IconPuzzle />, adminOnly: true },
    { label: 'Webhooks', path: '/webhooks', icon: <IconWebhook />, adminOnly: true },
    { label: 'Backups', path: '/backups', icon: <IconArchive />, adminOnly: true },
    { label: 'Audit Logs', path: '/audit-logs', icon: <IconShield />, adminOnly: true },
    { label: 'Users', path: '/users', icon: <IconUsers />, adminOnly: true },
    { label: 'Settings', path: '/settings', icon: <IconSettings />, adminOnly: true },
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

  return (
    <div className="flex min-h-screen bg-slate-50 text-slate-900">
      {/* Collapsible Left Sidebar */}
      <aside
        className={`flex flex-col border-r border-slate-200 bg-white transition-all duration-200 ${
          collapsed ? 'w-16' : 'w-60'
        }`}
      >
        <div className="flex h-14 items-center justify-between border-b border-slate-200 px-3">
          {!collapsed && (
            <button
              type="button"
              onClick={() => onNavigate('/')}
              className="flex items-center gap-2 truncate text-left font-semibold tracking-tight text-slate-900"
            >
              <span className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-slate-900 text-xs font-bold text-white">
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
            className="rounded-lg p-1.5 text-slate-500 hover:bg-slate-100 hover:text-slate-900"
          >
            <IconPanelLeft />
          </button>
        </div>

        <nav className="flex-1 space-y-1 p-2" aria-label="Primary navigation">
          {visibleNav.map((item) => {
            const active =
              item.path === '/'
                ? currentPath === '/'
                : currentPath.startsWith(item.path);
            return (
              <button
                key={item.path}
                type="button"
                onClick={() => onNavigate(item.path)}
                title={collapsed ? item.label : undefined}
                className={`flex w-full items-center gap-2.5 rounded-lg px-2.5 py-2 text-sm font-medium transition-colors ${
                  active
                    ? 'bg-slate-900 text-white'
                    : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900'
                } ${collapsed ? 'justify-center' : 'justify-between'}`}
              >
                <span className="flex items-center gap-2.5 truncate">
                  <span className="shrink-0">{item.icon}</span>
                  {!collapsed && <span className="truncate">{item.label}</span>}
                </span>
                {!collapsed && item.badge && (
                  <span
                    className={`rounded px-1.5 py-0.5 text-[10px] font-semibold ${
                      active
                        ? 'bg-slate-700 text-slate-200'
                        : 'bg-slate-100 text-slate-500'
                    }`}
                  >
                    {item.badge}
                  </span>
                )}
              </button>
            );
          })}
        </nav>

        {!collapsed && (
          <div className="border-t border-slate-200 p-3 text-xs text-slate-500">
            ZeroBlocks CMS • Phase 5
          </div>
        )}
      </aside>

      {/* Main Column */}
      <div className="flex min-w-0 flex-1 flex-col">
        {/* Top Quick-Action Bar */}
        <header className="sticky top-0 z-20 flex h-14 items-center justify-between gap-3 border-b border-slate-200 bg-white/95 px-4 backdrop-blur">
          <div className="flex items-center gap-2">
            {/* + New dropdown */}
            <div className="relative">
              <button
                type="button"
                onClick={() => {
                  setNewMenuOpen((o) => !o);
                  setProfileMenuOpen(false);
                }}
                className="inline-flex items-center gap-1.5 rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800"
              >
                <IconPlus className="h-3.5 w-3.5" />
                <span>New</span>
              </button>
              {newMenuOpen && (
                <div className="absolute left-0 mt-1.5 w-44 rounded-xl border border-slate-200 bg-white p-1 shadow-lg">
                  <button
                    type="button"
                    onClick={() => {
                      setNewMenuOpen(false);
                      onNavigate('/posts/new');
                    }}
                    className="flex w-full items-center justify-between rounded-lg px-3 py-2 text-left text-xs text-slate-700 hover:bg-slate-100"
                  >
                    <span>New Post</span>
                  </button>
                  {isEditorPlus && (
                    <button
                      type="button"
                      onClick={() => {
                        setNewMenuOpen(false);
                        onNavigate('/pages/new');
                      }}
                      className="flex w-full items-center justify-between rounded-lg px-3 py-2 text-left text-xs text-slate-700 hover:bg-slate-100"
                    >
                      <span>New Page</span>
                    </button>
                  )}
                  {user.role === 'admin' && (
                    <button
                      type="button"
                      onClick={() => {
                        setNewMenuOpen(false);
                        onNavigate('/users');
                      }}
                      className="flex w-full items-center justify-between rounded-lg px-3 py-2 text-left text-xs text-slate-700 hover:bg-slate-100"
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
              className="inline-flex items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
            >
              <span>Visit Site</span>
              <IconExternalLink className="h-3.5 w-3.5 text-slate-400" />
            </a>
          </div>

          <div className="flex items-center gap-2">
            {/* Cmd+K stub */}
            <button
              type="button"
              onClick={() => setCmdOpen(true)}
              className="inline-flex items-center gap-2 rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs text-slate-500 hover:bg-slate-100 hover:text-slate-700"
            >
              <IconSearch className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">Quick Jump...</span>
              <kbd className="rounded border border-slate-300 bg-white px-1.5 py-0.5 font-mono text-[10px] text-slate-600">
                ⌘K
              </kbd>
            </button>

            {/* Profile menu */}
            <div className="relative">
              <button
                type="button"
                onClick={() => {
                  setProfileMenuOpen((o) => !o);
                  setNewMenuOpen(false);
                }}
                className="flex items-center gap-2 rounded-lg border border-slate-200 bg-white px-2 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50"
              >
                <span className="flex h-6 w-6 items-center justify-center rounded-full bg-slate-900 text-[11px] font-semibold text-white">
                  {initials}
                </span>
                <span className="hidden max-w-28 truncate sm:inline">
                  {user.display_name || user.username}
                </span>
              </button>
              {profileMenuOpen && (
                <div className="absolute right-0 mt-1.5 w-52 rounded-xl border border-slate-200 bg-white p-1.5 shadow-lg">
                  <div className="border-b border-slate-100 px-2.5 py-2">
                    <div className="truncate text-xs font-semibold text-slate-900">
                      {user.display_name || user.username}
                    </div>
                    <div className="truncate text-[11px] text-slate-500">{user.email}</div>
                    <span className="mt-1 inline-block rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium uppercase text-slate-600">
                      {user.role}
                    </span>
                  </div>
                  <button
                    type="button"
                    onClick={() => {
                      setProfileMenuOpen(false);
                      onNavigate('/profile');
                    }}
                    className="mt-1 block w-full rounded-lg px-2.5 py-1.5 text-left text-xs text-slate-700 hover:bg-slate-100"
                  >
                    Profile & Security
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      setProfileMenuOpen(false);
                      void onLogout();
                    }}
                    className="block w-full rounded-lg px-2.5 py-1.5 text-left text-xs text-rose-600 hover:bg-rose-50"
                  >
                    Sign Out
                  </button>
                </div>
              )}
            </div>
          </div>
        </header>

        <main className="mx-auto w-full max-w-6xl flex-1 p-6">{children}</main>
      </div>

      {/* Cmd+K Command Palette Stub */}
      {cmdOpen && (
        <div
          className="fixed inset-0 z-50 flex items-start justify-center bg-slate-900/40 px-4 pt-24 backdrop-blur-xs"
          onClick={() => setCmdOpen(false)}
        >
          <div
            className="w-full max-w-lg overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-2xl"
            onClick={(e) => e.stopPropagation()}
          >
            <div className="flex items-center gap-2 border-b border-slate-200 px-4 py-3">
              <IconSearch className="h-4 w-4 text-slate-400" />
              <input
                type="text"
                autoFocus
                value={cmdQuery}
                onChange={(e) => setCmdQuery(e.target.value)}
                placeholder="Jump to a section..."
                className="w-full bg-transparent text-sm text-slate-900 outline-none placeholder:text-slate-400"
              />
              <kbd className="rounded border border-slate-200 bg-slate-50 px-1.5 py-0.5 font-mono text-[10px] text-slate-500">
                ESC
              </kbd>
            </div>
            <div className="max-h-72 overflow-y-auto p-2">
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
                    className="flex w-full items-center justify-between rounded-lg px-3 py-2 text-left text-sm text-slate-700 hover:bg-slate-100"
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
