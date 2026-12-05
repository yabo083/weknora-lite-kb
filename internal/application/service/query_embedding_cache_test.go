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

	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// countingQueryEmbedder records how many embed calls actually reached the
// upstream, which is what singleflight and the cache must keep at one.
type countingQueryEmbedder struct {
	embedding.Embedder
	mu     sync.Mutex
	calls  int
	vector []float32
	delay  time.Duration
	err    error
}

func (e *countingQueryEmbedder) Embed(_ context.Context, _ string) ([]float32, error) {
	e.mu.Lock()
	e.calls++
	delay, err, vector := e.delay, e.err, e.vector
	e.mu.Unlock()
	if delay > 0 {
		time.Sleep(delay)
	}
	if err != nil {
		return nil, err
	}
	if vector != nil {
		return vector, nil
	}
	return []float32{1, 2, 3, 4}, nil
}

func (e *countingQueryEmbedder) BatchEmbed(ctx context.Context, texts []string) ([][]float32, error) {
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

func (e *countingQueryEmbedder) BatchEmbedWithPool(
	ctx context.Context, model embedding.Embedder, texts []string,
) ([][]float32, error) {
	return model.BatchEmbed(ctx, texts)
}

func (e *countingQueryEmbedder) GetModelName() string { return "counting-embed" }
func (e *countingQueryEmbedder) GetDimensions() int   { return 4 }
func (e *countingQueryEmbedder) GetModelID() string   { return "counting-embed-runtime" }

func (e *countingQueryEmbedder) callCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.calls
}

type cacheTestRepo struct {
	interfaces.KnowledgeBaseRepository
	kb *types.KnowledgeBase
}

func (r *cacheTestRepo) GetKnowledgeBaseByID(_ context.Context, _ string) (*types.KnowledgeBase, error) {
	return r.kb, nil
}

type cacheTestModelService struct {
	interfaces.ModelService
	embedder embedding.Embedder
}

func (s *cacheTestModelService) GetEmbeddingModel(
	_ context.Context, _ string,
) (embedding.Embedder, error) {
	return s.embedder, nil
}

func newCacheTestService(embedder embedding.Embedder, modelID string) *knowledgeBaseService {
	return &knowledgeBaseService{
		repo: &cacheTestRepo{kb: &types.KnowledgeBase{
			ID: "kb-cache", TenantID: 1, EmbeddingModelID: modelID,
		}},
		modelService: &cacheTestModelService{embedder: embedder},
	}
}

// Concurrent identical queries must reach the embedder exactly once: the
// cache dedupes the in-flight misses instead of billing one request per
// caller (which is also what triggers upstream 429s).
func TestGetQueryEmbeddingSingleflightDedupesConcurrentQueries(t *testing.T) {
	embedder := &countingQueryEmbedder{delay: 50 * time.Millisecond}
	svc := newCacheTestService(embedder, fmt.Sprintf("model-singleflight-%d", time.Now().UnixNano()))
	query := fmt.Sprintf("singleflight query %d", time.Now().UnixNano())
	ctx := context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))

	const goroutines = 16
	var wg sync.WaitGroup
	errs := make([]error, goroutines)
	vectors := make([][]float32, goroutines)
	start := make(chan struct{})
	for i := range goroutines {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			vectors[i], errs[i] = svc.GetQueryEmbedding(ctx, "kb-cache", query)
		}(i)
	}
	close(start)
	wg.Wait()

	for i := range goroutines {
		require.NoError(t, errs[i])
		require.Len(t, vectors[i], 4)
		assert.Equal(t, []float32{1, 2, 3, 4}, vectors[i])
	}
	assert.Equal(t, 1, embedder.callCount(),
		"concurrent identical queries must share one embedder call")

	// A later identical query is served from the cache.
	_, err := svc.GetQueryEmbedding(ctx, "kb-cache", query)
	require.NoError(t, err)
	assert.Equal(t, 1, embedder.callCount(), "a cached query must not call the embedder again")
}

