//go:build !kb_only

package router

import (
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

// registerSwaggerRoutes mounts the dev-only Swagger UI. The UI assets are
// ~8MB of embedded files, so KB-only builds compile this route out
// (swagger_kbonly.go).
func registerSwaggerRoutes(r *gin.Engine) {
	// 通过 GIN_MODE 环境变量判断：release 模式下禁用 Swagger
	if gin.Mode() == gin.ReleaseMode {
		return
	}
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler,
		ginSwagger.DefaultModelsExpandDepth(-1), // 默认折叠 Models
		ginSwagger.DocExpansion("list"),         // 展开模式: "list"(展开标签), "full"(全部展开), "none"(全部折叠)
		ginSwagger.DeepLinking(true),            // 启用深度链接
		ginSwagger.PersistAuthorization(true),   // 持久化认证信息
	))
}
