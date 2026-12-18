//go:build audit

package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// When the native window fails before opening, the only page that can ping
// is the browser's. Therefore the command must report "browser" and never
// "window": package_beta.sh accepts the Mac package if it sees a line "window".
func TestAuditFailedNativeWindowCannotPassSmokeAsWindow(t *testing.T) {
	tl := newTestLauncher(true)
	tl.win.run_ = func(*launcher) error {
		return errors.New("native webview initialization failed before drawing a window")
	}
	tl.launcher.openBrowser = func(string) error {
		close(tl.srv.pinged) // Only the browser page loaded.
		// Hold the browser opener just long enough for a wrongly retained
		// native smoke watcher to observe the ping, as can happen with a
		// real launcher that has signaled a browser process before returning.
		select {
		case <-tl.win.quits:
		case <-time.After(250 * time.Millisecond):
		}
		return nil
	}
	if got := tl.start(); got != 0 {
		t.Fatalf("the successful browser fallback returned %d", got)
	}
	output := tl.out.String()
	if !strings.Contains("\n"+output, "\nbrowser\n") || strings.Contains("\n"+output, "\nwindow\n") {
		t.Fatalf("smoke must report only browser, not a native window that never opened; output:\n%s", output)
	}
}
