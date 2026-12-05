//go:build kb_only

package service

import (
	"context"
	"fmt"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// DatasetService is the KB-only placeholder for the parquet QA-dataset loader.
// Dataset evaluation is not part of this build, so every lookup reports it.
type DatasetService struct{}

// NewDatasetService returns the KB-only dataset service.
func NewDatasetService() interfaces.DatasetService { return &DatasetService{} }

// GetDatasetByID reports that dataset evaluation is not part of this build.
func (d *DatasetService) GetDatasetByID(_ context.Context, datasetID string) ([]*types.QAPair, error) {
	return nil, fmt.Errorf("dataset %q is not available in kb_only build", datasetID)
}
