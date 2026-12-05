//go:build !kb_only

// The headless-Chromium renderer (chromedp + the Chrome DevTools Protocol
// tree) is compiled into the full build only. KB-only builds fetch over plain
// HTTP and keep the readability extraction.

package web_fetch

import (
	"context"
	"fmt"

	"github.com/chromedp/chromedp"
)

// browserRenderer returns the headless-Chromium renderer wired into NewFetcher.
func browserRenderer() func(context.Context, pinnedTarget) (string, error) {
	return renderWithChromium
}

func renderWithChromium(ctx context.Context, target pinnedTarget) (string, error) {
	hostRule := fmt.Sprintf("MAP %s %s, MAP * ~NOTFOUND", target.Host, target.IP.String())
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.Flag("host-resolver-rules", hostRule),
		chromedp.Flag("headless", true),
		chromedp.Flag("disable-setuid-sandbox", true),
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("disable-gpu", true),
		chromedp.Flag("disable-blink-features", "AutomationControlled"),
	)
	allocatorCtx, cancelAllocator := chromedp.NewExecAllocator(ctx, opts...)
	defer cancelAllocator()
	browserCtx, cancelBrowser := chromedp.NewContext(allocatorCtx)
	defer cancelBrowser()
	// Child of the fetch context: a full PageFetchTimeout here cannot outlive
	// the parent budget, so HTTP and chromedp share one deadline instead of stacking.
	browserCtx, cancelTimeout := context.WithTimeout(browserCtx, PageFetchTimeout())
	defer cancelTimeout()
	var html string
	if err := chromedp.Run(browserCtx,
		chromedp.Navigate(target.URL.String()),
		chromedp.WaitReady("body", chromedp.ByQuery),
		chromedp.OuterHTML("html", &html),
	); err != nil {
		return "", fmt.Errorf("chromium render failed: %w", err)
	}
	if len(html) > maxAgentBodySize {
		return "", newFetchError(ErrorBodyTooLarge, false, "rendered page exceeds download limit")
	}
	return html, nil
}
