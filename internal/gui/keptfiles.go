package gui

// Setting something up again (new sales, their model points, the starter
// portfolio) when files an earlier set-up left still have the names it
// writes. The files are never written over: the set-up answers which they
// are, a free name to save under instead and whether they can be used as
// they are, writing nothing, and the page asks (web/keptfiles.js) and sends
// the request again with the choice.

import (
	"errors"
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// keptFiles is the refusal, and what the page asks with ("kept" in the
// answer: failed). It matches fs.ErrExist, as yamlx.DestinationInUse does.
type keptFiles struct {
	// Files are the kept files, relative to the model's folder.
	Files []string `json:"files"`
	// Name is a free name to save under instead.
	Name string `json:"name"`
	// Usable: the kept files can be used as they are.
	Usable bool `json:"usable"`
}

func (e *keptFiles) Error() string { return yamlx.DestinationInUse(e.Files[0]).Error() }
func (e *keptFiles) Unwrap() error { return fs.ErrExist }

// keptOf are the paths that are in use already, relative to dir. A folder
// that cannot be read is an error.
func keptOf(files Files, dir string, paths ...string) ([]string, error) {
	var out []string
	for _, p := range paths {
		err := checkDestination(files, p)
		switch {
		case errors.Is(err, fs.ErrExist):
			out = append(out, relTo(dir, p))
		case err != nil:
			return nil, err
		}
	}
	return out, nil
}

var keptNumber = regexp.MustCompile(`_[2-9]$`)

// freeName is name numbered from 2 up to the first one free: fda_nb_2, then
// fda_nb_3. A longer number is the name's own: term_10 gives term_10_2.
func freeName(name string, free func(string) bool) string {
	base := keptNumber.ReplaceAllString(name, "")
	for i := 2; ; i++ {
		if n := base + "_" + strconv.Itoa(i); free(n) {
			return n
		}
	}
}

// salesPlanName and salesCellsName are a sales line's files, beside the
// model (web/pages/newsales.js planName, cellsName).
func salesPlanName(line string) string  { return "sales_" + line + ".yaml" }
func salesCellsName(line string) string { return "sales_" + line + "_cells.csv" }

// keptSales is the refusal of a new sales line whose files kept are in the
// way: usable when the plan is there, no other line reads any of them, and
// the run could read the plan (checkKeptPlan).
func (s *Server) keptSales(req salesSaveReq, kept []string, assumptions string) *keptFiles {
	files, model := s.files(), s.modelPath()
	dir := filepath.Dir(model)
	lines, _ := projectionLines(model)
	name := freeName(req.Line, func(n string) bool {
		if slices.ContainsFunc(lines, func(l lineForm) bool { return l.Name == n }) {
			return false
		}
		got, err := keptOf(files, dir, filepath.Join(filepath.Dir(req.Path), salesPlanName(n)), filepath.Join(filepath.Dir(req.Path), salesCellsName(n)),
			filepath.Join(filepath.Dir(assumptions), "liability_assumptions_"+n+".yaml"))
		return err != nil || len(got) == 0
	})
	return &keptFiles{Files: kept, Name: name, Usable: s.checkKeptPlan(req, assumptions) == nil}
}

// checkKeptPlan checks a kept sales plan before a new line is linked to it:
// read by no other line, its cells there, and read as the run reads it.
func (s *Server) checkKeptPlan(req salesSaveReq, assumptions string) error {
	files, model := s.files(), s.modelPath()
	lines, err := projectionLines(model)
	if err != nil {
		return err
	}
	raw, err := files.Read(req.Path)
	if err != nil {
		return err
	}
	parts, err := runner.ReadPlanParts(req.Path)
	if err != nil {
		return err
	}
	if users := s.salesMixUsers(model, lines, req.Path, ""); len(users) > 0 {
		return errors.New(filepath.Base(req.Path) + " is used by " + users[0])
	}
	for _, l := range lines {
		if l.Assumptions != "" && yamlx.SamePath(files.Stat, resolve(filepath.Dir(model), l.Assumptions), assumptions) {
			return errors.New(filepath.Base(assumptions) + " is used by " + l.Name)
		}
	}
	var cells []byte
	if parts.Mix == nil && parts.Cells != "" {
		if cells, err = files.Read(yamlx.Rel(req.Path, parts.Cells)); err != nil {
			return err
		}
	}
	check := salesCheckReq{Line: req.Line, Parent: req.Create.Parent, Product: req.Create.Product, Cells: string(cells)}
	for _, l := range lines {
		if l.Name == req.Create.Parent {
			check.Product = l.Product
		}
	}
	_, _, err = s.loadSalesText(check, req.Path, raw)
	return err
}

// checkKeptCells reads an existing line's plan as it is being saved with a
// kept file's cells, as the run reads it.
func (s *Server) checkKeptCells(req salesSaveReq, cells string) error {
	lines, err := projectionLines(s.modelPath())
	if err != nil {
		return err
	}
	raw, _, err := s.emitDoc(docReq{Kind: docPlan, Path: req.Path, Values: req.Values})
	if err != nil {
		return err
	}
	check := salesCheckReq{Line: req.Line, Cells: cells}
	for _, l := range lines {
		if l.Name == req.Line {
			check.Parent, check.Product, check.Layout = l.NewSalesOf, l.Product, l.InforceLayout
		}
	}
	for _, l := range lines {
		if check.Parent != "" && l.Name == check.Parent {
			check.Product = l.Product
		}
	}
	_, _, err = s.loadSalesText(check, req.Path, raw)
	return err
}

// cellsRead reports whether a sales line reads the cells file.
func (s *Server) cellsRead(cells string) bool {
	model := s.modelPath()
	lines, err := projectionLines(model)
	if err != nil {
		return true
	}
	plans := map[string]salesPlanRead{}
	sens := map[string][]runner.Sensitivity{}
	for _, set := range s.lineFileSets(model, lines) {
		for _, sale := range set.salesPlanFiles(sens) {
			if yamlx.SamePath(s.files().Stat, readSalesPlan(plans, sale.path).cells, cells) {
				return true
			}
		}
	}
	return false
}
