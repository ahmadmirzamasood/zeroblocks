import { useCallback, useEffect, useState } from 'react';
import { ApiError, listAuditLogs, type AuditLogView } from '../lib/api';

const PAGE_SIZE = 30;

export function AuditLogsPage() {
  const [items, setItems] = useState<AuditLogView[]>([]);
  const [total, setTotal] = useState(0);
  const [offset, setOffset] = useState(0);
  const [search, setSearch] = useState('');
  const [resourceType, setResourceType] = useState('');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const res = await listAuditLogs({
        search: search.trim() || undefined,
        resource_type: resourceType || undefined,
        limit: PAGE_SIZE,
        offset,
      });
      setItems(res.items ?? []);
      setTotal(res.total ?? 0);
    } catch (err: unknown) {
      setError(err instanceof ApiError ? err.message : 'Failed to load audit logs.');
    } finally {
      setLoading(false);
    }
  }, [offset, resourceType, search]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight text-slate-900">
          Audit Logs
        </h1>
        <p className="mt-1 text-sm text-slate-600">
          Immutable security and administrative event trail across authentication,
          content, themes, plugins, webhooks, and backups.
        </p>
      </div>

      <div className="flex flex-wrap items-center gap-3">
        <input
          type="text"
          value={search}
          onChange={(e) => {
            setOffset(0);
            setSearch(e.target.value);
          }}
          placeholder="Search action, resource, IP, metadata..."
          className="w-72 rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm"
        />
        <select
          value={resourceType}
          onChange={(e) => {
            setOffset(0);
            setResourceType(e.target.value);
          }}
          className="rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm"
        >
          <option value="">All Resources</option>
          <option value="user">Users / Auth</option>
          <option value="content">Content</option>
          <option value="media">Media</option>
          <option value="theme">Themes</option>
          <option value="plugin">Plugins</option>
          <option value="webhook">Webhooks</option>
          <option value="backup">Backups</option>
          <option value="settings">Settings</option>
        </select>
        <span className="ml-auto text-xs text-slate-500">
          {total} total event{total === 1 ? '' : 's'}
        </span>
      </div>

      {error && (
        <div className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700">
          {error}
        </div>
      )}

      <div className="overflow-hidden rounded-2xl border border-slate-200 bg-white">
        {loading ? (
          <p className="p-6 text-sm text-slate-500">Loading audit trail...</p>
        ) : items.length === 0 ? (
          <p className="p-6 text-sm text-slate-500">No matching audit events found.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="bg-slate-50 text-slate-500 uppercase">
                <tr>
                  <th className="px-4 py-2.5">Timestamp</th>
                  <th className="px-4 py-2.5">Action</th>
                  <th className="px-4 py-2.5">Resource</th>
                  <th className="px-4 py-2.5">IP</th>
                  <th className="px-4 py-2.5">Metadata</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100">
                {items.map((item) => (
                  <tr key={item.id}>
                    <td className="whitespace-nowrap px-4 py-2.5 text-slate-500">
                      {new Date(item.created_at).toLocaleString()}
                    </td>
                    <td className="px-4 py-2.5 font-mono font-medium text-slate-900">
                      {item.action}
                    </td>
                    <td className="px-4 py-2.5 text-slate-600">
                      <span className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px]">
                        {item.resource_type || 'system'}
                      </span>
                      {item.resource_id && (
                        <span className="ml-1.5 font-mono text-[11px] text-slate-400">
                          {item.resource_id.slice(0, 12)}
                        </span>
                      )}
                    </td>
                    <td className="whitespace-nowrap px-4 py-2.5 font-mono text-slate-500">
                      {item.ip || '—'}
                    </td>
                    <td className="max-w-md truncate px-4 py-2.5 font-mono text-[11px] text-slate-500">
                      {JSON.stringify(item.meta)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {total > PAGE_SIZE && (
        <div className="flex items-center justify-between text-xs text-slate-600">
          <button
            type="button"
            disabled={offset === 0}
            onClick={() => setOffset(Math.max(0, offset - PAGE_SIZE))}
            className="rounded-lg border border-slate-300 bg-white px-3 py-1.5 disabled:opacity-50"
          >
            Previous
          </button>
          <span>
            Showing {offset + 1}–{Math.min(offset + PAGE_SIZE, total)} of {total}
          </span>
          <button
            type="button"
            disabled={offset + PAGE_SIZE >= total}
            onClick={() => setOffset(offset + PAGE_SIZE)}
            className="rounded-lg border border-slate-300 bg-white px-3 py-1.5 disabled:opacity-50"
          >
            Next
          </button>
        </div>
      )}
    </div>
  );
}
