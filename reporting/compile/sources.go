package compile

import (
	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// SnapshotFiles is the shared snapshot source interpretation. Explicit files
// win; absent in-force and holdings inputs use the model's declared files.
// keepLine is the compiler's scope predicate, nil for a whole-model readback.
func SnapshotFiles(model *runner.Model, role string, provided map[string][]string, keepLine func(projection.Line) bool) []string {
	files := provided[role]
	if files != nil {
		return files
	}
	if model == nil {
		return nil
	}
	if role == "inforce" {
		for _, line := range model.Lines() {
			if line.Inforce != "" && (keepLine == nil || keepLine(line)) {
				files = append(files, line.Inforce)
			}
		}
	}
	if role == "holdings" {
		for _, portfolio := range model.HoldingsPortfolios() {
			for _, class := range portfolio.Classes {
				files = append(files, holdingsFiles(class)...)
			}
		}
	}
	return files
}

// holdingsFiles are the files class's holdings are read from: its holdings
// file and its companions, each with its layout file. A built-in layout is
// no file, so it is not listed. The tables a layout's fields are read from
// are its files too.
func holdingsFiles(class projection.AssetClass) []string {
	var files []string
	for _, f := range append([]projection.AssetFile{{File: class.File, Layout: class.Layout}}, class.Companions...) {
		files = append(files, f.File)
		if f.Layout != "" && !layout.Builtin(f.Layout) {
			files = append(files, f.Layout)
			if l, err := assets.LoadLayout(f.Layout); err == nil { // else the holdings' own read says why
				files = append(files, assets.DerivedFiles(l)...)
			}
		}
	}
	return files
}

// SourceBinding describes what actually supplies a declared input. There is no
// directory search and no inferred market source.
type SourceBinding struct {
	Role, Label, Origin, Message string
	RequiredBy, Files            []string
	CanBind                      bool
}

func SourceBindings(plans []*plan.Plan, model *runner.Model, provided map[string][]string) []SourceBinding {
	out := []SourceBinding{}
	for _, decl := range plan.ExternalSources(plans) {
		files := SnapshotFiles(model, decl.Role, provided, nil)
		origin := "unbound"
		canBind := true
		message := ""
		if provided[decl.Role] != nil {
			origin = "period"
		} else if decl.Role == "rolled" {
			origin = "derived"
			canBind = false
		} else if decl.Role == "inforce" || decl.Role == "holdings" {
			origin = "model"
			canBind = false
			if model == nil {
				origin = "unavailable"
			}
		}
		if len(files) == 0 && origin == "unbound" {
			message = "No " + decl.Label + " is bound to this period. Choose its input on a period."
		}
		if files == nil {
			files = []string{}
		}
		out = append(out, SourceBinding{Role: decl.Role, Label: decl.Label, Origin: origin, Message: message, RequiredBy: decl.RequiredBy, Files: files, CanBind: canBind})
	}
	return out
}
