//go:build kb_only

package router

import "github.com/gin-gonic/gin"

// registerSwaggerRoutes is a no-op: the Swagger UI assets are compiled out of
// KB-only builds, so /swagger/* is simply not mounted.
func registerSwaggerRoutes(*gin.Engine) {}
