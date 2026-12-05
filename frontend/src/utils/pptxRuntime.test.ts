import assert from 'node:assert/strict'
import test from 'node:test'
import { loadConfigFromFile } from 'vite'
import { build } from 'esbuild'
import { fileURLToPath } from 'node:url'

function isNamedAlias(a: unknown): a is { find: string; replacement: string } {
  if (typeof a !== 'object' || a === null) return false
  if (!('find' in a) || typeof a.find !== 'string') return false
  if (!('replacement' in a) || typeof a.replacement !== 'string') return false
  return true
}

test('PPTX preview bundles the ESM renderer with one shared Vue runtime', async () => {
  const root = fileURLToPath(new URL('../../', import.meta.url))
  const loaded = await loadConfigFromFile({ command: 'serve', mode: 'development' }, `${root}vite.config.ts`)
  // vite.config.ts uses the array form (exact-match entries for KB-only builds);
  // normalize both shapes and skip regex `find` entries when reading by name.
  const raw = loaded!.config.resolve!.alias
  const aliases: Record<string, string> = Array.isArray(raw)
    ? Object.fromEntries(
        raw.filter(isNamedAlias).map((a) => [a.find, a.replacement]),
      )
    : (raw as Record<string, string>)
  const entry = aliases['@vue-office/pptx']
  assert.match(entry, /\/v3\/vue-office-pptx\.mjs$/)
  const result = await build({
    stdin: { contents: `export { createApp } from 'vue'; export { default as Pptx } from ${JSON.stringify(entry)}`,
      resolveDir: root },
    bundle: true, write: false, metafile: true, format: 'esm', platform: 'browser',
  })
  // Mixing require('vue') from the UMD renderer with the app's ESM import
  // previously detached template refs and threw during the mounted hook.
  const inputs = Object.keys(result.metafile!.inputs)
  assert.equal(inputs.filter(path => path.includes('@vue/runtime-core/dist/')).length, 1)
  assert.ok(!inputs.some(path => /vue\/(?:index\.js|dist\/vue\.cjs)/.test(path)))
})
