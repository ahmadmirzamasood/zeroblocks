import { useEffect, useRef, useState } from 'react';

interface TurnstileAPI {
  render: (
    container: HTMLElement,
    options: {
      sitekey: string;
      callback: (token: string) => void;
      'expired-callback': () => void;
      'error-callback': (code?: string) => boolean;
    },
  ) => string | undefined;
  remove: (widgetId: string) => void;
}

declare global {
  interface Window {
    turnstile?: TurnstileAPI;
  }
}

const SCRIPT_URL =
  'https://challenges.cloudflare.com/turnstile/v0/api.js?render=explicit';

let scriptPromise: Promise<TurnstileAPI> | null = null;

function loadTurnstile(): Promise<TurnstileAPI> {
  if (window.turnstile) return Promise.resolve(window.turnstile);
  scriptPromise ??= new Promise<TurnstileAPI>((resolve, reject) => {
    const script = document.createElement('script');
    const fail = () => {
      // Allow a later attempt to load the script again.
      scriptPromise = null;
      script.remove();
      reject(new Error('Turnstile did not load'));
    };
    script.src = SCRIPT_URL;
    script.async = true;
    script.onload = () => {
      if (window.turnstile) resolve(window.turnstile);
      else fail();
    };
    script.onerror = fail;
    document.head.appendChild(script);
  });
  return scriptPromise;
}

interface TurnstileWidgetProps {
  siteKey: string;
  /** Receives the token once solved, and an empty string when it expires or fails. */
  onToken: (token: string) => void;
}

/** Cloudflare Turnstile challenge. Tokens are single-use: remount with a new key for another one. */
export function TurnstileWidget({ siteKey, onToken }: TurnstileWidgetProps) {
  const containerRef = useRef<HTMLDivElement>(null);
  const [error, setError] = useState('');

  useEffect(() => {
    let cancelled = false;
    let widgetId: string | undefined;

    loadTurnstile()
      .then((api) => {
        if (cancelled || !containerRef.current) return;
        widgetId = api.render(containerRef.current, {
          sitekey: siteKey,
          callback: (token) => {
            setError('');
            onToken(token);
          },
          'expired-callback': () => onToken(''),
          'error-callback': (code) => {
            onToken('');
            setError(
              `The security check failed${code ? ` (error ${code})` : ''}. Reload the page to try again.`,
            );
            return true;
          },
        });
      })
      .catch(() => {
        if (!cancelled) {
          setError(
            'The security check could not load. Allow challenges.cloudflare.com in your browser, then reload the page.',
          );
        }
      });

    return () => {
      cancelled = true;
      if (widgetId !== undefined) window.turnstile?.remove(widgetId);
    };
  }, [siteKey, onToken]);

  return (
    <div>
      <div ref={containerRef} className="min-h-[65px]" />
      {error && (
        <p role="alert" className="mt-1 text-xs text-rose-700">
          {error}
        </p>
      )}
    </div>
  );
}
