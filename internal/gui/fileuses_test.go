package gui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func useFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, contents := range files {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestFileUsersIncludeInheritedSalesFormats(t *testing.T) {
	dir := useFixture(t, map[string]string{
		"sales/base.yaml":         "cells: inputs.csv\ncells_layout: ../inforce/shared.yaml\n",
		"sales/step/middle.yaml":  "extends: ../base.yaml\n",
		"sales/step/leaf.yaml":    "extends: middle.yaml\n",
		"sales/step/builtin.yaml": "extends: middle.yaml\ncells_layout: builtin:standard\n",
		"sales/with_parent.yaml":  "cells: inputs.csv\n",
	})
	lines := inheritLines([]lineForm{
		{Name: "Current", Product: "fda", Inforce: "active.csv", InforceLayout: "inforce/shared.yaml"},
		{Name: "Inherited cells", Product: "fda", NewBusiness: "sales/step/leaf.yaml"},
		{Name: "Builtin cells", Product: "fda", NewBusiness: "sales/step/builtin.yaml"},
		{Name: "Linked cells", NewSalesOf: "Current", NewBusiness: "sales/with_parent.yaml"},
	})
	s := &Server{}
	got := s.inforceFormatUsers(filepath.Join(dir, "projection.yaml"), lines, filepath.Join(dir, "inforce", "shared.yaml"))
	want := []removeUser{{"Current", "line"}, {"Linked cells", "line"}, {"Inherited cells", salesMixUser}, {"Linked cells", salesMixUser}}
	if !slices.Equal(got, want) {
		t.Fatalf("format users = %+v, want %+v", got, want)
	}
}

func TestFileUsersSeparateSalesUseOnTheSameLine(t *testing.T) {
	dir := useFixture(t, map[string]string{"mix.yaml": "cells: cells.csv\ncells_layout: inforce/shared.yaml\n"})
	s := &Server{}
	lines := []lineForm{{Name: "Both", InforceLayout: " inforce/shared.yaml ", NewBusiness: " mix.yaml "}}
	got := s.inforceFormatUsers(filepath.Join(dir, "projection.yaml"), lines, filepath.Join(dir, "inforce", "shared.yaml"))
	want := []removeUser{{"Both", "line"}, {"Both", salesMixUser}}
	if !slices.Equal(got, want) {
		t.Fatalf("format users = %+v, want %+v", got, want)
	}
}

func TestFileUsersDoNotTreatInlineOrStandardSalesAsUsingOwnFormat(t *testing.T) {
	dir := useFixture(t, map[string]string{
		"inline.yaml":   "mix: {}\n",
		"standard.yaml": "cells: cells.csv\ncells_layout: builtin:standard\n",
	})
	s := &Server{}
	lines := []lineForm{
		{Name: "Inline", InforceLayout: "inforce/shared.yaml", NewBusiness: "inline.yaml"},
		{Name: "Standard", InforceLayout: "inforce/shared.yaml", NewBusiness: "standard.yaml"},
	}
	got := s.inforceFormatUsers(filepath.Join(dir, "projection.yaml"), lines, filepath.Join(dir, "inforce", "shared.yaml"))
	want := []removeUser{{"Inline", "line"}, {"Standard", "line"}}
	if !slices.Equal(got, want) {
		t.Fatalf("format users = %+v, want %+v", got, want)
	}
}

func TestFileUsersIncludeInheritedSalesMixes(t *testing.T) {
	dir := useFixture(t, map[string]string{
		"sales/base.yaml":          "mix: {every_policy: {sex: M, issue_age: 50}}\n",
		"sales/step/middle.yaml":   "extends: ../base.yaml\n",
		"sales/step/leaf.yaml":     "extends: middle.yaml\nmix: {every_policy: {sex: F}}\n",
		"sales/step/override.yaml": "extends: middle.yaml\nmix: {every_policy: {sex: F, issue_age: 40}}\n",
		"sales/other.yaml":         "mix: {}\n",
	})
	lines := []lineForm{
		{Name: "Editing", NewBusiness: "sales/base.yaml"},
		{Name: "Shares", NewBusiness: "sales/step/../base.yaml"},
		{Name: "Inherits", NewBusiness: "sales/step/leaf.yaml"},
		{Name: "Own mix", NewBusiness: "sales/step/override.yaml"},
		{Name: "Other", NewBusiness: "sales/other.yaml"},
	}
	s := &Server{}
	got := s.salesMixUsers(filepath.Join(dir, "projection.yaml"), lines, filepath.Join(dir, "sales", "base.yaml"), "Editing")
	if want := []string{"Shares", "Inherits"}; !slices.Equal(got, want) {
		t.Fatalf("sales mix users = %v, want %v", got, want)
	}
}

func TestFileUsersIncludePlansSharingCells(t *testing.T) {
	dir := useFixture(t, map[string]string{
		"sales/base.yaml":           "cells: shared.csv\n",
		"sales/other.yaml":          "cells: ./shared.csv\n",
		"sales/sub/third.yaml":      "extends: ../other.yaml\n",
		"sales/sub/base_child.yaml": "extends: ../base.yaml\n",
		"sales/isolated.yaml":       "cells: unrelated.csv\n",
		"sales/override.yaml":       "extends: sub/base_child.yaml\ncells: unrelated.csv\n",
	})
	lines := []lineForm{
		{Name: "Editing", NewBusiness: "sales/base.yaml"},
		{Name: "Shared cells", NewBusiness: "sales/other.yaml"},
		{Name: "Inherited cells", NewBusiness: "sales/sub/third.yaml"},
		{Name: "Uses own cells", NewBusiness: "sales/override.yaml"},
		{Name: "Other", NewBusiness: "sales/isolated.yaml"},
	}
	s := &Server{}
	got := s.salesMixUsers(filepath.Join(dir, "projection.yaml"), lines, filepath.Join(dir, "sales", "base.yaml"), "Editing")
	if want := []string{"Shared cells", "Inherited cells"}; !slices.Equal(got, want) {
		t.Fatalf("sales mix users = %v, want %v", got, want)
	}
}

func TestFileUsersDontPromiseSharedEditsForDistinctHardLinks(t *testing.T) {
	dir := useFixture(t, map[string]string{
		"sales/base.yaml":            "cells: shared.csv\n",
		"sales/shared.csv":           "sex,weight\nM,1\n",
		"sales/elsewhere/other.yaml": "cells: shared.csv\n",
	})
	err := os.Link(filepath.Join(dir, "sales", "shared.csv"), filepath.Join(dir, "sales", "elsewhere", "shared.csv"))
	if err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	lines := []lineForm{
		{Name: "Editing", NewBusiness: "sales/base.yaml"},
		{Name: "Other directory entry", NewBusiness: "sales/elsewhere/other.yaml"},
	}
	s := &Server{}
	got := s.salesMixUsers(filepath.Join(dir, "projection.yaml"), lines, filepath.Join(dir, "sales", "base.yaml"), "Editing")
	if len(got) != 0 {
		t.Fatalf("distinct writable names reported as shared sales mix: %v", got)
	}
}

func TestFileUsersIncludeSensitivitySalesPlans(t *testing.T) {
	dir := useFixture(t, map[string]string{
		"projection.yaml":    "lines_of_business: []\n",
		"run.yaml":           "projection: projection.yaml\nsensitivities: shocks.yaml\n",
		"sales/base.yaml":    "cells: shared.csv\ncells_layout: ../inforce/shared.yaml\n",
		"sales/steps/a.yaml": "extends: ../base.yaml\n",
		"sales/steps/b.yaml": "extends: a.yaml\n",
		"sales/normal.yaml":  "mix: {}\n",
		"shocks.yaml": `sensitivities:
  - name: Sale_change
    lines:
      Other:
        new_business: sales/steps/b.yaml
`,
	})
	lines := []lineForm{
		{Name: "Editing", NewBusiness: "sales/base.yaml"},
		{Name: "Other", NewBusiness: "sales/normal.yaml"},
	}
	s := &Server{}
	model := filepath.Join(dir, "projection.yaml")
	got := s.inforceFormatUsers(model, lines, filepath.Join(dir, "inforce", "shared.yaml"))
	if want := []removeUser{{"Editing", salesMixUser}, {"Other", salesMixUser}}; !slices.Equal(got, want) {
		t.Fatalf("format users = %+v, want %+v", got, want)
	}
	users := s.salesMixUsers(model, lines, filepath.Join(dir, "sales", "base.yaml"), "Editing")
	if want := []string{"Other"}; !slices.Equal(users, want) {
		t.Fatalf("sales mix users = %v, want %v", users, want)
	}
}

func TestFileUsersKeepInheritedDeals(t *testing.T) {
	dir := useFixture(t, map[string]string{
		"projection.yaml": `lines_of_business:
  - name: Direct
    reinsurance: deals/base.yaml
  - name: Other
    reinsurance:
      - file: treaties/branch/leaf.yaml
      - treaties/unrelated.yaml
  - name: Same treaty
    reinsurance: treaties/branch/leaf.yaml
`,
		"deals/base.yaml":           "deal: Shared\n",
		"treaties/middle.yaml":      "extends: ../deals/base.yaml\n",
		"treaties/branch/leaf.yaml": "extends: ../middle.yaml\n",
		"treaties/unrelated.yaml":   "treaties: []\n",
	})
	s := &Server{}
	got, err := s.inheritedDealUsers(filepath.Join(dir, "projection.yaml"), filepath.Join(dir, "deals", "base.yaml"))
	if want := []string{"leaf.yaml"}; err != nil || !slices.Equal(got, want) {
		t.Fatalf("deal users = %v, %v, want %v", got, err, want)
	}
}

func TestFileUsersIncludeProjectionSpecificLines(t *testing.T) {
	dir := useFixture(t, map[string]string{
		"projection.yaml":      "lines_of_business: []\n",
		"projections/Run.yaml": "projection: own.projection.yaml\n",
		"projections/own.projection.yaml": `extends: ../projection.yaml
lines_of_business:
  - name: Other
    inforce_layout: ../inforce/custom.yaml
    reinsurance: ../deals/base.yaml
`,
	})
	s := &Server{}
	model := filepath.Join(dir, "projection.yaml")
	got := s.inforceFormatUsers(model, nil, filepath.Join(dir, "inforce", "custom.yaml"))
	if want := []removeUser{{"Run", "projection"}}; !slices.Equal(got, want) {
		t.Fatalf("format users = %+v, want %+v", got, want)
	}
	deals, err := s.inheritedDealUsers(model, filepath.Join(dir, "deals", "base.yaml"))
	if want := []string{"base.yaml"}; err != nil || !slices.Equal(deals, want) {
		t.Fatalf("deal users = %v, %v, want %v", deals, err, want)
	}
}

func TestFileUsersFindProjectionLinesThroughModelAlias(t *testing.T) {
	dir := useFixture(t, map[string]string{
		"projection.yaml":      "lines_of_business: []\n",
		"projections/Run.yaml": "projection: own.projection.yaml\n",
		"projections/own.projection.yaml": `extends: ../alias.yaml
lines_of_business:
  - name: Other
    inforce_layout: ../inforce/custom.yaml
`,
	})
	if err := os.Symlink("projection.yaml", filepath.Join(dir, "alias.yaml")); err != nil {
		t.Skipf("cannot create model alias: %v", err)
	}
	s := &Server{}
	got := s.inforceFormatUsers(filepath.Join(dir, "projection.yaml"), nil, filepath.Join(dir, "inforce", "custom.yaml"))
	if want := []removeUser{{"Run", "projection"}}; !slices.Equal(got, want) {
		t.Fatalf("format users = %+v, want %+v", got, want)
	}
}

func TestFileUsersKeepInheritedProjectionSettings(t *testing.T) {
	dir := useFixture(t, map[string]string{
		"model.yaml":                         "lines_of_business: []\n",
		"projections/A.projection.yaml":      "extends: ../model.yaml\n",
		"projections/middle.projection.yaml": "extends: A.projection.yaml\n",
		"projections/B.projection.yaml":      "extends: middle.projection.yaml\n",
	})
	s := &Server{}
	var list projectionsResp
	for _, name := range []string{"A", "B"} {
		list.Projections = append(list.Projections, projectionRow{
			Name: name, RunFile: filepath.Join(dir, "projections", name+".yaml"),
			ProjectionFile: filepath.Join(dir, "projections", name+ownProjectionSuffix),
		})
	}
	if !s.projectionSettingsShared(list, &list.Projections[0]) || s.projectionSettingsShared(list, &list.Projections[1]) {
		t.Fatal("A's settings should be shared by B through the middle file, but B's settings should not be shared")
	}
}

func TestFileUsersKeepProjectionSettingsReadByUnlistedRun(t *testing.T) {
	dir := useFixture(t, map[string]string{
		"projection.yaml":               "lines_of_business: []\n",
		"projections/A.projection.yaml": "extends: ../projection.yaml\n",
		"projections/B.yaml":            "projection: ../manual/alias.projection.yaml\n",
		"manual/note.txt":               "",
	})
	if err := os.Symlink("../projections/A.projection.yaml", filepath.Join(dir, "manual", "alias.projection.yaml")); err != nil {
		t.Skipf("cannot create settings alias: %v", err)
	}
	s := &Server{}
	a := projectionRow{Name: "A", RunFile: filepath.Join(dir, "projections", "A.yaml"), ProjectionFile: filepath.Join(dir, "projections", "A.projection.yaml")}
	list := projectionsResp{Model: filepath.Join(dir, "projection.yaml"), Projections: []projectionRow{a}}
	if !s.projectionSettingsShared(list, &a) {
		t.Fatal("A's settings are shared through the alias used by B")
	}
}
