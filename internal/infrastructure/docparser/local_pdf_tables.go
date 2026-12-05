package docparser

import (
	"math"
	"sort"
	"strings"
	"unicode/utf8"
)

// PDF table reconstruction reuses the coordinates that pdftohtml -xml already
// exposes, so a regular data table becomes GFM instead of a run of
// layout-spaced text. The thresholds are deliberately conservative: a table
// that cannot be reconstructed confidently keeps its plain text.
const (
	// pdfTableRowTopTolerance groups runs that share one visual row.
	pdfTableRowTopTolerance = 3.5

	// pdfTableColumnLeftTolerance is how far a cell's left edge may drift from
	// a column slot and still belong to that column.
	pdfTableColumnLeftTolerance = 12.0

	// pdfTableCellGapMin and pdfTableCellGapFactor split one visual row into
	// cells: a gap beyond either bound is a column boundary.
	pdfTableCellGapMin    = 10.0
	pdfTableCellGapFactor = 1.2

	// pdfTableMaxColumns keeps pathological pages out of the table pass.
	pdfTableMaxColumns = 12

	// pdfTableMinRows is the smallest block worth rendering as GFM.
	pdfTableMinRows = 2

	// pdfTableMinRowDensity is the share of rows that must hold two or more
	// cells; the rest may be rows whose other cells are empty in the XML.
	pdfTableMinRowDensity = 0.8

	// pdfTableMaxAverageCellRunes rejects double-column body text: a real
	// table's average cell is short.
	pdfTableMaxAverageCellRunes = 80

	// pdfTableNarrowColumnRunes is the same signal for a two-column block,
	// where long cells are almost always prose.
	pdfTableNarrowColumnRunes = 40.0

	// pdfTableCellProseRunes and pdfTableCellProsePunctuation mark a cell that
	// reads as a sentence rather than a value, and pdfTableCellLongRunes is a
	// hard length cap.
	pdfTableCellProseRunes       = 40
	pdfTableCellProsePunctuation = 3
	pdfTableCellLongRunes        = 120
)

// pdfRun is one positioned text run from the pdftohtml XML tree.
type pdfRun struct {
	Top    float64
	Left   float64
	Width  float64
	Height float64
	Size   float64
	Text   string
}

// pdfTableCell is one cell's horizontal span and text within a visual row.
type pdfTableCell struct {
	Left  float64
	Right float64
	Text  string
}

// pdfTableRow is one visual row: runs sharing a baseline, split into cells.
type pdfTableRow struct {
	Top    float64
	Bottom float64
	Size   float64
	Cells  []pdfTableCell
}

// pdfTable is a recognized table on one page. Rows are rendered values, left
// aligned with the detected column slots; the bounds keep table runs out of
// heading detection.
type pdfTable struct {
	Page int
	Rows [][]string

	top, bottom float64
	left, right float64
}

// detectPDFTables turns positioned text runs from one page into table blocks.
// It never lies about a paragraph: an ambiguous block is dropped.
func detectPDFTables(page int, runs []pdfRun) []pdfTable {
	rows := buildPDFTableRows(runs)
	if len(rows) < pdfTableMinRows {
		return nil
	}
	var tables []pdfTable
	for i := 0; i < len(rows); {
		if len(rows[i].Cells) < 2 {
			i++
			continue
		}
		// Grow the block while rows stay vertically tight. Sparse rows after
		// the header can be one collapsed run ("中文分词 FTS5"); buildPDFTable
		// splits those at the header slots or rejects the block.
		j := i + 1
		for j < len(rows) && pdfTableRowsAdjacent(rows[j-1], rows[j]) {
			j++
		}
		if table, ok := buildPDFTable(page, rows[i:j]); ok {
			tables = append(tables, table)
		}
		i = j
	}
	return tables
}

