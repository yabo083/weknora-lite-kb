package docparser

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalOCRImage(t *testing.T) {
	bin := t.TempDir()
	writeFakePDFTool(t, bin, "tesseract", `lang=""
prev=""
for a in "$@"; do
  if [ "$prev" = "-l" ]; then lang="$a"; fi
  prev="$a"
done
case "$lang" in
  *chi_sim*) exit 1 ;;
esac
echo "  recognized text  "`)
	t.Setenv("PATH", bin)
	t.Setenv("WEKNORA_PDF_OCR_LANG", "")
	t.Setenv("TMPDIR", t.TempDir())

	if !localOCRImageAvailable() {
		t.Fatal("localOCRImageAvailable = false with fake tesseract on PATH")
	}
	text, err := localOCRImage(context.Background(), []byte("png"))
	if err != nil {
		t.Fatalf("localOCRImage: %v", err)
	}
	if text != "recognized text" {
		t.Fatalf("got %q", text)
	}
}

func TestLocalOCRImageMissingTool(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if localOCRImageAvailable() {
		t.Fatal("localOCRImageAvailable = true without tesseract")
	}
	_, err := localOCRImage(context.Background(), []byte("png"))
	if err == nil || !strings.Contains(err.Error(), "tesseract") {
		t.Fatalf("got %v, want tesseract-missing error", err)
	}
}

func TestCleanOCRCJKSpaces(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"量 子 纠 缠", "量子纠缠"},
		{"量子 ，纠 缠 。", "量子，纠缠。"},
		{"FTS5 是 全文 检索", "FTS5 是全文检索"},
		{"量子\n纠 缠", "量子\n纠缠"},
		{"中文 English 混排", "中文 English 混排"},
		{"本 知识 库", "本知识库"},
		{"ChatLuna Lite", "ChatLuna Lite"},
		{"潮汐\t锁定", "潮汐锁定"},
	}
	for _, tc := range cases {
		if got := cleanOCRCJKSpaces(tc.in); got != tc.want {
			t.Fatalf("cleanOCRCJKSpaces(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPreprocessOCRImagePadsAndUpscales(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 300, 200))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	src.Set(0, 0, color.RGBA{R: 255, A: 255})

	out := preprocessOCRImage(src)
	bounds := out.Bounds()
	if bounds.Dx() != 300*2+2*localOCRPadPixels || bounds.Dy() != 200*2+2*localOCRPadPixels {
		t.Fatalf("bounds = %v, want %dx%d", bounds, 300*2+2*localOCRPadPixels, 200*2+2*localOCRPadPixels)
	}
	if r, g, b, _ := out.At(0, 0).RGBA(); r != 0xffff || g != 0xffff || b != 0xffff {
		t.Fatalf("border pixel is not white: %d %d %d", r, g, b)
	}
	// The first source pixel lands at the padded origin and fills a 2x2 block.
	for _, point := range []image.Point{
		{X: localOCRPadPixels, Y: localOCRPadPixels},
		{X: localOCRPadPixels + 1, Y: localOCRPadPixels},
		{X: localOCRPadPixels, Y: localOCRPadPixels + 1},
		{X: localOCRPadPixels + 1, Y: localOCRPadPixels + 1},
	} {
		if r, _, _, _ := out.At(point.X, point.Y).RGBA(); r < 0xf000 {
			t.Fatalf("upscaled pixel at %v is not red: %d", point, r)
		}
	}
}

func TestPreprocessOCRImageKeepsLargeSizeAndPads(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1800, 700))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	src.Set(0, 0, color.RGBA{R: 255, A: 255})

	out := preprocessOCRImage(src)
	bounds := out.Bounds()
	if bounds.Dx() != 1800+2*localOCRPadPixels || bounds.Dy() != 700+2*localOCRPadPixels {
		t.Fatalf("bounds = %v, want %dx%d", bounds, 1800+2*localOCRPadPixels, 700+2*localOCRPadPixels)
	}
	if r, g, b, _ := out.At(localOCRPadPixels, localOCRPadPixels).RGBA(); r < 0xf000 || g > 0x1000 || b > 0x1000 {
		t.Fatalf("clipped content pixel not preserved: %d %d %d", r, g, b)
	}
}

