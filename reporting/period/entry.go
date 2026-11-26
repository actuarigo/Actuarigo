package period

import (
	"fmt"
	"path/filepath"
)

// GetEntry opens the exact folder selected by Scan, preserving its metadata
// when a sign-off or re-opening left both the open and signed folders behind.
// Get remains the date-based lookup; it deliberately prefers the open folder.
func (f *Folder) GetEntry(entry Entry) (*Period, error) {
	if _, err := parseDate("period", entry.Date); err != nil {
		return nil, err
	}
	dir := filepath.Clean(entry.Dir)
	if dir != filepath.Clean(f.openDir(entry.Date)) && dir != filepath.Clean(f.signedDir(entry.Date)) {
		return nil, fmt.Errorf("period entry %s is not a folder of %s", entry.Date, f.Dir)
	}
	meta, err := readMeta(dir)
	if err != nil {
		return nil, err
	}
	return &Period{Dir: dir, Date: entry.Date, Meta: meta, f: f}, nil
}
