//go:build kb_only

package container

import (
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// auditSink is the driver-facing audit sink type. KB-only builds compile every
// remote vector driver out (engine_factory_kbonly.go), so no driver can emit
// audit events and the sink is an opaque placeholder.
type auditSink = any

// newAuditSinkAdapter returns a no-op sink for this build.
func newAuditSinkAdapter(_ interfaces.AuditLogService) auditSink {
	return nil
}
