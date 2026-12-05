//go:build !kb_only

package sandbox

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDockerKeepAliveRunsANoOpExecThatTouchesTheActivityMarker(t *testing.T) {
	engine := newFakeDockerEngine()
	docker := newTestDockerClient(t, engine)

	require.NoError(t, docker.KeepAlive(context.Background(), testHandle("container-1"), time.Minute))

	require.Len(t, engine.execOptions, 1)
	cmd := engine.execOptions[0].Cmd
	require.Contains(t, cmd[2], dockerActivityMarker)
	require.Equal(t, []string{"weknora-exec", "true"}, cmd[3:])
}
