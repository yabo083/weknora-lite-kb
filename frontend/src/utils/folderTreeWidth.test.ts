import assert from 'node:assert/strict'
import test from 'node:test'

import {
  FOLDER_TREE_DEFAULT_WIDTH,
  FOLDER_TREE_MAX_WIDTH,
  FOLDER_TREE_MIN_WIDTH,
  FOLDER_TREE_WIDTH_STORAGE_KEY,
  clampFolderTreeWidth,
  folderTreeMaxWidth,
  readStoredFolderTreeWidth,
  writeStoredFolderTreeWidth,
  type FolderTreeWidthStorage,
} from './folderTreeWidth.ts'

const memoryStorage = (initial: Record<string, string> = {}) => {
  const values = new Map(Object.entries(initial))
  const storage: FolderTreeWidthStorage & { values: Map<string, string> } = {
    values,
    getItem: (key) => values.get(key) ?? null,
    setItem: (key, value) => { values.set(key, value) },
  }
  return storage
}

test('widths clamp to the fixed bounds', () => {
  assert.equal(clampFolderTreeWidth(100), FOLDER_TREE_MIN_WIDTH)
  assert.equal(clampFolderTreeWidth(220), 220)
  assert.equal(clampFolderTreeWidth(900), FOLDER_TREE_MAX_WIDTH)
  assert.equal(clampFolderTreeWidth(Number.NaN), FOLDER_TREE_DEFAULT_WIDTH)
  assert.equal(clampFolderTreeWidth(300.6), 301)
})

test('the max shrinks with the container but never below the default', () => {
  assert.equal(folderTreeMaxWidth(0), FOLDER_TREE_DEFAULT_WIDTH)
  assert.equal(folderTreeMaxWidth(Number.POSITIVE_INFINITY), FOLDER_TREE_DEFAULT_WIDTH)
  // Narrow windows stack the tree (100% width) instead of squeezing the pane.
  assert.equal(folderTreeMaxWidth(400), FOLDER_TREE_DEFAULT_WIDTH)
  assert.equal(folderTreeMaxWidth(800), 360)
  assert.equal(folderTreeMaxWidth(1000), 450)
  assert.equal(folderTreeMaxWidth(1200), FOLDER_TREE_MAX_WIDTH)
})

test('a narrow container clamps an existing preference down', () => {
  const narrow = folderTreeMaxWidth(400)
  assert.equal(clampFolderTreeWidth(400, narrow), FOLDER_TREE_DEFAULT_WIDTH)
  assert.equal(clampFolderTreeWidth(160, narrow), 160)
  assert.equal(clampFolderTreeWidth(120, narrow), FOLDER_TREE_MIN_WIDTH)
})

test('a stored width is restored and clamped', () => {
  assert.equal(readStoredFolderTreeWidth(memoryStorage()), FOLDER_TREE_DEFAULT_WIDTH)
  assert.equal(readStoredFolderTreeWidth(memoryStorage({ [FOLDER_TREE_WIDTH_STORAGE_KEY]: '300' })), 300)
  assert.equal(readStoredFolderTreeWidth(memoryStorage({ [FOLDER_TREE_WIDTH_STORAGE_KEY]: '9999' })), FOLDER_TREE_MAX_WIDTH)
  assert.equal(readStoredFolderTreeWidth(memoryStorage({ [FOLDER_TREE_WIDTH_STORAGE_KEY]: '-10' })), FOLDER_TREE_MIN_WIDTH)
})

test('invalid stored values fall back to the default', () => {
  for (const raw of ['', '   ', 'not-a-number', 'NaN', 'null', 'undefined']) {
    assert.equal(
      readStoredFolderTreeWidth(memoryStorage({ [FOLDER_TREE_WIDTH_STORAGE_KEY]: raw })),
      FOLDER_TREE_DEFAULT_WIDTH,
      raw,
    )
  }
})

test('privacy-mode storage exceptions never escape', () => {
  const throwingGet: FolderTreeWidthStorage = {
    getItem: () => { throw new DOMException('Storage access denied', 'SecurityError') },
    setItem: () => {},
  }
  assert.equal(readStoredFolderTreeWidth(throwingGet), FOLDER_TREE_DEFAULT_WIDTH)

  const throwingSet: FolderTreeWidthStorage = {
    getItem: () => null,
    setItem: () => { throw new DOMException('Storage access denied', 'SecurityError') },
  }
  assert.doesNotThrow(() => writeStoredFolderTreeWidth(300, throwingSet))

  // Even resolving localStorage can throw in a sandboxed/private context.
  const descriptor = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  Object.defineProperty(globalThis, 'localStorage', {
    configurable: true,
    get() { throw new DOMException('Storage access denied', 'SecurityError') },
  })
  try {
    assert.equal(readStoredFolderTreeWidth(), FOLDER_TREE_DEFAULT_WIDTH)
    assert.doesNotThrow(() => writeStoredFolderTreeWidth(300))
  } finally {
    if (descriptor) Object.defineProperty(globalThis, 'localStorage', descriptor)
    else Reflect.deleteProperty(globalThis, 'localStorage')
  }
})

test('persisting stores a clamped, rounded width under the fixed key', () => {
  const storage = memoryStorage()
  writeStoredFolderTreeWidth(321.4, storage)
  assert.equal(storage.values.get(FOLDER_TREE_WIDTH_STORAGE_KEY), '321')

  writeStoredFolderTreeWidth(5000, storage)
  assert.equal(storage.values.get(FOLDER_TREE_WIDTH_STORAGE_KEY), '480')

  writeStoredFolderTreeWidth(10, storage)
  assert.equal(storage.values.get(FOLDER_TREE_WIDTH_STORAGE_KEY), '160')
})

test('double-click reset restores the default within the current bound', () => {
  const wideReset = clampFolderTreeWidth(FOLDER_TREE_DEFAULT_WIDTH, folderTreeMaxWidth(1600))
  assert.equal(wideReset, FOLDER_TREE_DEFAULT_WIDTH)
  const narrowReset = clampFolderTreeWidth(FOLDER_TREE_DEFAULT_WIDTH, folderTreeMaxWidth(400))
  assert.equal(narrowReset, FOLDER_TREE_DEFAULT_WIDTH)
})
