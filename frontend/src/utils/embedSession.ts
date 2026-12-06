/**
 * Router-side ChatLuna embed auto-login.
 *
 * The route guard is the last line of defence for an embedded iframe: when the
 * user is not logged in, or the SPA landed on `/login` for any reason, it swaps
 * the ChatLuna WebUI session for a WeKnora JWT instead of showing a login form.
 *
 * Attempts are budgeted per page load. A rejected JWT costs one attempt on the
 * knowledge-base route, the `/login` rescue gets the other; past that the app
 * must stop poking the bridge on every navigation and fall back to its normal
 * auth flow.
 */

import { requestChatlunaSession, type ChatlunaSessionBridgeResponse } from './chatlunaSession'

const MAX_ATTEMPTS_PER_LOAD = 2

let attempts = 0

/** Reset the per-page-load budget (unit tests only). */
export function resetChatlunaEmbedSessionForTests() {
  attempts = 0
}

export type ChatlunaLoginRescueInput = {
  path: string
  loggedIn: boolean
  embed: boolean
}

/**
 * `/login` self-rescue: only an embedded, logged-out visit to the login page
 * should spend a bridge attempt. A logged-in visitor is redirected to the
 * workspace by the caller instead.
 */
export function chatlunaLoginRescueAction(input: ChatlunaLoginRescueInput): 'try-session' | 'none' {
  if (input.path !== '/login') return 'none'
  if (input.loggedIn) return 'none'
  return input.embed ? 'try-session' : 'none'
}

export type ChatlunaLoginRescueResult = 'redirect-workspace' | 'continue'

/**
 * Decision + attempt for a `/login` visit. `redirect-workspace` means the
 * caller must send the user back to `/platform/knowledge-bases`; `continue`
 * keeps the normal login page (the only acceptable degrade when the ChatLuna
 * WebUI session is gone too).
 */
export async function rescueChatlunaLoginSession(
  persist: (session: ChatlunaSessionBridgeResponse) => void,
  input: ChatlunaLoginRescueInput,
  options: { fetch?: typeof fetch } = {},
): Promise<ChatlunaLoginRescueResult> {
  if (chatlunaLoginRescueAction(input) !== 'try-session') return 'continue'
  const restored = await tryChatlunaEmbedSession(persist, options)
  return restored ? 'redirect-workspace' : 'continue'
}

/**
 * Try the bridge once. `persist` runs only for a session the guard can actually
 * use (a token and a user); it writes the Pinia store and returns nothing.
 *
 * Returns true when a session was persisted, so the caller can re-enter the
 * guard (KB route) or redirect to the workspace (`/login` rescue).
 */
export async function tryChatlunaEmbedSession(
  persist: (session: ChatlunaSessionBridgeResponse) => void,
  options: { fetch?: typeof fetch } = {},
): Promise<boolean> {
  if (attempts >= MAX_ATTEMPTS_PER_LOAD) return false
  attempts += 1

  const session = await requestChatlunaSession(options)
  if (!session || !session.user) return false
  try {
    persist(session)
  } catch {
    return false
  }
  attempts = 0
  return true
}
