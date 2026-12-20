import { useEffect, useState } from 'react';
import { getHealth, type HealthResponse, type UserView } from '../lib/api';

interface DashboardPageProps {
  user: UserView;
  siteTitle: string;
  onNavigate: (path: string) => void;
}

export function DashboardPage({ user, siteTitle, onNavigate }: DashboardPageProps) {
  const [health, setHealth] = useState<HealthResponse | null>(null);

  useEffect(() => {
    const controller = new AbortController();
    getHealth(controller.signal)
      .then(setHealth)
      .catch(() => {
        // Ignore transient health errors in dashboard card.
      });
    return () => controller.abort();
  }, []);

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight text-slate-900">
          Dashboard
        </h1>
        <p className="mt-1 text-sm text-slate-600">
          Welcome back, {user.display_name || user.username}. Managing{' '}
          <span className="font-medium text-slate-900">{siteTitle}</span>.
        </p>
      </div>

      <div className="grid gap-4 sm:grid-cols-3">
        <div className="rounded-2xl border border-slate-200 bg-white p-5">
          <div className="text-xs font-semibold tracking-wider text-slate-500 uppercase">
            System Health
          </div>
          <div className="mt-2 flex items-baseline justify-between">
            <span className="text-lg font-semibold text-emerald-700">
              {health ? health.status.toUpperCase() : 'Checking...'}
            </span>
            <span className="font-mono text-xs text-slate-500">
              {health?.version ?? '—'}
            </span>
          </div>
        </div>

        <div className="rounded-2xl border border-slate-200 bg-white p-5">
          <div className="text-xs font-semibold tracking-wider text-slate-500 uppercase">
            Active Role
          </div>
          <div className="mt-2 flex items-baseline justify-between">
            <span className="text-lg font-semibold capitalize text-slate-900">
              {user.role}
            </span>
            <span className="text-xs text-slate-500">
              2FA: {user.totp_enabled ? 'Enabled' : 'Off'}
            </span>
          </div>
        </div>

        <div className="rounded-2xl border border-slate-200 bg-white p-5">
          <div className="text-xs font-semibold tracking-wider text-slate-500 uppercase">
            Foundation
          </div>
          <div className="mt-2 text-lg font-semibold text-slate-900">
            Phase 1 Ready
          </div>
          <p className="mt-0.5 text-xs text-slate-500">
            SQLite WAL • Auth • RBAC • Settings
          </p>
        </div>
      </div>

      <section className="rounded-2xl border border-slate-200 bg-white p-6">
        <h2 className="text-sm font-semibold text-slate-900">Quick Actions</h2>
        <div className="mt-4 grid gap-3 sm:grid-cols-3">
          <button
            type="button"
            onClick={() => onNavigate('/profile')}
            className="rounded-xl border border-slate-200 p-4 text-left transition-colors hover:border-slate-300 hover:bg-slate-50"
          >
            <div className="text-sm font-semibold text-slate-900">
              Profile & Security
            </div>
            <p className="mt-1 text-xs text-slate-500">
              Update bio, password, TOTP 2FA, active sessions, and API tokens.
            </p>
          </button>

          {user.role === 'admin' && (
            <>
              <button
                type="button"
                onClick={() => onNavigate('/users')}
                className="rounded-xl border border-slate-200 p-4 text-left transition-colors hover:border-slate-300 hover:bg-slate-50"
              >
                <div className="text-sm font-semibold text-slate-900">
                  Manage Users
                </div>
                <p className="mt-1 text-xs text-slate-500">
                  Invite team members and assign 5-role RBAC permissions.
                </p>
              </button>

              <button
                type="button"
                onClick={() => onNavigate('/settings')}
                className="rounded-xl border border-slate-200 p-4 text-left transition-colors hover:border-slate-300 hover:bg-slate-50"
              >
                <div className="text-sm font-semibold text-slate-900">
                  Site Settings
                </div>
                <p className="mt-1 text-xs text-slate-500">
                  Configure General, Reading, Permalinks, Security, and Integrations.
                </p>
              </button>
            </>
          )}
        </div>
      </section>
    </div>
  );
}
