import assert from 'node:assert/strict'
import test from 'node:test'
import { readFileSync } from 'node:fs'

/**
 * 嵌入皮肤契约：chatluna-embed.css 必须同时覆盖浅色/暗色两个作用域，
 * 并为 TDesign 的语义令牌与父页同步过来的 --cl-host-* 令牌提供回落值。
 * 少一个令牌在视觉上是静默的（组件仍能渲染，只是颜色不跟随 ChatLuna），
 * 所以这里把清单固定下来。
 */
const css = readFileSync(new URL('./chatluna-embed.css', import.meta.url), 'utf8')

const TD_TOKENS = [
  '--td-brand-color',
  '--td-brand-color-hover',
  '--td-brand-color-active',
  '--td-brand-color-disabled',
  '--td-brand-color-focus',
  '--td-brand-color-light',
  '--td-bg-color-page',
  '--td-bg-color-container',
  '--td-bg-color-sidebar',
  '--td-bg-color-secondarycontainer',
  '--td-text-color-primary',
  '--td-text-color-secondary',
  '--td-text-color-anti',
  '--td-component-stroke',
  '--td-component-border',
  '--td-success-color',
  '--td-warning-color',
  '--td-error-color',
  '--td-radius-small',
  '--td-radius-default',
  '--td-radius-medium',
  '--td-radius-large',
  '--td-radius-extraLarge',
]

const HOST_TOKENS = [
  'background',
  'foreground',
  'card',
  'muted',
  'muted-foreground',
  'primary',
  'primary-foreground',
  'border',
  'input',
  'ring',
  'destructive',
  'status-success',
  'status-warning',
  'radius',
]

function classNameSpecificity(selector) {
  const pseudoClasses = (selector.match(/:(?!:)/g) || []).length
  const attributes = (selector.match(/\[/g) || []).length
  const classes = (selector.match(/\.[A-Za-z_-][\w-]*/g) || []).length
  return pseudoClasses + attributes + classes
}

test('scopes the skin to the chatluna embed root in both themes', () => {
  assert.match(css, /:root:root\[data-embed="chatluna"\]\s*\{/)
  assert.match(css, /:root:root\[data-embed="chatluna"\]\[theme-mode="dark"\]\s*\{/)
})

test('embed scopes outrank the global :root:root theme tokens', () => {
  const light = css.match(/(:root:root\[data-embed="chatluna"\])\s*\{/)?.[1]
  const dark = css.match(/(:root:root\[data-embed="chatluna"\]\[theme-mode="dark"\])\s*\{/)?.[1]
  assert.ok(light, 'light embed scope selector missing')
  assert.ok(dark, 'dark embed scope selector missing')
  assert.ok(
    classNameSpecificity(light) > classNameSpecificity(':root:root'),
    `${light} must outrank :root:root`,
  )
  assert.ok(
    classNameSpecificity(dark) > classNameSpecificity(':root:root[theme-mode="dark"]'),
    `${dark} must outrank :root:root[theme-mode="dark"]`,
  )
})

test('overrides every TDesign semantic token', () => {
  for (const token of TD_TOKENS) {
    assert.ok(
      new RegExp(`${token.replace(/[-]/g, '\\-')}\\s*:`).test(css),
      `missing ${token}`,
    )
  }
})

test('every host bridge token has a built-in fallback', () => {
  for (const token of HOST_TOKENS) {
    assert.ok(
      css.includes(`var(--cl-host-${token},`),
      `missing fallback for --cl-host-${token}`,
    )
  }
})

test('keeps the brand green ramp out of the embed skin', () => {
  assert.doesNotMatch(css, /#07c05f|#06b04d|#00a870|rgba\(\s*7\s*,\s*192\s*,\s*95\s*,/i)
})
