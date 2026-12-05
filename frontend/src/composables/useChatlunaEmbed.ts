import { onMounted, onUnmounted } from 'vue'
import { useTheme } from './useTheme'
import { isChatlunaEmbed } from '../utils/embedMode'

export type ChatlunaKbTheme = 'light' | 'dark'

export interface ChatlunaKbReadyMessage {
  type: 'chatluna-kb:ready'
}

export interface ChatlunaKbThemeMessage {
  type: 'chatluna-kb:theme'
  theme: ChatlunaKbTheme
  /** ChatLuna theme tokens (--background, --primary, …); see THEME_TOKEN_KEYS. */
  tokens?: Record<string, string>
}

/**
 * Tokens the parent page is allowed to push across the iframe boundary.
 * Must stay in sync with `THEME_TOKEN_KEYS` in the ChatLuna client (web/client.js).
 */
export const THEME_TOKEN_KEYS = [
  '--background',
  '--foreground',
  '--card',
  '--muted',
  '--muted-foreground',
  '--primary',
  '--primary-foreground',
  '--border',
  '--input',
  '--ring',
  '--destructive',
  '--status-success',
  '--status-warning',
  '--radius',
] as const

const THEME_TOKEN_KEY_SET = new Set<string>(THEME_TOKEN_KEYS)
const MAX_THEME_TOKEN_LENGTH = 200
// Custom-property values are inert text, but a style engine can still resolve
// url()/escapes or a stray brace could corrupt the declaration block.
const UNSAFE_THEME_TOKEN_VALUE = /url\(|[;}\r\n]/i

/**
 * Keep only whitelisted, length-bounded token values that cannot break out of
 * a custom-property declaration. Unknown keys and invalid values are dropped.
 */
export function sanitizeHostTokens(input: unknown): Record<string, string> {
  if (!input || typeof input !== 'object' || Array.isArray(input)) return {}
  const result: Record<string, string> = {}
  for (const [key, raw] of Object.entries(input as Record<string, unknown>)) {
    if (!THEME_TOKEN_KEY_SET.has(key)) continue
    if (typeof raw !== 'string') continue
    const value = raw.trim()
    if (!value || value.length > MAX_THEME_TOKEN_LENGTH) continue
    if (UNSAFE_THEME_TOKEN_VALUE.test(value)) continue
    result[key] = value
  }
  return result
}

function applyHostTokens(tokens: unknown): void {
  if (typeof document === 'undefined') return
  for (const [key, value] of Object.entries(sanitizeHostTokens(tokens))) {
    document.documentElement.style.setProperty(`--cl-host-${key.slice(2)}`, value)
  }
}

export type ChatlunaKbOutboundMessage = ChatlunaKbReadyMessage | ChatlunaKbThemeMessage

/**
 * Bridge between this app (iframe child) and the ChatLuna WebUI (parent).
 *
 * The host is the only theme authority. The child announces readiness once and
 * then only receives; it never pushes its own theme back (the parent ignores it
 * anyway). Initial theme comes from `useTheme` (URL `theme=` or system).
 *
 * Child → parent:
 *   { type: 'chatluna-kb:ready' }                iframe mounted
 * Parent → child:
 *   { type: 'chatluna-kb:theme', theme, tokens } applies without persisting
 *
 * Only messages whose source is the parent window are accepted. Call from a
 * component setup; it is a no-op outside embed mode.
 */
export function useChatlunaEmbed() {
  if (!isChatlunaEmbed()) return

  const { setTheme } = useTheme()

  function post(message: ChatlunaKbOutboundMessage) {
    if (typeof window === 'undefined' || window.parent === window) return
    try {
      // The parent origin is not known ahead of time (ChatLuna may be served
      // from any host); the receiver validates by origin on its side.
      window.parent.postMessage(message, '*')
    } catch {
      // Parent may be cross-origin or detached; nothing else to do.
    }
  }

  function handleParentMessage(event: MessageEvent) {
    // Ignore anything not sent by the embedding parent.
    if (event.source !== window.parent) return
    const data = event.data as Partial<ChatlunaKbThemeMessage> | null | undefined
    if (!data || data.type !== 'chatluna-kb:theme') return
    applyHostTokens(data.tokens)
    // setTheme never saves preferences in embed mode; the host stays authoritative.
    if (data.theme === 'light' || data.theme === 'dark') setTheme(data.theme)
  }

  onMounted(() => {
    window.addEventListener('message', handleParentMessage)
    post({ type: 'chatluna-kb:ready' })
  })

  onUnmounted(() => {
    window.removeEventListener('message', handleParentMessage)
  })
}
