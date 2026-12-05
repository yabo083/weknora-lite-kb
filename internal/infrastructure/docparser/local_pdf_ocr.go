package docparser

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Local OCR tuning. The recognizer is a host tesseract binary, so these knobs
// stay environment driven instead of requiring a rebuild.
const (
	defaultLocalPDFOCRLang = "chi_sim"
	localPDFOCRLangEnv     = "WEKNORA_PDF_OCR_LANG"

	// localPDFTessdataDirEnv points tesseract at an alternate tessdata
	// directory, e.g. an upgraded tessdata_best pack.
	localPDFTessdataDirEnv = "WEKNORA_TESSDATA_DIR"

	// localPDFOCRPSMEnv overrides the page segmentation mode.
	localPDFOCRPSMEnv = "WEKNORA_PDF_OCR_PSM"

	// defaultLocalPDFOCRPSM uses single-column segmentation: screenshots of
	// Chinese text recognize far more accurately under PSM 4 than under the
	// automatic PSM 3, which splits dense CJK layouts into wrong blocks.
	defaultLocalPDFOCRPSM = "4"

	// localPDFOCRPSMRetry is used once when the default pass recognizes
	// nothing; PSM 6 treats the image as one uniform block of text.
	localPDFOCRPSMRetry = "6"

	// localOCRPadPixels is the white border added when ink touches an image
	// edge, because Tesseract loses glyphs that are clipped there.
	localOCRPadPixels = 16

	// localOCRMinSide triggers a 2x upscale; tiny screenshots and thumbnails
	// otherwise feed the LSTM model too few pixels per glyph.
	localOCRMinSide = 600

	// localOCRMaxUpscaleSide also triggers a 2x upscale for medium screenshots
	// (e.g. 1200x1600 CJK pages) whose glyphs stay below the recognizer's
	// comfortable size.
	localOCRMaxUpscaleSide = 1800

	// localOCRMaxPixels bounds the preprocessed content (the border is extra),
	// so an upscale or a huge source can never balloon the OCR image.
	localOCRMaxPixels = 12_000_000
)

// localOCRTraineddataFiles are the language packs the KB-only package bundles
// (tessdata_best). OCR readiness requires both; discovery accepts any pack so a
// partial host installation still gets used.
var localOCRTraineddataFiles = [...]string{"chi_sim.traineddata", "eng.traineddata"}

// LocalOCRHealth is the OCR section of the /health payload. It never carries
// credentials: only host paths and booleans.
type LocalOCRHealth struct {
	Ready          bool   `json:"ready"`
	Engine         string `json:"engine"`
	TessdataDir    string `json:"tessdataDir"`
	TesseractFound bool   `json:"tesseractFound"`
	PdftoppmFound  bool   `json:"pdftoppmFound"`
}

// LocalOCRHealthSnapshot reports host OCR readiness: tesseract on PATH plus
// both bundled language packs. pdftoppm is reported for scanned PDFs but is
// not required for readiness.
func LocalOCRHealthSnapshot() LocalOCRHealth {
	_, tesseractErr := exec.LookPath("tesseract")
	_, pdftoppmErr := exec.LookPath("pdftoppm")
	dir := discoverTessdataDir()
	status := LocalOCRHealth{
		Engine:         "tesseract",
		TessdataDir:    dir,
		TesseractFound: tesseractErr == nil,
		PdftoppmFound:  pdftoppmErr == nil,
	}
	status.Ready = status.TesseractFound && ocrLanguagePacksDiscoverable(dir)
	return status
}

// ocrLanguagePacksDiscoverable reports whether chi_sim and eng resolve: by file
// in an explicit/bundled tessdata dir, otherwise through tesseract's own
// language list (the system default).
func ocrLanguagePacksDiscoverable(dir string) bool {
	if dir != "" {
		for _, name := range localOCRTraineddataFiles {
			if !hasTraineddataFile(dir, name) {
				return false
			}
		}
		return true
	}
	langs := installedOCRLanguages()
	return langs["chi_sim"] && langs["eng"]
}

