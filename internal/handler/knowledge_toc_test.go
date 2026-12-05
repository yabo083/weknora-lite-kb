package handler

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestBuildKnowledgeTOC(t *testing.T) {
	chunks := []*types.Chunk{
		{ID: "c0", ChunkIndex: 0, Content: "# Intro\nhello"},
		{ID: "c1", ChunkIndex: 1, Content: "## Details\nbody text"},
		{ID: "c2", ChunkIndex: 2, Content: "# Closing #\ntail"},
	}

	toc := buildKnowledgeTOC(chunks, "Doc")
	if len(toc) != 3 {
		t.Fatalf("expected 3 entries, got %d: %+v", len(toc), toc)
	}

	want := []KnowledgeTOCEntry{
		{Level: 1, Title: "Intro", StartChunkIndex: 0, StartChunkID: "c0", EndChunkIndex: 0, CharCount: len(chunks[0].Content)},
		{Level: 2, Title: "Details", StartChunkIndex: 1, StartChunkID: "c1", EndChunkIndex: 1, CharCount: len(chunks[1].Content)},
		{Level: 1, Title: "Closing", StartChunkIndex: 2, StartChunkID: "c2", EndChunkIndex: 2, CharCount: len(chunks[2].Content)},
	}
	for i, w := range want {
		if toc[i] != w {
			t.Errorf("entry %d = %+v, want %+v", i, toc[i], w)
		}
	}
}

func TestBuildKnowledgeTOCSkipsFencedAndFallback(t *testing.T) {
	fenced := []*types.Chunk{
		{ID: "a", ChunkIndex: 0, Content: "```\n# not a heading\n```\n# Real\ntext"},
	}
	toc := buildKnowledgeTOC(fenced, "")
	if len(toc) != 1 || toc[0].Title != "Real" || toc[0].Level != 1 {
		t.Fatalf("expected only the real heading, got %+v", toc)
	}

	plain := []*types.Chunk{
		{ID: "p0", ChunkIndex: 3, Content: "just text"},
		{ID: "p1", ChunkIndex: 4, Content: "more"},
	}
	fallback := buildKnowledgeTOC(plain, "My Doc")
	if len(fallback) != 1 {
		t.Fatalf("expected single fallback entry, got %+v", fallback)
	}
	entry := fallback[0]
	if entry.Level != 1 || entry.Title != "My Doc" || entry.StartChunkIndex != 3 || entry.EndChunkIndex != 4 {
		t.Fatalf("unexpected fallback entry: %+v", entry)
	}
	if entry.CharCount != len(plain[0].Content)+len(plain[1].Content) {
		t.Fatalf("char count = %d, want %d", entry.CharCount, len(plain[0].Content)+len(plain[1].Content))
	}

	if empty := buildKnowledgeTOC(nil, "Doc"); empty == nil || len(empty) != 0 {
		t.Fatalf("empty document must yield an empty toc, got %+v", empty)
	}
}
