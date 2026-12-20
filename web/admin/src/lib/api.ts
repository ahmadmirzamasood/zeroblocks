export type UserRole = 'admin' | 'editor' | 'author' | 'contributor' | 'subscriber';

export const ALL_ROLES: UserRole[] = [
  'admin',
  'editor',
  'author',
  'contributor',
  'subscriber',
];

export interface HealthResponse {
  status: string;
  version: string;
}

export interface SetupStatusResponse {
  needs_setup: boolean;
  site_title: string;
  site_tagline: string;
  site_url: string;
}

export interface UserView {
  id: string;
  username: string;
  email: string;
  role: UserRole;
  display_name: string;
  bio: string;
  totp_enabled: boolean;
  social: Record<string, string>;
  created_at: string;
  updated_at: string;
}

export interface AuthResponse {
  user: UserView;
  csrf_token: string;
  auth_method?: string;
}

export interface SessionView {
  id: string;
  ip: string;
  user_agent: string;
  current: boolean;
  created_at: string;
  last_seen_at: string;
  expires_at: string;
}

export interface APITokenView {
  id: string;
  name: string;
  token_prefix: string;
  scopes: string[];
  last_used_at?: string;
  expires_at?: string;
  created_at: string;
}

export interface CreateAPITokenResponse {
  token: APITokenView;
  plaintext: string;
}

export interface TOTPSetupResponse {
  secret: string;
  provisioning_uri: string;
}

export type SettingsMap = Record<string, Record<string, unknown>>;

export interface ApiErrorBody {
  error: {
    code: string;
    message: string;
  };
}

export class ApiError extends Error {
  readonly status: number;
  readonly code: string;

  constructor(status: number, code: string, message: string) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
  }
}

let inMemoryCSRFToken = '';

export function setCSRFToken(token: string): void {
  inMemoryCSRFToken = token;
}

function getCSRFToken(): string {
  if (inMemoryCSRFToken) {
    return inMemoryCSRFToken;
  }
  const match = document.cookie
    .split('; ')
    .find((row) => row.startsWith('zb_csrf='));
  if (!match) {
    return '';
  }
  return decodeURIComponent(match.slice('zb_csrf='.length));
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const method = (init?.method ?? 'GET').toUpperCase();
  const headers: Record<string, string> = {
    Accept: 'application/json',
  };

  if (init?.body !== undefined && !(init.body instanceof FormData)) {
    headers['Content-Type'] = 'application/json';
  }

  if (method !== 'GET' && method !== 'HEAD' && method !== 'OPTIONS') {
    const csrf = getCSRFToken();
    if (csrf) {
      headers['X-CSRF-Token'] = csrf;
    }
  }

  const response = await fetch(path, {
    credentials: 'same-origin',
    ...init,
    headers: {
      ...headers,
      ...(init?.headers as Record<string, string> | undefined),
    },
  });

  if (!response.ok) {
    let code = 'request_failed';
    let message = `Request failed with status ${response.status}`;
    try {
      const body = (await response.json()) as Partial<ApiErrorBody>;
      if (body.error?.code) {
        code = body.error.code;
      }
      if (body.error?.message) {
        message = body.error.message;
      }
    } catch {
      // Keep fallback message if response body is not JSON.
    }
    throw new ApiError(response.status, code, message);
  }

  return (await response.json()) as T;
}

export function getHealth(signal?: AbortSignal): Promise<HealthResponse> {
  return request<HealthResponse>('/api/health', { signal });
}

export function getSetupStatus(signal?: AbortSignal): Promise<SetupStatusResponse> {
  return request<SetupStatusResponse>('/api/setup/status', { signal });
}

export interface SetupPayload {
  site_title: string;
  site_url: string;
  username: string;
  email: string;
  display_name: string;
  password: string;
}

