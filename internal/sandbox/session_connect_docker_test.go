//go:build !kb_only

package sandbox

import (
	"context"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/stretchr/testify/require"
)

func TestDockerSessionConnectInspectsOnlyOnce(t *testing.T) {
	engine := newFakeDockerEngine()
	inspections := 0
	engine.inspectHook = func(id string) (container.InspectResponse, error) {
		inspections++
		return container.InspectResponse{ID: id, State: &container.State{Status: "running"}}, nil
	}
	client := newTestDockerClient(t, engine)
	handle, err := connectRemoteSession(context.Background(), wrapLangfuseRemoteClient(client),
		RemoteConnectRequest{SandboxID: "container-1"})
	require.NoError(t, err)
	require.Equal(t, "container-1", handle.ID())
	require.Equal(t, 1, inspections)
}
