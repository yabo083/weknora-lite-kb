package docparser

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/textproto"
	"net/url"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/JohannesKaufmann/html-to-markdown/v2/converter"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/base"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/commonmark"
	"github.com/JohannesKaufmann/html-to-markdown/v2/plugin/table"
	"github.com/PuerkitoBio/goquery"
	"github.com/Tencent/WeKnora/internal/infrastructure/web_fetch"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils/textencoding"
	"golang.org/x/net/html/charset"
)

// decodeBuiltinHTML turns an HTML/XHTML byte stream into UTF-8. Valid UTF-8 is
// kept verbatim; anything else goes through the WHATWG charset sniffing the
// web fetcher uses, with the package text policy as a last resort.
func decodeBuiltinHTML(source []byte, contentType string) []byte {
	source = bytes.TrimPrefix(source, []byte("\xef\xbb\xbf"))
	if utf8.Valid(source) {
		return source
	}
	if enc, _, _ := charset.DetermineEncoding(source, contentType); enc != nil {
		if decoded, err := enc.NewDecoder().Bytes(source); err == nil && len(decoded) > 0 {
			return decoded
		}
	}
	return textencoding.Decode(source)
}

// builtinHTMLExtractOptions selects the document-level behaviour of the HTML
// extractor. Embedded-image rewriting runs before the cleanup, so a converter
// never sees a cid: or archive-relative source it cannot resolve.
type builtinHTMLExtractOptions struct {
	rewrite        func(*goquery.Document)
	chapterHeading bool
	titleOverride  string
}

// extractBuiltinHTML returns the body as Markdown plus the document title and,
// for EPUB chapters, the heading lifted out of the body.
func extractBuiltinHTML(
	source []byte,
	contentType string,
	opts builtinHTMLExtractOptions,
) (markdown, docTitle, chapterHeading string) {
	decoded := decodeBuiltinHTML(source, contentType)
	doc, err := goquery.NewDocumentFromReader(bytes.NewReader(decoded))
	if err != nil {
		return "", "", ""
	}
	docTitle = normalizeHTMLTitle(doc.Find("title").First().Text())
	if docTitle == "" {
		docTitle = normalizeHTMLTitle(opts.titleOverride)
	}
	if opts.rewrite != nil {
		opts.rewrite(doc)
	}
	// Boilerplate that never belongs in a knowledge base entry.
	doc.Find("script, style, noscript, nav, footer, header, aside, iframe, svg, form").Remove()
	if opts.chapterHeading {
		doc.Find("h1, h2, h3").First().Each(func(_ int, heading *goquery.Selection) {
			if text := normalizeHTMLTitle(heading.Text()); text != "" {
				chapterHeading = text
				heading.Remove()
			}
		})
		if chapterHeading == "" {
			chapterHeading = docTitle
		}
	}
	main := doc.Find("article").First()
	if main.Length() == 0 {
		main = doc.Find("main").First()
	}
	if main.Length() == 0 {
		main = doc.Find("body").First()
	}
	if main.Length() == 0 {
		main = doc.Selection
	}
	main.Find("a").Each(func(_ int, link *goquery.Selection) {
		if strings.TrimSpace(link.Text()) == "" {
			link.Remove()
		}
	})
	html, err := main.Html()
	if err != nil {
		return "", docTitle, chapterHeading
	}
	conv := converter.NewConverter(converter.WithPlugins(
		base.NewBasePlugin(), commonmark.NewCommonmarkPlugin(), table.NewTablePlugin(),
	))
	markdown, err = conv.ConvertString(html)
	if err != nil {
		return "", docTitle, chapterHeading
	}
	return strings.TrimSpace(markdown), docTitle, chapterHeading
}

// normalizeHTMLTitle collapses whitespace and bounds a title that could be a
// whole paragraph in a malformed document.
func normalizeHTMLTitle(title string) string {
	title = strings.Join(strings.Fields(title), " ")
	if len(title) > 300 {
		title = truncateUTF8(title, 300)
	}
	return title
}

// withHTMLTitle prepends "# title" unless the converted body already opens
// with exactly that heading. When the page has its own top-level heading that
// differs from the title, body headings are demoted one level so the title
// stays the single root of the section tree instead of duplicating it.
func withHTMLTitle(title, markdown string) string {
	title = strings.TrimSpace(title)
	markdown = strings.TrimSpace(markdown)
	if title == "" {
		return markdown
	}
	first := ""
	if line, _, _ := strings.Cut(markdown, "\n"); line != "" {
		first = strings.TrimSpace(strings.TrimPrefix(line, "#"))
	}
	if first == title {
		return markdown
	}
	if first != "" && strings.HasPrefix(strings.TrimSpace(markdown), "#") {
		markdown = demoteMarkdownHeadings(markdown)
	}
	if markdown == "" {
		return "# " + title
	}
	return "# " + title + "\n\n" + markdown
}

