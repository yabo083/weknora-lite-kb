/**
 * ChatLuna WebUI embed session bridge.
 *
 * When the knowledge base is embedded as an iframe (`?embed=chatluna`), the
 * ChatLuna host exposes `GET <base>/_chatluna/session`, which answers with the
 * same login JSON WeKnora returns from `/auth/login` (`token`, `refresh_token`,
 * `user`, `tenant`, …) for the ChatLuna user that owns the current WebUI
 * session. The cookie rides along because the proxy is same-origin, so the
 * iframe never needs an API key or a token in its URL.
 *
 * Plain `fetch` on purpose, not the axios instance: this is the recovery path
 * for a JWT the engine rejected (for example a token left behind by another
 * instance with a different signing secret). Routing it through axios would
 * re-enter the interceptor that is currently failing and could refresh-loop.
 */

import { getApiBaseUrl } from './api-base'

export interface ChatlunaSessionBridgeResponse extends Record<string, unknown> {
  token: string
  refresh_token?: string
  user?: Record<string, unknown>
  tenant?: Record<string, unknown>
}

const SESSION_BRIDGE_PATH = '/_chatluna/session'

/**
 * Bridge path below the app base (`/kb-proxy` in the ChatLuna deployment, `''`
 * when the frontend is served from the origin root).
 */
export function chatlunaSessionBridgeUrl(): string {
  return `${getApiBaseUrl().replace(/\/+$/, '')}${SESSION_BRIDGE_PATH}`
}

/**
 * Fetch a fresh WeKnora login JSON from the bridge.
 *
 * Returns `null` for every failure shape (no ChatLuna session → 401/404,
 * engine offline, malformed body) so callers can just branch on presence.
 */
export async function requestChatlunaSession(
  options: { fetch?: typeof fetch } = {},
): Promise<ChatlunaSessionBridgeResponse | null> {
  const doFetch = options.fetch ?? (typeof fetch === 'function' ? fetch : undefined)
  if (!doFetch) return null
  try {
    const response = await doFetch(chatlunaSessionBridgeUrl(), {
      method: 'GET',
      credentials: 'same-origin',
      cache: 'no-store',
      headers: { Accept: 'application/json' },
    })
    if (!response.ok) return null
    const body: unknown = await response.json()
    if (!body || typeof body !== 'object' || !('token' in body)) return null
    if (typeof body.token !== 'string' || body.token === '') return null
    // The body is the WeKnora login JSON (tenant, memberships, capabilities…);
    // keep it intact and pin the validated token so callers read a typed field.
    return Object.assign({ token: body.token }, body)
  } catch {
    return null
  }
}

/**
 * Persist the bridged credentials for the axios/SSE layers, which read the
 * access token straight from localStorage. Only credentials are written: the
 * login response is opaque here, and `/auth/me` fills user/tenant/memberships
 * on the retried request. Returns false when storage rejects the write.
 */
export function persistChatlunaSessionTokens(session: ChatlunaSessionBridgeResponse): boolean {
  try {
    localStorage.setItem('weknora_token', session.token)
    if (typeof session.refresh_token === 'string' && session.refresh_token) {
      localStorage.setItem('weknora_refresh_token', session.refresh_token)
    } else {
      localStorage.removeItem('weknora_refresh_token')
    }
    return true
  } catch {
    return false
  }
}
