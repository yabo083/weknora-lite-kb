//go:build kb_only

package service

import (
	"context"
	"fmt"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/types"
)

// testVectorStoreConnection answers connection probes in a KB-only build.
// Only the local SQLite engine exists here; naming a remote driver reports the
// trimming instead of pretending the endpoint is unreachable.
func testVectorStoreConnection(
	_ context.Context,
	engineType types.RetrieverEngineType,
	_ types.ConnectionConfig,
) (string, error) {
	switch engineType {
	case types.SQLiteRetrieverEngineType:
		// SQLite is file-based, no remote connection to test
		return "", nil
	case types.PostgresRetrieverEngineType,
		types.ElasticsearchRetrieverEngineType,
		types.OpenSearchRetrieverEngineType,
		types.QdrantRetrieverEngineType,
		types.MilvusRetrieverEngineType,
		types.WeaviateRetrieverEngineType,
		types.DorisRetrieverEngineType,
		types.TencentVectorDBRetrieverEngineType:
		return "", errors.NewBadRequestError(
			fmt.Sprintf("driver %q is not enabled in kb_only build", engineType))
	default:
		return "", errors.NewBadRequestError(
			fmt.Sprintf("connection test not supported for engine type: %s", engineType))
	}
}
