import { useEffect, useState } from 'react';
import { getHealth, type HealthResponse } from './lib/api';

type HealthState =
  | { kind: 'loading' }
  | { kind: 'ready'; data: HealthResponse }
  | { kind: 'error'; message: string };

export function App() {
  const [health, setHealth] = useState<HealthState>({ kind: 'loading' });

  useEffect(() => {
    const controller = new AbortController();
    getHealth(controller.signal)
      .then((data) => setHealth({ kind: 'ready', data }))
      .catch((err: unknown) => {
        if (controller.signal.aborted) {
          return;
        }
        const message = err instanceof Error ? err.message : 'Unable to reach API';
        setHealth({ kind: 'error', message });
      });

    return () => controller.abort();
  }, []);

  return (
    <main className="mx-auto flex min-h-screen max-w-2xl items-center justify-center px-6">
      <section className="w-full rounded-2xl border border-slate-200 bg-white p-8 shadow-sm">
        <div className="flex items-center justify-between gap-4">
          <div>
            <p className="text-xs font-semibold tracking-wider text-slate-500 uppercase">
              ZeroBlocks CMS
            </p>
            <h1 className="mt-1 text-2xl font-semibold text-slate-900">
              Admin Workspace
            </h1>
          </div>
          <span className="rounded-full bg-slate-100 px-3 py-1 text-xs font-medium text-slate-700">
            Phase 0
          </span>
        </div>

        <p className="mt-4 text-sm leading-6 text-slate-600">
          Single-binary Go CMS with an embedded React admin interface. Backend
          bootstrap and CI are active.
        </p>

        <div className="mt-6 rounded-xl border border-slate-200 bg-slate-50 p-4 text-sm">
          <div className="font-medium text-slate-700">API Health</div>
          {health.kind === 'loading' && (
            <p className="mt-1 text-slate-500">Checking /api/health...</p>
          )}
          {health.kind === 'ready' && (
            <dl className="mt-2 grid grid-cols-2 gap-2 text-slate-700">
              <div>
                <dt className="text-xs text-slate-500">Status</dt>
                <dd className="font-mono font-medium text-emerald-700">
                  {health.data.status}
                </dd>
              </div>
              <div>
                <dt className="text-xs text-slate-500">Version</dt>
                <dd className="font-mono font-medium text-slate-900">
                  {health.data.version}
                </dd>
              </div>
            </dl>
          )}
          {health.kind === 'error' && (
            <p className="mt-1 text-rose-600">{health.message}</p>
          )}
        </div>
      </section>
    </main>
  );
}