export async function completeSetup(payload: SetupPayload): Promise<AuthResponse> {
  const res = await request<AuthResponse>('/api/setup', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
  setCSRFToken(res.csrf_token);
  return res;
}

export async function login(
  identifier: string,
  password: string,
  totpCode?: string,
): Promise<AuthResponse> {
  const res = await request<AuthResponse>('/api/auth/login', {
    method: 'POST',
    body: JSON.stringify({
      identifier,
      password,
      totp_code: totpCode ?? '',
    }),
  });
  setCSRFToken(res.csrf_token);
  return res;
}

export async function logout(): Promise<void> {
  await request<{ status: string }>('/api/auth/logout', { method: 'POST' });
  setCSRFToken('');
}

export async function getMe(signal?: AbortSignal): Promise<AuthResponse> {
  const res = await request<AuthResponse>('/api/auth/me', { signal });
  if (res.csrf_token) {
    setCSRFToken(res.csrf_token);
  }
  return res;
}

export async function updateProfile(payload: {
  display_name: string;
  bio: string;
  social: Record<string, string>;
}): Promise<UserView> {
  const res = await request<{ user: UserView }>('/api/profile', {
    method: 'PUT',
    body: JSON.stringify(payload),
  });
  return res.user;
}

export async function changePassword(
  currentPassword: string,
  newPassword: string,
): Promise<void> {
  await request<{ status: string }>('/api/profile/password', {
    method: 'POST',
    body: JSON.stringify({
      current_password: currentPassword,
      new_password: newPassword,
    }),
  });
}

export function beginTOTP(): Promise<TOTPSetupResponse> {
  return request<TOTPSetupResponse>('/api/profile/totp/setup', {
    method: 'POST',
  });
}

export async function confirmTOTP(code: string): Promise<void> {
  await request<{ status: string }>('/api/profile/totp/confirm', {
    method: 'POST',
    body: JSON.stringify({ code }),
  });
}

export async function disableTOTP(password: string): Promise<void> {
  await request<{ status: string }>('/api/profile/totp/disable', {
    method: 'POST',
    body: JSON.stringify({ password }),
  });
}

export async function listSessions(): Promise<SessionView[]> {
  const res = await request<{ sessions: SessionView[] }>('/api/profile/sessions');
  return res.sessions;
}

export async function revokeSession(id: string): Promise<void> {
  await request<{ status: string }>(`/api/profile/sessions/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  });
}

export async function listAPITokens(): Promise<APITokenView[]> {
  const res = await request<{ tokens: APITokenView[] }>('/api/profile/tokens');
  return res.tokens;
}

export function createAPIToken(
  name: string,
  scopes: string[],
): Promise<CreateAPITokenResponse> {
  return request<CreateAPITokenResponse>('/api/profile/tokens', {
    method: 'POST',
    body: JSON.stringify({ name, scopes }),
  });
}

export async function revokeAPIToken(id: string): Promise<void> {
  await request<{ status: string }>(`/api/profile/tokens/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  });
}

export async function listUsers(): Promise<UserView[]> {
  const res = await request<{ users: UserView[] }>('/api/admin/users');
  return res.users;
}

