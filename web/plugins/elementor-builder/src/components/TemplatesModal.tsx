import { useState } from 'react';
import type { BuilderBlockItem, BuilderTemplate } from '../types';

export function TemplatesModal({
  open,
  darkMode,
  templates,
  onInsert,
  onExportJson,
  onImportJson,
  onClose,
}: {
  open: boolean;
  darkMode: boolean;
  templates: BuilderTemplate[];
  onInsert: (blocks: BuilderBlockItem[]) => void;
  onExportJson: () => string;
  onImportJson: (json: string) => void;
  onClose: () => void;
}) {
  const [tab, setTab] = useState<'library' | 'export'>('library');
  const [importText, setImportText] = useState('');
  const [error, setError] = useState('');

  if (!open) return null;

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-labelledby="templates-modal-title"
      tabIndex={-1}
      onKeyDown={(e) => {
        if (e.key === 'Escape') onClose();
      }}
      className="fixed inset-0 z-50 flex items-center justify-center bg-slate-950/50 p-4 backdrop-blur-xs"
      onClick={onClose}
    >
      <div
        className={`flex max-h-[82vh] w-full max-w-2xl flex-col overflow-hidden rounded-2xl border shadow-2xl ${
          darkMode
            ? 'border-slate-700 bg-slate-900 text-slate-100'
            : 'border-slate-200 bg-white text-slate-900'
        }`}
        onClick={(e) => e.stopPropagation()}
      >
        <div className={`flex items-center justify-between border-b px-5 py-3.5 ${darkMode ? 'border-slate-800' : 'border-slate-200'}`}>
          <div className="flex items-center gap-4">
            <h2 id="templates-modal-title" className="text-sm font-semibold">Templates & Kits</h2>
            <div role="tablist" aria-label="Templates sections" className="flex gap-1 text-xs">
              <button
                type="button"
                role="tab"
                aria-selected={tab === 'library'}
                onClick={() => setTab('library')}
                onKeyDown={(e) => {
                  if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') setTab('export');
                }}
                className={`rounded-md px-2.5 py-1 font-medium ${
                  tab === 'library'
                    ? darkMode ? 'bg-slate-800 text-white' : 'bg-slate-900 text-white'
                    : darkMode ? 'text-slate-400 hover:text-white' : 'text-slate-600 hover:text-slate-900'
                }`}
              >
                Free Library
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={tab === 'export'}
                onClick={() => setTab('export')}
                onKeyDown={(e) => {
                  if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') setTab('library');
                }}
                className={`rounded-md px-2.5 py-1 font-medium ${
                  tab === 'export'
                    ? darkMode ? 'bg-slate-800 text-white' : 'bg-slate-900 text-white'
                    : darkMode ? 'text-slate-400 hover:text-white' : 'text-slate-600 hover:text-slate-900'
                }`}
              >
                Import / Export JSON
              </button>
            </div>
          </div>
          <button
            type="button"
            autoFocus
            onClick={onClose}
            className={`rounded-lg border px-2.5 py-1 text-xs ${
              darkMode ? 'border-slate-700 hover:bg-slate-800' : 'border-slate-200 hover:bg-slate-50'
            }`}
          >
            Close
          </button>
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-5">
          {tab === 'library' ? (
            <div className="grid gap-3 sm:grid-cols-2">
              {templates.map((tpl) => (
                <div
                  key={tpl.id}
                  className={`flex flex-col justify-between rounded-xl border p-4 ${
                    darkMode ? 'border-slate-800 bg-slate-800/40' : 'border-slate-200 bg-slate-50/70'
                  }`}
                >
                  <div>
                    <div className="mb-1 flex items-center justify-between">
                      <span className="text-sm font-semibold">{tpl.name}</span>
                      <span className="rounded-full bg-slate-200/80 px-2 py-0.5 text-xs font-medium text-slate-700 uppercase">
                        {tpl.category}
                      </span>
                    </div>
                    <p className={`text-xs ${darkMode ? 'text-slate-400' : 'text-slate-600'}`}>{tpl.description}</p>
                  </div>
                  <button
                    type="button"
                    onClick={() => {
                      onInsert(tpl.blocks);
                      onClose();
                    }}
                    className={`mt-4 w-full rounded-lg py-1.5 text-xs font-medium ${
                      darkMode ? 'bg-white text-slate-900 hover:bg-slate-200' : 'bg-slate-900 text-white hover:bg-slate-800'
                    }`}
                  >
                    Insert Template
                  </button>
                </div>
              ))}
            </div>
          ) : (
            <div className="space-y-4">
              <div>
                <div className="mb-1.5 flex items-center justify-between">
                  <span className="text-xs font-semibold">Current Page JSON</span>
                  <button
                    type="button"
                    onClick={() => {
                      void navigator.clipboard?.writeText(onExportJson());
                    }}
                    className="rounded border border-slate-300 px-2 py-0.5 text-[11px] hover:bg-slate-100"
                  >
                    Copy JSON
                  </button>
                </div>
                <textarea
                  readOnly
                  rows={6}
                  value={onExportJson()}
                  className={`w-full rounded-lg border p-2.5 font-mono text-[11px] ${
                    darkMode ? 'border-slate-700 bg-slate-950 text-slate-200' : 'border-slate-200 bg-slate-50 text-slate-800'
                  }`}
                />
              </div>
              <div>
                <div className="mb-1.5 text-xs font-semibold">Import Page JSON</div>
                <textarea
                  rows={5}
                  value={importText}
                  onChange={(e) => {
                    setImportText(e.target.value);
                    setError('');
                  }}
                  placeholder='Paste exported JSON array of blocks or CanonicalLayout...'
                  className={`w-full rounded-lg border p-2.5 font-mono text-[11px] ${
                    darkMode ? 'border-slate-700 bg-slate-950 text-slate-200' : 'border-slate-200 bg-white text-slate-800'
                  }`}
                />
                {error && <div className="mt-1 text-xs text-rose-500">{error}</div>}
                <button
                  type="button"
                  onClick={() => {
                    try {
                      onImportJson(importText);
                      onClose();
                    } catch (err) {
                      setError(
                        err instanceof Error
                          ? err.message
                          : 'Enter valid JSON exported from ZeroBlocks and try again.',
                      );
                    }
                  }}
                  className="mt-2 rounded-lg bg-slate-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800"
                >
                  Import & Append
                </button>
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
