package service

import (
	"context"
	"errors"
	"net"

	"github.com/Tencent/WeKnora/internal/models/api"
)

// embeddingDegradedMarker is the stable field value logged when a hybrid
// search continues without its query vector.
const embeddingDegradedMarker = "embedding_unavailable"

// isTransientEmbeddingError reports whether a query-embedding failure is an
// upstream capacity problem worth degrading for, rather than a request or
// configuration error the caller must see:
//
//   - HTTP 429, 408 and 5xx from the embedding endpoint;
//   - transport failures (connect, reset, DNS) and timeouts;
//   - context deadline exceeded (a request timeout, not a cancellation).
//
// Everything else — 400/401/403/404/422, model lookup failures, dimension
// drift, and client cancellation — is returned unchanged. Degrading on those
// would hide a misconfigured model or answer a request the caller aborted.
func isTransientEmbeddingError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}

	var httpErr *api.HTTPError
	if errors.As(err, &httpErr) {
		switch {
		case httpErr.StatusCode == 408, httpErr.StatusCode == 429:
			return true
		case httpErr.StatusCode >= 500 && httpErr.StatusCode <= 599:
			return true
		default:
			return false
		}
	}

	var transportErr *api.TransportError
	if errors.As(err, &transportErr) {
		return true
	}

	var netErr net.Error
	if errors.As(err, &netErr) {
		return netErr.Timeout()
	}
	return false
}
