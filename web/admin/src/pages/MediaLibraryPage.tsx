import { useCallback, useEffect, useState, type ChangeEvent, type DragEvent } from 'react';
import {
  deleteMedia,
  listMedia,
  updateMedia,
  uploadMedia,
  type MediaView,
  type UserView,
} from '../lib/api';
import { IconSearch, IconTrash, IconUpload } from '../components/Icons';

export interface MediaLibraryPageProps {
  user: UserView;
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

export function MediaLibraryPage({ user }: MediaLibraryPageProps) {
  const [items, setItems] = useState<MediaView[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [uploading, setUploading] = useState(false);
  const [dragging, setDragging] = useState(false);

  const [search, setSearch] = useState('');
  const [mimeFilter, setMimeFilter] = useState('');
  const [selected, setSelected] = useState<MediaView | null>(null);
  const [altText, setAltText] = useState('');
  const [savingAlt, setSavingAlt] = useState(false);

  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const res = await listMedia({
        mime: mimeFilter || undefined,
        search: search.trim() || undefined,
        limit: 100,
      });
      setItems(res.items);
      setTotal(res.total);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load media');
    } finally {
      setLoading(false);
    }
  }, [mimeFilter, search]);

  useEffect(() => {
    void load();
  }, [load]);

  function selectItem(m: MediaView) {
    setSelected(m);
    setAltText(m.alt_text);
    setNotice('');
  }

  async function processFiles(files: FileList | null) {
    if (!files || files.length === 0) return;
    setUploading(true);
    setError('');
    setNotice('');
    let uploadedCount = 0;
    try {
      for (const file of Array.from(files)) {
        const uploaded = await uploadMedia(file);
        setItems((prev) => [uploaded, ...prev]);
        setTotal((t) => t + 1);
        selectItem(uploaded);
        uploadedCount++;
      }
      if (uploadedCount > 0) {
        setNotice(`Uploaded ${uploadedCount} file(s).`);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Upload failed');
    } finally {
      setUploading(false);
    }
  }

  function handleFileInput(e: ChangeEvent<HTMLInputElement>) {
    void processFiles(e.target.files);
    e.target.value = '';
  }

  function handleDrop(e: DragEvent<HTMLDivElement>) {
    e.preventDefault();
    setDragging(false);
    void processFiles(e.dataTransfer.files);
  }

  async function handleSaveAlt() {
    if (!selected) return;
    setSavingAlt(true);
    setError('');
    setNotice('');
    try {
      const updated = await updateMedia(selected.id, altText);
      setSelected(updated);
      setItems((prev) => prev.map((it) => (it.id === updated.id ? updated : it)));
      setNotice('Alt text updated.');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update alt text');
    } finally {
      setSavingAlt(false);
    }
  }

  async function handleDelete(item: MediaView) {
    if (!window.confirm(`Delete "${item.filename}" permanently?`)) return;
    setError('');
    try {
      await deleteMedia(item.id);
      setItems((prev) => prev.filter((it) => it.id !== item.id));
      setTotal((t) => Math.max(0, t - 1));
      if (selected?.id === item.id) {
        setSelected(null);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete media');
    }
  }

  const canModifySelected =
    selected !== null &&
    (user.role === 'admin' || user.role === 'editor' || selected.uploader_id === user.id);

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold text-slate-900">Media Library</h1>
          <p className="text-sm text-slate-500">{total} assets</p>
        </div>

        <label className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-slate-900 px-3.5 py-2 text-xs font-medium text-white hover:bg-slate-800">
          <IconUpload className="h-3.5 w-3.5" />
          <span>{uploading ? 'Uploading...' : 'Upload Files'}</span>
          <input
            type="file"
            multiple
            className="hidden"
            disabled={uploading}
            onChange={handleFileInput}
          />
        </label>
      </div>

      {/* Drop Zone */}
      <div
        onDragOver={(e) => {
          e.preventDefault();
          setDragging(true);
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={handleDrop}
        className={`rounded-2xl border-2 border-dashed p-6 text-center transition ${
          dragging
            ? 'border-slate-900 bg-slate-100'
            : 'border-slate-200 bg-white hover:border-slate-300'
        }`}
      >
        <p className="text-sm font-medium text-slate-700">
          Drag and drop images or PDFs here
        </p>
        <p className="mt-1 text-xs text-slate-500">
          Magic-byte validated • SVGs sanitized • Pure-Go WebP & JPEG responsive thumbnails generated automatically
        </p>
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

      {/* Search & Filter */}
      <div className="flex flex-wrap items-center gap-3 rounded-2xl border border-slate-200 bg-white p-3">
        <div className="flex min-w-52 flex-1 items-center gap-2 rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5">
          <IconSearch className="h-4 w-4 text-slate-400" />
          <input
            type="text"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Search media by filename or alt text..."
            className="w-full bg-transparent text-sm text-slate-900 outline-none placeholder:text-slate-400"
          />
        </div>

        <select
          value={mimeFilter}
          onChange={(e) => setMimeFilter(e.target.value)}
          className="rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 outline-none focus:border-slate-900"
        >
          <option value="">All Types</option>
          <option value="image/">Images</option>
          <option value="application/pdf">PDF Documents</option>
        </select>
      </div>

      {/* Grid + Inspector */}
      <div className="grid gap-6 lg:grid-cols-3">
        <div className={selected ? 'lg:col-span-2' : 'lg:col-span-3'}>
          {loading ? (
            <div className="rounded-2xl border border-slate-200 bg-white p-12 text-center text-sm text-slate-500">
              Loading media...
            </div>
          ) : items.length === 0 ? (
            <div className="rounded-2xl border border-slate-200 bg-white p-12 text-center text-sm text-slate-500">
              No media assets yet. Upload files above to get started.
            </div>
          ) : (
            <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 md:grid-cols-4">
              {items.map((item) => {
                const thumb =
                  item.variants?.sm_webp?.url ??
                  item.variants?.sm_jpeg?.url ??
                  item.url;
                const isImage = item.mime_type.startsWith('image/');
                const isSelected = selected?.id === item.id;
                return (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => selectItem(item)}
                    className={`group overflow-hidden rounded-2xl border bg-white text-left transition ${
                      isSelected
                        ? 'border-slate-900 ring-2 ring-slate-900/15'
                        : 'border-slate-200 hover:border-slate-400'
                    }`}
                  >
                    <div className="flex aspect-square items-center justify-center overflow-hidden bg-slate-100">
                      {isImage ? (
                        <img
                          src={thumb}
                          alt={item.alt_text || item.filename}
                          className="h-full w-full object-cover transition group-hover:scale-105"
                          loading="lazy"
                        />
                      ) : (
                        <span className="rounded bg-slate-200 px-2 py-1 text-xs font-semibold uppercase text-slate-600">
                          {item.mime_type.split('/')[1] || 'FILE'}
                        </span>
                      )}
                    </div>
                    <div className="p-2.5">
                      <p className="truncate text-xs font-medium text-slate-800">
                        {item.filename}
                      </p>
                      <p className="text-[11px] text-slate-500">
                        {formatBytes(item.size_bytes)}
                        {item.width > 0 ? ` • ${item.width}×${item.height}` : ''}
                      </p>
                    </div>
                  </button>
                );
              })}
            </div>
          )}
        </div>

        {selected && (
          <aside className="rounded-2xl border border-slate-200 bg-white p-5 space-y-4 h-fit">
            <div className="flex items-center justify-between">
              <h2 className="text-sm font-semibold text-slate-900">Asset Details</h2>
              <button
                type="button"
                onClick={() => setSelected(null)}
                className="text-xs text-slate-500 hover:text-slate-900"
              >
                Close
              </button>
            </div>

            {selected.mime_type.startsWith('image/') && (
              <div className="overflow-hidden rounded-xl border border-slate-200 bg-slate-50">
                <img
                  src={selected.url}
                  alt={selected.alt_text || selected.filename}
                  className="max-h-52 w-full object-contain"
                />
              </div>
            )}

            <dl className="space-y-1.5 text-xs">
              <div className="flex justify-between gap-2">
                <dt className="text-slate-500">Filename</dt>
                <dd className="truncate font-medium text-slate-800">{selected.filename}</dd>
              </div>
              <div className="flex justify-between gap-2">
                <dt className="text-slate-500">MIME Type</dt>
                <dd className="font-mono text-slate-700">{selected.mime_type}</dd>
              </div>
              <div className="flex justify-between gap-2">
                <dt className="text-slate-500">Size</dt>
                <dd className="text-slate-700">{formatBytes(selected.size_bytes)}</dd>
              </div>
              {selected.width > 0 && (
                <div className="flex justify-between gap-2">
                  <dt className="text-slate-500">Dimensions</dt>
                  <dd className="text-slate-700">
                    {selected.width} × {selected.height}
                  </dd>
                </div>
              )}
              <div className="flex justify-between gap-2">
                <dt className="text-slate-500">Driver</dt>
                <dd className="uppercase text-slate-700">{selected.storage_driver}</dd>
              </div>
            </dl>

            <div>
              <label className="mb-1 block text-xs font-medium text-slate-700">Public URL</label>
              <div className="flex gap-1.5">
                <input
                  type="text"
                  readOnly
                  value={selected.url}
                  className="flex-1 rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1.5 font-mono text-[11px] text-slate-600"
                />
                <button
                  type="button"
                  onClick={() => {
                    void navigator.clipboard.writeText(selected.url);
                    setNotice('URL copied to clipboard.');
                  }}
                  className="rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50"
                >
                  Copy
                </button>
              </div>
            </div>

            {Object.keys(selected.variants || {}).length > 0 && (
              <div>
                <p className="mb-1 text-xs font-medium text-slate-700">
                  Generated Variants ({Object.keys(selected.variants).length})
                </p>
                <div className="flex flex-wrap gap-1.5">
                  {Object.entries(selected.variants).map(([key, v]) => (
                    <a
                      key={key}
                      href={v.url}
                      target="_blank"
                      rel="noreferrer"
                      className="rounded-md border border-slate-200 bg-slate-50 px-2 py-0.5 font-mono text-[10px] text-slate-600 hover:border-slate-400"
                    >
                      {key} ({v.width}px)
                    </a>
                  ))}
                </div>
              </div>
            )}

            <div>
              <label className="mb-1 block text-xs font-medium text-slate-700">Alt Text</label>
              <input
                type="text"
                value={altText}
                disabled={!canModifySelected}
                onChange={(e) => setAltText(e.target.value)}
                placeholder="Describe this image for accessibility..."
                className="w-full rounded-lg border border-slate-200 px-3 py-1.5 text-xs outline-none focus:border-slate-900 disabled:bg-slate-50"
              />
              {canModifySelected && (
                <button
                  type="button"
                  disabled={savingAlt}
                  onClick={() => void handleSaveAlt()}
                  className="mt-2 w-full rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
                >
                  {savingAlt ? 'Saving...' : 'Save Alt Text'}
                </button>
              )}
            </div>

            {canModifySelected && (
              <button
                type="button"
                onClick={() => void handleDelete(selected)}
                className="inline-flex w-full items-center justify-center gap-1.5 rounded-lg border border-rose-200 px-3 py-1.5 text-xs font-medium text-rose-600 hover:bg-rose-50"
              >
                <IconTrash className="h-3.5 w-3.5" />
                <span>Delete Asset</span>
              </button>
            )}
          </aside>
        )}
      </div>
    </div>
  );
}
