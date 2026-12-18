import { notifications } from '@mantine/notifications';
import { clearSession } from './auth/session';
import { IconAlertCircle, IconExternalLink } from '@tabler/icons-react';
import { Text, Group, Anchor, Stack } from '@mantine/core';

const CSRF_COOKIE = 'hermod_csrf';
const CSRF_HEADER = 'X-CSRF-Token';

/**
 * Reads the CSRF token the server issued alongside the session.
 *
 * Unlike the session cookie this one is deliberately readable: the whole
 * double-submit scheme depends on the client echoing it in a header, which a
 * cross-origin attacker cannot do. The token is not a credential on its own.
 */
export function csrfToken(): string | null {
  const match = document.cookie.match(new RegExp(`(?:^|;\\s*)${CSRF_COOKIE}=([^;]*)`));
  return match ? decodeURIComponent(match[1]) : null;
}

/** Methods that can change state, and therefore need the token. */
function isStateChanging(method: string): boolean {
  return !['GET', 'HEAD', 'OPTIONS'].includes(method.toUpperCase());
}

export async function apiFetch(url: string, options: RequestInit & { silent?: boolean } = {}) {
  // No Authorization header: the credential is the HttpOnly session cookie,
  // which `credentials: 'include'` sends. Reading a token in JS to put it here
  // is what forced a copy of it into localStorage, where any XSS could take it.
  const headers = new Headers(options.headers);

  // Echo the CSRF token on anything that changes state. The server only
  // enforces this for cookie-authenticated requests, which is every request
  // from this client.
  const method = options.method ?? 'GET';
  if (isStateChanging(method)) {
    const token = csrfToken();
    if (token) {
      headers.set(CSRF_HEADER, token);
    }
  }

  const response = await fetch(url, {
    ...options,
    headers,
    credentials: 'include',
    // Allow callers to pass AbortSignal for cancellation
    signal: options.signal,
  });

  // Pre-auth endpoints (login + 2FA enrollment/verification) handle their own
  // 401s inline. Redirecting to /login here would interrupt the 2FA flow and
  // create a redirect loop when 2FA is enabled but not yet registered.
  const isPreAuthEndpoint =
    url.includes('/api/login') || url.includes('/api/auth/2fa/');

  if (response.status === 401 && !isPreAuthEndpoint) {
    clearSession();
    const currentPath = window.location.pathname;
    if (currentPath !== '/login' && currentPath !== '/setup' && currentPath !== '/forgot-password') {
      window.location.href = `/login?redirect=${encodeURIComponent(currentPath)}`;
    } else {
      window.location.href = '/login';
    }
    throw new Error('Unauthorized');
  }

  if (!response.ok) {
    const data = await response.json().catch(() => ({}));
    const errorMessage = data.error || response.statusText || 'An unexpected error occurred';
    
    // Only show notification if it's not a background check and not silent
    const notify = !options.silent && !url.includes('/api/config/status') && !url.includes('/api/vhosts');
    if (notify) {
      const isToggle = url.includes('/toggle');
      let workflowID = '';
      if (isToggle) {
        const parts = url.split('/');
        // URL is something like /api/workflows/ID/toggle
        const wfIndex = parts.indexOf('workflows');
        if (wfIndex !== -1 && parts[wfIndex + 1]) {
          workflowID = parts[wfIndex + 1];
        }
      }

      const notificationId = `error-${errorMessage}-${workflowID || ''}`;
      notifications.show({
        id: notificationId,
        title: <Text fw={700}>Request Failed</Text>,
        message: (
          <Stack gap={4}>
            <Text size="sm">{errorMessage}</Text>
            {workflowID && (
              <Group gap={4} mt={4}>
                <IconExternalLink size="0.9rem" />
                <Anchor 
                  href={`/logs?workflow_id=${workflowID}`} 
                  underline="always"
                  size="xs"
                  fw={600}
                >
                  View Workflow Logs
                </Anchor>
              </Group>
            )}
          </Stack>
        ),
        color: 'red',
        icon: <IconAlertCircle size="1.1rem" />,
        autoClose: 5000,
      });
    }
    
    // We still throw to allow the caller to handle it
    // status and data are read back with src/lib/errorFields.ts. notified:
    // already shown to the user above; the mutation cache's fallback toast
    // reads it so the same failure is not reported twice.
    throw Object.assign(new Error(errorMessage), { status: response.status, data, notified: notify });
  }

  return response;
}

export async function apiJson<T>(url: string, options: RequestInit = {}) {
  const res = await apiFetch(url, {
    ...options,
    headers: {
      'Content-Type': 'application/json',
      ...(options.headers || {}),
    },
  });
  return res.json() as Promise<T>;
}
