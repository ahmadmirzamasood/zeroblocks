import { useCallback, useEffect, useState, type ChangeEvent } from 'react';
import {
  listMedia,
  uploadMedia,
  type MediaView,
} from '../lib/api';
import { IconSearch, IconUpload } from './Icons';

export interface MediaPickerModalProps {
  open: boolean;
  onClose: () => void;
  onSelect: (media: MediaView) => void;
  imagesOnly?: boolean;
}

export function MediaPickerModal({
  open,
  onClose,
  onSelect,
  imagesOnly = true,
}: MediaPickerModalProps) {
  const [items, setItems] = useState<MediaView[]>([]);
  const [loading, setLoading] = useState(false);
  const [uploading, setUploading] = useState(false);
  const [search, setSearch] = useState('');
  const [error, setError] = useState('');

  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const res = await listMedia({
        mime: imagesOnly ? 'image/' : undefined,
        search: search.trim() || undefined,
        limit: 60,
      });
      setItems(res.items);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load media');
    } finally {
      setLoading(false);
    }
  }, [imagesOnly, search]);

  useEffect(() => {
    if (open) {
      void load();
    }
  }, [open, load]);

  if (!open) {
    return null;
  }

  async function handleUpload(e: ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0];
    if (!file) return;
    setUploading(true);
    setError('');
    try {
      const uploaded = await uploadMedia(file);
      setItems((prev) => [uploaded, ...prev]);
      onSelect(uploaded);
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Upload failed');
    } finally {
      setUploading(false);
      e.target.value = '';
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-900/50 p-4 backdrop-blur-xs"
      onClick={onClose}
    >
      <div
        className="flex max-h-[85vh] w-full max-w-3xl flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-slate-200 px-5 py-4">
          <h2 className="text-base font-semibold text-slate-900">Select Media</h2>
          <div className="flex items-center gap-2">
            <label className="inline-flex cursor-pointer items-center gap-1.5 rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800">
              <IconUpload className="h-3.5 w-3.5" />
              <span>{uploading ? 'Uploading...' : 'Upload'}</span>
              <input
                type="file"
                className="hidden"
                accept={imagesOnly ? 'image/*' : undefined}
                disabled={uploading}
                onChange={(e) => void handleUpload(e)}
              />
            </label>
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50"
            >
              Close
            </button>
          </div>
        </div>

        <div className="border-b border-slate-100 px-5 py-3">
          <div className="flex items-center gap-2 rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5">
            <IconSearch className="h-4 w-4 text-slate-400" />
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Search by filename or alt text..."
              className="w-full bg-transparent text-sm text-slate-900 outline-none placeholder:text-slate-400"
            />
          </div>
          {error && (
            <p className="mt-2 text-xs text-rose-600">{error}</p>
          )}
        </div>

        <div className="flex-1 overflow-y-auto p-5">
          {loading ? (
            <p className="py-12 text-center text-sm text-slate-500">Loading media...</p>
          ) : items.length === 0 ? (
            <p className="py-12 text-center text-sm text-slate-500">
              No media found. Upload a file to get started.
            </p>
          ) : (
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              {items.map((item) => {
                const thumb =
                  item.variants?.sm_webp?.url ??
                  item.variants?.sm_jpeg?.url ??
                  item.url;
                const isImage = item.mime_type.startsWith('image/');
                return (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => {
                      onSelect(item);
                      onClose();
                    }}
                    className="group overflow-hidden rounded-xl border border-slate-200 bg-slate-50 text-left transition hover:border-slate-900"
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
                        <span className="text-xs font-semibold uppercase text-slate-500">
                          {item.mime_type.split('/')[1] || 'FILE'}
                        </span>
                      )}
                    </div>
                    <div className="p-2">
                      <p className="truncate text-xs font-medium text-slate-800">
                        {item.filename}
                      </p>
                      <p className="text-[11px] text-slate-500">
                        {item.width > 0 ? `${item.width}×${item.height}` : `${Math.ceil(item.size_bytes / 1024)} KB`}
                      </p>
                    </div>
                  </button>
                );
              })}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
