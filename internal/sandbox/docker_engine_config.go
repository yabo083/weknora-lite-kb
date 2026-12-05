package sandbox

// Docker engine configuration helpers that do not touch the moby SDK: the
// tuning defaults, the daemon-endpoint identity, and the pre-dial validators.
// They stay in every build so workspace configs are validated identically
// whether or not the Docker backend itself is compiled in (docker_engine.go).

import (
	"fmt"
	"strings"
	"time"
)

// DefaultDockerHost is the last-resort daemon endpoint when the config, the
// DOCKER_HOST environment variable, and the current docker CLI context are
// all empty. Linux installs typically expose this socket; macOS tools such
// as Colima do not.
const DefaultDockerHost = "unix:///var/run/docker.sock"

// DefaultDockerHTTPTimeout bounds a single short Engine API call (ping, create,
// inspect, list, exec create/inspect). Streaming and long storage calls —
// image pull, image remove with prune, commit, exec hijack, archive copy —
// use the caller's context instead, because a 30s deadline would kill them
// mid-body.
const DefaultDockerHTTPTimeout = 30 * time.Second

// DefaultDockerIdleTTL is how long a session container may go without an exec
// before the idle sweep reclaims it. The daemon has no TTL of its own, so this
// is the only thing standing between an abandoned session and a container that
// lives until the host runs out of memory.
const DefaultDockerIdleTTL = 30 * time.Minute

// DefaultDockerMemoryLimit / DefaultDockerCPULimit / DefaultDockerPidsLimit are
// the per-sandbox resource ceilings applied when a config names none. They are
// deliberately larger than the stateless backend's old 256MB/1CPU: a session
// container hosts a whole turn's work (package installs, data processing),
// not one short script.
const (
	DefaultDockerMemoryLimit int64 = 2 * 1024 * 1024 * 1024
	DefaultDockerCPULimit          = 2.0
	DefaultDockerPidsLimit   int64 = 512
)

// while unpacking, KILL so a supervisor can stop its own children.
var dockerSandboxCapabilities = []string{
	"CHOWN", "DAC_OVERRIDE", "FOWNER", "FSETID", "SETGID", "SETUID", "KILL",
}

// dockerEndpoint is the identity of a daemon connection. Two configs with
// equal endpoints may share a client.
type dockerEndpoint struct {
	Host string

	// TLSCertPath is a directory holding ca.pem / cert.pem / key.pem, the
	// layout Docker's own DOCKER_CERT_PATH uses. Empty means plain HTTP,
	// which is only acceptable for a local unix socket.
	TLSCertPath string

	// AllowPrivate mirrors the config's outbound policy. It is part of the
	// endpoint identity because it changes the dialer this client installs:
	// sharing a pooled client between a permissive and a restrictive config
	// would hand the restrictive one a connection it is not allowed to make.
	AllowPrivate bool

	Timeout time.Duration
}

func (e dockerEndpoint) key() string {
	// Timeout is applied per RPC, not on the HTTP client, so two configs
	// that differ only in HTTP timeout still share one connection pool.
	return fmt.Sprintf("%s|%s|%t", e.Host, e.TLSCertPath, e.AllowPrivate)
}

// ValidateDockerHost checks a daemon endpoint before it is stored or dialled.
//
// A TCP endpoint gets the same outbound treatment as any other workspace-
// supplied URL: a daemon socket accepts container creation, so an admin who
// can point it anywhere can make WeKnora talk to an arbitrary internal
// service. Unix sockets are local by definition and only have to be absolute.
func ValidateDockerHost(host string, allowPrivate bool) error {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" {
		return nil
	}
	scheme, address, found := strings.Cut(trimmed, "://")
	if !found {
		return fmt.Errorf(
			"sandbox: docker host %q must include a scheme (unix:// or tcp://)", host)
	}
	switch strings.ToLower(scheme) {
	case "unix":
		if !strings.HasPrefix(address, "/") {
			return fmt.Errorf("sandbox: docker unix socket path %q must be absolute", address)
		}
		return nil
	case "tcp", "http", "https":
		// The guard speaks HTTP; the daemon's TCP endpoint is an HTTP
		// endpoint, so the check is the same one every other backend gets.
		return ValidateOutboundURLWithPolicy(
			"http://"+address, OutboundURLPolicy{AllowPrivate: allowPrivate},
		)
	default:
		return fmt.Errorf("sandbox: unsupported docker host scheme %q", scheme)
	}
}

// ValidateDockerRemoteTLS requires client certificates for a TCP daemon.
// A remote Engine API that accepts container creation is a root shell on
// that host; plaintext tcp://2375 is not an acceptable way to reach it.
// Unix sockets are local to the WeKnora process and do not use TLS.
func ValidateDockerRemoteTLS(host, tlsCertPath string) error {
	trimmed := strings.TrimSpace(host)
	if trimmed == "" {
		return nil
	}
	scheme, _, found := strings.Cut(trimmed, "://")
	if !found {
		return nil
	}
	switch strings.ToLower(scheme) {
	case "tcp", "http", "https":
		if strings.TrimSpace(tlsCertPath) == "" {
			return fmt.Errorf(
				"sandbox: remote docker host %q requires a TLS certificate directory", host)
		}
	}
	return nil
}

// ValidateDockerNetworkMode allows only bridge (egress) and none (no egress).
//
// host and container: modes share another namespace outright, which would put
// sandbox code on the WeKnora host's or a sibling container's network. A
// user-defined network name is refused for the weaker but equally real version
// of the same problem: the usual deployment reaches its daemon through the
// mounted docker.sock, so naming the deployment's own compose network would
// place a sandbox on the same L3 network as Postgres and Redis. Only the
// operator can judge what a given named network exposes, and this value is set
// per workspace config, so it is not theirs to choose.
func ValidateDockerNetworkMode(mode string) error {
	trimmed := strings.TrimSpace(mode)
	if trimmed == "" {
		return nil
	}
	switch strings.ToLower(trimmed) {
	case "bridge", "none":
		return nil
	}
	return fmt.Errorf(
		"sandbox: docker network mode %q is not allowed; use \"bridge\" or \"none\"",
		mode)
}
