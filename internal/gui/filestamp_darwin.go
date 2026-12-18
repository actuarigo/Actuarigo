package gui

import (
	"io/fs"
	"syscall"
	"time"
)

// changeTime is the file's status change time; zero when fi does not say.
func changeTime(fi fs.FileInfo) time.Time {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return time.Unix(st.Ctimespec.Unix())
	}
	return time.Time{}
}
