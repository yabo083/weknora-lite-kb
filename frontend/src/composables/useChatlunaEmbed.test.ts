import assert from 'node:assert/strict'
import test from 'node:test'
import { createRenderer } from 'vue'

// The embed bridge/theme modules read browser globals at import time (the shared
// `currentTheme` ref resolves its initial value immediately). Static imports are
// hoisted and would run before the fake environment exists, so these two known
// modules are loaded dynamically right after it is installed.
type MessageListener = (event: unknown) => void

function fakeStorage() {
  const data = new Map<string, string>()
  const writes: string[] = []
  return {
    data,
    writes,
    getItem(key: string) {
      return data.has(key) ? data.get(key)! : null
    },
    setItem(key: string, value: string) {
      writes.push(key)
      data.set(key, String(value))
    },
    removeItem(key: string) {
      data.delete(key)
    },
    clear() {
      data.clear()
    },
    key(index: number) {
      return [...data.keys()][index] ?? null
    },
    get length() {
      return data.size
    },
  }
}

function fakeMediaQuery() {
  const listeners = new Set<(event: { matches: boolean }) => void>()
  return {
    matches: false,
    listeners,
    addEventListener(type: string, callback: (event: { matches: boolean }) => void) {
      if (type === 'change') listeners.add(callback)
    },
    removeEventListener(type: string, callback: (event: { matches: boolean }) => void) {
      if (type === 'change') listeners.delete(callback)
    },
  }
}

type FakeStyle = { setProperty: (key: string, value: string) => void; background?: string }

const attrs = new Map<string, string>()
const styleProps = new Map<string, string>()
const documentElementStyle: FakeStyle = {
  setProperty(key: string, value: string) {
    styleProps.set(key, value)
  },
}
const documentElement = {
  dataset: {} as Record<string, string>,
  classList: { contains: () => false, add() {}, remove() {} },
  style: documentElementStyle,
  setAttribute(name: string, value: string) {
    attrs.set(name, value)
  },
  getAttribute(name: string) {
    return attrs.get(name) ?? null
  },
}
const bodyStyle: FakeStyle = {
  setProperty(key: string, value: string) {
    styleProps.set(key, value)
  },
}
let appLookups = 0
const fakeDocument = {
  documentElement,
  body: { style: bodyStyle },
  getElementById() {
    appLookups += 1
    return null
  },
}

const localStorageFake = fakeStorage()
const sessionStorageFake = fakeStorage()
const media = fakeMediaQuery()
const posts: unknown[] = []
const parentWindow = {
  postMessage(message: unknown) {
    posts.push(message)
  },
}
const search = { value: '?embed=chatluna&theme=dark' }
const windowListeners = new Map<string, Set<MessageListener>>()

const windowFake = {
  location: {
    get search() {
      return search.value
    },
    origin: 'https://chatluna.test',
  },
  document: fakeDocument,
  localStorage: localStorageFake,
  sessionStorage: sessionStorageFake,
  matchMedia: () => media,
  parent: parentWindow,
  addEventListener(type: string, callback: MessageListener) {
    const set = windowListeners.get(type) ?? new Set<MessageListener>()
    set.add(callback)
    windowListeners.set(type, set)
  },
  removeEventListener(type: string, callback: MessageListener) {
    windowListeners.get(type)?.delete(callback)
  },
}

// Test fakes only: these globals stand in for jsdom so the composables see a
// browser-shaped environment. The unchecked casts are confined to this setup.
globalThis.localStorage = localStorageFake as unknown as Storage
globalThis.sessionStorage = sessionStorageFake as unknown as Storage
globalThis.document = fakeDocument as unknown as Document
globalThis.window = windowFake as unknown as Window & typeof globalThis

const { initTheme, loadTheme, reloadThemeFromStorage, useTheme } = await import('./useTheme')
const { useChatlunaEmbed } = await import('./useChatlunaEmbed')

function mountEmbedded() {
  const renderer = createRenderer<Record<string, unknown>, Record<string, unknown>>({
    patchProp() {},
    insert() {},
    remove() {},
    setText() {},
    setElementText() {},
    createElement: () => ({}),
    createText: () => ({}),
    createComment: () => ({}),
    parentNode: () => null,
    nextSibling: () => null,
  })
  const app = renderer.createApp({
    setup() {
      useChatlunaEmbed()
      return () => null
    },
  })
  app.mount({})
  return app
}

