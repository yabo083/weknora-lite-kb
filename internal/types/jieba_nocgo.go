//go:build !cgo || kb_only

package types

import "strings"

type jiebaStub struct{}

func (*jiebaStub) Cut(s string, _ bool) []string {
	return strings.Fields(s)
}

func (*jiebaStub) CutForSearch(s string, _ bool) []string {
	return strings.Fields(s)
}

// Jieba provides a pure-Go fallback tokenizer when the real segmentation
// engine is unavailable: CGO_ENABLED=0 (e.g. cross-platform compile checks),
// or a KB-only build. KB-only releases never reach chat/agent/memory/metrics,
// which are the only consumers of real segmentation, while the gojieba
// dictionary costs ~130MB RSS at startup — so they use this stub and the
// sqlite FTS5 CJK-bigram path instead. Production full builds run with cgo.
var Jieba = &jiebaStub{}
