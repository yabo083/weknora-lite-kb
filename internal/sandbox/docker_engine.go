//go:build !kb_only

// Docker Engine plumbing for the docker backend.
//
// This file owns everything between WeKnora and the Docker Engine API that is
// not sandbox semantics: the narrow interface the adapter talks to (so unit
// tests need no daemon), how a daemon connection is built and shared, and how
// Engine errors are classified into the provider-neutral RemoteErrorKind.
//
// Connections are pooled per daemon endpoint. Managers are rebuilt on every
// request (see tenant_resolver.go), and each moby client owns an HTTP
// transport, so constructing one per request would leak a connection pool per
// request.

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// dockerEngineAPI is the slice of the Docker Engine API the sandbox adapter
// uses. It exists so tests can drive the adapter without a daemon; the real
// implementation is *client.Client, which satisfies it as-is.
type dockerEngineAPI interface {
	Ping(ctx context.Context, options client.PingOptions) (client.PingResult, error)

	ContainerCreate(ctx context.Context, options client.ContainerCreateOptions) (client.ContainerCreateResult, error)
	ContainerStart(
		ctx context.Context, containerID string, options client.ContainerStartOptions,
	) (client.ContainerStartResult, error)
	ContainerUnpause(
		ctx context.Context, containerID string, options client.ContainerUnpauseOptions,
	) (client.ContainerUnpauseResult, error)
	ContainerInspect(
		ctx context.Context, containerID string, options client.ContainerInspectOptions,
	) (client.ContainerInspectResult, error)
	ContainerList(ctx context.Context, options client.ContainerListOptions) (client.ContainerListResult, error)
	ContainerRemove(
		ctx context.Context, containerID string, options client.ContainerRemoveOptions,
	) (client.ContainerRemoveResult, error)

	ExecCreate(
		ctx context.Context, containerID string, options client.ExecCreateOptions,
	) (client.ExecCreateResult, error)
	ExecAttach(ctx context.Context, execID string, options client.ExecAttachOptions) (client.ExecAttachResult, error)
	// ExecStart starts an already-created exec. The terminal path uses it,
	// detached, to run a best-effort teardown of a shell it is abandoning:
	// a Docker exec can neither be re-attached nor stopped any other way.
	ExecStart(ctx context.Context, execID string, options client.ExecStartOptions) (client.ExecStartResult, error)
	ExecInspect(ctx context.Context, execID string, options client.ExecInspectOptions) (client.ExecInspectResult, error)
	// ExecResize resizes the TTY of a running exec, which is what backs the
	// interactive terminal's window-size changes.
	ExecResize(ctx context.Context, execID string, options client.ExecResizeOptions) (client.ExecResizeResult, error)

	// ContainerStatPath is the one archive endpoint this adapter uses, and only
	// against the activity marker's fixed path. The copy endpoints are
	// deliberately absent: they run as root and resolve symlinks, so exposing
	// them to caller-supplied paths would undo the file operations' reliance on
	// the kernel for access control (see DockerRemoteClient.WriteFile).
	ContainerStatPath(
		ctx context.Context, containerID string, options client.ContainerStatPathOptions,
	) (client.ContainerStatPathResult, error)

	ImageInspect(
		ctx context.Context, imageID string, opts ...client.ImageInspectOption,
	) (client.ImageInspectResult, error)
	ImagePull(ctx context.Context, refStr string, options client.ImagePullOptions) (client.ImagePullResponse, error)
	ImageList(ctx context.Context, options client.ImageListOptions) (client.ImageListResult, error)
	ImageRemove(
		ctx context.Context, imageID string, options client.ImageRemoveOptions,
	) (client.ImageRemoveResult, error)

	// ContainerCommit is a long call (a large skill image can take well
	// over the short RPC budget), so the timeout wrapper leaves it on the
	// caller's context the way it does ImagePull.
	ContainerCommit(
		ctx context.Context, containerID string, options client.ContainerCommitOptions,
	) (client.ContainerCommitResult, error)
}

var _ dockerEngineAPI = (*client.Client)(nil)

