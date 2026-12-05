import assert from 'node:assert/strict'
import test from 'node:test'

import {
  compareParserEngines,
  groupParserEngines,
  parserEngineDescOverrideKey,
  parserEngineFormatTags,
  parserEngineIcon,
  parserEngineNameOverrideKey,
  type ParserEngineSummary,
} from './parserEngineDisplay'

const BUILTIN: ParserEngineSummary = {
  Name: 'builtin',
  FileTypes: ['docx', 'doc', 'pdf', 'md', 'xlsx', 'pptx', 'epub', 'html', 'htm', 'jpg', 'mp3'],
  Available: true,
}

const ANYDOC: ParserEngineSummary = {
  Name: 'anydoc',
  FileTypes: ['doc', 'docx', 'wps', 'xls', 'et', 'xlsx', 'ppt', 'dps', 'pptx', 'pdf', 'epub', 'csv'],
  Available: true,
}

const SIMPLE: ParserEngineSummary = {
  Name: 'simple',
  FileTypes: ['md', 'txt', 'csv', 'json', 'png', 'mp3'],
  Available: true,
}

const MINERU_CLOUD: ParserEngineSummary = {
  Name: 'mineru_cloud',
  FileTypes: ['pdf', 'jpg', 'docx'],
  Available: false,
  UnavailableReason: 'MinerU API Key not configured',
}

const PADDLE_CLOUD: ParserEngineSummary = {
  Name: 'paddleocr_vl_cloud',
  FileTypes: ['pdf'],
  Available: false,
}

test('ready engines land in the primary group, unconfigured ones in the secondary group', () => {
  const { primary, secondary } = groupParserEngines(
    [BUILTIN, ANYDOC, SIMPLE, MINERU_CLOUD, PADDLE_CLOUD],
    false,
  )
  assert.deepEqual(primary.map((e) => e.Name), ['builtin', 'simple', 'anydoc'])
  assert.deepEqual(secondary.map((e) => e.Name), ['mineru_cloud', 'paddleocr_vl_cloud'])
})

test('an engine moving to Available=true leaves the collapsed group on its own', () => {
  const unavailable = groupParserEngines([MINERU_CLOUD], false)
  assert.equal(unavailable.primary.length, 0)
  assert.equal(unavailable.secondary.length, 1)

  const available = groupParserEngines([{ ...MINERU_CLOUD, Available: true }], false)
  assert.deepEqual(available.primary.map((e) => e.Name), ['mineru_cloud'])
  assert.equal(available.secondary.length, 0)
})

test('KB-only builds lead with the in-process engines instead of the Python builtin', () => {
  const engines = [BUILTIN, SIMPLE, ANYDOC]
  const kbOnly = groupParserEngines(engines, true)
  assert.deepEqual(kbOnly.primary.map((e) => e.Name), ['simple', 'anydoc', 'builtin'])

  // A KB-only backend that omits Available still treats in-process engines as ready.
  const legacy = groupParserEngines(
    [
      { Name: 'builtin', Available: true },
      { Name: 'simple' },
      { Name: 'anydoc' },
    ],
    true,
  )
  assert.deepEqual(legacy.primary.map((e) => e.Name), ['simple', 'anydoc', 'builtin'])
})

test('an unreachable in-process engine still falls back to the secondary group in KB-only builds', () => {
  const { primary, secondary } = groupParserEngines(
    [{ Name: 'anydoc', Available: false }, { Name: 'builtin', Available: true }],
    true,
  )
  assert.deepEqual(primary.map((e) => e.Name), ['builtin'])
  assert.deepEqual(secondary.map((e) => e.Name), ['anydoc'])
})

test('compareParserEngines ranks unknown engines after the known set', () => {
  const sorted = [
    { Name: 'zzz_custom' },
    { Name: 'mineru' },
    { Name: 'builtin' },
  ].sort((a, b) => compareParserEngines(a, b, false))
  assert.deepEqual(sorted.map((e) => e.Name), ['builtin', 'mineru', 'zzz_custom'])
})

test('format chips summarize extensions in a stable, human order', () => {
  const builtin = parserEngineFormatTags(BUILTIN.FileTypes)
  assert.deepEqual(builtin.tags, ['pdf', 'word', 'excel', 'ppt', 'epub'])
  // html, web, code, image, audio did not fit.
  assert.equal(builtin.remaining, 5)

  const anydoc = parserEngineFormatTags(ANYDOC.FileTypes)
  assert.deepEqual(anydoc.tags, ['pdf', 'word', 'excel', 'ppt', 'wps'])
})

test('format chips derive a web-page tag from HTML-family extensions', () => {
  const { tags } = parserEngineFormatTags(['html', 'mhtml', 'md', 'txt', 'json'])
  assert.deepEqual(tags, ['html', 'web', 'code'])
})

test('format chips handle empty and unknown metadata without inventing formats', () => {
  assert.deepEqual(parserEngineFormatTags(undefined), { tags: [], remaining: 0 })
  assert.deepEqual(parserEngineFormatTags(['weird_ext']), { tags: [], remaining: 0 })
})

test('icon kinds follow the engine role, not its color', () => {
  assert.equal(parserEngineIcon('builtin'), 'local')
  assert.equal(parserEngineIcon('simple'), 'local')
  assert.equal(parserEngineIcon('anydoc'), 'office')
  assert.equal(parserEngineIcon('markitdown'), 'web')
  assert.equal(parserEngineIcon('weknoracloud'), 'cloud')
  assert.equal(parserEngineIcon('mineru'), 'vision')
  assert.equal(parserEngineIcon('paddleocr_vl_cloud'), 'cloud')
  assert.equal(parserEngineIcon('unknown'), 'local')
})

test('KB-only name overrides never rename the Python DocReader to built-in', () => {
  assert.equal(parserEngineNameOverrideKey('builtin', false), undefined)
  assert.equal(parserEngineNameOverrideKey('builtin', true), 'settings.parser.engineNames.builtinKbOnly')
  assert.equal(parserEngineNameOverrideKey('simple', true), 'settings.parser.engineNames.simpleKbOnly')
  assert.equal(parserEngineNameOverrideKey('anydoc', true), 'settings.parser.engineNames.anydocKbOnly')
  assert.equal(parserEngineNameOverrideKey('mineru', true), undefined)
  assert.equal(parserEngineDescOverrideKey('builtin', true), 'settings.parser.engineDescriptions.builtinKbOnly')
})
