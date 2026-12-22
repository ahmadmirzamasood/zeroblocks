import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ChangeEvent,
  type CSSProperties,
  type ReactElement,
  type ReactNode,
} from 'react';
import {
  Editor,
  Element,
  Frame,
  useEditor,
  useNode,
  type SerializedNodes,
} from '@craftjs/core';
import {
  computeContainerCSS,
  computeElementCSS,
  getContainerLayout,
  getElementAdvanced,
  getElementStyle,
  getShapeDividerPath,
  resolveResponsive,
  resolveSpacing,
} from './styles/styleEngine';
import { FREE_TEMPLATES, mergeThemeWidgets } from './widgets/registry';
import { renderWidgetPreview } from './widgets/renderers';
import { FinderModal, type FinderAction } from './components/FinderModal';
import { TemplatesModal } from './components/TemplatesModal';
import type {
  BackgroundStyle,
  BorderStyle,
  BuilderBlockItem,
  CanonicalLayoutLike,
  ContainerLayoutStyle,
  ElementAdvancedConfig,
  ElementStyleConfig,
  FilterStyle,
  MotionHoverStyle,
  ShapeDividerStyle,
  SpacingBox,
  ViewportMode,
  VisualBuilderHostProps,
  WidgetDefinition,
} from './types';

interface BuilderNodeProps {
  widgetType: string;
  widgetProps: Record<string, unknown>;
  children?: ReactNode;
}

interface ClipboardItem {
  widgetType: string;
  widgetProps: Record<string, unknown>;
  isContainer: boolean;
}

interface BuilderContextValue {
  widgetsByName: Map<string, WidgetDefinition>;
  viewport: ViewportMode;
  darkMode: boolean;
  clipboard: ClipboardItem | null;
  setClipboard: (item: ClipboardItem | null) => void;
  cssVars: Record<string, string>;
}

const BuilderContext = createContext<BuilderContextValue>({
  widgetsByName: new Map(),
  viewport: 'desktop',
  darkMode: false,
  clipboard: null,
  setClipboard: () => {},
  cssVars: {},
});

function ShapeDividerSVG({
  position,
  type,
  color,
  height,
}: {
  position: 'top' | 'bottom';
  type?: string;
  color?: string;
  height?: number;
}) {
  const path = getShapeDividerPath(type);
  if (!path) return null;
  return (
    <div
      style={{
        position: 'absolute',
        left: 0,
        right: 0,
        [position]: 0,
        height: `${height || 36}px`,
        pointerEvents: 'none',
        overflow: 'hidden',
        transform: position === 'top' ? 'rotate(180deg)' : undefined,
        zIndex: 1,
      }}
    >
      <svg viewBox="0 0 1440 100" preserveAspectRatio="none" style={{ width: '100%', height: '100%', display: 'block' }}>
        <path d={path} fill={color || '#ffffff'} />
      </svg>
    </div>
  );
}

function NodeToolbar({
  id,
  label,
  widgetType,
  widgetProps,
  isContainer,
  isHiddenInViewport,
  dragRef,
}: {
  id: string;
  label: string;
  widgetType: string;
  widgetProps: Record<string, unknown>;
  isContainer: boolean;
  isHiddenInViewport: boolean;
  dragRef: (ref: HTMLElement | null) => void;
}) {
  const { actions, query } = useEditor();
  const { clipboard, setClipboard } = useContext(BuilderContext);

  const moveNode = (dir: -1 | 1) => {
    const parentId = query.node(id).get().data.parent;
    if (!parentId) return;
    const siblings = query.node(parentId).get().data.nodes;
    const idx = siblings.indexOf(id);
    const target = idx + dir;
    if (idx === -1 || target < 0 || target >= siblings.length) return;
    actions.move(id, parentId, target);
  };

  const duplicateNode = () => {
    const parentId = query.node(id).get().data.parent;
    if (!parentId) return;
    const siblings = query.node(parentId).get().data.nodes;
    const idx = siblings.indexOf(id);
    const source = serializeNodeRecursive(query.getSerializedNodes(), id, idx);
    if (!source) return;
    const cloned = withoutIds(JSON.parse(JSON.stringify(source)) as BuilderBlockItem);
    const el = buildElementFromBlock(cloned, `dup-${id}`);
    const tree = query.parseReactElement(el).toNodeTree();
    actions.addNodeTree(tree, parentId, idx + 1);
  };

  const pasteStyle = () => {
    if (!clipboard?.widgetProps._style) return;
    const copiedStyle = JSON.parse(JSON.stringify(clipboard.widgetProps._style)) as ElementStyleConfig;
    actions.setProp(id, (props: BuilderNodeProps) => {
      props.widgetProps = { ...props.widgetProps, _style: copiedStyle };
    });
  };

  return (
    <div className="absolute top-0 left-1/2 z-30 flex -translate-x-1/2 -translate-y-1/2 items-center gap-0.5 rounded-full bg-slate-900 px-2 py-0.5 text-xs font-medium text-white shadow-md">
      <button
        type="button"
        ref={dragRef}
        title="Drag to reorder"
        aria-label={`Drag ${label} to reorder`}
        className="cursor-grab px-1 active:cursor-grabbing"
      >
        <span aria-hidden="true">⋮⋮</span> {label}
      </button>
      {isHiddenInViewport && (
        <span className="rounded bg-slate-700 px-1 text-xs uppercase">Hidden</span>
      )}
      <span className="mx-0.5 h-3 w-px bg-slate-600" />
      <button type="button" title="Move up" aria-label="Move element up" onClick={(e) => { e.stopPropagation(); moveNode(-1); }} className="rounded px-1 hover:bg-slate-700"><span aria-hidden="true">↑</span></button>
      <button type="button" title="Move down" aria-label="Move element down" onClick={(e) => { e.stopPropagation(); moveNode(1); }} className="rounded px-1 hover:bg-slate-700"><span aria-hidden="true">↓</span></button>
      <button
        type="button"
        title="Copy element / style"
        onClick={(e) => {
          e.stopPropagation();
          setClipboard({
            widgetType,
            widgetProps: JSON.parse(JSON.stringify(widgetProps)) as Record<string, unknown>,
            isContainer,
          });
        }}
        className="rounded px-1 hover:bg-slate-700"
      >
        Copy
      </button>
      {clipboard && (
        <button
          type="button"
          title="Paste Style"
          onClick={(e) => {
            e.stopPropagation();
            pasteStyle();
          }}
          className="rounded px-1 hover:bg-slate-700"
        >
          Style
        </button>
      )}
      <button type="button" title="Duplicate" aria-label="Duplicate element" onClick={(e) => { e.stopPropagation(); duplicateNode(); }} className="rounded px-1 hover:bg-slate-700"><span aria-hidden="true">⧉</span></button>
      <button type="button" title="Delete" aria-label="Delete element" onClick={(e) => { e.stopPropagation(); actions.delete(id); }} className="rounded px-1 hover:bg-rose-600"><span aria-hidden="true">✕</span></button>
    </div>
  );
}

function BuilderContainer({ widgetType = 'container', widgetProps = {}, children }: BuilderNodeProps) {
  const { viewport } = useContext(BuilderContext);
  const {
    id,
    connectors: { connect, drag },
    selected,
    hovered,
  } = useNode((node) => ({
    selected: node.events.selected,
    hovered: node.events.hovered,
  }));

  const styleCfg = getElementStyle(widgetProps);
  const advCfg = getElementAdvanced(widgetProps);
  const layoutCfg = getContainerLayout(widgetProps);
  const isHidden =
    (viewport === 'desktop' && Boolean(advCfg.hideDesktop)) ||
    (viewport === 'tablet' && Boolean(advCfg.hideTablet)) ||
    (viewport === 'mobile' && Boolean(advCfg.hideMobile));

  const wrapperCSS = computeElementCSS(styleCfg, advCfg, viewport);
  const containerCSS = computeContainerCSS(layoutCfg, viewport);
  const bg = styleCfg.background;
  const divider = styleCfg.shapeDivider;
  const label = typeof widgetProps.label === 'string' && widgetProps.label.trim() ? widgetProps.label : 'Container';

  return (
    <div
      ref={(ref) => {
        if (ref) connect(ref);
      }}
      id={advCfg.anchorId || undefined}
      style={{ position: 'relative', ...wrapperCSS }}
      className={`group transition-[box-shadow,opacity] duration-150 ease-out motion-reduce:transition-none ${advCfg.customClass || ''} ${
        selected
          ? 'ring-2 ring-slate-900 ring-inset'
          : hovered
            ? 'ring-1 ring-dashed ring-slate-400 ring-inset'
            : 'ring-1 ring-dashed ring-slate-200/80 ring-inset'
      } ${isHidden ? 'opacity-40' : ''}`}
    >
      {bg?.overlayColor && (
        <div
          style={{
            position: 'absolute',
            inset: 0,
            backgroundColor: bg.overlayColor,
            opacity: bg.overlayOpacity ?? 0.35,
            pointerEvents: 'none',
          }}
        />
      )}
      <ShapeDividerSVG position="top" type={divider?.top} color={divider?.topColor} height={divider?.topHeight} />
      <ShapeDividerSVG position="bottom" type={divider?.bottom} color={divider?.bottomColor} height={divider?.bottomHeight} />

      {(selected || hovered) && (
        <NodeToolbar
          id={id}
          label={label}
          widgetType={widgetType}
          widgetProps={widgetProps}
          isContainer
          isHiddenInViewport={isHidden}
          dragRef={(ref) => {
            if (ref) drag(ref);
          }}
        />
      )}

      <div style={{ position: 'relative', zIndex: 2, ...containerCSS }}>
        {children}
      </div>
    </div>
  );
}

