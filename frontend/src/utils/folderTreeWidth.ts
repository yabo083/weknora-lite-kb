// Width preference for the knowledge-base folder tree. The tree is a rail next
// to the document pane, so its upper bound also has to leave that pane usable
// on narrow windows.

export const FOLDER_TREE_WIDTH_STORAGE_KEY = 'weknora_folder_tree_width'
export const FOLDER_TREE_DEFAULT_WIDTH = 220
export const FOLDER_TREE_MIN_WIDTH = 160
export const FOLDER_TREE_MAX_WIDTH = 480

/** The slice of Storage this module needs; tests pass plain objects. */
export type FolderTreeWidthStorage = Pick<Storage, 'getItem' | 'setItem'>

// Accessing localStorage itself can throw (privacy modes, sandboxed frames),
// not just its methods.
const defaultStorage = (): FolderTreeWidthStorage | null => {
  try {
    return typeof localStorage === 'undefined' ? null : localStorage
  } catch {
    return null
  }
}

/**
 * The widest the tree may be for a given content width. The document pane keeps
 * at least 55% of the space, while the tree never grows past 480px and never
 * becomes narrower than its 220px default.
 */
export const folderTreeMaxWidth = (mainWidth: number): number => {
  if (!Number.isFinite(mainWidth) || mainWidth <= 0) return FOLDER_TREE_DEFAULT_WIDTH
  return Math.max(
    FOLDER_TREE_DEFAULT_WIDTH,
    Math.min(FOLDER_TREE_MAX_WIDTH, Math.floor(mainWidth * 0.45)),
  )
}

/** Clamp a width into [160, min(480, maxWidth)], falling back to the default. */
export const clampFolderTreeWidth = (
  width: number,
  maxWidth: number = FOLDER_TREE_MAX_WIDTH,
): number => {
  const finiteMax = Number.isFinite(maxWidth) ? Math.floor(maxWidth) : FOLDER_TREE_MAX_WIDTH
  const upper = Math.max(
    FOLDER_TREE_MIN_WIDTH,
    Math.min(FOLDER_TREE_MAX_WIDTH, finiteMax),
  )
  const value = Number.isFinite(width) ? Math.round(width) : FOLDER_TREE_DEFAULT_WIDTH
  return Math.max(FOLDER_TREE_MIN_WIDTH, Math.min(upper, value))
}

const parseStoredWidth = (raw: string | null): number => {
  if (raw === null || raw.trim() === '') return FOLDER_TREE_DEFAULT_WIDTH
  const value = Number(raw)
  if (!Number.isFinite(value)) return FOLDER_TREE_DEFAULT_WIDTH
  return clampFolderTreeWidth(value)
}

export const readStoredFolderTreeWidth = (
  storage: FolderTreeWidthStorage | null = defaultStorage(),
): number => {
  try {
    return parseStoredWidth(storage?.getItem(FOLDER_TREE_WIDTH_STORAGE_KEY) ?? null)
  } catch {
    // Private mode / blocked storage: keep the default instead of failing render.
    return FOLDER_TREE_DEFAULT_WIDTH
  }
}

export const writeStoredFolderTreeWidth = (
  width: number,
  storage: FolderTreeWidthStorage | null = defaultStorage(),
): void => {
  try {
    storage?.setItem(
      FOLDER_TREE_WIDTH_STORAGE_KEY,
      String(clampFolderTreeWidth(width)),
    )
  } catch {
    // A missing preference must not break navigation.
  }
}
