//go:build e2e

package e2e

import (
	"github.com/chromedp/chromedp"
	"os"
	"path/filepath"
	"strings"
)

// sweepShot writes the whole page, 1040 wide, to E2E_SHOTS/sweep/<line>_<page>.png
// when E2E_SHOTS names a folder.
func (e *env) sweepShot(line, page string) {
	dir := os.Getenv("E2E_SHOTS")
	if dir == "" {
		return
	}
	var buf []byte
	if err := chromedp.Run(e.ctx, chromedp.EmulateViewport(1040, 900), chromedp.FullScreenshot(&buf, 100)); err == nil {
		os.MkdirAll(filepath.Join(dir, "sweep"), 0o755)
		os.WriteFile(filepath.Join(dir, "sweep", line+"_"+strings.ReplaceAll(page, "/", "_")+".png"), buf, 0o644)
	}
}
