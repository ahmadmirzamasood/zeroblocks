import type { BuilderTemplate, ThemeBlockManifestLike, WidgetDefinition, WidgetFieldDef } from '../types';

export const FREE_WIDGETS: WidgetDefinition[] = [
  // Layout
  {
    name: 'container',
    label: 'Container',
    category: 'layout',
    icon: 'CT',
    isContainer: true,
    description: 'Flexbox or CSS Grid container that holds nested widgets and containers',
    fields: [
      { name: 'label', label: 'Container Label', type: 'text', default: 'Container' },
    ],
    defaultProps: {
      label: 'Container',
      _layout: {
        display: 'flex',
        flexDirection: { desktop: 'column' },
        gap: { desktop: 16 },
        contentWidth: 'boxed',
        maxWidth: 1140,
        minHeight: 80,
      },
      _style: {
        padding: { desktop: { top: 24, right: 24, bottom: 24, left: 24, unit: 'px' } },
      },
    },
  },

  // Basic Widgets
  {
    name: 'heading',
    label: 'Heading',
    category: 'basic',
    icon: 'H',
    description: 'Customizable heading (H1–H6)',
    fields: [
      { name: 'text', label: 'Title', type: 'text', default: 'Add Your Heading Text Here' },
      { name: 'tag', label: 'HTML Tag', type: 'select', default: 'h2', options: ['h1', 'h2', 'h3', 'h4', 'h5', 'h6'] },
      { name: 'align', label: 'Alignment', type: 'select', default: 'left', options: ['left', 'center', 'right'] },
    ],
    defaultProps: { text: 'Add Your Heading Text Here', tag: 'h2', align: 'left' },
  },
  {
    name: 'text_editor',
    label: 'Text Editor',
    category: 'basic',
    icon: 'TX',
    description: 'Rich body copy block',
    fields: [
      { name: 'text', label: 'Content', type: 'textarea', default: 'Lorem ipsum dolor sit amet, consectetur adipiscing elit. Ut elit tellus, luctus nec ullamcorper mattis.' },
      { name: 'columns', label: 'Columns', type: 'select', default: '1', options: ['1', '2', '3'] },
    ],
    defaultProps: { text: 'Lorem ipsum dolor sit amet, consectetur adipiscing elit. Ut elit tellus, luctus nec ullamcorper mattis.', columns: '1' },
  },
  {
    name: 'image',
    label: 'Image',
    category: 'basic',
    icon: 'IM',
    description: 'Responsive image with upload, media library, alt text, and caption',
    fields: [
      { name: 'src', label: 'Image', type: 'image', default: '' },
      { name: 'alt', label: 'Alt Text', type: 'text', default: '' },
      { name: 'caption', label: 'Caption', type: 'text', default: '' },
    ],
    defaultProps: { src: '', alt: '', caption: '' },
  },
  {
    name: 'video',
    label: 'Video',
    category: 'basic',
    icon: 'VD',
    description: 'Self-hosted video player, or a link card for YouTube and Vimeo',
    fields: [
      { name: 'url', label: 'Video URL', type: 'url', default: 'https://www.youtube.com/watch?v=dQw4w9WgXcQ' },
      { name: 'aspectRatio', label: 'Aspect Ratio', type: 'select', default: '16/9', options: ['16/9', '4/3', '1/1', '21/9'] },
      { name: 'autoplay', label: 'Autoplay', type: 'toggle', default: false },
    ],
    defaultProps: { url: 'https://www.youtube.com/watch?v=dQw4w9WgXcQ', aspectRatio: '16/9', autoplay: false },
  },
  {
    name: 'button',
    label: 'Button',
    category: 'basic',
    icon: 'BT',
    description: 'Styled call-to-action button',
    fields: [
      { name: 'label', label: 'Text', type: 'text', default: 'Click Here' },
      { name: 'url', label: 'Link URL', type: 'url', default: '#' },
      { name: 'variant', label: 'Style', type: 'select', default: 'primary', options: ['primary', 'secondary', 'outline'] },
      { name: 'size', label: 'Size', type: 'select', default: 'md', options: ['sm', 'md', 'lg'] },
      { name: 'align', label: 'Alignment', type: 'select', default: 'left', options: ['left', 'center', 'right'] },
    ],
    defaultProps: { label: 'Click Here', url: '#', variant: 'primary', size: 'md', align: 'left' },
  },
  {
    name: 'divider',
    label: 'Divider',
    category: 'basic',
    icon: '—',
    description: 'Horizontal separator line with optional label',
    fields: [
      { name: 'style', label: 'Line Style', type: 'select', default: 'solid', options: ['solid', 'dashed', 'dotted', 'double'] },
      { name: 'color', label: 'Color', type: 'color', default: '#e2e8f0' },
      { name: 'weight', label: 'Weight (px)', type: 'number', default: 1 },
      { name: 'label', label: 'Center Label', type: 'text', default: '' },
    ],
    defaultProps: { style: 'solid', color: '#e2e8f0', weight: 1, label: '' },
  },
  {
    name: 'spacer',
    label: 'Spacer',
    category: 'basic',
    icon: '↕',
    description: 'Adjustable vertical spacing',
    fields: [
      { name: 'height', label: 'Height (px)', type: 'number', default: 48 },
    ],
    defaultProps: { height: 48 },
  },
  {
    name: 'google_maps',
    label: 'Google Maps',
    category: 'basic',
    icon: 'MP',
    description: 'Link card that opens a location in Google Maps',
    fields: [
      { name: 'location', label: 'Location', type: 'text', default: 'San Francisco, CA' },
      { name: 'height', label: 'Height (px)', type: 'number', default: 280 },
    ],
    defaultProps: { location: 'San Francisco, CA', height: 280 },
  },
  {
    name: 'icon',
    label: 'Icon',
    category: 'basic',
    icon: '★',
    description: 'Standalone decorative icon',
    fields: [
      { name: 'symbol', label: 'Icon / Emoji', type: 'text', default: '★' },
      { name: 'size', label: 'Size (px)', type: 'number', default: 40 },
      { name: 'color', label: 'Color', type: 'color', default: '#0f172a' },
      { name: 'align', label: 'Alignment', type: 'select', default: 'center', options: ['left', 'center', 'right'] },
    ],
    defaultProps: { symbol: '★', size: 40, color: '#0f172a', align: 'center' },
  },

  // General Widgets
  {
    name: 'icon_box',
    label: 'Icon Box',
    category: 'general',
    icon: 'IB',
    description: 'Icon paired with heading and description',
    fields: [
      { name: 'icon', label: 'Icon', type: 'text', default: '⚡' },
      { name: 'title', label: 'Title', type: 'text', default: 'Fast Performance' },
      { name: 'description', label: 'Description', type: 'textarea', default: 'Built for instant server-side rendering with zero bloat.' },
      { name: 'align', label: 'Alignment', type: 'select', default: 'center', options: ['left', 'center', 'right'] },
    ],
    defaultProps: { icon: '⚡', title: 'Fast Performance', description: 'Built for instant server-side rendering with zero bloat.', align: 'center' },
  },
  {
    name: 'image_box',
    label: 'Image Box',
    category: 'general',
    icon: 'BX',
    description: 'Image paired with title and description',
    fields: [
      { name: 'image', label: 'Image', type: 'image', default: '' },
      { name: 'title', label: 'Title', type: 'text', default: 'Featured Story' },
      { name: 'description', label: 'Description', type: 'textarea', default: 'Highlight a product, article, or service with visual context.' },
    ],
    defaultProps: { image: '', title: 'Featured Story', description: 'Highlight a product, article, or service with visual context.' },
  },
  {
    name: 'star_rating',
    label: 'Star Rating',
    category: 'general',
    icon: '⭐',
    description: 'Customizable star rating display',
    fields: [
      { name: 'rating', label: 'Rating (0-5)', type: 'number', default: 5 },
      { name: 'title', label: 'Label', type: 'text', default: '5.0 out of 5' },
      { name: 'color', label: 'Star Color', type: 'color', default: '#f59e0b' },
    ],
    defaultProps: { rating: 5, title: '5.0 out of 5', color: '#f59e0b' },
  },
  {
    name: 'image_carousel',
    label: 'Image Carousel',
    category: 'general',
    icon: 'IC',
    description: 'Horizontal multi-slide image strip',
    fields: [
      { name: 'images', label: 'Image URLs (one per line)', type: 'textarea', default: '' },
      { name: 'slides', label: 'Alt Text (comma-separated, in order)', type: 'text', default: '' },
      { name: 'columns', label: 'Visible Slides', type: 'number', default: 3 },
    ],
    defaultProps: { images: '', slides: '', columns: 3 },
  },
  {
    name: 'basic_gallery',
    label: 'Basic Gallery',
    category: 'general',
    icon: 'GL',
    description: 'Responsive multi-column photo gallery grid',
    fields: [
      { name: 'images', label: 'Image URLs (one per line)', type: 'textarea', default: '' },
      { name: 'columns', label: 'Columns', type: 'number', default: 3 },
    ],
    defaultProps: { images: '', columns: 3 },
  },
  {
    name: 'icon_list',
    label: 'Icon List',
    category: 'general',
    icon: 'IL',
    description: 'Checklist or feature list with icons',
    fields: [
      { name: 'icon', label: 'Bullet Icon', type: 'text', default: '✓' },
      { name: 'items', label: 'Items (one per line)', type: 'textarea', default: 'Single binary deployment\nServer-rendered HTML\nZero frontend JS overhead' },
    ],
    defaultProps: { icon: '✓', items: 'Single binary deployment\nServer-rendered HTML\nZero frontend JS overhead' },
  },
  {
    name: 'counter',
    label: 'Counter',
    category: 'general',
    icon: '99',
    description: 'Stat number with prefix/suffix and label',
    fields: [
      { name: 'prefix', label: 'Prefix', type: 'text', default: '' },
      { name: 'value', label: 'Number', type: 'number', default: 1200 },
      { name: 'suffix', label: 'Suffix', type: 'text', default: '+' },
      { name: 'title', label: 'Title', type: 'text', default: 'Active Sites' },
    ],
    defaultProps: { prefix: '', value: 1200, suffix: '+', title: 'Active Sites' },
  },
  {
    name: 'progress_bar',
    label: 'Progress Bar',
    category: 'general',
    icon: 'PB',
    description: 'Horizontal skill or milestone progress indicator',
    fields: [
      { name: 'title', label: 'Title', type: 'text', default: 'Performance Score' },
      { name: 'percentage', label: 'Percentage (0-100)', type: 'number', default: 96 },
      { name: 'color', label: 'Bar Color', type: 'color', default: '#0f172a' },
    ],
    defaultProps: { title: 'Performance Score', percentage: 96, color: '#0f172a' },
  },
  {
    name: 'testimonial',
    label: 'Testimonial',
    category: 'general',
    icon: '“”',
    description: 'Customer quote with author name and role',
    fields: [
      { name: 'quote', label: 'Quote', type: 'textarea', default: 'ZeroBlocks cut our page load time in half while giving our editors full visual control.' },
      { name: 'author', label: 'Author Name', type: 'text', default: 'Alex Rivera' },
      { name: 'role', label: 'Author Role', type: 'text', default: 'Head of Engineering' },
      { name: 'avatar', label: 'Avatar Image', type: 'image', default: '' },
    ],
    defaultProps: { quote: 'ZeroBlocks cut our page load time in half while giving our editors full visual control.', author: 'Alex Rivera', role: 'Head of Engineering', avatar: '' },
  },
  {
    name: 'tabs',
    label: 'Tabs',
    category: 'general',
    icon: 'TB',
    description: 'Interactive tabbed content panels',
    fields: [
      { name: 'tab1Title', label: 'Tab 1 Title', type: 'text', default: 'Overview' },
      { name: 'tab1Content', label: 'Tab 1 Content', type: 'textarea', default: 'Overview details and product highlights.' },
      { name: 'tab2Title', label: 'Tab 2 Title', type: 'text', default: 'Specifications' },
      { name: 'tab2Content', label: 'Tab 2 Content', type: 'textarea', default: 'Technical specifications and requirements.' },
      { name: 'tab3Title', label: 'Tab 3 Title', type: 'text', default: 'FAQ' },
      { name: 'tab3Content', label: 'Tab 3 Content', type: 'textarea', default: 'Frequently asked questions and answers.' },
    ],
    defaultProps: {
      tab1Title: 'Overview',
      tab1Content: 'Overview details and product highlights.',
      tab2Title: 'Specifications',
      tab2Content: 'Technical specifications and requirements.',
      tab3Title: 'FAQ',
      tab3Content: 'Frequently asked questions and answers.',
    },
  },
  {
    name: 'accordion',
    label: 'Accordion',
    category: 'general',
    icon: 'AC',
    description: 'Collapsible FAQ / accordion list',
    fields: [
      { name: 'item1Title', label: 'Item 1 Title', type: 'text', default: 'How does ZeroBlocks render pages?' },
      { name: 'item1Body', label: 'Item 1 Content', type: 'textarea', default: 'Every layout compiles to clean server-rendered HTML with zero builder JS.' },
      { name: 'item2Title', label: 'Item 2 Title', type: 'text', default: 'Can I customize global colors and fonts?' },
      { name: 'item2Body', label: 'Item 2 Content', type: 'textarea', default: 'Yes, update Global Design Settings and changes cascade immediately.' },
    ],
    defaultProps: {
      item1Title: 'How does ZeroBlocks render pages?',
      item1Body: 'Every layout compiles to clean server-rendered HTML with zero builder JS.',
      item2Title: 'Can I customize global colors and fonts?',
      item2Body: 'Yes, update Global Design Settings and changes cascade immediately.',
    },
  },
  {
    name: 'toggle',
    label: 'Toggle',
    category: 'general',
    icon: 'TG',
    description: 'Expandable single or multi-open toggle block',
    fields: [
      { name: 'title', label: 'Toggle Title', type: 'text', default: 'Click to expand details' },
      { name: 'body', label: 'Toggle Content', type: 'textarea', default: 'Hidden content revealed when clicked.' },
    ],
    defaultProps: { title: 'Click to expand details', body: 'Hidden content revealed when clicked.' },
  },
  {
    name: 'social_icons',
    label: 'Social Icons',
    category: 'general',
    icon: 'SC',
    description: 'Row of social profile links',
    fields: [
      { name: 'networks', label: 'Networks (comma-separated, Name|URL)', type: 'text', default: 'X, GitHub, LinkedIn, YouTube' },
      { name: 'align', label: 'Alignment', type: 'select', default: 'center', options: ['left', 'center', 'right'] },
    ],
    defaultProps: { networks: 'X, GitHub, LinkedIn, YouTube', align: 'center' },
  },
  {
    name: 'alert',
    label: 'Alert',
    category: 'general',
    icon: '!',
    description: 'Info, success, warning, or danger callout box',
    fields: [
      { name: 'type', label: 'Type', type: 'select', default: 'info', options: ['info', 'success', 'warning', 'danger'] },
      { name: 'title', label: 'Title', type: 'text', default: 'Notice' },
      { name: 'description', label: 'Description', type: 'textarea', default: 'This is an important announcement for visitors.' },
    ],
    defaultProps: { type: 'info', title: 'Notice', description: 'This is an important announcement for visitors.' },
  },
  {
    name: 'soundcloud',
    label: 'SoundCloud',
    category: 'general',
    icon: '♫',
    description: 'Link card for an audio track',
    fields: [
      { name: 'url', label: 'Track URL', type: 'url', default: 'https://soundcloud.com/example/track' },
      { name: 'title', label: 'Track Label', type: 'text', default: 'Featured Audio Track' },
    ],
    defaultProps: { url: 'https://soundcloud.com/example/track', title: 'Featured Audio Track' },
  },
  {
    name: 'html',
    label: 'HTML',
    category: 'general',
    icon: '</>',
    description: 'Custom HTML snippet (sanitized when published)',
    fields: [
      { name: 'code', label: 'HTML Code', type: 'code', default: '<div class="custom-box">Custom HTML block</div>' },
    ],
    defaultProps: { code: '<div class="custom-box">Custom HTML block</div>' },
  },
  {
    name: 'menu_anchor',
    label: 'Menu Anchor',
    category: 'general',
    icon: '#',
    description: 'Invisible jump-link target ID',
    fields: [
      { name: 'anchorId', label: 'Anchor ID', type: 'text', default: 'section-1' },
    ],
    defaultProps: { anchorId: 'section-1' },
  },
];

