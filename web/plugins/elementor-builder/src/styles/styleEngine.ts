import type { CSSProperties } from 'react';
import type {
  ContainerLayoutStyle,
  ElementAdvancedConfig,
  ElementStyleConfig,
  ResponsiveValue,
  SpacingBox,
  ViewportMode,
} from '../types';

const SHADOW_MAP: Record<string, string> = {
  none: 'none',
  sm: '0 1px 3px rgba(15, 23, 42, 0.08)',
  md: '0 4px 14px rgba(15, 23, 42, 0.12)',
  lg: '0 12px 28px rgba(15, 23, 42, 0.16)',
  xl: '0 20px 44px rgba(15, 23, 42, 0.22)',
};

export function resolveResponsive<T>(
  val: ResponsiveValue<T> | undefined,
  viewport: ViewportMode,
  fallback?: T,
): T | undefined {
  if (!val) return fallback;
  if (viewport === 'mobile') return val.mobile ?? val.tablet ?? val.desktop ?? fallback;
  if (viewport === 'tablet') return val.tablet ?? val.desktop ?? fallback;
  return val.desktop ?? fallback;
}

/** Merges spacing per side, matching how the published CSS cascades between breakpoints. */
export function resolveSpacing(
  val: ResponsiveValue<SpacingBox> | undefined,
  viewport: ViewportMode,
): SpacingBox {
  const defined = (box: SpacingBox | undefined) =>
    Object.fromEntries(Object.entries(box ?? {}).filter(([, v]) => v !== undefined && v !== null));
  return {
    ...defined(val?.desktop),
    ...(viewport !== 'desktop' ? defined(val?.tablet) : {}),
    ...(viewport === 'mobile' ? defined(val?.mobile) : {}),
  };
}

function applySpacing(
  target: CSSProperties,
  prefix: 'padding' | 'margin',
  box: SpacingBox | undefined,
) {
  if (!box) return;
  const unit = box.unit || 'px';
  if (box.top !== undefined) target[`${prefix}Top`] = `${box.top}${unit}`;
  if (box.right !== undefined) target[`${prefix}Right`] = `${box.right}${unit}`;
  if (box.bottom !== undefined) target[`${prefix}Bottom`] = `${box.bottom}${unit}`;
  if (box.left !== undefined) target[`${prefix}Left`] = `${box.left}${unit}`;
}

export function getElementStyle(props: Record<string, unknown>): ElementStyleConfig {
  const raw = props._style;
  return raw && typeof raw === 'object' ? (raw as ElementStyleConfig) : {};
}

export function getElementAdvanced(props: Record<string, unknown>): ElementAdvancedConfig {
  const raw = props._advanced;
  return raw && typeof raw === 'object' ? (raw as ElementAdvancedConfig) : {};
}

export function getContainerLayout(props: Record<string, unknown>): ContainerLayoutStyle {
  const raw = props._layout;
  return raw && typeof raw === 'object' ? (raw as ContainerLayoutStyle) : {};
}