// buildPDFTableRows clusters runs into visual rows by their top coordinate,
// then splits each row into cells.
func buildPDFTableRows(runs []pdfRun) []pdfTableRow {
	if len(runs) == 0 {
		return nil
	}
	sorted := make([]pdfRun, len(runs))
	copy(sorted, runs)
	sort.SliceStable(sorted, func(i, j int) bool {
		if math.Abs(sorted[i].Top-sorted[j].Top) > pdfTableRowTopTolerance {
			return sorted[i].Top < sorted[j].Top
		}
		return sorted[i].Left < sorted[j].Left
	})
	var rows []pdfTableRow
	for i := 0; i < len(sorted); {
		j := i + 1
		for j < len(sorted) && math.Abs(sorted[j].Top-sorted[i].Top) <= pdfTableRowTopTolerance {
			j++
		}
		rowRuns := sorted[i:j]
		sort.SliceStable(rowRuns, func(a, b int) bool { return rowRuns[a].Left < rowRuns[b].Left })
		rows = append(rows, buildPDFTableRow(rowRuns))
		i = j
	}
	return rows
}

// buildPDFTableRow splits the runs of one baseline into cells on wide
// horizontal gaps and measures the row's extent.
func buildPDFTableRow(runs []pdfRun) pdfTableRow {
	row := pdfTableRow{Top: math.Inf(1)}
	for _, run := range runs {
		size := run.Size
		if size <= 0 {
			size = 10
		}
		width := run.Width
		if width <= 0 {
			width = estimatePDFRunWidth(run.Text, size)
		}
		right := run.Left + width
		bottom := run.Top + run.Height
		if run.Height <= 0 {
			bottom = run.Top + size
		}
		if run.Top < row.Top {
			row.Top = run.Top
		}
		if bottom > row.Bottom {
			row.Bottom = bottom
		}
		if size > row.Size {
			row.Size = size
		}
		if len(row.Cells) == 0 {
			row.Cells = append(row.Cells, pdfTableCell{Left: run.Left, Right: right, Text: run.Text})
			continue
		}
		cell := &row.Cells[len(row.Cells)-1]
		gap := run.Left - cell.Right
		threshold := math.Max(row.Size*pdfTableCellGapFactor, pdfTableCellGapMin)
		if gap > threshold {
			row.Cells = append(row.Cells, pdfTableCell{Left: run.Left, Right: right, Text: run.Text})
			continue
		}
		cell.Text = joinPDFCellText(cell.Text, run.Text)
		if right > cell.Right {
			cell.Right = right
		}
	}
	if math.IsInf(row.Top, 1) {
		row.Top = 0
	}
	return row
}

// estimatePDFRunWidth approximates a run's width when the XML omits it, using
// full em for CJK glyphs and half an em for Latin ones.
func estimatePDFRunWidth(text string, size float64) float64 {
	width := 0.0
	for _, r := range text {
		if isCJKRune(r) {
			width += size
		} else {
			width += size * 0.5
		}
	}
	return width
}

// joinPDFCellText joins fragments of one cell, keeping CJK fragments tight.
func joinPDFCellText(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	last, _ := utf8.DecodeLastRuneInString(a)
	first, _ := utf8.DecodeRuneInString(b)
	if isCJKRune(last) && isCJKRune(first) {
		return a + b
	}
	return a + " " + b
}

// pdfTableRowsAdjacent reports whether two rows are close enough to belong to
// the same table block rather than to separate paragraphs.
func pdfTableRowsAdjacent(prev, next pdfTableRow) bool {
	gap := next.Top - prev.Top
	if gap <= 0 {
		return false
	}
	limit := math.Max(prev.Size, next.Size)*3 + 8
	return gap <= limit
}

