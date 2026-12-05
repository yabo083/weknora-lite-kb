package service

import (
	"context"
	stderrors "errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const degradeTestStoreID = "00000000-0000-0000-0000-0000000000d1"

type degradeTestRepo struct {
	interfaces.KnowledgeBaseRepository
	kb *types.KnowledgeBase
}

func (r *degradeTestRepo) GetKnowledgeBaseByID(_ context.Context, _ string) (*types.KnowledgeBase, error) {
	return r.kb, nil
}

func (r *degradeTestRepo) GetKnowledgeBaseByIDs(_ context.Context, _ []string) ([]*types.KnowledgeBase, error) {
	return []*types.KnowledgeBase{r.kb}, nil
}

type degradeTestModelService struct {
	interfaces.ModelService
	embedder embedding.Embedder
}

func (s *degradeTestModelService) GetEmbeddingModel(
	_ context.Context, _ string,
) (embedding.Embedder, error) {
	return s.embedder, nil
}

func (s *degradeTestModelService) GetEmbeddingModelForTenant(
	_ context.Context, _ string, _ uint64,
) (embedding.Embedder, error) {
	return s.embedder, nil
}

func (s *degradeTestModelService) GetModelByID(_ context.Context, _ string) (*types.Model, error) {
	return nil, stderrors.New("model lookup not used by this test")
}

type degradeTestEmbedder struct {
	embedding.Embedder
	mu    sync.Mutex
	calls int
	err   error
}

func (e *degradeTestEmbedder) Embed(ctx context.Context, _ string) ([]float32, error) {
	e.mu.Lock()
	e.calls++
	err := e.err
	e.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []float32{1, 2, 3, 4}, nil
}

func (e *degradeTestEmbedder) BatchEmbed(ctx context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i := range texts {
		vector, err := e.Embed(ctx, texts[i])
		if err != nil {
			return nil, err
		}
		out[i] = vector
	}
	return out, nil
}

func (e *degradeTestEmbedder) BatchEmbedWithPool(
	ctx context.Context, model embedding.Embedder, texts []string,
) ([][]float32, error) {
	return model.BatchEmbed(ctx, texts)
}

func (e *degradeTestEmbedder) GetModelName() string { return "degrade-test-embed" }
func (e *degradeTestEmbedder) GetDimensions() int   { return 4 }
func (e *degradeTestEmbedder) GetModelID() string   { return "degrade-test-embed-runtime" }

func (e *degradeTestEmbedder) callCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.calls
}

// degradeRecordingEngine records the retrieval params each leg received so
// the test can prove vector recall was dropped rather than attempted.
type degradeRecordingEngine struct {
	*fakeRetrieveEngineService
	mu     sync.Mutex
	params []types.RetrieveParams
}

func (e *degradeRecordingEngine) Retrieve(
	ctx context.Context, params types.RetrieveParams,
) ([]*types.RetrieveResult, error) {
	e.mu.Lock()
	e.params = append(e.params, params)
	e.mu.Unlock()
	return e.fakeRetrieveEngineService.Retrieve(ctx, params)
}

func (e *degradeRecordingEngine) seen() []types.RetrieveParams {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]types.RetrieveParams(nil), e.params...)
}

func newDegradeTestKB(keywordEnabled bool) *types.KnowledgeBase {
	return &types.KnowledgeBase{
		ID:               "kb-degrade-1",
		Name:             "degrade",
		TenantID:         1,
		Type:             types.KnowledgeBaseTypeDocument,
		EmbeddingModelID: "embed-degrade",
		IndexingStrategy: types.IndexingStrategy{
			VectorEnabled:  true,
			KeywordEnabled: keywordEnabled,
		},
	}
}

func newDegradeTestService(
	kb *types.KnowledgeBase,
	embedder embedding.Embedder,
	engine *degradeRecordingEngine,
) (*knowledgeBaseService, context.Context) {
	store := degradeTestStoreID
	kb.VectorStoreID = &store
	svc := &knowledgeBaseService{
		repo:         &degradeTestRepo{kb: kb},
		modelService: &degradeTestModelService{embedder: embedder},
		retrieveEngine: &fakeFanoutRegistry{
			byStore: map[string]interfaces.RetrieveEngineService{store: engine},
		},
		ownership: &fakeOwnership{owned: map[string]uint64{store: 1}},
	}
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
	return svc, ctx
}

