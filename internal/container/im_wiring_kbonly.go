//go:build kb_only

package container

import (
	imPkg "github.com/Tencent/WeKnora/internal/im"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

// registerIMService is a no-op in KB-only builds: the IM channel adapters
// (Feishu/Lark SDK, Slack, Telegram, ...) are compiled out, so there is
// nothing to register or start.
func registerIMService(_ *imPkg.Service, _ interfaces.ResourceCleaner) {}
