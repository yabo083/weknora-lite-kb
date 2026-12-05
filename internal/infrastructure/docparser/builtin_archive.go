package docparser

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"golang.org/x/net/html/charset"
)

// The built-in converters below run in this process on uploaded bytes, so every
// one of them needs a ceiling: an archive entry, the whole extraction, and the
// Markdown handed downstream. The limits match the ones the parse-API result
// path already applies to comparable artifacts, so a document is not refused
// here for a size the remote engines accept.
const (
	// builtinMaxInputBytes bounds one uploaded document for the local
	// converters. PDF and image readers keep their own bounds.
	builtinMaxInputBytes = 64 << 20

	// builtinMaxEntryBytes rejects a single decompressed archive entry.
	builtinMaxEntryBytes = 32 << 20

	// builtinMaxExtractBytes bounds everything read out of one archive.
	builtinMaxExtractBytes = 64 << 20

	// builtinMaxArchiveEntries bounds the central directory walk.
	builtinMaxArchiveEntries = 2000

	// builtinMaxMarkdownBytes bounds a converted document.
	builtinMaxMarkdownBytes = 20 << 20

	// builtinMaxHTMLBytes bounds an HTML/HTM page conversion.
	builtinMaxHTMLBytes = 10 << 20

	// builtinMaxTextBlockBytes bounds one log/source file before fencing.
	builtinMaxTextBlockBytes = 2 << 20

	// builtinMaxImageBytes and builtinMaxImagesTotalBytes bound one embedded
	// image and all of them together, because they are held in memory at once.
	builtinMaxImageBytes        = 1 << 20
	builtinMaxImagesTotalBytes  = 10 << 20
	builtinMaxEmbeddedImageRefs = 20

	// builtinMaxOCRChars bounds the OCR text appended to a standalone image.
	builtinMaxOCRChars = 20000

	// builtinMaxJSONLLines bounds one JSON Lines preview.
	builtinMaxJSONLLines = 2000

	// builtinMaxMHTMLParts bounds the MIME part walk.
	builtinMaxMHTMLParts = 1000

	// builtinMaxTableRows bounds rows materialized from a TSV or ODF table.
	builtinMaxTableRows = 10000

	// builtinMaxTableCellBytes bounds one table cell before escaping it.
	builtinMaxTableCellBytes = 64 << 10
)

const (
	builtinTruncationMarker     = "\n\n[... content truncated ...]"
	builtinOCRTruncationMarker  = "\n\n[... OCR text truncated ...]"
	builtinSourceTruncatedMarks = "\n... [truncated]"
)

var (
	// errBuiltinInputTooLarge marks an upload over builtinMaxInputBytes.
	errBuiltinInputTooLarge = errors.New("document exceeds the local parser input limit")

	// errBuiltinArchiveBudget marks an archive over its entry count, per-entry
	// or total extraction budget.
	errBuiltinArchiveBudget = errors.New("archive exceeds the local parser budget")
)

// builtinTextBuffer accumulates Markdown up to a byte ceiling. The truncation
// marker is reserved inside the ceiling so a truncated result is never larger
// than the limit it reports.
type builtinTextBuffer struct {
	b         strings.Builder
	limit     int
	marker    string
	truncated bool
}

func newBuiltinTextBuffer(limit int, marker string) *builtinTextBuffer {
	if limit <= 0 {
		limit = builtinMaxMarkdownBytes
	}
	if len(marker) >= limit {
		marker = ""
	}
	return &builtinTextBuffer{limit: limit, marker: marker}
}

func (w *builtinTextBuffer) WriteString(s string) {
	if s == "" || w.truncated {
		return
	}
	remaining := w.limit - len(w.marker) - w.b.Len()
	if remaining <= 0 {
		w.truncated = true
		return
	}
	if len(s) > remaining {
		s = truncateUTF8(s, remaining)
		w.truncated = true
	}
	w.b.WriteString(s)
}

func (w *builtinTextBuffer) Len() int { return w.b.Len() }

func (w *builtinTextBuffer) Truncated() bool { return w.truncated }

// String returns the accumulated text plus the marker when content was cut.
func (w *builtinTextBuffer) String() string {
	if !w.truncated {
		return w.b.String()
	}
	return w.b.String() + w.marker
}