// hasTraineddataFile reports whether dir holds a non-empty traineddata file.
func hasTraineddataFile(dir, name string) bool {
	info, err := os.Stat(filepath.Join(dir, name))
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// hasAnyTraineddata reports whether dir looks like a tessdata directory.
func hasAnyTraineddata(dir string) bool {
	for _, name := range localOCRTraineddataFiles {
		if hasTraineddataFile(dir, name) {
			return true
		}
	}
	return false
}

// tessdataCandidateDirs returns the tessdata lookup order. The bundled package
// layout puts tessdata next to the executable, so no environment is needed.
func tessdataCandidateDirs(explicitDir, exePath, workingDir string) []string {
	candidates := make([]string, 0, 3)
	if explicitDir != "" {
		candidates = append(candidates, explicitDir)
	}
	if exePath != "" {
		candidates = append(candidates, filepath.Join(filepath.Dir(exePath), "tessdata"))
	}
	if workingDir != "" {
		candidates = append(candidates, filepath.Join(workingDir, "tessdata"))
	}
	return candidates
}

// resolveTessdataDir returns the first candidate directory that holds language
// packs, or "" to leave tesseract's system default in place.
func resolveTessdataDir(explicitDir, exePath, workingDir string) string {
	for _, dir := range tessdataCandidateDirs(explicitDir, exePath, workingDir) {
		if hasAnyTraineddata(dir) {
			return dir
		}
	}
	return ""
}

var tessdataDiscovery struct {
	mu  sync.Mutex
	key string
	dir string
}

// discoverTessdataDir resolves and caches the tessdata directory for the
// process. The cache key covers every input, so tests that change the explicit
// directory see a fresh resolution.
func discoverTessdataDir() string {
	explicit := strings.TrimSpace(os.Getenv(localPDFTessdataDirEnv))
	exePath, _ := os.Executable()
	workingDir, _ := os.Getwd()
	key := explicit + "\x00" + exePath + "\x00" + workingDir

	tessdataDiscovery.mu.Lock()
	defer tessdataDiscovery.mu.Unlock()
	if tessdataDiscovery.key == key {
		return tessdataDiscovery.dir
	}
	dir := resolveTessdataDir(explicit, exePath, workingDir)
	tessdataDiscovery.key = key
	tessdataDiscovery.dir = dir
	return dir
}

// tesseractEnv returns the child environment for tesseract, pointing
// TESSDATA_PREFIX at the discovered tessdata directory. It is nil when nothing
// was discovered, so the binary keeps its default lookup.
func tesseractEnv() []string {
	dir := discoverTessdataDir()
	if dir == "" {
		return nil
	}
	return envWithTessdataPrefix(os.Environ(), dir)
}

// envWithTessdataPrefix replaces any inherited TESSDATA_PREFIX with dir.
func envWithTessdataPrefix(environ []string, dir string) []string {
	env := make([]string, 0, len(environ)+1)
	for _, entry := range environ {
		if strings.HasPrefix(entry, "TESSDATA_PREFIX=") {
			continue
		}
		env = append(env, entry)
	}
	return append(env, "TESSDATA_PREFIX="+dir)
}

// localPDFOCRPSM reads WEKNORA_PDF_OCR_PSM. Unset or invalid values keep the
// default page segmentation mode.
func localPDFOCRPSM() string {
	raw := strings.TrimSpace(os.Getenv(localPDFOCRPSMEnv))
	if raw == "" {
		return defaultLocalPDFOCRPSM
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > 13 {
		return defaultLocalPDFOCRPSM
	}
	return strconv.Itoa(n)
}

var ocrLangDetection struct {
	mu   sync.Mutex
	key  string
	lang string
}

// localPDFOCRLang returns the recognition language: WEKNORA_PDF_OCR_LANG when
// set, otherwise chi_sim+eng when both packs are installed, then the single
// pack that exists, then the chi_sim default.
func localPDFOCRLang() string {
	if lang := strings.TrimSpace(os.Getenv(localPDFOCRLangEnv)); lang != "" {
		return lang
	}
	path, err := exec.LookPath("tesseract")
	if err != nil {
		return defaultLocalPDFOCRLang
	}
	key := path + "\x00" + discoverTessdataDir()
	ocrLangDetection.mu.Lock()
	defer ocrLangDetection.mu.Unlock()
	if ocrLangDetection.key == key && ocrLangDetection.lang != "" {
		return ocrLangDetection.lang
	}
	lang := detectLocalPDFOCRLang()
	ocrLangDetection.key = key
	ocrLangDetection.lang = lang
	return lang
}

// detectLocalPDFOCRLang asks tesseract which packs are installed.
func detectLocalPDFOCRLang() string {
	langs := installedOCRLanguages()
	switch {
	case langs["chi_sim"] && langs["eng"]:
		return "chi_sim+eng"
	case langs["chi_sim"]:
		return "chi_sim"
	case langs["eng"]:
		return "eng"
	default:
		return defaultLocalPDFOCRLang
	}
}

// installedOCRLanguages parses `tesseract --list-langs`, which writes the list
// to stdout on current versions and to stderr on older ones.
func installedOCRLanguages() map[string]bool {
	out, stderr, err := runLocalPDFCommandEnv(context.Background(), tesseractEnv(), "tesseract", "--list-langs")
	if err != nil {
		return nil
	}
	langs := make(map[string]bool)
	for _, line := range strings.Split(string(out)+"\n"+string(stderr), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) != 1 {
			continue
		}
		name := fields[0]
		if strings.ContainsAny(name, ":/\\") || strings.HasSuffix(name, ":") {
			continue
		}
		langs[name] = true
	}
	return langs
}

// runOCRTesseract recognizes one image with the LSTM engine and a fixed page
// segmentation mode.
func runOCRTesseract(ctx context.Context, path, lang, psm string) (string, error) {
	out, stderr, err := runLocalPDFCommandEnv(ctx, tesseractEnv(), "tesseract",
		path, "stdout", "-l", lang, "--oem", "1", "--psm", psm)
	if err != nil {
		return "", fmt.Errorf("tesseract: %s: %w", localPDFStderr(stderr, err), err)
	}
	return string(out), nil
}

// preprocessOCRImageData decodes image bytes, pads and optionally upscales
// them, and re-encodes as PNG. It reports false when the bytes are not a
// decodable image or when the image needs neither scaling nor padding, so
// callers can fall back to the original file.
func preprocessOCRImageData(data []byte) ([]byte, bool) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil || !ocrNeedsPreprocess(src) {
		return nil, false
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, preprocessOCRImage(src)); err != nil {
		return nil, false
	}
	return buf.Bytes(), true
}

