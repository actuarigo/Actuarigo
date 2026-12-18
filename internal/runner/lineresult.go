package runner

import (
	"bytes"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/projection"
)

// lineResult is a line's projected result as one value: everything its
// output files (writeLine) and the company build (buildCompany) read from
// a projection of the line (projectLine), so it can be held, written to the
// store, read back and written again without projecting. Per-policy
// monthly detail (-detail, <id>_cashflows.csv) is not in it: a run that
// asks for detail on a line projects the line.
//
// The line's inputs (its basis, layout, ledger, engine, reserve and
// treaty files) are not in it either: the result is written with the
// preparedLine it was projected on, or one on the same inputs.
type lineResult struct {
	// res is the projection's groups, the reserves anchored when the line
	// anchors them (anchorReserves).
	res projection.RunResult
	// info is the line's report: the anchoring state (anchored, factors,
	// the unanchored opening reserves), the rows rejected and the face by
	// group, which the opening reconciliation and the company's summary
	// columns read.
	info *lineInfo
	// report is the projection's load report (with load_report or a
	// ledger), nil otherwise; grouped is whether the records were grouped
	// into model points (not seriatim), as load_report.csv says.
	report  *loadReport
	grouped bool
	// loadReportCSV is load_report.csv's bytes on a result read back
	// (decodeLineResult), which has no report; nil otherwise. They hold no
	// groups row: it goes in at byte groupsAt when the file is written
	// (groupsWarning, from the writing run's workers); nor the sensitivity's
	// not-applied rows: they go in at byte notAppliedAt (notAppliedRows,
	// from the writing run's overlays).
	loadReportCSV []byte
	groupsAt      int
	notAppliedAt  int
	// streamed are the files the projection streamed into the line's
	// folder (policy_summary.csv, rejected_records.csv,
	// model_point_groups.csv; never monthly detail), as written: kept only
	// when the run asks (Options.keepStreamed), nil otherwise.
	streamed []streamedFile
	// inforceSHA is the in-force file's SHA-256 (hex) as the projection
	// read it, as run_inputs.csv records it; "" for a new business line.
	inforceSHA string
	// replay is set on a result read back rather than projected: writeLine
	// then writes its streamed files too.
	replay bool
	// readWarnings are the run log's warnings on the records as the
	// projection read them, and midTermWarning its warning on index
	// strategies mid-term (said once per line), "" for none: a line
	// written from the stored result (writeStored) says them too, and
	// faceChangeNote, its note on records whose change in the face is
	// valued from issue (facechange.go; once per line).
	readWarnings   []string
	midTermWarning string
	faceChangeNote string
	// absent are the columns the line's format names that its in-force
	// file lacks, as read (absentcolumns.go): a run noting them for its
	// manifest, or a close for its log, from a stored result too.
	absent []projection.AbsentColumn
	// key is the hash the result is filed under in the run's disk store
	// (lcfStore), "" when it is not there: a run keeping results for its
	// sensitivities (keepLines) keeps the key and reads the result back.
	// Not encoded.
	key store.Hash
}

// streamedFile is one file a line's projection streamed: its name in the
// line's folder and its bytes.
type streamedFile struct {
	Name string
	Data []byte
}

// lineWritten, when set (by a test), sees each projected line's result once
// writeLine has written it into dir.
var lineWritten func(pl *preparedLine, o Options, sh shared, dir string, lr *lineResult) error

// streamedFiles are the files a projection of the line under o may stream
// into its folder, monthly detail aside: policy_summary.csv, and on an
// in-force line rejected_records.csv and (records grouped)
// model_point_groups.csv. The last two are there only when some row was
// rejected, or some records were merged.
func (pl *preparedLine) streamedFiles(o Options) []string {
	var names []string
	if pl.plan == nil {
		names = append(names, "rejected_records.csv")
		if !o.Seriatim {
			names = append(names, "model_point_groups.csv")
		}
	}
	if o.PolicySummary {
		names = append(names, "policy_summary.csv")
	}
	return names
}

// keepStreamed reads the files of names the projection wrote into dir, in
// that order, into lr.streamed.
func (lr *lineResult) keepStreamed(dir string, names []string) error {
	lr.streamed = []streamedFile{}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		lr.streamed = append(lr.streamed, streamedFile{Name: name, Data: data})
	}
	return nil
}

// writeStreamed writes lr's streamed files into dir as a projection of the
// line would: it first drops the files from an earlier run a projection
// would replace or drop (rejected_records.csv and model_point_groups.csv
// on an in-force line), then writes each kept file.
func (pl *preparedLine) writeStreamed(o Options, dir string, lr *lineResult) error {
	if lr.streamed == nil {
		return errors.New("the line's result holds no streamed files: project the line")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range pl.streamedFiles(o) {
		if name == "policy_summary.csv" {
			continue // rewritten below whenever the run writes it
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for _, f := range lr.streamed {
		out, err := createOutput(filepath.Join(dir, f.Name))
		if err != nil {
			return err
		}
		if _, err := out.Write(f.Data); err != nil {
			out.Abort()
			return err
		}
		if err := out.Close(); err != nil {
			return err
		}
	}
	return nil
}

// writeLoadReport writes the line's load_report.csv at path: from the
// projection's load report, or as read back, with groups (groupsWarning,
// this run's) as its groups row, or none for "", and notApplied
// (notAppliedRows, this run's) as its not-applied rows.
func (lr *lineResult) writeLoadReport(path, groups string, notApplied []string) error {
	if lr.report != nil {
		return lr.report.write(path, lr.grouped, groups, notApplied)
	}
	if lr.loadReportCSV == nil {
		return errors.New("the line's result holds no load report")
	}
	at := min(max(lr.groupsAt, 0), len(lr.loadReportCSV))
	naAt := min(max(lr.notAppliedAt, at), len(lr.loadReportCSV))
	var row, na bytes.Buffer
	if groups != "" {
		w := csv.NewWriter(&row)
		w.Write([]string{"warning", "groups", groups})
		w.Flush()
	}
	if len(notApplied) > 0 {
		w := csv.NewWriter(&na)
		for _, t := range notApplied {
			w.Write([]string{"warning", "sensitivity", t})
		}
		w.Flush()
	}
	out, err := createOutput(path)
	if err != nil {
		return err
	}
	for _, b := range [][]byte{lr.loadReportCSV[:at], row.Bytes(), lr.loadReportCSV[at:naAt], na.Bytes(), lr.loadReportCSV[naAt:]} {
		if _, err := out.Write(b); err != nil {
			out.Abort()
			return err
		}
	}
	return out.Close()
}

// serves reports whether lr holds every part a run under o writes from
// it. A result missing a part this run writes is a miss: the line is
// projected, not replayed. The key (lcfKey) does not separate these parts,
// so a stored result can lack one: a result projected without a load
// report (load_report off, no ledger) read by a run that writes
// load_report.csv, and a result read back that was encoded without its
// streamed files (Options.keepStreamed off).
func (lr *lineResult) serves(o Options) bool {
	if o.LoadReport && lr.report == nil && lr.loadReportCSV == nil {
		return false
	}
	if lr.replay && lr.streamed == nil {
		return false
	}
	return true
}

// adopt binds a result read back (decodeLineResult) to the line it is
// written with: the line's ledger, which the opening reconciliation and the
// anchoring columns read, is an input, not part of the result.
func (pl *preparedLine) adopt(lr *lineResult) {
	if lr.info != nil {
		lr.info.ledger = pl.ledger
	}
}