// builtinInputData validates the upload size and drops a UTF-8 byte order mark
// that some editors put in front of text formats. The BOM is only trimmed for
// the formats handled here; the plain text reader keeps its bytes byte-exact so
// source locators still line up.
func builtinInputData(req *types.ReadRequest) ([]byte, error) {
	if req == nil {
		return nil, errors.New("local parser: nil request")
	}
	if int64(len(req.FileContent)) > builtinMaxInputBytes {
		return nil, fmt.Errorf("%w: %d bytes", errBuiltinInputTooLarge, len(req.FileContent))
	}
	return bytes.TrimPrefix(req.FileContent, []byte("\xef\xbb\xbf")), nil
}

// builtinXMLDecoder parses an archive XML part leniently and honors declared
// legacy charsets, which ODF and EPUB documents occasionally carry.
func builtinXMLDecoder(source io.Reader) *xml.Decoder {
	dec := xml.NewDecoder(source)
	dec.Strict = false
	dec.CharsetReader = func(label string, input io.Reader) (io.Reader, error) {
		return charset.NewReaderLabel(label, input)
	}
	return dec
}

// builtinArchive reads entries from one uploaded ZIP under a shared budget.
type builtinArchive struct {
	zr        *zip.Reader
	byName    map[string]*zip.File
	remaining int64
}

func openBuiltinArchive(data []byte) (*builtinArchive, error) {
	if int64(len(data)) > builtinMaxInputBytes {
		return nil, fmt.Errorf("%w: %d bytes", errBuiltinInputTooLarge, len(data))
	}
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, fmt.Errorf("read archive: %w", err)
	}
	if len(zr.File) > builtinMaxArchiveEntries {
		return nil, fmt.Errorf("%w: %d entries", errBuiltinArchiveBudget, len(zr.File))
	}
	a := &builtinArchive{
		zr:        zr,
		byName:    make(map[string]*zip.File, len(zr.File)),
		remaining: builtinMaxExtractBytes,
	}
	for _, f := range zr.File {
		name := builtinZipName(f.Name)
		if name == "" || strings.HasSuffix(f.Name, "/") {
			continue
		}
		if _, exists := a.byName[name]; !exists {
			a.byName[name] = f
		}
	}
	return a, nil
}

// builtinZipName normalizes an archive entry or ODF/EPUB href so a reference
// cannot escape the archive namespace.
func builtinZipName(name string) string {
	name = strings.ReplaceAll(strings.TrimSpace(name), `\`, "/")
	if name == "" {
		return ""
	}
	cleaned := strings.TrimPrefix(path.Clean("/"+name), "/")
	if cleaned == "." {
		return ""
	}
	return cleaned
}

func (a *builtinArchive) find(name string) *zip.File {
	if a == nil {
		return nil
	}
	return a.byName[builtinZipName(name)]
}

func (a *builtinArchive) readByName(name string) ([]byte, error) {
	f := a.find(name)
	if f == nil {
		return nil, fmt.Errorf("archive entry %q not found", name)
	}
	return a.read(f)
}

func (a *builtinArchive) read(f *zip.File) ([]byte, error) {
	if f.UncompressedSize64 > uint64(builtinMaxEntryBytes) {
		return nil, fmt.Errorf("%w: entry %q declares %d bytes",
			errBuiltinArchiveBudget, f.Name, f.UncompressedSize64)
	}
	room := a.remaining
	if room > builtinMaxEntryBytes {
		room = builtinMaxEntryBytes
	}
	if room <= 0 {
		return nil, fmt.Errorf("%w: extraction budget exhausted", errBuiltinArchiveBudget)
	}
	data, err := readZipEntryCapped(f, room)
	if err != nil {
		return nil, fmt.Errorf("%w: entry %q: %v", errBuiltinArchiveBudget, f.Name, err)
	}
	a.remaining -= int64(len(data))
	return data, nil
}

var builtinImageMimes = map[string]string{
	".png":  "image/png",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".gif":  "image/gif",
	".webp": "image/webp",
	".bmp":  "image/bmp",
	".tif":  "image/tiff",
	".tiff": "image/tiff",
}

var builtinImageExts = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/jpg":  ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
	"image/bmp":  ".bmp",
	"image/tiff": ".tiff",
}

func builtinIsImageName(name string) bool {
	_, ok := builtinImageMimes[strings.ToLower(path.Ext(name))]
	return ok
}

// builtinImageFilename keeps a filename a filename: no path separators, no
// control characters, and an extension matching the image type.
func builtinImageFilename(name, mime string, seq int) string {
	name = strings.TrimSpace(strings.ReplaceAll(name, `\`, "/"))
	if idx := strings.LastIndex(name, "/"); idx >= 0 {
		name = name[idx+1:]
	}
	name = strings.Map(func(r rune) rune {
		switch {
		case r < 0x20 || r == 0x7f:
			return -1
		case strings.ContainsRune(`/\:*?"<>|`, r):
			return '_'
		}
		return r
	}, name)
	if name == "" {
		name = fmt.Sprintf("image-%d", seq)
	}
	if !builtinIsImageName(name) {
		ext, ok := builtinImageExts[strings.ToLower(strings.TrimSpace(mime))]
		if !ok {
			ext = ".png"
		}
		name += ext
	}
	return name
}

