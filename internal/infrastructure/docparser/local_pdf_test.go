package docparser

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

// fakeTool writes an executable shell script into dir. Tests put dir first on
// PATH so the parser finds it instead of real poppler/tesseract binaries.
func writeFakePDFTool(t *testing.T, dir, name, script string) {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
}

// fakePDFTools installs a full set of stubs: a two-page text layer whose
// second page is nearly blank, one renderable page, two images, and a
// recognizer that reports missing chi_sim so the eng fallback is exercised
// when FAKE_TESS_FAIL_CHI=1.
func fakePDFTools(t *testing.T) string {
	t.Helper()
	bin := t.TempDir()
	writeFakePDFTool(t, bin, "pdftotext", `printf 'Page one carries a long paragraph so the text layer is trusted and OCR never replaces it.\n'
printf '\f'
printf 'Short\n'
printf '\f'`)
	writeFakePDFTool(t, bin, "pdftoppm", `for a in "$@"; do prefix="$a"; done
printf 'fake-png-bytes' > "$prefix.png"`)
	writeFakePDFTool(t, bin, "tesseract", `lang=""
prev=""
for a in "$@"; do
  if [ "$prev" = "-l" ]; then lang="$a"; fi
  prev="$a"
done
case "$lang" in
  *chi_sim*)
    if [ "$FAKE_TESS_FAIL_CHI" = "1" ]; then
      echo "chi_sim language data missing" >&2
      exit 1
    fi
    ;;
esac
echo "SCANNED-OCR-TEXT"`)
	writeFakePDFTool(t, bin, "pdfimages", `if [ "$1" = "-list" ]; then
  echo "page   num  type   width height color comp bpc  enc interp  object ID x-ppi y-ppi size ratio"
  echo "----------------------------------------------------------------------------------------"
  echo "   1     0 image    640   480  rgb     3   8  image  no        14  0   150   150  12K 5%"
  echo "   2     1 image    640   480  rgb     3   8  image  no        15  0   150   150  11K 5%"
  exit 0
fi
for a in "$@"; do prefix="$a"; done
i=0
while [ $i -lt 2 ]; do
  printf 'IMAGE-%03d-%01000d' "$i" 0 > "$(printf '%s-%03d.png' "$prefix" "$i")"
  i=$((i+1))
done`)
	return bin
}

func TestLocalPDFTextOCRAndImages(t *testing.T) {
	bin := fakePDFTools(t)
	t.Setenv("PATH", bin)
	t.Setenv("WEKNORA_PDF_OCR_MAX_PAGES", "")
	t.Setenv("WEKNORA_PDF_OCR_LANG", "")
	t.Setenv("FAKE_TESS_FAIL_CHI", "1")
	tmpRoot := t.TempDir()
	t.Setenv("TMPDIR", tmpRoot)

	req := &types.ReadRequest{FileName: "sample.pdf", FileType: "pdf", FileContent: []byte("%PDF-1.4 fake")}
	res, err := pdfToResult(context.Background(), req)
	if err != nil {
		t.Fatalf("pdfToResult: %v", err)
	}
	if res == nil {
		t.Fatal("nil result")
	}

	md := res.MarkdownContent
	if !strings.Contains(md, "<!-- page: 1 -->") || !strings.Contains(md, "<!-- page: 2 -->") {
		t.Fatalf("page markers missing: %q", md)
	}
	if !strings.Contains(md, "Page one carries a long paragraph") {
		t.Fatalf("page 1 text missing: %q", md)
	}
	parts := strings.SplitN(md, "<!-- page: 2 -->", 2)
	if len(parts) != 2 {
		t.Fatalf("page 2 marker not found")
	}
	// OCR replaces only the short page.
	if strings.Contains(parts[0], "SCANNED-OCR-TEXT") {
		t.Fatalf("long page was OCR'd: %q", parts[0])
	}
	if !strings.Contains(parts[1], "SCANNED-OCR-TEXT") {
		t.Fatalf("short page not OCR'd: %q", parts[1])
	}

	if res.Metadata["parser"] != "local-pdf" {
		t.Fatalf("parser metadata = %q", res.Metadata["parser"])
	}
	if res.Metadata["pages"] != "2" {
		t.Fatalf("pages metadata = %q", res.Metadata["pages"])
	}
	if res.Metadata["ocr_pages"] != "1" {
		t.Fatalf("ocr_pages metadata = %q", res.Metadata["ocr_pages"])
	}
	for _, tool := range []string{"pdftotext", "pdftoppm", "tesseract", "pdfimages"} {
		if !strings.Contains(res.Metadata["tools"], tool) {
			t.Fatalf("tools metadata %q missing %s", res.Metadata["tools"], tool)
		}
	}

	if len(res.ImageRefs) != 2 {
		t.Fatalf("got %d image refs, want 2", len(res.ImageRefs))
	}
	if !strings.Contains(md, "![page 1 image 1](images/page1_image1.png)") {
		t.Fatalf("page 1 image markdown missing: %q", md)
	}
	if !strings.Contains(md, "![page 2 image 1](images/page2_image1.png)") {
		t.Fatalf("page 2 image markdown missing: %q", md)
	}
	for _, ref := range res.ImageRefs {
		if ref.Filename == "" || ref.MimeType == "" || len(ref.ImageData) == 0 {
			t.Fatalf("incomplete image ref: %+v", ref)
		}
	}

	// Every temp file the parser created must be gone.
	entries, err := os.ReadDir(tmpRoot)
	if err != nil {
		t.Fatalf("read tmp root: %v", err)
	}
	if len(entries) != 0 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Fatalf("temp dirs leaked: %v", names)
	}
}

