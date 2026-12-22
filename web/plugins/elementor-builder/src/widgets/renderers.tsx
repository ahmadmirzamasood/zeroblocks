import { useState, type ReactNode } from 'react';
import type { WidgetDefinition } from '../types';

function str(props: Record<string, unknown>, key: string, fallback = ''): string {
  const v = props[key];
  return typeof v === 'string' && v.trim() ? v : fallback;
}

function num(props: Record<string, unknown>, key: string, fallback = 0): number {
  const v = props[key];
  const n = typeof v === 'number' ? v : Number(v);
  return Number.isFinite(n) ? n : fallback;
}

function TabsPreview({ props }: { props: Record<string, unknown> }) {
  const [active, setActive] = useState(0);
  const tabs = [
    { title: str(props, 'tab1Title', 'Overview'), body: str(props, 'tab1Content', 'Overview details.') },
    { title: str(props, 'tab2Title', 'Specifications'), body: str(props, 'tab2Content', 'Technical specifications.') },
    { title: str(props, 'tab3Title', 'FAQ'), body: str(props, 'tab3Content', 'Frequently asked questions.') },
  ].filter((t) => t.title);

  return (
    <div style={{ border: '1px solid var(--color-border, #e2e8f0)', borderRadius: 'var(--radius, 8px)', overflow: 'hidden' }}>
      <div role="tablist" aria-label="Content tabs" style={{ display: 'flex', borderBottom: '1px solid var(--color-border, #e2e8f0)', background: 'var(--color-surface, #f8fafc)' }}>
        {tabs.map((t, i) => (
          <button
            key={i}
            type="button"
            role="tab"
            aria-selected={active === i}
            tabIndex={active === i ? 0 : -1}
            onClick={(e) => {
              e.stopPropagation();
              setActive(i);
            }}
            onKeyDown={(e) => {
              if (e.key === 'ArrowRight') {
                e.stopPropagation();
                setActive((i + 1) % tabs.length);
              } else if (e.key === 'ArrowLeft') {
                e.stopPropagation();
                setActive((i - 1 + tabs.length) % tabs.length);
              }
            }}
            style={{
              padding: '10px 18px',
              fontSize: 13,
              fontWeight: active === i ? 600 : 500,
              borderBottom: active === i ? '2px solid var(--color-primary, #0f172a)' : '2px solid transparent',
              background: active === i ? '#fff' : 'transparent',
              cursor: 'pointer',
            }}
          >
            {t.title}
          </button>
        ))}
      </div>
      <div style={{ padding: 18, fontSize: 14, color: 'var(--color-text, #334155)' }}>
        {tabs[active]?.body}
      </div>
    </div>
  );
}

