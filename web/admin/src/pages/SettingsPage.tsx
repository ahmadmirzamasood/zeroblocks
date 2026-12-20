import { useEffect, useState, type FormEvent } from 'react';
import {
  ApiError,
  getSettings,
  updateSettingsGroup,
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
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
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

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight text-slate-900">
          Settings
        </h1>
        <p className="mt-1 text-sm text-slate-600">
          Configure global site preferences, security policies, and optional
          Cloudflare integrations.
        </p>
      </div>

      {/* Tabs */}
      <div className="flex flex-wrap gap-1 border-b border-slate-200">
        {TABS.map((tab) => (
          <button
            key={tab.id}
            type="button"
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

      <div className="rounded-2xl border border-slate-200 bg-white p-6">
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
                </label>
                <label className="block text-sm">
                  <span className="font-medium text-slate-700">Homepage Display</span>
                  <select
                    value={String(groupValues.homepage_mode ?? 'latest_posts')}
                    onChange={(e) => setField('homepage_mode', e.target.value)}
                    className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm"
                  >
                    <option value="latest_posts">Latest Posts</option>
                    <option value="static_page">Static Home Page</option>
                  </select>
                </label>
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
                <label className="flex items-center gap-2 text-sm text-slate-700">
                  <input
                    type="checkbox"
                    checked={Boolean(groupValues.registration_enabled ?? false)}
                    onChange={(e) =>
                      setField('registration_enabled', e.target.checked)
                    }
                  />
                  <span>Allow public subscriber registration</span>
                </label>
              </>
            )}

            {activeTab === 'integrations' && (
              <>
                <p className="rounded-xl border border-slate-200 bg-slate-50 p-3 text-xs text-slate-600">
                  ZeroBlocks runs 100% offline/self-hosted by default. Optional V1
                  cloud adapters target Cloudflare (R2 storage & backups, CDN cache
                  purge, and Turnstile).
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
