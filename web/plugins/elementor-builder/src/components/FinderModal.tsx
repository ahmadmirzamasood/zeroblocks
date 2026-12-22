import { useEffect, useMemo, useRef, useState } from 'react';
import type { BuilderTemplate, WidgetDefinition } from '../types';

export interface FinderAction {
  id: string;
  label: string;
  category: string;
  shortcut?: string;
  run: () => void;
}

export function FinderModal({
  open,
  darkMode,
  widgets,
  templates,
  actions,
  onAddWidget,
  onInsertTemplate,
  onClose,
}: {
  open: boolean;
  darkMode: boolean;
  widgets: WidgetDefinition[];
  templates: BuilderTemplate[];
  actions: FinderAction[];
  onAddWidget: (w: WidgetDefinition) => void;
  onInsertTemplate: (t: BuilderTemplate) => void;
  onClose: () => void;
}) {
  const [query, setQuery] = useState('');
  const inputRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    if (!open) return;
    const prevFocus = document.activeElement as HTMLElement | null;
    setQuery('');
    const timer = window.setTimeout(() => inputRef.current?.focus(), 20);
    return () => {
      window.clearTimeout(timer);
      prevFocus?.focus?.();
    };
  }, [open]);

  const results = useMemo(() => {
    const q = query.trim().toLowerCase();
    const out: FinderAction[] = [];

    for (const a of actions) {
      if (!q || a.label.toLowerCase().includes(q) || a.category.toLowerCase().includes(q)) {
        out.push(a);
      }
    }
    for (const w of widgets) {
      if (!q || w.label.toLowerCase().includes(q) || w.name.toLowerCase().includes(q)) {
        out.push({
          id: `widget-${w.name}`,
          label: `Add Widget: ${w.label}`,
          category: 'Widgets',
          run: () => onAddWidget(w),
        });
      }
    }
    for (const t of templates) {
      if (!q || t.name.toLowerCase().includes(q) || t.description.toLowerCase().includes(q)) {
        out.push({
          id: `tpl-${t.id}`,
          label: `Insert Template: ${t.name}`,
          category: 'Templates',
          run: () => onInsertTemplate(t),
        });
      }
    }
    return out.slice(0, 18);
  }, [query, actions, widgets, templates, onAddWidget, onInsertTemplate]);

  if (!open) return null;

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label="Finder command palette"
      onKeyDown={(e) => {
        if (e.key === 'Escape') onClose();
      }}
      className="fixed inset-0 z-50 flex items-start justify-center bg-slate-950/50 pt-20 backdrop-blur-xs"
      onClick={onClose}
    >
      <div
        className={`w-full max-w-lg overflow-hidden rounded-2xl border shadow-2xl ${
          darkMode
            ? 'border-slate-700 bg-slate-900 text-slate-100'
            : 'border-slate-200 bg-white text-slate-900'
        }`}
        onClick={(e) => e.stopPropagation()}
      >
        <div className={`border-b px-4 py-3 ${darkMode ? 'border-slate-800' : 'border-slate-200'}`}>
          <input
            ref={inputRef}
            type="text"
            aria-label="Search widgets, templates, or commands"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Escape') onClose();
              if (e.key === 'Enter' && results[0]) {
                results[0].run();
                onClose();
              }
            }}
            placeholder="Finder — search widgets, templates, or commands..."
            className={`w-full rounded-md bg-transparent px-1 py-0.5 text-sm focus-visible:outline-2 focus-visible:outline-offset-2 ${
              darkMode
                ? 'placeholder:text-slate-500 focus-visible:outline-white'
                : 'placeholder:text-slate-400 focus-visible:outline-slate-900'
            }`}
          />
        </div>
        <div className="max-h-80 overflow-y-auto overscroll-contain p-2">
          {results.length === 0 ? (
            <div className="py-8 text-center text-xs text-slate-500 dark:text-slate-400">No matching commands</div>
          ) : (
            results.map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => {
                  item.run();
                  onClose();
                }}
                className={`flex w-full items-center justify-between rounded-lg px-3 py-2 text-start text-xs transition ${
                  darkMode ? 'hover:bg-slate-800' : 'hover:bg-slate-100'
                }`}
              >
                <div>
                  <span className="font-medium">{item.label}</span>
                  <span className={`ms-2 text-xs ${darkMode ? 'text-slate-400' : 'text-slate-500'}`}>{item.category}</span>
                </div>
                {item.shortcut && (
                  <kbd className={`rounded border px-1.5 py-0.5 text-xs ${darkMode ? 'border-slate-700 bg-slate-800' : 'border-slate-200 bg-slate-50'}`}>
                    {item.shortcut}
                  </kbd>
                )}
              </button>
            ))
          )}
        </div>
      </div>
    </div>
  );
}
