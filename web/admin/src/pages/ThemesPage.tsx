import { useCallback, useEffect, useRef, useState } from 'react';
import {
  activateTheme,
  deleteTheme,
  getThemeExportURL,
  importThemeZip,
  listTemplates,
  listThemes,
  resetTemplate,
  upsertTemplate,
  type CanonicalLayout,
  type TemplateView,
  type ThemeView,
  type UserView,
} from '../lib/api';
import { DesignTokensDrawer } from '../components/DesignTokensDrawer';
import { PuckVisualEditor } from '../components/PuckVisualEditor';

export interface ThemesPageProps {
  user: UserView;
}

export function ThemesPage({ user }: ThemesPageProps) {
  const isAdmin = user.role === 'admin';
  const fileInputRef = useRef<HTMLInputElement | null>(null);

  const [tab, setTab] = useState<'themes' | 'templates'>('themes');
  const [themes, setThemes] = useState<ThemeView[]>([]);
  const [activeSlug, setActiveSlug] = useState('journal');
  const [templates, setTemplates] = useState<TemplateView[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  const [tokensTheme, setTokensTheme] = useState<ThemeView | null>(null);
  const [draftTokens, setDraftTokens] = useState<Record<string, string>>({});
  const [editingTemplate, setEditingTemplate] = useState<TemplateView | null>(null);

  const loadAll = useCallback(async () => {
    setLoading(true);
    setError('');
    try {
      const res = await listThemes();
      setThemes(res.themes);
      setActiveSlug(res.active_theme);
      const tplRes = await listTemplates(res.active_theme);
      setTemplates(tplRes.templates);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load themes');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const activeTheme = themes.find((t) => t.slug === activeSlug) ?? themes[0] ?? null;

  async function handleActivate(slug: string) {
    setBusy(true);
    setError('');
    setNotice('');
    try {
      await activateTheme(slug);
      setNotice(`Activated theme "${slug}" and invalidated public HTML cache.`);
      await loadAll();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to activate theme');
    } finally {
      setBusy(false);
    }
  }

  async function handleImportZip(file: File | null) {
    if (!file) return;
    setBusy(true);
    setError('');
    setNotice('');
    try {
      const imported = await importThemeZip(file);
      setNotice(`Imported theme "${imported.name}" (${imported.slug} v${imported.version}).`);
      await loadAll();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Theme import failed');
    } finally {
      setBusy(false);
      if (fileInputRef.current) fileInputRef.current.value = '';
    }
  }

  async function handleDelete(slug: string) {
    if (!window.confirm(`Delete custom theme "${slug}"?`)) return;
    setBusy(true);
    setError('');
    setNotice('');
    try {
      await deleteTheme(slug);
      setNotice(`Deleted theme "${slug}".`);
      await loadAll();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete theme');
    } finally {
      setBusy(false);
    }
  }

  async function handleSaveTemplate(slot: string, layout: CanonicalLayout) {
    if (!activeTheme) return;
    setBusy(true);
    setError('');
    setNotice('');
    try {
      const saved = await upsertTemplate(
        slot,
        { name: editingTemplate?.name, layout },
        activeTheme.slug,
      );
      setTemplates((prev) => prev.map((t) => (t.slot === slot ? saved : t)));
      setEditingTemplate(saved);
      setNotice(`Saved "${saved.name}" template and refreshed HTML cache.`);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save template');
    } finally {
      setBusy(false);
    }
  }

  async function handleResetTemplate(slot: string) {
    if (!activeTheme) return;
    setBusy(true);
    setError('');
    setNotice('');
    try {
      const reset = await resetTemplate(slot, activeTheme.slug);
      setTemplates((prev) => prev.map((t) => (t.slot === slot ? reset : t)));
      setNotice(`Reset "${reset.name}" to theme default.`);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to reset template');
    } finally {
      setBusy(false);
    }
  }

  if (editingTemplate && activeTheme) {
    return (
      <div className="space-y-3">
        {error && (
          <div className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-2.5 text-xs text-rose-700">
            {error}
          </div>
        )}
        {notice && (
          <div className="rounded-xl border border-emerald-200 bg-emerald-50 px-4 py-2.5 text-xs text-emerald-700">
            {notice}
          </div>
        )}
        <PuckVisualEditor
          title={`Template: ${editingTemplate.name} (${editingTemplate.slot})`}
          theme={activeTheme}
          initialLayout={editingTemplate.layout}
          saving={busy}
          onSave={(layout) => handleSaveTemplate(editingTemplate.slot, layout)}
          onTokensUpdated={() => void loadAll()}
          onClose={() => setEditingTemplate(null)}
        />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold tracking-tight text-slate-900">
            Themes & Visual Builder
          </h1>
          <p className="mt-1 text-sm text-slate-500">
            Manage zero-build themes, customize global Design Tokens, and edit layout template slots visually.
          </p>
        </div>

        <div className="flex items-center gap-2">
          {activeTheme && (
            <button
              type="button"
              onClick={() => {
                setTokensTheme(activeTheme);
                setDraftTokens({ ...activeTheme.tokens });
              }}
              className="rounded-xl border border-slate-200 bg-white px-3.5 py-2 text-xs font-semibold text-slate-700 hover:bg-slate-50"
            >
              Customize Design Tokens
            </button>
          )}
          {isAdmin && (
            <>
              <input
                ref={fileInputRef}
                type="file"
                accept=".zip,application/zip"
                className="hidden"
                onChange={(e) => void handleImportZip(e.target.files?.[0] ?? null)}
              />
              <button
                type="button"
                disabled={busy}
                onClick={() => fileInputRef.current?.click()}
                className="rounded-xl bg-slate-900 px-3.5 py-2 text-xs font-semibold text-white hover:bg-slate-800 disabled:opacity-50"
              >
                Import Theme (.zip)
              </button>
            </>
          )}
        </div>
      </div>

      {error && (
        <div className="rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700">
          {error}
        </div>
      )}
      {notice && (
        <div className="rounded-xl border border-emerald-200 bg-emerald-50 px-4 py-3 text-sm text-emerald-700">
          {notice}
        </div>
      )}

      {/* Tabs */}
      <div className="flex gap-2 border-b border-slate-200">
        <button
          type="button"
          onClick={() => setTab('themes')}
          className={`border-b-2 px-4 py-2 text-sm font-semibold transition ${
            tab === 'themes'
              ? 'border-slate-900 text-slate-900'
              : 'border-transparent text-slate-500 hover:text-slate-800'
          }`}
        >
          Installed Themes ({themes.length})
        </button>
        <button
          type="button"
          onClick={() => setTab('templates')}
          className={`border-b-2 px-4 py-2 text-sm font-semibold transition ${
            tab === 'templates'
              ? 'border-slate-900 text-slate-900'
              : 'border-transparent text-slate-500 hover:text-slate-800'
          }`}
        >
          Global Templates ({templates.length})
        </button>
      </div>

      {loading ? (
        <div className="rounded-2xl border border-slate-200 bg-white p-10 text-center text-sm text-slate-500">
          Loading themes...
        </div>
      ) : tab === 'themes' ? (
        <div className="grid grid-cols-1 gap-6 md:grid-cols-2 lg:grid-cols-3">
          {themes.map((t) => (
            <div
              key={t.slug}
              className={`flex flex-col overflow-hidden rounded-2xl border bg-white transition ${
                t.active ? 'border-slate-900 ring-1 ring-slate-900' : 'border-slate-200'
              }`}
            >
              <div className="relative aspect-16/10 bg-slate-100">
                {t.screenshot_url ? (
                  <img
                    src={t.screenshot_url}
                    alt={`${t.name} theme preview`}
                    className="h-full w-full object-cover"
                  />
                ) : (
                  <div className="flex h-full items-center justify-center text-xs text-slate-400">
                    No preview
                  </div>
                )}
                {t.active && (
                  <span className="absolute top-3 right-3 rounded-full bg-slate-900 px-2.5 py-1 text-[11px] font-semibold text-white">
                    Active
                  </span>
                )}
              </div>

              <div className="flex flex-1 flex-col p-4">
                <div className="flex items-start justify-between gap-2">
                  <div>
                    <h2 className="text-base font-semibold text-slate-900">{t.name}</h2>
                    <p className="text-xs text-slate-500">
                      v{t.version} • {t.author || 'ZeroBlocks'} • {t.blocks.length} blocks
                    </p>
                  </div>
                  <span className="rounded bg-slate-100 px-2 py-0.5 font-mono text-[10px] text-slate-600">
                    {t.source}
                  </span>
                </div>
                <p className="mt-2 flex-1 text-xs leading-relaxed text-slate-600">
                  {t.description}
                </p>

                <div className="mt-4 flex flex-wrap items-center gap-2 border-t border-slate-100 pt-3">
                  {!t.active && isAdmin && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => void handleActivate(t.slug)}
                      className="rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-semibold text-white hover:bg-slate-800 disabled:opacity-50"
                    >
                      Activate
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => {
                      setTokensTheme(t);
                      setDraftTokens({ ...t.tokens });
                    }}
                    className="rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
                  >
                    Tokens
                  </button>
                  {isAdmin && (
                    <a
                      href={getThemeExportURL(t.slug)}
                      className="rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
                    >
                      Export .zip
                    </a>
                  )}
                  {isAdmin && t.source === 'disk' && !t.active && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => void handleDelete(t.slug)}
                      className="ml-auto rounded-lg px-2.5 py-1.5 text-xs font-medium text-rose-600 hover:bg-rose-50"
                    >
                      Delete
                    </button>
                  )}
                </div>
              </div>
            </div>
          ))}
        </div>
      ) : (
        <div className="space-y-3">
          <p className="text-xs text-slate-500">
            Editing global template slots for active theme:{' '}
            <strong className="text-slate-900">{activeTheme?.name ?? activeSlug}</strong>
          </p>
          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            {templates.map((tpl) => (
              <div
                key={tpl.slot}
                className="flex items-center justify-between rounded-2xl border border-slate-200 bg-white p-4"
              >
                <div>
                  <div className="flex items-center gap-2">
                    <h3 className="text-sm font-semibold text-slate-900">{tpl.name}</h3>
                    <span
                      className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${
                        tpl.customized
                          ? 'bg-amber-100 text-amber-800'
                          : 'bg-slate-100 text-slate-600'
                      }`}
                    >
                      {tpl.customized ? 'Customized' : 'Theme Default'}
                    </span>
                  </div>
                  <p className="mt-0.5 font-mono text-xs text-slate-400">slot: {tpl.slot}</p>
                </div>

                <div className="flex items-center gap-2">
                  {tpl.customized && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() => void handleResetTemplate(tpl.slot)}
                      className="rounded-lg border border-slate-200 px-2.5 py-1.5 text-xs font-medium text-slate-600 hover:bg-slate-50"
                    >
                      Reset
                    </button>
                  )}
                  <button
                    type="button"
                    onClick={() => setEditingTemplate(tpl)}
                    className="rounded-lg bg-slate-900 px-3 py-1.5 text-xs font-semibold text-white hover:bg-slate-800"
                  >
                    Edit Visually
                  </button>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {tokensTheme && (
        <DesignTokensDrawer
          open={Boolean(tokensTheme)}
          theme={tokensTheme}
          tokens={draftTokens}
          onTokensChange={setDraftTokens}
          onSaved={() => void loadAll()}
          onClose={() => setTokensTheme(null)}
        />
      )}
    </div>
  );
}
