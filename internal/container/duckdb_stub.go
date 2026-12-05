//go:build kb_only

// The KB-only build has no agent / data-analysis pipeline, so the DuckDB
// analytics engine is compiled out entirely (the static library alone is
// ~200MB). NewDuckDB keeps the provider slot wired without pulling the driver.
package container

import "database/sql"

// NewDuckDB reports no analytics engine. Consumers accept a nil *sql.DB.
func NewDuckDB() (*sql.DB, error) {
	return nil, nil
}
