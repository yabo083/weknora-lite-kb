package utils

import (
	"sort"
	"strings"
)

// supportedImportFileExtensions is the single source of truth for extensions
// accepted by every knowledge import path: direct upload, file-URL download,
// the worker's post-download re-check and data source connectors. Keeping one
// set avoids the drift that let direct upload accept xlsx while URL import
// rejected it (#2447). Locally registered parser formats are checked against
// this set by docparser's contract test to prevent advertised-but-rejected
// formats (#4598).
var supportedImportFileExtensions = map[string]struct{}{
	"pdf": {}, "txt": {}, "docx": {}, "doc": {}, "wps": {}, "epub": {},
	"docm": {}, "odt": {}, "rtf": {},
	"html": {}, "htm": {}, "mhtml": {}, "mht": {}, "md": {}, "markdown": {},
	"xmind": {},
	"png":   {}, "jpg": {}, "jpeg": {}, "gif": {},
	"bmp": {}, "tiff": {}, "webp": {},
	"csv": {}, "tsv": {}, "xlsx": {}, "xls": {}, "et": {}, "pptx": {}, "ppt": {}, "dps": {},
	"json": {}, "jsonl": {}, "ndjson": {}, "log": {},
	"xlsm": {}, "ods": {}, "pptm": {}, "odp": {},
	"mp3": {}, "wav": {}, "m4a": {}, "flac": {}, "ogg": {},
	// Source code parsed as plain text.
	"go": {}, "js": {}, "mjs": {}, "cjs": {}, "ts": {}, "tsx": {}, "jsx": {}, "py": {},
	"java": {}, "c": {}, "h": {}, "cpp": {}, "cc": {}, "hpp": {},
	"rs": {}, "cs": {}, "php": {}, "rb": {}, "kt": {}, "swift": {},
	"scala": {}, "sh": {}, "bash": {}, "zsh": {}, "sql": {}, "toml": {},
	"xml": {}, "css": {}, "scss": {}, "less": {},
	"yaml": {}, "yml": {}, "ini": {}, "conf": {}, "cfg": {},
	"dockerfile": {}, "makefile": {}, "gradle": {}, "vue": {}, "svelte": {},
	"lua": {}, "r": {}, "jl": {}, "dart": {}, "ex": {}, "exs": {},
	"erl": {}, "hs": {}, "clj": {},
}

// NormalizeImportExtension lowercases an extension and strips surrounding
// whitespace and one leading dot, so callers can pass "xlsx", ".XLSX" or a
// raw user-supplied file_type.
func NormalizeImportExtension(ext string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
}

// IsSupportedImportExtension reports whether a bare extension can be imported.
func IsSupportedImportExtension(ext string) bool {
	ext = NormalizeImportExtension(ext)
	if ext == "" {
		return false
	}
	_, ok := supportedImportFileExtensions[ext]
	return ok
}

// SupportedImportExtensions returns a sorted copy of the supported extensions.
func SupportedImportExtensions() []string {
	out := make([]string, 0, len(supportedImportFileExtensions))
	for ext := range supportedImportFileExtensions {
		out = append(out, ext)
	}
	sort.Strings(out)
	return out
}
