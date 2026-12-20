import { useCallback, useEffect, useState, type ChangeEvent } from 'react';
import {
  ApiError,
  deletePlugin,
  installPluginZip,
  listPlugins,
  setPluginEnabled,
  updatePluginPermissions,
  type PluginView,
} from '../lib/api';

export function PluginsPage() {
  const [plugins, setPlugins] = useState<PluginView[]>([]);
  const [loading, setLoading] = useState(true);
  const [uploading, setUploading] = useState(false);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setPlugins(await listPlugins());
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to load plugins.');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function handleUpload(e: ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setUploading(true);
    setError('');
    setMessage('');
    try {
      const installed = await installPluginZip(file);
      setMessage(
        `Installed plugin "${installed.name}" v${installed.version}. Grant required capabilities and enable it when ready.`,
      );
      await load();
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to install plugin.');
    } finally {
      setUploading(false);
    }
  }

  async function handleToggle(plugin: PluginView) {
    setBusyId(plugin.id);
    setError('');
    setMessage('');
    try {
      const updated = await setPluginEnabled(plugin.id, !plugin.enabled);
      setPlugins((prev) => prev.map((p) => (p.id === updated.id ? updated : p)));
      setMessage(`Plugin "${updated.name}" ${updated.enabled ? 'enabled' : 'disabled'}.`);
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to update plugin state.');
    } finally {
      setBusyId(null);
    }
  }

  async function handleTogglePermission(plugin: PluginView, perm: string) {
    setBusyId(plugin.id);
    setError('');
    setMessage('');
    const has = plugin.granted_permissions.includes(perm);
    const next = has
      ? plugin.granted_permissions.filter((p) => p !== perm)
      : [...plugin.granted_permissions, perm];
    try {
      const updated = await updatePluginPermissions(plugin.id, next);
      setPlugins((prev) => prev.map((p) => (p.id === updated.id ? updated : p)));
      setMessage(`Updated capabilities for "${updated.name}".`);
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to update permissions.');
    } finally {
      setBusyId(null);
    }
  }

  async function handleDelete(plugin: PluginView) {
    if (!window.confirm(`Uninstall plugin "${plugin.name}"?`)) return;
    setBusyId(plugin.id);
    setError('');
    setMessage('');
    try {
      await deletePlugin(plugin.id);
      setPlugins((prev) => prev.filter((p) => p.id !== plugin.id));
      setMessage(`Uninstalled plugin "${plugin.name}".`);
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to uninstall plugin.');
    } finally {
      setBusyId(null);
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-slate-900">
            WASM Plugins
          </h1>
          <p className="mt-1 text-sm text-slate-600">
            Sandboxed WebAssembly plugins run via pure-Go wazero with strict memory limits,
            execution timeouts, and explicit admin-granted capabilities.
          </p>
        </div>

        <label className="inline-flex cursor-pointer items-center gap-2 rounded-lg bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800">
          <span>{uploading ? 'Installing...' : 'Install Plugin (.zip)'}</span>
          <input
            type="file"
            accept=".zip,application/zip"
            disabled={uploading}
            onChange={(e) => void handleUpload(e)}
            className="hidden"
          />
        </label>
      </div>

      {error && (
        <div className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700">
          {error}
        </div>
      )}
      {message && (
        <div className="rounded-xl border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-700">
          {message}
        </div>
      )}

      {loading ? (
        <div className="rounded-2xl border border-slate-200 bg-white p-8 text-sm text-slate-500">
          Loading plugins...
        </div>
      ) : plugins.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-slate-300 bg-white p-10 text-center">
          <p className="text-sm font-medium text-slate-900">No plugins installed</p>
          <p className="mt-1 text-xs text-slate-500">
            Upload a plugin .zip containing plugin.json and a compiled .wasm entrypoint.
          </p>
        </div>
      ) : (
        <div className="space-y-4">
          {plugins.map((plugin) => (
            <div
              key={plugin.id}
              className="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs"
            >
              <div className="flex flex-wrap items-start justify-between gap-4">
                <div>
                  <div className="flex items-center gap-2">
                    <h2 className="text-base font-semibold text-slate-900">
                      {plugin.name}
                    </h2>
                    <span className="rounded bg-slate-100 px-2 py-0.5 font-mono text-xs text-slate-600">
                      v{plugin.version}
                    </span>
                    <span
                      className={`rounded-full px-2 py-0.5 text-xs font-medium ${
                        plugin.enabled
                          ? 'bg-emerald-50 text-emerald-700'
                          : 'bg-slate-100 text-slate-600'
                      }`}
                    >
                      {plugin.enabled ? 'Enabled' : 'Disabled'}
                    </span>
                  </div>
                  <p className="mt-1 text-xs text-slate-500">
                    ID: <span className="font-mono">{plugin.id}</span> • Entrypoint:{' '}
                    <span className="font-mono">{plugin.entrypoint}</span>
                    {plugin.author ? ` • By ${plugin.author}` : ''}
                  </p>
                  {plugin.description && (
                    <p className="mt-2 text-sm text-slate-600">{plugin.description}</p>
                  )}
                </div>

                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    disabled={busyId === plugin.id}
                    onClick={() => void handleToggle(plugin)}
                    className={`rounded-lg px-3 py-1.5 text-xs font-medium ${
                      plugin.enabled
                        ? 'border border-slate-300 bg-white text-slate-700 hover:bg-slate-50'
                        : 'bg-slate-900 text-white hover:bg-slate-800'
                    }`}
                  >
                    {plugin.enabled ? 'Disable' : 'Enable'}
                  </button>
                  <button
                    type="button"
                    disabled={busyId === plugin.id}
                    onClick={() => void handleDelete(plugin)}
                    className="rounded-lg border border-rose-200 bg-white px-3 py-1.5 text-xs font-medium text-rose-600 hover:bg-rose-50"
                  >
                    Uninstall
                  </button>
                </div>
              </div>

              <div className="mt-4 grid gap-4 border-t border-slate-100 pt-4 sm:grid-cols-2">
                <div>
                  <p className="text-xs font-semibold tracking-wider text-slate-500 uppercase">
                    Lifecycle Hooks
                  </p>
                  {plugin.hooks.length === 0 ? (
                    <p className="mt-1 text-xs text-slate-400">No hooks declared</p>
                  ) : (
                    <div className="mt-2 flex flex-wrap gap-1.5">
                      {plugin.hooks.map((h) => (
                        <span
                          key={h}
                          className="rounded-md bg-slate-100 px-2 py-0.5 font-mono text-xs text-slate-700"
                        >
                          {h}
                        </span>
                      ))}
                    </div>
                  )}
                </div>

                <div>
                  <p className="text-xs font-semibold tracking-wider text-slate-500 uppercase">
                    Capability Permissions (Zero Default Access)
                  </p>
                  {plugin.permissions.length === 0 ? (
                    <p className="mt-1 text-xs text-slate-400">
                      No host capabilities requested
                    </p>
                  ) : (
                    <div className="mt-2 space-y-1.5">
                      {plugin.permissions.map((perm) => {
                        const granted = plugin.granted_permissions.includes(perm);
                        return (
                          <label
                            key={perm}
                            className="flex items-center gap-2 text-xs text-slate-700"
                          >
                            <input
                              type="checkbox"
                              checked={granted}
                              disabled={busyId === plugin.id}
                              onChange={() => void handleTogglePermission(plugin, perm)}
                            />
                            <span className="font-mono">{perm}</span>
                            <span className="text-slate-400">
                              ({granted ? 'granted' : 'denied'})
                            </span>
                          </label>
                        );
                      })}
                    </div>
                  )}
                </div>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
