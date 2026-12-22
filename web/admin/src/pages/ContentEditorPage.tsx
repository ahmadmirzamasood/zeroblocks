import { useCallback, useEffect, useState } from 'react';
import {
  createContent,
  createTerm,
  deleteContent,
  getContent,
  listRevisions,
  listTerms,
  listThemes,
  previewContent,
  restoreRevision,
  saveRevision,
  updateContent,
  type CanonicalLayout,
  type ContentStatus,
  type ContentType,
  type MediaView,
  type RevisionView,
  type SEOConfig,
  type TermView,
  type ThemeView,
  type UserView,
} from '../lib/api';
import { MediaPickerModal } from '../components/MediaPickerModal';
import { VisualBuilderHost } from '../components/VisualBuilderHost';
import { TiptapEditor } from '../components/TiptapEditor';

export interface ContentEditorPageProps {
  type: ContentType;
  contentId?: string;
  user: UserView;
  onNavigate: (path: string) => void;
}

const defaultLayout: CanonicalLayout = {
  version: 1,
  editor: 'document',
  doc: { type: 'doc', content: [{ type: 'paragraph' }] },
};

const defaultSEO: SEOConfig = {
  title: '',
  description: '',
  canonical_url: '',
  og_image_id: '',
  no_index: false,
};

