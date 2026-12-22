import type { ReactNode } from 'react';

export type ViewportMode = 'desktop' | 'tablet' | 'mobile';

export interface ResponsiveValue<T> {
  desktop?: T;
  tablet?: T;
  mobile?: T;
}

export interface SpacingBox {
  top?: number;
  right?: number;
  bottom?: number;
  left?: number;
  unit?: 'px' | '%' | 'rem';
}

export interface BackgroundStyle {
  type?: 'none' | 'classic' | 'gradient';
  color?: string;
  image?: string;
  size?: 'cover' | 'contain' | 'auto';
  position?: string;
  gradientColorA?: string;
  gradientColorB?: string;
  gradientAngle?: number;
  overlayColor?: string;
  overlayOpacity?: number;
}

export interface BorderStyle {
  type?: 'none' | 'solid' | 'dashed' | 'dotted' | 'double';
  width?: number;
  color?: string;
  radius?: number;
  shadow?: 'none' | 'sm' | 'md' | 'lg' | 'xl';
}

export interface ShapeDividerStyle {
  top?: 'none' | 'waves' | 'slant' | 'curve' | 'triangle';
  topColor?: string;
  topHeight?: number;
  bottom?: 'none' | 'waves' | 'slant' | 'curve' | 'triangle';
  bottomColor?: string;
  bottomHeight?: number;
}

export interface FilterStyle {
  blur?: number;
  brightness?: number;
  contrast?: number;
  saturate?: number;
  blendMode?: 'normal' | 'multiply' | 'screen' | 'overlay' | 'darken' | 'lighten';
}

export interface MotionHoverStyle {
  entranceAnimation?: 'none' | 'fadeIn' | 'fadeInUp' | 'fadeInDown' | 'zoomIn' | 'slideInLeft';
  hoverTransitionMs?: number;
  hoverScale?: number;
  hoverOpacity?: number;
}

export interface PositioningStyle {
  position?: 'default' | 'relative' | 'absolute' | 'fixed';
  zIndex?: number;
  width?: string;
  order?: ResponsiveValue<number>;
}

export interface ContainerLayoutStyle {
  display?: 'flex' | 'grid';
  flexDirection?: ResponsiveValue<'row' | 'column' | 'row-reverse' | 'column-reverse'>;
  justifyContent?: 'flex-start' | 'center' | 'flex-end' | 'space-between' | 'space-around';
  alignItems?: 'stretch' | 'flex-start' | 'center' | 'flex-end';
  flexWrap?: 'nowrap' | 'wrap';
  gridColumns?: ResponsiveValue<number>;
  gap?: ResponsiveValue<number>;
  minHeight?: number;
  contentWidth?: 'boxed' | 'full';
  maxWidth?: number;
}

export interface ElementStyleConfig {
  padding?: ResponsiveValue<SpacingBox>;
  margin?: ResponsiveValue<SpacingBox>;
  background?: BackgroundStyle;
  border?: BorderStyle;
  shapeDivider?: ShapeDividerStyle;
  filters?: FilterStyle;
  motion?: MotionHoverStyle;
  textAlign?: ResponsiveValue<'left' | 'center' | 'right' | 'justify'>;
  textColor?: string;
  fontSize?: ResponsiveValue<number>;
  fontWeight?: string;
  lineHeight?: number;
}

export interface ElementAdvancedConfig {
  anchorId?: string;
  customClass?: string;
  positioning?: PositioningStyle;
  hideDesktop?: boolean;
  hideTablet?: boolean;
  hideMobile?: boolean;
}

export interface WidgetFieldDef {
  name: string;
  label: string;
  type: 'text' | 'textarea' | 'number' | 'select' | 'toggle' | 'color' | 'url' | 'image' | 'code';
  default?: unknown;
  options?: string[];
  placeholder?: string;
}

export type WidgetCategory = 'layout' | 'basic' | 'general' | 'theme';

export interface WidgetDefinition {
  name: string;
  label: string;
  category: WidgetCategory;
  description: string;
  icon: string;
  isContainer?: boolean;
  fields: WidgetFieldDef[];
  defaultProps: Record<string, unknown>;
}

export interface BuilderBlockItem {
  type: string;
  props?: Record<string, unknown>;
  children?: BuilderBlockItem[];
}

export interface CanonicalLayoutLike {
  version?: number;
  editor?: string;
  content?: BuilderBlockItem[];
  root?: Record<string, unknown>;
  zones?: Record<string, unknown>;
  [key: string]: unknown;
}

export interface ThemeBlockManifestLike {
  name: string;
  label: string;
  category?: string;
  description?: string;
  fields: Array<{
    name: string;
    label: string;
    type: string;
    default?: unknown;
    options?: string[];
  }>;
}

export interface ThemeLike {
  slug: string;
  name: string;
  tokens: Record<string, string>;
  blocks: ThemeBlockManifestLike[];
}

export interface BuilderTemplate {
  id: string;
  name: string;
  category: 'section' | 'page';
  description: string;
  blocks: BuilderBlockItem[];
}

export interface VisualBuilderHostProps {
  title: string;
  theme: ThemeLike;
  initialLayout: CanonicalLayoutLike;
  saving?: boolean;
  fullScreen?: boolean;
  status?: string;
  canPublish?: boolean;
  previewing?: boolean;
  onSave: (layout: CanonicalLayoutLike) => Promise<void> | void;
  onPublish?: (layout: CanonicalLayoutLike) => Promise<void> | void;
  onPreview?: () => void;
  onChange?: (layout: CanonicalLayoutLike) => void;
  onTokensUpdated?: (tokens: Record<string, string>) => void;
  onClose?: () => void;
  onUploadImage?: (file: File) => Promise<{ url: string }>;
  renderMediaPicker?: (opts: {
    open: boolean;
    onClose: () => void;
    onSelect: (url: string) => void;
  }) => ReactNode;
  renderTokensDrawer?: (opts: {
    open: boolean;
    tokens: Record<string, string>;
    onTokensChange: (tokens: Record<string, string>) => void;
    onSaved: (tokens: Record<string, string>) => void;
    onClose: () => void;
  }) => ReactNode;
}