func newDegradeTestEngine(err error) *degradeRecordingEngine {
	return &degradeRecordingEngine{fakeRetrieveEngineService: &fakeRetrieveEngineService{
		engineType: types.SQLiteRetrieverEngineType,
		support:    []types.RetrieverType{types.VectorRetrieverType, types.KeywordsRetrieverType},
		canned: []*types.IndexWithScore{{
			ID: "fts-hit", ChunkID: "fts-hit", KnowledgeID: "k1",
			KnowledgeBaseID: "kb-degrade-1", Score: 1,
		}},
		cannedErr: err,
	}}
}

func uniqueDegradeQuery(name string) string {
	return fmt.Sprintf("%s %d", name, time.Now().UnixNano())
}

// A transient upstream embedding failure must not fail the search: the query
// vector is dropped for this request and local FTS5 keyword recall answers.
func TestHybridSearchDegradesToKeywordOnTransientEmbeddingFailure(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "http 429", err: &api.HTTPError{StatusCode: 429}},
		{name: "http 500", err: &api.HTTPError{StatusCode: 500}},
		{name: "http 503", err: &api.HTTPError{StatusCode: 503}},
		{name: "transport timeout", err: &api.TransportError{
			Op: "send request", Err: context.DeadlineExceeded,
		}},
		{name: "transport reset", err: &api.TransportError{
			Op: "read response", Err: stderrors.New("connection reset by peer"),
		}},
		{name: "context deadline", err: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			embedder := &degradeTestEmbedder{err: tc.err}
			engine := newDegradeTestEngine(nil)
			svc, ctx := newDegradeTestService(newDegradeTestKB(true), embedder, engine)

			chunks, err := svc.hybridSearchCandidates(ctx, "kb-degrade-1", types.SearchParams{
				QueryText:  uniqueDegradeQuery(t.Name()),
				MatchCount: 5,
			})

			require.NoError(t, err, "a transient embedding failure must not fail the search")
			require.Len(t, chunks, 1)
			assert.Equal(t, "fts-hit", chunks[0].ChunkID)

			seen := engine.seen()
			require.Len(t, seen, 1, "only the keyword leg may run")
			assert.Equal(t, types.KeywordsRetrieverType, seen[0].RetrieverType)
			assert.Empty(t, seen[0].Embedding, "vector recall must not be attempted without a query vector")
		})
	}
}

// Configuration and request errors are the caller's to see; masking them as
// an empty keyword answer would hide a broken model setup.
func TestHybridSearchKeepsNonTransientEmbeddingErrors(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "http 400", err: &api.HTTPError{StatusCode: 400}},
		{name: "http 401", err: &api.HTTPError{StatusCode: 401}},
		{name: "http 403", err: &api.HTTPError{StatusCode: 403}},
		{name: "http 404", err: &api.HTTPError{StatusCode: 404}},
		{name: "http 422", err: &api.HTTPError{StatusCode: 422}},
		{name: "context canceled", err: context.Canceled},
		{name: "other", err: stderrors.New("model has no dimensions configured")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			embedder := &degradeTestEmbedder{err: tc.err}
			engine := newDegradeTestEngine(nil)
			svc, ctx := newDegradeTestService(newDegradeTestKB(true), embedder, engine)

			chunks, err := svc.hybridSearchCandidates(ctx, "kb-degrade-1", types.SearchParams{
				QueryText:  uniqueDegradeQuery(t.Name()),
				MatchCount: 5,
			})

			require.Error(t, err, "a non-transient embedding error must surface")
			assert.Nil(t, chunks)
			assert.Empty(t, engine.seen(), "keyword retrieval must not mask the real error")
		})
	}
}

