import { useState, type FormEvent } from 'react';
import {
  ApiError,
  completeSetup,
  listSetupR2Snapshots,
  restoreSetupR2Snapshot,
  type AuthResponse,
  type R2SnapshotObject,
} from '../lib/api';

interface SetupWizardPageProps {
  onComplete: (auth: AuthResponse, siteTitle: string, siteURL: string) => void;
  onRestored: () => void;
}

type SetupMode = 'fresh' | 'restore';

export function SetupWizardPage({ onComplete, onRestored }: SetupWizardPageProps) {
  const [mode, setMode] = useState<SetupMode>('fresh');

  // Fresh install state
  const [siteTitle, setSiteTitle] = useState('ZeroBlocks');
  const [siteURL, setSiteURL] = useState(window.location.origin);
  const [username, setUsername] = useState('admin');
  const [email, setEmail] = useState('');
  const [displayName, setDisplayName] = useState('Administrator');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');

  // R2 restore state
  const [r2AccountId, setR2AccountId] = useState('');
  const [r2Bucket, setR2Bucket] = useState('');
  const [r2AccessKeyId, setR2AccessKeyId] = useState('');
  const [r2SecretAccessKey, setR2SecretAccessKey] = useState('');
  const [r2Prefix, setR2Prefix] = useState('backups/');
  const [snapshots, setSnapshots] = useState<R2SnapshotObject[]>([]);
  const [selectedKey, setSelectedKey] = useState('');
  const [restorePassphrase, setRestorePassphrase] = useState('');
  const [needsKey, setNeedsKey] = useState(false);
  const [encryptionKey, setEncryptionKey] = useState('');
  const [discardSecrets, setDiscardSecrets] = useState(false);
  const [listingR2, setListingR2] = useState(false);

  const [error, setError] = useState('');
  const [submitting, setSubmitting] = useState(false);

  async function handleFreshSubmit(e: FormEvent) {
    e.preventDefault();
    setError('');

    if (password.length < 8) {
      setError('Password must be at least 8 characters long.');
      return;
    }
    if (password !== confirmPassword) {
      setError('Passwords do not match.');
      return;
    }

    setSubmitting(true);
    try {
      const auth = await completeSetup({
        site_title: siteTitle.trim() || 'ZeroBlocks',
        site_url: siteURL.trim(),
        username: username.trim(),
        email: email.trim(),
        display_name: displayName.trim() || username.trim(),
        password,
      });
      onComplete(auth, siteTitle.trim() || 'ZeroBlocks', siteURL.trim());
    } catch (err: unknown) {
      if (err instanceof ApiError) {
        setError(err.message);
      } else {
        setError('Unable to complete setup. Please try again.');
      }
    } finally {
      setSubmitting(false);
    }
  }

  async function handleListSnapshots() {
    setError('');
    setListingR2(true);
    try {
      const list = await listSetupR2Snapshots({
        account_id: r2AccountId.trim(),
        bucket: r2Bucket.trim(),
        access_key_id: r2AccessKeyId.trim(),
        secret_access_key: r2SecretAccessKey.trim(),
        prefix: r2Prefix.trim() || 'backups/',
      });
      setSnapshots(list);
      if (list.length > 0) {
        setSelectedKey(list[0].key);
      } else {
        setError('No backup snapshots found in the specified R2 bucket/prefix.');
      }
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to list R2 snapshots.');
    } finally {
      setListingR2(false);
    }
  }

  async function handleRestoreSubmit(e: FormEvent) {
    e.preventDefault();
    if (!selectedKey) {
      setError('Select a snapshot to restore.');
      return;
    }
    setError('');
    setSubmitting(true);
    try {
      await restoreSetupR2Snapshot({
        account_id: r2AccountId.trim(),
        bucket: r2Bucket.trim(),
        access_key_id: r2AccessKeyId.trim(),
        secret_access_key: r2SecretAccessKey.trim(),
        prefix: r2Prefix.trim() || 'backups/',
        key: selectedKey,
        passphrase: restorePassphrase.trim() || undefined,
        encryption_key: encryptionKey.trim() || undefined,
        discard_secrets: discardSecrets || undefined,
      });
      onRestored();
    } catch (err: unknown) {
      if (err instanceof ApiError && err.code === 'encryption_key_required') {
        setNeedsKey(true);
      }
      setError(err instanceof ApiError ? err.message : 'Restore failed.');
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <main className="flex min-h-screen items-center justify-center bg-slate-50 px-4 py-12">
      <div className="w-full max-w-xl rounded-2xl border border-slate-200 bg-white p-8 shadow-sm">
        <div className="flex items-center gap-3">
          <span className="flex h-10 w-10 items-center justify-center rounded-xl bg-slate-900 text-sm font-bold text-white">
            ZB
          </span>
          <div>
            <p className="text-xs font-semibold tracking-wider text-slate-500 uppercase">
              First-Run Setup
            </p>
            <h1 className="text-xl font-semibold text-slate-900">
              Welcome to ZeroBlocks
            </h1>
          </div>
        </div>

        {/* Mode Tabs */}
        <div className="mt-5 grid grid-cols-2 gap-2 rounded-xl bg-slate-100 p-1">
          <button
            type="button"
            onClick={() => {
              setMode('fresh');
              setError('');
            }}
            className={`rounded-lg py-2 text-xs font-semibold transition-colors ${
              mode === 'fresh'
                ? 'bg-white text-slate-900 shadow-xs'
                : 'text-slate-600 hover:text-slate-900'
            }`}
          >
            Fresh Installation
          </button>
          <button
            type="button"
            onClick={() => {
              setMode('restore');
              setError('');
            }}
            className={`rounded-lg py-2 text-xs font-semibold transition-colors ${
              mode === 'restore'
                ? 'bg-white text-slate-900 shadow-xs'
                : 'text-slate-600 hover:text-slate-900'
            }`}
          >
            Restore from Cloudflare R2
          </button>
        </div>

        {error && (
          <div className="mt-4 rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700">
            {error}
          </div>
        )}

        {mode === 'fresh' ? (
          <form onSubmit={handleFreshSubmit} className="mt-6 space-y-5">
            <p className="text-sm text-slate-600">
              Configure your site and create the initial administrator account. Once
              created, this setup wizard is permanently locked.
            </p>

            <fieldset className="space-y-3 rounded-xl border border-slate-200 bg-slate-50/70 p-4">
              <legend className="px-1 text-xs font-semibold tracking-wider text-slate-500 uppercase">
                Site Details
              </legend>
              <div className="grid gap-3 sm:grid-cols-2">
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Site Title</span>
                  <input
                    type="text"
                    required
                    value={siteTitle}
                    onChange={(e) => setSiteTitle(e.target.value)}
                    className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
                  />
                </label>
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Site URL</span>
                  <input
                    type="url"
                    value={siteURL}
                    onChange={(e) => setSiteURL(e.target.value)}
                    placeholder="https://example.com"
                    className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
                  />
                </label>
              </div>
            </fieldset>

            <fieldset className="space-y-3 rounded-xl border border-slate-200 bg-slate-50/70 p-4">
              <legend className="px-1 text-xs font-semibold tracking-wider text-slate-500 uppercase">
                Administrator Account
              </legend>
              <div className="grid gap-3 sm:grid-cols-2">
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Username</span>
                  <input
                    type="text"
                    required
                    minLength={2}
                    maxLength={32}
                    value={username}
                    onChange={(e) => setUsername(e.target.value)}
                    className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
                  />
                </label>
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Display Name</span>
                  <input
                    type="text"
                    value={displayName}
                    onChange={(e) => setDisplayName(e.target.value)}
                    className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
                  />
                </label>
              </div>

              <label className="block text-sm">
                <span className="font-medium text-slate-700">Email Address</span>
                <input
                  type="email"
                  required
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  placeholder="admin@example.com"
                  className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
                />
              </label>

              <div className="grid gap-3 sm:grid-cols-2">
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Password</span>
                  <input
                    type="password"
                    required
                    minLength={8}
                    autoComplete="new-password"
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
                  />
                </label>
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Confirm Password</span>
                  <input
                    type="password"
                    required
                    minLength={8}
                    autoComplete="new-password"
                    value={confirmPassword}
                    onChange={(e) => setConfirmPassword(e.target.value)}
                    className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
                  />
                </label>
              </div>
            </fieldset>

            <button
              type="submit"
              disabled={submitting}
              className="w-full rounded-xl bg-slate-900 px-4 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-slate-800 disabled:opacity-60"
            >
              {submitting ? 'Creating Administrator...' : 'Complete Setup & Sign In'}
            </button>
          </form>
        ) : (
          <form onSubmit={handleRestoreSubmit} className="mt-6 space-y-4">
            <p className="text-sm text-slate-600">
              Restore your database, media, themes, plugins, and settings from a private
              Cloudflare R2 backup snapshot. SHA-256 checksums and archive paths are
              strictly verified before restoring.
            </p>

            <div className="grid gap-3 sm:grid-cols-2">
              <label className="block text-sm">
                <span className="font-medium text-slate-700">Cloudflare Account ID</span>
                <input
                  type="text"
                  required
                  value={r2AccountId}
                  onChange={(e) => setR2AccountId(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                />
              </label>
              <label className="block text-sm">
                <span className="font-medium text-slate-700">Private R2 Bucket</span>
                <input
                  type="text"
                  required
                  value={r2Bucket}
                  onChange={(e) => setR2Bucket(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                />
              </label>
            </div>

            <div className="grid gap-3 sm:grid-cols-2">
              <label className="block text-sm">
                <span className="font-medium text-slate-700">R2 Access Key ID</span>
                <input
                  type="password"
                  required
                  value={r2AccessKeyId}
                  onChange={(e) => setR2AccessKeyId(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                />
              </label>
              <label className="block text-sm">
                <span className="font-medium text-slate-700">R2 Secret Access Key</span>
                <input
                  type="password"
                  required
                  value={r2SecretAccessKey}
                  onChange={(e) => setR2SecretAccessKey(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                />
              </label>
            </div>

            <div className="flex items-end gap-3">
              <label className="block flex-1 text-sm">
                <span className="font-medium text-slate-700">Snapshot Prefix</span>
                <input
                  type="text"
                  value={r2Prefix}
                  onChange={(e) => setR2Prefix(e.target.value)}
                  className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                />
              </label>
              <button
                type="button"
                disabled={listingR2}
                onClick={() => void handleListSnapshots()}
                className="rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
              >
                {listingR2 ? 'Listing...' : 'List Snapshots'}
              </button>
            </div>

            {snapshots.length > 0 && (
              <div className="space-y-3 rounded-xl border border-slate-200 bg-slate-50 p-4">
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Select Snapshot</span>
                  <select
                    value={selectedKey}
                    onChange={(e) => setSelectedKey(e.target.value)}
                    className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 font-mono text-xs"
                  >
                    {snapshots.map((s) => (
                      <option key={s.key} value={s.key}>
                        {s.key} ({Math.round(s.size / 1024)} KB •{' '}
                        {new Date(s.last_modified).toLocaleString()})
                      </option>
                    ))}
                  </select>
                </label>

                <label className="block text-sm">
                  <span className="font-medium text-slate-700">
                    Decryption Passphrase (if archive is AES-256-GCM encrypted)
                  </span>
                  <input
                    type="password"
                    value={restorePassphrase}
                    onChange={(e) => setRestorePassphrase(e.target.value)}
                    placeholder="Leave blank if unencrypted"
                    className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm"
                  />
                </label>

                {needsKey && (
                  <>
                    <label className="block text-sm">
                      <span className="font-medium text-slate-700">
                        Original Server&apos;s Encryption Key
                      </span>
                      <input
                        type="password"
                        value={encryptionKey}
                        onChange={(e) => setEncryptionKey(e.target.value)}
                        placeholder="ZEROBLOCKS_MASTER_KEY or .master_key contents"
                        className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm"
                      />
                    </label>
                    <label className="flex items-start gap-2 text-sm text-slate-700">
                      <input
                        type="checkbox"
                        checked={discardSecrets}
                        onChange={(e) => setDiscardSecrets(e.target.checked)}
                        className="mt-0.5"
                      />
                      <span>
                        Restore without the secrets that cannot be read. This turns off 2FA for
                        affected users, disables affected webhooks, and removes saved API keys.
                      </span>
                    </label>
                  </>
                )}

                <button
                  type="submit"
                  disabled={submitting}
                  className="w-full rounded-xl bg-slate-900 px-4 py-2.5 text-sm font-semibold text-white hover:bg-slate-800 disabled:opacity-60"
                >
                  {submitting
                    ? 'Verifying & Restoring Snapshot...'
                    : 'Restore Snapshot & Lock Setup'}
                </button>
              </div>
            )}
          </form>
        )}
      </div>
    </main>
  );
}
