import { useCallback, useEffect, useState, type FormEvent } from 'react';
import {
  bulkContentAction,
  createTerm,
  deleteTerm,
  listContents,
  listTerms,
  type ContentStatus,
  type ContentType,
  type ContentView,
  type TermView,
  type UserView,
} from '../lib/api';
import { IconPlus, IconSearch, IconTrash } from '../components/Icons';

export interface ContentListPageProps {
  type: ContentType;
  user: UserView;
  onNavigate: (path: string) => void;
}

const STATUS_BADGES: Record<ContentStatus, string> = {
  published: 'bg-emerald-50 text-emerald-700 border-emerald-200',
  scheduled: 'bg-sky-50 text-sky-700 border-sky-200',
  pending: 'bg-amber-50 text-amber-700 border-amber-200',
  draft: 'bg-slate-100 text-slate-600 border-slate-200',
  trash: 'bg-rose-50 text-rose-700 border-rose-200',
};

export function ContentListPage({ type, user, onNavigate }: ContentListPageProps) {
  const [items, setItems] = useState<ContentView[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

  const [search, setSearch] = useState('');
  const [statusFilter, setStatusFilter] = useState('');
  const [termFilter, setTermFilter] = useState('');
  const [selectedIds, setSelectedIds] = useState<string[]>([]);
  const [bulkBusy, setBulkBusy] = useState(false);

  const [terms, setTerms] = useState<TermView[]>([]);
  const [tab, setTab] = useState<'list' | 'taxonomies'>('list');

  // Taxonomy creation form state
  const [termTax, setTermTax] = useState<'category' | 'tag'>('category');
  const [termName, setTermName] = useState('');
  const [termParent, setTermParent] = useState('');
  const [termDesc, setTermDesc] = useState('');
  const [termMsg, setTermMsg] = useState('');

  const isEditorPlus = user.role === 'admin' || user.role === 'editor';
  const canCreate = type === 'post' ? user.role !== 'subscriber' : isEditorPlus;
  const basePath = type === 'post' ? '/posts' : '/pages';
  const labelPlural = type === 'post' ? 'Posts' : 'Pages';
  const labelSingular = type === 'post' ? 'Post' : 'Page';

  const loadData = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const [contentRes, termsRes] = await Promise.all([
        listContents({
          type,
          status: statusFilter || undefined,
          term_id: termFilter || undefined,
          search: search.trim() || undefined,
          limit: 100,
        }),
        type === 'post' ? listTerms() : Promise.resolve([]),
      ]);
      setItems(contentRes.items);
      setTotal(contentRes.total);
      setTerms(termsRes);
      setSelectedIds([]);
    } catch (err) {
      setError(err instanceof Error ? err.message : `Failed to load ${labelPlural.toLowerCase()}`);
    } finally {
      setLoading(false);
    }
  }, [type, statusFilter, termFilter, search, labelPlural]);

  useEffect(() => {
    void loadData();
  }, [loadData]);

  const categories = terms.filter((t) => t.taxonomy === 'category');
  const tags = terms.filter((t) => t.taxonomy === 'tag');
  const termById = new Map(terms.map((t) => [t.id, t]));

  function toggleSelectAll() {
    if (selectedIds.length === items.length) {
      setSelectedIds([]);
    } else {
      setSelectedIds(items.map((i) => i.id));
    }
  }

  function toggleSelect(id: string) {
    setSelectedIds((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    );
  }

  async function handleBulk(action: 'publish' | 'draft' | 'pending' | 'trash' | 'delete') {
    if (selectedIds.length === 0) return;
    if (action === 'delete' && !window.confirm(`Permanently delete ${selectedIds.length} item(s)?`)) {
      return;
    }
    setBulkBusy(true);
    setError('');
    try {
      await bulkContentAction(selectedIds, action);
      await loadData();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Bulk action failed');
    } finally {
      setBulkBusy(false);
    }
  }

  async function handleCreateTerm(e: FormEvent) {
    e.preventDefault();
    if (!termName.trim()) return;
    setTermMsg('');
    setError('');
    try {
      await createTerm({
        taxonomy: termTax,
        name: termName.trim(),
        parent_id: termTax === 'category' ? termParent : '',
        description: termDesc.trim(),
      });
      setTermName('');
      setTermParent('');
      setTermDesc('');
      setTermMsg(`${termTax === 'category' ? 'Category' : 'Tag'} created.`);
      const updated = await listTerms();
      setTerms(updated);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create term');
    }
  }

  async function handleDeleteTerm(id: string) {
    if (!window.confirm('Delete this term?')) return;
    try {
      await deleteTerm(id);
      setTerms((prev) => prev.filter((t) => t.id !== id));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete term');
    }
  }

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200/80 pb-4">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-slate-900">{labelPlural}</h1>
          <p className="text-xs tabular-nums text-slate-500">
            {total} {total === 1 ? labelSingular.toLowerCase() : labelPlural.toLowerCase()}
          </p>
        </div>

        <div className="flex items-center gap-2">
          {type === 'post' && (
            <div role="tablist" aria-label="Post views" className="inline-flex rounded-lg border border-slate-200 bg-white p-0.5 text-xs font-medium">
              <button
                type="button"
                role="tab"
                aria-selected={tab === 'list'}
                onClick={() => setTab('list')}
                className={`rounded-md px-3 py-1.5 transition-colors ${
                  tab === 'list' ? 'bg-slate-900 text-white' : 'text-slate-600 hover:text-slate-900'
                }`}
              >
                All Posts
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={tab === 'taxonomies'}
                onClick={() => setTab('taxonomies')}
                className={`rounded-md px-3 py-1.5 transition-colors ${
                  tab === 'taxonomies' ? 'bg-slate-900 text-white' : 'text-slate-600 hover:text-slate-900'
                }`}
              >
                Categories & Tags
              </button>
            </div>
          )}

          {canCreate && (
            <button
              type="button"
              onClick={() => onNavigate(`${basePath}/new`)}
              className="zb-btn-primary"
            >
              <IconPlus className="h-3.5 w-3.5" aria-hidden="true" />
              <span>New {labelSingular}</span>
            </button>
          )}
        </div>
      </div>

      {error && (
        <div className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-xs text-rose-700">
          {error}
        </div>
      )}

      {tab === 'taxonomies' && type === 'post' ? (
        <div className="grid gap-6 lg:grid-cols-3">
          <form
            onSubmit={(e) => void handleCreateTerm(e)}
            className="space-y-4 rounded-2xl border border-slate-200 bg-white p-5"
          >
            <h2 className="text-sm font-semibold text-slate-900">Add Category or Tag</h2>
            <div className="flex gap-2">
              <button
                type="button"
                onClick={() => setTermTax('category')}
                className={`flex-1 rounded-lg border px-3 py-1.5 text-xs font-medium ${
                  termTax === 'category'
                    ? 'border-slate-900 bg-slate-900 text-white'
                    : 'border-slate-200 text-slate-600'
                }`}
              >
                Category
              </button>
              <button
                type="button"
                onClick={() => setTermTax('tag')}
                className={`flex-1 rounded-lg border px-3 py-1.5 text-xs font-medium ${
                  termTax === 'tag'
                    ? 'border-slate-900 bg-slate-900 text-white'
                    : 'border-slate-200 text-slate-600'
                }`}
              >
                Tag
              </button>
            </div>

            <div>
              <label className="mb-1 block text-xs font-medium text-slate-700">Name</label>
              <input
                type="text"
                required
                value={termName}
                onChange={(e) => setTermName(e.target.value)}
                placeholder={termTax === 'category' ? 'Engineering' : 'golang'}
                className="w-full rounded-lg border border-slate-200 px-3 py-2 text-sm outline-none focus:border-slate-900"
              />
            </div>

            {termTax === 'category' && (
              <div>
                <label className="mb-1 block text-xs font-medium text-slate-700">
                  Parent Category (optional)
                </label>
                <select
                  value={termParent}
                  onChange={(e) => setTermParent(e.target.value)}
                  className="w-full rounded-lg border border-slate-200 px-3 py-2 text-sm outline-none focus:border-slate-900"
                >
                  <option value="">None (top-level)</option>
                  {categories.map((cat) => (
                    <option key={cat.id} value={cat.id}>
                      {cat.name}
                    </option>
                  ))}
                </select>
              </div>
            )}

            <div>
              <label className="mb-1 block text-xs font-medium text-slate-700">Description</label>
              <textarea
                rows={2}
                value={termDesc}
                onChange={(e) => setTermDesc(e.target.value)}
                className="w-full rounded-lg border border-slate-200 px-3 py-2 text-sm outline-none focus:border-slate-900"
              />
            </div>

            {termMsg && <p className="text-xs text-emerald-700">{termMsg}</p>}

            <button
              type="submit"
              className="w-full rounded-lg bg-slate-900 px-4 py-2 text-xs font-medium text-white hover:bg-slate-800"
            >
              Create {termTax === 'category' ? 'Category' : 'Tag'}
            </button>
          </form>

          <div className="space-y-4 lg:col-span-2">
            <div className="rounded-2xl border border-slate-200 bg-white p-5">
              <h3 className="mb-3 text-sm font-semibold text-slate-900">
                Categories ({categories.length})
              </h3>
              {categories.length === 0 ? (
                <p className="text-xs text-slate-500">No categories yet.</p>
              ) : (
                <ul className="divide-y divide-slate-100">
                  {categories.map((c) => {
                    const parent = c.parent_id ? termById.get(c.parent_id) : undefined;
                    return (
                      <li key={c.id} className="flex items-center justify-between py-2.5 text-sm">
                        <div>
                          <span className="font-medium text-slate-900">{c.name}</span>
                          {parent && (
                            <span className="ml-2 rounded bg-slate-100 px-1.5 py-0.5 text-[11px] text-slate-500">
                              parent: {parent.name}
                            </span>
                          )}
                          <span className="ml-2 font-mono text-xs text-slate-400">/{c.slug}</span>
                        </div>
                        {isEditorPlus && (
                          <button
                            type="button"
                            onClick={() => void handleDeleteTerm(c.id)}
                            className="rounded p-1 text-slate-400 hover:bg-rose-50 hover:text-rose-600"
                            title="Delete category"
                          >
                            <IconTrash className="h-3.5 w-3.5" />
                          </button>
                        )}
                      </li>
                    );
                  })}
                </ul>
              )}
            </div>

            <div className="rounded-2xl border border-slate-200 bg-white p-5">
              <h3 className="mb-3 text-sm font-semibold text-slate-900">
                Tags ({tags.length})
              </h3>
              {tags.length === 0 ? (
                <p className="text-xs text-slate-500">No tags yet.</p>
              ) : (
                <div className="flex flex-wrap gap-2">
                  {tags.map((t) => (
                    <span
                      key={t.id}
                      className="inline-flex items-center gap-1.5 rounded-full border border-slate-200 bg-slate-50 px-3 py-1 text-xs text-slate-700"
                    >
                      <span>#{t.name}</span>
                      {isEditorPlus && (
                        <button
                          type="button"
                          onClick={() => void handleDeleteTerm(t.id)}
                          className="text-slate-400 hover:text-rose-600"
                          title="Delete tag"
                        >
                          ×
                        </button>
                      )}
                    </span>
                  ))}
                </div>
              )}
            </div>
          </div>
        </div>
      ) : (
        <>
          {/* Filter & Search Bar */}
          <div className="zb-card flex flex-wrap items-center gap-3 p-3">
            <div className="flex min-w-52 flex-1 items-center gap-2 rounded-lg border border-slate-200 bg-slate-50/70 px-3 py-1.5">
              <IconSearch className="h-4 w-4 text-slate-400" aria-hidden="true" />
              <input
                type="text"
                aria-label={`Search ${labelPlural.toLowerCase()}`}
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={`Search ${labelPlural.toLowerCase()} by title or slug…`}
                className="w-full rounded bg-transparent text-sm text-slate-900 placeholder:text-slate-400 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900"
              />
            </div>

            <select
              aria-label="Filter by status"
              value={statusFilter}
              onChange={(e) => setStatusFilter(e.target.value)}
              className="rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 focus-visible:border-slate-900 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-slate-900"
            >
              <option value="">All Active Statuses</option>
              <option value="published">Published</option>
              <option value="scheduled">Scheduled</option>
              <option value="pending">Pending Review</option>
              <option value="draft">Draft</option>
              <option value="trash">Trash</option>
            </select>

            {type === 'post' && categories.length > 0 && (
              <select
                aria-label="Filter by category"
                value={termFilter}
                onChange={(e) => setTermFilter(e.target.value)}
                className="rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 focus-visible:border-slate-900 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-slate-900"
              >
                <option value="">All Categories</option>
                {categories.map((cat) => (
                  <option key={cat.id} value={cat.id}>
                    {cat.name}
                  </option>
                ))}
              </select>
            )}
          </div>

          {/* Bulk Action Bar */}
          {selectedIds.length > 0 && (
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-900 bg-slate-900 px-4 py-2.5 text-xs text-white">
              <span>{selectedIds.length} selected</span>
              <div className="flex flex-wrap items-center gap-2">
                {user.role !== 'contributor' && (
                  <button
                    type="button"
                    disabled={bulkBusy}
                    onClick={() => void handleBulk('publish')}
                    className="rounded-lg bg-emerald-600 px-2.5 py-1 font-medium text-white hover:bg-emerald-500 disabled:opacity-50"
                  >
                    Publish
                  </button>
                )}
                <button
                  type="button"
                  disabled={bulkBusy}
                  onClick={() => void handleBulk('draft')}
                  className="rounded-lg bg-slate-700 px-2.5 py-1 font-medium text-white hover:bg-slate-600 disabled:opacity-50"
                >
                  Move to Draft
                </button>
                <button
                  type="button"
                  disabled={bulkBusy}
                  onClick={() => void handleBulk('trash')}
                  className="rounded-lg bg-amber-600 px-2.5 py-1 font-medium text-white hover:bg-amber-500 disabled:opacity-50"
                >
                  Trash
                </button>
                <button
                  type="button"
                  disabled={bulkBusy}
                  onClick={() => void handleBulk('delete')}
                  className="rounded-lg bg-rose-600 px-2.5 py-1 font-medium text-white hover:bg-rose-500 disabled:opacity-50"
                >
                  Delete Permanently
                </button>
              </div>
            </div>
          )}

          {/* Table */}
          <div className="zb-card overflow-hidden">
            {loading ? (
              <div className="p-10 text-center text-sm text-slate-500">Loading...</div>
            ) : items.length === 0 ? (
              <div className="p-10 text-center">
                <p className="text-sm font-medium text-slate-800">
                  No {labelPlural.toLowerCase()} found
                </p>
                <p className="mt-1 text-xs text-slate-500">
                  Create your first {labelSingular.toLowerCase()} or adjust your filters.
                </p>
              </div>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-left text-sm">
                  <thead className="border-b border-slate-200 bg-slate-50 text-xs font-medium text-slate-500">
                    <tr>
                      <th className="w-10 px-4 py-3">
                        <input
                          type="checkbox"
                          checked={selectedIds.length === items.length && items.length > 0}
                          onChange={toggleSelectAll}
                          aria-label="Select all"
                        />
                      </th>
                      <th className="px-4 py-3">Title</th>
                      <th className="px-4 py-3">Status</th>
                      {type === 'post' && <th className="px-4 py-3">Terms</th>}
                      <th className="px-4 py-3">Updated</th>
                      <th className="px-4 py-3 text-right">Actions</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-slate-100">
                    {items.map((item) => (
                      <tr key={item.id} className="hover:bg-slate-50/70">
                        <td className="px-4 py-3">
                          <input
                            type="checkbox"
                            checked={selectedIds.includes(item.id)}
                            onChange={() => toggleSelect(item.id)}
                            aria-label={`Select ${item.title}`}
                          />
                        </td>
                        <td className="px-4 py-3">
                          <button
                            type="button"
                            onClick={() => onNavigate(`${basePath}/${item.id}`)}
                            className="text-left font-medium text-slate-900 hover:underline"
                          >
                            {item.title}
                          </button>
                          <div className="font-mono text-xs text-slate-400">
                            {type === 'post' ? `/blog/${item.slug}` : `/${item.slug}`}
                          </div>
                        </td>
                        <td className="px-4 py-3">
                          <span
                            className={`inline-block rounded-full border px-2.5 py-0.5 text-xs font-medium capitalize ${STATUS_BADGES[item.status]}`}
                          >
                            {item.status}
                          </span>
                        </td>
                        {type === 'post' && (
                          <td className="px-4 py-3">
                            <div className="flex flex-wrap gap-1">
                              {item.term_ids.slice(0, 3).map((tid) => {
                                const t = termById.get(tid);
                                if (!t) return null;
                                return (
                                  <span
                                    key={tid}
                                    className="rounded bg-slate-100 px-1.5 py-0.5 text-xs text-slate-600"
                                  >
                                    {t.name}
                                  </span>
                                );
                              })}
                            </div>
                          </td>
                        )}
                        <td className="px-4 py-3 text-xs tabular-nums text-slate-500">
                          {new Date(item.updated_at).toLocaleDateString()}
                        </td>
                        <td className="px-4 py-3 text-right">
                          <button
                            type="button"
                            onClick={() => onNavigate(`${basePath}/${item.id}`)}
                            className="rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-100"
                          >
                            Edit
                          </button>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        </>
      )}
    </div>
  );
}