// When keyword recall is impossible for the requested scope, the embedding
// error is the only truthful answer; an empty 200 would look like "no hits".
func TestHybridSearchReturnsEmbeddingErrorWhenKeywordRecallImpossible(t *testing.T) {
	for _, tc := range []struct {
		name string
		kb   *types.KnowledgeBase
	}{
		{name: "keyword indexing disabled", kb: newDegradeTestKB(false)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			embedder := &degradeTestEmbedder{err: &api.HTTPError{StatusCode: 429}}
			engine := newDegradeTestEngine(nil)
			svc, ctx := newDegradeTestService(tc.kb, embedder, engine)

			chunks, err := svc.hybridSearchCandidates(ctx, "kb-degrade-1", types.SearchParams{
				QueryText:  uniqueDegradeQuery(t.Name()),
				MatchCount: 5,
			})

			require.Error(t, err)
			assert.Nil(t, chunks)
			var httpErr *api.HTTPError
			require.ErrorAs(t, err, &httpErr)
			assert.Equal(t, 429, httpErr.StatusCode)
			assert.Empty(t, engine.seen())
		})
	}
}

// If keyword retrieval itself fails after the degradation decision, that
// failure is returned instead of being swallowed.
func TestHybridSearchReturnsKeywordFailureAfterDegrading(t *testing.T) {
	embedder := &degradeTestEmbedder{err: &api.HTTPError{StatusCode: 429}}
	keywordErr := stderrors.New("fts5 index unavailable")
	engine := newDegradeTestEngine(keywordErr)
	svc, ctx := newDegradeTestService(newDegradeTestKB(true), embedder, engine)

	chunks, err := svc.hybridSearchCandidates(ctx, "kb-degrade-1", types.SearchParams{
		QueryText:  uniqueDegradeQuery(t.Name()),
		MatchCount: 5,
	})

	require.Error(t, err, "a failing keyword fallback must not return an empty success")
	assert.Nil(t, chunks)
	require.Len(t, engine.seen(), 1)
	assert.Equal(t, types.KeywordsRetrieverType, engine.seen()[0].RetrieverType)
}

// Client cancellation must never be converted into a degraded answer.
func TestHybridSearchDoesNotDegradeOnCanceledContext(t *testing.T) {
	embedder := &degradeTestEmbedder{}
	engine := newDegradeTestEngine(nil)
	svc, ctx := newDegradeTestService(newDegradeTestKB(true), embedder, engine)

	canceled, cancel := context.WithCancel(ctx)
	cancel()

	chunks, err := svc.hybridSearchCandidates(canceled, "kb-degrade-1", types.SearchParams{
		QueryText:  uniqueDegradeQuery(t.Name()),
		MatchCount: 5,
	})

	require.Error(t, err)
	assert.True(t, stderrors.Is(err, context.Canceled) || stderrors.Is(err, context.DeadlineExceeded),
		"cancellation must surface as a context error, got %v", err)
	assert.Nil(t, chunks)
	assert.Empty(t, engine.seen())
}

func TestIsTransientEmbeddingErrorMatrix(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "429", err: &api.HTTPError{StatusCode: 429}, want: true},
		{name: "408", err: &api.HTTPError{StatusCode: 408}, want: true},
		{name: "502", err: &api.HTTPError{StatusCode: 502}, want: true},
		{name: "599", err: &api.HTTPError{StatusCode: 599}, want: true},
		{name: "400", err: &api.HTTPError{StatusCode: 400}, want: false},
		{name: "401", err: &api.HTTPError{StatusCode: 401}, want: false},
		{name: "403", err: &api.HTTPError{StatusCode: 403}, want: false},
		{name: "429 wrapped", err: fmt.Errorf("embedding: %w", &api.HTTPError{StatusCode: 429}), want: true},
		{name: "transport", err: &api.TransportError{Op: "send", Err: stderrors.New("boom")}, want: true},
		{name: "deadline", err: context.DeadlineExceeded, want: true},
		{name: "canceled", err: context.Canceled, want: false},
		{name: "canceled wrapped", err: fmt.Errorf("embed: %w", context.Canceled), want: false},
		{name: "plain", err: stderrors.New("bad config"), want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, isTransientEmbeddingError(tc.err))
		})
	}
}