test('embed announces readiness once, applies the parent theme, and never posts a theme back', () => {
  initTheme()
  const { currentTheme, setTheme } = useTheme()
  assert.equal(currentTheme.value, 'dark', 'URL theme=dark drives the first frame')
  assert.equal(attrs.get('theme-mode'), 'dark')
  assert.equal('background' in documentElement.style, false, 'no inline documentElement background')
  assert.equal('background' in bodyStyle, false, 'no inline body background')
  assert.equal(appLookups, 0, 'embed mode must not touch the #app background')
  assert.deepEqual(localStorageFake.writes, [], 'initial theme is never persisted in embed')

  posts.length = 0
  const app = mountEmbedded()
  assert.deepEqual(posts, [{ type: 'chatluna-kb:ready' }])

  const listeners = [...(windowListeners.get('message') ?? [])]
  assert.equal(listeners.length, 1)
  for (const listener of listeners) {
    listener({
      source: parentWindow,
      data: {
        type: 'chatluna-kb:theme',
        theme: 'light',
        tokens: { '--background': '#ffffff', '--primary': '#45465e', '--evil': 'x' },
      },
    })
  }
  assert.equal(currentTheme.value, 'light')
  assert.equal(attrs.get('theme-mode'), 'light')
  assert.equal(styleProps.get('--cl-host-background'), '#ffffff')
  assert.equal(styleProps.get('--cl-host-primary'), '#45465e')
  assert.equal(styleProps.has('--cl-host-evil'), false, 'non-whitelisted tokens are dropped')
  assert.deepEqual(posts, [{ type: 'chatluna-kb:ready' }], 'child never echoes a theme')
  assert.deepEqual(localStorageFake.writes, [], 'parent theme is not saved as a user preference')

  // Login/logout re-reads preferences; in embed that must not undo the host theme.
  reloadThemeFromStorage()
  assert.equal(currentTheme.value, 'light')
  assert.equal(attrs.get('theme-mode'), 'light')

  // A system theme flip must not trigger a reverse post either.
  media.matches = true
  setTheme('system')
  for (const listener of media.listeners) listener({ matches: true })
  assert.deepEqual(posts, [{ type: 'chatluna-kb:ready' }])

  app.unmount()
  assert.equal((windowListeners.get('message') ?? new Set()).size, 0)
})

test('embed initial theme follows the URL, then prefers-color-scheme, never stored preferences', () => {
  sessionStorageFake.data.set('weknora_embed_mode', 'chatluna')
  localStorageFake.data.set('WeKnora_anon_theme', 'light')
  search.value = '?embed=chatluna'
  media.matches = true
  initTheme()
  const { currentTheme } = useTheme()
  assert.equal(currentTheme.value, 'system', 'embed default is system, not a stored light preference')
  assert.equal(attrs.get('theme-mode'), 'dark', 'system resolves through prefers-color-scheme')

  search.value = '?embed=chatluna&theme=light'
  initTheme()
  assert.equal(currentTheme.value, 'light')
  assert.equal(attrs.get('theme-mode'), 'light')

  search.value = '?embed=chatluna&theme=sepia'
  initTheme()
  assert.equal(loadTheme(), 'system', 'invalid URL theme falls back to system')
  assert.equal(currentTheme.value, 'system')
  assert.equal(attrs.get('theme-mode'), 'dark')
})

test('non-embed keeps the stored preference, persists changes and still syncs native chrome', () => {
  sessionStorageFake.data.clear()
  search.value = ''
  localStorageFake.data.set('WeKnora_anon_theme', 'light')
  assert.equal(loadTheme(), 'light')

  initTheme()
  const { currentTheme, setTheme } = useTheme()
  assert.equal(currentTheme.value, 'light')
  assert.equal(documentElement.style.background, '#eeeeee', 'non-embed still paints native chrome')

  localStorageFake.writes.length = 0
  assert.equal(setTheme('dark'), true)
  assert.deepEqual(localStorageFake.writes, ['WeKnora_anon_theme'])
  assert.equal(documentElement.style.background, '#181818')

  localStorageFake.data.delete('WeKnora_anon_theme')
  assert.equal(loadTheme(), 'light', 'no stored preference still defaults to light outside embed')
})
