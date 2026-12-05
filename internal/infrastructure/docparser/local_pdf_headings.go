package docparser

import (
	"context"
	"encoding/xml"
	"math"
	"os/exec"
	"regexp"
	"sort"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// pdf2xml mirrors the subset of `pdftohtml -xml` used to recover headings.
// pdftotext gives clean reading order but no font sizes; the XML tree keeps
// them, so headings can be re-marked as Markdown instead of arriving as plain
// paragraphs in the chunk/toc pipeline.
type pdf2xmlDoc struct {
	Pages []pdf2xmlPage `xml:"page"`
}

type pdf2xmlPage struct {
	Number int            `xml:"number,attr"`
	Fonts  []pdf2xmlFont  `xml:"fontspec"`
	Texts  []pdf2xmlText  `xml:"text"`
	Images []pdf2xmlImage `xml:"image"`
}

type pdf2xmlFont struct {
	ID   int     `xml:"id,attr"`
	Size float64 `xml:"size,attr"`
}

type pdf2xmlText struct {
	Top      float64 `xml:"top,attr"`
	Left     float64 `xml:"left,attr"`
	Width    float64 `xml:"width,attr"`
	Height   float64 `xml:"height,attr"`
	Font     int     `xml:"font,attr"`
	InnerXML string  `xml:",innerxml"`
}

type pdf2xmlImage struct{}

// pdfHeading is one reconstructed heading and its target page.
type pdfHeading struct {
	Page  int
	Text  string
	Level int
}

var pdfXMLTagRe = regexp.MustCompile(`<[^>]*>`)

// analyzePDFXML runs pdftohtml once. It returns the headings and the table
// regions recovered from the same positioned text runs, so the /toc pipeline
// and the GFM table renderer share one subprocess. Both results are nil when
// the tool is not installed or the XML cannot be parsed; PDFs then keep their
// plain text.
func analyzePDFXML(ctx context.Context, input string) ([]pdfHeading, []pdfTable) {
	if _, err := exec.LookPath("pdftohtml"); err != nil {
		return nil, nil
	}
	out, _, err := runLocalPDFCommand(ctx, "pdftohtml", "-xml", "-stdout", "-i", "-q", input)
	if err != nil || len(out) == 0 || len(out) > maxLocalPDFMarkdownBytes {
		return nil, nil
	}
	var doc pdf2xmlDoc
	if err := xml.Unmarshal(out, &doc); err != nil {
		return nil, nil
	}
	var headings []pdfHeading
	var tables []pdfTable
	for _, page := range doc.Pages {
		pageHeadings, pageTables := analyzePDFXMLPage(page)
		headings = append(headings, pageHeadings...)
		tables = append(tables, pageTables...)
	}
	return headings, tables
}

// analyzePDFXMLPage recovers headings and tables from one pdftohtml page.
func analyzePDFXMLPage(page pdf2xmlPage) ([]pdfHeading, []pdfTable) {
	sizes := make(map[int]float64, len(page.Fonts))
	for _, font := range page.Fonts {
		sizes[font.ID] = font.Size
	}
	// Body size is the font that carries the most characters, not the
	// arithmetic median: a page of headings and one caption would otherwise
	// make the headings look like the body.
	weights := make(map[float64]int)
	for _, text := range page.Texts {
		if size := sizes[text.Font]; size > 0 {
			weights[size] += len([]rune(pdfXMLTagRe.ReplaceAllString(text.InnerXML, "")))
		}
	}
	median := 0.0
	bestWeight := -1
	for size, weight := range weights {
		if weight > bestWeight || (weight == bestWeight && (median == 0 || size < median)) {
			median = size
			bestWeight = weight
		}
	}

	runs := make([]pdfRun, 0, len(page.Texts))
	for _, text := range page.Texts {
		content := strings.TrimSpace(pdfXMLTagRe.ReplaceAllString(text.InnerXML, ""))
		content = strings.Join(strings.Fields(norm.NFKC.String(content)), " ")
		if content == "" {
			continue
		}
		size := sizes[text.Font]
		if size <= 0 {
			size = text.Height
		}
		if size <= 0 {
			size = 10
		}
		runs = append(runs, pdfRun{
			Top:    text.Top,
			Left:   text.Left,
			Width:  text.Width,
			Height: text.Height,
			Size:   size,
			Text:   content,
		})
	}

	// Heading-sized runs never seed a table, so a two-run title line cannot be
	// mistaken for a table row. When the page carries no font sizes at all,
	// every run is fair game for the geometric table pass.
	tableRuns := runs
	if median > 0 {
		tableRuns = make([]pdfRun, 0, len(runs))
		for _, run := range runs {
			if run.Size < median*1.35 {
				tableRuns = append(tableRuns, run)
			}
		}
	}
	tables := detectPDFTables(page.Number, tableRuns)
	if median <= 0 {
		return nil, tables
	}

	// Group runs that share a baseline within 3 units and are visibly larger
	// than body text. The title/heading runs on one line are separated by
	// positioning but belong to the same heading.
	type headingRun struct {
		top, left float64
		text      string
		size      float64
	}
	candidates := make([]headingRun, 0, len(page.Texts))
	for _, text := range page.Texts {
		size := sizes[text.Font]
		if size < median*1.35 {
			continue
		}
		content := strings.TrimSpace(pdfXMLTagRe.ReplaceAllString(text.InnerXML, ""))
		content = strings.Join(strings.Fields(norm.NFKC.String(content)), " ")
		if content == "" {
			continue
		}
		if pdfRunInsideTables(text.Top, text.Left, tables) {
			continue
		}
		candidates = append(candidates, headingRun{top: text.Top, left: text.Left, text: content, size: size})
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if math.Abs(candidates[i].top-candidates[j].top) > 3 {
			return candidates[i].top < candidates[j].top
		}
		return candidates[i].left < candidates[j].left
	})

	var headings []pdfHeading
	for i := 0; i < len(candidates); {
		j := i + 1
		title := candidates[i].text
		maxSize := candidates[i].size
		for j < len(candidates) && math.Abs(candidates[j].top-candidates[i].top) <= 3 {
			title += " " + candidates[j].text
			maxSize = math.Max(maxSize, candidates[j].size)
			j++
		}
		title = strings.Join(strings.Fields(norm.NFKC.String(title)), " ")
		if title != "" && len([]rune(title)) <= 80 {
			level := 2
			if maxSize >= median*1.75 {
				level = 1
			}
			headings = append(headings, pdfHeading{Page: page.Number, Text: title, Level: level})
		}
		i = j
	}
	return headings, tables
}

