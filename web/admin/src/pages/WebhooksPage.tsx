import { useCallback, useEffect, useState, type FormEvent } from 'react';
import {
  ApiError,
  createWebhook,
  deleteWebhook,
  listWebhookDeliveries,
  listWebhooks,
  testWebhook,
  updateWebhook,
  type WebhookDeliveryView,
  type WebhookView,
} from '../lib/api';

const AVAILABLE_EVENTS = [
  'post.published',
  'post.updated',
  'media.uploaded',
  'theme.updated',
];

export function WebhooksPage() {
  const [webhooks, setWebhooks] = useState<WebhookView[]>([]);
  const [deliveries, setDeliveries] = useState<WebhookDeliveryView[]>([]);
  const [selectedWebhookId, setSelectedWebhookId] = useState<string>('');
  const [loading, setLoading] = useState(true);
  const [name, setName] = useState('');
  const [url, setUrl] = useState('');
  const [events, setEvents] = useState<string[]>(['post.published']);
  const [saving, setSaving] = useState(false);
  const [newSecret, setNewSecret] = useState('');
  const [message, setMessage] = useState('');
  const [error, setError] = useState('');

  const load = useCallback(async (filterWebhookId?: string) => {
    setLoading(true);
    try {
      const [hooks, logs] = await Promise.all([
        listWebhooks(),
        listWebhookDeliveries(filterWebhookId || undefined, 50),
      ]);
      setWebhooks(hooks);
      setDeliveries(logs);
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to load webhooks.');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load(selectedWebhookId);
  }, [load, selectedWebhookId]);

  function toggleEvent(ev: string) {
    setEvents((prev) =>
      prev.includes(ev) ? prev.filter((e) => e !== ev) : [...prev, ev],
    );
  }

  async function handleCreate(e: FormEvent) {
    e.preventDefault();
    setSaving(true);
    setError('');
    setMessage('');
    setNewSecret('');
    try {
      const res = await createWebhook({
        name: name.trim(),
        url: url.trim(),
        events,
        enabled: true,
      });
      setNewSecret(res.secret);
      setName('');
      setUrl('');
      setEvents(['post.published']);
      setMessage(`Webhook "${res.webhook.name}" created. Copy the signing secret below now.`);
      await load(selectedWebhookId);
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to create webhook.');
    } finally {
      setSaving(false);
    }
  }

  async function handleToggleEnabled(hook: WebhookView) {
    setError('');
    try {
      await updateWebhook(hook.id, {
        name: hook.name,
        url: hook.url,
        events: hook.events,
        enabled: !hook.enabled,
      });
      await load(selectedWebhookId);
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to update webhook.');
    }
  }

  async function handleTest(hook: WebhookView) {
    setError('');
    setMessage('');
    try {
      const del = await testWebhook(hook.id);
      setMessage(
        del.success
          ? `Test delivery succeeded (HTTP ${del.status_code}, ${del.duration_ms}ms).`
          : `Test delivery failed: ${del.error_message || `HTTP ${del.status_code}`}`,
      );
      await load(selectedWebhookId);
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Test delivery failed.');
    }
  }

  async function handleDelete(hook: WebhookView) {
    if (!window.confirm(`Delete webhook "${hook.name}"?`)) return;
    setError('');
    try {
      await deleteWebhook(hook.id);
      await load(selectedWebhookId);
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to delete webhook.');
    }
  }

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight text-slate-900">
          Outgoing Webhooks
        </h1>
        <p className="mt-1 text-sm text-slate-600">
          Deliver HMAC-SHA256 signed events (<code>X-ZeroBlocks-Signature</code>) with
          exponential backoff retries and SSRF-safe outbound requests.
        </p>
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
      {newSecret && (
        <div className="rounded-xl border border-amber-200 bg-amber-50 p-4 text-sm text-amber-900">
          <p className="font-semibold">Signing Secret (shown once):</p>
          <code className="mt-1 block break-all rounded bg-white px-3 py-2 font-mono text-xs">
            {newSecret}
          </code>
        </div>
      )}

      {/* Create form */}
      <form
        onSubmit={handleCreate}
        className="rounded-2xl border border-slate-200 bg-white p-5 space-y-4"
      >
        <h2 className="text-sm font-semibold text-slate-900">Add Webhook Endpoint</h2>
        <div className="grid gap-4 sm:grid-cols-2">
          <label className="block text-sm">
            <span className="font-medium text-slate-700">Name</span>
            <input
              type="text"
              required
              value={name}
              onChange={(e) => setName(e.target.value)}
              placeholder="Cloudflare Pages Rebuild"
              className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 text-sm"
            />
          </label>
          <label className="block text-sm">
            <span className="font-medium text-slate-700">Endpoint URL</span>
            <input
              type="url"
              required
              value={url}
              onChange={(e) => setUrl(e.target.value)}
              placeholder="https://example.com/webhooks/zeroblocks"
              className="mt-1 w-full rounded-lg border border-slate-300 px-3 py-2 font-mono text-sm"
            />
          </label>
        </div>

        <div>
          <span className="block text-xs font-semibold tracking-wider text-slate-500 uppercase">
            Subscribed Events
          </span>
          <div className="mt-2 flex flex-wrap gap-3">
            {AVAILABLE_EVENTS.map((ev) => (
              <label key={ev} className="flex items-center gap-1.5 text-xs text-slate-700">
                <input
                  type="checkbox"
                  checked={events.includes(ev)}
                  onChange={() => toggleEvent(ev)}
                />
                <span className="font-mono">{ev}</span>
              </label>
            ))}
          </div>
        </div>

        <button
          type="submit"
          disabled={saving || events.length === 0}
          className="rounded-lg bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800 disabled:opacity-60"
        >
          {saving ? 'Creating...' : 'Create Webhook'}
        </button>
      </form>

      {/* Configured Webhooks */}
      <div className="rounded-2xl border border-slate-200 bg-white overflow-hidden">
        <div className="border-b border-slate-200 px-5 py-3">
          <h2 className="text-sm font-semibold text-slate-900">Configured Endpoints</h2>
        </div>
        {loading ? (
          <p className="p-5 text-sm text-slate-500">Loading webhooks...</p>
        ) : webhooks.length === 0 ? (
          <p className="p-5 text-sm text-slate-500">No webhooks configured yet.</p>
        ) : (
          <div className="divide-y divide-slate-100">
            {webhooks.map((hook) => (
              <div
                key={hook.id}
                className="flex flex-wrap items-center justify-between gap-4 px-5 py-4"
              >
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <span className="font-medium text-sm text-slate-900">{hook.name}</span>
                    <span
                      className={`rounded-full px-2 py-0.5 text-[11px] font-medium ${
                        hook.enabled
                          ? 'bg-emerald-50 text-emerald-700'
                          : 'bg-slate-100 text-slate-600'
                      }`}
                    >
                      {hook.enabled ? 'Active' : 'Paused'}
                    </span>
                  </div>
                  <p className="mt-0.5 truncate font-mono text-xs text-slate-500">
                    {hook.url}
                  </p>
                  <div className="mt-1.5 flex flex-wrap gap-1">
                    {hook.events.map((ev) => (
                      <span
                        key={ev}
                        className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-slate-600"
                      >
                        {ev}
                      </span>
                    ))}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => void handleTest(hook)}
                    className="rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50"
                  >
                    Send Test
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleToggleEnabled(hook)}
                    className="rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50"
                  >
                    {hook.enabled ? 'Pause' : 'Enable'}
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleDelete(hook)}
                    className="rounded-lg border border-rose-200 px-2.5 py-1 text-xs font-medium text-rose-600 hover:bg-rose-50"
                  >
                    Delete
                  </button>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Delivery Logs */}
      <div className="rounded-2xl border border-slate-200 bg-white overflow-hidden">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-200 px-5 py-3">
          <h2 className="text-sm font-semibold text-slate-900">Recent Delivery Logs</h2>
          <select
            value={selectedWebhookId}
            onChange={(e) => setSelectedWebhookId(e.target.value)}
            className="rounded-lg border border-slate-300 bg-white px-2.5 py-1 text-xs"
          >
            <option value="">All Webhooks</option>
            {webhooks.map((w) => (
              <option key={w.id} value={w.id}>
                {w.name}
              </option>
            ))}
          </select>
        </div>
        {deliveries.length === 0 ? (
          <p className="p-5 text-sm text-slate-500">No deliveries recorded yet.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="bg-slate-50 text-slate-500 uppercase">
                <tr>
                  <th className="px-4 py-2.5">Status</th>
                  <th className="px-4 py-2.5">Event</th>
                  <th className="px-4 py-2.5">Attempts</th>
                  <th className="px-4 py-2.5">Latency</th>
                  <th className="px-4 py-2.5">Details</th>
                  <th className="px-4 py-2.5">Time</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100">
                {deliveries.map((d) => (
                  <tr key={d.id}>
                    <td className="px-4 py-2.5">
                      <span
                        className={`rounded-full px-2 py-0.5 font-medium ${
                          d.success
                            ? 'bg-emerald-50 text-emerald-700'
                            : 'bg-rose-50 text-rose-700'
                        }`}
                      >
                        {d.success ? `OK ${d.status_code}` : d.status_code || 'ERR'}
                      </span>
                    </td>
                    <td className="px-4 py-2.5 font-mono text-slate-700">{d.event}</td>
                    <td className="px-4 py-2.5 text-slate-600">{d.attempts}</td>
                    <td className="px-4 py-2.5 text-slate-600">{d.duration_ms}ms</td>
                    <td className="max-w-xs truncate px-4 py-2.5 text-slate-500">
                      {d.error_message || d.response_snippet || '—'}
                    </td>
                    <td className="px-4 py-2.5 text-slate-500">
                      {new Date(d.created_at).toLocaleString()}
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
