package docparser

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func TestSimpleReaderTSVTable(t *testing.T) {
	data := "\ufeffname\tage\nAda\t36\nBob\t40\n"
	result, err := (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileType: "tsv", FileName: "people.tsv", FileContent: []byte(data),
	})
	require.NoError(t, err)
	require.Contains(t, result.MarkdownContent, "| name | age |")
	require.Contains(t, result.MarkdownContent, "| Ada | 36 |")
	require.Contains(t, result.MarkdownContent, "| Bob | 40 |")
}

func TestSimpleReaderJSONLLineBudget(t *testing.T) {
	var source strings.Builder
	for i := range 2005 {
		fmt.Fprintf(&source, "{\"n\":%d}\n", i)
	}
	result, err := (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileType: "ndjson", FileName: "rows.ndjson", FileContent: []byte(source.String()),
	})
	require.NoError(t, err)
	markdown := result.MarkdownContent
	require.True(t, strings.HasPrefix(markdown, "```jsonl"), markdown)
	require.Equal(t, 2000, strings.Count(markdown, `{"n":`))
	require.Contains(t, markdown, "truncated at 2000")
}

func TestSimpleReaderSourceCodeFence(t *testing.T) {
	result, err := (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileType: "go", FileName: "main.go",
		FileContent: []byte("package main\n\nfunc main() { println(\"hi\") }\n"),
	})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(result.MarkdownContent, "```go\n"), result.MarkdownContent)
	require.Contains(t, result.MarkdownContent, "func main()")
}

func TestSimpleReaderExtensionlessDockerfileAndMakefile(t *testing.T) {
	dockerfile, err := (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileName: "Dockerfile", FileContent: []byte("FROM alpine\n"),
	})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(dockerfile.MarkdownContent, "```dockerfile"), dockerfile.MarkdownContent)

	makefile, err := (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileName: "/tmp/build/Makefile", FileContent: []byte("all:\n\techo hi\n"),
	})
	require.NoError(t, err)
	require.True(t, strings.HasPrefix(makefile.MarkdownContent, "```makefile"), makefile.MarkdownContent)
}

func TestSimpleReaderLogTruncationMarked(t *testing.T) {
	result, err := (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileType: "log", FileName: "app.log",
		FileContent: []byte(strings.Repeat("0123456789\n", 300000)),
	})
	require.NoError(t, err)
	require.Contains(t, result.MarkdownContent, "truncated")
	require.LessOrEqual(t, len(result.MarkdownContent), (2<<20)+64)
}

func TestAppendOCRTextCapsRunes(t *testing.T) {
	markdown := appendOCRText("![x](images/x.png)", strings.Repeat("字", 25000))
	require.Contains(t, markdown, "## OCR 文本")
	require.Equal(t, 20000, strings.Count(markdown, "字"))
	require.Contains(t, markdown, "OCR text truncated")
	require.Contains(t, markdown, "images/x.png")
}

func TestIsSimpleFormatCoversLocalFormats(t *testing.T) {
	extensions := []string{
		"tsv", "jsonl", "ndjson", "log", "html", "htm", "mhtml", "mht",
		"xmind", "pdf",
		"go", "js", "ts", "tsx", "jsx", "py", "java", "c", "h", "cpp", "cc",
		"hpp", "rs", "cs", "php", "rb", "kt", "swift", "scala", "sh", "bash",
		"zsh", "sql", "toml", "yaml", "yml", "ini", "conf", "cfg", "dockerfile",
		"makefile", "gradle", "vue", "svelte", "lua", "r", "jl", "dart", "ex",
		"exs", "erl", "hs", "clj",
	}
	for _, extension := range extensions {
		require.True(t, IsSimpleFormat(extension), extension)
	}
}