func TestLocalPDFOCRMaxPagesDisablesOCR(t *testing.T) {
	bin := fakePDFTools(t)
	t.Setenv("PATH", bin)
	t.Setenv("WEKNORA_PDF_OCR_MAX_PAGES", "0")
	t.Setenv("WEKNORA_PDF_OCR_LANG", "")
	t.Setenv("FAKE_TESS_FAIL_CHI", "")
	t.Setenv("TMPDIR", t.TempDir())

	res, err := pdfToResult(context.Background(), &types.ReadRequest{
		FileName: "scan.pdf", FileType: "pdf", FileContent: []byte("%PDF"),
	})
	if err != nil {
		t.Fatalf("pdfToResult: %v", err)
	}
	if strings.Contains(res.MarkdownContent, "SCANNED-OCR-TEXT") {
		t.Fatalf("OCR ran despite cap 0: %q", res.MarkdownContent)
	}
	if !strings.Contains(res.MarkdownContent, "Short") {
		t.Fatalf("short page text lost: %q", res.MarkdownContent)
	}
	if res.Metadata["ocr_pages"] != "0" {
		t.Fatalf("ocr_pages = %q", res.Metadata["ocr_pages"])
	}
}

func TestLocalPDFImageCountCap(t *testing.T) {
	bin := t.TempDir()
	writeFakePDFTool(t, bin, "pdftotext", `printf 'A page with more than forty non-space characters is trusted and never OCR targeted here.\n\f'`)
	writeFakePDFTool(t, bin, "pdfimages", `if [ "$1" = "-list" ]; then
  exit 0
fi
for a in "$@"; do prefix="$a"; done
i=0
while [ $i -lt 40 ]; do
  printf 'IMAGE-%03d-%01000d' "$i" 0 > "$(printf '%s-%03d.png' "$prefix" "$i")"
  i=$((i+1))
done`)
	t.Setenv("PATH", bin)
	t.Setenv("WEKNORA_PDF_OCR_MAX_PAGES", "0")
	t.Setenv("TMPDIR", t.TempDir())

	res, err := pdfToResult(context.Background(), &types.ReadRequest{
		FileName: "many.pdf", FileType: "pdf", FileContent: []byte("%PDF"),
	})
	if err != nil {
		t.Fatalf("pdfToResult: %v", err)
	}
	if len(res.ImageRefs) != maxLocalPDFImages {
		t.Fatalf("got %d image refs, want cap %d", len(res.ImageRefs), maxLocalPDFImages)
	}
	if res.Metadata["images"] != "30" {
		t.Fatalf("images metadata = %q", res.Metadata["images"])
	}
	if !strings.Contains(res.MarkdownContent, "![page 1 image 1]") {
		t.Fatalf("image markdown missing: %q", res.MarkdownContent)
	}
}

