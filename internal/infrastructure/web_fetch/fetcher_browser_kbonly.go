//go:build kb_only

package web_fetch

import "context"

// browserRenderer returns nil in KB-only builds: the headless-Chromium
// renderer (chromedp/DevTools protocol) is compiled out, so the fetcher stays
// on the plain HTTP + readability path.
func browserRenderer() func(context.Context, pinnedTarget) (string, error) {
	return nil
}