BuilderContainer.craft = {
  displayName: 'Container',
  props: {
    widgetType: 'container',
    widgetProps: {},
  },
};

function BuilderWidget({ widgetType, widgetProps = {} }: BuilderNodeProps) {
  const { widgetsByName, viewport } = useContext(BuilderContext);
  const widget = widgetsByName.get(widgetType);
  const {
    id,
    connectors: { connect, drag },
    selected,
    hovered,
  } = useNode((node) => ({
    selected: node.events.selected,
    hovered: node.events.hovered,
  }));

  const styleCfg = getElementStyle(widgetProps);
  const advCfg = getElementAdvanced(widgetProps);
  const isHidden =
    (viewport === 'desktop' && Boolean(advCfg.hideDesktop)) ||
    (viewport === 'tablet' && Boolean(advCfg.hideTablet)) ||
    (viewport === 'mobile' && Boolean(advCfg.hideMobile));

  const wrapperCSS = computeElementCSS(styleCfg, advCfg, viewport);

  return (
    <div
      ref={(ref) => {
        if (ref) connect(ref);
      }}
      id={advCfg.anchorId || undefined}
      style={{ position: 'relative', ...wrapperCSS }}
      className={`group transition-[box-shadow,opacity] duration-150 ease-out motion-reduce:transition-none ${advCfg.customClass || ''} ${
        selected
          ? 'ring-2 ring-slate-900 ring-inset'
          : hovered
            ? 'ring-1 ring-dashed ring-slate-400 ring-inset'
            : ''
      } ${isHidden ? 'opacity-40' : ''}`}
    >
      {(selected || hovered) && (
        <NodeToolbar
          id={id}
          label={widget?.label || widgetType}
          widgetType={widgetType}
          widgetProps={widgetProps}
          isContainer={false}
          isHiddenInViewport={isHidden}
          dragRef={(ref) => {
            if (ref) drag(ref);
          }}
        />
      )}
      {renderWidgetPreview(widget, widgetType, widgetProps)}
    </div>
  );
}

BuilderWidget.craft = {
  displayName: 'Widget',
  props: {
    widgetType: 'heading',
    widgetProps: {},
  },
};

function BuilderRoot({ children }: { children?: ReactNode }) {
  // Craft snapshots Frame children once, so live token edits must arrive through context.
  const { cssVars } = useContext(BuilderContext);
  const {
    connectors: { connect },
  } = useNode();

  return (
    <div
      ref={(ref) => {
        if (ref) connect(ref);
      }}
      style={{
        ...(cssVars as CSSProperties),
        minHeight: '640px',
        background: 'var(--color-bg, #ffffff)',
        color: 'var(--color-text, #0f172a)',
        fontFamily: 'var(--font-body, system-ui, sans-serif)',
      }}
      className="w-full"
    >
      {children}
    </div>
  );
}

BuilderRoot.craft = {
  displayName: 'Canvas',
  rules: {
    canDrag: () => false,
  },
};

function withoutIds(item: BuilderBlockItem): BuilderBlockItem {
  const props = { ...item.props };
  delete props.id;
  return { ...item, props, ...(item.children ? { children: item.children.map(withoutIds) } : {}) };
}

const LEGACY_SPACER_HEIGHTS: Record<string, number> = { sm: 24, md: 48, lg: 80 };

/** Maps props saved by the previous editor onto the fields this builder edits. */
function upgradeLegacyProps(type: string, props: Record<string, unknown>): Record<string, unknown> {
  if (type === 'heading' && props.tag === undefined && typeof props.level === 'string') {
    return { ...props, tag: props.level };
  }
  if (type === 'spacer' && props.height === undefined) {
    return { ...props, height: LEGACY_SPACER_HEIGHTS[String(props.size)] ?? 48 };
  }
  return props;
}

function buildElementFromBlock(item: BuilderBlockItem, key: string): ReactElement {
  const props = upgradeLegacyProps(item.type, item.props ?? {});
  if (item.type === 'container') {
    return (
      <Element
        key={key}
        is={BuilderContainer}
        canvas
        widgetType="container"
        widgetProps={props}
      >
        {(item.children ?? []).map((child, idx) =>
          buildElementFromBlock(child, `${key}-${idx}`),
        )}
      </Element>
    );
  }
  return <BuilderWidget key={key} widgetType={item.type} widgetProps={props} />;
}

function serializeNodeRecursive(nodes: SerializedNodes, nodeId: string, idx: number): BuilderBlockItem | null {
  const node = nodes[nodeId];
  if (!node) return null;
  const props = (node.props ?? {}) as Partial<BuilderNodeProps>;
  const widgetType = props.widgetType;
  if (!widgetType) return null;
  const widgetProps =
    props.widgetProps && typeof props.widgetProps === 'object' ? props.widgetProps : {};

  const out: BuilderBlockItem = {
    type: widgetType,
    props: {
      id: `${widgetType}-${idx + 1}`,
      ...widgetProps,
    },
  };

  if (Array.isArray(node.nodes) && node.nodes.length > 0) {
    const children: BuilderBlockItem[] = [];
    node.nodes.forEach((cid, cidx) => {
      const child = serializeNodeRecursive(nodes, cid, cidx);
      if (child) children.push(child);
    });
    out.children = children;
  }

  return out;
}

function serializedToCanonical(
  nodes: SerializedNodes,
  baseLayout: CanonicalLayoutLike,
): CanonicalLayoutLike {
  const root = nodes.ROOT;
  const childIds = Array.isArray(root?.nodes) ? root.nodes : [];
  const content: BuilderBlockItem[] = [];
  childIds.forEach((cid, idx) => {
    const item = serializeNodeRecursive(nodes, cid, idx);
    if (item) content.push(item);
  });

  return {
    version: 1,
    editor: 'visual',
    content,
    root: baseLayout.root && typeof baseLayout.root === 'object' ? baseLayout.root : { props: {} },
    ...(baseLayout.zones && typeof baseLayout.zones === 'object' ? { zones: baseLayout.zones } : {}),
  };
}

