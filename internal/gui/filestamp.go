package gui

import (
	"io/fs"
	"time"
)

// fileStamp is what the summary cache compares to tell a file unchanged
// without reading it: its size, its modification time and, where the
// system keeps one, its status change time (changeTime). The status change
// time moves on every write and no program can set it back, so an edit
// that keeps the size and puts the modification time back (a copy that
// keeps times, a test's rewrite) still changes the stamp. Windows gives
// no status change time here: there such an edit, of the same size, is
// not seen until the file is written again.
type fileStamp struct {
	size, mtime, ctime int64 // bytes; nanoseconds since 1970 (ctime 0: none)
}

func stampOf(fi fs.FileInfo) fileStamp {
	s := fileStamp{size: fi.Size(), mtime: fi.ModTime().UnixNano()}
	if c := changeTime(fi); !c.IsZero() {
		s.ctime = c.UnixNano()
	}
	return s
}

// stampSettled is how long before a check a file's times must be for the
// check to trust them: a write within the same tick of the clock as the
// read could leave both times as they were (file systems keep times as
// coarsely as two seconds).
var stampSettled = 2 * time.Second

// settled is whether the stamp's times are at least stampSettled before
// now, so a later write cannot leave them unchanged.
func (s fileStamp) settled(now time.Time) bool {
	before := now.Add(-stampSettled).UnixNano()
	return s.mtime < before && s.ctime < before
}