func TestLocalPDFMissingTools(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := pdfToResult(context.Background(), &types.ReadRequest{
		FileName: "x.pdf", FileType: "pdf", FileContent: []byte("%PDF"),
	})
	if err == nil {
		t.Fatal("expected error without poppler")
	}
	msg := err.Error()
	if !strings.Contains(msg, "pdftotext") || !strings.Contains(msg, "poppler-utils") {
		t.Fatalf("error not descriptive: %v", err)
	}
}

func TestLocalPDFContextCanceled(t *testing.T) {
	bin := fakePDFTools(t)
	t.Setenv("PATH", bin)
	t.Setenv("TMPDIR", t.TempDir())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := pdfToResult(ctx, &types.ReadRequest{
		FileName: "x.pdf", FileType: "pdf", FileContent: []byte("%PDF"),
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}

func TestLocalPDFNoImagesToolStillParses(t *testing.T) {
	bin := t.TempDir()
	writeFakePDFTool(t, bin, "pdftotext", `printf 'A page with a text layer and no image extractor available for it at all.\n\f'`)
	t.Setenv("PATH", bin)
	t.Setenv("WEKNORA_PDF_OCR_MAX_PAGES", "0")
	t.Setenv("TMPDIR", t.TempDir())

	res, err := pdfToResult(context.Background(), &types.ReadRequest{
		FileName: "plain.pdf", FileType: "pdf", FileContent: []byte("%PDF"),
	})
	if err != nil {
		t.Fatalf("pdfToResult: %v", err)
	}
	if !strings.Contains(res.MarkdownContent, "text layer") {
		t.Fatalf("text lost: %q", res.MarkdownContent)
	}
	if _, ok := res.Metadata["images_note"]; !ok {
		t.Fatalf("missing images_note metadata: %v", res.Metadata)
	}
}

func TestSplitLocalPDFPages(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"one\ftwo\f", 2},
		{"one\ftwo", 2},
		{"\f\f\f", 3},
		{"", 0},
	}
	for _, tc := range cases {
		if got := len(splitLocalPDFPages([]byte(tc.in))); got != tc.want {
			t.Fatalf("split(%q) = %d pages, want %d", tc.in, got, tc.want)
		}
	}
}

func TestLocalPDFTruncateUTF8(t *testing.T) {
	s := "aaa" + "\u00e9\u00e9" // 3 + 4 bytes; cutting at 4 must not split the rune
	got := truncateUTF8(s, 4)
	if got != "aaa" {
		t.Fatalf("truncateUTF8 = %q", got)
	}
}

func TestApplyPDFHeadingsRestoresLevels(t *testing.T) {
	pages := []string{"第一章 总则\n正文内容\n1.1 表格\n表格内容"}
	headings := []pdfHeading{
		{Page: 1, Text: "第一章 总则", Level: 1},
		{Page: 1, Text: "1.1 表格", Level: 2},
	}
	got := applyPDFHeadings(pages, headings)
	if !strings.Contains(got[0], "# 第一章 总则") || !strings.Contains(got[0], "## 1.1 表格") {
		t.Fatalf("headings not restored: %q", got[0])
	}
	if strings.HasPrefix(strings.TrimSpace(strings.Split(got[0], "\n")[1]), "#") {
		t.Fatalf("body line was marked as heading: %q", got[0])
	}
}

func TestDetectPDFHeadingsUsesFontSize(t *testing.T) {
	bin := t.TempDir()
	writeFakePDFTool(t, bin, "pdftohtml", `printf '%s' '<pdf2xml><page number="1"><fontspec id="0" size="36"/><fontspec id="1" size="18"/><text top="72" left="50" font="0">第⼀章</text><text top="72" left="140" font="0">总则</text><text top="140" left="50" font="1">正文内容正文内容正文内容正文内容正文内容正文内容正文内容正文内容</text><text top="200" left="50" font="0">小节</text></page></pdf2xml>'`)
	t.Setenv("PATH", bin)

	got, _ := analyzePDFXML(context.Background(), "fake.pdf")
	if len(got) != 2 {
		t.Fatalf("got %d headings, want 2: %+v", len(got), got)
	}
	if got[0].Text != "第一章 总则" || got[0].Level != 1 {
		t.Fatalf("top heading = %+v", got[0])
	}
	if got[1].Text != "小节" || got[1].Level != 1 {
		t.Fatalf("second heading = %+v", got[1])
	}
}