// dockerSandboxCapabilities are granted back after CapDrop=ALL.
//
// Everything Docker grants by default that a sandbox does not need is left
// dropped (NET_RAW, NET_BIND_SERVICE, MKNOD, SYS_CHROOT, AUDIT_WRITE,
// SETPCAP, SETFCAP). What remains is what a root-run package installer needs:
// CHOWN/DAC_OVERRIDE/FOWNER/FSETID for writing into image-owned directories
// and fixing up ownership, SETUID/SETGID because apt and pip drop privileges
// dockerEngineClientPool hands out one shared client per daemon endpoint.
type dockerEngineClientPool struct {
	mu      sync.Mutex
	clients map[string]*client.Client
}

// sharedDockerEngineClients is process-wide on purpose: two tenant configs
// pointing at the same daemon should share one connection pool, and the check
// endpoint builds throwaway configs that must not each open their own.
var sharedDockerEngineClients = &dockerEngineClientPool{
	clients: make(map[string]*client.Client),
}

// get returns the shared client for endpoint, building it on first use.
func (p *dockerEngineClientPool) get(endpoint dockerEndpoint) (*client.Client, error) {
	key := endpoint.key()
	p.mu.Lock()
	defer p.mu.Unlock()
	if existing, ok := p.clients[key]; ok {
		return existing, nil
	}
	built, err := newDockerEngineClient(endpoint)
	if err != nil {
		return nil, err
	}
	p.clients[key] = built
	return built, nil
}

// newDockerEngineClient builds a moby client for one endpoint.
//
// API version negotiation is deliberately not performed here: it costs a
// round-trip against a daemon that may be down, and it would happen inside
// whatever request first touches the pool. The client's default version is
// negotiated lazily by the moby client itself on the first call.
func newDockerEngineClient(endpoint dockerEndpoint) (*client.Client, error) {
	host := strings.TrimSpace(endpoint.Host)
	if host == "" {
		host = DetectLocalDockerHost()
	}

	// Do not set http.Client.Timeout. It covers the entire response body,
	// so a cold image pull or a file copy longer than the RPC budget is
	// killed mid-stream. Short calls are bounded by withDockerRPCTimeout;
	// pulls, exec hijacks and archive streams honour the caller's context.
	opts := []client.Opt{
		client.WithHost(host),
	}
	if endpoint.TLSCertPath != "" {
		// Certificates stay on the application host rather than in the
		// workspace config: they are deployment infrastructure, and keeping
		// them out of the database keeps them out of backups and API
		// responses. The daemon certificate is always verified — a remote
		// daemon accepts container creation, so an unauthenticated peer on
		// that socket is a root shell on the sandbox host.
		certPath := endpoint.TLSCertPath
		opts = append(opts, client.WithTLSClientConfig(
			filepath.Join(certPath, "ca.pem"),
			filepath.Join(certPath, "cert.pem"),
			filepath.Join(certPath, "key.pem"),
		))
	}

	// A TCP daemon address is a tenant-supplied endpoint like any other, so it
	// gets the same dial-time guard every other backend gets: saving the config
	// validates the address it was given, but a hostname can resolve to a public
	// address then and to 169.254.169.254 when the connection is actually made.
	// Reaching a private daemon stays possible through the config's own
	// "allow private endpoints" switch. Must come after WithHost, which
	// installs its own dialer.
	if dockerHostNeedsDialGuard(host) {
		opts = append(opts, client.WithDialContext(
			GuardedDialContext(OutboundURLPolicy{AllowPrivate: endpoint.AllowPrivate}),
		))
	}

	built, err := client.New(opts...)
	if err != nil {
		return nil, fmt.Errorf("sandbox: build docker client for %s: %w", host, err)
	}
	return built, nil
}

// dockerHostNeedsDialGuard reports whether host is a network endpoint whose
// dials must pass the outbound policy. Unix sockets are local to the WeKnora
// process and carry no address to check.
func dockerHostNeedsDialGuard(host string) bool {
	scheme, _, found := strings.Cut(strings.TrimSpace(host), "://")
	if !found {
		return false
	}
	switch strings.ToLower(scheme) {
	case "tcp", "http", "https":
		return true
	default:
		return false
	}
}