function AccordionPreview({ props }: { props: Record<string, unknown> }) {
  const [openIdx, setOpenIdx] = useState<number | null>(0);
  const items = [
    { title: str(props, 'item1Title', 'First Question'), body: str(props, 'item1Body', 'First answer.') },
    { title: str(props, 'item2Title', 'Second Question'), body: str(props, 'item2Body', 'Second answer.') },
  ];

  return (
    <div style={{ border: '1px solid var(--color-border, #e2e8f0)', borderRadius: 'var(--radius, 8px)', overflow: 'hidden' }}>
      {items.map((item, idx) => {
        const isOpen = openIdx === idx;
        return (
          <div key={idx} style={{ borderTop: idx > 0 ? '1px solid var(--color-border, #e2e8f0)' : undefined }}>
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                setOpenIdx(isOpen ? null : idx);
              }}
              style={{
                width: '100%',
                display: 'flex',
                justifyContent: 'space-between',
                alignItems: 'center',
                padding: '14px 18px',
                background: 'var(--color-surface, #fff)',
                fontSize: 14,
                fontWeight: 600,
                textAlign: 'left',
                cursor: 'pointer',
              }}
            >
              <span>{item.title}</span>
              <span>{isOpen ? '−' : '+'}</span>
            </button>
            {isOpen && (
              <div style={{ padding: '0 18px 14px', fontSize: 14, color: 'var(--color-muted, #475569)' }}>
                {item.body}
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}

function TogglePreview({ props }: { props: Record<string, unknown> }) {
  const [open, setOpen] = useState(true);
  return (
    <div style={{ border: '1px solid var(--color-border, #e2e8f0)', borderRadius: 'var(--radius, 8px)' }}>
      <button
        type="button"
        onClick={(e) => {
          e.stopPropagation();
          setOpen((v) => !v);
        }}
        style={{
          width: '100%',
          display: 'flex',
          justifyContent: 'space-between',
          padding: '12px 16px',
          fontSize: 14,
          fontWeight: 600,
          cursor: 'pointer',
        }}
      >
        <span>{str(props, 'title', 'Click to expand')}</span>
        <span>{open ? '▾' : '▸'}</span>
      </button>
      {open && (
        <div style={{ padding: '0 16px 14px', fontSize: 14, color: 'var(--color-muted, #475569)' }}>
          {str(props, 'body', 'Toggle content')}
        </div>
      )}
    </div>
  );
}

export function renderWidgetPreview(
  widget: WidgetDefinition | undefined,
  widgetType: string,
  props: Record<string, unknown>,
): ReactNode {
  switch (widgetType) {
    case 'heading': {
      const tag = str(props, 'tag', 'h2');
      const align = str(props, 'align', 'left') as 'left' | 'center' | 'right';
      const sizes: Record<string, number> = { h1: 36, h2: 28, h3: 22, h4: 18, h5: 16, h6: 14 };
      return (
        <div style={{ padding: '8px 4px', textAlign: align }}>
          <div style={{ fontFamily: 'var(--font-heading, serif)', fontSize: sizes[tag] || 28, fontWeight: 700, lineHeight: 1.2 }}>
            {str(props, 'text', 'Add Your Heading Text Here')}
          </div>
        </div>
      );
    }
    case 'text_editor':
    case 'paragraph': {
      const cols = Math.max(1, Math.min(3, num(props, 'columns', 1)));
      return (
        <div style={{ padding: '6px 4px', columnCount: cols, columnGap: 24, whiteSpace: 'pre-line', fontSize: 15, lineHeight: 1.65 }}>
          {str(props, 'text', 'Paragraph content...')}
        </div>
      );
    }
    case 'image': {
      const src = str(props, 'src');
      const caption = str(props, 'caption');
      return (
        <figure style={{ margin: 0 }}>
          {src ? (
            <img src={src} alt={str(props, 'alt', 'Image')} style={{ width: '100%', maxHeight: 420, objectFit: 'cover', borderRadius: 'var(--radius, 8px)', display: 'block' }} />
          ) : (
            <div style={{ height: 200, borderRadius: 'var(--radius, 8px)', border: '2px dashed #cbd5e1', background: '#f8fafc', display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', gap: 6, color: '#64748b', fontSize: 13 }}>
              <span style={{ fontSize: 22 }}>🖼</span>
              <span>Upload or select an image in the Inspector</span>
            </div>
          )}
          {caption && <figcaption style={{ marginTop: 8, fontSize: 12, color: '#64748b', textAlign: 'center' }}>{caption}</figcaption>}
        </figure>
      );
    }
    case 'video':
      return (
        <div style={{ aspectRatio: str(props, 'aspectRatio', '16/9'), background: '#0f172a', color: '#f8fafc', borderRadius: 'var(--radius, 8px)', display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', gap: 8 }}>
          <div style={{ width: 52, height: 52, borderRadius: '50%', background: 'rgba(255,255,255,0.16)', display: 'flex', alignItems: 'center', justifyContent: 'center', fontSize: 20 }}>▶</div>
          <div style={{ fontSize: 12, opacity: 0.75 }}>{str(props, 'url', 'Video Embed')}</div>
        </div>
      );
    case 'button': {
      const variant = str(props, 'variant', 'primary');
      const size = str(props, 'size', 'md');
      const align = str(props, 'align', 'left') as 'left' | 'center' | 'right';
      const pad = size === 'sm' ? '7px 14px' : size === 'lg' ? '13px 26px' : '10px 20px';
      return (
        <div style={{ padding: '6px 4px', textAlign: align }}>
          <span
            style={{
              display: 'inline-block',
              padding: pad,
              borderRadius: 'var(--radius, 8px)',
              fontSize: size === 'lg' ? 15 : 13,
              fontWeight: 600,
              background: variant === 'primary' ? 'var(--color-primary, #0f172a)' : variant === 'secondary' ? '#f1f5f9' : 'transparent',
              color: variant === 'primary' ? '#ffffff' : 'var(--color-text, #0f172a)',
              border: variant === 'outline' ? '1px solid var(--color-primary, #0f172a)' : '1px solid transparent',
            }}
          >
            {str(props, 'label', 'Click Here')}
          </span>
        </div>
      );
    }
    case 'divider': {
      const label = str(props, 'label');
      const lineStyle = `${Math.max(1, num(props, 'weight', 1))}px ${str(props, 'style', 'solid')} ${str(props, 'color', '#e2e8f0')}`;
      return (
        <div style={{ display: 'flex', alignItems: 'center', gap: 12, padding: '12px 0' }}>
          <div style={{ flex: 1, borderTop: lineStyle }} />
          {label && <span style={{ fontSize: 12, color: '#64748b', fontWeight: 500 }}>{label}</span>}
          {label && <div style={{ flex: 1, borderTop: lineStyle }} />}
        </div>
      );
    }
    case 'spacer': {
      const h = Math.max(8, num(props, 'height', 48));
      return (
        <div style={{ height: h, display: 'flex', alignItems: 'center', justifyContent: 'center', borderTop: '1px dashed rgba(148,163,184,0.35)', borderBottom: '1px dashed rgba(148,163,184,0.35)', color: '#94a3b8', fontSize: 11 }}>
          Spacer ({h}px)
        </div>
      );
    }
    case 'google_maps':
      return (
        <div style={{ height: Math.max(140, num(props, 'height', 240)), background: '#e2e8f0', borderRadius: 'var(--radius, 8px)', display: 'flex', flexDirection: 'column', alignItems: 'center', justifyContent: 'center', gap: 6, color: '#334155' }}>
          <span style={{ fontSize: 24 }}>📍</span>
          <strong style={{ fontSize: 14 }}>{str(props, 'location', 'San Francisco, CA')}</strong>
          <span style={{ fontSize: 11, color: '#64748b' }}>Opens in Google Maps</span>
        </div>
      );
    case 'icon':
      return (
        <div style={{ textAlign: str(props, 'align', 'center') as 'left' | 'center' | 'right', fontSize: num(props, 'size', 40), color: str(props, 'color', '#0f172a'), lineHeight: 1.1 }}>
          {str(props, 'symbol', '★')}
        </div>
      );
    case 'icon_box':
      return (
        <div style={{ padding: 20, borderRadius: 'var(--radius, 10px)', border: '1px solid var(--color-border, #e2e8f0)', background: 'var(--color-surface, #fff)', textAlign: str(props, 'align', 'center') as 'left' | 'center' | 'right' }}>
          <div style={{ fontSize: 28, marginBottom: 10 }}>{str(props, 'icon', '⚡')}</div>
          <div style={{ fontSize: 16, fontWeight: 700, marginBottom: 6 }}>{str(props, 'title', 'Fast Performance')}</div>
          <p style={{ margin: 0, fontSize: 13, color: 'var(--color-muted, #64748b)' }}>{str(props, 'description', 'Description text.')}</p>
        </div>
      );
    case 'image_box': {
      const img = str(props, 'image');
      return (
        <div style={{ borderRadius: 'var(--radius, 10px)', border: '1px solid var(--color-border, #e2e8f0)', overflow: 'hidden', background: 'var(--color-surface, #fff)' }}>
          {img ? (
            <img src={img} alt={str(props, 'title')} style={{ width: '100%', height: 180, objectFit: 'cover', display: 'block' }} />
          ) : (
            <div style={{ height: 150, background: '#f1f5f9', display: 'flex', alignItems: 'center', justifyContent: 'center', color: '#64748b', fontSize: 12 }}>Image Box Preview</div>
          )}
          <div style={{ padding: 16 }}>
            <div style={{ fontSize: 16, fontWeight: 700, marginBottom: 4 }}>{str(props, 'title', 'Featured Story')}</div>
            <p style={{ margin: 0, fontSize: 13, color: 'var(--color-muted, #64748b)' }}>{str(props, 'description', 'Highlight a story or service.')}</p>
          </div>
        </div>
      );
    }
    case 'star_rating': {
      const rating = Math.max(0, Math.min(5, Math.round(num(props, 'rating', 5))));
      return (
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, padding: '6px 4px' }}>
          <span style={{ color: str(props, 'color', '#f59e0b'), fontSize: 18, letterSpacing: 2 }}>
            {'★'.repeat(rating)}{'☆'.repeat(5 - rating)}
          </span>
          <span style={{ fontSize: 13, color: 'var(--color-muted, #64748b)' }}>{str(props, 'title', `${rating}.0 out of 5`)}</span>
        </div>
      );
    }
    case 'image_carousel':
    case 'basic_gallery': {
      const isCarousel = widgetType === 'image_carousel';
      const cols = Math.max(1, Math.min(isCarousel ? 4 : 6, num(props, 'columns', 3)));
      const images = str(props, 'images').split('\n').map((s) => s.trim()).filter(Boolean);
      if (images.length === 0) {
        return (
          <div style={{ padding: 28, borderRadius: 'var(--radius, 8px)', background: '#f8fafc', border: '2px dashed #cbd5e1', textAlign: 'center', fontSize: 13, color: '#64748b' }}>
            Add image URLs in the Inspector. Nothing is published until you do.
          </div>
        );
      }
      return (
        <div style={{ display: 'grid', gap: 10, gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))` }}>
          {(isCarousel ? images.slice(0, cols) : images).map((src, i) => (
            <img key={i} src={src} alt="" style={{ width: '100%', aspectRatio: '4/3', objectFit: 'cover', borderRadius: 'var(--radius, 6px)', display: 'block' }} />
          ))}
        </div>
      );
    }
    case 'icon_list': {
      const icon = str(props, 'icon', '✓');
      const items = str(props, 'items', 'Item 1\nItem 2').split('\n').map((s) => s.trim()).filter(Boolean);
      return (
        <ul style={{ listStyle: 'none', margin: 0, padding: '4px 0', display: 'flex', flexDirection: 'column', gap: 8 }}>
          {items.map((item, i) => (
            <li key={i} style={{ display: 'flex', alignItems: 'center', gap: 8, fontSize: 14 }}>
              <span style={{ color: 'var(--color-primary, #0f172a)', fontWeight: 700 }}>{icon}</span>
              <span>{item}</span>
            </li>
          ))}
        </ul>
      );
    }
    case 'counter':
      return (
        <div style={{ textAlign: 'center', padding: 16 }}>
          <div style={{ fontSize: 38, fontWeight: 800, lineHeight: 1.1, color: 'var(--color-primary, #0f172a)' }}>
            {str(props, 'prefix')}{num(props, 'value', 1200).toLocaleString()}{str(props, 'suffix')}
          </div>
          <div style={{ marginTop: 6, fontSize: 13, color: 'var(--color-muted, #64748b)', fontWeight: 500 }}>
            {str(props, 'title', 'Active Sites')}
          </div>
        </div>
      );
    case 'progress_bar': {
      const pct = Math.max(0, Math.min(100, num(props, 'percentage', 96)));
      return (
        <div style={{ padding: '6px 0' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 13, fontWeight: 600, marginBottom: 6 }}>
            <span>{str(props, 'title', 'Progress')}</span>
            <span>{pct}%</span>
          </div>
          <div style={{ height: 10, borderRadius: 999, background: '#e2e8f0', overflow: 'hidden' }}>
            <div style={{ width: `${pct}%`, height: '100%', background: str(props, 'color', '#0f172a'), borderRadius: 999 }} />
          </div>
        </div>
      );
    }
    case 'testimonial': {
      const avatar = str(props, 'avatar');
      return (
        <blockquote style={{ margin: 0, padding: 24, borderRadius: 'var(--radius, 10px)', border: '1px solid var(--color-border, #e2e8f0)', background: 'var(--color-surface, #fff)' }}>
          <p style={{ margin: '0 0 16px', fontSize: 15, fontStyle: 'italic', lineHeight: 1.6 }}>
            “{str(props, 'quote', 'Customer quote goes here.')}”
          </p>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            {avatar ? (
              <img src={avatar} alt={str(props, 'author')} style={{ width: 36, height: 36, borderRadius: '50%', objectFit: 'cover' }} />
            ) : (
              <div style={{ width: 36, height: 36, borderRadius: '50%', background: '#e2e8f0', display: 'flex', alignItems: 'center', justifyContent: 'center', fontSize: 12, fontWeight: 700 }}>
                {str(props, 'author', 'AR').slice(0, 2).toUpperCase()}
              </div>
            )}
            <div>
              <div style={{ fontSize: 13, fontWeight: 700 }}>{str(props, 'author', 'Alex Rivera')}</div>
              <div style={{ fontSize: 11, color: 'var(--color-muted, #64748b)' }}>{str(props, 'role', 'Customer')}</div>
            </div>
          </div>
        </blockquote>
      );
    }
    case 'tabs':
      return <TabsPreview props={props} />;
    case 'accordion':
      return <AccordionPreview props={props} />;
    case 'toggle':
      return <TogglePreview props={props} />;
    case 'social_icons': {
      const nets = str(props, 'networks', 'X, GitHub, LinkedIn').split(',').map((s) => s.trim()).filter(Boolean);
      const align = str(props, 'align', 'center');
      return (
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 8, justifyContent: align === 'left' ? 'flex-start' : align === 'right' ? 'flex-end' : 'center', padding: '8px 0' }}>
          {nets.map((n, i) => (
            <span key={i} style={{ padding: '6px 12px', borderRadius: 999, background: '#f1f5f9', border: '1px solid #e2e8f0', fontSize: 12, fontWeight: 600 }}>
              {n.split('|')[0].trim()}
            </span>
          ))}
        </div>
      );
    }
    case 'alert': {
      const t = str(props, 'type', 'info');
      const palette: Record<string, { bg: string; border: string; text: string }> = {
        info: { bg: '#eff6ff', border: '#bfdbfe', text: '#1e40af' },
        success: { bg: '#ecfdf5', border: '#a7f3d0', text: '#065f46' },
        warning: { bg: '#fffbeb', border: '#fde68a', text: '#92400e' },
        danger: { bg: '#fef2f2', border: '#fecaca', text: '#991b1b' },
      };
      const p = palette[t] || palette.info;
      return (
        <div style={{ padding: '14px 16px', borderRadius: 'var(--radius, 8px)', background: p.bg, border: `1px solid ${p.border}`, color: p.text }}>
          <div style={{ fontSize: 14, fontWeight: 700, marginBottom: 4 }}>{str(props, 'title', 'Notice')}</div>
          <div style={{ fontSize: 13 }}>{str(props, 'description', 'Alert message.')}</div>
        </div>
      );
    }
    case 'soundcloud':
      return (
        <div style={{ padding: 16, borderRadius: 'var(--radius, 8px)', background: '#fff7ed', border: '1px solid #fed7aa', display: 'flex', alignItems: 'center', gap: 12 }}>
          <div style={{ width: 40, height: 40, borderRadius: '50%', background: '#f97316', color: '#fff', display: 'flex', alignItems: 'center', justifyContent: 'center', fontWeight: 700 }}>♫</div>
          <div>
            <div style={{ fontSize: 13, fontWeight: 700 }}>{str(props, 'title', 'SoundCloud Track')}</div>
            <div style={{ fontSize: 11, color: '#9a3412' }}>{str(props, 'url', 'https://soundcloud.com/...')}</div>
          </div>
        </div>
      );
    case 'html':
      return (
        <div style={{ padding: '10px 14px', borderRadius: 6, background: '#0f172a', color: '#e2e8f0', fontFamily: 'monospace', fontSize: 12, overflowX: 'auto' }}>
          {str(props, 'code', '<div>Custom HTML</div>')}
        </div>
      );
    case 'menu_anchor':
      return (
        <div style={{ padding: '6px 12px', borderRadius: 6, background: '#f1f5f9', border: '1px dashed #94a3b8', fontSize: 11, color: '#475569' }}>
          # Anchor Target: <strong>{str(props, 'anchorId', 'section-1')}</strong>
        </div>
      );
    // Theme-specific & legacy ZeroBlocks blocks
    case 'cta':
      return (
        <div style={{ background: 'var(--color-surface, #f8fafc)', border: '1px solid var(--color-border, #e2e8f0)', borderRadius: 'var(--radius, 12px)', padding: '24px 28px', display: 'flex', flexWrap: 'wrap', alignItems: 'center', justifyContent: 'space-between', gap: 16 }}>
          <div>
            <h3 style={{ margin: '0 0 6px', fontSize: 22, fontFamily: 'var(--font-heading, serif)' }}>{str(props, 'title', 'Ready to get started?')}</h3>
            <p style={{ margin: 0, fontSize: 14, color: 'var(--color-muted, #475569)' }}>{str(props, 'description', 'Publish fast, accessible sites with ZeroBlocks.')}</p>
          </div>
          <span style={{ padding: '10px 18px', borderRadius: 'var(--radius, 8px)', background: 'var(--color-primary, #0f172a)', color: '#fff', fontSize: 13, fontWeight: 600 }}>
            {str(props, 'button_label', 'Explore')}
          </span>
        </div>
      );
    case 'gallery_showcase':
      return (
        <div>
          <h3 style={{ margin: '0 0 16px', fontSize: 22, fontFamily: 'var(--font-heading, serif)' }}>{str(props, 'heading', 'Selected Works')}</h3>
          <div style={{ display: 'grid', gap: 16, gridTemplateColumns: 'repeat(2, minmax(0, 1fr))' }}>
            {[
              { title: str(props, 'work1_title', 'Architectural Monograph'), meta: str(props, 'work1_meta', 'Editorial Design • 2026') },
              { title: str(props, 'work2_title', 'Kinetic Type System'), meta: str(props, 'work2_meta', 'Identity • 2026') },
            ].map((item, idx) => (
              <div key={idx} style={{ border: '1px solid #e2e8f0', borderRadius: 8, overflow: 'hidden', background: '#fff' }}>
                <div style={{ height: 140, background: 'linear-gradient(135deg, #e2e8f0, #cbd5e1)', display: 'flex', alignItems: 'center', justifyContent: 'center', fontSize: 11, fontWeight: 600, color: '#64748b' }}>
                  PROJECT {idx + 1}
                </div>
                <div style={{ padding: 14 }}>
                  <div style={{ fontWeight: 600, fontSize: 15 }}>{item.title}</div>
                  <div style={{ fontSize: 12, color: '#64748b' }}>{item.meta}</div>
                </div>
              </div>
            ))}
          </div>
        </div>
      );
    default:
      return (
        <div style={{ padding: 18, borderRadius: 'var(--radius, 8px)', border: '1px solid var(--color-border, #e2e8f0)', background: 'var(--color-surface, #fff)' }}>
          <div style={{ fontSize: 11, fontWeight: 700, textTransform: 'uppercase', color: '#64748b', marginBottom: 4 }}>
            {widget?.label || widgetType}
          </div>
          <div style={{ fontSize: 14 }}>
            {str(props, 'title') || str(props, 'heading') || str(props, 'label') || widget?.description || widgetType}
          </div>
        </div>
      );
  }
}