// buildPDFTable validates a candidate block, assigns cells to stable column
// slots, and returns rendered rows. It reports false for anything that could
// be body prose.
func buildPDFTable(page int, rows []pdfTableRow) (pdfTable, bool) {
	if len(rows) < pdfTableMinRows {
		return pdfTable{}, false
	}
	dense := 0
	var lefts []float64
	for _, row := range rows {
		if len(row.Cells) < 2 {
			continue
		}
		dense++
		for _, cell := range row.Cells {
			lefts = append(lefts, cell.Left)
		}
	}
	if dense < 1 || len(lefts) == 0 {
		return pdfTable{}, false
	}
	slots := pdfTableColumnSlots(lefts)
	if len(slots) < 2 || len(slots) > pdfTableMaxColumns {
		return pdfTable{}, false
	}

	// Some PDFs collapse a whole table row into one text run with spaces
	// ("中文分词 FTS5"): the XML has no per-cell runs, but the header above
	// already established the column slots. Split only when the word count
	// exactly matches the slot count; anything else stays ambiguous prose.
	for rowIndex := range rows {
		if len(rows[rowIndex].Cells) != 1 || len(slots) < 2 {
			continue
		}
		fields := strings.Fields(rows[rowIndex].Cells[0].Text)
		if len(fields) != len(slots) {
			continue
		}
		cells := make([]pdfTableCell, len(fields))
		for i, field := range fields {
			cells[i] = pdfTableCell{Left: slots[i], Right: slots[i], Text: field}
		}
		rows[rowIndex].Cells = cells
	}

	dense = 0
	for _, row := range rows {
		if len(row.Cells) >= 2 {
			dense++
		}
	}
	if dense < pdfTableMinRows || float64(dense)/float64(len(rows)) < pdfTableMinRowDensity {
		return pdfTable{}, false
	}

	rendered := make([][]string, len(rows))
	totalRunes, cellCount := 0, 0
	for rowIndex, row := range rows {
		values := make([]string, len(slots))
		used := make([]bool, len(slots))
		for _, cell := range row.Cells {
			slot, ok := pdfTableCellSlot(cell.Left, slots)
			if !ok || used[slot] {
				return pdfTable{}, false
			}
			used[slot] = true
			values[slot] = cell.Text
		}
		for _, value := range values {
			if value == "" {
				continue
			}
			runes := utf8.RuneCountInString(value)
			if pdfTableProseCell(value, runes) {
				return pdfTable{}, false
			}
			totalRunes += runes
			cellCount++
		}
		rendered[rowIndex] = values
	}
	if cellCount == 0 {
		return pdfTable{}, false
	}
	average := float64(totalRunes) / float64(cellCount)
	if average >= pdfTableMaxAverageCellRunes {
		return pdfTable{}, false
	}
	// Two long columns are the usual double-column paper body.
	if len(slots) == 2 && average > pdfTableNarrowColumnRunes {
		return pdfTable{}, false
	}

	left, right := math.Inf(1), math.Inf(-1)
	for _, row := range rows {
		for _, cell := range row.Cells {
			if cell.Left < left {
				left = cell.Left
			}
			if cell.Right > right {
				right = cell.Right
			}
		}
	}
	return pdfTable{
		Page:   page,
		Rows:   rendered,
		top:    rows[0].Top - 2,
		bottom: rows[len(rows)-1].Bottom + 2,
		left:   left - 2,
		right:  right + 2,
	}, true
}

// pdfTableColumnSlots clusters sorted left edges into column slots. Comparison
// is against the first edge of the cluster so a run of near edges cannot chain
// into one oversized slot.
func pdfTableColumnSlots(lefts []float64) []float64 {
	if len(lefts) == 0 {
		return nil
	}
	sorted := make([]float64, len(lefts))
	copy(sorted, lefts)
	sort.Float64s(sorted)
	slots := []float64{sorted[0]}
	start := sorted[0]
	for _, left := range sorted[1:] {
		if left-start > pdfTableColumnLeftTolerance {
			slots = append(slots, left)
			start = left
		}
	}
	return slots
}

// pdfTableCellSlot returns the nearest column slot within the tolerance.
func pdfTableCellSlot(left float64, slots []float64) (int, bool) {
	best := -1
	bestDistance := math.Inf(1)
	for i, slot := range slots {
		if distance := math.Abs(left - slot); distance < bestDistance {
			best, bestDistance = i, distance
		}
	}
	if best < 0 || bestDistance > pdfTableColumnLeftTolerance {
		return 0, false
	}
	return best, true
}

// pdfTableProseCell reports whether a cell reads like prose instead of a
// table value: long text, or sentence punctuation at paragraph density.
func pdfTableProseCell(text string, runes int) bool {
	if runes >= pdfTableCellLongRunes {
		return true
	}
	if runes < pdfTableCellProseRunes {
		return false
	}
	punct := 0
	for _, r := range text {
		switch r {
		case '.', ',', ';', ':', '!', '?', '。', '，', '；', '：', '！', '？', '、':
			punct++
		}
	}
	if punct >= pdfTableCellProsePunctuation {
		return true
	}
	return runes >= 60 && punct >= 1
}

