//go:build kb_only

package container

import (
	"fmt"

	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// newCloudFileService reports that the requested cloud object store is not
// part of this build. Only local (and dummy) storage exist in KB-only builds.
func newCloudFileService(storageType string) (interfaces.FileService, error) {
	return nil, fmt.Errorf("storage type %q is not enabled in kb_only build", storageType)
}
