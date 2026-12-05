package docparser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
)

// Local PDF parsing runs the poppler command line tools in this process so a
// KB-only deployment can read PDFs without the Python docreader. Nothing is
// downloaded: the uploaded bytes become a temp file, and every command gets
// that path as one discrete argument.
const (
	// maxLocalPDFMarkdownBytes bounds the markdown handed downstream. A PDF
	// whose text layer is larger is truncated, not buffered further.
	maxLocalPDFMarkdownBytes = 20 << 20

	// maxLocalPDFPages bounds page markers and the OCR loop. Documents above
	// this are cut at the limit.
	maxLocalPDFPages = 2000

	// maxLocalPDFImages caps extracted images per document, matching the
	// inline image budget the chunking stage assumes.
	maxLocalPDFImages = 30

	// maxLocalPDFImageBytes skips a single image (icons, scans of a full page
	// in a lossless codec) that is too large to hold inline.
	maxLocalPDFImageBytes = 2 << 20

	// maxLocalPDFImagesTotalBytes bounds all extracted image bytes together.
	maxLocalPDFImagesTotalBytes = 20 << 20

	// localPDFCommandTimeout bounds one poppler/tesseract invocation. The
	// caller's context can still end the work earlier.
	localPDFCommandTimeout = 60 * time.Second

	// localPDFOCRMinChars treats a page with fewer non-space characters than
	// this as scanned and OCRs it when the OCR tools are present.
	localPDFOCRMinChars = 40

	// localPDFStderrBytes bounds how much stderr is kept; error strings echo
	// only the first 300 bytes of it anyway.
	localPDFStderrBytes = 64 << 10
)

const (
	defaultLocalPDFOCRMaxPages = 40
	localPDFOCRMaxPagesEnv     = "WEKNORA_PDF_OCR_MAX_PAGES"

	// localPDFOCRDPI: 300dpi keeps 12-16px CJK glyphs legible; 150dpi lost
	// Chinese keywords to the English model in testing.
	localPDFOCRDPI = "300"

	// localPDFMinImageBytes and localPDFMinImageSide drop spacer pixels,
	// bullets and rule lines that would otherwise become numbered "images".
	localPDFMinImageBytes = 512
	localPDFMinImageSide  = 32
)

// pdfToolsAvailable reports whether the required text-layer extractor exists.
// pdftoppm, pdfimages and tesseract only add OCR and image extraction on top.
func pdfToolsAvailable() bool {
	_, err := exec.LookPath("pdftotext")
	return err == nil
}

// localOCRImageAvailable reports whether host OCR can be used for standalone
// images.
func localOCRImageAvailable() bool {
	_, err := exec.LookPath("tesseract")
	return err == nil
}

// LocalOCRImageAvailable reports whether a KB-only deployment can OCR
// standalone images without a configured VLM model.
func LocalOCRImageAvailable() bool { return localOCRImageAvailable() }

