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

  if (init?.body !== undefined) {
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
