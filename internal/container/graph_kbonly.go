//go:build kb_only

package container

import (
	"context"

	"go.uber.org/dig"

	"github.com/Tencent/WeKnora/internal/handler"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// registerGraphProviders wires the KB-only knowledge-graph repositories. The
// Neo4j driver is compiled out of this build, so graph writes and queries are
// accepted and dropped: entity extraction still runs (it feeds keyword and
// entity retrieval), it just has no graph database to persist into.
func registerGraphProviders(c *dig.Container) {
	must(c.Provide(func() handler.GraphDriver { return nil }))
	must(c.Provide(func() interfaces.RetrieveGraphRepository { return noopGraphRepository{} }))
	must(c.Provide(func() interfaces.GraphSearchRepository { return noopGraphRepository{} }))
}

// noopGraphRepository implements both graph repository interfaces as a no-op.
type noopGraphRepository struct{}

// AddGraph discards the graph.
func (noopGraphRepository) AddGraph(context.Context, types.NameSpace, []*types.GraphData) error {
	return nil
}

// DelGraph discards the deletion.
func (noopGraphRepository) DelGraph(context.Context, []types.NameSpace) error { return nil }

// SearchNode reports no matching graph.
func (noopGraphRepository) SearchNode(
	context.Context, types.NameSpace, []string,
) (*types.GraphData, error) {
	return nil, nil
}

// SearchGraph reports no graph backend, matching the full build's nil-driver
// behaviour (distinguished from an available backend with no matches).
func (noopGraphRepository) SearchGraph(
	context.Context, types.NameSpace, string,
) (*types.GraphSearchCandidates, error) {
	return nil, nil
}
