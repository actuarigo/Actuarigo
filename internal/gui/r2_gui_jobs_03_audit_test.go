package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// A product and a portfolio with the same name keep their own copies.
func TestAuditDuplicateSensitivityLinePortfolioClash(t *testing.T) {
	s, dir := newModel(t)
	if err := os.MkdirAll(filepath.Join(dir, "sens"), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sensitivities.yaml")
	const line = "format_version: 2\nbasis_name: line override\n# the product override\n"
	const portfolio = "format_version: 3\n# the portfolio override\n"
	for name, body := range map[string]string{
		"sens/line.yaml": line,
		"sens/pf.yaml":   portfolio,
		"sensitivities.yaml": "format_version: 2\nsensitivities:\n  - name: up\n" +
			"    lines:\n      preneed: sens/line.yaml\n    portfolios:\n      preneed: sens/pf.yaml\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Path: path, Name: "copy", From: "up"})
	if out["ok"] != true {
		t.Fatalf("duplicate: %v", out)
	}
	list, err := runner.LoadSensitivities(path)
	if err != nil || len(list) != 2 || list[1].Name != "copy" {
		t.Fatalf("saved sensitivities: %+v, %v", list, err)
	}
	productCopy, portfolioCopy := list[1].Lines["preneed"], list[1].Portfolios["preneed"]
	if strings.EqualFold(productCopy, portfolioCopy) || productCopy == list[0].Lines["preneed"] || portfolioCopy == list[0].Portfolios["preneed"] {
		t.Errorf("product and portfolio need distinct new paths, got %q and %q", productCopy, portfolioCopy)
	}
	for _, want := range []struct{ path, body string }{
		{productCopy, strings.Replace(line, "line override", "preneed copy", 1)}, {portfolioCopy, portfolio},
		{list[0].Lines["preneed"], line}, {list[0].Portfolios["preneed"], portfolio},
	} {
		if got, err := os.ReadFile(want.path); err != nil || string(got) != want.body {
			t.Errorf("%s = %q, %v, want %q", want.path, got, err, want.body)
		}
	}
}
