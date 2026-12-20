import { useCallback, useEffect, useState } from 'react';
import {
  deleteMenu,
  listContents,
  listMenus,
  upsertMenu,
  type ContentView,
  type MenuItem,
  type MenuView,
} from '../lib/api';
import { IconPlus, IconTrash } from '../components/Icons';

function newItemId(): string {
  return `mi_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 7)}`;
}

export function MenusPage() {
  const [menus, setMenus] = useState<MenuView[]>([]);
  const [pages, setPages] = useState<ContentView[]>([]);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const [location, setLocation] = useState('primary');
  const [name, setName] = useState('Primary Navigation');
  const [items, setItems] = useState<MenuItem[]>([]);

  const [customLabel, setCustomLabel] = useState('');
  const [customURL, setCustomURL] = useState('/');

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const [menuList, pagesRes] = await Promise.all([
        listMenus(),
        listContents({ type: 'page', limit: 50 }),
      ]);
      setMenus(menuList);
      setPages(pagesRes.items);
      if (menuList.length > 0) {
        const first = menuList[0];
        setLocation(first.location);
        setName(first.name);
        setItems(first.items ?? []);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load menus');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  function selectLocation(loc: string) {
    setLocation(loc);
    setNotice('');
    const found = menus.find((m) => m.location === loc);
    if (found) {
      setName(found.name);
      setItems(found.items ?? []);
    } else {
      setName(loc === 'primary' ? 'Primary Navigation' : loc === 'footer' ? 'Footer Links' : loc);
      setItems([]);
    }
  }

  function addCustomLink() {
    if (!customLabel.trim()) return;
    setItems((prev) => [
      ...prev,
      {
        id: newItemId(),
        label: customLabel.trim(),
        url: customURL.trim() || '/',
        children: [],
      },
    ]);
    setCustomLabel('');
    setCustomURL('/');
  }

  function addPageLink(p: ContentView) {
    setItems((prev) => [
      ...prev,
      {
        id: newItemId(),
        label: p.title,
        url: `/${p.slug}`,
        content_id: p.id,
        children: [],
      },
    ]);
  }

  function updateItemRecursive(
    list: MenuItem[],
    id: string,
    updater: (item: MenuItem) => MenuItem,
  ): MenuItem[] {
    return list.map((it) => {
      if (it.id === id) {
        return updater(it);
      }
      if (it.children && it.children.length > 0) {
        return { ...it, children: updateItemRecursive(it.children, id, updater) };
      }
      return it;
    });
  }

  function removeItemRecursive(list: MenuItem[], id: string): MenuItem[] {
    return list
      .filter((it) => it.id !== id)
      .map((it) => ({
        ...it,
        children: it.children ? removeItemRecursive(it.children, id) : [],
      }));
  }

  function addChildTo(parentId: string) {
    setItems((prev) =>
      updateItemRecursive(prev, parentId, (item) => ({
        ...item,
        children: [
          ...(item.children ?? []),
          { id: newItemId(), label: 'Sub-item', url: '/', children: [] },
        ],
      })),
    );
  }

  function moveTopItem(index: number, delta: number) {
    const target = index + delta;
    if (target < 0 || target >= items.length) return;
    const copy = [...items];
    const [moved] = copy.splice(index, 1);
    copy.splice(target, 0, moved);
    setItems(copy);
  }

  async function handleSave() {
    setSaving(true);
    setError('');
    setNotice('');
    try {
      const saved = await upsertMenu({ location, name, items });
      setMenus((prev) => {
        const exists = prev.some((m) => m.location === saved.location);
        if (exists) {
          return prev.map((m) => (m.location === saved.location ? saved : m));
        }
        return [...prev, saved];
      });
      setItems(saved.items ?? []);
      setNotice(`Menu "${saved.name}" saved.`);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save menu');
    } finally {
      setSaving(false);
    }
  }

  async function handleDeleteCurrent() {
    const found = menus.find((m) => m.location === location);
    if (!found) return;
    if (!window.confirm(`Delete menu "${found.name}"?`)) return;
    try {
      await deleteMenu(found.id);
      setMenus((prev) => prev.filter((m) => m.id !== found.id));
      setItems([]);
      setNotice('Menu deleted.');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete menu');
    }
  }

  function renderTree(list: MenuItem[], depth = 0) {
    return (
      <div className={depth > 0 ? 'ml-6 mt-2 space-y-2 border-l-2 border-slate-200 pl-3' : 'space-y-2'}>
        {list.map((item, idx) => (
          <div key={item.id} className="rounded-xl border border-slate-200 bg-slate-50/60 p-3">
            <div className="flex flex-wrap items-center gap-2">
              <input
                type="text"
                value={item.label}
                onChange={(e) =>
                  setItems((prev) =>
                    updateItemRecursive(prev, item.id, (it) => ({ ...it, label: e.target.value })),
                  )
                }
                placeholder="Label"
                className="min-w-36 flex-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-900 outline-none focus:border-slate-900"
              />
              <input
                type="text"
                value={item.url}
                onChange={(e) =>
                  setItems((prev) =>
                    updateItemRecursive(prev, item.id, (it) => ({ ...it, url: e.target.value })),
                  )
                }
                placeholder="/path or https://..."
                className="min-w-44 flex-1 rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 font-mono text-xs text-slate-700 outline-none focus:border-slate-900"
              />
              <label className="flex items-center gap-1 text-[11px] text-slate-600">
                <input
                  type="checkbox"
                  checked={item.target === '_blank'}
                  onChange={(e) =>
                    setItems((prev) =>
                      updateItemRecursive(prev, item.id, (it) => ({
                        ...it,
                        target: e.target.checked ? '_blank' : undefined,
                      })),
                    )
                  }
                />
                <span>New tab</span>
              </label>

              <div className="flex items-center gap-1">
                {depth === 0 && (
                  <>
                    <button
                      type="button"
                      disabled={idx === 0}
                      onClick={() => moveTopItem(idx, -1)}
                      className="rounded border border-slate-200 bg-white px-1.5 py-1 text-[11px] text-slate-600 hover:bg-slate-100 disabled:opacity-40"
                      title="Move up"
                    >
                      ↑
                    </button>
                    <button
                      type="button"
                      disabled={idx === list.length - 1}
                      onClick={() => moveTopItem(idx, 1)}
                      className="rounded border border-slate-200 bg-white px-1.5 py-1 text-[11px] text-slate-600 hover:bg-slate-100 disabled:opacity-40"
                      title="Move down"
                    >
                      ↓
                    </button>
                  </>
                )}
                {depth < 3 && (
                  <button
                    type="button"
                    onClick={() => addChildTo(item.id)}
                    className="rounded border border-slate-200 bg-white px-2 py-1 text-[11px] font-medium text-slate-700 hover:bg-slate-100"
                  >
                    + Sub
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => setItems((prev) => removeItemRecursive(prev, item.id))}
                  className="rounded p-1 text-slate-400 hover:bg-rose-50 hover:text-rose-600"
                  title="Remove item"
                >
                  <IconTrash className="h-3.5 w-3.5" />
                </button>
              </div>
            </div>

            {item.children && item.children.length > 0 && renderTree(item.children, depth + 1)}
          </div>
        ))}
      </div>
    );
  }

  if (loading) {
    return <div className="p-8 text-sm text-slate-500">Loading menus...</div>;
  }

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold text-slate-900">Navigation Menus</h1>
          <p className="text-sm text-slate-500">
            Configure nested navigation trees for theme menu slots.
          </p>
        </div>

        <div className="flex items-center gap-2">
          {menus.some((m) => m.location === location) && (
            <button
              type="button"
              onClick={() => void handleDeleteCurrent()}
              className="rounded-lg border border-rose-200 bg-white px-3 py-1.5 text-xs font-medium text-rose-600 hover:bg-rose-50"
            >
              Delete Menu
            </button>
          )}
          <button
            type="button"
            disabled={saving}
            onClick={() => void handleSave()}
            className="rounded-lg bg-slate-900 px-4 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
          >
            {saving ? 'Saving...' : 'Save Menu'}
          </button>
        </div>
      </div>

      {error && (
        <div className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-xs text-rose-700">
          {error}
        </div>
      )}
      {notice && (
        <div className="rounded-xl border border-emerald-200 bg-emerald-50 px-4 py-2.5 text-xs text-emerald-700">
          {notice}
        </div>
      )}

      <div className="grid gap-6 lg:grid-cols-3">
        {/* Left: Add Links */}
        <div className="space-y-4">
          <div className="rounded-2xl border border-slate-200 bg-white p-4 space-y-3">
            <h2 className="text-sm font-semibold text-slate-900">Menu Slot</h2>
            <div>
              <label className="mb-1 block text-xs font-medium text-slate-700">Location</label>
              <select
                value={location}
                onChange={(e) => selectLocation(e.target.value)}
                className="w-full rounded-lg border border-slate-200 px-3 py-1.5 text-xs outline-none focus:border-slate-900"
              >
                <option value="primary">primary (Header)</option>
                <option value="footer">footer (Footer)</option>
                <option value="sidebar">sidebar</option>
              </select>
            </div>
            <div>
              <label className="mb-1 block text-xs font-medium text-slate-700">Display Name</label>
              <input
                type="text"
                value={name}
                onChange={(e) => setName(e.target.value)}
                className="w-full rounded-lg border border-slate-200 px-3 py-1.5 text-xs outline-none focus:border-slate-900"
              />
            </div>
          </div>

          <div className="rounded-2xl border border-slate-200 bg-white p-4 space-y-3">
            <h2 className="text-sm font-semibold text-slate-900">Add Custom Link</h2>
            <div>
              <label className="mb-1 block text-xs font-medium text-slate-700">Label</label>
              <input
                type="text"
                value={customLabel}
                onChange={(e) => setCustomLabel(e.target.value)}
                placeholder="Blog"
                className="w-full rounded-lg border border-slate-200 px-3 py-1.5 text-xs outline-none focus:border-slate-900"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs font-medium text-slate-700">URL</label>
              <input
                type="text"
                value={customURL}
                onChange={(e) => setCustomURL(e.target.value)}
                placeholder="/blog"
                className="w-full rounded-lg border border-slate-200 px-3 py-1.5 font-mono text-xs outline-none focus:border-slate-900"
              />
            </div>
            <button
              type="button"
              onClick={addCustomLink}
              className="inline-flex w-full items-center justify-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100"
            >
              <IconPlus className="h-3.5 w-3.5" />
              <span>Add to Menu</span>
            </button>
          </div>

          {pages.length > 0 && (
            <div className="rounded-2xl border border-slate-200 bg-white p-4 space-y-2">
              <h2 className="text-sm font-semibold text-slate-900">Add Existing Page</h2>
              <ul className="max-h-48 divide-y divide-slate-100 overflow-y-auto">
                {pages.map((p) => (
                  <li key={p.id} className="flex items-center justify-between py-2 text-xs">
                    <span className="truncate font-medium text-slate-700">{p.title}</span>
                    <button
                      type="button"
                      onClick={() => addPageLink(p)}
                      className="rounded border border-slate-200 px-2 py-0.5 text-[11px] text-slate-600 hover:bg-slate-100"
                    >
                      + Add
                    </button>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>

        {/* Right: Menu Tree */}
        <div className="rounded-2xl border border-slate-200 bg-white p-5 lg:col-span-2">
          <h2 className="mb-4 text-sm font-semibold text-slate-900">
            Menu Structure ({items.length} top-level)
          </h2>
          {items.length === 0 ? (
            <p className="py-12 text-center text-xs text-slate-500">
              No items yet. Add a custom link or page from the left panel.
            </p>
          ) : (
            renderTree(items)
          )}
        </div>
      </div>
    </div>
  );
}
