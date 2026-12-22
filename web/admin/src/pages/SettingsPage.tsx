import { useEffect, useState, type FormEvent } from 'react';
import {
  ApiError,
  getSettings,
  listContents,
  purgeCloudflareCache,
  updateSettingsGroup,
  type ContentView,
  type SettingsMap,
} from '../lib/api';

type SettingsTab = 'general' | 'reading' | 'permalinks' | 'security' | 'integrations';

const TABS: { id: SettingsTab; label: string }[] = [
  { id: 'general', label: 'General' },
  { id: 'reading', label: 'Reading' },
  { id: 'permalinks', label: 'Permalinks' },
  { id: 'security', label: 'Security' },
  { id: 'integrations', label: 'Integrations' },
];

interface SettingsPageProps {
  onSiteMetaUpdated: (title: string, url: string) => void;
}

export function SettingsPage({ onSiteMetaUpdated }: SettingsPageProps) {
  const [activeTab, setActiveTab] = useState<SettingsTab>('general');
  const [data, setData] = useState<SettingsMap>({});
  const [pages, setPages] = useState<ContentView[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [purging, setPurging] = useState(false);
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');

  useEffect(() => {
    setLoading(true);
    getSettings()
      .then((res) => setData(res))
      .catch((err: unknown) => {
        setError(err instanceof ApiError ? err.message : 'Failed to load settings.');
      })
      .finally(() => setLoading(false));
  }, []);

  useEffect(() => {
    listContents({ type: 'page', status: 'published', limit: 100 })
      .then((res) => setPages(res.items))
      .catch((err: unknown) => {
        setError(err instanceof ApiError ? err.message : 'Failed to load pages.');
      });
  }, []);

  const groupValues = data[activeTab] ?? {};

  function setField(key: string, value: unknown) {
    setData((prev) => ({
      ...prev,
      [activeTab]: {
        ...(prev[activeTab] ?? {}),
        [key]: value,
      },
    }));
  }

  async function handleSave(e: FormEvent) {
    e.preventDefault();
    setSaving(true);
    setMessage('');
    setError('');
    try {
      const updated = await updateSettingsGroup(activeTab, groupValues);
      setData((prev) => ({ ...prev, [activeTab]: updated }));
      if (activeTab === 'general') {
        onSiteMetaUpdated(
          String(updated.site_title ?? 'ZeroBlocks'),
          String(updated.site_url ?? ''),
        );
      }
      setMessage('Settings saved.');
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to save settings.');
    } finally {
      setSaving(false);
    }
  }

  async function handlePurgeCache() {
    setPurging(true);
    setMessage('');
    setError('');
    try {
      await purgeCloudflareCache();
      setMessage('Cloudflare CDN cache purged.');
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to purge Cloudflare cache.');
    } finally {
      setPurging(false);
    }
  }

  return (
    <div className="space-y-6">
      <div className="border-b border-slate-200/80 pb-4">
        <h1 className="text-2xl font-semibold tracking-tight text-slate-900">
          Settings
        </h1>
        <p className="mt-1 text-sm text-slate-600">
          Configure global site preferences, security policies, and optional
          Cloudflare integrations.
        </p>
      </div>

      {/* Tabs */}
      <div role="tablist" aria-label="Settings sections" className="flex flex-wrap gap-1 border-b border-slate-200">
        {TABS.map((tab) => (
          <button
            key={tab.id}
            type="button"
            role="tab"
            aria-selected={activeTab === tab.id}
            onClick={() => {
              setActiveTab(tab.id);
              setMessage('');
              setError('');
            }}
            className={`border-b-2 px-4 py-2.5 text-sm font-medium transition-colors ${
              activeTab === tab.id
                ? 'border-slate-900 text-slate-900'
                : 'border-transparent text-slate-500 hover:text-slate-700'
            }`}
          >
            {tab.label}
          </button>
        ))}
      </div>

      <div className="zb-card p-6">
        {loading ? (
          <p className="text-sm text-slate-500">Loading settings...</p>
        ) : (
          <form onSubmit={handleSave} className="max-w-xl space-y-4">
            {activeTab === 'general' && (
              <>
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Site Title</span>
                  <input
                    type="text"
                    value={String(groupValues.site_title ?? '')}
                    onChange={(e) => setField('site_title', e.target.value)}
                    className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm"
                  />
                </label>
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Tagline</span>
                  <input
                    type="text"
                    value={String(groupValues.site_tagline ?? '')}
                    onChange={(e) => setField('site_tagline', e.target.value)}
                    className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm"
                  />
                </label>
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Site URL</span>
                  <input
                    type="url"
                    value={String(groupValues.site_url ?? '')}
                    onChange={(e) => setField('site_url', e.target.value)}
                    className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm"
                  />
                </label>
                <div className="grid gap-4 sm:grid-cols-2">
                  <label className="block text-sm">
                    <span className="font-medium text-slate-700">Timezone</span>
                    <input
                      type="text"
                      value={String(groupValues.timezone ?? 'UTC')}
                      onChange={(e) => setField('timezone', e.target.value)}
                      className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm"
                    />
                  </label>
                  <label className="block text-sm">
                    <span className="font-medium text-slate-700">Language</span>
                    <input
                      type="text"
                      value={String(groupValues.language ?? 'en')}
                      onChange={(e) => setField('language', e.target.value)}
                      className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm"
                    />
                  </label>
                </div>
              </>
            )}

            {activeTab === 'reading' && (
              <>
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Posts Per Page</span>
                  <input
                    type="number"
                    min={1}
                    max={100}
                    value={Number(groupValues.posts_per_page ?? 10)}
                    onChange={(e) =>
                      setField('posts_per_page', Number(e.target.value))
                    }
                    className="mt-1 w-32 rounded-lg border border-slate-300 px-3 py-2 text-sm"
                  />
                  <span className="mt-1 block text-xs text-slate-500">
                    Applies to the blog, category, and tag pages. Post grids placed in a
                    template have their own count.
                  </span>
                </label>
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Homepage Display</span>
                  <select
                    value={String(groupValues.homepage_mode ?? 'latest_posts')}
                    onChange={(e) => setField('homepage_mode', e.target.value)}
                    className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm"
                  >
                    <option value="latest_posts">Theme home template</option>
                    <option value="static_page">A page</option>
                  </select>
                </label>
                {groupValues.homepage_mode === 'static_page' && (
                  <label className="block text-sm">
                    <span className="font-medium text-slate-700">Homepage</span>
                    <select
                      required
                      value={String(groupValues.homepage_page_id ?? '')}
                      onChange={(e) => setField('homepage_page_id', e.target.value)}
                      className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm"
                    >
                      <option value="">Choose a published page</option>
                      {pages.map((page) => (
                        <option key={page.id} value={page.id}>
                          {page.title}
                        </option>
                      ))}
                    </select>
                  </label>
                )}
                <label className="flex items-center gap-2 text-sm text-slate-700">
                  <input
                    type="checkbox"
                    checked={Boolean(groupValues.search_index_public ?? true)}
                    onChange={(e) =>
                      setField('search_index_public', e.target.checked)
                    }
                  />
                  <span>Allow search engines to index this site</span>
                </label>
              </>
            )}

            {activeTab === 'permalinks' && (
              <>
                <p className="rounded-xl border border-slate-200 bg-slate-50 p-3 text-xs text-slate-600">
                  Post patterns can use <code>:year</code>, <code>:month</code>,{' '}
                  <code>:day</code>, and must end in <code>:slug</code>, for example{' '}
                  <code>/:year/:month/:slug</code>. Old addresses redirect to the new ones.
                </p>
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Post URL Pattern</span>
                  <input
                    type="text"
                    value={String(groupValues.post_pattern ?? '/blog/:slug')}
                    onChange={(e) => setField('post_pattern', e.target.value)}
                    className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                  />
                </label>
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Page URL Pattern</span>
                  <input
                    type="text"
                    value={String(groupValues.page_pattern ?? '/:slug')}
                    onChange={(e) => setField('page_pattern', e.target.value)}
                    className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                  />
                </label>
              </>
            )}

            {activeTab === 'security' && (
              <>
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">
                    Session Lifetime (days)
                  </span>
                  <input
                    type="number"
                    min={1}
                    max={90}
                    value={Number(groupValues.session_ttl_days ?? 7)}
                    onChange={(e) =>
                      setField('session_ttl_days', Number(e.target.value))
                    }
                    className="mt-1 w-32 rounded-lg border border-slate-300 px-3 py-2 text-sm"
                  />
                </label>
                <label className="flex items-center gap-2 text-sm text-slate-700">
                  <input
                    type="checkbox"
                    checked={Boolean(groupValues.require_2fa_admins ?? false)}
                    onChange={(e) =>
                      setField('require_2fa_admins', e.target.checked)
                    }
                  />
                  <span>Require TOTP 2FA for administrator accounts</span>
                </label>
                <p className="text-xs text-slate-500">
                  Turn on 2FA for your own account first. Other administrators must set it up
                  before they can continue.
                </p>
              </>
            )}

            {activeTab === 'integrations' && (
              <>
                <p className="rounded-xl border border-slate-200 bg-slate-50 p-3 text-xs text-slate-600">
                  ZeroBlocks runs 100% offline/self-hosted by default. Optional V1
                  cloud adapters target Cloudflare (R2 storage &amp; backups, CDN cache
                  purge, and Turnstile). All tokens and secret keys are encrypted at rest
                  with AES-256-GCM and never displayed in plaintext.
                </p>
                <label className="flex items-center gap-2 text-sm text-slate-700">
                  <input
                    type="checkbox"
                    checked={Boolean(groupValues.cloudflare_enabled ?? false)}
                    onChange={(e) =>
                      setField('cloudflare_enabled', e.target.checked)
                    }
                  />
                  <span>Enable Cloudflare integration</span>
                </label>

                <div className="grid gap-4 sm:grid-cols-2">
                  <label className="block text-sm">
                    <span className="font-medium text-slate-700">
                      Cloudflare Account ID
                    </span>
                    <input
                      type="text"
                      value={String(groupValues.cloudflare_account_id ?? '')}
                      onChange={(e) =>
                        setField('cloudflare_account_id', e.target.value)
                      }
                      className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                    />
                  </label>
                  <label className="block text-sm">
                    <span className="font-medium text-slate-700">
                      Cloudflare Zone ID
                    </span>
                    <input
                      type="text"
                      value={String(groupValues.cloudflare_zone_id ?? '')}
                      onChange={(e) =>
                        setField('cloudflare_zone_id', e.target.value)
                      }
                      className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                    />
                  </label>
                </div>

                <label className="block text-sm">
                  <span className="font-medium text-slate-700">
                    Cloudflare API Token (Zone Cache Purge){' '}
                    {Boolean(groupValues.cloudflare_api_token_set) && (
                      <span className="text-xs font-normal text-emerald-700">(Encrypted &amp; Set)</span>
                    )}
                  </span>
                  <input
                    type="password"
                    value={String(groupValues.cloudflare_api_token ?? '')}
                    onChange={(e) =>
                      setField('cloudflare_api_token', e.target.value)
                    }
                    placeholder={
                      groupValues.cloudflare_api_token_set
                        ? 'Leave blank to keep existing token'
                        : 'Paste scoped Cloudflare API token'
                    }
                    className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                  />
                </label>

                <div className="grid gap-4 sm:grid-cols-2">
                  <label className="block text-sm">
                    <span className="font-medium text-slate-700">R2 Bucket Name</span>
                    <input
                      type="text"
                      value={String(groupValues.cloudflare_r2_bucket ?? '')}
                      onChange={(e) =>
                        setField('cloudflare_r2_bucket', e.target.value)
                      }
                      className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                    />
                  </label>
                  <label className="block text-sm">
                    <span className="font-medium text-slate-700">R2 Backup Prefix</span>
                    <input
                      type="text"
                      value={String(groupValues.cloudflare_r2_backup_prefix ?? 'backups/')}
                      onChange={(e) =>
                        setField('cloudflare_r2_backup_prefix', e.target.value)
                      }
                      className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                    />
                  </label>
                </div>

                <div className="grid gap-4 sm:grid-cols-2">
                  <label className="block text-sm">
                    <span className="font-medium text-slate-700">
                      R2 Access Key ID{' '}
                      {Boolean(groupValues.cloudflare_r2_access_key_id_set) && (
                        <span className="text-xs font-normal text-emerald-700">(Set)</span>
                      )}
                    </span>
                    <input
                      type="password"
                      value={String(groupValues.cloudflare_r2_access_key_id ?? '')}
                      onChange={(e) =>
                        setField('cloudflare_r2_access_key_id', e.target.value)
                      }
                      placeholder={
                        groupValues.cloudflare_r2_access_key_id_set
                          ? 'Leave blank to keep existing key'
                          : 'R2 Access Key ID'
                      }
                      className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                    />
                  </label>
                  <label className="block text-sm">
                    <span className="font-medium text-slate-700">
                      R2 Secret Access Key{' '}
                      {Boolean(groupValues.cloudflare_r2_secret_access_key_set) && (
                        <span className="text-xs font-normal text-emerald-700">(Set)</span>
                      )}
                    </span>
                    <input
                      type="password"
                      value={String(groupValues.cloudflare_r2_secret_access_key ?? '')}
                      onChange={(e) =>
                        setField('cloudflare_r2_secret_access_key', e.target.value)
                      }
                      placeholder={
                        groupValues.cloudflare_r2_secret_access_key_set
                          ? 'Leave blank to keep existing secret'
                          : 'R2 Secret Access Key'
                      }
                      className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                    />
                  </label>
                </div>

                <div className="grid gap-4 sm:grid-cols-2">
                  <label className="block text-sm">
                    <span className="font-medium text-slate-700">
                      Turnstile Site Key
                    </span>
                    <input
                      type="text"
                      value={String(groupValues.turnstile_site_key ?? '')}
                      onChange={(e) =>
                        setField('turnstile_site_key', e.target.value)
                      }
                      className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                    />
                  </label>
                  <label className="block text-sm">
                    <span className="font-medium text-slate-700">
                      Turnstile Secret Key{' '}
                      {Boolean(groupValues.turnstile_secret_key_set) && (
                        <span className="text-xs font-normal text-emerald-700">(Set)</span>
                      )}
                    </span>
                    <input
                      type="password"
                      value={String(groupValues.turnstile_secret_key ?? '')}
                      onChange={(e) =>
                        setField('turnstile_secret_key', e.target.value)
                      }
                      placeholder={
                        groupValues.turnstile_secret_key_set
                          ? 'Leave blank to keep existing secret'
                          : 'Turnstile Secret Key'
                      }
                      className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                    />
                  </label>
                </div>

                <p className="text-xs text-slate-500">
                  With both Turnstile keys set, signing in requires the challenge. Check it in
                  a private window before you sign out. If wrong keys lock you out, start the
                  server with <code>ZEROBLOCKS_DISABLE_TURNSTILE=true</code>.
                </p>

                <label className="block text-sm">
                  <span className="font-medium text-slate-700">
                    Trusted Proxy CIDRs (comma-separated, for CF-Connecting-IP)
                  </span>
                  <input
                    type="text"
                    value={String(groupValues.trusted_proxy_cidrs ?? '')}
                    onChange={(e) =>
                      setField('trusted_proxy_cidrs', e.target.value)
                    }
                    placeholder="173.245.48.0/20, 103.21.244.0/22"
                    className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
                  />
                </label>

                <div className="pt-2">
                  <button
                    type="button"
                    disabled={purging}
                    onClick={() => void handlePurgeCache()}
                    className="rounded-lg border border-slate-300 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50 disabled:opacity-60"
                  >
                    {purging ? 'Purging CDN Cache...' : 'Purge All Cloudflare CDN Cache'}
                  </button>
                </div>
              </>
            )}

            {error && <p className="text-sm text-rose-600">{error}</p>}
            {message && <p className="text-sm text-emerald-700">{message}</p>}

            <button
              type="submit"
              disabled={saving}
              className="rounded-lg bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-60"
            >
              {saving ? 'Saving...' : 'Save Changes'}
            </button>
          </form>
        )}
      </div>
    </div>
  );
}
