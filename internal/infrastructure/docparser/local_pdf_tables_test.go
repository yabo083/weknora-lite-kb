package docparser

import (
	"context"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

// runLocalPDFWithFakeTools parses a fake PDF whose text layer and pdftohtml
// XML come from the supplied shell scripts. OCR stays off so the table pass is
// the only thing under test.
func runLocalPDFWithFakeTools(t *testing.T, textScript, htmlScript string) *types.ReadResult {
	t.Helper()
	bin := t.TempDir()
	writeFakePDFTool(t, bin, "pdftotext", textScript)
	writeFakePDFTool(t, bin, "pdftohtml", htmlScript)
	t.Setenv("PATH", bin)
	t.Setenv("WEKNORA_PDF_OCR_MAX_PAGES", "0")
	t.Setenv("WEKNORA_PDF_OCR_LANG", "")
	t.Setenv("TMPDIR", t.TempDir())

	res, err := pdfToResult(context.Background(), &types.ReadRequest{
		FileName: "table.pdf", FileType: "pdf", FileContent: []byte("%PDF-1.4 fake"),
	})
	if err != nil {
		t.Fatalf("pdfToResult: %v", err)
	}
	if res == nil {
		t.Fatal("nil result")
	}
	return res
}

func TestPDFTablesRenderGFMAndKeepHeadings(t *testing.T) {
	text := `printf '第一章 总则\n\n姓名  年龄  城市\n张三  28  北京\n李四  31  上海\n\f'`
	html := `printf '%s' '<pdf2xml><page number="1"><fontspec id="0" size="18"/><fontspec id="1" size="10"/>'\
'<text top="40" left="50" width="120" height="20" font="0">第一章 总则</text>'\
'<text top="100" left="50" width="40" height="12" font="1">姓名</text>'\
'<text top="100" left="250" width="40" height="12" font="1">年龄</text>'\
'<text top="100" left="450" width="40" height="12" font="1">城市</text>'\
'<text top="120" left="50" width="40" height="12" font="1">张三</text>'\
'<text top="120" left="250" width="30" height="12" font="1">28</text>'\
'<text top="120" left="450" width="40" height="12" font="1">北京</text>'\
'<text top="140" left="50" width="40" height="12" font="1">李四</text>'\
'<text top="140" left="250" width="30" height="12" font="1">31</text>'\
'<text top="140" left="450" width="40" height="12" font="1">上海</text>'\
'</page></pdf2xml>'`

	res := runLocalPDFWithFakeTools(t, text, html)
	markdown := res.MarkdownContent
	for _, want := range []string{
		"| 姓名 | 年龄 | 城市 |",
		"| --- | --- | --- |",
		"| 张三 | 28 | 北京 |",
		"| 李四 | 31 | 上海 |",
		"# 第一章 总则",
	} {
		if !strings.Contains(markdown, want) {
			t.Fatalf("markdown missing %q:\n%s", want, markdown)
		}
	}
	if res.Metadata["tables"] != "1" {
		t.Fatalf("tables metadata = %q", res.Metadata["tables"])
	}
	if !strings.Contains(res.Metadata["headings"], "1") {
		t.Fatalf("headings metadata = %q", res.Metadata["headings"])
	}
	if strings.Contains(markdown, "姓名  年龄") {
		t.Fatalf("table lines were left as layout text:\n%s", markdown)
	}
}

func TestPDFTablesEscapePipes(t *testing.T) {
	text := `printf '编号  名称\nA|B  C\n\f'`
	html := `printf '%s' '<pdf2xml><page number="1"><fontspec id="0" size="10"/>'\
'<text top="100" left="50" width="60" height="12" font="0">编号</text>'\
'<text top="100" left="250" width="60" height="12" font="0">名称</text>'\
'<text top="120" left="50" width="60" height="12" font="0">A|B</text>'\
'<text top="120" left="250" width="60" height="12" font="0">C</text>'\
'</page></pdf2xml>'`

	res := runLocalPDFWithFakeTools(t, text, html)
	if !strings.Contains(res.MarkdownContent, `| A\|B | C |`) {
		t.Fatalf("pipe not escaped:\n%s", res.MarkdownContent)
	}
}

func TestPDFTablesRejectTwoColumnProse(t *testing.T) {
	cell := "这是双栏论文的正文段落内容非常长而且包含许多标点符号。它不应该被识别为表格。第一个单元格同样很长并且有多个标点。"
	text := `printf '双栏论文正文\n\n第一栏正文内容很长，带有标点。第二栏同样很长，也带有标点。\n更多双栏正文内容，依然很长。更多双栏正文内容，依然很长。\n\f'`
	html := `printf '%s' '<pdf2xml><page number="1"><fontspec id="0" size="10"/>'\
'<text top="100" left="50" width="250" height="12" font="0">` + cell + `</text>'\
'<text top="100" left="450" width="250" height="12" font="0">` + cell + `</text>'\
'<text top="115" left="50" width="250" height="12" font="0">` + cell + `</text>'\
'<text top="115" left="450" width="250" height="12" font="0">` + cell + `</text>'\
'<text top="130" left="50" width="250" height="12" font="0">` + cell + `</text>'\
'<text top="130" left="450" width="250" height="12" font="0">` + cell + `</text>'\
'</page></pdf2xml>'`

	res := runLocalPDFWithFakeTools(t, text, html)
	if strings.Contains(res.MarkdownContent, "| --- |") {
		t.Fatalf("two-column prose was converted to a table:\n%s", res.MarkdownContent)
	}
	if _, ok := res.Metadata["tables"]; ok {
		t.Fatalf("tables metadata should be absent for prose: %v", res.Metadata)
	}
	if !strings.Contains(res.MarkdownContent, "双栏正文内容") {
		t.Fatalf("prose text lost:\n%s", res.MarkdownContent)
	}
}

func TestPDFTablesSplitMergedRowsAtHeaderSlots(t *testing.T) {
	rows := []pdfTableRow{
		{Top: 0, Bottom: 10, Size: 10, Cells: []pdfTableCell{{Left: 10, Text: "项目"}, {Left: 200, Text: "数值"}}},
		{Top: 20, Bottom: 30, Size: 10, Cells: []pdfTableCell{{Left: 10, Text: "中文分词 FTS5"}}},
		{Top: 40, Bottom: 50, Size: 10, Cells: []pdfTableCell{{Left: 10, Text: "向量维度 1024"}}},
	}
	table, ok := buildPDFTable(1, rows)
	if !ok {
		t.Fatal("merged-row table rejected")
	}
	if len(table.Rows) != 3 || len(table.Rows[1]) != 2 || table.Rows[1][0] != "中文分词" || table.Rows[1][1] != "FTS5" {
		t.Fatalf("merged row not split at header slots: %+v", table.Rows)
	}
}
