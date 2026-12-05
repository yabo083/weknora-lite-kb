//go:build kb_only

package langfuse

import (
	"context"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// newExporter returns a discarding exporter. KB-only builds keep the tracing
// API and the local logs, but the OTLP/HTTP transport (and the gRPC, protobuf
// and QUIC stacks it drags in) is compiled out: spans are produced and dropped
// locally, and nothing is sent to Langfuse/LiteFuse.
func newExporter(context.Context, Config) (sdktrace.SpanExporter, error) {
	return discardExporter{}, nil
}

// discardExporter implements sdktrace.SpanExporter and discards every span.
type discardExporter struct{}

// ExportSpans drops the batch.
func (discardExporter) ExportSpans(context.Context, []sdktrace.ReadOnlySpan) error { return nil }

// Shutdown is a no-op.
func (discardExporter) Shutdown(context.Context) error { return nil }
