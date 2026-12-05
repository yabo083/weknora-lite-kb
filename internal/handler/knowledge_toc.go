package handler

import (
	"net/http"
	"strings"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
)

// KnowledgeTOCEntry is one Markdown ATX heading of a document, expressed in
// chunk coordinates so the reader can jump straight to the first chunk that
// carries the heading.
type KnowledgeTOCEntry struct {
	Level           int    `json:"level"`
	Title           string `json:"title"`
	StartChunkIndex int    `json:"start_chunk_index"`
	StartChunkID    string `json:"start_chunk_id"`
	EndChunkIndex   int    `json:"end_chunk_index"`
	CharCount       int    `json:"char_count"`
}

// KnowledgeTOCData is the fixed response shape of GET /knowledge/:id/toc.
type KnowledgeTOCData struct {
	KnowledgeID string              `json:"knowledge_id"`
	Chunks      int                 `json:"chunks"`
	TOC         []KnowledgeTOCEntry `json:"toc"`
}

// GetKnowledgeTOC lists the Markdown headings of a parsed document together
// with the chunk range each heading covers.
func (h *KnowledgeHandler) GetKnowledgeTOC(c *gin.Context) {
	ctx := c.Request.Context()

	id := secutils.SanitizeForLog(c.Param("id"))
	if id == "" {
		c.Error(errors.NewBadRequestError("Knowledge ID cannot be empty"))
		return
	}

	tenantID, ok := types.TenantIDFromContext(ctx)
	if !ok || tenantID == 0 {
		c.Error(errors.NewUnauthorizedError("Unauthorized"))
		return
	}

	chunks, err := h.chunkService.GetRepository().ListChunksByKnowledgeIDAndTypes(
		ctx, tenantID, id, []types.ChunkType{types.ChunkTypeText},
	)
	if err != nil {
		logger.ErrorWithFields(ctx, err, map[string]interface{}{
			"knowledge_id": id,
			"tenant_id":    tenantID,
		})
		c.Error(errors.NewInternalServerError("Failed to list knowledge chunks"))
		return
	}

	// The title only feeds the no-heading fallback; access and existence are
	// already enforced by the route guard, so a lookup failure is not fatal.
	fallbackTitle := "全文"
	if knowledge, kerr := h.kgService.GetKnowledgeByID(ctx, id); kerr == nil && knowledge != nil {
		if title := strings.TrimSpace(knowledge.Title); title != "" {
			fallbackTitle = title
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": KnowledgeTOCData{
			KnowledgeID: id,
			Chunks:      len(chunks),
			TOC:         buildKnowledgeTOC(chunks, fallbackTitle),
		},
	})
}

// buildKnowledgeTOC extracts ATX headings (levels 1-4) from the chunk contents
// and maps them onto chunk ranges. Chunks must be ordered by chunk_index.
// Fenced code blocks are ignored. A document without any heading degrades to a
// single level-1 entry covering the whole document.
func buildKnowledgeTOC(chunks []*types.Chunk, fallbackTitle string) []KnowledgeTOCEntry {
	toc := make([]KnowledgeTOCEntry, 0)
	if len(chunks) == 0 {
		return toc
	}

	type heading struct {
		level      int
		title      string
		chunkIndex int
		chunkID    string
	}
	headings := make([]heading, 0)

	inFence := false
	var fenceMarker string
	for _, chunk := range chunks {
		if chunk == nil {
			continue
		}
		for _, rawLine := range strings.Split(chunk.Content, "\n") {
			line := strings.TrimSuffix(rawLine, "\r")
			trimmed := strings.TrimLeft(line, " \t")

			// CommonMark fences: ``` or ~~~, toggling on the same marker.
			if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
				marker := trimmed[:3]
				if !inFence {
					inFence, fenceMarker = true, marker
				} else if marker == fenceMarker {
					inFence, fenceMarker = false, ""
				}
				continue
			}
			if inFence {
				continue
			}

			// ATX heading: up to three leading spaces, 1-4 hashes, then a
			// space or tab.
			indent := len(line) - len(strings.TrimLeft(line, " "))
			if indent > 3 {
				continue
			}
			body := line[indent:]
			level := 0
			for level < len(body) && body[level] == '#' {
				level++
			}
			if level < 1 || level > 4 || level >= len(body) {
				continue
			}
			if body[level] != ' ' && body[level] != '\t' {
				continue
			}

			title := strings.TrimSpace(body[level:])
			// Drop a closing hash run only when it is a separate token, so
			// "C#" survives.
			if strings.HasSuffix(title, "#") {
				without := strings.TrimRight(title, "#")
				if without == "" || strings.HasSuffix(without, " ") || strings.HasSuffix(without, "\t") {
					title = strings.TrimSpace(without)
				}
			}
			if title == "" {
				continue
			}
			headings = append(headings, heading{
				level:      level,
				title:      title,
				chunkIndex: chunk.ChunkIndex,
				chunkID:    chunk.ID,
			})
		}
	}

	maxChunkIndex := chunks[0].ChunkIndex
	for _, chunk := range chunks {
		if chunk != nil && chunk.ChunkIndex > maxChunkIndex {
			maxChunkIndex = chunk.ChunkIndex
		}
	}

	if len(headings) == 0 {
		totalChars := 0
		for _, chunk := range chunks {
			if chunk != nil {
				totalChars += len(chunk.Content)
			}
		}
		title := strings.TrimSpace(fallbackTitle)
		if title == "" {
			title = "全文"
		}
		return append(toc, KnowledgeTOCEntry{
			Level:           1,
			Title:           title,
			StartChunkIndex: chunks[0].ChunkIndex,
			StartChunkID:    chunks[0].ID,
			EndChunkIndex:   maxChunkIndex,
			CharCount:       totalChars,
		})
	}

	for i, hd := range headings {
		end := maxChunkIndex
		if i+1 < len(headings) {
			end = headings[i+1].chunkIndex - 1
			if end < hd.chunkIndex {
				// Several headings can share one chunk; never produce an
				// inverted range.
				end = hd.chunkIndex
			}
		}
		charCount := 0
		for _, chunk := range chunks {
			if chunk != nil && chunk.ChunkIndex >= hd.chunkIndex && chunk.ChunkIndex <= end {
				charCount += len(chunk.Content)
			}
		}
		toc = append(toc, KnowledgeTOCEntry{
			Level:           hd.level,
			Title:           hd.title,
			StartChunkIndex: hd.chunkIndex,
			StartChunkID:    hd.chunkID,
			EndChunkIndex:   end,
			CharCount:       charCount,
		})
	}
	return toc
}
