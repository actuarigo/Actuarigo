package gui

// The curves the valuation's pages write (VP2d) said by what they are in a
// run's stop and in the status (VP3a QA 3): the close's curves file the
// pages wrote, "the curves saved on Scenarios and rates for the <date>
// close" ("Curves" in the status); a curve's table there by its curve's
// label. They live beside the valuation's file, <valuation>/curves/
// (closeCurvesFile, closeTablesDir).

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

// The keys of programFiles' map that are no file: the folder the pages
// write curves in, and the valuation's regime (for the curves' labels).
const (
	curvesDirKey = "\x00curves"
	regimeKey    = "\x00regime"
)

// The words.
const (
	curvesSavedWords = "The curves saved on Scenarios and rates for the %s close"
	curveTableWords  = "The %s table saved on Scenarios and rates"
	curvesItem       = "Curves"
)

// numberedStem is a file name's stem with its _2, _3, … taken off.
var numberedStem = regexp.MustCompile(`_\d+$`)

// programCurvesDir is the folder the valuation's pages write curves in.
func programCurvesDir(vc *valuationCtx) string {
	return filepath.Join(filepath.Dir(vc.setup.File), safeName(vc.name), "curves")
}

// insideDir: path is in dir or a folder under it.
func insideDir(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != "." && !strings.HasPrefix(rel, "..")
}

// curveTableLabel is the label of the curve a table the pages wrote is
// of, by its file's name (curveNames: <its own name>[_n].csv); "" when the
// name is no curve's.
func curveTableLabel(regime, path string) string {
	stem := numberedStem.ReplaceAllString(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), "")
	for setting, owned := range curveNames {
		if owned == stem {
			return curveLabel(regime, setting)
		}
	}
	return ""
}

// programCurveWords says a file in the folder the pages write curves in
// by what it is, false for any other file.
func programCurveWords(files map[string]string, path string) (string, bool) {
	dir := files[curvesDirKey]
	if dir == "" || !insideDir(filepath.Clean(path), dir) {
		return "", false
	}
	if strings.EqualFold(filepath.Ext(path), ".csv") {
		label := curveTableLabel(files[regimeKey], path)
		if label == "" {
			label = "curve"
		}
		return fmt.Sprintf(curveTableWords, labelInSentence(label, false)), true
	}
	date := numberedStem.ReplaceAllString(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), "")
	return fmt.Sprintf(curvesSavedWords, date), true
}

// statusCurveItem is a changed file in the folder the pages write curves
// in as the status names it: a curve's table by its curve's label, the
// close's curves file "Curves"; false for any other file.
func statusCurveItem(vc *valuationCtx, path string) (string, bool) {
	dir := programCurvesDir(vc)
	if !insideDir(filepath.Clean(path), dir) {
		return "", false
	}
	if strings.EqualFold(filepath.Ext(path), ".csv") {
		if label := curveTableLabel(vc.regime, path); label != "" {
			return label, true
		}
	}
	return curvesItem, true
}
