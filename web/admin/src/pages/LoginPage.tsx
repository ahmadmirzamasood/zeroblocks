import { useState, type FormEvent } from 'react';
import { ApiError, login, type AuthResponse } from '../lib/api';

interface LoginPageProps {
  siteTitle: string;
  turnstileEnabled?: boolean;
  turnstileSiteKey?: string;
  onSuccess: (auth: AuthResponse) => void;
}

export function LoginPage({
  siteTitle,
  turnstileEnabled,
  turnstileSiteKey,
  onSuccess,
}: LoginPageProps) {
  const [identifier, setIdentifier] = useState('');
  const [password, setPassword] = useState('');
  const [totpCode, setTotpCode] = useState('');
  const [turnstileToken, setTurnstileToken] = useState('');
  const [needsTOTP, setNeedsTOTP] = useState(false);
  const [error, setError] = useState('');
  const [submitting, setSubmitting] = useState(false);

  async function handleSubmit(e: FormEvent) {
    e.preventDefault();
    setError('');
    setSubmitting(true);

    try {
      const auth = await login(
        identifier.trim(),
        password,
        needsTOTP ? totpCode.trim() : undefined,
        turnstileEnabled ? turnstileToken.trim() : undefined,
      );
      onSuccess(auth);
    } catch (err: unknown) {
      if (err instanceof ApiError) {
        if (err.code === 'totp_required') {
          setNeedsTOTP(true);
          setError('Enter the 6-digit code from your authenticator app.');
        } else {
          setError(err.message);
        }
      } else {
        setError('Unable to sign in. Check your credentials and try again.');
      }
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <main className="flex min-h-screen items-center justify-center bg-[var(--zb-bg)] px-4 py-12">
      <div className="zb-card w-full max-w-md p-8">
        <div className="flex items-center gap-3.5">
          <span className="flex h-10 w-10 items-center justify-center rounded-xl bg-slate-900 text-sm font-bold text-white shadow-xs">
            ZB
          </span>
          <div>
            <p className="text-xs font-semibold tracking-wider text-slate-500 uppercase">
              {siteTitle || 'ZeroBlocks'}
            </p>
            <h1 className="text-xl font-semibold tracking-tight text-slate-900">Sign In</h1>
          </div>
        </div>

        {error && (
          <div
            role="alert"
            className="mt-5 rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700"
          >
            {error}
          </div>
        )}

        <form onSubmit={handleSubmit} className="mt-6 space-y-4">
          <div>
            <label htmlFor="login-identifier" className="mb-1.5 block text-xs font-medium text-slate-700">
              Username or Email
            </label>
            <input
              id="login-identifier"
              type="text"
              required
              autoComplete="username"
              value={identifier}
              onChange={(e) => setIdentifier(e.target.value)}
              className="zb-input"
            />
          </div>

          <div>
            <label htmlFor="login-password" className="mb-1.5 block text-xs font-medium text-slate-700">
              Password
            </label>
            <input
              id="login-password"
              type="password"
              required
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="zb-input"
            />
          </div>

          {needsTOTP && (
            <div>
              <label htmlFor="login-totp" className="mb-1.5 block text-xs font-medium text-slate-700">
                Authenticator Code (6 digits)
              </label>
              <input
                id="login-totp"
                type="text"
                inputMode="numeric"
                pattern="[0-9]{6}"
                maxLength={6}
                required
                autoFocus
                value={totpCode}
                onChange={(e) => setTotpCode(e.target.value)}
                placeholder="123456"
                className="zb-input font-mono tracking-widest"
              />
            </div>
          )}

          {turnstileEnabled && (
            <div>
              <label htmlFor="login-turnstile" className="mb-1.5 block text-xs font-medium text-slate-700">
                Cloudflare Turnstile Token
              </label>
              <input
                id="login-turnstile"
                type="text"
                required
                value={turnstileToken}
                onChange={(e) => setTurnstileToken(e.target.value)}
                placeholder={turnstileSiteKey ? `Site key: ${turnstileSiteKey}` : 'Turnstile token'}
                className="zb-input font-mono text-xs"
              />
            </div>
          )}

          <button
            type="submit"
            disabled={submitting}
            className="zb-btn-primary w-full py-2.5 text-sm font-semibold"
          >
            {submitting ? 'Signing in…' : 'Sign In'}
          </button>
        </form>
      </div>
    </main>
  );
}
