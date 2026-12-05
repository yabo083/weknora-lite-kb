//go:build !kb_only

// These tests pin budgets in cl100k BPE tokens. KB-only builds replace the
// tokenizer with a character heuristic (agent/token/estimator_kbonly.go), so
// the numeric expectations only hold in the full build.

package compaction

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/models/chat"
)

func TestRetainedTailStaysWithinTheKeepRecentBudget(t *testing.T) {
	est := newEstimator(t)
	s := testSettings()
	c := New(&stubChat{response: "summary"}, est, s)

	// A search result far larger than the budget, followed by small rounds.
	msgs := []chat.Message{
		{Role: "system", Content: "you are an agent"},
		{Role: "user", Content: "research this"},
	}
	for i := 0; i < 6; i++ {
		id := "search-" + string(rune('a'+i))
		msgs = append(msgs,
			chat.Message{Role: "assistant", ToolCalls: []chat.ToolCall{{
				ID: id, Type: "function",
				Function: chat.FunctionCall{Name: "knowledge_search", Arguments: `{"query":"x"}`},
			}}},
			chat.Message{Role: "tool", Name: "knowledge_search", ToolCallID: id, Content: filler(600)},
		)
	}

	result, err := c.Compact(context.Background(), msgs, ReasonThreshold)
	require.NoError(t, err)

	// Measure the verbatim tail only: the summary is budgeted separately.
	tail := result.Messages[2:]
	tailTokens := est.EstimateMessages(tail)
	assert.LessOrEqual(t, tailTokens, s.Normalize().KeepRecentTokens,
		"the retained tail must fit the budget, not merely reach it")
}

// The point of compaction is the headroom it leaves, not the tokens it frees.
// Landing just under the threshold counts as a successful compaction and still
// re-triggers a round or two later, which is what the user sees as "constantly
// compacting".

func TestFallbackHistorySharesSummaryBudget(t *testing.T) {
	for _, previous := range []string{"", "Remember the project goal.", strings.Repeat("先确认需求，然后执行。", 2000)} {
		t.Run(fmt.Sprintf("previous_bytes_%d", len(previous)), func(t *testing.T) {
			c := New(&stubChat{err: assert.AnError}, newEstimator(t), testSettings())
			messages := []chat.Message{{Role: "user", Content: strings.Repeat("旧的对话内容。", 100)}}
			for range 40 {
				messages = append(messages, chat.Message{Role: "tool", Content: filler(100)})
			}
			messages = append(messages, chat.Message{Role: "user", Content: "最新任务：生成 final_report.csv"})
			text, degraded := c.summarizeHistory(t.Context(), &Preparation{
				PreviousSummary: previous, MessagesToSummarize: messages,
			})
			require.True(t, degraded)
			assert.LessOrEqual(t, c.estimator.EstimateString(text), c.settings.summaryBudget())
			assert.True(t, utf8.ValidString(text))
			assert.Contains(t, text, "最新任务：生成 final_report.csv")
			if previous != "" {
				assert.Contains(t, text, strings.Split(previous, "。")[0])
				assert.Contains(t, text, "context omitted")
			}
		})
	}
}

func TestSplitTurnFallbackStaysWithinPrefixBudget(t *testing.T) {
	settings := testSettings()
	settings.KeepRecentTokens = 1000
	estimator := newEstimator(t)
	model := &stubChat{err: assert.AnError}
	c := New(model, estimator, settings)
	const latestResult = "最新检索结果已保存。"
	messages := []chat.Message{
		{Role: "user", Content: "Summarize the experiment results."},
		{Role: "assistant", ToolCalls: []chat.ToolCall{{
			ID: "call-1", Type: "function", Function: chat.FunctionCall{
				Name: "search_knowledge", Arguments: `{"query":"experiment"}`,
			},
		}}},
		{
			Role: "tool", Name: "search_knowledge", ToolCallID: "call-1",
			Content: strings.Repeat("🧪", 200) + latestResult,
		},
		{Role: "assistant", Content: filler(200)},
	}

	result, err := c.Compact(t.Context(), messages, ReasonThreshold)
	require.NoError(t, err)
	require.True(t, result.SplitTurn)
	require.True(t, result.Degraded)
	_, prefix, found := strings.Cut(result.Summary, splitTurnSeparator)
	require.True(t, found)
	used, budget := estimator.EstimateString(prefix), c.Settings().turnPrefixBudget()
	t.Logf("fallback prefix uses %d estimated tokens (budget %d)", used, budget)
	assert.LessOrEqual(t, used, budget)
	assert.Contains(t, prefix, fallbackOmission)
	assert.Contains(t, prefix, latestResult)
	assert.True(t, utf8.ValidString(prefix))
	assert.Equal(t, messages[len(messages)-1], result.Messages[len(result.Messages)-1])
}
