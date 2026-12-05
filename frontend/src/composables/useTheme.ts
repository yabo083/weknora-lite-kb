import { ref } from 'vue'
import { isChatlunaEmbed } from '../utils/embedMode'
import {
  loadPreference,
  savePreference,
  migratePreferencesIntoUser,
} from './preferenceStorage'

export type ThemeMode = 'light' | 'dark' | 'system'

const THEME_KEY = 'theme'

/** URL ?theme=dark|light：宿主给出的首帧色系提示（只在嵌入模式使用）。 */
function urlTheme(): 'light' | 'dark' | null {
  if (typeof window === 'undefined') return null
  try {
    const value = new URLSearchParams(window.location.search).get('theme')
    return value === 'light' || value === 'dark' ? value : null
  } catch {
    return null
  }
}

export function loadTheme(): ThemeMode {
  // 嵌入模式没有自己的主题偏好：父页是唯一真源，绝不把默认 light 当用户偏好。
  // 首帧优先用 URL 提示，否则跟随系统，等父页 chatluna-kb:theme 消息接管。
  if (isChatlunaEmbed()) return urlTheme() ?? 'system'
  const v = loadPreference(THEME_KEY)
  if (v === 'light' || v === 'dark' || v === 'system') return v
  return 'light'
}

// Shared reactive state across all consumers
const currentTheme = ref<ThemeMode>(loadTheme())

let lastEffective: 'light' | 'dark' | null = null

function getSystemTheme(): 'light' | 'dark' {
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

/** Wails：与原生窗口底色 / 系统深浅色一致，减轻 Ctrl+R 整窗白闪（浅色与 --td-bg-color-page #eee 对齐） */
function syncWailsNativeChrome(effective: 'light' | 'dark') {
  const bg = effective === 'dark' ? '#181818' : '#eeeeee'
  document.documentElement.style.background = bg
  document.documentElement.style.minHeight = '100%'
  document.documentElement.style.colorScheme = effective === 'dark' ? 'dark' : 'light'
  if (document.body) {
    document.body.style.background = bg
    document.body.style.minHeight = '100%'
  }
  const appEl = document.getElementById('app')
  if (appEl) {
    appEl.style.background = bg
    appEl.style.minHeight = '100%'
  }
  const w = (window as unknown as {
    runtime?: {
      WindowSetDarkTheme?: () => void
      WindowSetLightTheme?: () => void
      WindowSetBackgroundColour?: (r: number, g: number, b: number, a: number) => void
    }
  }).runtime
  if (!w?.WindowSetBackgroundColour) return
  try {
    if (effective === 'dark') {
      w.WindowSetDarkTheme?.()
      w.WindowSetBackgroundColour(24, 24, 24, 255)
    } else {
      w.WindowSetLightTheme?.()
      w.WindowSetBackgroundColour(238, 238, 238, 255)
    }
  } catch {
    /* 非桌面壳或未注入 runtime */
  }
}

function applyTheme(mode: ThemeMode) {
  const effective = mode === 'system' ? getSystemTheme() : mode
  if (lastEffective === effective) return
  lastEffective = effective
  document.documentElement.setAttribute('theme-mode', effective)
  // 嵌入模式由 chatluna-embed.css 的 --cl-host-* 控制背景；写内联样式会压过
  // 父页令牌并造成首帧白闪，绝不能落到 documentElement/body/#app 上。
  // index.html 的早期防闪脚本可能已写入旧颜色，这里一次性清掉。
  if (isChatlunaEmbed()) {
    for (const el of [document.documentElement, document.body]) {
      if (!el) continue
      if (typeof el.style?.removeProperty === 'function') {
        el.style.removeProperty('background')
        el.style.removeProperty('background-color')
      }
    }
    return
  }
  syncWailsNativeChrome(effective)
}

export function useTheme() {
  function setTheme(mode: ThemeMode): boolean {
    if (mode !== 'light' && mode !== 'dark' && mode !== 'system') return false
    currentTheme.value = mode
    // 嵌入模式：父页推来的主题只作用于当前文档，不写用户持久化偏好。
    if (!isChatlunaEmbed()) savePreference(THEME_KEY, mode)
    applyTheme(mode)
    return true
  }

  return { currentTheme, setTheme }
}

/** Call once in main.ts to initialise theme and listen for OS changes. */
export function initTheme() {
  currentTheme.value = loadTheme()
  applyTheme(currentTheme.value)

  // React to OS theme changes when user chose "system"
  window.matchMedia('(prefers-color-scheme: dark)').addEventListener('change', () => {
    if (currentTheme.value === 'system') {
      applyTheme('system')
    }
  })
}

/** Re-read preferences from storage (call after login / logout). */
export function reloadThemeFromStorage() {
  // 嵌入模式没有可载入的用户偏好：父页是唯一主题真源，登录/登出不能把已下发的主题打回 URL/系统默认。
  if (isChatlunaEmbed()) return
  migratePreferencesIntoUser()
  currentTheme.value = loadTheme()
  applyTheme(currentTheme.value)
}