// demoteMarkdownHeadings shifts ATX headings one level deeper, leaving fenced
// code untouched so a shell comment is not mistaken for a heading.
func demoteMarkdownHeadings(markdown string) string {
	lines := strings.Split(markdown, "\n")
	fence := ""
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			marker := trimmed[:3]
			if fence == "" {
				fence = marker
			} else if fence == marker {
				fence = ""
			}
			continue
		}
		if fence != "" || !strings.HasPrefix(line, "#") {
			continue
		}
		level := 0
		for level < len(line) && line[level] == '#' {
			level++
		}
		if level == 0 || level >= 6 || level >= len(line) || line[level] != ' ' {
			continue
		}
		lines[i] = "#" + line
	}
	return strings.Join(lines, "\n")
}

func htmlToResult(ctx context.Context, data []byte) (*types.ReadResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	collector := newBuiltinImageCollector()
	markdown, title, _ := extractBuiltinHTML(data, "text/html", builtinHTMLExtractOptions{
		rewrite: func(doc *goquery.Document) { rewriteDataURIImages(doc, collector) },
	})
	buf := newBuiltinTextBuffer(builtinMaxHTMLBytes, builtinTruncationMarker)
	buf.WriteString(withHTMLTitle(title, markdown))
	content := strings.TrimSpace(buf.String())
	if content == "" {
		return nil, errors.New("html conversion produced no content")
	}
	return &types.ReadResult{MarkdownContent: content, ImageRefs: collector.Refs()}, nil
}

// rewriteDataURIImages turns embedded base64 images into stored ImageRefs so
// downstream image resolution and VLM/OCR see them like any other attachment.
// SVG is deliberately excluded: it is executable content, not a raster.
func rewriteDataURIImages(doc *goquery.Document, collector *builtinImageCollector) {
	doc.Find("img[src]").Each(func(_ int, image *goquery.Selection) {
		src, _ := image.Attr("src")
		lower := strings.ToLower(strings.TrimSpace(src))
		if !strings.HasPrefix(lower, "data:") {
			return
		}
		comma := strings.Index(src, ",")
		meta := lower
		if comma >= 0 {
			meta = lower[:comma]
		}
		if !strings.Contains(meta, ";base64") {
			image.Remove()
			return
		}
		mime := strings.TrimPrefix(strings.SplitN(meta, ";", 2)[0], "data:")
		if _, ok := builtinImageExts[mime]; !ok {
			image.Remove()
			return
		}
		if comma < 0 || len(src)-comma-1 > builtinMaxImageBytes*4/3+16 {
			image.Remove()
			return
		}
		decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(src[comma+1:]))
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(strings.TrimSpace(src[comma+1:]))
		}
		if err != nil || len(decoded) == 0 || len(decoded) > builtinMaxImageBytes {
			image.Remove()
			return
		}
		sum := sha256.Sum256(decoded)
		ref, ok := collector.add("data:"+hex.EncodeToString(sum[:]), "embedded-image", mime, decoded)
		if !ok {
			image.Remove()
			return
		}
		image.SetAttr("src", ref)
	})
}

// htmlURLReader fetches a URL in process and returns Markdown. The SSRF-safe
// fetcher is shared with the web agent path, so URL ingestion keeps the same
// host, redirect and size protections without the Python docreader.
type htmlURLReader struct{}

// NewHTMLURLReader returns the local reader used for URL ingestion when no
// docreader is connected.
func NewHTMLURLReader() interfaces.DocReader { return htmlURLReader{} }

func (htmlURLReader) Read(ctx context.Context, req *types.ReadRequest) (*types.ReadResult, error) {
	if req == nil || strings.TrimSpace(req.URL) == "" {
		return nil, errors.New("html url reader: empty URL")
	}
	content, err := web_fetch.NewFetcher().Fetch(ctx, req.URL)
	if err != nil {
		return nil, fmt.Errorf("html url reader: %w", err)
	}
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, errors.New("html url reader: empty page")
	}
	buf := newBuiltinTextBuffer(builtinMaxMarkdownBytes, builtinTruncationMarker)
	buf.WriteString(content)
	return &types.ReadResult{MarkdownContent: buf.String()}, nil
}

// builtinMIMEPart is one decoded leaf of an MHTML package. Bodies are already
// transfer-decoded by mime/multipart.
type builtinMIMEPart struct {
	header      textproto.MIMEHeader
	contentType string
	data        []byte
}

// normalizeCID is the comparison form shared by Content-ID headers and cid:
// references. URL escaping and angle brackets are dropped.
func normalizeCID(value string) string {
	value = strings.TrimSpace(value)
	value = strings.Trim(value, "<>")
	if strings.HasPrefix(strings.ToLower(value), "cid:") {
		value = value[4:]
	}
	if len(value) > 3 && value[0] == '<' && value[len(value)-1] == '>' {
		value = value[1 : len(value)-1]
	}
	if decoded, err := url.PathUnescape(value); err == nil {
		value = decoded
	}
	return strings.ToLower(strings.TrimSpace(value))
}

