import { useCallback, useEffect, useState, type FormEvent } from 'react';
import {
  ApiError,
  createBackup,
  deleteBackup,
  getBackupDownloadURL,
  getSettings,
  listBackups,
  pruneR2Backups,
  updateSettingsGroup,
  type BackupView,
} from '../lib/api';

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export function BackupsPage() {
  const [backups, setBackups] = useState<BackupView[]>([]);
  const [loading, setLoading] = useState(true);
  const [creating, setCreating] = useState(false);
  const [pruning, setPruning] = useState(false);
  const [uploadToR2, setUploadToR2] = useState(false);
  const [passphrase, setPassphrase] = useState('');
  const [schedule, setSchedule] = useState('off');
  const [encryptScheduled, setEncryptScheduled] = useState(false);
  const [schedulePassphrase, setSchedulePassphrase] = useState('');
  const [schedulePassphraseSet, setSchedulePassphraseSet] = useState(false);
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [list, allSettings] = await Promise.all([listBackups(50), getSettings()]);
      setBackups(list);
      const bCfg = allSettings.backups ?? {};
      setSchedule(String(bCfg.backup_schedule ?? 'off'));
      setEncryptScheduled(Boolean(bCfg.backup_encrypt ?? false));
      setSchedulePassphraseSet(Boolean(bCfg.backup_passphrase_set ?? false));
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to load backups.');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function handleCreate(e: FormEvent) {
    e.preventDefault();
    setCreating(true);
    setError('');
    setMessage('');
    try {
      const b = await createBackup({
        upload_to_r2: uploadToR2,
        passphrase: passphrase.trim() || undefined,
      });
      setPassphrase('');
      setMessage(
        `Created backup ${b.filename} (${formatBytes(b.size_bytes)}) stored on ${b.storage_driver.toUpperCase()}.`,
      );
      await load();
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Backup creation failed.');
    } finally {
      setCreating(false);
    }
  }

  async function handlePruneR2() {
    setPruning(true);
    setError('');
    setMessage('');
    try {
      const res = await pruneR2Backups();
      setMessage(
        `R2 retention pruning complete (7 daily / 4 weekly): removed ${res.deleted_count} old snapshot(s).`,
      );
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'R2 retention pruning failed.');
    } finally {
      setPruning(false);
    }
  }

  async function handleSaveSchedule(e: FormEvent) {
    e.preventDefault();
    setError('');
    setMessage('');
    try {
      const updated = await updateSettingsGroup('backups', {
        backup_schedule: schedule,
        backup_encrypt: encryptScheduled,
        backup_passphrase: schedulePassphrase,
      });
      setSchedulePassphrase('');
      setSchedulePassphraseSet(Boolean(updated.backup_passphrase_set ?? false));
      setMessage('Backup schedule settings saved.');
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to save schedule.');
    }
  }

  async function handleDelete(b: BackupView) {
    if (!window.confirm(`Delete backup "${b.filename}"?`)) return;
    setError('');
    try {
      await deleteBackup(b.id);
      setBackups((prev) => prev.filter((item) => item.id !== b.id));
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to delete backup.');
    }
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight text-slate-900">
            Backups &amp; R2 Snapshots
          </h1>
          <p className="mt-1 text-sm text-slate-600">
            Archive a consistent snapshot of the database (SQLite or PostgreSQL), media, themes,
            and plugins, with optional AES-256-GCM encryption and Cloudflare R2 retention
            pruning (7 daily / 4 weekly).
          </p>
        </div>

        <button
          type="button"
          disabled={pruning}
          onClick={() => void handlePruneR2()}
          className="rounded-lg border border-slate-300 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
        >
          {pruning ? 'Pruning R2...' : 'Prune R2 Retention (7d / 4w)'}
        </button>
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

      <div className="grid gap-6 lg:grid-cols-2">
        {/* Manual Backup */}
        <form
          onSubmit={handleCreate}
          className="rounded-2xl border border-slate-200 bg-white p-5 space-y-4"
        >
          <h2 className="text-sm font-semibold text-slate-900">Create Snapshot Now</h2>
          <label className="flex items-center gap-2 text-sm text-slate-700">
            <input
              type="checkbox"
              checked={uploadToR2}
              onChange={(e) => setUploadToR2(e.target.checked)}
            />
            <span>Upload to private Cloudflare R2 bucket (requires Integrations setup)</span>
          </label>
          <label className="block text-sm">
            <span className="font-medium text-slate-700">
              Archive Passphrase (optional AES-256-GCM encryption)
            </span>
            <input
              type="password"
              value={passphrase}
              onChange={(e) => setPassphrase(e.target.value)}
              placeholder="Leave blank for unencrypted .zip"
              className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm"
            />
            <span className="mt-1 block text-xs text-slate-500">
              With a passphrase, the archive restores on any server. Without one, it leaves out
              the encryption key: to restore 2FA, webhook, and API secrets on another server you
              also need this server&apos;s <code>ZEROBLOCKS_MASTER_KEY</code> or{' '}
              <code>.master_key</code> file.
            </span>
          </label>
          <button
            type="submit"
            disabled={creating}
            className="rounded-lg bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-60"
          >
            {creating ? 'Creating Snapshot...' : 'Create Backup Snapshot'}
          </button>
        </form>

        {/* Scheduled R2 Backups */}
        <form
          onSubmit={handleSaveSchedule}
          className="rounded-2xl border border-slate-200 bg-white p-5 space-y-4"
        >
          <h2 className="text-sm font-semibold text-slate-900">Scheduled R2 Backups</h2>
          <label className="block text-sm">
            <span className="font-medium text-slate-700">Schedule</span>
            <select
              value={schedule}
              onChange={(e) => setSchedule(e.target.value)}
              className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm"
            >
              <option value="off">Disabled (manual only)</option>
              <option value="daily">Daily (UTC)</option>
              <option value="weekly">Weekly (Sunday UTC)</option>
            </select>
          </label>
          <label className="flex items-center gap-2 text-sm text-slate-700">
            <input
              type="checkbox"
              checked={encryptScheduled}
              onChange={(e) => setEncryptScheduled(e.target.checked)}
            />
            <span>Encrypt scheduled archives with AES-256-GCM</span>
          </label>
          <label className="block text-sm">
            <span className="font-medium text-slate-700">
              Scheduled Passphrase{' '}
              {schedulePassphraseSet && (
                <span className="text-xs font-normal text-emerald-700">(Configured)</span>
              )}
            </span>
            <input
              type="password"
              value={schedulePassphrase}
              onChange={(e) => setSchedulePassphrase(e.target.value)}
              placeholder={
                schedulePassphraseSet
                  ? 'Leave blank to keep existing passphrase'
                  : 'Enter passphrase for encrypted backups'
              }
              className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm"
            />
          </label>
          <button
            type="submit"
            className="rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
          >
            Save Schedule
          </button>
        </form>
      </div>

      {/* Backup History */}
      <div className="rounded-2xl border border-slate-200 bg-white overflow-hidden">
        <div className="border-b border-slate-200 px-5 py-3">
          <h2 className="text-sm font-semibold text-slate-900">Backup History</h2>
        </div>
        {loading ? (
          <p className="p-5 text-sm text-slate-500">Loading backups...</p>
        ) : backups.length === 0 ? (
          <p className="p-5 text-sm text-slate-500">No backups created yet.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="bg-slate-50 text-slate-500 uppercase">
                <tr>
                  <th className="px-4 py-2.5">Archive</th>
                  <th className="px-4 py-2.5">Storage</th>
                  <th className="px-4 py-2.5">Size</th>
                  <th className="px-4 py-2.5">SHA-256</th>
                  <th className="px-4 py-2.5">Created</th>
                  <th className="px-4 py-2.5 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100">
                {backups.map((b) => (
                  <tr key={b.id}>
                    <td className="px-4 py-2.5 font-mono text-slate-900">
                      {b.filename}
                      {b.encrypted && (
                        <span className="ml-2 rounded bg-amber-50 px-1.5 py-0.5 font-sans text-[10px] font-semibold text-amber-700">
                          AES-256-GCM
                        </span>
                      )}
                    </td>
                    <td className="px-4 py-2.5 uppercase text-slate-600">
                      {b.storage_driver}
                    </td>
                    <td className="px-4 py-2.5 text-slate-600">{formatBytes(b.size_bytes)}</td>
                    <td className="px-4 py-2.5 font-mono text-slate-500">
                      {b.sha256.slice(0, 12)}…
                    </td>
                    <td className="px-4 py-2.5 text-slate-500">
                      {new Date(b.created_at).toLocaleString()}
                    </td>
                    <td className="px-4 py-2.5 text-right space-x-2">
                      <a
                        href={getBackupDownloadURL(b.id)}
                        className="inline-block rounded border border-slate-200 px-2 py-1 font-medium text-slate-700 hover:bg-slate-50"
                      >
                        Download
                      </a>
                      <button
                        type="button"
                        onClick={() => void handleDelete(b)}
                        className="rounded border border-rose-200 px-2 py-1 font-medium text-rose-600 hover:bg-rose-50"
                      >
                        Delete
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