export async function createUser(payload: {
  username: string;
  email: string;
  display_name: string;
  password: string;
  role: UserRole;
}): Promise<UserView> {
  const res = await request<{ user: UserView }>('/api/admin/users', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
  return res.user;
}

export async function updateUserRole(id: string, role: UserRole): Promise<UserView> {
  const res = await request<{ user: UserView }>(
    `/api/admin/users/${encodeURIComponent(id)}/role`,
    {
      method: 'PATCH',
      body: JSON.stringify({ role }),
    },
  );
  return res.user;
}

export async function deleteUser(id: string): Promise<void> {
  await request<{ status: string }>(`/api/admin/users/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  });
}

export async function getSettings(): Promise<SettingsMap> {
  const res = await request<{ settings: SettingsMap }>('/api/admin/settings');
  return res.settings;
}

export async function updateSettingsGroup(
  group: string,
  values: Record<string, unknown>,
): Promise<Record<string, unknown>> {
  const res = await request<{ group: string; settings: Record<string, unknown> }>(
    `/api/admin/settings/${encodeURIComponent(group)}`,
    {
      method: 'PUT',
      body: JSON.stringify(values),
    },
  );
  return res.settings;
}

// --- Phase 2: Content, Revisions, Taxonomies, Menus, Media ---

export type ContentType = 'post' | 'page';
export type ContentStatus = 'draft' | 'pending' | 'scheduled' | 'published' | 'trash';

export interface SEOConfig {
  title: string;
  description: string;
  canonical_url: string;
  og_image_id: string;
  no_index: boolean;
}

export interface CanonicalLayout {
  version: number;
  editor: 'document' | 'visual';
  doc?: Record<string, unknown>;
  [key: string]: unknown;
}

export interface ContentView {
  id: string;
  type: ContentType;
  slug: string;
  title: string;
  excerpt: string;
  status: ContentStatus;
  author_id: string;
  editor_mode: 'document' | 'visual';
  layout: CanonicalLayout;
  seo: SEOConfig;
  featured_media_id: string;
  term_ids: string[];
  published_at?: string;
  created_at: string;
  updated_at: string;
}

export interface RevisionView {
  id: string;
  content_id: string;
  author_id: string;
  title: string;
  excerpt: string;
  layout: CanonicalLayout;
  seo: SEOConfig;
  created_at: string;
}

export interface TermView {
  id: string;
  taxonomy: 'category' | 'tag';
  slug: string;
  name: string;
  parent_id: string;
  description: string;
  created_at: string;
  updated_at: string;
}

export interface MenuItem {
  id: string;
  label: string;
  url: string;
  target?: string;
  content_id?: string;
  children?: MenuItem[];
}

export interface MenuView {
  id: string;
  location: string;
  name: string;
  items: MenuItem[];
  created_at: string;
  updated_at: string;
}

export interface MediaVariantView {
  storage_key: string;
  url: string;
  mime_type: string;
  width: number;
  height: number;
  size_bytes: number;
}

export interface MediaView {
  id: string;
  filename: string;
  storage_key: string;
  storage_driver: string;
  url: string;
  mime_type: string;
  size_bytes: number;
  width: number;
  height: number;
  alt_text: string;
  variants: Record<string, MediaVariantView>;
  uploader_id: string;
  created_at: string;
  updated_at: string;
}

export async function listContents(params: {
  type?: ContentType;
  status?: string;
  term_id?: string;
  search?: string;
  limit?: number;
  offset?: number;
}): Promise<{ items: ContentView[]; total: number }> {
  const qs = new URLSearchParams();
  if (params.type) qs.set('type', params.type);
  if (params.status) qs.set('status', params.status);
  if (params.term_id) qs.set('term_id', params.term_id);
  if (params.search) qs.set('search', params.search);
  if (params.limit) qs.set('limit', String(params.limit));
  if (params.offset) qs.set('offset', String(params.offset));
  const query = qs.toString();
  return request<{ items: ContentView[]; total: number }>(
    `/api/contents${query ? `?${query}` : ''}`,
  );
}

export async function getContent(id: string): Promise<ContentView> {
  const res = await request<{ item: ContentView }>(`/api/contents/${encodeURIComponent(id)}`);
  return res.item;
}

export async function createContent(payload: {
  type: ContentType;
  slug?: string;
  title: string;
  excerpt?: string;
  status?: ContentStatus;
  editor_mode?: 'document' | 'visual';
  layout?: CanonicalLayout;
  seo?: SEOConfig;
  featured_media_id?: string;
  term_ids?: string[];
  published_at?: string | null;
}): Promise<ContentView> {
  const res = await request<{ item: ContentView }>('/api/contents', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
  return res.item;
}

export async function updateContent(
  id: string,
  payload: {
    slug?: string;
    title?: string;
    excerpt?: string;
    status?: ContentStatus;
    editor_mode?: 'document' | 'visual';
    layout?: CanonicalLayout;
    seo?: SEOConfig;
    featured_media_id?: string;
    term_ids?: string[];
    published_at?: string | null;
    skip_revision?: boolean;
  },
): Promise<ContentView> {
  const res = await request<{ item: ContentView }>(`/api/contents/${encodeURIComponent(id)}`, {
    method: 'PUT',
    body: JSON.stringify(payload),
  });
  return res.item;
}

export async function deleteContent(id: string): Promise<void> {
  await request<{ status: string }>(`/api/contents/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  });
}