func TestPreprocessOCRImageCleanMarginsSkipsPad(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1200, 1600))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	src.Set(100, 100, color.RGBA{R: 255, A: 255})

	out := preprocessOCRImage(src)
	bounds := out.Bounds()
	if bounds.Dx() != 1200*2 || bounds.Dy() != 1600*2 {
		t.Fatalf("bounds = %v, want 2400x3200 without a redundant border", bounds)
	}
	if r, _, _, _ := out.At(200, 200).RGBA(); r < 0xf000 {
		t.Fatalf("scaled content pixel not preserved: %d", r)
	}
}

func TestPreprocessOCRImageUpscalesMediumScreenshot(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 1200, 1600))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	src.Set(0, 0, color.RGBA{R: 255, A: 255})

	out := preprocessOCRImage(src)
	bounds := out.Bounds()
	if bounds.Dx() != 1200*2+2*localOCRPadPixels || bounds.Dy() != 1600*2+2*localOCRPadPixels {
		t.Fatalf("bounds = %v, want %dx%d", bounds, 1200*2+2*localOCRPadPixels, 1600*2+2*localOCRPadPixels)
	}
	if r, _, _, _ := out.At(localOCRPadPixels, localOCRPadPixels).RGBA(); r < 0xf000 {
		t.Fatalf("upscaled content pixel not preserved: %d", r)
	}
	if r, g, b, _ := out.At(0, 0).RGBA(); r != 0xffff || g != 0xffff || b != 0xffff {
		t.Fatalf("border pixel is not white: %d %d %d", r, g, b)
	}
}

func TestOCRPreprocessPixelCap(t *testing.T) {
	if width, height := ocrTargetSize(1200, 1600); width != 2400 || height != 3200 {
		t.Fatalf("1200x1600 target = %dx%d, want 2400x3200", width, height)
	}
	if width, height := ocrTargetSize(1800, 700); width != 1800 || height != 700 {
		t.Fatalf("1800x700 target = %dx%d, want no upscale", width, height)
	}
	for _, size := range [][2]int{{1790, 1790}, {4000, 4000}} {
		width, height := ocrTargetSize(size[0], size[1])
		if width*height > localOCRMaxPixels {
			t.Fatalf("%v target = %dx%d exceeds %d pixels", size, width, height, localOCRMaxPixels)
		}
		if width <= 0 || height <= 0 {
			t.Fatalf("%v produced empty target %dx%d", size, width, height)
		}
	}
	// A capped 2x upscale still grows the image; a huge source is reduced.
	if width, height := ocrTargetSize(1790, 1790); width <= 1790 || height <= 1790 {
		t.Fatalf("capped upscale did not grow: %dx%d", width, height)
	}
	if width, height := ocrTargetSize(4000, 4000); width >= 4000 || height >= 4000 {
		t.Fatalf("huge source not downscaled: %dx%d", width, height)
	}
}

