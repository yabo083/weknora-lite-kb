/**
 * ChatLuna WebUI iframe embedding.
 *
 * The parent opens the knowledge-base app with `?embed=chatluna`. The first
 * load persists that flag for the tab (sessionStorage) so in-app navigations
 * that drop the query string stay in embed mode. A plain reload keeps it too,
 * while closing the tab clears it.
 */
export const CHATLUNA_EMBED_VALUE = 'chatluna'
export const EMBED_STORAGE_KEY = 'weknora_embed_mode'

function readEmbedQuery(): string | null {
  if (typeof window === 'undefined') return null
  try {
    return new URLSearchParams(window.location.search).get('embed')
  } catch {
    return null
  }
}

/**
 * Mark the document root so chatluna-embed.css can scope the ChatLuna skin.
 * Only ever set for embed loads; normal in-app visits keep no data-embed.
 */
function markEmbedDocument(): void {
  if (typeof document === 'undefined') return
  document.documentElement.dataset.embed = CHATLUNA_EMBED_VALUE
}

/** URL ?embed=chatluna 时永久化到 sessionStorage，然后返回是否处于嵌入模式 */
export function isChatlunaEmbed(): boolean {
  if (typeof window === 'undefined') return false
  const fromQuery = readEmbedQuery() === CHATLUNA_EMBED_VALUE
  if (fromQuery) {
    try {
      window.sessionStorage.setItem(EMBED_STORAGE_KEY, CHATLUNA_EMBED_VALUE)
    } catch {
      // sessionStorage may be unavailable (private mode / disabled cookies).
      // The query flag still identifies this load as embed.
    }
    markEmbedDocument()
    return true
  }
  try {
    const persisted = window.sessionStorage.getItem(EMBED_STORAGE_KEY) === CHATLUNA_EMBED_VALUE
    if (persisted) markEmbedDocument()
    return persisted
  } catch {
    return false
  }
}
