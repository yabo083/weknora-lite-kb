package docparser

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/utils/textencoding"
)

// sourceCodeFormats maps a file extension (or extensionless filename, for
// Dockerfile and Makefile) to the fenced-code language shown downstream.
var sourceCodeFormats = map[string]string{
	"go": "go", "js": "javascript", "mjs": "javascript", "cjs": "javascript",
	"ts": "typescript", "tsx": "tsx", "jsx": "jsx",
	"py": "python", "java": "java", "c": "c", "h": "c", "cpp": "cpp", "cc": "cpp",
	"hpp": "cpp", "rs": "rust", "cs": "csharp", "php": "php", "rb": "ruby",
	"kt": "kotlin", "swift": "swift", "scala": "scala", "sh": "bash",
	"bash": "bash", "zsh": "bash", "sql": "sql", "toml": "toml", "yaml": "yaml",
	"yml": "yaml", "ini": "ini", "conf": "ini", "cfg": "ini", "gradle": "groovy",
	"xml": "xml", "css": "css", "scss": "scss", "less": "less",
	"vue": "vue", "svelte": "svelte", "lua": "lua", "r": "r", "jl": "julia",
	"dart": "dart", "ex": "elixir", "exs": "elixir", "erl": "erlang",
	"hs": "haskell", "clj": "clojure", "dockerfile": "dockerfile",
	"makefile": "makefile", "log": "log",
}

func sourceLanguage(fileType string) string {
	return sourceCodeFormats[strings.ToLower(strings.TrimPrefix(fileType, "."))]
}

// tsvToResult renders tab-separated data as a GFM table. It reads with the CSV
// reader configured for tabs, so quoted fields and embedded newlines keep the
// same escaping the CSV converter applies.
func tsvToResult(ctx context.Context, data []byte) (*types.ReadResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	reader := csv.NewReader(bytes.NewReader(data))
	reader.Comma = '\t'
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	rows := make([][]string, 0, 64)
	truncated := false
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("tsv conversion failed: %w", err)
		}
		if len(rows) >= builtinMaxTableRows {
			truncated = true
			break
		}
		for index, cell := range record {
			if len(cell) > builtinMaxTableCellBytes {
				record[index] = truncateUTF8(cell, builtinMaxTableCellBytes)
			}
		}
		rows = append(rows, record)
	}
	buf := newBuiltinTextBuffer(builtinMaxMarkdownBytes, builtinTruncationMarker)
	writeBuiltinMarkdownTable(buf, rows)
	if truncated {
		buf.WriteString("\n[... table truncated after " + strconv.Itoa(builtinMaxTableRows) + " rows ...]")
	}
	return &types.ReadResult{MarkdownContent: strings.TrimSpace(buf.String())}, nil
}

// jsonlToResult passes one JSON object per line through inside a fenced block.
// It does not re-encode the payload: line order and byte content are what the
// caller indexed.
func jsonlToResult(ctx context.Context, data []byte) (*types.ReadResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	buf := newBuiltinTextBuffer(builtinMaxMarkdownBytes, builtinTruncationMarker)
	kept, dropped := 0, 0
	for _, raw := range bytes.Split(data, []byte("\n")) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line := strings.TrimSpace(string(raw))
		if line == "" {
			continue
		}
		if kept >= builtinMaxJSONLLines {
			dropped++
			continue
		}
		kept++
		buf.WriteString(line + "\n")
	}
	if kept == 0 {
		return &types.ReadResult{MarkdownContent: ""}, nil
	}
	markdown := builtinCodeFence("jsonl", strings.TrimRight(buf.String(), "\n"))
	if dropped > 0 {
		markdown += "\n\n... (" + strconv.Itoa(dropped) + " more lines truncated at " +
			strconv.Itoa(builtinMaxJSONLLines) + ")"
	}
	return &types.ReadResult{MarkdownContent: markdown}, nil
}

// sourceToResult wraps a log or source file in a fenced block, preserving its
// lines. Files over the block ceiling are cut on a rune boundary and marked, so
// the stored content is complete rather than silently missing its tail.
func sourceToResult(ctx context.Context, fileType string, data []byte) (*types.ReadResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	text := strings.TrimPrefix(string(textencoding.Decode(data)), "\uFEFF")
	truncated := false
	if len(text) > builtinMaxTextBlockBytes {
		text = truncateUTF8(text, builtinMaxTextBlockBytes-len(builtinSourceTruncatedMarks))
		truncated = true
	}
	body := strings.TrimRight(text, "\n")
	if truncated {
		body += builtinSourceTruncatedMarks
	}
	language := sourceLanguage(fileType)
	if language == "" {
		language = "text"
	}
	return &types.ReadResult{MarkdownContent: builtinCodeFence(language, body)}, nil
}

// imageWithOCRToResult keeps the standalone image behaviour and appends host
// OCR text when a tesseract binary is available. OCR failure is not a parse
// failure: the image reference alone is still useful.
func imageWithOCRToResult(ctx context.Context, req *types.ReadRequest) *types.ReadResult {
	result := imageToResult(req.FileName, req.FileContent)
	if !localOCRImageAvailable() {
		return result
	}
	text, err := localOCRImage(ctx, req.FileContent)
	if err != nil {
		return result
	}
	result.MarkdownContent = appendOCRText(result.MarkdownContent, text)
	return result
}

// appendOCRText adds the OCR section under the standalone image reference and
// bounds it by rune count. It is separate from the OCR subprocess so the cap is
// testable without tesseract.
func appendOCRText(markdown, text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return markdown
	}
	runes := []rune(text)
	if len(runes) > builtinMaxOCRChars {
		text = string(runes[:builtinMaxOCRChars]) + builtinOCRTruncationMarker
	}
	if strings.TrimSpace(markdown) == "" {
		return "## OCR 文本\n\n" + text
	}
	return markdown + "\n\n## OCR 文本\n\n" + text
}
