package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/types"
)

// TestConnection tests connectivity to a vector database.
// Returns the detected server version on success (e.g., "7.10.1"), empty string if unknown.
func (s *vectorStoreService) TestConnection(
	ctx context.Context,
	engineType types.RetrieverEngineType,
	config types.ConnectionConfig,
) (string, error) {
	return testVectorStoreConnection(ctx, engineType, config)
}