export function computeElementCSS(
  style: ElementStyleConfig,
  advanced: ElementAdvancedConfig,
  viewport: ViewportMode,
): CSSProperties {
  const out: CSSProperties = {};

  applySpacing(out, 'padding', resolveSpacing(style.padding, viewport));
  applySpacing(out, 'margin', resolveSpacing(style.margin, viewport));

  const bg = style.background;
  if (bg) {
    if (bg.type === 'classic') {
      if (bg.color) out.backgroundColor = bg.color;
      if (bg.image) {
        out.backgroundImage = `url(${JSON.stringify(bg.image)})`;
        out.backgroundSize = bg.size || 'cover';
        out.backgroundPosition = bg.position || 'center';
        out.backgroundRepeat = 'no-repeat';
      }
    } else if (bg.type === 'gradient') {
      const a = bg.gradientColorA || '#0f172a';
      const b = bg.gradientColorB || '#334155';
      const angle = bg.gradientAngle ?? 135;
      out.backgroundImage = `linear-gradient(${angle}deg, ${a}, ${b})`;
    }
  }

  const border = style.border;
  if (border) {
    if (border.type && border.type !== 'none' && (border.width ?? 0) > 0) {
      out.borderStyle = border.type;
      out.borderWidth = `${border.width}px`;
      out.borderColor = border.color || '#cbd5e1';
    }
    if (border.radius && border.radius > 0) {
      out.borderRadius = `${border.radius}px`;
    }
    if (border.shadow && border.shadow !== 'none') {
      out.boxShadow = SHADOW_MAP[border.shadow] || 'none';
    }
  }

  const filters = style.filters;
  if (filters) {
    const parts: string[] = [];
    if (filters.blur && filters.blur > 0) parts.push(`blur(${filters.blur}px)`);
    if (filters.brightness !== undefined && filters.brightness !== 100)
      parts.push(`brightness(${filters.brightness}%)`);
    if (filters.contrast !== undefined && filters.contrast !== 100)
      parts.push(`contrast(${filters.contrast}%)`);
    if (filters.saturate !== undefined && filters.saturate !== 100)
      parts.push(`saturate(${filters.saturate}%)`);
    if (parts.length > 0) out.filter = parts.join(' ');
    if (filters.blendMode && filters.blendMode !== 'normal') {
      out.mixBlendMode = filters.blendMode;
    }
  }

  const align = resolveResponsive(style.textAlign, viewport);
  if (align) out.textAlign = align;
  if (style.textColor) out.color = style.textColor;
  const fs = resolveResponsive(style.fontSize, viewport);
  if (fs && fs > 0) out.fontSize = `${fs}px`;
  if (style.fontWeight) out.fontWeight = style.fontWeight;
  if (style.lineHeight && style.lineHeight > 0) out.lineHeight = style.lineHeight;

  if (style.motion?.hoverTransitionMs) {
    out.transitionDuration = `${style.motion.hoverTransitionMs}ms`;
  }

  const pos = advanced.positioning;
  if (pos) {
    if (pos.position && pos.position !== 'default') {
      out.position = pos.position;
    }
    if (pos.zIndex !== undefined) out.zIndex = pos.zIndex;
    if (pos.width) out.width = pos.width;
    const order = resolveResponsive(pos.order, viewport);
    if (order !== undefined) out.order = order;
  }

  return out;
}

export function computeContainerCSS(
  layout: ContainerLayoutStyle,
  viewport: ViewportMode,
): CSSProperties {
  const display = layout.display || 'flex';
  const gap = resolveResponsive(layout.gap, viewport, 16) ?? 16;
  const out: CSSProperties = {
    display,
    gap: `${gap}px`,
    minHeight: layout.minHeight ? `${layout.minHeight}px` : '80px',
    width: '100%',
    margin: layout.contentWidth === 'boxed' ? '0 auto' : undefined,
    maxWidth:
      layout.contentWidth === 'boxed' ? `${layout.maxWidth || 1140}px` : undefined,
  };

  if (display === 'grid') {
    const cols = resolveResponsive(layout.gridColumns, viewport, 2) ?? 2;
    out.gridTemplateColumns = `repeat(${Math.max(1, Math.min(cols, 12))}, minmax(0, 1fr))`;
    out.alignItems = layout.alignItems || 'stretch';
  } else {
    out.flexDirection = resolveResponsive(layout.flexDirection, viewport, 'column') || 'column';
    out.justifyContent = layout.justifyContent || 'flex-start';
    out.alignItems = layout.alignItems || 'stretch';
    out.flexWrap = layout.flexWrap || 'nowrap';
  }

  return out;
}

export function getShapeDividerPath(type: string | undefined): string | null {
  switch (type) {
    case 'waves':
      return 'M0,32 C240,96 480,0 720,48 C960,96 1200,16 1440,64 L1440,100 L0,100 Z';
    case 'slant':
      return 'M0,100 L1440,0 L1440,100 Z';
    case 'curve':
      return 'M0,100 Q720,0 1440,100 Z';
    case 'triangle':
      return 'M0,100 L720,0 L1440,100 Z';
    default:
      return null;
  }
}