export async function bulkContentAction(
  ids: string[],
  action: 'publish' | 'draft' | 'pending' | 'trash' | 'delete',
): Promise<{ affected: number }> {
  return request<{ status: string; affected: number }>('/api/contents/bulk', {
    method: 'POST',
    body: JSON.stringify({ ids, action }),
  });
}

export async function listRevisions(contentId: string): Promise<RevisionView[]> {
  const res = await request<{ revisions: RevisionView[] }>(
    `/api/contents/${encodeURIComponent(contentId)}/revisions`,
  );
  return res.revisions;
}

export async function saveRevision(contentId: string): Promise<RevisionView> {
  const res = await request<{ revision: RevisionView }>(
    `/api/contents/${encodeURIComponent(contentId)}/revisions`,
    { method: 'POST' },
  );
  return res.revision;
}

export async function restoreRevision(
  contentId: string,
  revId: string,
): Promise<ContentView> {
  const res = await request<{ item: ContentView }>(
    `/api/contents/${encodeURIComponent(contentId)}/revisions/${encodeURIComponent(revId)}/restore`,
    { method: 'POST' },
  );
  return res.item;
}

export async function listTerms(taxonomy?: 'category' | 'tag'): Promise<TermView[]> {
  const qs = taxonomy ? `?taxonomy=${encodeURIComponent(taxonomy)}` : '';
  const res = await request<{ terms: TermView[] }>(`/api/terms${qs}`);
  return res.terms;
}

export async function createTerm(payload: {
  taxonomy: 'category' | 'tag';
  name: string;
  slug?: string;
  parent_id?: string;
  description?: string;
}): Promise<TermView> {
  const res = await request<{ term: TermView }>('/api/terms', {
    method: 'POST',
    body: JSON.stringify(payload),
  });
  return res.term;
}

export async function updateTerm(
  id: string,
  payload: {
    taxonomy: 'category' | 'tag';
    name: string;
    slug?: string;
    parent_id?: string;
    description?: string;
  },
): Promise<TermView> {
  const res = await request<{ term: TermView }>(`/api/terms/${encodeURIComponent(id)}`, {
    method: 'PUT',
    body: JSON.stringify(payload),
  });
  return res.term;
}

export async function deleteTerm(id: string): Promise<void> {
  await request<{ status: string }>(`/api/terms/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  });
}

export async function listMenus(): Promise<MenuView[]> {
  const res = await request<{ menus: MenuView[] }>('/api/menus');
  return res.menus;
}

export async function upsertMenu(payload: {
  location: string;
  name: string;
  items: MenuItem[];
}): Promise<MenuView> {
  const res = await request<{ menu: MenuView }>('/api/menus', {
    method: 'PUT',
    body: JSON.stringify(payload),
  });
  return res.menu;
}

export async function deleteMenu(id: string): Promise<void> {
  await request<{ status: string }>(`/api/menus/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  });
}

export async function listMedia(params?: {
  mime?: string;
  search?: string;
  limit?: number;
  offset?: number;
}): Promise<{ items: MediaView[]; total: number }> {
  const qs = new URLSearchParams();
  if (params?.mime) qs.set('mime', params.mime);
  if (params?.search) qs.set('search', params.search);
  if (params?.limit) qs.set('limit', String(params.limit));
  if (params?.offset) qs.set('offset', String(params.offset));
  const query = qs.toString();
  return request<{ items: MediaView[]; total: number }>(
    `/api/media${query ? `?${query}` : ''}`,
  );
}

export async function uploadMedia(file: File, altText = ''): Promise<MediaView> {
  const form = new FormData();
  form.append('file', file);
  if (altText.trim()) {
    form.append('alt_text', altText.trim());
  }
  const res = await request<{ item: MediaView }>('/api/media', {
    method: 'POST',
    body: form,
  });
  return res.item;
}

