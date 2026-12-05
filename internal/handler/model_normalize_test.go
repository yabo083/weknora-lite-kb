package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubNormalizeCreateModelService struct {
	interfaces.ModelService
	created *types.Model
}

func (s *stubNormalizeCreateModelService) CreateModel(_ context.Context, model *types.Model) error {
	copied := *model
	s.created = &copied
	return nil
}

func newModelNormalizeRouter(register func(router *gin.Engine)) *gin.Engine {
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	router.Use(func(c *gin.Context) {
		c.Set(types.TenantIDContextKey.String(), uint64(1))
	})
	register(router)
	return router
}

func TestCreateModelNormalizesLowercaseEmbedding(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &stubNormalizeCreateModelService{}
	router := newModelNormalizeRouter(func(router *gin.Engine) {
		router.POST("/api/v1/models", NewModelHandler(stub).CreateModel)
	})
	body := []byte(`{
		"name":"text-embedding-3-small","type":"embedding","source":"remote",
		"parameters":{"provider":"openai","base_url":"https://api.openai.com/v1"}
	}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/models", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	require.NotNil(t, stub.created)
	assert.Equal(t, types.ModelTypeEmbedding, stub.created.Type)

	var response struct {
		Data types.Model `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	assert.Equal(t, types.ModelTypeEmbedding, response.Data.Type)
}

func TestUpdateModelNormalizesLowercaseEmbedding(t *testing.T) {
	gin.SetMode(gin.TestMode)
	stub := &stubUpdateModelService{stored: &types.Model{
		ID: "m1", Name: "text-embedding-3-small", Source: types.ModelSourceRemote,
		Type:       types.ModelTypeKnowledgeQA,
		Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://api.openai.com/v1"},
	}}
	router := newModelNormalizeRouter(func(router *gin.Engine) {
		router.PUT("/api/v1/models/:id", NewModelHandler(stub).UpdateModel)
	})
	body := []byte(`{
		"name":"text-embedding-3-small","type":"embedding","source":"remote",
		"parameters":{"provider":"openai","base_url":"https://api.openai.com/v1"}
	}`)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/models/m1", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotNil(t, stub.updated)
	assert.Equal(t, types.ModelTypeEmbedding, stub.updated.Type)
}
