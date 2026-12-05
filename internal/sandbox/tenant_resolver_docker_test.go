//go:build !kb_only

package sandbox

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/Tencent/WeKnora/internal/types"
)

// Docker is a session-scoped backend like the MicroVM ones: it must resolve to
// a SessionBoundManager that advertises shell_exec and the session file store,
// not to the stateless DefaultManager it used to get.
func TestResolveBuildsSessionBoundManagerForDocker(t *testing.T) {
	// Pinned so the resolved daemon endpoint does not depend on whatever the
	// machine running the tests points its docker CLI at: a developer on a
	// tcp:// daemon would otherwise trip the TLS requirement.
	t.Setenv("DOCKER_HOST", "unix:///var/run/docker.sock")
	isolateDockerEnabled(t)
	t.Setenv(DockerBackendEnabledEnv, "true")

	resolver, fallback := newTestResolver(t, &stubTenantConfigLoader{
		result: ResolvedTenantSandboxConfig{
			Config: &types.TenantSandboxConfig{
				SandboxType: "docker",
				Docker: &types.DockerSandboxConfig{
					Image: "wechatopenai/weknora-sandbox:test",
				},
			},
			Found: true,
		},
	})

	mgr, err := resolver.Resolve(context.Background(), 42, "cfg-docker")

	require.NoError(t, err)
	require.NotSame(t, fallback, mgr)
	require.Equal(t, SandboxTypeDocker, mgr.GetType())

	capabilities, ok := mgr.(SessionCapabilityProvider)
	require.True(t, ok, "docker must expose session-scoped capabilities")
	require.NotNil(t, capabilities.SessionShellExecutor())
	require.NotNil(t, capabilities.SessionFileStore())
}
