package period

// Re-opening a signed period: restatement (VB01_7a; handoff 01 §4).

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// afterReopenRename, set by a test, is called between Reopen's rename of
// <date>/ to <date>.tmp/ and its removal of SIGNED (afterReopenHistory
// after the history is written); an error stops Reopen there, as a crash
// would.
var afterReopenRename, afterReopenHistory func() error

// reopenInterrupted refuses work on a period whose re-opening was
// interrupted: an open folder still holding SIGNED.
func (p *Period) reopenInterrupted() error {
	if !p.Open() {
		return nil
	}
	h, err := readSigned(p.Dir)
	if err != nil {
		return err
	}
	if h != "" {
		return fmt.Errorf("period %s: re-open interrupted; re-open it again to complete it", p.Date)
	}
	return nil
}

// Reopen re-opens a signed period to restate it: it renames <date>/ to
// <date>.tmp/, records the reason, the time and the SIGNED hash it replaces
// in period.yaml's history (on the renamed, no longer signed folder), then
// removes SIGNED. Nothing in a signed folder is edited in place. A
// re-opening interrupted between the rename and the removal of SIGNED (the
// index's "re-open interrupted") is completed by calling Reopen again; its
// history is written once.
//
// Every successor then needs a re-run (the index computes it: its
// prior_signed no longer matches): its run takes the prior's new close and
// recomputes only the nodes keyed on it.
func (f *Folder) Reopen(date, reason string) (*Period, error) {
	if _, err := parseDate("period", date); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, errors.New("re-opening a signed period needs the reason")
	}
	open, signed := f.openDir(date), f.signedDir(date)
	_, errOpen := os.Stat(open)
	_, errSigned := os.Stat(signed)
	switch {
	case errOpen == nil && errSigned == nil:
		return nil, fmt.Errorf("period %s has both %s and %s: resolve by hand", date, open, signed)
	case errOpen == nil:
		h, err := readSigned(open)
		if err != nil {
			return nil, err
		}
		if h == "" {
			return nil, fmt.Errorf("period %s is open already", date)
		}
		// An interrupted re-open: complete it.
	case errSigned == nil:
		h, err := readSigned(signed)
		if err != nil {
			return nil, err
		}
		if h == "" {
			return nil, fmt.Errorf("period %s: sign-off interrupted; sign it again before re-opening it", date)
		}
		if err := os.Rename(signed, open); err != nil {
			return nil, err
		}
		if afterReopenRename != nil {
			if err := afterReopenRename(); err != nil {
				return nil, err
			}
		}
	default:
		return nil, fmt.Errorf("there is no period %s in %s", date, f.Dir)
	}
	h, err := readSigned(open)
	if err != nil {
		return nil, err
	}
	meta, err := readMeta(open)
	if err != nil {
		return nil, err
	}
	p := &Period{Dir: open, Date: date, Meta: meta, f: f}
	if n := len(meta.History); n == 0 || meta.History[n-1].Signed != h {
		r := Reopening{Reason: reason, At: f.o.time().Format("2006-01-02T15:04:05Z"), Signed: h, SignedBy: meta.Signed}
		// The close as signed, into the store (VB01_11e): a successor runs
		// on it while this period is open; the period's re-run rewrites
		// its groups.csv and its sign-off its balances.csv.
		if r.Balances, err = f.putIfAny(filepath.Join(open, BalancesFile)); err != nil {
			return nil, err
		}
		if r.Groups, err = f.putIfAny(filepath.Join(open, GroupsFile)); err != nil {
			return nil, err
		}
		if err := keepSignedResults(open); err != nil {
			return nil, err
		}
		// The workbook as signed (VX) beside the signed results; the
		// close's next run writes its own.
		if f.setup.Name != "" {
			name := WorkbookName(f.setup.Name, date)
			if err := keepSignedWorkbook(open, filepath.Join(open, SignedResultsFolder), []string{name, name + WorkbookSumSuffix}); err != nil {
				return nil, err
			}
		}
		meta.History = append(meta.History, r)
	}
	meta.Signed = nil
	if err := p.writeMeta(); err != nil {
		return nil, err
	}
	if afterReopenHistory != nil {
		if err := afterReopenHistory(); err != nil {
			return nil, err
		}
	}
	if err := os.Remove(filepath.Join(open, SignedFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return p, nil
}

// keepSignedResults copies the scalars files of a period's results as
// signed into its SignedResultsFolder (replacing any there), so a
// successor reads them while the period is open and its re-run rewrites
// its results (priorResults); none when it has no results.
func keepSignedResults(dir string) error {
	kept := filepath.Join(dir, SignedResultsFolder)
	if err := os.RemoveAll(kept); err != nil {
		return err
	}
	entries, err := os.ReadDir(filepath.Join(dir, ResultsFolder))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := os.MkdirAll(kept, 0o755); err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), scalarsFile) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, ResultsFolder, e.Name()))
		if err != nil {
			return err
		}
		if err := yamlx.WriteFileAtomic(filepath.Join(kept, e.Name()), raw, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// putIfAny stores a file, "" when it does not exist.
func (f *Folder) putIfAny(path string) (store.Hash, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	h, _, err := f.put(path)
	return h, err
}
