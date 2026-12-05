package sandbox

import "testing"

func isolateDockerEnabled(t *testing.T) {
	t.Helper()
	ClearDockerBackendEnabledOverride()
	t.Cleanup(ClearDockerBackendEnabledOverride)
}
