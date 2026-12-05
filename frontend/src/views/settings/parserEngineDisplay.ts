/**
 * Pure presentation helpers for the parser-engine settings screen.
 *
 * The component owns i18n and drawer state; everything that decides *where*
 * an engine is listed and *what* it supports lives here so it can be unit
 * tested without mounting Vue.
 */

export interface ParserEngineSummary {
  Name: string
  Description?: string
  FileTypes?: string[]
  Available?: boolean
  UnavailableReason?: string
}

export type ParserEngineIconKind = 'local' | 'office' | 'cloud' | 'vision' | 'web'

const ICON_BY_ENGINE: Record<string, ParserEngineIconKind> = {
  builtin: 'local',
  simple: 'local',
  anydoc: 'office',
  markitdown: 'web',
  weknoracloud: 'cloud',
  mineru: 'vision',
  mineru_cloud: 'cloud',
  paddleocr_vl: 'vision',
  paddleocr_vl_cloud: 'cloud',
}

export function parserEngineIcon(name: string): ParserEngineIconKind {
  return ICON_BY_ENGINE[name] ?? 'local'
}

/**
 * Display order of the supported-format chips. Grouped PDF → Office → web →
 * code → media so a dense engine (builtin) reads as a capability summary
 * rather than a dump of extensions.
 */
export const FORMAT_TAG_ORDER = [
  'pdf',
  'word',
  'excel',
  'ppt',
  'wps',
  'epub',
  'html',
  'web',
  'code',
  'csv',
  'image',
  'audio',
] as const

export type ParserFormatTag = (typeof FORMAT_TAG_ORDER)[number]

/** One extension maps to at most one chip; `web` is derived from HTML below. */
const EXTENSION_TAGS: Record<string, ParserFormatTag> = {
  pdf: 'pdf',
  doc: 'word',
  docx: 'word',
  docm: 'word',
  odt: 'word',
  rtf: 'word',
  wps: 'wps',
  xls: 'excel',
  xlsx: 'excel',
  xlsm: 'excel',
  et: 'excel',
  ods: 'excel',
  ppt: 'ppt',
  pptx: 'ppt',
  pptm: 'ppt',
  dps: 'ppt',
  odp: 'ppt',
  epub: 'epub',
  html: 'html',
  htm: 'html',
  mhtml: 'html',
  md: 'code',
  markdown: 'code',
  txt: 'code',
  json: 'code',
  csv: 'csv',
  jpg: 'image',
  jpeg: 'image',
  png: 'image',
  gif: 'image',
  bmp: 'image',
  tiff: 'image',
  webp: 'image',
  svg: 'image',
  mp3: 'audio',
  wav: 'audio',
  m4a: 'audio',
  flac: 'audio',
  ogg: 'audio',
}

const HTML_EXTENSIONS: Record<string, true> = { html: true, htm: true, mhtml: true }

export interface ParserFormatTagSummary {
  tags: ParserFormatTag[]
  /** Chips that did not fit in `maxTags`. */
  remaining: number
}

/**
 * Collapse raw extensions into a short, ordered set of format chips. Looks at
 * the whole extension list before truncating, so an engine that supports one
 * exotic format still shows it as a remainder count instead of vanishing.
 */
export function parserEngineFormatTags(
  fileTypes: string[] | undefined,
  maxTags = 5,
): ParserFormatTagSummary {
  const present = new Set<ParserFormatTag>()
  let hasHtml = false

  for (const raw of fileTypes ?? []) {
    const ext = String(raw).trim().toLowerCase().replace(/^\./, '')
    if (!ext) continue
    if (HTML_EXTENSIONS[ext]) hasHtml = true
    const tag = EXTENSION_TAGS[ext]
    if (tag) present.add(tag)
  }
  // A web-page importer (HTML/MHTML) is worth calling out separately from the
  // generic "HTML" chip: the former means "can fetch a page", not just a file.
  if (hasHtml) present.add('web')

  const ordered = FORMAT_TAG_ORDER.filter((tag) => present.has(tag))
  const limit = Math.max(1, maxTags)
  return {
    tags: ordered.slice(0, limit),
    remaining: Math.max(0, ordered.length - limit),
  }
}