export function mergeThemeWidgets(themeBlocks: ThemeBlockManifestLike[]): WidgetDefinition[] {
  const byName = new Map<string, WidgetDefinition>();
  for (const w of FREE_WIDGETS) {
    byName.set(w.name, w);
  }
  for (const tb of themeBlocks) {
    if (byName.has(tb.name)) continue;
    const fields: WidgetFieldDef[] = tb.fields.map((f) => ({
      name: f.name,
      label: f.label,
      type: (['text', 'textarea', 'number', 'select', 'toggle', 'color', 'url', 'image', 'code'].includes(f.type)
        ? f.type
        : 'text') as WidgetFieldDef['type'],
      default: f.default,
      options: f.options,
    }));
    const defaults: Record<string, unknown> = {};
    for (const f of fields) {
      defaults[f.name] = f.default !== undefined ? f.default : f.type === 'toggle' ? false : f.type === 'number' ? 0 : '';
    }
    byName.set(tb.name, {
      name: tb.name,
      label: tb.label,
      category: 'theme',
      icon: tb.label.slice(0, 2).toUpperCase(),
      description: tb.description || tb.label,
      fields,
      defaultProps: defaults,
    });
  }
  return Array.from(byName.values());
}

export const FREE_TEMPLATES: BuilderTemplate[] = [
  {
    id: 'hero-cta',
    name: 'Hero Section',
    category: 'section',
    description: 'Centered hero with heading, subtext, and primary button',
    blocks: [
      {
        type: 'container',
        props: {
          label: 'Hero Container',
          _layout: { display: 'flex', flexDirection: { desktop: 'column' }, alignItems: 'center', gap: { desktop: 16 }, contentWidth: 'boxed', maxWidth: 820 },
          _style: { padding: { desktop: { top: 64, right: 24, bottom: 64, left: 24, unit: 'px' } }, textAlign: { desktop: 'center' } },
        },
        children: [
          { type: 'heading', props: { text: 'Build faster with ZeroBlocks', tag: 'h1', align: 'center' } },
          { type: 'text_editor', props: { text: 'A single-binary CMS with a full visual builder and zero frontend JavaScript overhead.' } },
          { type: 'button', props: { label: 'Get Started', url: '/blog', variant: 'primary', size: 'lg', align: 'center' } },
        ],
      },
    ],
  },
  {
    id: 'features-3col',
    name: '3-Column Features',
    category: 'section',
    description: 'CSS Grid container with three Icon Box widgets',
    blocks: [
      {
        type: 'container',
        props: {
          label: 'Features Grid',
          _layout: { display: 'grid', gridColumns: { desktop: 3, tablet: 2, mobile: 1 }, gap: { desktop: 24 }, contentWidth: 'boxed', maxWidth: 1140 },
          _style: { padding: { desktop: { top: 48, right: 24, bottom: 48, left: 24, unit: 'px' } } },
        },
        children: [
          { type: 'icon_box', props: { icon: '⚡', title: 'Blazing Fast', description: 'Pure Go server-side rendering with sub-millisecond TTFB.', align: 'center' } },
          { type: 'icon_box', props: { icon: '🎨', title: 'Visual Design', description: 'Flexbox & Grid containers with responsive breakpoints.', align: 'center' } },
          { type: 'icon_box', props: { icon: '🔒', title: 'Secure by Default', description: 'Auto-escaped templates, sanitized HTML, and strict RBAC.', align: 'center' } },
        ],
      },
    ],
  },
  {
    id: 'landing-page',
    name: 'Complete Landing Page',
    category: 'page',
    description: 'Hero + 3-column features + stats + testimonial + FAQ',
    blocks: [
      {
        type: 'container',
        props: {
          label: 'Hero Section',
          _layout: { display: 'flex', flexDirection: { desktop: 'column' }, alignItems: 'center', gap: { desktop: 16 }, contentWidth: 'boxed', maxWidth: 820 },
          _style: {
            padding: { desktop: { top: 72, right: 24, bottom: 72, left: 24, unit: 'px' } },
            background: { type: 'classic', color: '#f8fafc' },
            textAlign: { desktop: 'center' },
          },
        },
        children: [
          { type: 'heading', props: { text: 'Ship Beautiful Sites Without the Bloat', tag: 'h1', align: 'center' } },
          { type: 'text_editor', props: { text: 'Design visually with Flexbox/Grid containers and 25+ widgets while publishing clean HTML.' } },
          { type: 'button', props: { label: 'Start Building', url: '#', variant: 'primary', size: 'lg', align: 'center' } },
        ],
      },
      {
        type: 'container',
        props: {
          label: 'Stats Row',
          _layout: { display: 'grid', gridColumns: { desktop: 3, mobile: 1 }, gap: { desktop: 20 }, contentWidth: 'boxed', maxWidth: 960 },
          _style: { padding: { desktop: { top: 40, right: 24, bottom: 40, left: 24, unit: 'px' } } },
        },
        children: [
          { type: 'counter', props: { value: 99, suffix: '%', title: 'Lighthouse Score' } },
          { type: 'counter', props: { value: 25, suffix: '+', title: 'Free Widgets' } },
          { type: 'counter', props: { value: 0, suffix: 'KB', title: 'Builder JS Shipped' } },
        ],
      },
      { type: 'testimonial', props: { quote: 'The cleanest visual builder experience we have ever used.', author: 'Jordan Lee', role: 'Creative Director' } },
      { type: 'accordion', props: { item1Title: 'Is it really a single binary?', item1Body: 'Yes, ZeroBlocks compiles into one static executable.', item2Title: 'Does it support responsive design?', item2Body: 'Every container and widget supports Desktop, Tablet, and Mobile overrides.' } },
    ],
  },
];