// The key must separate queries, models, tenants, and vector widths so that
// one model's vector is never reused for another.
func TestQueryEmbeddingCacheKeySeparatesVectorSpaces(t *testing.T) {
	embedder := &countingQueryEmbedder{}
	base := queryEmbeddingCacheKey(1, "model-a", embedder, "same query")

	assert.NotEqual(t, base, queryEmbeddingCacheKey(2, "model-a", embedder, "same query"),
		"tenants must not share vectors")
	assert.NotEqual(t, base, queryEmbeddingCacheKey(1, "model-b", embedder, "same query"),
		"configured model ids must not share vectors")
	assert.NotEqual(t, base, queryEmbeddingCacheKey(1, "model-a", embedder, "other query"),
		"different query texts must not share vectors")

	narrowEmbedder := &widthEmbedder{dimensions: 2, name: "counting-embed"}
	assert.NotEqual(t, base, queryEmbeddingCacheKey(1, "model-a", narrowEmbedder, "same query"),
		"different vector widths must not share vectors")
}

type widthEmbedder struct {
	embedding.Embedder
	dimensions int
	name       string
}

func (e *widthEmbedder) GetDimensions() int   { return e.dimensions }
func (e *widthEmbedder) GetModelName() string { return e.name }

func TestQueryEmbeddingCacheEvictsOldestBeyondBound(t *testing.T) {
	now := time.Unix(1_000, 0)
	cache := newQueryEmbeddingCache(3, time.Minute)
	cache.now = func() time.Time { return now }

	for i := range 5 {
		cache.put(fmt.Sprintf("k%d", i), []float32{float32(i)})
	}

	assert.Equal(t, 3, cache.len(), "the cache must stay within its entry bound")
	for _, key := range []string{"k0", "k1"} {
		_, ok := cache.get(key)
		assert.False(t, ok, "the oldest entries must be evicted")
	}
	for _, key := range []string{"k2", "k3", "k4"} {
		_, ok := cache.get(key)
		assert.True(t, ok, "the newest entries must survive")
	}
}

func TestQueryEmbeddingCacheExpiresEntries(t *testing.T) {
	now := time.Unix(2_000, 0)
	cache := newQueryEmbeddingCache(4, time.Minute)
	cache.now = func() time.Time { return now }

	cache.put("k", []float32{1})
	_, ok := cache.get("k")
	require.True(t, ok)

	now = now.Add(time.Minute + time.Second)
	_, ok = cache.get("k")
	assert.False(t, ok, "an entry older than the TTL must not be served")
	assert.Equal(t, 0, cache.len(), "an expired entry must be dropped on lookup")
}

// Failures are never cached: an upstream outage must not pin a failed
// answer for the whole TTL.
func TestQueryEmbeddingCacheDoesNotCacheFailures(t *testing.T) {
	cache := newQueryEmbeddingCache(4, time.Minute)
	cause := stderrors.New("upstream 429")
	calls := 0
	embed := func(context.Context) ([]float32, error) {
		calls++
		return nil, cause
	}
	ctx := context.Background()

	_, err := cache.do(ctx, "key", embed)
	require.ErrorIs(t, err, cause)
	_, err = cache.do(ctx, "key", embed)
	require.ErrorIs(t, err, cause)
	assert.Equal(t, 2, calls, "a failed embed must be retried, not cached")
	assert.Equal(t, 0, cache.len())
}

func TestQueryEmbeddingCacheSkipsEmptyVectors(t *testing.T) {
	cache := newQueryEmbeddingCache(4, time.Minute)
	embed := func(context.Context) ([]float32, error) { return nil, nil }

	vector, err := cache.do(context.Background(), "key", embed)
	require.NoError(t, err)
	assert.Empty(t, vector)
	assert.Equal(t, 0, cache.len(), "an empty vector must not occupy an entry")
}
