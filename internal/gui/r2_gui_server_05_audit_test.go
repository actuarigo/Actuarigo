package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Save as creates a different file. Its destination must not be replaced,
// even if the file already there belongs to another product.
func TestAuditSaveAsOverwrites(t *testing.T) {
	td := copyTree(t)
	s := &Server{}
	src := filepath.Join(td, "liability_assumptions_fda.yaml")
	dst := filepath.Join(td, "liability_assumptions.yaml")
	before, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	d := apiGetDoc(t, s, docLiability, src, "fda")
	for _, path := range []string{dst, filepath.Join(td, "Liability_Assumptions.yaml"), src} {
		out := apiSaveDoc(t, s, docReq{Kind: docLiability, Path: path, Product: "fda", Values: d.Values, Rewrite: true, New: true})
		if out["saved"] != false || !strings.Contains(strings.Join(anyStrings(out["errors"]), " "), "already in use") {
			t.Errorf("copy at %s was not refused: %v", path, out)
		}
	}
	after, err := os.ReadFile(dst)
	if err != nil || !bytes.Equal(before, after) {
		t.Errorf("Save as replaced another product's assumptions: %v", err)
	}
}