// dockerErrorKind classifies an Engine API error. The moby client tags its
// errors with containerd's errdefs, which is a far more reliable signal than
// the message text.
func dockerErrorKind(op string, err error) RemoteErrorKind {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded), cerrdefs.IsDeadlineExceeded(err):
		return RemoteErrorKindTimeout
	case cerrdefs.IsNotFound(err):
		// A missing image on create is a bad template, not a vanished sandbox:
		// classifying it as NotFound would tell the lifecycle it may rebind.
		if op == "Create" {
			return RemoteErrorKindInvalidRequest
		}
		return RemoteErrorKindNotFound
	case cerrdefs.IsUnauthorized(err), cerrdefs.IsPermissionDenied(err):
		return RemoteErrorKindAuthentication
	case cerrdefs.IsInvalidArgument(err):
		return RemoteErrorKindInvalidRequest
	case cerrdefs.IsNotImplemented(err):
		return RemoteErrorKindUnsupported
	case cerrdefs.IsConflict(err), cerrdefs.IsAlreadyExists(err):
		return RemoteErrorKindConflict
	case cerrdefs.IsResourceExhausted(err):
		return RemoteErrorKindCapacity
	case cerrdefs.IsUnavailable(err), client.IsErrConnectionFailed(err):
		return RemoteErrorKindUnavailable
	default:
		return RemoteErrorKindInternal
	}
}

// dockerError wraps an Engine API error as a RemoteError.
func dockerError(op string, err error) error {
	if err == nil {
		return nil
	}
	var existing *RemoteError
	if errors.As(err, &existing) {
		return err
	}
	return &RemoteError{
		Kind:     snapshotDeleteKind(op, dockerErrorKind(op, err), err.Error()),
		Provider: SandboxTypeDocker,
		Op:       op,
		Message:  err.Error(),
		Cause:    err,
	}
}

// dockerInvalidRequest reports a caller-side mistake that never reached the
// daemon (an unusable path, an unsupported request shape).
func dockerInvalidRequest(op, message string) error {
	return &RemoteError{
		Kind:     RemoteErrorKindInvalidRequest,
		Provider: SandboxTypeDocker,
		Op:       op,
		Message:  message,
	}
}

// awaitImagePull waits for a pull to finish. The daemon only performs the
// transfer while its progress stream is being consumed, so a caller that
// closes the body early aborts the pull.
func awaitImagePull(ctx context.Context, body client.ImagePullResponse) error {
	if body == nil {
		return nil
	}
	defer func() { _ = body.Close() }()
	return body.Wait(ctx)
}

// dockerStateOf normalizes a container state string. "exited" is deliberately
// NOT terminal: a stopped container keeps its filesystem and Connect restarts
// it, which is the closest Docker gets to E2B's pause + auto-resume.
func dockerStateOf(status container.ContainerState) RemoteSandboxState {
	switch strings.ToLower(strings.TrimSpace(string(status))) {
	case "running":
		return RemoteStateRunning
	case "paused", "exited", "created":
		return RemoteStatePaused
	case "restarting", "removing":
		return RemoteStateTransitioning
	case "dead":
		return RemoteStateTerminal
	case "":
		return RemoteStateUnknown
	default:
		return RemoteStateUnknown
	}
}

// dockerContainerLabels projects sandbox metadata onto container labels and
// stamps the ownership marker every sweep relies on.
func dockerContainerLabels(metadata map[string]string) map[string]string {
	labels := make(map[string]string, len(metadata)+1)
	for key, value := range metadata {
		labels[key] = value
	}
	labels[dockerManagedLabel] = "true"
	return labels
}

// dockerSandboxMetadata is the inverse of dockerContainerLabels: it strips the
// ownership marker so callers see exactly the metadata they supplied.
func dockerSandboxMetadata(labels map[string]string) map[string]string {
	if labels == nil {
		return nil
	}
	metadata := make(map[string]string, len(labels))
	for key, value := range labels {
		if key == dockerManagedLabel {
			continue
		}
		metadata[key] = value
	}
	return metadata
}

// dockerManagedLabel marks every container this backend creates. Sweeps filter
// on it so a WeKnora deployment sharing a daemon with other workloads can
// never delete a container it does not own.
const dockerManagedLabel = "com.weknora.sandbox.managed"

// dockerContainerStartedAt parses the daemon's RFC3339Nano timestamps, which
// are the zero value string "0001-01-01T00:00:00Z" when unset.
func dockerContainerStartedAt(state *container.State) time.Time {
	if state == nil {
		return time.Time{}
	}
	parsed, err := time.Parse(time.RFC3339Nano, state.StartedAt)
	if err != nil {
		return time.Time{}
	}
	return parsed.UTC()
}