// mhtmlImageName derives a stable filename for one image part, preferring
// Content-Location because it usually carries the author's filename.
func mhtmlImageName(part *builtinMIMEPart, index int) string {
	if location := strings.TrimSpace(part.header.Get("Content-Location")); location != "" {
		if parsed, err := url.Parse(location); err == nil && parsed.Path != "" {
			if base := path.Base(parsed.Path); base != "" && base != "." && base != "/" {
				return base
			}
		}
	}
	cid := strings.Trim(part.header.Get("Content-ID"), "<>")
	if at := strings.Index(cid, "@"); at > 0 {
		cid = cid[:at]
	}
	cid = normalizeCID(cid)
	if cid != "" {
		return cid
	}
	return fmt.Sprintf("image-%d", index+1)
}

func readMIMEPartData(part *multipart.Part, limit int64, budget *int64) ([]byte, bool) {
	if budget == nil || *budget <= 0 || limit <= 0 {
		return nil, false
	}
	if limit > *budget {
		limit = *budget
	}
	data, err := io.ReadAll(io.LimitReader(part, limit+1))
	if err != nil {
		return nil, false
	}
	*budget -= int64(len(data))
	if int64(len(data)) > limit {
		return nil, false
	}
	return data, true
}

// mimePartDecodedLimit bounds one decoded leaf body by its role.
func mimePartDecodedLimit(mediaType string) int64 {
	switch {
	case strings.HasPrefix(mediaType, "image/"):
		return builtinMaxImageBytes
	case mediaType == "text/plain":
		return builtinMaxTextBlockBytes
	default:
		return builtinMaxEntryBytes
	}
}

// mimePartReadLimit allows for base64 inflation so a legal image does not look
// oversized before it is decoded. mime/multipart only decodes quoted-printable
// itself, so base64 arrives here still encoded.
func mimePartReadLimit(mediaType, transfer string) int64 {
	limit := mimePartDecodedLimit(mediaType)
	if strings.EqualFold(strings.TrimSpace(transfer), "base64") {
		return limit*4/3 + 8
	}
	return limit
}

func decodeMIMEPartBody(raw []byte, transfer string, limit int64) ([]byte, bool) {
	if strings.EqualFold(strings.TrimSpace(transfer), "base64") {
		decoder := base64.NewDecoder(base64.StdEncoding, bytes.NewReader(raw))
		decoded, err := io.ReadAll(io.LimitReader(decoder, limit+1))
		if err != nil || int64(len(decoded)) > limit {
			return nil, false
		}
		return decoded, true
	}
	if int64(len(raw)) > limit {
		return nil, false
	}
	return raw, true
}

// walkMIMEParts flattens nested multiparts into leaf parts under one read
// budget. Images and text both count against it.
func walkMIMEParts(
	reader *multipart.Reader,
	depth int,
	parts *[]*builtinMIMEPart,
	budget *int64,
) error {
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("mhtml part: %w", err)
		}
		if len(*parts) >= builtinMaxMHTMLParts {
			return fmt.Errorf("mhtml has more than %d parts", builtinMaxMHTMLParts)
		}
		contentType := part.Header.Get("Content-Type")
		mediaType, params, _ := mime.ParseMediaType(contentType)
		if strings.HasPrefix(mediaType, "multipart/") && depth < 3 && params["boundary"] != "" {
			nested := multipart.NewReader(io.LimitReader(part, builtinMaxEntryBytes), params["boundary"])
			if err := walkMIMEParts(nested, depth+1, parts, budget); err != nil {
				return err
			}
			continue
		}
		transfer := part.Header.Get("Content-Transfer-Encoding")
		raw, ok := readMIMEPartData(part, mimePartReadLimit(mediaType, transfer), budget)
		if !ok {
			// Oversized or over-budget part: keep walking so one bad part does
			// not hide the document body, but do not retain its bytes.
			if *budget <= 0 {
				return fmt.Errorf("%w: mhtml body budget exhausted", errBuiltinArchiveBudget)
			}
			continue
		}
		data, ok := decodeMIMEPartBody(raw, transfer, mimePartDecodedLimit(mediaType))
		if !ok {
			continue
		}
		*parts = append(*parts, &builtinMIMEPart{header: part.Header, contentType: mediaType, data: data})
	}
}