// builtinImageCollector deduplicates embedded images, assigns stable
// images/<name> destinations, and enforces the count and byte budgets.
type builtinImageCollector struct {
	refs  []types.ImageRef
	byKey map[string]string
	used  map[string]int
	total int
}

func newBuiltinImageCollector() *builtinImageCollector {
	return &builtinImageCollector{
		byKey: make(map[string]string),
		used:  make(map[string]int),
	}
}

func (c *builtinImageCollector) add(key, name, mime string, data []byte) (string, bool) {
	if c == nil || len(data) == 0 {
		return "", false
	}
	if ref, ok := c.byKey[key]; ok && key != "" {
		return ref, true
	}
	if len(c.refs) >= builtinMaxEmbeddedImageRefs || len(data) > builtinMaxImageBytes ||
		c.total+len(data) > builtinMaxImagesTotalBytes {
		return "", false
	}
	filename := builtinImageFilename(name, mime, len(c.refs)+1)
	if count := c.used[filename]; count > 0 {
		ext := path.Ext(filename)
		filename = fmt.Sprintf("%s-%d%s", strings.TrimSuffix(filename, ext), count+1, ext)
	}
	c.used[filename]++
	ref := "images/" + url.PathEscape(filename)
	c.refs = append(c.refs, types.ImageRef{
		Filename:    filename,
		OriginalRef: ref,
		MimeType:    mime,
		ImageData:   data,
	})
	if key != "" {
		c.byKey[key] = ref
	}
	c.total += len(data)
	return ref, true
}

func (c *builtinImageCollector) Refs() []types.ImageRef {
	if c == nil {
		return nil
	}
	return c.refs
}

// builtinCodeFence wraps body in a fence longer than any backtick run it holds.
func builtinCodeFence(lang, body string) string {
	fence := "```"
	for strings.Contains(body, fence) {
		fence += "`"
	}
	var b strings.Builder
	b.WriteString(fence)
	b.WriteString(lang)
	b.WriteString("\n")
	b.WriteString(body)
	if !strings.HasSuffix(body, "\n") {
		b.WriteString("\n")
	}
	b.WriteString(fence)
	return b.String()
}

// writeBuiltinMarkdownTable renders rows as a GFM table, using the first row as
// the header. Cell escaping matches the CSV converter's.
func writeBuiltinMarkdownTable(out *builtinTextBuffer, rows [][]string) {
	if out == nil || len(rows) == 0 {
		return
	}
	cols := 0
	for _, row := range rows {
		if len(row) > cols {
			cols = len(row)
		}
	}
	if cols == 0 {
		return
	}
	cell := func(row []string, i int) string {
		if i < len(row) {
			return csvCellReplacer.Replace(strings.TrimSpace(row[i]))
		}
		return ""
	}
	out.WriteString("|")
	for i := 0; i < cols; i++ {
		out.WriteString(" ")
		out.WriteString(cell(rows[0], i))
		out.WriteString(" |")
	}
	out.WriteString("\n|")
	for i := 0; i < cols; i++ {
		out.WriteString(" --- |")
	}
	out.WriteString("\n")
	for _, row := range rows[1:] {
		out.WriteString("|")
		for i := 0; i < cols; i++ {
			out.WriteString(" ")
			out.WriteString(cell(row, i))
			out.WriteString(" |")
		}
		out.WriteString("\n")
	}
}
