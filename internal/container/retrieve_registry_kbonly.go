//go:build kb_only

package container

import (
	"context"
	"os"
	"strings"

	"gorm.io/gorm"

	sqliteRetrieverRepo "github.com/Tencent/WeKnora/internal/application/repository/retriever/sqlite"
	"github.com/Tencent/WeKnora/internal/application/service/retriever"
	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// initRetrieveEngineRegistry registers the local SQLite engine named in
// RETRIEVE_DRIVER, then loads persisted VectorStore rows into the byStoreID
// map. Remote drivers listed in the environment are reported and skipped:
// their constructors are compiled out of this build, so a misconfiguration is
// visible in the startup log instead of failing silently.
func initRetrieveEngineRegistry(
	db *gorm.DB, cfg *config.Config, auditSvc interfaces.AuditLogService,
	storeRepo interfaces.VectorStoreRepository, engineFactory interfaces.EngineFactory,
) (interfaces.RetrieveEngineRegistry, error) {
	registry := retriever.NewRetrieveEngineRegistry(storeRepo, engineFactory)
	log := logger.GetLogger(context.Background())
	auditSink := newAuditSinkAdapter(auditSvc)

	for _, entry := range strings.Split(os.Getenv("RETRIEVE_DRIVER"), ",") {
		driver := strings.TrimSpace(entry)
		if driver == "" {
			continue
		}
		if driver != "sqlite" {
			log.Warnf("retrieval driver %q is not enabled in kb_only build; skipping", driver)
			continue
		}
		sqliteRepo := sqliteRetrieverRepo.NewSQLiteRetrieveEngineRepository(db)
		if err := registry.Register(
			retriever.NewKVHybridRetrieveEngine(sqliteRepo, types.SQLiteRetrieverEngineType),
		); err != nil {
			log.Errorf("Register sqlite retrieve engine failed: %v", err)
		} else {
			log.Infof("Register sqlite retrieve engine success")
		}
	}

	// ─── DB store registration (byStoreID) ───
	if storeReg, ok := registry.(*retriever.RetrieveEngineRegistry); ok {
		loadDBStoresIntoRegistry(storeReg, db, cfg, auditSink)
	}

	return registry, nil
}
