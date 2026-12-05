package service

import (
	"context"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type normalizeModelRepository struct {
	interfaces.ModelRepository
	created *types.Model
	updated *types.Model
	stored  *types.Model
	listed  []*types.Model
}

func (r *normalizeModelRepository) Create(_ context.Context, model *types.Model) error {
	copied := *model
	r.created = &copied
	return nil
}

func (r *normalizeModelRepository) GetByID(
	_ context.Context, _ uint64, _ string,
) (*types.Model, error) {
	if r.stored == nil {
		return nil, nil
	}
	copied := *r.stored
	return &copied, nil
}

func (r *normalizeModelRepository) Update(_ context.Context, model *types.Model) error {
	copied := *model
	r.updated = &copied
	return nil
}

func (r *normalizeModelRepository) List(
	_ context.Context, _ uint64, _ types.ModelType, _ types.ModelSource,
) ([]*types.Model, error) {
	return r.listed, nil
}

func normalizeTestContext() context.Context {
	return context.WithValue(context.Background(), types.TenantIDContextKey, uint64(1))
}

func TestCreateModelNormalizesLowercaseEmbedding(t *testing.T) {
	repo := &normalizeModelRepository{}
	svc := &modelService{repo: repo}
	model := &types.Model{
		Name:   "bge-m3",
		Source: types.ModelSourceRemote,
		Type:   types.ModelType("embedding"),
	}
	require.NoError(t, svc.CreateModel(normalizeTestContext(), model))
	require.NotNil(t, repo.created)
	assert.Equal(t, types.ModelTypeEmbedding, repo.created.Type)
	assert.Equal(t, types.ModelTypeEmbedding, model.Type)
}

func TestUpdateModelNormalizesLowercaseEmbedding(t *testing.T) {
	repo := &normalizeModelRepository{stored: &types.Model{
		ID: "m1", Name: "bge-m3", Source: types.ModelSourceRemote,
		Type: types.ModelTypeKnowledgeQA,
	}}
	svc := &modelService{repo: repo}
	model := &types.Model{
		ID: "m1", Name: "bge-m3", Source: types.ModelSourceRemote,
		Type: types.ModelType("embedding"),
	}
	require.NoError(t, svc.UpdateModel(normalizeTestContext(), model))
	require.NotNil(t, repo.updated)
	assert.Equal(t, types.ModelTypeEmbedding, repo.updated.Type)
}

func TestListModelsNormalizesLegacyTypes(t *testing.T) {
	repo := &normalizeModelRepository{listed: []*types.Model{
		{ID: "a", Type: "embedding"},
		{ID: "b", Type: "chat"},
		{ID: "c", Type: "knowledge_qa"},
		{ID: "d", Type: "vlm"},
		{ID: "e", Type: "rerank"},
	}}
	svc := &modelService{repo: repo}
	models, err := svc.ListModels(normalizeTestContext())
	require.NoError(t, err)
	require.Len(t, models, 5)
	assert.Equal(t, types.ModelTypeEmbedding, models[0].Type)
	assert.Equal(t, types.ModelTypeKnowledgeQA, models[1].Type)
	assert.Equal(t, types.ModelTypeKnowledgeQA, models[2].Type)
	assert.Equal(t, types.ModelTypeVLLM, models[3].Type)
	assert.Equal(t, types.ModelTypeRerank, models[4].Type)
}
