package docparser

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

// builtinTestZip builds a deterministic in-memory archive from name→bytes.
func builtinTestZip(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	for _, name := range names {
		entry, err := writer.Create(name)
		require.NoError(t, err)
		_, err = entry.Write(files[name])
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	return buf.Bytes()
}

func TestSimpleReaderXMindModernJSON(t *testing.T) {
	content := []byte(`[{"title":"Sheet 1","rootTopic":{"title":"Root","labels":["L1"],
"notes":{"plain":{"content":"Root note"}},
"children":{"attached":[
  {"title":"Child A","labels":["x"],"children":{"attached":[{"title":"Grandchild"}]}},
  {"title":"Child B"}
]}}}]`)
	archive := builtinTestZip(t, map[string][]byte{"content.json": content})
	result, err := (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileType: "xmind", FileName: "map.xmind", FileContent: archive,
	})
	require.NoError(t, err)
	markdown := result.MarkdownContent
	require.Equal(t, "content.json", result.Metadata["format"])
	require.Contains(t, markdown, "# Root *[L1]*")
	require.Contains(t, markdown, "> Root note")
	require.Contains(t, markdown, "## Child A *[x]*")
	require.Contains(t, markdown, "### Grandchild")
	require.Contains(t, markdown, "## Child B")
	require.Less(t, strings.Index(markdown, "Child A"), strings.Index(markdown, "Child B"))
}

func TestSimpleReaderXMindLegacyXML(t *testing.T) {
	legacy := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<xmap-content xmlns="urn:xmind:xmap:xmlns:content:2.0">
  <sheet id="s1"><topic id="r"><title>Legacy Root</title>
    <children><topics type="attached"><topic id="c1"><title>Legacy Child</title></topic></topics></children>
    <notes><plain>legacy note</plain></notes>
  </topic></sheet>
</xmap-content>`)
	archive := builtinTestZip(t, map[string][]byte{"content.xml": legacy})
	result, err := (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileType: "xmind", FileName: "legacy.xmind", FileContent: archive,
	})
	require.NoError(t, err)
	require.Equal(t, "content.xml", result.Metadata["format"])
	require.Contains(t, result.MarkdownContent, "# Legacy Root")
	require.Contains(t, result.MarkdownContent, "## Legacy Child")
	require.Contains(t, result.MarkdownContent, "> legacy note")
}

func TestSimpleReaderXMindRejectsArchiveOverEntryCount(t *testing.T) {
	files := map[string][]byte{"content.json": []byte(`[]`)}
	for i := range 2000 {
		files[fmt.Sprintf("extra-%04d.txt", i)] = []byte("x")
	}
	_, err := (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileType: "xmind", FileName: "huge.xmind", FileContent: builtinTestZip(t, files),
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "budget")
}

func TestSimpleReaderXMindRejectsOversizedContentEntry(t *testing.T) {
	var buf bytes.Buffer
	writer := zip.NewWriter(&buf)
	entry, err := writer.Create("content.json")
	require.NoError(t, err)
	chunk := make([]byte, 1<<20)
	for written := 0; written < 33<<20; {
		n, writeErr := entry.Write(chunk)
		require.NoError(t, writeErr)
		written += n
	}
	require.NoError(t, writer.Close())

	_, err = (&SimpleFormatReader{}).Read(context.Background(), &types.ReadRequest{
		FileType: "xmind", FileName: "bomb.xmind", FileContent: buf.Bytes(),
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "budget")
}
