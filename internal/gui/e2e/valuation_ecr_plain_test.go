//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// IV3 question 6: the starter's own Modified ECR (30,000,000) changed to
// 31,000,000 on the EBS valuation's Capital page saves (it was written as
// 3.1e+07, and 3e+07 was refused as not a number), is written to the file
// as a plain number, and reads back after the page is reloaded.
func TestStarterECRSavesPlain(t *testing.T) {
	parallel(t)
	bin := needChrome(t)
	dir := t.TempDir()
	// The model at the depth it ships at, its tables beside it as its
	// paths expect.
	model := filepath.Join(dir, "a", "b", "starter")
	copyExcept(t, filepath.Join("../../..", "examples", "starter", "model"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	cfg := filepath.Join(model, "config")
	e := startServer(t, bin, cfg, userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) {
		s.OpenModel(filepath.Join(cfg, "projection.yaml"))
	})
	input := `input[aria-label="Modified ECR: Bermuda reinsurer"]`
	e.open("/valuation/bermuda_ebs/capital")
	e.wait(`!!document.querySelector('` + input + `')`)
	var shown string
	e.js(`document.querySelector('`+input+`').value`, &shown)
	if digits(shown) != "30000000" {
		t.Fatalf("the starter's Modified ECR shows %q", shown)
	}
	e.typeIn(input, "31000000")
	e.wait(`!document.getElementById("unsaved").classList.contains("hidden")`)
	e.save()
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !document.getElementById("valuation-refused")`)
	file := filepath.Join(cfg, "bermuda", "valuation.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if text := string(raw); !strings.Contains(text, "bermuda: 31000000") || strings.Contains(text, "e+") {
		t.Fatalf("the Modified ECR is not written as a plain number:\n%s", text)
	}
	e.reload()
	e.wait(`!!document.querySelector('` + input + `')`)
	e.js(`document.querySelector('`+input+`').value`, &shown)
	if digits(shown) != "31000000" {
		t.Fatalf("after a reload the Modified ECR shows %q", shown)
	}
	e.noErrors("the starter's Modified ECR saved")
}

// digits is s with every character but 0 to 9 left out ("31,000,000" is
// 31000000).
func digits(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
}
