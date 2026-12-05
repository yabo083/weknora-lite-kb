package service

import (
	"container/list"
	"context"
	"crypto/sha256"
	"fmt"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/types"
)

const (
	// queryEmbeddingCacheMaxEntries bounds the cache by entry count, not by
	// bytes: one entry is a query hash plus one vector, so 256 entries is a
	// few hundred KiB even at 1536 dimensions.
	queryEmbeddingCacheMaxEntries = 256
	// queryEmbeddingCacheTTL is the staleness bound for a cached query
	// vector. Embedding model configuration is part of the key, so a config
	// change starts a new key rather than serving an old vector.
	queryEmbeddingCacheTTL = 5 * time.Minute
	// queryEmbeddingFlightTimeout caps the shared singleflight call when the
	// initiating caller's deadline no longer applies. Embedding clients carry
	// their own request timeout (60s by default); this is the backstop that
	// keeps a shared flight from holding a slot forever.
	queryEmbeddingFlightTimeout = 60 * time.Second
)

// queryEmbeddingCacheEntry is one cached query vector. The query text itself
// is never stored: the key carries a SHA-256 digest instead.
type queryEmbeddingCacheEntry struct {
	key       string
	vector    []float32
	expiresAt time.Time
}

// queryEmbeddingCache is a process-local, bounded LRU of successful query
// embeddings. Concurrent misses for the same key are collapsed into one
// embedder call with singleflight. Failures are never cached, so a transient
// upstream error does not pin an empty answer for the TTL.
type queryEmbeddingCache struct {
	mu         sync.Mutex
	maxEntries int
	ttl        time.Duration
	now        func() time.Time
	order      *list.List
	entries    map[string]*list.Element
	group      singleflight.Group
}

func newQueryEmbeddingCache(maxEntries int, ttl time.Duration) *queryEmbeddingCache {
	if maxEntries <= 0 {
		maxEntries = queryEmbeddingCacheMaxEntries
	}
	if ttl <= 0 {
		ttl = queryEmbeddingCacheTTL
	}
	return &queryEmbeddingCache{
		maxEntries: maxEntries,
		ttl:        ttl,
		now:        time.Now,
		order:      list.New(),
		entries:    make(map[string]*list.Element, maxEntries),
	}
}

// sharedQueryEmbeddingCache is the process-wide cache. It is bounded, holds
// no tenant objects, and stores only vectors of successfully embedded queries.
var sharedQueryEmbeddingCache = newQueryEmbeddingCache(
	queryEmbeddingCacheMaxEntries, queryEmbeddingCacheTTL)

// get returns a live vector for key. Expired entries are dropped on sight.
func (c *queryEmbeddingCache) get(key string) ([]float32, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.entries[key]
	if !ok {
		return nil, false
	}
	entry := el.Value.(*queryEmbeddingCacheEntry)
	if !c.now().Before(entry.expiresAt) {
		c.order.Remove(el)
		delete(c.entries, key)
		return nil, false
	}
	c.order.MoveToFront(el)
	return entry.vector, true
}

// put stores a successful vector, refreshing the entry when the key already
// exists and evicting the least recently used entries beyond the bound.
func (c *queryEmbeddingCache) put(key string, vector []float32) {
	if len(vector) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if el, ok := c.entries[key]; ok {
		entry := el.Value.(*queryEmbeddingCacheEntry)
		entry.vector = vector
		entry.expiresAt = now.Add(c.ttl)
		c.order.MoveToFront(el)
		return
	}
	entry := &queryEmbeddingCacheEntry{key: key, vector: vector, expiresAt: now.Add(c.ttl)}
	c.entries[key] = c.order.PushFront(entry)
	c.evictLocked(now)
}

// evictLocked drops expired entries from the cold end, then the oldest
// entries while the cache is over its bound.
func (c *queryEmbeddingCache) evictLocked(now time.Time) {
	for c.order.Len() > 0 {
		back := c.order.Back()
		entry := back.Value.(*queryEmbeddingCacheEntry)
		if now.Before(entry.expiresAt) {
			break
		}
		c.order.Remove(back)
		delete(c.entries, entry.key)
	}
	for c.order.Len() > c.maxEntries {
		back := c.order.Back()
		entry := back.Value.(*queryEmbeddingCacheEntry)
		c.order.Remove(back)
		delete(c.entries, entry.key)
	}
}

func (c *queryEmbeddingCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}

// do returns the cached vector for key, or calls embed once for every
// concurrent caller missing on the same key. A cancelled caller stops
// waiting, but the shared flight itself is detached from whichever caller
// happened to start it: folding every waiter onto one upstream request must
// not let one client's disconnect fail the others.
func (c *queryEmbeddingCache) do(
	ctx context.Context, key string, embed func(context.Context) ([]float32, error),
) ([]float32, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}
	if vector, ok := c.get(key); ok {
		return vector, nil
	}

	results := c.group.DoChan(key, func() (any, error) {
		// Another flight may have finished between the miss above and this
		// call winning the key.
		if vector, ok := c.get(key); ok {
			return vector, nil
		}
		flightCtx, cancel := context.WithTimeout(
			context.WithoutCancel(ctx), queryEmbeddingFlightTimeout)
		defer cancel()
		vector, err := embed(flightCtx)
		if err != nil {
			return nil, err
		}
		c.put(key, vector)
		return vector, nil
	})

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case result := <-results:
		if result.Err != nil {
			return nil, result.Err
		}
		vector, _ := result.Val.([]float32)
		return vector, nil
	}
}

// queryEmbeddingCacheKey binds a cached vector to everything that makes it
// reusable: the query text, the knowledge base's configured embedding model,
// the caller's tenant, and the resolved model name and vector width after
// tenant routing. The query text is hashed so the cache never retains user
// input. A provider endpoint swapped under the same model name and width is
// not part of the key; the 5-minute TTL bounds how long such a change can
// serve a stale vector.
func queryEmbeddingCacheKey(
	tenantID uint64, kbModelID string, model embedding.Embedder, queryText string,
) string {
	digest := sha256.Sum256([]byte(queryText))
	modelName, dimensions := "", 0
	if model != nil {
		modelName = model.GetModelName()
		dimensions = model.GetDimensions()
	}
	return fmt.Sprintf("%d\x00%s\x00%s\x00%d\x00%x",
		tenantID, kbModelID, modelName, dimensions, digest)
}

// embedQueryCached embeds a search query through the process-wide cache.
// Blank queries and empty vectors are passed through rather than cached.
func (s *knowledgeBaseService) embedQueryCached(
	ctx context.Context, tenantID uint64, kbModelID string,
	model embedding.Embedder, queryText string,
) ([]float32, error) {
	embed := func() ([]float32, error) {
		return model.Embed(types.WithEmbedQuery(ctx), queryText)
	}
	if strings.TrimSpace(queryText) == "" {
		return embed()
	}
	return sharedQueryEmbeddingCache.do(
		ctx, queryEmbeddingCacheKey(tenantID, kbModelID, model, queryText),
		func(embedCtx context.Context) ([]float32, error) {
			return model.Embed(types.WithEmbedQuery(embedCtx), queryText)
		})
}
