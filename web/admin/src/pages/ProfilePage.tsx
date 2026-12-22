import { useCallback, useEffect, useState, type FormEvent } from 'react';
import {
  ApiError,
  beginTOTP,
  changePassword,
  confirmTOTP,
  createAPIToken,
  disableTOTP,
  listAPITokens,
  listSessions,
  revokeAPIToken,
  revokeSession,
  updateProfile,
  type APITokenView,
  type SessionView,
  type TOTPSetupResponse,
  type UserView,
} from '../lib/api';

interface ProfilePageProps {
  user: UserView;
  onUserUpdated: (user: UserView) => void;
  /** Show only two-factor enrollment, which site policy requires first. */
  totpSetupRequired?: boolean;
}

export function ProfilePage({
  user,
  onUserUpdated,
  totpSetupRequired = false,
}: ProfilePageProps) {
  const [displayName, setDisplayName] = useState(user.display_name);
  const [bio, setBio] = useState(user.bio);
  const [website, setWebsite] = useState(user.social?.website ?? '');
  const [profileMsg, setProfileMsg] = useState('');
  const [profileErr, setProfileErr] = useState('');

  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [passwordMsg, setPasswordMsg] = useState('');
  const [passwordErr, setPasswordErr] = useState('');

  const [totpSetup, setTotpSetup] = useState<TOTPSetupResponse | null>(null);
  const [totpCode, setTotpCode] = useState('');
  const [disablePassword, setDisablePassword] = useState('');
  const [totpMsg, setTotpMsg] = useState('');
  const [totpErr, setTotpErr] = useState('');

  const [sessions, setSessions] = useState<SessionView[]>([]);
  const [tokens, setTokens] = useState<APITokenView[]>([]);
  const [tokenName, setTokenName] = useState('');
  const [tokenAccess, setTokenAccess] = useState<'read' | 'write'>('read');
  const [createdTokenPlaintext, setCreatedTokenPlaintext] = useState('');
  const [tokenErr, setTokenErr] = useState('');

  const loadSecurityData = useCallback(async () => {
    try {
      const [sessList, tokList] = await Promise.all([
        listSessions(),
        listAPITokens(),
      ]);
      setSessions(sessList);
      setTokens(tokList);
    } catch {
      // Errors surfaced inline when actions run.
    }
  }, []);

  useEffect(() => {
    void loadSecurityData();
  }, [loadSecurityData]);

  async function handleSaveProfile(e: FormEvent) {
    e.preventDefault();
    setProfileMsg('');
    setProfileErr('');
    try {
      const updated = await updateProfile({
        display_name: displayName.trim(),
        bio: bio.trim(),
        social: website.trim() ? { website: website.trim() } : {},
      });
      onUserUpdated(updated);
      setProfileMsg('Profile saved.');
    } catch (err: unknown) {
      setProfileErr(err instanceof ApiError ? err.message : 'Failed to update profile.');
    }
  }

  async function handleChangePassword(e: FormEvent) {
    e.preventDefault();
    setPasswordMsg('');
    setPasswordErr('');
    try {
      await changePassword(currentPassword, newPassword);
      setCurrentPassword('');
      setNewPassword('');
      setPasswordMsg('Password updated.');
    } catch (err: unknown) {
      setPasswordErr(err instanceof ApiError ? err.message : 'Failed to update password.');
    }
  }

  async function handleBeginTOTP() {
    setTotpErr('');
    setTotpMsg('');
    try {
      const setup = await beginTOTP();
      setTotpSetup(setup);
    } catch (err: unknown) {
      setTotpErr(err instanceof ApiError ? err.message : 'Failed to start 2FA setup.');
    }
  }

  async function handleConfirmTOTP(e: FormEvent) {
    e.preventDefault();
    setTotpErr('');
    setTotpMsg('');
    try {
      await confirmTOTP(totpCode.trim());
      setTotpSetup(null);
      setTotpCode('');
      onUserUpdated({ ...user, totp_enabled: true });
      setTotpMsg('Two-factor authentication is now enabled.');
    } catch (err: unknown) {
      setTotpErr(err instanceof ApiError ? err.message : 'Invalid verification code.');
    }
  }

  async function handleDisableTOTP(e: FormEvent) {
    e.preventDefault();
    setTotpErr('');
    setTotpMsg('');
    try {
      await disableTOTP(disablePassword);
      setDisablePassword('');
      onUserUpdated({ ...user, totp_enabled: false });
      setTotpMsg('Two-factor authentication disabled.');
    } catch (err: unknown) {
      setTotpErr(err instanceof ApiError ? err.message : 'Failed to disable 2FA.');
    }
  }

  async function handleRevokeSession(id: string) {
    await revokeSession(id);
    setSessions((prev) => prev.filter((s) => s.id !== id));
  }

  async function handleCreateToken(e: FormEvent) {
    e.preventDefault();
    setTokenErr('');
    setCreatedTokenPlaintext('');
    try {
      const res = await createAPIToken(
        tokenName.trim(),
        tokenAccess === 'write' ? ['read', 'write'] : ['read'],
      );
      setTokenName('');
      setCreatedTokenPlaintext(res.plaintext);
      setTokens((prev) => [res.token, ...prev]);
    } catch (err: unknown) {
      setTokenErr(err instanceof ApiError ? err.message : 'Failed to create API token.');
    }
  }

  async function handleRevokeToken(id: string) {
    await revokeAPIToken(id);
    setTokens((prev) => prev.filter((t) => t.id !== id));
  }

  return (
    <div className="space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight text-slate-900">
          Profile & Security
        </h1>
        <p className="mt-1 text-sm text-slate-600">
          Manage your personal details, password, two-factor authentication, active
          sessions, and personal API tokens.
        </p>
      </div>

      {totpSetupRequired && (
        <div
          role="alert"
          className="rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-900"
        >
          This site requires two-factor authentication for administrators. Set it up
          below to continue.
        </div>
      )}

      {!totpSetupRequired && (
        <>
      {/* Profile Info */}
      <section className="rounded-2xl border border-slate-200 bg-white p-6">
        <h2 className="text-base font-semibold text-slate-900">Public Profile</h2>
        <form onSubmit={handleSaveProfile} className="mt-4 max-w-xl space-y-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <label className="block text-sm">
              <span className="font-medium text-slate-700">Username</span>
              <input
                type="text"
                disabled
                value={user.username}
                className="mt-1 w-full rounded-lg border border-slate-200 bg-slate-50 px-3 py-2 text-sm text-slate-500"
              />
            </label>
            <label className="block text-sm">
              <span className="font-medium text-slate-700">Display Name</span>
              <input
                type="text"
                value={displayName}
                onChange={(e) => setDisplayName(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
              />
            </label>
          </div>

          <label className="block text-sm">
            <span className="font-medium text-slate-700">Bio</span>
            <textarea
              rows={3}
              value={bio}
              onChange={(e) => setBio(e.target.value)}
              placeholder="Short author bio..."
              className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
          </label>

          <label className="block text-sm">
            <span className="font-medium text-slate-700">Website</span>
            <input
              type="url"
              value={website}
              onChange={(e) => setWebsite(e.target.value)}
              placeholder="https://example.com"
              className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
          </label>

          {profileErr && <p className="text-sm text-rose-600">{profileErr}</p>}
          {profileMsg && <p className="text-sm text-emerald-700">{profileMsg}</p>}

          <button
            type="submit"
            className="rounded-lg bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800"
          >
            Save Profile
          </button>
        </form>
      </section>

      {/* Change Password */}
      <section className="rounded-2xl border border-slate-200 bg-white p-6">
        <h2 className="text-base font-semibold text-slate-900">Change Password</h2>
        <form onSubmit={handleChangePassword} className="mt-4 max-w-xl space-y-4">
          <div className="grid gap-4 sm:grid-cols-2">
            <label className="block text-sm">
              <span className="font-medium text-slate-700">Current Password</span>
              <input
                type="password"
                required
                value={currentPassword}
                onChange={(e) => setCurrentPassword(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
              />
            </label>
            <label className="block text-sm">
              <span className="font-medium text-slate-700">New Password</span>
              <input
                type="password"
                required
                minLength={8}
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
              />
            </label>
          </div>
          {passwordErr && <p className="text-sm text-rose-600">{passwordErr}</p>}
          {passwordMsg && <p className="text-sm text-emerald-700">{passwordMsg}</p>}
          <button
            type="submit"
            className="rounded-lg bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800"
          >
            Update Password
          </button>
        </form>
      </section>

        </>
      )}

      {/* TOTP 2FA */}
      <section className="rounded-2xl border border-slate-200 bg-white p-6">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="text-base font-semibold text-slate-900">
              Two-Factor Authentication (TOTP)
            </h2>
            <p className="mt-0.5 text-xs text-slate-500">
              Protect your account with an authenticator app (RFC 6238).
            </p>
          </div>
          <span
            className={`rounded-full px-2.5 py-1 text-xs font-semibold ${
              user.totp_enabled
                ? 'bg-emerald-50 text-emerald-700'
                : 'bg-slate-100 text-slate-600'
            }`}
          >
            {user.totp_enabled ? 'Enabled' : 'Disabled'}
          </span>
        </div>

        {totpErr && <p className="mt-3 text-sm text-rose-600">{totpErr}</p>}
        {totpMsg && <p className="mt-3 text-sm text-emerald-700">{totpMsg}</p>}

        {!user.totp_enabled && !totpSetup && (
          <button
            type="button"
            onClick={() => void handleBeginTOTP()}
            className="mt-4 rounded-lg border border-slate-300 bg-white px-4 py-2 text-sm font-medium text-slate-700 hover:bg-slate-50"
          >
            Set Up Authenticator App
          </button>
        )}

        {totpSetup && (
          <form onSubmit={handleConfirmTOTP} className="mt-4 max-w-xl space-y-3 rounded-xl border border-slate-200 bg-slate-50 p-4">
            <div className="text-xs text-slate-600">
              Add this secret to your authenticator app, then enter the 6-digit code
              below to activate 2FA:
            </div>
            <div className="rounded-lg border border-slate-200 bg-white p-3 font-mono text-xs break-all text-slate-900">
              <div>Secret: {totpSetup.secret}</div>
              <div className="mt-1 text-slate-500">{totpSetup.provisioning_uri}</div>
            </div>
            <div className="flex gap-2">
              <input
                type="text"
                inputMode="numeric"
                maxLength={6}
                required
                value={totpCode}
                onChange={(e) => setTotpCode(e.target.value)}
                placeholder="123456"
                className="w-40 rounded-lg border border-slate-300 bg-white px-3 py-2 font-mono text-sm text-slate-900"
              />
              <button
                type="submit"
                className="rounded-lg bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800"
              >
                Verify & Enable
              </button>
            </div>
          </form>
        )}

        {user.totp_enabled && (
          <form onSubmit={handleDisableTOTP} className="mt-4 flex max-w-md items-center gap-2">
            <input
              type="password"
              required
              placeholder="Confirm password to disable 2FA"
              value={disablePassword}
              onChange={(e) => setDisablePassword(e.target.value)}
              className="flex-1 rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900"
            />
            <button
              type="submit"
              className="rounded-lg border border-rose-200 bg-rose-50 px-3 py-2 text-sm font-medium text-rose-700 hover:bg-rose-100"
            >
              Disable 2FA
            </button>
          </form>
        )}
      </section>

      {!totpSetupRequired && (
        <>
      {/* Active Sessions */}
      <section className="rounded-2xl border border-slate-200 bg-white p-6">
        <h2 className="text-base font-semibold text-slate-900">Active Sessions</h2>
        <div className="mt-4 divide-y divide-slate-100">
          {sessions.length === 0 ? (
            <p className="text-sm text-slate-500">No active sessions found.</p>
          ) : (
            sessions.map((sess) => (
              <div
                key={sess.id}
                className="flex flex-wrap items-center justify-between gap-3 py-3 text-sm"
              >
                <div className="min-w-0">
                  <div className="flex items-center gap-2 font-medium text-slate-900">
                    <span>{sess.ip || 'Unknown IP'}</span>
                    {sess.current && (
                      <span className="rounded bg-emerald-50 px-2 py-0.5 text-[11px] font-semibold text-emerald-700">
                        Current
                      </span>
                    )}
                  </div>
                  <div className="truncate text-xs text-slate-500">
                    {sess.user_agent || 'Unknown browser'} • Last seen{' '}
                    {new Date(sess.last_seen_at).toLocaleString()}
                  </div>
                </div>
                {!sess.current && (
                  <button
                    type="button"
                    onClick={() => void handleRevokeSession(sess.id)}
                    className="rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-medium text-rose-600 hover:bg-rose-50"
                  >
                    Revoke
                  </button>
                )}
              </div>
            ))
          )}
        </div>
      </section>

      {/* Personal API Tokens */}
      <section className="rounded-2xl border border-slate-200 bg-white p-6">
        <h2 className="text-base font-semibold text-slate-900">
          Personal API Tokens
        </h2>
        <p className="mt-1 text-xs text-slate-500">
          Use personal tokens with <code className="rounded bg-slate-100 px-1 py-0.5">Authorization: Bearer &lt;token&gt;</code>.
          Tokens are hashed with SHA-256 and shown only once upon creation.
        </p>

        <form onSubmit={handleCreateToken} className="mt-4 flex max-w-lg gap-2">
          <input
            type="text"
            required
            maxLength={80}
            placeholder="Token name (e.g. CI Deploy Script)"
            value={tokenName}
            onChange={(e) => setTokenName(e.target.value)}
            className="flex-1 rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
          />
          <select
            aria-label="Token access"
            value={tokenAccess}
            onChange={(e) => setTokenAccess(e.target.value as 'read' | 'write')}
            className="rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900"
          >
            <option value="read">Read only</option>
            <option value="write">Read and write</option>
          </select>
          <button
            type="submit"
            className="rounded-lg bg-slate-900 px-4 py-2 text-sm font-medium text-white hover:bg-slate-800"
          >
            Create Token
          </button>
        </form>

        {tokenErr && <p className="mt-2 text-sm text-rose-600">{tokenErr}</p>}

        {createdTokenPlaintext && (
          <div className="mt-4 rounded-xl border border-amber-200 bg-amber-50 p-4 text-sm">
            <div className="font-semibold text-amber-900">
              Copy your new API token now — it will not be shown again:
            </div>
            <div className="mt-2 rounded-lg border border-amber-200 bg-white px-3 py-2 font-mono text-xs break-all text-slate-900">
              {createdTokenPlaintext}
            </div>
          </div>
        )}

        <div className="mt-4 divide-y divide-slate-100">
          {tokens.length === 0 ? (
            <p className="text-sm text-slate-500">No personal API tokens created yet.</p>
          ) : (
            tokens.map((tok) => (
              <div
                key={tok.id}
                className="flex flex-wrap items-center justify-between gap-3 py-3 text-sm"
              >
                <div>
                  <div className="font-medium text-slate-900">{tok.name}</div>
                  <div className="font-mono text-xs text-slate-500">
                    {tok.token_prefix}… •{' '}
                    {tok.scopes.includes('write') ? 'Read and write' : 'Read only'} • Created{' '}
                    {new Date(tok.created_at).toLocaleDateString()}
                    {tok.last_used_at
                      ? ` • Last used ${new Date(tok.last_used_at).toLocaleString()}`
                      : ' • Never used'}
                  </div>
                </div>
                <button
                  type="button"
                  onClick={() => void handleRevokeToken(tok.id)}
                  className="rounded-lg border border-slate-200 px-3 py-1.5 text-xs font-medium text-rose-600 hover:bg-rose-50"
                >
                  Revoke
                </button>
              </div>
            ))
          )}
        </div>
      </section>
        </>
      )}
    </div>
  );
}