// renderPDFTable writes GFM with the first row as the header.
func renderPDFTable(rows [][]string) string {
	if len(rows) == 0 {
		return ""
	}
	columns := 0
	for _, row := range rows {
		if len(row) > columns {
			columns = len(row)
		}
	}
	var b strings.Builder
	writeRow := func(row []string) {
		b.WriteString("|")
		for i := range columns {
			value := ""
			if i < len(row) {
				value = row[i]
			}
			value = strings.ReplaceAll(strings.TrimSpace(value), "|", `\|`)
			b.WriteString(" ")
			b.WriteString(value)
			b.WriteString(" |")
		}
		b.WriteString("\n")
	}
	writeRow(rows[0])
	b.WriteString("|")
	for range columns {
		b.WriteString(" --- |")
	}
	b.WriteString("\n")
	for _, row := range rows[1:] {
		writeRow(row)
	}
	return strings.TrimRight(b.String(), "\n")
}

// pdfTableReplacement is one line range replaced by a rendered table.
type pdfTableReplacement struct {
	start int
	end   int
	text  string
}

// applyPDFTables replaces the pdftotext lines covered by each table with GFM.
// Rows are located by squashed text so the XML and the layout text can differ
// in whitespace; heading lines and unclaimed content in the range abort the
// replacement instead of being swallowed.
func applyPDFTables(pageTexts []string, tables []pdfTable) []string {
	if len(tables) == 0 {
		return pageTexts
	}
	byPage := make(map[int][]pdfTable)
	for _, table := range tables {
		if table.Page < 1 || table.Page > len(pageTexts) {
			continue
		}
		byPage[table.Page] = append(byPage[table.Page], table)
	}
	for page, pageTables := range byPage {
		lines := strings.Split(pageTexts[page-1], "\n")
		var replacements []pdfTableReplacement
		cursor := 0
		for _, table := range pageTables {
			start, end, ok := matchPDFTableLines(lines, table.Rows, cursor)
			if !ok {
				continue
			}
			rendered := renderPDFTable(table.Rows)
			// A table directly under body text would otherwise continue that
			// paragraph instead of starting a block.
			if start > 0 && strings.TrimSpace(lines[start-1]) != "" {
				rendered = "\n" + rendered
			}
			if end+1 < len(lines) && strings.TrimSpace(lines[end+1]) != "" {
				rendered += "\n"
			}
			replacements = append(replacements, pdfTableReplacement{
				start: start,
				end:   end,
				text:  rendered,
			})
			cursor = end + 1
		}
		// Apply back to front so earlier line indices remain valid.
		for i := len(replacements) - 1; i >= 0; i-- {
			replacement := replacements[i]
			merged := make([]string, 0, len(lines)-(replacement.end-replacement.start))
			merged = append(merged, lines[:replacement.start]...)
			merged = append(merged, replacement.text)
			merged = append(merged, lines[replacement.end+1:]...)
			lines = merged
		}
		pageTexts[page-1] = strings.Join(lines, "\n")
	}
	return pageTexts
}

// matchPDFTableLines locates a table's rows in page text, starting the search
// at from. The matched lines must be in order, and every line between the
// first and last match must be blank or a matched row, so unrelated text and
// heading lines are never replaced.
func matchPDFTableLines(lines []string, rows [][]string, from int) (int, int, bool) {
	if len(rows) < pdfTableMinRows || from < 0 || from >= len(lines) {
		return 0, 0, false
	}
	matched := make([]int, len(rows))
	cursor := from
	for i, row := range rows {
		target := squashPDFHeading(strings.Join(row, " "))
		if target == "" {
			return 0, 0, false
		}
		found := -1
		for lineIndex := cursor; lineIndex < len(lines); lineIndex++ {
			line := lines[lineIndex]
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}
			if squashPDFHeading(line) == target {
				found = lineIndex
				break
			}
		}
		if found < 0 {
			return 0, 0, false
		}
		matched[i] = found
		cursor = found + 1
	}
	start, end := matched[0], matched[len(matched)-1]
	used := make(map[int]bool, len(matched))
	for _, index := range matched {
		used[index] = true
	}
	for index := start; index <= end; index++ {
		if used[index] {
			continue
		}
		if strings.TrimSpace(lines[index]) != "" {
			return 0, 0, false
		}
	}
	for _, index := range matched {
		if strings.HasPrefix(strings.TrimSpace(lines[index]), "#") {
			return 0, 0, false
		}
	}
	return start, end, true
}