// preprocessOCRImageFile writes a scaled (and clipped-edge padded) copy of src
// to dst. It reports false without touching dst when preprocessing would not
// change the image.
func preprocessOCRImageFile(src, dst string) (bool, error) {
	input, err := os.Open(src)
	if err != nil {
		return false, err
	}
	defer func() { _ = input.Close() }()
	img, _, err := image.Decode(input)
	if err != nil {
		return false, err
	}
	if !ocrNeedsPreprocess(img) {
		return false, nil
	}
	output, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return false, err
	}
	encodeErr := png.Encode(output, preprocessOCRImage(img))
	closeErr := output.Close()
	if encodeErr != nil || closeErr != nil {
		_ = os.Remove(dst)
		if encodeErr != nil {
			return false, encodeErr
		}
		return false, closeErr
	}
	return true, nil
}

// ocrNeedsPreprocess reports whether scaling or edge padding would change the
// image.
func ocrNeedsPreprocess(src image.Image) bool {
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	targetWidth, targetHeight := ocrTargetSize(width, height)
	return targetWidth != width || targetHeight != height || ocrImageTouchesEdge(bounds, src)
}

// preprocessOCRImage scales the content up for small and medium images and
// adds a white border only when glyphs sit on an outer edge (the clipped
// screenshots the border exists for). Padded pages keep Tesseract's line
// geometry untouched on the common already-margined case, where shifting the
// page can change recognition.
func preprocessOCRImage(src image.Image) image.Image {
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return src
	}
	targetWidth, targetHeight := ocrTargetSize(width, height)
	pad := 0
	if ocrImageTouchesEdge(bounds, src) {
		pad = localOCRPadPixels
	}
	if targetWidth == width && targetHeight == height && pad == 0 {
		return src
	}
	dstWidth := targetWidth + 2*pad
	dstHeight := targetHeight + 2*pad
	dst := image.NewRGBA(image.Rect(0, 0, dstWidth, dstHeight))
	draw.Draw(dst, dst.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	if targetWidth == width && targetHeight == height {
		draw.Draw(dst,
			image.Rect(pad, pad, pad+width, pad+height),
			src, bounds.Min, draw.Src)
		return dst
	}
	// Nearest-neighbour scaling keeps glyph edges crisp; image/draw has no
	// scaler, so map each destination pixel back to its source pixel.
	for y := range targetHeight {
		srcY := bounds.Min.Y + y*height/targetHeight
		destY := pad + y
		for x := range targetWidth {
			dst.Set(pad+x, destY, src.At(bounds.Min.X+x*width/targetWidth, srcY))
		}
	}
	return dst
}

// ocrImageTouchesEdge reports whether the source has ink on its outermost
// pixel row or column, the case where cropping clips glyphs.
func ocrImageTouchesEdge(bounds image.Rectangle, src image.Image) bool {
	if bounds.Empty() {
		return false
	}
	for x := bounds.Min.X; x < bounds.Max.X; x++ {
		if isOCRDarkPixel(src.At(x, bounds.Min.Y)) || isOCRDarkPixel(src.At(x, bounds.Max.Y-1)) {
			return true
		}
	}
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		if isOCRDarkPixel(src.At(bounds.Min.X, y)) || isOCRDarkPixel(src.At(bounds.Max.X-1, y)) {
			return true
		}
	}
	return false
}

