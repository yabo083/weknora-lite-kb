package container

import (
	"context"

	"github.com/gin-gonic/gin"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// fakeAuditSvc records Log calls.
type fakeAuditSvc struct {
	logged []*types.AuditLog
	err    error
}

func (f *fakeAuditSvc) Log(_ context.Context, e *types.AuditLog) error {
	f.logged = append(f.logged, e)
	return f.err
}
func (f *fakeAuditSvc) LogDenied(context.Context, *gin.Context, uint64, string, string, types.TenantRole) error {
	return nil
}
func (f *fakeAuditSvc) List(context.Context, uint64, *interfaces.AuditLogQuery) ([]*types.AuditLog, error) {
	return nil, nil
}
func (f *fakeAuditSvc) Purge(context.Context, int) (int64, error) { return 0, nil }