// localOCRImage OCRs one standalone image using the host tesseract binary. It
// writes into its own temp dir and returns the trimmed recognition text.
func localOCRImage(ctx context.Context, data []byte) (string, error) {
	if len(data) == 0 {
		return "", errors.New("local OCR: empty image")
	}
	if _, err := exec.LookPath("tesseract"); err != nil {
		return "", fmt.Errorf("local OCR requires the tesseract executable: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "weknora-ocr-")
	if err != nil {
		return "", fmt.Errorf("local OCR temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "image.png")
	if err = os.WriteFile(path, data, 0o600); err != nil {
		return "", fmt.Errorf("local OCR write image: %w", err)
	}
	ocrPath := path
	if processed, ok := preprocessOCRImageData(data); ok {
		processedPath := filepath.Join(dir, "image-ocr.png")
		if writeErr := os.WriteFile(processedPath, processed, 0o600); writeErr == nil {
			ocrPath = processedPath
		}
	}
	return ocrImageFile(ctx, ocrPath)
}

// pdfToResult parses a PDF from req.FileContent with the local poppler tools.
func pdfToResult(ctx context.Context, req *types.ReadRequest) (*types.ReadResult, error) {
	if req == nil {
		return nil, errors.New("local pdf parser: nil request")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(req.FileContent) == 0 {
		return nil, errors.New("local pdf parser: empty PDF content")
	}
	if !pdfToolsAvailable() {
		return nil, fmt.Errorf(
			"local pdf parser requires pdftotext from poppler-utils; install poppler-utils or configure another parser engine: %w",
			exec.ErrNotFound)
	}

	dir, err := os.MkdirTemp("", "weknora-pdf-")
	if err != nil {
		return nil, fmt.Errorf("local pdf parser temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	input := filepath.Join(dir, "input.pdf")
	if err = os.WriteFile(input, req.FileContent, 0o600); err != nil {
		return nil, fmt.Errorf("local pdf parser write input: %w", err)
	}

	meta := map[string]string{"parser": "local-pdf"}
	tools := []string{"pdftotext"}

	stdout, stderr, err := runLocalPDFCommand(ctx, "pdftotext",
		"-layout", "-enc", "UTF-8", input, "-")
	if err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		if strings.TrimSpace(string(stdout)) == "" {
			return nil, fmt.Errorf("pdftotext failed: %s: %w", localPDFStderr(stderr, err), err)
		}
		meta["text_note"] = "pdftotext reported an error but produced text"
	}

	pages := splitLocalPDFPages(stdout)
	if len(pages) > maxLocalPDFPages {
		pages = pages[:maxLocalPDFPages]
		meta["truncated_pages"] = "true"
	}
	meta["pages"] = strconv.Itoa(len(pages))

	// OCR only makes sense when both tools exist; a scanned page needs the
	// renderer and the recognizer.
	_, pdftoppmErr := exec.LookPath("pdftoppm")
	_, tesseractErr := exec.LookPath("tesseract")
	if pdftoppmErr == nil {
		tools = append(tools, "pdftoppm")
	}
	if tesseractErr == nil {
		tools = append(tools, "tesseract")
	}

	ocrMaxPages := localPDFOCRMaxPages()
	ocrPages := 0
	lang := localPDFOCRLang()
	pageTexts := make([]string, len(pages))
	for i, page := range pages {
		pageTexts[i] = page
		if ocrMaxPages == 0 || ocrPages >= ocrMaxPages {
			continue
		}
		if localPDFCountNonSpace(page) >= localPDFOCRMinChars {
			continue
		}
		if pdftoppmErr != nil || tesseractErr != nil {
			continue
		}
		ocrText, ocrErr := ocrPDFPage(ctx, input, i+1, dir)
		if ocrErr != nil {
			if cerr := ctx.Err(); cerr != nil {
				return nil, cerr
			}
			if _, ok := meta["ocr_note"]; !ok {
				meta["ocr_note"] = "ocr failed: " + localPDFErrorText(ocrErr)
			}
			continue
		}
		if strings.TrimSpace(ocrText) != "" {
			pageTexts[i] = ocrText
		}
		ocrPages++
	}
	if ocrPages > 0 {
		meta["ocr_pages"] = strconv.Itoa(ocrPages)
		meta["ocr_lang"] = lang
		meta["ocr_dpi"] = localPDFOCRDPI
	} else {
		meta["ocr_pages"] = "0"
	}
	if ocrMaxPages > 0 && tesseractErr != nil {
		meta["ocr_note"] = "tesseract unavailable; scanned pages kept as-is"
	} else if ocrMaxPages > 0 && pdftoppmErr != nil {
		meta["ocr_note"] = "pdftoppm unavailable; scanned pages kept as-is"
	} else if ocrMaxPages == 0 {
		meta["ocr_note"] = "ocr disabled by " + localPDFOCRMaxPagesEnv
	}

	headings, tables := analyzePDFXML(ctx, input)
	if len(tables) > 0 {
		pageTexts = applyPDFTables(pageTexts, tables)
		meta["tables"] = strconv.Itoa(len(tables))
	}
	if len(headings) > 0 {
		pageTexts = applyPDFHeadings(pageTexts, headings)
		meta["headings"] = strconv.Itoa(len(headings))
	}

	imageMarkdown, imageRefs, imageNote := collectLocalPDFImages(ctx, input, dir)
	if imageNote != "" {
		meta["images_note"] = imageNote
	}
	if _, lookErr := exec.LookPath("pdfimages"); lookErr == nil {
		tools = append(tools, "pdfimages")
	}

	markdown := assembleLocalPDFMarkdown(pageTexts, imageMarkdown)
	if len(markdown) > maxLocalPDFMarkdownBytes {
		markdown = truncateUTF8(markdown, maxLocalPDFMarkdownBytes)
		meta["truncated"] = "true"
	}
	if strings.TrimSpace(markdown) == "" && len(imageRefs) == 0 {
		return nil, errors.New("local pdf parser: no extractable text or images")
	}

	meta["images"] = strconv.Itoa(len(imageRefs))
	sort.Strings(tools)
	meta["tools"] = strings.Join(tools, ",")

	return &types.ReadResult{
		MarkdownContent: markdown,
		ImageRefs:       imageRefs,
		Metadata:        meta,
	}, nil
}

// splitLocalPDFPages splits pdftotext output on the form feed it puts between
// pages and drops the single trailing separator, so a three-page document
// yields three entries even when every page is image-only.
func splitLocalPDFPages(out []byte) []string {
	raw := string(out)
	parts := strings.Split(raw, "\f")
	if len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	if len(parts) == 1 && raw == "" {
		return nil
	}
	return parts
}

// localPDFCountNonSpace counts runes that are not whitespace.
func localPDFCountNonSpace(s string) int {
	n := 0
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' || r == '\v' {
			continue
		}
		n++
	}
	return n
}

// ocrPDFPage renders exactly one page and recognizes only that page.
func ocrPDFPage(ctx context.Context, input string, page int, dir string) (string, error) {
	prefix := filepath.Join(dir, fmt.Sprintf("ocrimg-%d", page))
	pageArg := strconv.Itoa(page)
	_, stderr, err := runLocalPDFCommand(ctx, "pdftoppm",
		"-f", pageArg, "-l", pageArg, "-r", localPDFOCRDPI, "-png", "-singlefile", input, prefix)
	if err != nil {
		return "", fmt.Errorf("pdftoppm page %d: %s: %w", page, localPDFStderr(stderr, err), err)
	}
	src := prefix + ".png"
	ocrPath := src
	if changed, preErr := preprocessOCRImageFile(src, prefix+"-ocr.png"); preErr == nil && changed {
		ocrPath = prefix + "-ocr.png"
	}
	return ocrImageFile(ctx, ocrPath)
}

// ocrImageFile runs tesseract in stdout mode with the configured language,
// engine and segmentation mode, retries with plain English when a
// multi-language pack is missing, and retries once with PSM 6 when the first
// pass recognizes nothing.
func ocrImageFile(ctx context.Context, path string) (string, error) {
	lang := localPDFOCRLang()
	psm := localPDFOCRPSM()
	text, err := runOCRTesseract(ctx, path, lang, psm)
	if err != nil && ctx.Err() == nil && lang != "eng" {
		if retry, retryErr := runOCRTesseract(ctx, path, "eng", psm); retryErr == nil {
			text, err = retry, nil
		}
	}
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(text) == "" && psm != localPDFOCRPSMRetry {
		if retry, retryErr := runOCRTesseract(ctx, path, lang, localPDFOCRPSMRetry); retryErr == nil {
			text = retry
		}
	}
	return cleanOCRCJKSpaces(strings.TrimSpace(text)), nil
}

// collectLocalPDFImages extracts rasters and returns per-page markdown lines
// plus the bounded ImageRef list. Failures degrade to a metadata note so the
// text layer still reaches the reader.
func collectLocalPDFImages(ctx context.Context, input, dir string) (map[int][]string, []types.ImageRef, string) {
	imageMarkdown := map[int][]string{}
	if _, err := exec.LookPath("pdfimages"); err != nil {
		return imageMarkdown, nil, "pdfimages unavailable; images not extracted"
	}
	if err := ctx.Err(); err != nil {
		return imageMarkdown, nil, "context ended before image extraction"
	}

	pageMap := pdfImagePageMap(ctx, input)
	prefix := filepath.Join(dir, "pdfimg")
	if _, stderr, err := runLocalPDFCommand(ctx, "pdfimages", "-png", input, prefix); err != nil {
		return imageMarkdown, nil, "pdfimages failed: " + localPDFErrorText(fmt.Errorf("%s: %w", localPDFStderr(stderr, err), err))
	}

	files, err := filepath.Glob(prefix + "-*.png")
	if err != nil || len(files) == 0 {
		return imageMarkdown, nil, ""
	}
	sort.Strings(files)

	var refs []types.ImageRef
	note := ""
	perPage := map[int]int{}
	totalBytes := 0
	seen := make(map[[32]byte]bool)
	for i, file := range files {
		if len(refs) >= maxLocalPDFImages {
			note = "image count limit reached"
			break
		}
		data, readErr := os.ReadFile(file)
		if readErr != nil {
			continue
		}
		if len(data) < localPDFMinImageBytes {
			continue
		}
		if cfg, _, decodeErr := image.DecodeConfig(bytes.NewReader(data)); decodeErr == nil {
			if cfg.Width < localPDFMinImageSide && cfg.Height < localPDFMinImageSide {
				continue
			}
		}
		sum := sha256.Sum256(data)
		if seen[sum] {
			continue
		}
		seen[sum] = true
		if len(data) > maxLocalPDFImageBytes {
			note = "oversized images skipped"
			continue
		}
		if totalBytes+len(data) > maxLocalPDFImagesTotalBytes {
			note = "image total size limit reached"
			break
		}
		totalBytes += len(data)

		page := 1
		if i < len(pageMap) {
			page = pageMap[i]
		} else if len(pageMap) > 0 {
			page = pageMap[len(pageMap)-1]
		}
		perPage[page]++
		name := fmt.Sprintf("page%d_image%d.png", page, perPage[page])
		refPath := "images/" + name
		refs = append(refs, types.ImageRef{
			Filename:    name,
			OriginalRef: refPath,
			MimeType:    http.DetectContentType(data),
			ImageData:   data,
		})
		imageMarkdown[page] = append(imageMarkdown[page],
			fmt.Sprintf("![page %d image %d](%s)", page, perPage[page], refPath))
	}
	return imageMarkdown, refs, note
}

// pdfImagePageMap asks pdfimages which page each raster sits on, in the order
// the flat -png extraction writes them. Without -list we assume sequential
// pages rather than lose the images.
func pdfImagePageMap(ctx context.Context, input string) []int {
	out, _, err := runLocalPDFCommand(ctx, "pdfimages", "-list", input)
	if err != nil {
		return nil
	}
	var pages []int
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		page, convErr := strconv.Atoi(fields[0])
		if convErr != nil || page < 1 || page > maxLocalPDFPages {
			continue
		}
		pages = append(pages, page)
	}
	return pages
}

// assembleLocalPDFMarkdown writes page markers before pages that carry text or
// images, keeping images next to the page they belong to. Images reported for
// a page past the text layer still reach the markdown, after their own marker.
func assembleLocalPDFMarkdown(pageTexts []string, imageMarkdown map[int][]string) string {
	var b strings.Builder
	wrote := false
	appendBlock := func(page int, body string, images []string) {
		if body == "" && len(images) == 0 {
			return
		}
		if wrote {
			b.WriteString("\n\n")
		}
		fmt.Fprintf(&b, "<!-- page: %d -->", page)
		if body != "" {
			b.WriteString("\n\n")
			b.WriteString(body)
		}
		for _, line := range images {
			b.WriteString("\n\n")
			b.WriteString(line)
		}
		wrote = true
	}
	for i, text := range pageTexts {
		page := i + 1
		appendBlock(page, strings.TrimSpace(text), imageMarkdown[page])
	}
	if len(imageMarkdown) == 0 {
		return b.String()
	}
	remaining := make([]int, 0, len(imageMarkdown))
	for page := range imageMarkdown {
		if page > len(pageTexts) {
			remaining = append(remaining, page)
		}
	}
	sort.Ints(remaining)
	for _, page := range remaining {
		appendBlock(page, "", imageMarkdown[page])
	}
	return b.String()
}

// runLocalPDFCommand executes one tool with a per-command timeout while still
// honoring the caller's earlier deadline. Paths are discrete args; no shell.
func runLocalPDFCommand(ctx context.Context, name string, args ...string) ([]byte, []byte, error) {
	return runLocalPDFCommandEnv(ctx, nil, name, args...)
}

// runLocalPDFCommandEnv is runLocalPDFCommand with an explicit child
// environment, used to point tesseract at WEKNORA_TESSDATA_DIR. A nil env
// inherits the current process environment.
func runLocalPDFCommandEnv(ctx context.Context, env []string, name string, args ...string) ([]byte, []byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	cmdCtx, cancel := context.WithTimeout(ctx, localPDFCommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, name, args...)
	if len(env) > 0 {
		cmd.Env = env
	}
	stdout := &localPDFCapWriter{max: maxLocalPDFMarkdownBytes}
	stderr := &localPDFCapWriter{max: localPDFStderrBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err := cmd.Run()
	if err != nil && cmdCtx.Err() != nil {
		return stdout.Bytes(), stderr.Bytes(), cmdCtx.Err()
	}
	return stdout.Bytes(), stderr.Bytes(), err
}

// localPDFCapWriter keeps at most max bytes while still accepting (and discarding)
// the rest, so a huge text layer cannot exhaust memory and the command does
// not block on a full pipe.
type localPDFCapWriter struct {
	buf bytes.Buffer
	max int
}

func (w *localPDFCapWriter) Write(p []byte) (int, error) {
	n := len(p)
	if remaining := w.max - w.buf.Len(); remaining > 0 {
		if len(p) > remaining {
			p = p[:remaining]
		}
		_, _ = w.buf.Write(p)
	}
	return n, nil
}

func (w *localPDFCapWriter) Bytes() []byte { return w.buf.Bytes() }

func localPDFStderr(stderr []byte, err error) string {
	msg := strings.TrimSpace(string(stderr))
	if msg == "" && err != nil {
		msg = err.Error()
	}
	if len(msg) > 300 {
		msg = msg[:300] + "..."
	}
	return msg
}

func localPDFErrorText(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	if len(msg) > 300 {
		msg = msg[:300] + "..."
	}
	return msg
}

// localPDFOCRMaxPages reads WEKNORA_PDF_OCR_MAX_PAGES. Zero disables OCR; an
// unset or invalid value falls back to the default.
func localPDFOCRMaxPages() int {
	raw := strings.TrimSpace(os.Getenv(localPDFOCRMaxPagesEnv))
	if raw == "" {
		return defaultLocalPDFOCRMaxPages
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 {
		return defaultLocalPDFOCRMaxPages
	}
	return n
}

func truncateUTF8(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
