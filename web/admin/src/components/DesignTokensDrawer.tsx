import { useEffect, useState } from 'react';
import { updateThemeTokens, type ThemeView } from '../lib/api';

export interface DesignTokensDrawerProps {
  open: boolean;
  theme: ThemeView;
  tokens: Record<string, string>;
  onTokensChange: (next: Record<string, string>) => void;
  onSaved?: (saved: Record<string, string>) => void;
  onClose: () => void;
}

function isColorToken(key: string, val: string): boolean {
  if (key.startsWith('--color-')) return true;
  return /^#[0-9a-fA-F]{3,8}$/.test(val.trim());
}

function toHexColor(val: string): string {
  const trimmed = val.trim();
  if (/^#[0-9a-fA-F]{6}$/.test(trimmed)) return trimmed;
  if (/^#[0-9a-fA-F]{3}$/.test(trimmed)) {
    return `#${trimmed[1]}${trimmed[1]}${trimmed[2]}${trimmed[2]}${trimmed[3]}${trimmed[3]}`;
  }
  return '#0f172a';
}

function formatTokenLabel(key: string): string {
  return key
    .replace(/^--/, '')
    .split('-')
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
    .join(' ');
}

export function DesignTokensDrawer({
  open,
  theme,
  tokens,
  onTokensChange,
  onSaved,
  onClose,
}: DesignTokensDrawerProps) {
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');

  useEffect(() => {
    if (open) {
      setError('');
      setNotice('');
    }
  }, [open]);

  if (!open) return null;

  const sortedKeys = Object.keys(tokens).sort();

  function handleChange(key: string, value: string) {
    onTokensChange({ ...tokens, [key]: value });
  }

  function applyPreset(presetTokens: Record<string, string>) {
    onTokensChange({ ...tokens, ...presetTokens });
    setNotice('Preset applied — save to publish changes.');
  }

  function resetDefaults() {
    onTokensChange({ ...theme.default_tokens });
    setNotice('Reset to theme defaults — save to publish changes.');
  }

  async function handleSave() {
    setSaving(true);
    setError('');
    setNotice('');
    try {
      const res = await updateThemeTokens(theme.slug, tokens);
      onTokensChange(res.tokens);
      onSaved?.(res.tokens);
      setNotice('Design tokens saved and HTML cache invalidated.');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to save design tokens');
    } finally {
      setSaving(false);
    }
  }

  return (
    <div
      className="fixed inset-0 z-50 flex justify-end bg-slate-900/40 backdrop-blur-xs"
      onClick={onClose}
    >
      <aside
        className="flex h-full w-full max-w-md flex-col border-l border-slate-200 bg-white shadow-2xl"
        onClick={(e) => e.stopPropagation()}
        aria-label="Design Tokens Drawer"
      >
        <div className="flex items-center justify-between border-b border-slate-200 px-5 py-4">
          <div>
            <h2 className="text-base font-semibold text-slate-900">Design Tokens</h2>
            <p className="text-xs text-slate-500">
              Global CSS variables for <span className="font-medium">{theme.name}</span>
            </p>
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg border border-slate-200 px-2.5 py-1 text-xs font-medium text-slate-600 hover:bg-slate-50"
          >
            Close
          </button>
        </div>

        <div className="flex-1 space-y-5 overflow-y-auto p-5">
          {error && (
            <div className="rounded-lg border border-rose-200 bg-rose-50 px-3 py-2 text-xs text-rose-700">
              {error}
            </div>
          )}
          {notice && (
            <div className="rounded-lg border border-emerald-200 bg-emerald-50 px-3 py-2 text-xs text-emerald-700">
              {notice}
            </div>
          )}

          {theme.presets && theme.presets.length > 0 && (
            <div>
              <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-500">
                Style Presets
              </h3>
              <div className="mt-2 grid grid-cols-1 gap-2">
                {theme.presets.map((preset) => (
                  <button
                    key={preset.id}
                    type="button"
                    onClick={() => applyPreset(preset.tokens)}
                    className="flex items-center justify-between rounded-xl border border-slate-200 p-3 text-left transition hover:border-slate-400 hover:bg-slate-50"
                  >
                    <div>
                      <div className="text-xs font-semibold text-slate-900">{preset.name}</div>
                      {preset.description && (
                        <div className="text-[11px] text-slate-500">{preset.description}</div>
                      )}
                    </div>
                    <div className="flex items-center gap-1">
                      {['--color-bg', '--color-primary', '--color-accent'].map((k) => {
                        const swatch = preset.tokens[k];
                        if (!swatch) return null;
                        return (
                          <span
                            key={k}
                            className="h-4 w-4 rounded-full border border-slate-300"
                            style={{ backgroundColor: swatch }}
                          />
                        );
                      })}
                    </div>
                  </button>
                ))}
              </div>
            </div>
          )}

          <div>
            <div className="flex items-center justify-between">
              <h3 className="text-xs font-semibold uppercase tracking-wide text-slate-500">
                CSS Custom Properties
              </h3>
              <button
                type="button"
                onClick={resetDefaults}
                className="text-xs font-medium text-slate-500 underline hover:text-slate-900"
              >
                Reset defaults
              </button>
            </div>

            <div className="mt-3 space-y-3">
              {sortedKeys.map((key) => {
                const val = tokens[key] ?? '';
                const colorField = isColorToken(key, val);
                return (
                  <div key={key} className="space-y-1">
                    <label className="flex items-center justify-between text-xs font-medium text-slate-700">
                      <span>{formatTokenLabel(key)}</span>
                      <code className="font-mono text-[11px] text-slate-400">{key}</code>
                    </label>
                    <div className="flex items-center gap-2">
                      {colorField && (
                        <input
                          type="color"
                          value={toHexColor(val)}
                          onChange={(e) => handleChange(key, e.target.value)}
                          aria-label={`${key} color picker`}
                          className="h-9 w-11 cursor-pointer rounded-lg border border-slate-200 bg-white p-0.5"
                        />
                      )}
                      <input
                        type="text"
                        value={val}
                        onChange={(e) => handleChange(key, e.target.value)}
                        className="w-full rounded-lg border border-slate-200 px-3 py-1.5 font-mono text-xs text-slate-900 focus:border-slate-900 focus:outline-none"
                      />
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        </div>

        <div className="flex items-center justify-end gap-2 border-t border-slate-200 bg-slate-50 px-5 py-3">
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg border border-slate-200 bg-white px-3.5 py-2 text-xs font-medium text-slate-700 hover:bg-slate-50"
          >
            Cancel
          </button>
          <button
            type="button"
            disabled={saving}
            onClick={() => void handleSave()}
            className="rounded-lg bg-slate-900 px-4 py-2 text-xs font-semibold text-white hover:bg-slate-800 disabled:opacity-50"
          >
            {saving ? 'Saving...' : 'Save Design Tokens'}
          </button>
        </div>
      </aside>
    </div>
  );
}
