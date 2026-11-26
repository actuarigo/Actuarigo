package compile

import (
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
		for _, portfolio := range model.Settings().Portfolios {
			for _, class := range portfolio.Classes {
				// A class's holdings file and its companions: the
				// portfolio's holdings list before classes.
				for _, holding := range append([]projection.AssetFile{{File: class.File, Layout: class.Layout}}, class.Companions...) {
					files = append(files, holding.File)
					if holding.Layout != "" {
						files = append(files, holding.Layout)
					}
				}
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