// pdfRunInsideTables reports whether a heading-sized run sits inside a
// recognized table region and must therefore not become a heading.
func pdfRunInsideTables(top, left float64, tables []pdfTable) bool {
	for _, table := range tables {
		if top >= table.top-2 && top <= table.bottom+2 &&
			left >= table.left-2 && left <= table.right+2 {
			return true
		}
	}
	return false
}

// applyPDFHeadings prefixes matching lines with Markdown hashes. Matching
// ignores whitespace and normalizes compatibility ideographs, because
// pdftohtml and pdftotext can disagree on those code points for the same run.
func applyPDFHeadings(pageTexts []string, headings []pdfHeading) []string {
	if len(headings) == 0 {
		return pageTexts
	}
	byPage := make(map[int][]pdfHeading)
	for _, heading := range headings {
		byPage[heading.Page] = append(byPage[heading.Page], heading)
	}
	for i, text := range pageTexts {
		page := i + 1
		lines := strings.Split(text, "\n")
		for _, heading := range byPage[page] {
			target := squashPDFHeading(heading.Text)
			if target == "" {
				continue
			}
			matched := false
			for lineIndex, line := range lines {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" || strings.HasPrefix(trimmed, "#") {
					continue
				}
				candidate := squashPDFHeading(trimmed)
				if candidate == target || strings.HasPrefix(candidate, target+" ") ||
					strings.HasSuffix(candidate, " "+target) || strings.Contains(candidate, " "+target+" ") {
					lines[lineIndex] = strings.Repeat("#", heading.Level) + " " + trimmed
					matched = true
					break
				}
			}
			if matched {
				continue
			}
		}
		pageTexts[i] = strings.Join(lines, "\n")
	}
	return pageTexts
}

// squashPDFHeading removes spacing and normalizes compatibility forms so a
// heading found in the XML can be located in the pdftotext line.
func squashPDFHeading(value string) string {
	value = norm.NFKC.String(strings.ToLower(strings.TrimSpace(value)))
	return strings.Join(strings.Fields(value), " ")
}
