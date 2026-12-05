//go:build kb_only

// KB-only builds ship the local SQLite + sqlite-vec driver only. Every remote
// vector / graph driver constructor is compiled out (engine_factory_full.go);
// asking for one of them fails loudly instead of silently falling back to a
// different index, so a misconfigured environment is visible in the logs.

package container

import (
	"context"
	"fmt"

	"gorm.io/gorm"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// newEngineForStore resolves a VectorStore row. Only the SQLite engine exists
// in this build; anything else reports the trimming explicitly.
func newEngineForStore(
	_ context.Context,
	store types.VectorStore,
	db *gorm.DB,
	_ *config.Config,
	_ auditSink,
) (interfaces.RetrieveEngineService, error) {
	if store.EngineType == types.SQLiteRetrieverEngineType {
		return createSQLiteEngine(store, db)
	}
	return nil, fmt.Errorf("driver %q is not enabled in kb_only build", store.EngineType)
}
