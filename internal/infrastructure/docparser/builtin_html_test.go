package docparser

import (
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/encoding/simplifiedchinese"
)

func TestSimpleReaderHTMLStructureAndCleanup(t *testing.T) {
	page := `<!doctype html>
<html><head><title>  Sample   Page </title></head>
<body>
  <nav>menu must not survive</nav>
  <script>alert("no")</script>
  <article>
    <h1>Sample Page</h1>
    <p>Hello <strong>world</strong>.</p>
    <h2>Data</h2>
    <table><thead><tr><th>A</th><th>B</th></tr></thead>
      <tbody><tr><td>1</td><td>2</td></tr></tbody></table>
  </article>
  <footer>footer must not survive</footer>
</body></html>`
	result, err := (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileType: "html", FileName: "page.html", FileContent: []byte(page),
	})
	require.NoError(t, err)
	markdown := result.MarkdownContent
	require.Equal(t, 1, strings.Count(markdown, "# Sample Page"), markdown)
	require.Contains(t, markdown, "## Data")
	require.Contains(t, markdown, "| A | B |")
	require.Contains(t, markdown, "| 1 | 2 |")
	require.Contains(t, markdown, "**world**")
	require.NotContains(t, markdown, "menu must not survive")
	require.NotContains(t, markdown, "footer must not survive")
	require.NotContains(t, markdown, "alert")
}

func TestSimpleReaderHTMLDecodesDeclaredCharset(t *testing.T) {
	source := `<html><head><meta charset="gbk"><title>中文标题</title></head><body><h1>中文标题</h1><p>正文内容</p></body></html>`
	encoded, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(source))
	require.NoError(t, err)
	result, err := (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileType: "htm", FileName: "page.htm", FileContent: encoded,
	})
	require.NoError(t, err)
	require.Contains(t, result.MarkdownContent, "# 中文标题")
	require.Contains(t, result.MarkdownContent, "正文内容")
}

func TestSimpleReaderMHTMLPicksRootHTMLAndImages(t *testing.T) {
	png := createTestPNG(4, 4)
	mhtml := "MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/related; boundary=\"BOUND\"; start=\"<root@example>\"; type=\"text/html\"\r\n" +
		"Subject: =?utf-8?q?Packaged=20Doc?=\r\n" +
		"\r\n" +
		"--BOUND\r\n" +
		"Content-Type: text/plain\r\n" +
		"Content-ID: <fallback@example>\r\n" +
		"\r\n" +
		"plain fallback\r\n" +
		"--BOUND\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"Content-ID: <root@example>\r\n" +
		"\r\n" +
		`<html><head><title>Doc</title></head><body><p>See image</p><img src="cid:img1@example"></body></html>` +
		"\r\n--BOUND\r\n" +
		"Content-Type: image/png\r\n" +
		"Content-ID: <img1@example>\r\n" +
		"Content-Location: media/pic.png\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"\r\n" +
		base64.StdEncoding.EncodeToString(png) +
		"\r\n--BOUND--\r\n"

	result, err := (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileType: "mhtml", FileName: "page.mhtml", FileContent: []byte(mhtml),
	})
	require.NoError(t, err)
	require.Equal(t, "3", result.Metadata["mhtml_parts"])
	require.Equal(t, "1", result.Metadata["mhtml_images"])
	require.Len(t, result.ImageRefs, 1)
	require.Equal(t, "pic.png", result.ImageRefs[0].Filename)
	require.Equal(t, png, result.ImageRefs[0].ImageData)
	require.Contains(t, result.MarkdownContent, "# Doc")
	require.Contains(t, result.MarkdownContent, "images/pic.png")
	require.NotContains(t, result.MarkdownContent, "cid:")
	require.NotContains(t, result.MarkdownContent, "plain fallback")
}

func TestSimpleReaderMHTMLPrefersDeclaredStartPart(t *testing.T) {
	mhtml := "Content-Type: multipart/related; boundary=\"B\"; start=\"<start>\"\r\n\r\n" +
		"--B\r\nContent-Type: text/html\r\nContent-ID: <other>\r\n\r\n<p>wrong</p>\r\n" +
		"--B\r\nContent-Type: text/html\r\nContent-ID: <start>\r\n\r\n<p>right</p>\r\n" +
		"--B--\r\n"
	result, err := (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileType: "mht", FileName: "page.mht", FileContent: []byte(mhtml),
	})
	require.NoError(t, err)
	require.Contains(t, result.MarkdownContent, "right")
	require.NotContains(t, result.MarkdownContent, "wrong")
}

func TestSimpleReaderHTMLExtractsDataURIImage(t *testing.T) {
	page := `<html><head><title>图表</title></head><body><h1>图表</h1>` +
		`<p>正文</p><img src="data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAFgwJ/lK3WpwAAAABJRU5ErkJggg==">` +
		`<img src="data:image/svg+xml;base64,PHN2Zy8+"></body></html>`
	result, err := (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileType: "html", FileName: "chart.html", FileContent: []byte(page),
	})
	require.NoError(t, err)
	require.Len(t, result.ImageRefs, 1)
	require.Equal(t, "image/png", result.ImageRefs[0].MimeType)
	require.Contains(t, result.MarkdownContent, "images/")
	require.NotContains(t, result.MarkdownContent, "data:image")
}
