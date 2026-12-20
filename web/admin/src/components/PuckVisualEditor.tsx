import { useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import {
  Puck,
  type Config,
  type Data,
  type Fields,
  type Viewport,
} from '@puckeditor/core';
import '@puckeditor/core/puck.css';
import type { BlockField, BlockManifest, CanonicalLayout, ThemeView } from '../lib/api';
import { DesignTokensDrawer } from './DesignTokensDrawer';

export interface PuckVisualEditorProps {
  title: string;
  theme: ThemeView;
  initialLayout: CanonicalLayout;
  saving?: boolean;
  fullScreen?: boolean;
  status?: string;
  canPublish?: boolean;
  previewing?: boolean;
  onSave: (layout: CanonicalLayout) => Promise<void> | void;
  onPublish?: (layout: CanonicalLayout) => Promise<void> | void;
  onPreview?: () => void;
  onChange?: (layout: CanonicalLayout) => void;
  onTokensUpdated?: (tokens: Record<string, string>) => void;
  onClose?: () => void;
}

const VIEWPORTS: Viewport[] = [
  { width: 1280, height: 'auto', label: 'Desktop', icon: 'Desktop' },
  { width: 768, height: 'auto', label: 'Tablet', icon: 'Tablet' },
  { width: 375, height: 'auto', label: 'Mobile', icon: 'Mobile' },
];

function canonicalToPuckData(layout: CanonicalLayout | undefined): Data {
  const rawContent = Array.isArray(layout?.content) ? layout.content : [];
  const content = rawContent
    .filter((item): item is { type: string; props?: Record<string, unknown> } =>
      Boolean(item && typeof item === 'object' && 'type' in item),
    )
    .map((item, idx) => ({
      type: String(item.type),
      props: {
        id: `${String(item.type)}-${idx + 1}`,
        ...(item.props ?? {}),
      },
    }));

  const root =
    layout?.root && typeof layout.root === 'object'
      ? (layout.root as Data['root'])
      : { props: {} };

  const zones =
    layout?.zones && typeof layout.zones === 'object'
      ? (layout.zones as Data['zones'])
      : undefined;

  return {
    content,
    root,
    ...(zones ? { zones } : {}),
  };
}

function puckDataToCanonical(data: Data): CanonicalLayout {
  return {
    version: 1,
    editor: 'visual',
    content: data.content,
    root: data.root,
    ...(data.zones ? { zones: data.zones } : {}),
  };
}

function mapBlockFieldsToPuck(fields: BlockField[]): Fields<Record<string, unknown>> {
  const out: Fields<Record<string, unknown>> = {};
  for (const field of fields) {
    switch (field.type) {
      case 'textarea':
        out[field.name] = { type: 'textarea', label: field.label };
        break;
      case 'number':
        out[field.name] = { type: 'number', label: field.label };
        break;
      case 'select':
        out[field.name] = {
          type: 'select',
          label: field.label,
          options: (field.options ?? []).map((opt) => ({ label: opt, value: opt })),
        };
        break;
      case 'radio':
        out[field.name] = {
          type: 'radio',
          label: field.label,
          options: (field.options ?? []).map((opt) => ({ label: opt, value: opt })),
        };
        break;
      case 'toggle':
        out[field.name] = {
          type: 'radio',
          label: field.label,
          options: [
            { label: 'On', value: true },
            { label: 'Off', value: false },
          ],
        };
        break;
      case 'color':
        out[field.name] = {
          type: 'custom',
          label: field.label,
          render: ({ value, onChange }) => (
            <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
              <input
                type="color"
                value={typeof value === 'string' && /^#[0-9a-fA-F]{6}$/.test(value) ? value : '#0f172a'}
                onChange={(e) => onChange(e.target.value)}
                style={{ width: 36, height: 32, border: '1px solid #cbd5e1', borderRadius: 6 }}
              />
              <input
                type="text"
                value={typeof value === 'string' ? value : ''}
                onChange={(e) => onChange(e.target.value)}
                style={{
                  flex: 1,
                  padding: '6px 8px',
                  border: '1px solid #cbd5e1',
                  borderRadius: 6,
                  fontSize: 12,
                }}
              />
            </div>
          ),
        };
        break;
      default:
        out[field.name] = { type: 'text', label: field.label };
        break;
    }
  }
  return out;
}

function buildDefaultProps(fields: BlockField[]): Record<string, unknown> {
  const defaults: Record<string, unknown> = {};
  for (const f of fields) {
    if (f.default !== undefined) {
      defaults[f.name] = f.default;
    } else if (f.type === 'toggle') {
      defaults[f.name] = false;
    } else if (f.type === 'number') {
      defaults[f.name] = 0;
    } else {
      defaults[f.name] = '';
    }
  }
  return defaults;
}

function renderBlockPreview(block: BlockManifest, props: Record<string, unknown>) {
  const str = (key: string, fallback = '') => {
    const v = props[key];
    return typeof v === 'string' && v.trim() ? v : fallback;
  };

  switch (block.name) {
    case 'site_header':
      return (
        <header
          style={{
            borderBottom: '1px solid var(--color-border, #e2e8f0)',
            background: 'var(--color-surface, #fff)',
            padding: '16px 24px',
            display: 'flex',
            justifyContent: 'space-between',
            alignItems: 'center',
          }}
        >
          <strong style={{ fontFamily: 'var(--font-heading, serif)', fontSize: 18 }}>
            ZeroBlocks Site
          </strong>
          <nav style={{ display: 'flex', gap: 18, fontSize: 14, color: 'var(--color-muted, #64748b)' }}>
            <span>Home</span>
            <span>Blog</span>
            <span>About</span>
          </nav>
        </header>
      );
    case 'site_footer':
      return (
        <footer
          style={{
            borderTop: '1px solid var(--color-border, #e2e8f0)',
            background: 'var(--color-surface, #fff)',
            padding: '24px',
            display: 'flex',
            justifyContent: 'space-between',
            fontSize: 13,
            color: 'var(--color-muted, #64748b)',
          }}
        >
          <span>{str('copyright', '© ZeroBlocks CMS')}</span>
          <span>RSS • Sitemap</span>
        </footer>
      );
    case 'hero':
    case 'editorial_hero':
      return (
        <section
          style={{
            padding: '56px 28px',
            textAlign: str('align', 'left') === 'center' ? 'center' : 'left',
            borderBottom: '1px solid var(--color-border, #e2e8f0)',
          }}
        >
          {(str('eyebrow') || str('kicker')) && (
            <div
              style={{
                fontSize: 12,
                fontWeight: 700,
                letterSpacing: '0.1em',
                textTransform: 'uppercase',
                color: 'var(--color-primary, #2563eb)',
                marginBottom: 8,
              }}
            >
              {str('eyebrow') || str('kicker')}
            </div>
          )}
          <h1
            style={{
              fontFamily: 'var(--font-heading, serif)',
              fontSize: 36,
              lineHeight: 1.15,
              margin: '0 0 12px',
            }}
          >
            {str('heading', 'Hero Heading')}
          </h1>
          {(str('subheading') || str('deck')) && (
            <p
              style={{
                fontSize: 16,
                color: 'var(--color-muted, #475569)',
                maxWidth: 640,
                margin: str('align') === 'center' ? '0 auto 20px' : '0 0 20px',
              }}
            >
              {str('subheading') || str('deck')}
            </p>
          )}
          {str('cta_label') && (
            <span
              style={{
                display: 'inline-block',
                background: 'var(--color-primary, #2563eb)',
                color: '#fff',
                padding: '10px 18px',
                borderRadius: 'var(--radius, 8px)',
                fontSize: 14,
                fontWeight: 600,
              }}
            >
              {str('cta_label')}
            </span>
          )}
        </section>
      );
    case 'heading':
      return (
        <div style={{ padding: '16px 28px', textAlign: str('align', 'left') as 'left' | 'center' | 'right' }}>
          <h2 style={{ fontFamily: 'var(--font-heading, serif)', fontSize: 26, margin: 0 }}>
            {str('text', 'Section Heading')}
          </h2>
        </div>
      );
    case 'paragraph':
      return (
        <div style={{ padding: '12px 28px' }}>
          <p style={{ margin: 0, fontSize: props.lead ? 18 : 15, color: 'var(--color-text, #1e293b)' }}>
            {str('text', 'Paragraph content...')}
          </p>
        </div>
      );
    case 'post_grid':
    case 'archive': {
      const cols = Number(str('columns', '3')) || 3;
      return (
        <section style={{ padding: '32px 28px' }}>
          <h2 style={{ fontFamily: 'var(--font-heading, serif)', fontSize: 22, margin: '0 0 16px' }}>
            {str('heading', block.name === 'archive' ? 'Archive Listing' : 'Latest Posts')}
          </h2>
          <div style={{ display: 'grid', gap: 16, gridTemplateColumns: `repeat(${Math.min(Math.max(cols, 1), 3)}, minmax(0, 1fr))` }}>
            {[1, 2, 3].slice(0, Math.min(Math.max(cols, 1), 3)).map((n) => (
              <article
                key={n}
                style={{
                  background: 'var(--color-surface, #fff)',
                  border: '1px solid var(--color-border, #e2e8f0)',
                  borderRadius: 'var(--radius, 8px)',
                  padding: 16,
                }}
              >
                <div style={{ fontSize: 11, color: 'var(--color-muted, #64748b)', marginBottom: 6 }}>
                  DYNAMIC POST #{n}
                </div>
                <strong style={{ display: 'block', fontSize: 15, marginBottom: 6 }}>
                  Sample Published Post Title
                </strong>
                <p style={{ margin: 0, fontSize: 13, color: 'var(--color-muted, #64748b)' }}>
                  Automatically populated from published ZeroBlocks posts at render time.
                </p>
              </article>
            ))}
          </div>
        </section>
      );
    }
    case 'single_post':
      return (
        <article style={{ maxWidth: 720, margin: '0 auto', padding: '32px 24px' }}>
          <div style={{ fontSize: 11, color: 'var(--color-primary, #2563eb)', fontWeight: 700, marginBottom: 8 }}>
            DYNAMIC SINGLE POST BINDING
          </div>
          <h1 style={{ fontFamily: 'var(--font-heading, serif)', fontSize: 32, margin: '0 0 12px' }}>
            Post Title Placeholder
          </h1>
          <p style={{ color: 'var(--color-muted, #64748b)', fontSize: 14 }}>
            Rendered server-side with author metadata, publish date, taxonomy terms, and auto-escaped body HTML.
          </p>
        </article>
      );
    default:
      return (
        <section style={{ padding: '20px 28px' }}>
          <div
            style={{
              background: 'var(--color-surface, #fff)',
              border: '1px solid var(--color-border, #e2e8f0)',
              borderRadius: 'var(--radius, 8px)',
              padding: 20,
            }}
          >
            <div style={{ fontSize: 11, fontWeight: 700, textTransform: 'uppercase', color: 'var(--color-primary, #2563eb)', marginBottom: 6 }}>
              {block.label}
            </div>
            <div style={{ fontSize: 14, color: 'var(--color-text, #0f172a)' }}>
              {str('title') || str('heading') || str('label') || block.description || block.name}
            </div>
          </div>
        </section>
      );
  }
}

export function PuckVisualEditor({
  title,
  theme,
  initialLayout,
  saving = false,
  fullScreen = false,
  status,
  canPublish = false,
  previewing = false,
  onSave,
  onPublish,
  onPreview,
  onChange,
  onTokensUpdated,
  onClose,
}: PuckVisualEditorProps) {
  const [tokens, setTokens] = useState<Record<string, string>>(() => ({ ...theme.tokens }));
  const [tokensOpen, setTokensOpen] = useState(false);
  const [initialData] = useState<Data>(() => canonicalToPuckData(initialLayout));
  const latestDataRef = useRef<Data>(initialData);

  const puckConfig = useMemo<Config>(() => {
    const components: Config['components'] = {};
    const categories: NonNullable<Config['categories']> = {
      layout: { title: 'Layout Blocks', components: [] },
      content: { title: 'Content Blocks', components: [] },
      dynamic: { title: 'Dynamic CMS Blocks', components: [] },
    };

    for (const block of theme.blocks) {
      const cat = block.category || 'content';
      if (!categories[cat]) {
        categories[cat] = { title: cat.charAt(0).toUpperCase() + cat.slice(1), components: [] };
      }
      categories[cat].components?.push(block.name);

      components[block.name] = {
        label: block.label,
        fields: mapBlockFieldsToPuck(block.fields),
        defaultProps: buildDefaultProps(block.fields),
        render: (props: Record<string, unknown>) => renderBlockPreview(block, props),
      };
    }

    const tokenVars = tokens as unknown as CSSProperties;

    return {
      categories,
      components,
      root: {
        render: ({ children }: { children?: ReactNode }) => (
          <div
            style={{
              ...tokenVars,
              minHeight: '100vh',
              background: 'var(--color-bg, #ffffff)',
              color: 'var(--color-text, #0f172a)',
              fontFamily: 'var(--font-body, system-ui, sans-serif)',
            }}
          >
            {children}
          </div>
        ),
      },
    };
  }, [theme.blocks, tokens]);

  const containerClass = fullScreen
    ? 'fixed inset-0 z-40 flex flex-col overflow-hidden bg-white'
    : 'flex h-[calc(100vh-5rem)] flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-xs';

  return (
    <div className={containerClass}>
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 bg-slate-50 px-4 py-2.5">
        <div className="flex items-center gap-3">
          {onClose && (
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg border border-slate-200 bg-white px-2.5 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100"
            >
              {fullScreen ? '← Exit Visual Builder' : '← Back'}
            </button>
          )}
          <div>
            <div className="flex items-center gap-2 text-sm font-semibold text-slate-900">
              <span>{title}</span>
              {status && (
                <span className="rounded-full bg-slate-200 px-2 py-0.5 text-[10px] font-medium capitalize text-slate-700">
                  {status}
                </span>
              )}
            </div>
            <div className="text-[11px] text-slate-500">
              Visual Builder (isolated iframe canvas) • Theme: {theme.name}
            </div>
          </div>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setTokensOpen(true)}
            className="rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100"
          >
            Design Tokens
          </button>
          {onPreview && (
            <button
              type="button"
              disabled={previewing}
              onClick={onPreview}
              className="rounded-lg border border-slate-200 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-100 disabled:opacity-50"
            >
              {previewing ? 'Loading Preview...' : 'Preview'}
            </button>
          )}
          {fullScreen && (
            <button
              type="button"
              disabled={saving}
              onClick={() => void onSave(puckDataToCanonical(latestDataRef.current))}
              className="rounded-lg border border-slate-300 bg-white px-3.5 py-1.5 text-xs font-medium text-slate-800 hover:bg-slate-100 disabled:opacity-50"
            >
              {saving ? 'Saving...' : 'Save'}
            </button>
          )}
          {fullScreen && canPublish && status !== 'published' && onPublish && (
            <button
              type="button"
              disabled={saving}
              onClick={() => void onPublish(puckDataToCanonical(latestDataRef.current))}
              className="rounded-lg bg-slate-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            >
              Publish
            </button>
          )}
        </div>
      </div>

      <div className="min-h-0 flex-1 overflow-hidden">
        <Puck
          config={puckConfig}
          data={initialData}
          iframe={{ enabled: true }}
          viewports={VIEWPORTS}
          headerTitle={title}
          onChange={(data) => {
            latestDataRef.current = data;
            onChange?.(puckDataToCanonical(data));
          }}
          onPublish={async (data) => {
            latestDataRef.current = data;
            await onSave(puckDataToCanonical(data));
          }}
          overrides={{
            headerActions: ({ children }) =>
              fullScreen ? (
                <div className="flex items-center gap-2">
                  {saving && <span className="text-xs text-slate-500">Saving...</span>}
                </div>
              ) : (
                <div className="flex items-center gap-2">
                  {saving && <span className="text-xs text-slate-500">Saving...</span>}
                  {children}
                </div>
              ),
          }}
        />
      </div>

      <DesignTokensDrawer
        open={tokensOpen}
        theme={theme}
        tokens={tokens}
        onTokensChange={setTokens}
        onSaved={(saved) => onTokensUpdated?.(saved)}
        onClose={() => setTokensOpen(false)}
      />
    </div>
  );
}
