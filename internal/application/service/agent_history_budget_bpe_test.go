//go:build !kb_only

// These budget-boundary tests pin counts in cl100k BPE tokens. KB-only builds
// use a character heuristic (agent/token/estimator_kbonly.go), so the exact
// numbers only hold in the full build.

package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLoadAgentHistoryStopsReadingOnceTheBudgetIsFull(t *testing.T) {
	repo := &historyRepo{rows: storedTurnsOfSize(300, 1000)}

	got, _, err := LoadAgentHistory(context.Background(), repo, "s1", 5500, false)
	require.NoError(t, err)

	assert.Equal(t, 1, repo.pages)
	assert.Equal(t, []string{"question 296", "question 297", "question 298", "question 299", "question 300"},
		questions(got), "the newest turns that fit, contiguous")
}

// The newest turn is what the next message most likely refers to. It is kept
// even when it alone exceeds the budget; compaction can split it.

func TestLoadAgentHistoryBudgetsTurnsAfterTheCheckpoint(t *testing.T) {
	rows := storedTurnsOfSize(6, 1000)
	repo := &historyRepo{rows: rows, checkpoint: checkpointOn(rows[1], "## Goal\nturn one")}

	got, _, err := LoadAgentHistory(context.Background(), repo, "s1", 2500, false)
	require.NoError(t, err)

	assert.Equal(t, chat.MessageKindCompactionSummary, got[0].Kind)
	assert.Equal(t, []string{"question 5", "question 6"}, questions(got))
}

// storedWikiTurns builds n completed turns that each read a wiki page of
// roughly pageTokens tokens. Stored history keeps the page in full.
