package period

// A close's results workbook (VX): the valuation's exhibits as an Excel
// workbook, <valuation>_<date>.xlsx in the close's own folder, with
// <valuation>_<date>.xlsx.sha256 beside it. Written at the end of every
// run and again at sign-off, before the close is hashed, so SIGNED covers
// it; nothing writes it after. It is in the close's folder, not in
// results/, because Verify compares results/ to the byte and the signed
// workbook's cover (who signed, when) is not a re-run's. The reporting
// tree cannot build the exhibits (they are the valuation pages', in
// internal/gui): the front end that opens the closes hands the builder in
// (Options.Exhibits), as it hands in the ladder.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ExhibitClose is the close a workbook is built for: the model's
// projection file, the valuation's name, the close's date and folder, and
// who signed it off and when (blank before sign-off).
type ExhibitClose struct {
	Model, Valuation, Date, Dir string
	SignedBy, SignedAt          string
}

// ExhibitWriter builds a close's results workbook. Workbook returns its
// bytes; nil (and no error) when the close has nothing to show.
type ExhibitWriter interface {
	Workbook(c ExhibitClose) ([]byte, error)
}

// WorkbookSumSuffix ends the name of the file holding a workbook's SHA-256.
const WorkbookSumSuffix = ".sha256"

// WorkbookName is the results workbook's file name for a close.
func WorkbookName(valuation, date string) string {
	return valuation + "_" + date + ".xlsx"
}

// WorkbookPath is the close's results workbook ("" for a valuation with
// no name).
func (p *Period) WorkbookPath() string {
	if p.f.setup.Name == "" {
		return ""
	}
	return filepath.Join(p.Dir, WorkbookName(p.f.setup.Name, p.Date))
}

// workbookNotWritten is the run log's line on a workbook not written.
const workbookNotWritten = "The results workbook %s was not written: %v"

// removeWorkbook removes the close's workbook and its sum: a run starting
// never leaves an older run's figures beside its own.
func (p *Period) removeWorkbook() error {
	path := p.WorkbookPath()
	if path == "" {
		return nil
	}
	for _, f := range []string{path, path + WorkbookSumSuffix} {
		if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// writeWorkbook builds and writes the close's workbook and its sum; no
// builder, or nothing to show, writes none.
func (p *Period) writeWorkbook(signedBy, signedAt string) error {
	path := p.WorkbookPath()
	if p.f.o.Exhibits == nil || path == "" {
		return nil
	}
	raw, err := p.buildWorkbook(ExhibitClose{Model: p.f.model, Valuation: p.f.setup.Name, Date: p.Date, Dir: p.Dir, SignedBy: signedBy, SignedAt: signedAt})
	if err != nil {
		return err
	}
	if raw == nil {
		return p.removeWorkbook()
	}
	if err := yamlx.WriteFileAtomic(path, raw, 0o644); err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	line := hex.EncodeToString(sum[:]) + "  " + filepath.Base(path) + "\n"
	return yamlx.WriteFileAtomic(path+WorkbookSumSuffix, []byte(line), 0o644)
}

// buildWorkbook is the builder's workbook, a panic in it its error: it runs
// on the run's (or the sign-off's) own goroutine, after the graph, whose
// nodes recover their own.
func (p *Period) buildWorkbook(c ExhibitClose) (raw []byte, err error) {
	defer func() {
		if r := recover(); r != nil {
			raw, err = nil, internalError(r)
		}
	}()
	return p.f.o.Exhibits.Workbook(c)
}

// internalError is a recovered panic as an error, its stack after its first
// line.
func internalError(r any) error {
	return fmt.Errorf("internal error: %v\n%s", r, debug.Stack())
}

// runWorkbook writes the workbook at the end of a run: a workbook that
// cannot be written does not fail the run; its reason is a line of the run
// log, returned. An internal error's stack stays in the log.
func (p *Period) runWorkbook() string {
	err := p.writeWorkbook("", "")
	if err == nil {
		return ""
	}
	line := fmt.Sprintf(workbookNotWritten, WorkbookName(p.f.setup.Name, p.Date), err)
	_ = p.removeWorkbook()
	log := filepath.Join(p.Dir, RunLogFile)
	if raw, rerr := os.ReadFile(log); rerr == nil {
		_ = yamlx.WriteFileAtomic(log, append(raw, []byte(line+"\n")...), 0o644)
	}
	if first, _, more := strings.Cut(line, "\n"); more {
		return first + " (the details are in " + RunLogFile + ")"
	}
	return line
}

// keepSignedWorkbook copies a re-opened close's signed workbook and its sum
// into kept (results_signed/) beside the signed results.
func keepSignedWorkbook(dir, kept string, names []string) error {
	for _, n := range names {
		raw, err := os.ReadFile(filepath.Join(dir, n))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := os.MkdirAll(kept, 0o755); err != nil {
			return err
		}
		if err := yamlx.WriteFileAtomic(filepath.Join(kept, n), raw, 0o644); err != nil {
			return err
		}
	}
	return nil
}