function toLocalDateTimeInput(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function ContentEditorPage({
  type,
  contentId,
  user,
  onNavigate,
}: ContentEditorPageProps) {
  const isNew = !contentId || contentId === 'new';
  const basePath = type === 'post' ? '/posts' : '/pages';
  const labelSingular = type === 'post' ? 'Post' : 'Page';

  const [loading, setLoading] = useState(!isNew);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const [title, setTitle] = useState('');
  const [slug, setSlug] = useState('');
  const [savedPath, setSavedPath] = useState('');
  // Permalink patterns end in the slug; a new item's address is known once it is saved.
  const pathPrefix = savedPath ? savedPath.slice(0, savedPath.lastIndexOf('/') + 1) : '…/';
  const [excerpt, setExcerpt] = useState('');
  const [status, setStatus] = useState<ContentStatus>('draft');
  const [editorMode, setEditorMode] = useState<'document' | 'visual'>('document');
  const [activeTheme, setActiveTheme] = useState<ThemeView | null>(null);
  const [publishedAt, setPublishedAt] = useState('');
  const [layout, setLayout] = useState<CanonicalLayout>(defaultLayout);
  const [seo, setSEO] = useState<SEOConfig>(defaultSEO);
  const [featuredMediaID, setFeaturedMediaID] = useState('');
  const [featuredPreviewURL, setFeaturedPreviewURL] = useState('');
  const [selectedTerms, setSelectedTerms] = useState<string[]>([]);

  const [terms, setTerms] = useState<TermView[]>([]);
  const [newTagName, setNewTagName] = useState('');
  const [revisions, setRevisions] = useState<RevisionView[]>([]);
  const [revisionKey, setRevisionKey] = useState('init');

  const [sidebarTab, setSidebarTab] = useState<'settings' | 'seo' | 'revisions'>('settings');
  const [pickerTarget, setPickerTarget] = useState<'featured' | 'og' | null>(null);
  const [previewOpen, setPreviewOpen] = useState(false);
  const [previewHTML, setPreviewHTML] = useState('');
  const [previewLoading, setPreviewLoading] = useState(false);
  const [previewViewport, setPreviewViewport] = useState<'desktop' | 'tablet' | 'mobile'>('desktop');

  const canPublish = user.role !== 'contributor' && user.role !== 'subscriber';

  const loadItem = useCallback(async () => {
    setError('');
    try {
      const [termsList, themesRes] = await Promise.all([
        type === 'post' ? listTerms() : Promise.resolve([]),
        listThemes().catch(() => null),
      ]);
      setTerms(termsList);
      if (themesRes) {
        const found =
          themesRes.themes.find((t) => t.slug === themesRes.active_theme) ??
          themesRes.themes[0] ??
          null;
        setActiveTheme(found);
      }

      if (!isNew && contentId) {
        setLoading(true);
        const [item, revs] = await Promise.all([
          getContent(contentId),
          listRevisions(contentId),
        ]);
        setTitle(item.title);
        setSlug(item.slug);
        setSavedPath(item.path);
        setExcerpt(item.excerpt);
        setStatus(item.status);
        setEditorMode(item.editor_mode === 'visual' ? 'visual' : 'document');
        setPublishedAt(toLocalDateTimeInput(item.published_at));
        setLayout(item.layout ?? defaultLayout);
        setSEO(item.seo ?? defaultSEO);
        setFeaturedMediaID(item.featured_media_id || '');
        setSelectedTerms(item.term_ids ?? []);
        setRevisions(revs);
        setRevisionKey(`load-${item.id}-${item.updated_at}`);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : `Failed to load ${labelSingular.toLowerCase()}`);
    } finally {
      setLoading(false);
    }
  }, [contentId, isNew, labelSingular, type]);

  useEffect(() => {
    void loadItem();
  }, [loadItem]);

  async function handlePreview(overrideLayout?: CanonicalLayout) {
    setPreviewLoading(true);
    setError('');
    try {
      const html = await previewContent({
        type,
        title: title.trim() || `Untitled ${labelSingular}`,
        slug: slug.trim() || undefined,
        excerpt: excerpt.trim(),
        editor_mode: editorMode,
        layout: overrideLayout ?? layout,
        seo,
        featured_media_id: featuredMediaID,
      });
      setPreviewHTML(html);
      setPreviewOpen(true);
    } catch (err) {
      setError(
        err instanceof Error
          ? err.message
          : 'Unable to render preview. Check your connection or layout and try again.',
      );
    } finally {
      setPreviewLoading(false);
    }
  }

  function handleOpenPreviewInNewTab() {
    if (!previewHTML) return;
    const blob = new Blob([previewHTML], { type: 'text/html;charset=utf-8' });
    const url = URL.createObjectURL(blob);
    window.open(url, '_blank', 'noopener,noreferrer');
    window.setTimeout(() => URL.revokeObjectURL(url), 60_000);
  }

  async function handleSave(overrideStatus?: ContentStatus, overrideLayout?: CanonicalLayout) {
    if (!title.trim()) {
      setError('Title is required.');
      return;
    }
    const nextStatus = overrideStatus ?? status;
    const nextLayout = overrideLayout ?? layout;
    const pubISO = publishedAt ? new Date(publishedAt).toISOString() : null;
    if (nextStatus === 'scheduled' && !pubISO) {
      setError('Choose a publish date & time when scheduling.');
      setSidebarTab('settings');
      return;
    }

    setSaving(true);
    setError('');
    setNotice('');
    try {
      if (isNew) {
        const created = await createContent({
          type,
          title: title.trim(),
          slug: slug.trim() || undefined,
          excerpt: excerpt.trim(),
          status: nextStatus,
          editor_mode: editorMode,
          layout: nextLayout,
          seo,
          featured_media_id: featuredMediaID,
          term_ids: selectedTerms,
          published_at: pubISO,
        });
        setNotice(`${labelSingular} created.`);
        onNavigate(`${basePath}/${created.id}`);
      } else if (contentId) {
        const updated = await updateContent(contentId, {
          title: title.trim(),
          slug: slug.trim() || undefined,
          excerpt: excerpt.trim(),
          status: nextStatus,
          editor_mode: editorMode,
          layout: nextLayout,
          seo,
          featured_media_id: featuredMediaID,
          term_ids: selectedTerms,
          published_at: pubISO,
        });
        setSlug(updated.slug);
        setSavedPath(updated.path);
        setStatus(updated.status);
        setPublishedAt(toLocalDateTimeInput(updated.published_at));
        setNotice('Saved.');
        const revs = await listRevisions(contentId);
        setRevisions(revs);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Save failed');
    } finally {
      setSaving(false);
    }
  }

  async function handleSaveSnapshot() {
    if (!contentId || isNew) return;
    setError('');
    try {
      await saveRevision(contentId);
      const revs = await listRevisions(contentId);
      setRevisions(revs);
      setNotice('Revision snapshot saved.');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save snapshot');
    }
  }

  async function handleRestore(revId: string) {
    if (!contentId || isNew) return;
    if (!window.confirm('Restore this revision? Current changes will be replaced.')) return;
    setError('');
    try {
      const restored = await restoreRevision(contentId, revId);
      setTitle(restored.title);
      setExcerpt(restored.excerpt);
      setLayout(restored.layout ?? defaultLayout);
      setSEO(restored.seo ?? defaultSEO);
      setRevisionKey(`restore-${revId}-${Date.now()}`);
      const revs = await listRevisions(contentId);
      setRevisions(revs);
      setNotice('Revision restored.');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to restore revision');
    }
  }

  async function handleDelete() {
    if (!contentId || isNew) return;
    if (!window.confirm(`Permanently delete this ${labelSingular.toLowerCase()}?`)) return;
    try {
      await deleteContent(contentId);
      onNavigate(basePath);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Delete failed');
    }
  }

  async function handleQuickAddTag() {
    if (!newTagName.trim()) return;
    try {
      const created = await createTerm({ taxonomy: 'tag', name: newTagName.trim() });
      setTerms((prev) => [...prev, created]);
      setSelectedTerms((prev) => [...prev, created.id]);
      setNewTagName('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create tag');
    }
  }

  function toggleTerm(id: string) {
    setSelectedTerms((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    );
  }

  function handleMediaSelected(m: MediaView) {
    if (pickerTarget === 'featured') {
      setFeaturedMediaID(m.id);
      setFeaturedPreviewURL(m.variants?.sm_webp?.url ?? m.url);
    } else if (pickerTarget === 'og') {
      setSEO((prev) => ({ ...prev, og_image_id: m.id }));
    }
  }

  if (loading) {
    return <div className="p-8 text-sm text-slate-500">Loading editor...</div>;
  }

  const categories = terms.filter((t) => t.taxonomy === 'category');
  const tags = terms.filter((t) => t.taxonomy === 'tag');

  return (
    <div className="space-y-4">
      {/* Top Action Bar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <button
            type="button"
            onClick={() => onNavigate(basePath)}
            className="rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
          >
            ← Back to {type === 'post' ? 'Posts' : 'Pages'}
          </button>
          <span className="text-xs font-medium capitalize text-slate-500">
            {isNew ? `New ${labelSingular}` : `Status: ${status}`}
          </span>
        </div>

        <div className="flex items-center gap-2">
          <div className="inline-flex rounded-lg border border-slate-200 bg-slate-100 p-0.5 text-xs">
            <button
              type="button"
              onClick={() => setEditorMode('document')}
              className={`rounded-md px-2.5 py-1 font-medium transition ${
                editorMode === 'document'
                  ? 'bg-white text-slate-900 shadow-xs'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              Document
            </button>
            <button
              type="button"
              onClick={() => setEditorMode('visual')}
              className={`rounded-md px-2.5 py-1 font-medium transition ${
                editorMode === 'visual'
                  ? 'bg-white text-slate-900 shadow-xs'
                  : 'text-slate-600 hover:text-slate-900'
              }`}
            >
              Visual Builder
            </button>
          </div>
          {!isNew && (
            <button
              type="button"
              onClick={() => void handleDelete()}
              className="rounded-lg border border-rose-200 bg-white px-3 py-1.5 text-xs font-medium text-rose-600 hover:bg-rose-50"
            >
              Delete
            </button>
          )}
          <button
            type="button"
            disabled={previewLoading}
            onClick={() => void handlePreview()}
            className="rounded-lg border border-slate-300 bg-white px-3.5 py-1.5 text-xs font-medium text-slate-800 hover:bg-slate-50 disabled:opacity-50"
          >
            {previewLoading ? 'Loading Preview...' : 'Preview'}
          </button>
          <button
            type="button"
            disabled={saving}
            onClick={() => void handleSave()}
            className="rounded-lg border border-slate-300 bg-white px-3.5 py-1.5 text-xs font-medium text-slate-800 hover:bg-slate-50 disabled:opacity-50"
          >
            {saving ? 'Saving...' : 'Save'}
          </button>
          {canPublish && status !== 'published' && (
            <button
              type="button"
              disabled={saving}
              onClick={() => void handleSave('published')}
              className="rounded-lg bg-slate-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            >
              Publish
            </button>
          )}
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

      {/* Main Editor + Right Inspector Sidebar */}
      <div className="grid gap-6 lg:grid-cols-3">
        <div className="space-y-4 lg:col-span-2">
          <div className="rounded-2xl border border-slate-200 bg-white p-5 space-y-3">
            <input
              type="text"
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder={`${labelSingular} title...`}
              className="w-full rounded-md bg-transparent text-2xl font-semibold text-slate-900 placeholder:text-slate-300 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-slate-900"
            />
            <div className="flex items-center gap-2 text-xs text-slate-500">
              <span className="font-mono text-slate-400">
                {pathPrefix}
              </span>
              <input
                type="text"
                value={slug}
                onChange={(e) => setSlug(e.target.value)}
                placeholder="auto-generated-from-title"
                className="flex-1 rounded border border-slate-200 bg-slate-50 px-2 py-1 font-mono text-xs text-slate-700 focus-visible:border-slate-900 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-slate-900"
              />
            </div>
          </div>

          {editorMode === 'visual' && activeTheme ? (
            <VisualBuilderHost
              fullScreen
              title={title || `Untitled ${labelSingular}`}
              theme={activeTheme}
              initialLayout={layout}
              saving={saving}
              status={isNew ? 'draft' : status}
              canPublish={canPublish}
              previewing={previewLoading}
              onPreview={() => void handlePreview()}
              onClose={() => setEditorMode('document')}
              onChange={(nextLayout) => setLayout(nextLayout)}
              onSave={(nextLayout) => {
                setLayout(nextLayout);
                return handleSave(undefined, nextLayout);
              }}
              onPublish={(nextLayout) => {
                setLayout(nextLayout);
                return handleSave('published', nextLayout);
              }}
            />
          ) : (
            <TiptapEditor
              value={layout}
              onChange={setLayout}
              revisionKey={revisionKey}
            />
          )}

          <div className="rounded-2xl border border-slate-200 bg-white p-4">
            <label className="mb-1.5 block text-xs font-semibold text-slate-700">
              Excerpt / Summary
            </label>
            <textarea
              rows={3}
              value={excerpt}
              onChange={(e) => setExcerpt(e.target.value)}
              placeholder="Short summary used in RSS feeds, cards, and meta fallback..."
              className="w-full rounded-lg border border-slate-200 px-3 py-2 text-sm text-slate-800 focus-visible:border-slate-900 focus-visible:outline-2 focus-visible:outline-offset-1 focus-visible:outline-slate-900"
            />
          </div>
        </div>

        {/* Right Sidebar: Settings, SEO, Revisions */}
        <aside className="space-y-4">
          <div className="rounded-2xl border border-slate-200 bg-white overflow-hidden">
            <div className="flex border-b border-slate-200 bg-slate-50 text-xs font-medium">
              {(['settings', 'seo', 'revisions'] as const).map((t) => (
                <button
                  key={t}
                  type="button"
                  onClick={() => setSidebarTab(t)}
                  className={`flex-1 py-2.5 capitalize transition ${
                    sidebarTab === t
                      ? 'border-b-2 border-slate-900 bg-white text-slate-900'
                      : 'text-slate-500 hover:text-slate-800'
                  }`}
                >
                  {t}
                  {t === 'revisions' && revisions.length > 0 && ` (${revisions.length})`}
                </button>
              ))}
            </div>

            <div className="p-4 space-y-4">
              {sidebarTab === 'settings' && (
                <>
                  <div>
                    <label className="mb-1 block text-xs font-medium text-slate-700">Status</label>
                    <select
                      value={status}
                      onChange={(e) => setStatus(e.target.value as ContentStatus)}
                      className="w-full rounded-lg border border-slate-200 px-3 py-2 text-xs text-slate-800 outline-none focus:border-slate-900"
                    >
                      <option value="draft">Draft</option>
                      <option value="pending">Pending Review</option>
                      {canPublish && <option value="scheduled">Scheduled</option>}
                      {canPublish && <option value="published">Published</option>}
                      <option value="trash">Trash</option>
                    </select>
                  </div>

                  <div>
                    <label className="mb-1 block text-xs font-medium text-slate-700">
                      Publish / Schedule Date
                    </label>
                    <input
                      type="datetime-local"
                      value={publishedAt}
                      onChange={(e) => setPublishedAt(e.target.value)}
                      className="w-full rounded-lg border border-slate-200 px-3 py-2 text-xs text-slate-800 outline-none focus:border-slate-900"
                    />
                  </div>

                  <div>
                    <label className="mb-1.5 block text-xs font-medium text-slate-700">
                      Featured Image
                    </label>
                    {featuredPreviewURL && (
                      <img
                        src={featuredPreviewURL}
                        alt="Featured preview"
                        className="mb-2 h-32 w-full rounded-lg border border-slate-200 object-cover"
                      />
                    )}
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        onClick={() => setPickerTarget('featured')}
                        className="flex-1 rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
                      >
                        {featuredMediaID ? 'Change Image' : 'Choose Image'}
                      </button>
                      {featuredMediaID && (
                        <button
                          type="button"
                          onClick={() => {
                            setFeaturedMediaID('');
                            setFeaturedPreviewURL('');
                          }}
                          className="rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs text-rose-600 hover:bg-rose-50"
                        >
                          Remove
                        </button>
                      )}
                    </div>
                  </div>

                  {type === 'post' && (
                    <>
                      <div>
                        <label className="mb-1.5 block text-xs font-medium text-slate-700">
                          Categories
                        </label>
                        {categories.length === 0 ? (
                          <p className="text-xs text-slate-400">No categories yet.</p>
                        ) : (
                          <div className="max-h-36 space-y-1.5 overflow-y-auto rounded-lg border border-slate-100 p-2">
                            {categories.map((cat) => (
                              <label
                                key={cat.id}
                                className={`flex items-center gap-2 text-xs text-slate-700 ${
                                  cat.parent_id ? 'pl-4' : ''
                                }`}
                              >
                                <input
                                  type="checkbox"
                                  checked={selectedTerms.includes(cat.id)}
                                  onChange={() => toggleTerm(cat.id)}
                                />
                                <span>{cat.name}</span>
                              </label>
                            ))}
                          </div>
                        )}
                      </div>

                      <div>
                        <label className="mb-1.5 block text-xs font-medium text-slate-700">
                          Tags
                        </label>
                        <div className="mb-2 flex flex-wrap gap-1.5">
                          {tags.map((t) => {
                            const active = selectedTerms.includes(t.id);
                            return (
                              <button
                                key={t.id}
                                type="button"
                                onClick={() => toggleTerm(t.id)}
                                className={`rounded-full border px-2.5 py-0.5 text-[11px] transition ${
                                  active
                                    ? 'border-slate-900 bg-slate-900 text-white'
                                    : 'border-slate-200 bg-slate-50 text-slate-600 hover:border-slate-400'
                                }`}
                              >
                                #{t.name}
                              </button>
                            );
                          })}
                        </div>
                        {canPublish && (
                          <div className="flex gap-1.5">
                            <input
                              type="text"
                              value={newTagName}
                              onChange={(e) => setNewTagName(e.target.value)}
                              placeholder="Add tag..."
                              className="flex-1 rounded-lg border border-slate-200 px-2.5 py-1 text-xs outline-none focus:border-slate-900"
                            />
                            <button
                              type="button"
                              onClick={() => void handleQuickAddTag()}
                              className="rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-700 hover:bg-slate-50"
                            >
                              Add
                            </button>
                          </div>
                        )}
                      </div>
                    </>
                  )}
                </>
              )}

              {sidebarTab === 'seo' && (
                <>
                  <div className="rounded-xl border border-slate-200 bg-slate-50 p-3">
                    <p className="text-[11px] font-medium uppercase tracking-wide text-slate-400">
                      Search Preview
                    </p>
                    <p className="mt-1 truncate text-sm font-medium text-blue-700">
                      {seo.title || title || 'Untitled'}
                    </p>
                    <p className="truncate font-mono text-[11px] text-emerald-700">
                      {pathPrefix}{slug || 'slug'}
                    </p>
                    <p className="mt-0.5 line-clamp-2 text-xs text-slate-600">
                      {seo.description || excerpt || 'Add a meta description to improve search snippets.'}
                    </p>
                  </div>

                  <div>
                    <label className="mb-1 block text-xs font-medium text-slate-700">
                      SEO Title ({seo.title.length}/60)
                    </label>
                    <input
                      type="text"
                      value={seo.title}
                      onChange={(e) => setSEO((prev) => ({ ...prev, title: e.target.value }))}
                      placeholder={title}
                      className="w-full rounded-lg border border-slate-200 px-3 py-1.5 text-xs outline-none focus:border-slate-900"
                    />
                  </div>

                  <div>
                    <label className="mb-1 block text-xs font-medium text-slate-700">
                      Meta Description ({seo.description.length}/160)
                    </label>
                    <textarea
                      rows={3}
                      value={seo.description}
                      onChange={(e) =>
                        setSEO((prev) => ({ ...prev, description: e.target.value }))
                      }
                      className="w-full rounded-lg border border-slate-200 px-3 py-1.5 text-xs outline-none focus:border-slate-900"
                    />
                  </div>

                  <div>
                    <label className="mb-1 block text-xs font-medium text-slate-700">
                      Canonical URL
                    </label>
                    <input
                      type="url"
                      value={seo.canonical_url}
                      onChange={(e) =>
                        setSEO((prev) => ({ ...prev, canonical_url: e.target.value }))
                      }
                      placeholder="https://example.com/..."
                      className="w-full rounded-lg border border-slate-200 px-3 py-1.5 text-xs outline-none focus:border-slate-900"
                    />
                  </div>

                  <div>
                    <label className="mb-1 block text-xs font-medium text-slate-700">
                      Open Graph Image
                    </label>
                    <div className="flex items-center gap-2">
                      <button
                        type="button"
                        onClick={() => setPickerTarget('og')}
                        className="flex-1 rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
                      >
                        {seo.og_image_id ? 'Change OG Image' : 'Select OG Image'}
                      </button>
                      {seo.og_image_id && (
                        <button
                          type="button"
                          onClick={() => setSEO((prev) => ({ ...prev, og_image_id: '' }))}
                          className="rounded-lg border border-slate-200 px-2 py-1.5 text-xs text-rose-600"
                        >
                          Clear
                        </button>
                      )}
                    </div>
                  </div>

                  <label className="flex items-center gap-2 text-xs text-slate-700">
                    <input
                      type="checkbox"
                      checked={seo.no_index}
                      onChange={(e) =>
                        setSEO((prev) => ({ ...prev, no_index: e.target.checked }))
                      }
                    />
                    <span>Exclude from search engines & sitemap (noindex)</span>
                  </label>
                </>
              )}

              {sidebarTab === 'revisions' && (
                <>
                  {isNew ? (
                    <p className="text-xs text-slate-500">
                      Save this {labelSingular.toLowerCase()} first to record revisions.
                    </p>
                  ) : (
                    <>
                      <button
                        type="button"
                        onClick={() => void handleSaveSnapshot()}
                        className="w-full rounded-lg border border-slate-200 bg-slate-50 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100"
                      >
                        Save Snapshot Now
                      </button>
                      {revisions.length === 0 ? (
                        <p className="text-xs text-slate-500">No revisions recorded yet.</p>
                      ) : (
                        <ul className="max-h-80 space-y-2 overflow-y-auto">
                          {revisions.map((rev) => (
                            <li
                              key={rev.id}
                              className="rounded-xl border border-slate-200 p-2.5 text-xs"
                            >
                              <div className="font-medium text-slate-900 truncate">
                                {rev.title}
                              </div>
                              <div className="mt-0.5 text-[11px] text-slate-500">
                                {new Date(rev.created_at).toLocaleString()}
                              </div>
                              <button
                                type="button"
                                onClick={() => void handleRestore(rev.id)}
                                className="mt-2 rounded-md border border-slate-200 px-2 py-1 text-[11px] font-medium text-slate-700 hover:bg-slate-100"
                              >
                                Restore Revision
                              </button>
                            </li>
                          ))}
                        </ul>
                      )}
                    </>
                  )}
                </>
              )}
            </div>
          </div>
        </aside>
      </div>

      <MediaPickerModal
        open={pickerTarget !== null}
        onClose={() => setPickerTarget(null)}
        onSelect={handleMediaSelected}
        imagesOnly
      />

      {previewOpen && (
        <div
          role="dialog"
          aria-modal="true"
          aria-labelledby="preview-dialog-title"
          tabIndex={-1}
          onKeyDown={(e) => {
            if (e.key === 'Escape') setPreviewOpen(false);
          }}
          className="fixed inset-0 z-50 flex flex-col bg-slate-900/75 backdrop-blur-xs"
        >
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 bg-white px-4 py-2.5">
            <div className="flex items-center gap-2.5">
              <span className="rounded-md bg-slate-900 px-2 py-0.5 text-xs font-semibold text-white">
                Preview
              </span>
              <span id="preview-dialog-title" className="text-sm font-semibold text-slate-900">
                {title || `Untitled ${labelSingular}`}
              </span>
              <span className="rounded-full bg-slate-100 px-2 py-0.5 text-xs font-medium capitalize text-slate-600">
                {isNew ? 'Unsaved Draft' : status}
              </span>
            </div>

            <div className="inline-flex rounded-lg border border-slate-200 bg-slate-100 p-0.5 text-xs">
              {(['desktop', 'tablet', 'mobile'] as const).map((vp) => (
                <button
                  key={vp}
                  type="button"
                  onClick={() => setPreviewViewport(vp)}
                  className={`rounded-md px-2.5 py-1 font-medium capitalize transition ${
                    previewViewport === vp
                      ? 'bg-white text-slate-900 shadow-xs'
                      : 'text-slate-600 hover:text-slate-900'
                  }`}
                >
                  {vp}
                </button>
              ))}
            </div>

            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={handleOpenPreviewInNewTab}
                className="rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
              >
                Open in New Tab <span aria-hidden="true">↗</span>
              </button>
              <button
                type="button"
                autoFocus
                onClick={() => setPreviewOpen(false)}
                className="rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-medium text-white hover:bg-slate-800"
              >
                Close
              </button>
            </div>
          </div>

          <div className="flex flex-1 justify-center overflow-auto overscroll-contain bg-slate-100 p-4">
            <iframe
              title="Content Preview"
              srcDoc={previewHTML}
              className="h-full rounded-xl border border-slate-200 bg-white shadow-lg transition-[width] duration-200 ease-out motion-reduce:transition-none"
              style={{
                width:
                  previewViewport === 'desktop'
                    ? '100%'
                    : previewViewport === 'tablet'
                      ? '768px'
                      : '375px',
                maxWidth: '100%',
              }}
            />
          </div>
        </div>
      )}
    </div>
  );
}
