//go:build kb_only

// KB-only builds carry no Docker SDK (moby/moby). The Docker sandbox backend
// is therefore permanently unavailable: every constructor fails with
// ErrDockerBackendDisabled. The SDK-free configuration helpers — the tuning
// defaults, daemon-endpoint identity, host detection, enablement gate and
// pre-dial validators — stay in docker_engine_config.go / docker_host.go /
// docker_enabled.go so workspace configs are handled exactly as in the full
// build, up to the point where a client would be dialled.

package sandbox

import (
	"context"
	"time"
)

// DockerRemoteClient is an inert placeholder: the real client speaks the
// Docker Engine API through the moby SDK, which this build does not link.
type DockerRemoteClient struct{}

// KeepAlive refuses, keeping the type's keep-aliver capability explicit.
func (*DockerRemoteClient) KeepAlive(context.Context, RemoteSandboxHandle, time.Duration) error {
	return ErrDockerBackendDisabled
}

// NewDockerRemoteClient reports the trimmed backend.
func NewDockerRemoteClient(*Config) (RemoteSandboxClient, error) {
	return nil, ErrDockerBackendDisabled
}

// NewDockerRemoteClientForCheck reports the trimmed backend.
func NewDockerRemoteClientForCheck(*Config) (RemoteSandboxClient, error) {
	return nil, ErrDockerBackendDisabled
}
