//go:build kb_only

package handler

// GraphDriver is a placeholder in KB-only builds: the Neo4j driver is compiled
// out (graph_kbonly.go in the container), so the system status endpoint always
// reports the graph database as not enabled.
type GraphDriver = any
