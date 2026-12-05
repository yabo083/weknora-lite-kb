//go:build !kb_only

package handler

import "github.com/neo4j/neo4j-go-driver/v6/neo4j"

// GraphDriver is the graph database handle the system handler reports on. The
// full build binds it to the Neo4j driver; KB-only builds have no graph driver
// and bind it to an opaque nil-able placeholder (graph_driver_kbonly.go).
type GraphDriver = neo4j.Driver
