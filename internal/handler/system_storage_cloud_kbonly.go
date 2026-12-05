//go:build kb_only

package handler

import (
	"context"

	"github.com/gin-gonic/gin"
)

// checkCloudStorage answers storage-engine connectivity probes in a KB-only
// build. Only local storage exists here, so any cloud provider reports the
// trimming instead of probing an endpoint that has no driver behind it.
func (h *SystemHandler) checkCloudStorage(c *gin.Context, _ context.Context, req StorageCheckRequest) {
	switch req.Provider {
	case "", "local":
		c.JSON(200, gin.H{"code": 0, "data": StorageCheckResponse{OK: true, Message: "本地存储无需检测"}})
	default:
		c.JSON(200, gin.H{"code": 0, "data": StorageCheckResponse{
			OK:      false,
			Message: "该存储引擎在 kb_only 构建中不可用",
		}})
	}
}