const STANDARD_ORDER: Record<string, number> = {
  builtin: 0,
  weknoracloud: 1,
  simple: 2,
  anydoc: 3,
  markitdown: 4,
  mineru: 5,
  mineru_cloud: 6,
  paddleocr_vl: 7,
  paddleocr_vl_cloud: 8,
}

/**
 * KB-only deployments ship without the Python DocReader as a hard dependency:
 * the in-process simple/anydoc engines are the real "built-in" path and must
 * lead the list, while `builtin` (the standalone Python service) is optional.
 */
const KB_ONLY_ORDER: Record<string, number> = {
  simple: 0,
  anydoc: 1,
  builtin: 2,
  weknoracloud: 3,
  markitdown: 4,
  mineru: 5,
  mineru_cloud: 6,
  paddleocr_vl: 7,
  paddleocr_vl_cloud: 8,
}

const KB_ONLY_LOCAL_ENGINES: Record<string, true> = { simple: true, anydoc: true }

export function compareParserEngines(
  a: ParserEngineSummary,
  b: ParserEngineSummary,
  kbOnly: boolean,
): number {
  const order = kbOnly ? KB_ONLY_ORDER : STANDARD_ORDER
  const oa = order[a.Name] ?? 100
  const ob = order[b.Name] ?? 100
  if (oa !== ob) return oa - ob
  return a.Name.localeCompare(b.Name)
}

/**
 * Ready engines stay in the always-visible primary section; everything else
 * (unconfigured or unreachable externals) is collapsed by default. In KB-only
 * builds the in-process engines count as ready even if an older backend omits
 * `Available`, because there is nothing to configure.
 */
export function isParserEngineReady(engine: ParserEngineSummary, kbOnly: boolean): boolean {
  if (engine.Available === true) return true
  if (kbOnly && KB_ONLY_LOCAL_ENGINES[engine.Name]) return engine.Available !== false
  return false
}

export interface ParserEngineGroups<T extends ParserEngineSummary = ParserEngineSummary> {
  primary: T[]
  secondary: T[]
}

export function groupParserEngines<T extends ParserEngineSummary>(
  engines: readonly T[],
  kbOnly: boolean,
): ParserEngineGroups<T> {
  const primary: T[] = []
  const secondary: T[] = []
  for (const engine of engines) {
    if (isParserEngineReady(engine, kbOnly)) primary.push(engine)
    else secondary.push(engine)
  }
  primary.sort((a, b) => compareParserEngines(a, b, kbOnly))
  secondary.sort((a, b) => compareParserEngines(a, b, kbOnly))
  return { primary, secondary }
}

/**
 * KB-only builds must not present the Python DocReader as "built-in"; only the
 * in-process engines may use that word. Returns the i18n key that overrides
 * the generic `kbSettings.parser.engines.<name>.name` label.
 */
const KB_ONLY_NAME_KEYS: Record<string, string> = {
  builtin: 'settings.parser.engineNames.builtinKbOnly',
  simple: 'settings.parser.engineNames.simpleKbOnly',
  anydoc: 'settings.parser.engineNames.anydocKbOnly',
}

export function parserEngineNameOverrideKey(name: string, kbOnly: boolean): string | undefined {
  return kbOnly ? KB_ONLY_NAME_KEYS[name] : undefined
}

const KB_ONLY_DESC_KEYS: Record<string, string> = {
  builtin: 'settings.parser.engineDescriptions.builtinKbOnly',
}

export function parserEngineDescOverrideKey(name: string, kbOnly: boolean): string | undefined {
  return kbOnly ? KB_ONLY_DESC_KEYS[name] : undefined
}