func TestPreprocessOCRImageFile(t *testing.T) {
	dir := t.TempDir()
	src := image.NewRGBA(image.Rect(0, 0, 100, 50))
	draw.Draw(src, src.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	src.Set(0, 0, color.RGBA{R: 255, A: 255})
	srcPath := filepath.Join(dir, "src.png")
	file, err := os.Create(srcPath)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := png.Encode(file, src); err != nil {
		t.Fatalf("encode: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	dstPath := filepath.Join(dir, "dst.png")
	changed, err := preprocessOCRImageFile(srcPath, dstPath)
	if err != nil {
		t.Fatalf("preprocessOCRImageFile: %v", err)
	}
	if !changed {
		t.Fatal("preprocessOCRImageFile reported no change for a clipped image")
	}
	decoded, err := os.Open(dstPath)
	if err != nil {
		t.Fatalf("open processed: %v", err)
	}
	defer func() { _ = decoded.Close() }()
	img, _, err := image.Decode(decoded)
	if err != nil {
		t.Fatalf("decode processed: %v", err)
	}
	want := image.Rect(0, 0, 100*2+2*localOCRPadPixels, 50*2+2*localOCRPadPixels)
	if img.Bounds() != want {
		t.Fatalf("processed bounds = %v, want %v", img.Bounds(), want)
	}
}

func TestLocalPDFOCRLangDetection(t *testing.T) {
	cases := []struct {
		name string
		list string
		want string
	}{
		{"chi and eng", `printf 'List of available languages (2):\nchi_sim\neng\n'`, "chi_sim+eng"},
		{"chi only", `printf 'List of available languages (1):\nchi_sim\n'`, "chi_sim"},
		{"eng only", `printf 'List of available languages (1):\neng\n'`, "eng"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bin := t.TempDir()
			writeFakePDFTool(t, bin, "tesseract", `if [ "$1" = "--list-langs" ]; then
`+tc.list+`
  exit 0
fi
echo ok`)
			t.Setenv("PATH", bin)
			t.Setenv("WEKNORA_PDF_OCR_LANG", "")
			t.Setenv("WEKNORA_TESSDATA_DIR", "")
			if got := localPDFOCRLang(); got != tc.want {
				t.Fatalf("localPDFOCRLang = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOCRTesseractPassesTessdataAndPSM(t *testing.T) {
	bin := t.TempDir()
	writeFakePDFTool(t, bin, "tesseract", `if [ "$1" = "--list-langs" ]; then exit 0; fi
printf '%s\n' "$@" > "$ARGS_FILE"
printf 'tessdata=%s\n' "$TESSDATA_PREFIX" >> "$ARGS_FILE"
printf '量 子 纠 缠'`)
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	tessdata := t.TempDir()
	writeTraineddata(t, tessdata, "chi_sim.traineddata", "eng.traineddata")
	t.Setenv("PATH", bin)
	t.Setenv("WEKNORA_PDF_OCR_LANG", "")
	t.Setenv("WEKNORA_TESSDATA_DIR", tessdata)
	t.Setenv("WEKNORA_PDF_OCR_PSM", "")
	t.Setenv("ARGS_FILE", argsFile)
	t.Setenv("TMPDIR", t.TempDir())

	text, err := localOCRImage(context.Background(), testOCRPNG(t))
	if err != nil {
		t.Fatalf("localOCRImage: %v", err)
	}
	if text != "量子纠缠" {
		t.Fatalf("text = %q, want cleaned CJK", text)
	}
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read args: %v", err)
	}
	args := string(raw)
	for _, want := range []string{"--oem", "--psm", "chi_sim", "tessdata=" + tessdata} {
		if !strings.Contains(args, want) {
			t.Fatalf("tesseract args missing %q:\n%s", want, args)
		}
	}
	if !strings.Contains(args, "--psm\n4\n") {
		t.Fatalf("default page segmentation mode is not 4:\n%s", args)
	}

	// An explicit WEKNORA_PDF_OCR_PSM must still win over the default.
	if err := os.WriteFile(argsFile, nil, 0o600); err != nil {
		t.Fatalf("reset args: %v", err)
	}
	t.Setenv("WEKNORA_PDF_OCR_PSM", "3")
	if _, err := localOCRImage(context.Background(), testOCRPNG(t)); err != nil {
		t.Fatalf("localOCRImage with PSM override: %v", err)
	}
	raw, err = os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read overridden args: %v", err)
	}
	if !strings.Contains(string(raw), "--psm\n3\n") {
		t.Fatalf("PSM override not honored:\n%s", raw)
	}
}

func TestOCREmptyResultRetriesPSM6(t *testing.T) {
	bin := t.TempDir()
	writeFakePDFTool(t, bin, "tesseract", `if [ "$1" = "--list-langs" ]; then exit 0; fi
psm=""
prev=""
for a in "$@"; do
  if [ "$prev" = "--psm" ]; then psm="$a"; fi
  prev="$a"
done
if [ "$psm" = "6" ]; then printf 'retry text'; fi`)
	t.Setenv("PATH", bin)
	t.Setenv("WEKNORA_PDF_OCR_LANG", "")
	t.Setenv("WEKNORA_TESSDATA_DIR", "")
	t.Setenv("WEKNORA_PDF_OCR_PSM", "")
	t.Setenv("TMPDIR", t.TempDir())

	text, err := localOCRImage(context.Background(), testOCRPNG(t))
	if err != nil {
		t.Fatalf("localOCRImage: %v", err)
	}
	if text != "retry text" {
		t.Fatalf("text = %q, want PSM 6 retry output", text)
	}
}

// testOCRPNG encodes a small real PNG so the preprocessing path runs.
func testOCRPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	draw.Draw(img, img.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	var buf strings.Builder
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
	return []byte(buf.String())
}
