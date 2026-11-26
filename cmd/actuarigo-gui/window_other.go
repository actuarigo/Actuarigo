//go:build !desktop

package main

// newWindow is nil in a build without the window (no -tags desktop): the
// page opens in the browser as it always has (main: ListenAndOpen).
func newWindow(version string) window { return nil }