function NavigatorTree({
  nodeIds,
  depth,
  darkMode,
  widgetsByName,
}: {
  nodeIds: string[];
  depth: number;
  darkMode: boolean;
  widgetsByName: Map<string, WidgetDefinition>;
}) {
  const { actions, nodesMap, selectedId } = useEditor((state) => {
    const selectedSet = state.events.selected;
    return {
      nodesMap: state.nodes,
      selectedId: selectedSet.size > 0 ? Array.from(selectedSet)[0] : null,
    };
  });

  return (
    <div className="space-y-1">
      {nodeIds.map((nodeId) => {
        const node = nodesMap[nodeId];
        if (!node) return null;
        const props = (node.data.props ?? {}) as Partial<BuilderNodeProps>;
        const wType = props.widgetType || 'widget';
        const wDef = widgetsByName.get(wType);
        const childIds = node.data.nodes ?? [];
        const isSelected = selectedId === nodeId;
        const label =
          wType === 'container' && typeof props.widgetProps?.label === 'string' && props.widgetProps.label
            ? props.widgetProps.label
            : wDef?.label || wType;

        return (
          <div key={nodeId}>
            <div
              style={{ paddingInlineStart: `${depth * 14 + 10}px` }}
              className={`flex items-center justify-between rounded-lg py-1.5 pe-2 text-xs transition ${
                isSelected
                  ? darkMode
                    ? 'bg-white text-slate-900'
                    : 'bg-slate-900 text-white'
                  : darkMode
                    ? 'bg-slate-800/60 text-slate-200 hover:bg-slate-800'
                    : 'bg-white text-slate-700 hover:bg-slate-100'
              }`}
            >
              <button
                type="button"
                onClick={() => actions.selectNode(nodeId)}
                title={label}
                className="min-w-0 flex-1 truncate text-start font-medium"
              >
                <span aria-hidden="true">{wType === 'container' ? '▣ ' : '• '}</span>
                {label}
              </button>
              <button
                type="button"
                onClick={() => actions.delete(nodeId)}
                className={`ms-2 shrink-0 rounded px-1 ${
                  isSelected
                    ? darkMode ? 'text-slate-700 hover:text-slate-950' : 'text-slate-300 hover:text-white'
                    : darkMode ? 'text-slate-400 hover:text-white' : 'text-slate-500 hover:text-slate-900'
                }`}
                title={`Delete ${label}`}
                aria-label={`Delete ${label}`}
              >
                <span aria-hidden="true">✕</span>
              </button>
            </div>
            {childIds.length > 0 && (
              <div className="mt-1">
                <NavigatorTree
                  nodeIds={childIds}
                  depth={depth + 1}
                  darkMode={darkMode}
                  widgetsByName={widgetsByName}
                />
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}

const GLOBAL_TOKENS = [
  ['--color-primary', 'Primary Color'],
  ['--color-accent', 'Accent Color'],
  ['--color-text', 'Text Color'],
  ['--color-bg', 'Background Color'],
  ['--color-surface', 'Surface Color'],
  ['--font-heading', 'Heading Font'],
  ['--font-body', 'Body Font'],
  ['--container-width', 'Container Width'],
  ['--radius', 'Corner Radius'],
] as const;

function LeftPanel({
  widgets,
  widgetsByName,
  darkMode,
  tokens,
  onTokensChange,
  onOpenTokens,
}: {
  widgets: WidgetDefinition[];
  widgetsByName: Map<string, WidgetDefinition>;
  darkMode: boolean;
  tokens: Record<string, string>;
  onTokensChange: (next: Record<string, string>) => void;
  onOpenTokens?: () => void;
}) {
  const [tab, setTab] = useState<'widgets' | 'navigator' | 'global'>('widgets');
  const [search, setSearch] = useState('');
  const { connectors, actions, query, rootChildIds, selectedId } = useEditor((state) => {
    const selectedSet = state.events.selected;
    return {
      rootChildIds: state.nodes.ROOT?.data.nodes ?? [],
      selectedId: selectedSet.size > 0 ? Array.from(selectedSet)[0] : null,
    };
  });

  const grouped = useMemo(() => {
    const q = search.trim().toLowerCase();
    const order: Array<[string, string]> = [
      ['layout', 'Layout'],
      ['basic', 'Basic'],
      ['general', 'General'],
      ['theme', 'Theme Blocks'],
    ];
    return order
      .map(([cat, title]) => ({
        cat,
        title,
        items: widgets.filter(
          (w) =>
            w.category === cat &&
            (!q ||
              w.label.toLowerCase().includes(q) ||
              w.name.toLowerCase().includes(q) ||
              w.description.toLowerCase().includes(q)),
        ),
      }))
      .filter((g) => g.items.length > 0);
  }, [widgets, search]);

  const addWidget = (w: WidgetDefinition) => {
    const cloned = JSON.parse(JSON.stringify(w.defaultProps)) as Record<string, unknown>;
    const el = w.isContainer ? (
      <Element is={BuilderContainer} canvas widgetType="container" widgetProps={cloned} />
    ) : (
      <BuilderWidget widgetType={w.name} widgetProps={cloned} />
    );
    const targetParent =
      selectedId &&
      query.node(selectedId).get()?.data.isCanvas
        ? selectedId
        : 'ROOT';
    const tree = query.parseReactElement(el).toNodeTree();
    actions.addNodeTree(tree, targetParent);
  };

  const leftTabs = useMemo(
    () =>
      [
        ['widgets', 'Widgets'],
        ['navigator', `Layers (${rootChildIds.length})`],
        ['global', 'Global'],
      ] as const,
    [rootChildIds.length],
  );

  return (
    <aside
      className={`hidden w-72 shrink-0 flex-col border-e lg:flex ${
        darkMode
          ? 'border-slate-800 bg-slate-900 text-slate-100'
          : 'border-slate-200 bg-slate-50 text-slate-900'
      }`}
    >
      <div
        role="tablist"
        aria-label="Builder sidebar"
        className={`grid grid-cols-3 border-b text-xs font-semibold ${
          darkMode ? 'border-slate-800 bg-slate-950' : 'border-slate-200 bg-white'
        }`}
      >
        {leftTabs.map(([key, label], idx) => (
          <button
            key={key}
            type="button"
            role="tab"
            aria-selected={tab === key}
            tabIndex={tab === key ? 0 : -1}
            onClick={() => setTab(key)}
            onKeyDown={(e) => {
              if (e.key === 'ArrowRight') setTab(leftTabs[(idx + 1) % leftTabs.length][0]);
              else if (e.key === 'ArrowLeft') setTab(leftTabs[(idx - 1 + leftTabs.length) % leftTabs.length][0]);
            }}
            className={`py-2.5 transition ${
              tab === key
                ? darkMode
                  ? 'border-b-2 border-white text-white'
                  : 'border-b-2 border-slate-900 text-slate-900'
                : darkMode ? 'text-slate-400 hover:text-white' : 'text-slate-600 hover:text-slate-900'
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      {tab === 'widgets' && (
        <div className="flex min-h-0 flex-1 flex-col">
          <div className={`border-b p-3 ${darkMode ? 'border-slate-800' : 'border-slate-200'}`}>
            <input
              type="text"
              aria-label="Search widgets"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Search widgets..."
              className={`w-full rounded-lg border px-3 py-1.5 text-xs focus-visible:outline-2 focus-visible:outline-offset-1 ${
                darkMode
                  ? 'border-slate-700 bg-slate-800 text-slate-100 focus-visible:outline-slate-400'
                  : 'border-slate-200 bg-white text-slate-800 focus-visible:outline-slate-900'
              }`}
            />
          </div>
          <div className="min-h-0 flex-1 space-y-4 overflow-y-auto overscroll-contain p-3">
            {grouped.map((g) => (
              <div key={g.cat}>
                <div className={`mb-2 text-xs font-bold tracking-wider uppercase ${darkMode ? 'text-slate-400' : 'text-slate-600'}`}>
                  {g.title}
                </div>
                <div className="grid grid-cols-2 gap-2">
                  {g.items.map((w) => (
                    <button
                      key={w.name}
                      type="button"
                      ref={(ref) => {
                        if (ref) {
                          const cloned = JSON.parse(JSON.stringify(w.defaultProps)) as Record<string, unknown>;
                          connectors.create(
                            ref,
                            w.isContainer ? (
                              <Element is={BuilderContainer} canvas widgetType="container" widgetProps={cloned} />
                            ) : (
                              <BuilderWidget widgetType={w.name} widgetProps={cloned} />
                            ),
                          );
                        }
                      }}
                      onClick={() => addWidget(w)}
                      title={w.description}
                      className={`flex cursor-grab flex-col items-center justify-center rounded-xl border p-2.5 text-center transition active:cursor-grabbing ${
                        darkMode
                          ? 'border-slate-800 bg-slate-800/70 hover:border-slate-600'
                          : 'border-slate-200 bg-white hover:border-slate-400'
                      }`}
                    >
                      <div
                        aria-hidden="true"
                        className={`mb-1 flex h-7 w-7 items-center justify-center rounded-lg text-xs font-bold ${
                          darkMode ? 'bg-slate-700 text-slate-200' : 'bg-slate-100 text-slate-700'
                        }`}
                      >
                        {w.icon}
                      </div>
                      <span className="line-clamp-2 text-xs font-medium">{w.label}</span>
                    </button>
                  ))}
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {tab === 'navigator' && (
        <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-2.5">
          {rootChildIds.length === 0 ? (
            <div className={`py-8 text-center text-xs ${darkMode ? 'text-slate-400' : 'text-slate-600'}`}>
              Canvas is empty. Drag or click a Container or Widget to start.
            </div>
          ) : (
            <NavigatorTree
              nodeIds={rootChildIds}
              depth={0}
              darkMode={darkMode}
              widgetsByName={widgetsByName}
            />
          )}
        </div>
      )}

      {tab === 'global' && (
        <div className="min-h-0 flex-1 space-y-3 overflow-y-auto overscroll-contain p-4 text-xs">
          <div className={`text-xs font-bold uppercase ${darkMode ? 'text-slate-400' : 'text-slate-600'}`}>Global Design System</div>
          <p className={darkMode ? 'text-slate-400' : 'text-slate-600'}>
            Theme tokens apply to the whole site. The canvas previews your edits; save them from Design Tokens.
          </p>
          {GLOBAL_TOKENS.filter(([key]) => tokens[key] !== undefined).map(([key, label]) => (
            <div key={key} className="space-y-1">
              <label htmlFor={`global${key}`} className={`block ${darkMode ? 'text-slate-300' : 'text-slate-700'}`}>{label}</label>
              <div className="flex items-center gap-1.5">
                {key.startsWith('--color-') && (
                  <input
                    type="color"
                    aria-label={`${label} color picker`}
                    value={/^#[0-9a-fA-F]{6}$/.test(tokens[key]) ? tokens[key] : '#000000'}
                    onChange={(e) => onTokensChange({ ...tokens, [key]: e.target.value })}
                    className="h-6 w-7 shrink-0 rounded border border-slate-300"
                  />
                )}
                <input
                  id={`global${key}`}
                  type="text"
                  value={tokens[key]}
                  onChange={(e) => onTokensChange({ ...tokens, [key]: e.target.value })}
                  className={`w-full rounded border px-2 py-1 text-xs ${
                    darkMode ? 'border-slate-700 bg-slate-800' : 'border-slate-200 bg-white'
                  }`}
                />
              </div>
            </div>
          ))}
          {onOpenTokens && (
            <button
              type="button"
              onClick={onOpenTokens}
              className="w-full rounded-lg bg-slate-900 px-3 py-2 text-xs font-medium text-white hover:bg-slate-800"
            >
              Review &amp; save tokens
            </button>
          )}
        </div>
      )}
    </aside>
  );
}

function RightInspector({
  widgetsByName,
  viewport,
  darkMode,
  onUploadImage,
  renderMediaPicker,
}: {
  widgetsByName: Map<string, WidgetDefinition>;
  viewport: ViewportMode;
  darkMode: boolean;
  onUploadImage?: (file: File) => Promise<{ url: string }>;
  renderMediaPicker?: VisualBuilderHostProps['renderMediaPicker'];
}) {
  const [tab, setTab] = useState<'content' | 'style' | 'advanced'>('content');
  const [mediaTarget, setMediaTarget] = useState<{ kind: 'field' | 'bg'; key: string } | null>(null);
  const [uploadingKey, setUploadingKey] = useState<string | null>(null);
  const [uploadErr, setUploadErr] = useState('');

  const { selected, actions } = useEditor((state) => {
    const set = state.events.selected;
    const id = set.size > 0 ? Array.from(set)[0] : null;
    if (!id || id === 'ROOT' || !state.nodes[id]) return { selected: null };
    const node = state.nodes[id];
    const props = (node.data.props ?? {}) as Partial<BuilderNodeProps>;
    return {
      selected: {
        id,
        widgetType: props.widgetType || '',
        widgetProps: (props.widgetProps ?? {}) as Record<string, unknown>,
      },
    };
  });

  const inputCls = `w-full rounded-lg border px-2.5 py-1.5 text-xs outline-none ${
    darkMode
      ? 'border-slate-700 bg-slate-800 text-slate-100 focus:border-slate-500'
      : 'border-slate-200 bg-white text-slate-800 focus:border-slate-400'
  }`;

  if (!selected) {
    return (
      <aside
        className={`flex w-80 shrink-0 flex-col border-l p-5 text-center ${
          darkMode
            ? 'border-slate-800 bg-slate-900 text-slate-300'
            : 'border-slate-200 bg-slate-50 text-slate-600'
        }`}
      >
        <div className="my-auto space-y-2">
          <div className="text-sm font-semibold">No Element Selected</div>
          <p className="text-xs opacity-70">
            Select any Container or Widget on the canvas or in Layers to edit its Layout, Content, Style, and Advanced settings.
          </p>
          <p className="text-[11px] opacity-50">Tip: Press Ctrl/Cmd + E to open Finder</p>
        </div>
      </aside>
    );
  }

  const wDef = widgetsByName.get(selected.widgetType);
  const isContainer = selected.widgetType === 'container';
  const styleCfg = getElementStyle(selected.widgetProps);
  const advCfg = getElementAdvanced(selected.widgetProps);
  const layoutCfg = getContainerLayout(selected.widgetProps);

  const updateField = (key: string, value: unknown) => {
    actions.setProp(selected.id, (props: BuilderNodeProps) => {
      props.widgetProps = { ...props.widgetProps, [key]: value };
    });
  };

  const updateStyle = (patch: Partial<ElementStyleConfig>) => {
    actions.setProp(selected.id, (props: BuilderNodeProps) => {
      props.widgetProps = {
        ...props.widgetProps,
        _style: { ...getElementStyle(props.widgetProps), ...patch },
      };
    });
  };

  const updateLayout = (patch: Partial<ContainerLayoutStyle>) => {
    actions.setProp(selected.id, (props: BuilderNodeProps) => {
      props.widgetProps = {
        ...props.widgetProps,
        _layout: { ...getContainerLayout(props.widgetProps), ...patch },
      };
    });
  };

  const updateAdvanced = (patch: Partial<ElementAdvancedConfig>) => {
    actions.setProp(selected.id, (props: BuilderNodeProps) => {
      props.widgetProps = {
        ...props.widgetProps,
        _advanced: { ...getElementAdvanced(props.widgetProps), ...patch },
      };
    });
  };

  const updateSpacingSide = (kind: 'padding' | 'margin', side: keyof SpacingBox, val: string) => {
    const currentResp = styleCfg[kind] ?? {};
    const currentBox = currentResp[viewport] ?? {};
    updateStyle({
      [kind]: {
        ...currentResp,
        [viewport]: {
          ...currentBox,
          [side]: val === '' ? undefined : Number(val),
        },
      },
    });
  };

  const handleFileUpload = async (
    target: { kind: 'field' | 'bg'; key: string },
    e: ChangeEvent<HTMLInputElement>,
  ) => {
    const file = e.target.files?.[0];
    if (!file || !onUploadImage) return;
    setUploadingKey(target.key);
    setUploadErr('');
    try {
      const res = await onUploadImage(file);
      if (target.kind === 'field') {
        updateField(target.key, res.url);
      } else {
        updateStyle({ background: { ...(styleCfg.background ?? {}), type: 'classic', image: res.url } });
      }
    } catch (err) {
      setUploadErr(err instanceof Error ? err.message : 'Upload failed');
    } finally {
      setUploadingKey(null);
      e.target.value = '';
    }
  };

  const activePadding = resolveSpacing(styleCfg.padding, viewport);
  const activeMargin = resolveSpacing(styleCfg.margin, viewport);
  const bg: BackgroundStyle = styleCfg.background ?? {};
  const border: BorderStyle = styleCfg.border ?? {};
  const divider: ShapeDividerStyle = styleCfg.shapeDivider ?? {};
  const filters: FilterStyle = styleCfg.filters ?? {};
  const motion: MotionHoverStyle = styleCfg.motion ?? {};

  return (
    <aside
      className={`hidden w-80 shrink-0 flex-col border-s lg:flex ${
        darkMode
          ? 'border-slate-800 bg-slate-900 text-slate-100'
          : 'border-slate-200 bg-slate-50 text-slate-900'
      }`}
    >
      <div
        className={`flex items-center justify-between border-b px-4 py-3 ${
          darkMode ? 'border-slate-800 bg-slate-950' : 'border-slate-200 bg-white'
        }`}
      >
        <div>
          <div className="text-xs font-semibold">{wDef?.label || selected.widgetType}</div>
          <div className={`text-xs uppercase ${darkMode ? 'text-slate-400' : 'text-slate-600'}`}>Editing: {viewport}</div>
        </div>
        <button
          type="button"
          onClick={() => actions.delete(selected.id)}
          className="rounded-md border border-rose-200 bg-rose-50 px-2 py-1 text-xs font-medium text-rose-600 hover:bg-rose-100"
        >
          Delete
        </button>
      </div>

      <div
        role="tablist"
        aria-label="Element inspector"
        className={`grid grid-cols-3 border-b text-xs font-semibold ${
          darkMode ? 'border-slate-800 bg-slate-950' : 'border-slate-200 bg-white'
        }`}
      >
        {(
          [
            ['content', isContainer ? 'Layout' : 'Content'],
            ['style', 'Style'],
            ['advanced', 'Advanced'],
          ] as const
        ).map(([t, label], idx, arr) => (
          <button
            key={t}
            type="button"
            role="tab"
            aria-selected={tab === t}
            tabIndex={tab === t ? 0 : -1}
            onClick={() => setTab(t)}
            onKeyDown={(e) => {
              if (e.key === 'ArrowRight') setTab(arr[(idx + 1) % arr.length][0]);
              else if (e.key === 'ArrowLeft') setTab(arr[(idx - 1 + arr.length) % arr.length][0]);
            }}
            className={`py-2.5 transition ${
              tab === t
                ? darkMode
                  ? 'border-b-2 border-white text-white'
                  : 'border-b-2 border-slate-900 text-slate-900'
                : darkMode ? 'text-slate-400 hover:text-white' : 'text-slate-600 hover:text-slate-900'
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      <div className="min-h-0 flex-1 space-y-4 overflow-y-auto overscroll-contain p-4 text-xs">
        {tab === 'content' && isContainer && (
          <div className="space-y-3">
            <div>
              <label className="mb-1 block text-[11px] font-medium">Container Label</label>
              <input
                type="text"
                value={typeof selected.widgetProps.label === 'string' ? selected.widgetProps.label : ''}
                onChange={(e) => updateField('label', e.target.value)}
                className={inputCls}
              />
            </div>
            <div className="grid grid-cols-2 gap-2">
              <div>
                <label className="mb-1 block text-[11px] font-medium">Layout Mode</label>
                <select
                  value={layoutCfg.display || 'flex'}
                  onChange={(e) => updateLayout({ display: e.target.value as 'flex' | 'grid' })}
                  className={inputCls}
                >
                  <option value="flex">Flexbox</option>
                  <option value="grid">CSS Grid</option>
                </select>
              </div>
              <div>
                <label className="mb-1 block text-[11px] font-medium">Content Width</label>
                <select
                  value={layoutCfg.contentWidth || 'boxed'}
                  onChange={(e) => updateLayout({ contentWidth: e.target.value as 'boxed' | 'full' })}
                  className={inputCls}
                >
                  <option value="boxed">Boxed</option>
                  <option value="full">Full Width</option>
                </select>
              </div>
            </div>

            {layoutCfg.display === 'grid' ? (
              <div>
                <label className="mb-1 block text-[11px] font-medium">Grid Columns ({viewport})</label>
                <input
                  type="number"
                  min={1}
                  max={12}
                  value={resolveResponsive(layoutCfg.gridColumns, viewport, 2) ?? 2}
                  onChange={(e) =>
                    updateLayout({
                      gridColumns: {
                        ...(layoutCfg.gridColumns ?? {}),
                        [viewport]: Number(e.target.value) || 1,
                      },
                    })
                  }
                  className={inputCls}
                />
              </div>
            ) : (
              <>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="mb-1 block text-[11px] font-medium">Direction ({viewport})</label>
                    <select
                      value={resolveResponsive(layoutCfg.flexDirection, viewport, 'column')}
                      onChange={(e) =>
                        updateLayout({
                          flexDirection: {
                            ...(layoutCfg.flexDirection ?? {}),
                            [viewport]: e.target.value as 'row' | 'column' | 'row-reverse' | 'column-reverse',
                          },
                        })
                      }
                      className={inputCls}
                    >
                      <option value="column">Column ↓</option>
                      <option value="row">Row →</option>
                      <option value="column-reverse">Column Reverse ↑</option>
                      <option value="row-reverse">Row Reverse ←</option>
                    </select>
                  </div>
                  <div>
                    <label className="mb-1 block text-[11px] font-medium">Wrap</label>
                    <select
                      value={layoutCfg.flexWrap || 'nowrap'}
                      onChange={(e) => updateLayout({ flexWrap: e.target.value as 'nowrap' | 'wrap' })}
                      className={inputCls}
                    >
                      <option value="nowrap">No Wrap</option>
                      <option value="wrap">Wrap</option>
                    </select>
                  </div>
                </div>
                <div className="grid grid-cols-2 gap-2">
                  <div>
                    <label className="mb-1 block text-[11px] font-medium">Justify Content</label>
                    <select
                      value={layoutCfg.justifyContent || 'flex-start'}
                      onChange={(e) =>
                        updateLayout({
                          justifyContent: e.target.value as ContainerLayoutStyle['justifyContent'],
                        })
                      }
                      className={inputCls}
                    >
                      <option value="flex-start">Start</option>
                      <option value="center">Center</option>
                      <option value="flex-end">End</option>
                      <option value="space-between">Space Between</option>
                      <option value="space-around">Space Around</option>
                    </select>
                  </div>
                  <div>
                    <label className="mb-1 block text-[11px] font-medium">Align Items</label>
                    <select
                      value={layoutCfg.alignItems || 'stretch'}
                      onChange={(e) =>
                        updateLayout({
                          alignItems: e.target.value as ContainerLayoutStyle['alignItems'],
                        })
                      }
                      className={inputCls}
                    >
                      <option value="stretch">Stretch</option>
                      <option value="flex-start">Start</option>
                      <option value="center">Center</option>
                      <option value="flex-end">End</option>
                    </select>
                  </div>
                </div>
              </>
            )}

            <div className="grid grid-cols-2 gap-2">
              <div>
                <label className="mb-1 block text-[11px] font-medium">Gap ({viewport}, px)</label>
                <input
                  type="number"
                  min={0}
                  value={resolveResponsive(layoutCfg.gap, viewport, 16) ?? 16}
                  onChange={(e) =>
                    updateLayout({
                      gap: { ...(layoutCfg.gap ?? {}), [viewport]: Number(e.target.value) || 0 },
                    })
                  }
                  className={inputCls}
                />
              </div>
              <div>
                <label className="mb-1 block text-[11px] font-medium">Min Height (px)</label>
                <input
                  type="number"
                  min={0}
                  value={layoutCfg.minHeight ?? 80}
                  onChange={(e) => updateLayout({ minHeight: Number(e.target.value) || 0 })}
                  className={inputCls}
                />
              </div>
            </div>
          </div>
        )}

        {tab === 'content' && !isContainer && (
          <div className="space-y-3">
            {(wDef?.fields ?? []).map((field) => {
              const value = selected.widgetProps[field.name];
              return (
                <div key={field.name} className="space-y-1">
                  <label className="block text-[11px] font-medium">{field.label}</label>
                  {field.type === 'textarea' || field.type === 'code' ? (
                    <textarea
                      rows={field.type === 'code' ? 5 : 3}
                      value={typeof value === 'string' ? value : ''}
                      onChange={(e) => updateField(field.name, e.target.value)}
                      className={`${inputCls} ${field.type === 'code' ? 'font-mono' : ''}`}
                    />
                  ) : field.type === 'number' ? (
                    <input
                      type="number"
                      value={typeof value === 'number' ? value : Number(value || 0)}
                      onChange={(e) => updateField(field.name, Number(e.target.value))}
                      className={inputCls}
                    />
                  ) : field.type === 'select' ? (
                    <select
                      value={typeof value === 'string' ? value : ''}
                      onChange={(e) => updateField(field.name, e.target.value)}
                      className={inputCls}
                    >
                      {(field.options ?? []).map((opt) => (
                        <option key={opt} value={opt}>
                          {opt}
                        </option>
                      ))}
                    </select>
                  ) : field.type === 'toggle' ? (
                    <label className="flex items-center gap-2">
                      <input
                        type="checkbox"
                        checked={Boolean(value)}
                        onChange={(e) => updateField(field.name, e.target.checked)}
                      />
                      <span>Enabled</span>
                    </label>
                  ) : field.type === 'color' ? (
                    <div className="flex items-center gap-2">
                      <input
                        type="color"
                        value={typeof value === 'string' && /^#[0-9a-fA-F]{6}$/.test(value) ? value : '#0f172a'}
                        onChange={(e) => updateField(field.name, e.target.value)}
                        className="h-8 w-9 rounded border border-slate-300"
                      />
                      <input
                        type="text"
                        value={typeof value === 'string' ? value : ''}
                        onChange={(e) => updateField(field.name, e.target.value)}
                        className={inputCls}
                      />
                    </div>
                  ) : field.type === 'image' ? (
                    <div className="space-y-2">
                      {typeof value === 'string' && value.trim() && (
                        <div className="relative overflow-hidden rounded-lg border border-slate-200">
                          <img src={value} alt={field.label} className="h-24 w-full object-cover" />
                          <button
                            type="button"
                            onClick={() => updateField(field.name, '')}
                            className="absolute top-1 right-1 rounded bg-slate-900/80 px-1.5 py-0.5 text-[10px] text-white"
                          >
                            Remove
                          </button>
                        </div>
                      )}
                      <div className="grid grid-cols-2 gap-1.5">
                        {onUploadImage && (
                          <label className="flex cursor-pointer items-center justify-center rounded-lg bg-slate-900 px-2 py-1.5 text-[11px] font-medium text-white hover:bg-slate-800">
                            <span>{uploadingKey === field.name ? 'Uploading...' : 'Upload'}</span>
                            <input
                              type="file"
                              accept="image/*"
                              disabled={uploadingKey === field.name}
                              onChange={(e) => void handleFileUpload({ kind: 'field', key: field.name }, e)}
                              className="hidden"
                            />
                          </label>
                        )}
                        {renderMediaPicker && (
                          <button
                            type="button"
                            onClick={() => setMediaTarget({ kind: 'field', key: field.name })}
                            className="rounded-lg border border-slate-200 bg-white px-2 py-1.5 text-[11px] font-medium text-slate-700 hover:bg-slate-100"
                          >
                            Library
                          </button>
                        )}
                      </div>
                      {uploadErr && <div className="text-[11px] text-rose-500">{uploadErr}</div>}
                      <input
                        type="text"
                        placeholder="Or paste image URL..."
                        value={typeof value === 'string' ? value : ''}
                        onChange={(e) => updateField(field.name, e.target.value)}
                        className={inputCls}
                      />
                    </div>
                  ) : (
                    <input
                      type="text"
                      value={typeof value === 'string' ? value : ''}
                      onChange={(e) => updateField(field.name, e.target.value)}
                      className={inputCls}
                    />
                  )}
                </div>
              );
            })}
          </div>
        )}

        {tab === 'style' && (
          <div className="space-y-4">
            {/* Background */}
            <div className="space-y-2">
              <div className="text-[11px] font-bold uppercase opacity-60">Background</div>
              <select
                value={bg.type || 'none'}
                onChange={(e) => updateStyle({ background: { ...bg, type: e.target.value as BackgroundStyle['type'] } })}
                className={inputCls}
              >
                <option value="none">None</option>
                <option value="classic">Classic (Color / Image)</option>
                <option value="gradient">Gradient</option>
              </select>

              {bg.type === 'classic' && (
                <div className="space-y-2">
                  <div className="flex items-center gap-2">
                    <input
                      type="color"
                      value={bg.color && /^#[0-9a-fA-F]{6}$/.test(bg.color) ? bg.color : '#ffffff'}
                      onChange={(e) => updateStyle({ background: { ...bg, color: e.target.value } })}
                      className="h-7 w-8 rounded border border-slate-300"
                    />
                    <input
                      type="text"
                      placeholder="Background color"
                      value={bg.color || ''}
                      onChange={(e) => updateStyle({ background: { ...bg, color: e.target.value } })}
                      className={inputCls}
                    />
                  </div>
                  <div className="flex gap-1.5">
                    <input
                      type="text"
                      placeholder="Background image URL"
                      value={bg.image || ''}
                      onChange={(e) => updateStyle({ background: { ...bg, image: e.target.value } })}
                      className={inputCls}
                    />
                    {renderMediaPicker && (
                      <button
                        type="button"
                        onClick={() => setMediaTarget({ kind: 'bg', key: 'bg' })}
                        className="shrink-0 rounded-lg border border-slate-200 bg-white px-2 text-[11px] text-slate-700"
                      >
                        Pick
                      </button>
                    )}
                  </div>
                </div>
              )}

              {bg.type === 'gradient' && (
                <div className="grid grid-cols-3 gap-1.5">
                  <input
                    type="color"
                    value={bg.gradientColorA || '#0f172a'}
                    onChange={(e) => updateStyle({ background: { ...bg, gradientColorA: e.target.value } })}
                    className="h-8 w-full rounded border border-slate-300"
                  />
                  <input
                    type="color"
                    value={bg.gradientColorB || '#334155'}
                    onChange={(e) => updateStyle({ background: { ...bg, gradientColorB: e.target.value } })}
                    className="h-8 w-full rounded border border-slate-300"
                  />
                  <input
                    type="number"
                    placeholder="Deg"
                    value={bg.gradientAngle ?? 135}
                    onChange={(e) => updateStyle({ background: { ...bg, gradientAngle: Number(e.target.value) } })}
                    className={inputCls}
                  />
                </div>
              )}

              {bg.type !== 'none' && bg.type && (
                <div className="flex items-center gap-2">
                  <input
                    type="color"
                    value={bg.overlayColor || '#000000'}
                    onChange={(e) => updateStyle({ background: { ...bg, overlayColor: e.target.value } })}
                    className="h-7 w-8 rounded border border-slate-300"
                  />
                  <input
                    type="number"
                    step={0.05}
                    min={0}
                    max={1}
                    placeholder="Overlay opacity (0-1)"
                    value={bg.overlayOpacity ?? 0.35}
                    onChange={(e) => updateStyle({ background: { ...bg, overlayOpacity: Number(e.target.value) } })}
                    className={inputCls}
                  />
                </div>
              )}
            </div>

            {/* Border & Shadow */}
            <div className="space-y-2 border-t border-slate-200/70 pt-3">
              <div className="text-[11px] font-bold uppercase opacity-60">Border & Shadow</div>
              <div className="grid grid-cols-3 gap-1.5">
                <select
                  value={border.type || 'none'}
                  onChange={(e) => updateStyle({ border: { ...border, type: e.target.value as BorderStyle['type'] } })}
                  className={inputCls}
                >
                  <option value="none">None</option>
                  <option value="solid">Solid</option>
                  <option value="dashed">Dashed</option>
                  <option value="dotted">Dotted</option>
                </select>
                <input
                  type="number"
                  min={0}
                  placeholder="Width"
                  value={border.width ?? 0}
                  onChange={(e) => updateStyle({ border: { ...border, width: Number(e.target.value) } })}
                  className={inputCls}
                />
                <input
                  type="number"
                  min={0}
                  placeholder="Radius"
                  value={border.radius ?? 0}
                  onChange={(e) => updateStyle({ border: { ...border, radius: Number(e.target.value) } })}
                  className={inputCls}
                />
              </div>
              <select
                value={border.shadow || 'none'}
                onChange={(e) => updateStyle({ border: { ...border, shadow: e.target.value as BorderStyle['shadow'] } })}
                className={inputCls}
              >
                <option value="none">Shadow: None</option>
                <option value="sm">Shadow: Small</option>
                <option value="md">Shadow: Medium</option>
                <option value="lg">Shadow: Large</option>
                <option value="xl">Shadow: XL</option>
              </select>
            </div>

            {/* Shape Dividers (Containers) */}
            {isContainer && (
              <div className="space-y-2 border-t border-slate-200/70 pt-3">
                <div className={`text-xs font-bold uppercase ${darkMode ? 'text-slate-400' : 'text-slate-600'}`}>Shape Dividers</div>
                <div className="grid grid-cols-2 gap-1.5">
                  <select
                    aria-label="Top shape divider"
                    value={divider.top || 'none'}
                    onChange={(e) => updateStyle({ shapeDivider: { ...divider, top: e.target.value as ShapeDividerStyle['top'] } })}
                    className={inputCls}
                  >
                    <option value="none">Top: None</option>
                    <option value="waves">Top: Waves</option>
                    <option value="slant">Top: Slant</option>
                    <option value="curve">Top: Curve</option>
                    <option value="triangle">Top: Triangle</option>
                  </select>
                  <select
                    aria-label="Bottom shape divider"
                    value={divider.bottom || 'none'}
                    onChange={(e) => updateStyle({ shapeDivider: { ...divider, bottom: e.target.value as ShapeDividerStyle['bottom'] } })}
                    className={inputCls}
                  >
                    <option value="none">Bottom: None</option>
                    <option value="waves">Bottom: Waves</option>
                    <option value="slant">Bottom: Slant</option>
                    <option value="curve">Bottom: Curve</option>
                    <option value="triangle">Bottom: Triangle</option>
                  </select>
                </div>
              </div>
            )}

            {/* CSS Filters & Blend Mode */}
            <div className="space-y-2 border-t border-slate-200/70 pt-3">
              <div className={`text-xs font-bold uppercase ${darkMode ? 'text-slate-400' : 'text-slate-600'}`}>CSS Filters & Blend Mode</div>
              <div className="grid grid-cols-2 gap-1.5">
                <input
                  type="number"
                  min={0}
                  aria-label="Blur (px)"
                  placeholder="Blur (px)"
                  value={filters.blur ?? 0}
                  onChange={(e) => updateStyle({ filters: { ...filters, blur: Number(e.target.value) } })}
                  className={inputCls}
                />
                <select
                  aria-label="Blend mode"
                  value={filters.blendMode || 'normal'}
                  onChange={(e) => updateStyle({ filters: { ...filters, blendMode: e.target.value as FilterStyle['blendMode'] } })}
                  className={inputCls}
                >
                  <option value="normal">Blend: Normal</option>
                  <option value="multiply">Multiply</option>
                  <option value="screen">Screen</option>
                  <option value="overlay">Overlay</option>
                  <option value="darken">Darken</option>
                  <option value="lighten">Lighten</option>
                </select>
              </div>
            </div>

            {/* Entrance Animation & Hover */}
            <div className="space-y-2 border-t border-slate-200/70 pt-3">
              <div className={`text-xs font-bold uppercase ${darkMode ? 'text-slate-400' : 'text-slate-600'}`}>Motion & Hover</div>
              <select
                aria-label="Entrance animation"
                value={motion.entranceAnimation || 'none'}
                onChange={(e) => updateStyle({ motion: { ...motion, entranceAnimation: e.target.value as MotionHoverStyle['entranceAnimation'] } })}
                className={inputCls}
              >
                <option value="none">Entrance: None</option>
                <option value="fadeIn">Fade In</option>
                <option value="fadeInUp">Fade In Up</option>
                <option value="fadeInDown">Fade In Down</option>
                <option value="zoomIn">Zoom In</option>
                <option value="slideInLeft">Slide In Left</option>
              </select>
            </div>
          </div>
        )}

        {tab === 'advanced' && (
          <div className="space-y-4">
            {/* Responsive Padding & Margin */}
            <div>
              <div className="mb-1.5 text-xs font-medium">Padding ({viewport}, px)</div>
              <div className="grid grid-cols-4 gap-1">
                {(['top', 'right', 'bottom', 'left'] as const).map((side) => (
                  <input
                    key={side}
                    type="number"
                    aria-label={`${side} padding`}
                    placeholder={side[0].toUpperCase()}
                    value={activePadding[side] ?? ''}
                    onChange={(e) => updateSpacingSide('padding', side, e.target.value)}
                    className={`${inputCls} text-center`}
                  />
                ))}
              </div>
            </div>
            <div>
              <div className="mb-1.5 text-xs font-medium">Margin ({viewport}, px)</div>
              <div className="grid grid-cols-4 gap-1">
                {(['top', 'right', 'bottom', 'left'] as const).map((side) => (
                  <input
                    key={side}
                    type="number"
                    aria-label={`${side} margin`}
                    placeholder={side[0].toUpperCase()}
                    value={activeMargin[side] ?? ''}
                    onChange={(e) => updateSpacingSide('margin', side, e.target.value)}
                    className={`${inputCls} text-center`}
                  />
                ))}
              </div>
            </div>

            {/* Positioning & Z-Index */}
            <div className="grid grid-cols-2 gap-2 border-t border-slate-200/70 pt-3">
              <div>
                <label htmlFor="adv-position" className="mb-1 block text-xs font-medium">Position</label>
                <select
                  id="adv-position"
                  value={advCfg.positioning?.position || 'default'}
                  onChange={(e) =>
                    updateAdvanced({
                      positioning: {
                        ...(advCfg.positioning ?? {}),
                        position: e.target.value as 'default' | 'relative' | 'absolute' | 'fixed',
                      },
                    })
                  }
                  className={inputCls}
                >
                  <option value="default">Default</option>
                  <option value="relative">Relative</option>
                  <option value="absolute">Absolute</option>
                  <option value="fixed">Fixed</option>
                </select>
              </div>
              <div>
                <label htmlFor="adv-zindex" className="mb-1 block text-xs font-medium">Z-Index</label>
                <input
                  id="adv-zindex"
                  type="number"
                  value={advCfg.positioning?.zIndex ?? ''}
                  onChange={(e) =>
                    updateAdvanced({
                      positioning: {
                        ...(advCfg.positioning ?? {}),
                        zIndex: e.target.value === '' ? undefined : Number(e.target.value),
                      },
                    })
                  }
                  className={inputCls}
                />
              </div>
            </div>

            <div className="space-y-2 border-t border-slate-200/70 pt-3">
              <div>
                <label htmlFor="adv-anchor-id" className="mb-1 block text-xs font-medium">CSS ID</label>
                <input
                  id="adv-anchor-id"
                  type="text"
                  placeholder="e.g. hero-section"
                  value={advCfg.anchorId ?? ''}
                  onChange={(e) => updateAdvanced({ anchorId: e.target.value })}
                  className={inputCls}
                />
              </div>
              <div>
                <label htmlFor="adv-custom-class" className="mb-1 block text-xs font-medium">CSS Classes</label>
                <input
                  id="adv-custom-class"
                  type="text"
                  placeholder="e.g. my-class"
                  value={advCfg.customClass ?? ''}
                  onChange={(e) => updateAdvanced({ customClass: e.target.value })}
                  className={inputCls}
                />
              </div>
            </div>

            <div className="space-y-1.5 border-t border-slate-200/70 pt-3">
              <div className="text-[11px] font-medium">Responsive Visibility</div>
              {(
                [
                  ['hideDesktop', 'Hide on Desktop'],
                  ['hideTablet', 'Hide on Tablet'],
                  ['hideMobile', 'Hide on Mobile'],
                ] as const
              ).map(([key, label]) => (
                <label key={key} className="flex items-center gap-2">
                  <input
                    type="checkbox"
                    checked={Boolean(advCfg[key])}
                    onChange={(e) => updateAdvanced({ [key]: e.target.checked })}
                  />
                  <span>{label}</span>
                </label>
              ))}
            </div>
          </div>
        )}
      </div>

      {renderMediaPicker?.({
        open: mediaTarget !== null,
        onClose: () => setMediaTarget(null),
        onSelect: (url) => {
          if (mediaTarget?.kind === 'field') {
            updateField(mediaTarget.key, url);
          } else if (mediaTarget?.kind === 'bg') {
            updateStyle({ background: { ...bg, type: 'classic', image: url } });
          }
          setMediaTarget(null);
        },
      })}
    </aside>
  );
}

function BuilderWorkspace({
  hostProps,
  widgets,
  widgetsByName,
  viewport,
  setViewport,
  darkMode,
  setDarkMode,
  tokens,
  setTokens,
  initialBlocks,
  latestLayoutRef,
  onOpenTokens,
}: {
  hostProps: VisualBuilderHostProps;
  widgets: WidgetDefinition[];
  widgetsByName: Map<string, WidgetDefinition>;
  viewport: ViewportMode;
  setViewport: (v: ViewportMode) => void;
  darkMode: boolean;
  setDarkMode: (fn: (prev: boolean) => boolean) => void;
  tokens: Record<string, string>;
  setTokens: (next: Record<string, string>) => void;
  initialBlocks: BuilderBlockItem[];
  latestLayoutRef: React.MutableRefObject<CanonicalLayoutLike>;
  onOpenTokens: () => void;
}) {
  const [finderOpen, setFinderOpen] = useState(false);
  const [templatesOpen, setTemplatesOpen] = useState(false);
  const { actions, query, canUndo, canRedo } = useEditor((_, q) => ({
    canUndo: q.history.canUndo(),
    canRedo: q.history.canRedo(),
  }));

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const mod = e.metaKey || e.ctrlKey;
      if (!mod) return;
      if (e.key.toLowerCase() === 'e') {
        e.preventDefault();
        setFinderOpen((v) => !v);
      } else if (e.key.toLowerCase() === 'z' && !e.shiftKey) {
        if (query.history.canUndo()) {
          e.preventDefault();
          actions.history.undo();
        }
      } else if ((e.key.toLowerCase() === 'z' && e.shiftKey) || e.key.toLowerCase() === 'y') {
        if (query.history.canRedo()) {
          e.preventDefault();
          actions.history.redo();
        }
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [actions, query]);

  const insertBlocks = useCallback(
    (blocks: BuilderBlockItem[]) => {
      blocks.forEach((b, i) => {
        const el = buildElementFromBlock(b, `tpl-${Date.now()}-${i}`);
        const tree = query.parseReactElement(el).toNodeTree();
        actions.addNodeTree(tree, 'ROOT');
      });
    },
    [actions, query],
  );

  const finderActions: FinderAction[] = useMemo(
    () => [
      { id: 'save', label: 'Save Draft', category: 'Actions', run: () => void hostProps.onSave(latestLayoutRef.current) },
      { id: 'templates', label: 'Open Templates & Kits Library', category: 'Workflow', run: () => setTemplatesOpen(true) },
      { id: 'dark', label: darkMode ? 'Switch to Light Mode' : 'Switch to Dark Mode', category: 'UI', run: () => setDarkMode((v) => !v) },
      { id: 'vp-desktop', label: 'Preview Desktop (1280px)', category: 'Responsive', run: () => setViewport('desktop') },
      { id: 'vp-tablet', label: 'Preview Tablet (768px)', category: 'Responsive', run: () => setViewport('tablet') },
      { id: 'vp-mobile', label: 'Preview Mobile (375px)', category: 'Responsive', run: () => setViewport('mobile') },
      { id: 'tokens', label: 'Open Theme Design Tokens', category: 'Design', run: onOpenTokens },
    ],
    [darkMode, hostProps, latestLayoutRef, onOpenTokens, setDarkMode, setViewport],
  );

  const canvasWidth = viewport === 'mobile' ? '375px' : viewport === 'tablet' ? '768px' : '100%';

  return (
    <>
      <div
        className={`flex flex-wrap items-center justify-between gap-2 border-b px-4 py-2 ${
          darkMode
            ? 'border-slate-800 bg-slate-950 text-slate-100'
            : 'border-slate-200 bg-white text-slate-900'
        }`}
      >
        <div className="flex items-center gap-3">
          {hostProps.onClose && (
            <button
              type="button"
              onClick={hostProps.onClose}
              className={`rounded-lg border px-2.5 py-1.5 text-xs font-medium ${
                darkMode
                  ? 'border-slate-700 bg-slate-900 text-slate-200 hover:bg-slate-800'
                  : 'border-slate-200 bg-white text-slate-700 hover:bg-slate-100'
              }`}
            >
              {hostProps.fullScreen ? '← Exit Builder' : '← Back'}
            </button>
          )}
          <div>
            <div className="flex items-center gap-2 text-sm font-semibold">
              <span>{hostProps.title}</span>
              {hostProps.status && (
                <span className="rounded-full bg-slate-100 px-2 py-0.5 text-[10px] font-medium text-slate-700 capitalize">
                  {hostProps.status}
                </span>
              )}
            </div>
            <div className="text-[11px] opacity-60">
              Visual Builder Plugin • Theme: {hostProps.theme.name}
            </div>
          </div>
        </div>

        <div
          className={`flex items-center gap-1 rounded-lg border p-1 ${
            darkMode ? 'border-slate-800 bg-slate-900' : 'border-slate-200 bg-slate-50'
          }`}
        >
          {(['desktop', 'tablet', 'mobile'] as ViewportMode[]).map((mode) => (
            <button
              key={mode}
              type="button"
              onClick={() => setViewport(mode)}
              className={`rounded-md px-2.5 py-1 text-xs font-medium capitalize transition ${
                viewport === mode
                  ? darkMode
                    ? 'bg-white text-slate-900'
                    : 'bg-slate-900 text-white'
                  : 'opacity-70 hover:opacity-100'
              }`}
            >
              {mode}
            </button>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <div className={`flex items-center rounded-lg border p-0.5 ${darkMode ? 'border-slate-800' : 'border-slate-200'}`}>
            <button type="button" disabled={!canUndo} onClick={() => actions.history.undo()} title="Undo (Ctrl+Z)" aria-label="Undo" className="rounded px-2 py-1 text-xs disabled:opacity-30"><span aria-hidden="true">↶</span></button>
            <button type="button" disabled={!canRedo} onClick={() => actions.history.redo()} title="Redo (Ctrl+Shift+Z)" aria-label="Redo" className="rounded px-2 py-1 text-xs disabled:opacity-30"><span aria-hidden="true">↷</span></button>
          </div>
          <button
            type="button"
            onClick={() => setFinderOpen(true)}
            title="Finder (Ctrl/Cmd + E)"
            className={`rounded-lg border px-2.5 py-1.5 text-xs font-medium ${
              darkMode ? 'border-slate-700 hover:bg-slate-800' : 'border-slate-200 hover:bg-slate-100'
            }`}
          >
            Finder ⌘E
          </button>
          <button
            type="button"
            onClick={() => setTemplatesOpen(true)}
            className={`rounded-lg border px-2.5 py-1.5 text-xs font-medium ${
              darkMode ? 'border-slate-700 hover:bg-slate-800' : 'border-slate-200 hover:bg-slate-100'
            }`}
          >
            Templates
          </button>
          <button
            type="button"
            onClick={() => setDarkMode((v) => !v)}
            title="Toggle Dark Mode"
            className={`rounded-lg border px-2.5 py-1.5 text-xs font-medium ${
              darkMode ? 'border-slate-700 hover:bg-slate-800' : 'border-slate-200 hover:bg-slate-100'
            }`}
          >
            {darkMode ? '☀ Light' : '☾ Dark'}
          </button>
          {hostProps.renderTokensDrawer && (
            <button
              type="button"
              onClick={onOpenTokens}
              className={`rounded-lg border px-2.5 py-1.5 text-xs font-medium ${
                darkMode ? 'border-slate-700 hover:bg-slate-800' : 'border-slate-200 hover:bg-slate-100'
              }`}
            >
              Tokens
            </button>
          )}
          {hostProps.onPreview && (
            <button
              type="button"
              disabled={hostProps.previewing}
              onClick={hostProps.onPreview}
              className={`rounded-lg border px-2.5 py-1.5 text-xs font-medium disabled:opacity-50 ${
                darkMode ? 'border-slate-700 hover:bg-slate-800' : 'border-slate-200 hover:bg-slate-100'
              }`}
            >
              {hostProps.previewing ? 'Loading...' : 'Preview'}
            </button>
          )}
          <button
            type="button"
            disabled={hostProps.saving}
            onClick={() => void hostProps.onSave(latestLayoutRef.current)}
            className={`rounded-lg border px-3 py-1.5 text-xs font-medium disabled:opacity-50 ${
              darkMode
                ? 'border-slate-600 bg-slate-800 text-white hover:bg-slate-700'
                : 'border-slate-300 bg-white text-slate-800 hover:bg-slate-100'
            }`}
          >
            {hostProps.saving ? 'Saving...' : 'Save'}
          </button>
          {hostProps.canPublish && hostProps.status !== 'published' && hostProps.onPublish && (
            <button
              type="button"
              disabled={hostProps.saving}
              onClick={() => void hostProps.onPublish?.(latestLayoutRef.current)}
              className="rounded-lg bg-slate-900 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-slate-800 disabled:opacity-50"
            >
              Publish
            </button>
          )}
        </div>
      </div>

      <div className="flex min-h-0 flex-1 overflow-hidden">
        <LeftPanel
          widgets={widgets}
          widgetsByName={widgetsByName}
          darkMode={darkMode}
          tokens={tokens}
          onTokensChange={setTokens}
          onOpenTokens={hostProps.renderTokensDrawer ? onOpenTokens : undefined}
        />

        <main
          className={`flex min-w-0 flex-1 justify-center overflow-auto p-6 ${
            darkMode ? 'bg-slate-950' : 'bg-slate-200/75'
          }`}
        >
          <div
            style={{ width: canvasWidth, maxWidth: '1280px' }}
            className="min-h-full rounded-xl bg-white shadow-lg ring-1 ring-slate-300/70 transition-[width] duration-200 ease-out motion-reduce:transition-none"
          >
            <Frame>
              <Element is={BuilderRoot} canvas>
                {initialBlocks.map((b, idx) => buildElementFromBlock(b, `init-${idx}`))}
              </Element>
            </Frame>
          </div>
        </main>

        <RightInspector
          widgetsByName={widgetsByName}
          viewport={viewport}
          darkMode={darkMode}
          onUploadImage={hostProps.onUploadImage}
          renderMediaPicker={hostProps.renderMediaPicker}
        />
      </div>

      <FinderModal
        open={finderOpen}
        darkMode={darkMode}
        widgets={widgets}
        templates={FREE_TEMPLATES}
        actions={finderActions}
        onAddWidget={(w) => insertBlocks([{ type: w.name, props: w.defaultProps }])}
        onInsertTemplate={(t) => insertBlocks(t.blocks)}
        onClose={() => setFinderOpen(false)}
      />

      <TemplatesModal
        open={templatesOpen}
        darkMode={darkMode}
        templates={FREE_TEMPLATES}
        onInsert={insertBlocks}
        onExportJson={() => JSON.stringify(latestLayoutRef.current, null, 2)}
        onImportJson={(raw) => {
          const parsed = JSON.parse(raw) as CanonicalLayoutLike | BuilderBlockItem[];
          const blocks = Array.isArray(parsed) ? parsed : Array.isArray(parsed.content) ? parsed.content : [];
          if (blocks.length === 0) throw new Error('No blocks found in JSON');
          insertBlocks(blocks);
        }}
        onClose={() => setTemplatesOpen(false)}
      />
    </>
  );
}

export function ElementorBuilder(props: VisualBuilderHostProps) {
  const [tokens, setTokens] = useState<Record<string, string>>(() => ({ ...props.theme.tokens }));
  const [tokensOpen, setTokensOpen] = useState(false);
  const [viewport, setViewport] = useState<ViewportMode>('desktop');
  const [darkMode, setDarkMode] = useState(false);
  const [clipboard, setClipboard] = useState<ClipboardItem | null>(null);

  const latestLayoutRef = useRef<CanonicalLayoutLike>(props.initialLayout);

  const widgets = useMemo(() => mergeThemeWidgets(props.theme.blocks), [props.theme.blocks]);
  const widgetsByName = useMemo(() => new Map(widgets.map((w) => [w.name, w])), [widgets]);

  const initialBlocks = useMemo(() => {
    const raw = Array.isArray(props.initialLayout?.content) ? props.initialLayout.content : [];
    return raw.filter((item): item is BuilderBlockItem =>
      Boolean(item && typeof item === 'object' && typeof item.type === 'string'),
    );
  }, [props.initialLayout]);

  const handleNodesChange = useCallback(
    (query: { getSerializedNodes: () => SerializedNodes }) => {
      const canonical = serializedToCanonical(query.getSerializedNodes(), props.initialLayout);
      latestLayoutRef.current = canonical;
      props.onChange?.(canonical);
    },
    [props],
  );

  const containerClass = props.fullScreen
    ? 'fixed inset-0 z-40 m-0! flex flex-col overflow-hidden bg-slate-100'
    : 'flex h-[calc(100vh-5rem)] flex-col overflow-hidden rounded-2xl border border-slate-200 bg-slate-100 shadow-xs';

  return (
    <BuilderContext.Provider value={{ widgetsByName, viewport, darkMode, clipboard, setClipboard, cssVars: tokens }}>
      <div className={containerClass}>
        <Editor
          resolver={{ BuilderRoot, BuilderContainer, BuilderWidget }}
          onNodesChange={handleNodesChange}
        >
          <BuilderWorkspace
            hostProps={props}
            widgets={widgets}
            widgetsByName={widgetsByName}
            viewport={viewport}
            setViewport={setViewport}
            darkMode={darkMode}
            setDarkMode={setDarkMode}
            tokens={tokens}
            setTokens={setTokens}
            initialBlocks={initialBlocks}
            latestLayoutRef={latestLayoutRef}
            onOpenTokens={() => setTokensOpen(true)}
          />
        </Editor>

        {props.renderTokensDrawer?.({
          open: tokensOpen,
          tokens,
          onTokensChange: setTokens,
          onSaved: (saved) => props.onTokensUpdated?.(saved),
          onClose: () => setTokensOpen(false),
        })}
      </div>
    </BuilderContext.Provider>
  );
}
