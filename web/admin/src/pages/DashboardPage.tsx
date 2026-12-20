import { useEffect, useState } from 'react';
import {
  getHealth,
  getUpdateStatus,
  type HealthResponse,
  type UpdateStatusResponse,
  type UserView,
} from '../lib/api';

interface DashboardPageProps {
  user: UserView;
  siteTitle: string;
  onNavigate: (path: string) => void;
}

export function DashboardPage({ user, siteTitle, onNavigate }: DashboardPageProps) {
  const [health, setHealth] = useState<HealthResponse | null>(null);
  const [updateStatus, setUpdateStatus] = useState<UpdateStatusResponse | null>(null);
  const [updateDismissed, setUpdateDismissed] = useState(false);

  useEffect(() => {
    const controller = new AbortController();
    getHealth(controller.signal)
      .then(setHealth)
      .catch(() => {
        // Ignore transient health errors in dashboard card.
      });

    if (user.role === 'admin') {
      getUpdateStatus(controller.signal)
        .then(setUpdateStatus)
        .catch(() => {
          // Update check is best-effort and read-only.
        });
    }

    return () => controller.abort();
  }, [user.role]);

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

      {user.role === 'admin' &&
        updateStatus?.update_available &&
        updateStatus.latest_version &&
        !updateDismissed && (
          <div
            role="status"
            className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-amber-200 bg-amber-50 px-5 py-3.5 text-sm text-amber-950"
          >
            <div>
              <span className="font-semibold">
                ZeroBlocks {updateStatus.latest_version} is available
              </span>{' '}
              <span className="text-amber-800">
                (currently running {updateStatus.current_version}).
              </span>
            </div>
            <div className="flex items-center gap-3">
              {updateStatus.release_url && (
                <a
                  href={updateStatus.release_url}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="rounded-lg bg-amber-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-amber-800"
                >
                  View Release Notes
                </a>
              )}
              <button
                type="button"
                onClick={() => setUpdateDismissed(true)}
                className="text-xs font-medium text-amber-800 hover:text-amber-950"
              >
                Dismiss
              </button>
            </div>
          </div>
        )}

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
            Platform
          </div>
          <div className="mt-2 text-lg font-semibold text-slate-900">
            ZeroBlocks V1
          </div>
          <p className="mt-0.5 text-xs text-slate-500">
            SSR Themes • Visual Builder • WASM Plugins • R2 Backups
          </p>
        </div>
      </div>

      <section className="rounded-2xl border border-slate-200 bg-white p-6">
        <h2 className="text-sm font-semibold text-slate-900">Quick Actions</h2>
        <div className="mt-4 grid gap-3 sm:grid-cols-3">
          <button
            type="button"
            onClick={() => onNavigate('/posts')}
            className="rounded-xl border border-slate-200 p-4 text-left transition-colors hover:border-slate-300 hover:bg-slate-50"
          >
            <div className="text-sm font-semibold text-slate-900">
              Write & Publish
            </div>
            <p className="mt-1 text-xs text-slate-500">
              Create posts and pages using Tiptap or the visual layout builder.
            </p>
          </button>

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
          )}
        </div>
      </section>
    </div>
  );
}
