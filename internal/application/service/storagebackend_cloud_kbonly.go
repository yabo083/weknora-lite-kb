//go:build kb_only

package service

import (
	"context"
	"fmt"

	"github.com/Tencent/WeKnora/internal/types"
)

// testCloudStorageConnectivity reports that the requested cloud driver is not
// part of this build. Only the local filesystem provider exists here.
func testCloudStorageConnectivity(_ context.Context, provider string, _ types.StorageBackendConfig) error {
	return fmt.Errorf("storage provider %q is not enabled in kb_only build", provider)
}
