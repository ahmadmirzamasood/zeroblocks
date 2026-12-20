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
        setError('Unable to sign in. Please try again.');
      }
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <main className="flex min-h-screen items-center justify-center bg-slate-50 px-4 py-12">
      <div className="w-full max-w-md rounded-2xl border border-slate-200 bg-white p-8 shadow-sm">
        <div className="flex items-center gap-3">
          <span className="flex h-10 w-10 items-center justify-center rounded-xl bg-slate-900 text-sm font-bold text-white">
            ZB
          </span>
          <div>
            <p className="text-xs font-semibold tracking-wider text-slate-500 uppercase">
              {siteTitle || 'ZeroBlocks'}
            </p>
            <h1 className="text-xl font-semibold text-slate-900">Sign In</h1>
          </div>
        </div>

        {error && (
          <div className="mt-4 rounded-xl border border-rose-200 bg-rose-50 px-4 py-3 text-sm text-rose-700">
            {error}
          </div>
        )}

        <form onSubmit={handleSubmit} className="mt-6 space-y-4">
          <label className="block text-sm">
            <span className="font-medium text-slate-700">Username or Email</span>
            <input
              type="text"
              required
              autoComplete="username"
              value={identifier}
              onChange={(e) => setIdentifier(e.target.value)}
              className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
          </label>

          <label className="block text-sm">
            <span className="font-medium text-slate-700">Password</span>
            <input
              type="password"
              required
              autoComplete="current-password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-slate-900 focus:border-slate-900 focus:outline-none"
            />
          </label>

          {needsTOTP && (
            <label className="block text-sm">
              <span className="font-medium text-slate-700">
                Authenticator Code (6 digits)
              </span>
              <input
                type="text"
                inputMode="numeric"
                pattern="[0-9]{6}"
                maxLength={6}
                required
                autoFocus
                value={totpCode}
                onChange={(e) => setTotpCode(e.target.value)}
                placeholder="123456"
                className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 font-mono text-sm tracking-widest text-slate-900 focus:border-slate-900 focus:outline-none"
              />
            </label>
          )}

          {turnstileEnabled && (
            <label className="block text-sm">
              <span className="font-medium text-slate-700">
                Cloudflare Turnstile Token
              </span>
              <input
                type="text"
                required
                value={turnstileToken}
                onChange={(e) => setTurnstileToken(e.target.value)}
                placeholder={turnstileSiteKey ? `Site key: ${turnstileSiteKey}` : 'Turnstile token'}
                className="mt-1 w-full rounded-lg border border-slate-300 bg-white px-3 py-2 font-mono text-xs text-slate-900 focus:border-slate-900 focus:outline-none"
              />
            </label>
          )}

          <button
            type="submit"
            disabled={submitting}
            className="w-full rounded-xl bg-slate-900 px-4 py-2.5 text-sm font-semibold text-white transition-colors hover:bg-slate-800 disabled:opacity-60"
          >
            {submitting ? 'Signing in...' : 'Sign In'}
          </button>
        </form>
      </div>
    </main>
  );
}