export async function updateMedia(id: string, altText: string): Promise<MediaView> {
  const res = await request<{ item: MediaView }>(`/api/media/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    body: JSON.stringify({ alt_text: altText }),
  });
  return res.item;
}

export async function deleteMedia(id: string): Promise<void> {
  await request<{ status: string }>(`/api/media/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  });
}

// --- Phase 3: Themes, Blocks, Design Tokens & Global Templates ---

export interface MenuSlot {
  id: string;
  label: string;
}

export interface StylePreset {
  id: string;
  name: string;
  description?: string;
  tokens: Record<string, string>;
}

export interface BlockField {
  name: string;
  label: string;
  type: 'text' | 'textarea' | 'number' | 'select' | 'radio' | 'toggle' | 'color' | 'image' | 'url';
  default?: unknown;
  options?: string[];
  description?: string;
  required?: boolean;
}

export interface BlockManifest {
  name: string;
  label: string;
  category: string;
  description?: string;
  icon?: string;
  dynamic?: boolean;
  fields: BlockField[];
}

export interface ThemeView {
  slug: string;
  name: string;
  version: string;
  author: string;
  description: string;
  source: string;
  active: boolean;
  screenshot_url?: string;
  tokens: Record<string, string>;
  default_tokens: Record<string, string>;
  menu_slots: MenuSlot[];
  presets: StylePreset[];
  stylesheets: string[];
  blocks: BlockManifest[];
}

export interface TemplateView {
  id?: string;
  theme_slug: string;
  slot: string;
  name: string;
  layout: CanonicalLayout;
  rules: Record<string, unknown>;
  is_active: boolean;
  customized: boolean;
  updated_at?: string;
}

export async function listThemes(): Promise<{ themes: ThemeView[]; active_theme: string }> {
  return request<{ themes: ThemeView[]; active_theme: string }>('/api/themes');
}

export async function getTheme(slug: string): Promise<ThemeView> {
  return request<ThemeView>(`/api/themes/${encodeURIComponent(slug)}`);
}

export async function activateTheme(slug: string): Promise<ThemeView> {
  return request<ThemeView>(`/api/themes/${encodeURIComponent(slug)}/activate`, {
    method: 'POST',
  });
}

export async function updateThemeTokens(
  slug: string,
  tokens: Record<string, string>,
): Promise<{ theme_slug: string; tokens: Record<string, string> }> {
  return request<{ theme_slug: string; tokens: Record<string, string> }>(
    `/api/themes/${encodeURIComponent(slug)}/tokens`,
    {
      method: 'PUT',
      body: JSON.stringify({ tokens }),
    },
  );
}

export async function importThemeZip(file: File): Promise<ThemeView> {
  const form = new FormData();
  form.append('file', file);
  return request<ThemeView>('/api/themes/import', {
    method: 'POST',
    body: form,
  });
}

export function getThemeExportURL(slug: string): string {
  return `/api/themes/${encodeURIComponent(slug)}/export`;
}

export async function deleteTheme(slug: string): Promise<void> {
  await request<{ deleted: boolean; slug: string }>(
    `/api/themes/${encodeURIComponent(slug)}`,
    { method: 'DELETE' },
  );
}

export async function listTemplates(themeSlug?: string): Promise<{ theme_slug: string; templates: TemplateView[] }> {
  const qs = themeSlug ? `?theme=${encodeURIComponent(themeSlug)}` : '';
  return request<{ theme_slug: string; templates: TemplateView[] }>(`/api/templates${qs}`);
}

export async function getTemplate(slot: string, themeSlug?: string): Promise<TemplateView> {
  const qs = themeSlug ? `?theme=${encodeURIComponent(themeSlug)}` : '';
  return request<TemplateView>(`/api/templates/${encodeURIComponent(slot)}${qs}`);
}