func mhtmlToResult(ctx context.Context, data []byte) (*types.ReadResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	br := bufio.NewReader(bytes.NewReader(data))
	textProto := textproto.NewReader(br)
	header, err := textProto.ReadMIMEHeader()
	if err != nil {
		return nil, fmt.Errorf("mhtml headers: %w", err)
	}
	rawContentType := header.Get("Content-Type")
	mediaType, params, err := mime.ParseMediaType(rawContentType)
	if err != nil {
		return nil, fmt.Errorf("mhtml content type: %w", err)
	}
	subject := header.Get("Subject")
	if strings.Contains(subject, "=?") {
		if decoded, decodeErr := new(mime.WordDecoder).DecodeHeader(subject); decodeErr == nil {
			subject = decoded
		}
	}
	subject = normalizeHTMLTitle(subject)

	// A single-part MHTML file is just an HTML document with headers.
	if mediaType == "text/html" || mediaType == "application/xhtml+xml" {
		body, readErr := io.ReadAll(io.LimitReader(br, builtinMaxEntryBytes+1))
		if readErr != nil {
			return nil, fmt.Errorf("mhtml body: %w", readErr)
		}
		if len(body) > builtinMaxEntryBytes {
			return nil, fmt.Errorf("%w: mhtml body", errBuiltinArchiveBudget)
		}
		markdown, title, _ := extractBuiltinHTML(body, rawContentType, builtinHTMLExtractOptions{titleOverride: subject})
		return &types.ReadResult{
			MarkdownContent: withHTMLTitle(firstNonEmpty(title, subject), markdown),
			Metadata:        map[string]string{"mhtml_parts": "1"},
		}, nil
	}
	if !strings.HasPrefix(mediaType, "multipart/") {
		return nil, fmt.Errorf("mhtml: unsupported content type %q", mediaType)
	}
	boundary := params["boundary"]
	if boundary == "" {
		return nil, errors.New("mhtml: multipart content type has no boundary")
	}

	budget := int64(builtinMaxExtractBytes)
	var parts []*builtinMIMEPart
	if err := walkMIMEParts(multipart.NewReader(br, boundary), 0, &parts, &budget); err != nil {
		return nil, err
	}
	if len(parts) == 0 {
		return nil, errors.New("mhtml: no MIME parts found")
	}

	// Prefer the multipart's declared start document, then the first HTML.
	startCID := normalizeCID(params["start"])
	var htmlPart, plainPart *builtinMIMEPart
	for _, part := range parts {
		switch part.contentType {
		case "text/html", "application/xhtml+xml":
			if startCID != "" && normalizeCID(part.header.Get("Content-ID")) == startCID {
				htmlPart = part
				continue
			}
			if htmlPart == nil {
				htmlPart = part
			}
		case "text/plain":
			if plainPart == nil {
				plainPart = part
			}
		}
	}

	collector := newBuiltinImageCollector()
	cidToRef := make(map[string]string)
	for index, part := range parts {
		if !strings.HasPrefix(part.contentType, "image/") || len(part.data) > builtinMaxImageBytes {
			continue
		}
		if _, known := builtinImageExts[part.contentType]; !known {
			continue
		}
		cid := normalizeCID(part.header.Get("Content-ID"))
		key := "mhtml|" + cid + "|" + strconv.Itoa(index)
		ref, ok := collector.add(key, mhtmlImageName(part, index), part.contentType, part.data)
		if ok && cid != "" {
			if _, exists := cidToRef[cid]; !exists {
				cidToRef[cid] = ref
			}
		}
	}

	metadata := map[string]string{"mhtml_parts": strconv.Itoa(len(parts))}
	if len(collector.Refs()) > 0 {
		metadata["mhtml_images"] = strconv.Itoa(len(collector.Refs()))
	}
	switch {
	case htmlPart != nil:
		rewrite := func(doc *goquery.Document) {
			rewriteDataURIImages(doc, collector)
			doc.Find("img[src]").Each(func(_ int, image *goquery.Selection) {
				src, _ := image.Attr("src")
				key := normalizeCID(src)
				if ref, ok := cidToRef[key]; ok {
					image.SetAttr("src", ref)
					return
				}
				if strings.HasPrefix(strings.ToLower(strings.TrimSpace(src)), "cid:") {
					image.Remove()
				}
			})
		}
		markdown, title, _ := extractBuiltinHTML(htmlPart.data, htmlPart.header.Get("Content-Type"), builtinHTMLExtractOptions{
			rewrite:       rewrite,
			titleOverride: subject,
		})
		return &types.ReadResult{
			MarkdownContent: withHTMLTitle(firstNonEmpty(title, subject), markdown),
			ImageRefs:       collector.Refs(),
			Metadata:        metadata,
		}, nil
	case plainPart != nil:
		body := strings.TrimSpace(string(textencoding.Decode(plainPart.data)))
		return &types.ReadResult{
			MarkdownContent: withHTMLTitle(subject, body),
			Metadata:        metadata,
		}, nil
	default:
		return nil, errors.New("mhtml: no HTML or text part found")
	}
}
