//go:build !linux && !darwin

package gui

import (
	"io/fs"
	"time"
)

// changeTime is zero: the system gives no status change time here (on
// Windows, fileStamp compares the size and the modification time only).
func changeTime(fs.FileInfo) time.Time { return time.Time{} }