// isOCRDarkPixel treats transparent and non-white pixels as content.
func isOCRDarkPixel(pixel color.Color) bool {
	r, g, b, a := pixel.RGBA()
	if a < 0xffff {
		return true
	}
	return r+g+b < 3*0xf000
}

// ocrTargetSize returns the content size after the OCR scale rule: 2x for
// images under 600px or under 1800px on the long side, otherwise 1x. Any
// result above localOCRMaxPixels is scaled down to the cap.
func ocrTargetSize(width, height int) (int, int) {
	if width <= 0 || height <= 0 {
		return width, height
	}
	scale := 1
	if width < localOCRMinSide || height < localOCRMinSide || max(width, height) < localOCRMaxUpscaleSide {
		scale = 2
	}
	targetWidth, targetHeight := width*scale, height*scale
	if targetWidth*targetHeight <= localOCRMaxPixels {
		return targetWidth, targetHeight
	}
	factor := math.Sqrt(float64(localOCRMaxPixels) / (float64(width) * float64(height)))
	targetWidth = max(int(float64(width)*factor), 1)
	targetHeight = max(int(float64(height)*factor), 1)
	for targetWidth*targetHeight > localOCRMaxPixels {
		if targetWidth >= targetHeight && targetWidth > 1 {
			targetWidth--
		} else if targetHeight > 1 {
			targetHeight--
		} else {
			break
		}
	}
	return targetWidth, targetHeight
}

// cleanOCRCJKSpaces removes the spaces Tesseract inserts between CJK
// characters and Chinese punctuation while leaving English spacing and line
// breaks untouched.
func cleanOCRCJKSpaces(text string) string {
	if text == "" {
		return text
	}
	var b strings.Builder
	b.Grow(len(text))
	runes := []rune(text)
	var prev rune
	for i := 0; i < len(runes); {
		r := runes[i]
		if !isOCRHorizontalSpace(r) {
			b.WriteRune(r)
			prev = r
			i++
			continue
		}
		j := i
		for j < len(runes) && isOCRHorizontalSpace(runes[j]) {
			j++
		}
		var next rune
		if j < len(runes) {
			next = runes[j]
		}
		if prev != 0 && next != 0 && isCJKRune(prev) && isCJKRune(next) {
			i = j
			continue
		}
		b.WriteString(string(runes[i:j]))
		i = j
	}
	return b.String()
}

// isOCRHorizontalSpace reports horizontal whitespace that OCR inserts between
// glyphs. Newlines are deliberately excluded so paragraph breaks survive.
func isOCRHorizontalSpace(r rune) bool {
	switch r {
	case ' ', '\t', '\u00a0', '\u3000':
		return true
	default:
		return false
	}
}

// isCJKRune reports whether a rune is a CJK ideograph, kana, Hangul syllable,
// or Chinese punctuation.
func isCJKRune(r rune) bool {
	switch {
	case r >= 0x2e80 && r <= 0x2fdf: // CJK radicals, Kangxi
		return true
	case r >= 0x3000 && r <= 0x303f: // CJK punctuation
		return true
	case r >= 0x3040 && r <= 0x30ff: // kana
		return true
	case r >= 0x31f0 && r <= 0x31ff: // katakana phonetic extensions
		return true
	case r >= 0x3400 && r <= 0x4dbf: // CJK extension A
		return true
	case r >= 0x4e00 && r <= 0x9fff: // CJK unified ideographs
		return true
	case r >= 0xa960 && r <= 0xa97f: // Hangul jamo extended A
		return true
	case r >= 0xac00 && r <= 0xd7af: // Hangul syllables
		return true
	case r >= 0xf900 && r <= 0xfaff: // CJK compatibility ideographs
		return true
	case r >= 0xfe10 && r <= 0xfe1f: // vertical forms
		return true
	case r >= 0xfe30 && r <= 0xfe4f: // CJK compatibility forms
		return true
	case r >= 0xff00 && r <= 0xffef: // fullwidth punctuation and forms
		return true
	case r >= 0x1f200 && r <= 0x1f2ff: // enclosed ideographic supplement
		return true
	case r >= 0x20000 && r <= 0x2fa1f: // CJK extensions B-F, compatibility supplement
		return true
	case r == '\u2010', r == '\u2013', r == '\u2014', r == '\u2015': // dashes
		return true
	case r >= '\u2018' && r <= '\u201f': // Chinese quotes
		return true
	case r == '\u2026', r == '\u00b7', r == '\u30fb': // ellipsis, middle dots
		return true
	default:
		return false
	}
}