export async function upsertTemplate(
  slot: string,
  payload: { name?: string; layout: CanonicalLayout; rules?: Record<string, unknown>; is_active?: boolean },
  themeSlug?: string,
): Promise<TemplateView> {
  const qs = themeSlug ? `?theme=${encodeURIComponent(themeSlug)}` : '';
  return request<TemplateView>(`/api/templates/${encodeURIComponent(slot)}${qs}`, {
    method: 'PUT',
    body: JSON.stringify(payload),
  });
}

export async function resetTemplate(slot: string, themeSlug?: string): Promise<TemplateView> {
  const qs = themeSlug ? `?theme=${encodeURIComponent(themeSlug)}` : '';
  return request<TemplateView>(`/api/templates/${encodeURIComponent(slot)}${qs}`, {
    method: 'DELETE',
  });
}

// --- Phase 4: WXR XML Importer ---

export interface ImportOptions {
  download_media: boolean;
  import_comments: boolean;
  import_menus: boolean;
  create_redirects: boolean;
}

export interface ShortcodeOccurrence {
  shortcode: string;
  raw: string;
  item_title: string;
  item_slug: string;
  action: string;
}

export interface ImportPreviewCounts {
  posts: number;
  pages: number;
  drafts: number;
  categories: number;
  tags: number;
  authors: number;
  menus: number;
  menu_items: number;
  comments: number;
  media_urls: number;
}

export interface ImportPreview {
  site_title: string;
  site_url: string;
  wxr_version: string;
  counts: ImportPreviewCounts;
  media_urls: string[];
  shortcodes_detected: ShortcodeOccurrence[];
  warnings: string[];
}

export interface ImportedCounts {
  posts: number;
  pages: number;
  drafts: number;
  categories: number;
  tags: number;
  authors: number;
  menus: number;
  comments: number;
  media_downloaded: number;
  media_blocked_ssrf: number;
  media_failed: number;
  redirects_created: number;
}

export interface ImportMediaResult {
  source_url: string;
  new_url?: string;
  media_id?: string;
  status: 'downloaded' | 'blocked_ssrf' | 'failed' | 'skipped';
  error?: string;
}

export interface ImportRedirectEntry {
  source_path: string;
  target_url: string;
  status_code: number;
}

export interface MigrationReport {
  job_id: string;
  site_title: string;
  site_url: string;
  completed_at: string;
  counts: ImportedCounts;
  media: ImportMediaResult[];
  redirects: ImportRedirectEntry[];
  unsupported_shortcodes: ShortcodeOccurrence[];
  warnings: string[];
}

export interface ImportJobStatus {
  id: string;
  filename: string;
  status: 'queued' | 'running' | 'completed' | 'failed';
  stage: string;
  progress_pct: number;
  processed_items: number;
  total_items: number;
  options: ImportOptions;
  started_at: string;
  completed_at?: string;
  error?: string;
  report?: MigrationReport;
}

export async function previewWXRImport(file: File): Promise<ImportPreview> {
  const form = new FormData();
  form.append('file', file);
  return request<ImportPreview>('/api/admin/import/preview', {
    method: 'POST',
    body: form,
  });
}

export async function startWXRImport(
  file: File,
  options: ImportOptions,
): Promise<ImportJobStatus> {
  const form = new FormData();
  form.append('file', file);
  form.append('download_media', String(options.download_media));
  form.append('import_comments', String(options.import_comments));
  form.append('import_menus', String(options.import_menus));
  form.append('create_redirects', String(options.create_redirects));
  return request<ImportJobStatus>('/api/admin/import/start', {
    method: 'POST',
    body: form,
  });
}

export async function getImportJob(jobId: string): Promise<ImportJobStatus> {
  return request<ImportJobStatus>(`/api/admin/import/jobs/${encodeURIComponent(jobId)}`);
}

export async function listImportJobs(): Promise<ImportJobStatus[]> {
  const res = await request<{ jobs: ImportJobStatus[] }>('/api/admin/import/jobs');
  return res.jobs ?? [];
}

export function getImportReportDownloadURL(jobId: string): string {
  return `/api/admin/import/jobs/${encodeURIComponent(jobId)}/report`;
}
