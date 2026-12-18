package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// auditULWithIDs is writeULProjection with the in-force file's IDs renamed
// (old -> new pairs).
func auditULWithIDs(t *testing.T, pairs ...string) string {
	t.Helper()
	proj := writeULProjection(t, false)
	dir := filepath.Dir(proj)
	td, _ := filepath.Abs("../../testdata")
	src, err := os.ReadFile(filepath.Join(td, "modelpoints_ul.csv"))
	if err != nil {
		t.Fatal(err)
	}
	mp := strings.NewReplacer(pairs...).Replace(string(src))
	if err := os.WriteFile(filepath.Join(dir, "mp.csv"), []byte(mp), 0o644); err != nil {
		t.Fatal(err)
	}
	p, _ := os.ReadFile(proj)
	body := strings.Replace(string(p), filepath.Join(td, "modelpoints_ul.csv"), filepath.Join(dir, "mp.csv"), 1)
	if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return proj
}

// Policy files are identified from their contents, not their spelling.
func auditULDetailReports(t *testing.T, proj, requested string) (string, map[string][]string) {
	t.Helper()
	out := t.TempDir()
	var log bytes.Buffer
	if err := Run(context.Background(), Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Out: out, Detail: requested, Seriatim: true, Log: &log}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(out, "ul")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	details := map[string][]string{}
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), "_cashflows.csv") {
			rows := readCSV(t, filepath.Join(dir, entry.Name()))
			if rows[0][0] == "month" {
				details[entry.Name()] = rows[1]
			}
		}
	}
	return dir, details
}

func TestAuditDetailIDAggregateCollides(t *testing.T) {
	dir, details := auditULDetailReports(t, auditULWithIDs(t, "UL_B_F40,", "aggregate,"), "aggregate")
	h := header(t, filepath.Join(dir, "aggregate_cashflows.csv"))
	if h[0] != "group" {
		t.Errorf("reserved aggregate_cashflows.csv starts with %q, want the line aggregate", h[0])
	}
	if len(details) != 1 {
		t.Errorf("policy aggregate's detail is missing: got %d detail reports, want 1 alongside the line aggregate", len(details))
	}
}

func TestAuditDetailIDReinsuranceName(t *testing.T) {
	_, details := auditULDetailReports(t, auditULWithIDs(t, "UL_B_F40,", "reinsurance,"), "reinsurance")
	if len(details) != 1 {
		t.Errorf("policy reinsurance: got %d detail reports, want 1", len(details))
	}
	for name := range details {
		if strings.EqualFold(name, "reinsurance_cashflows.csv") {
			t.Errorf("policy reinsurance's detail takes the treaty's reserved name %q", name)
		}
	}
}

func checkFoldedDetailNames(t *testing.T, details map[string][]string, want int) {
	t.Helper()
	names := map[string]string{}
	for name := range details {
		folded := strings.ToLower(name)
		if prev, ok := names[folded]; ok {
			t.Errorf("detail paths %q and %q alias after case folding", prev, name)
		}
		names[folded] = name
	}
	if len(names) != want {
		t.Errorf("got %d distinct detail paths after case folding, want %d", len(names), want)
	}
}

func TestAuditDetailIDCase(t *testing.T) {
	_, details := auditULDetailReports(t, auditULWithIDs(t, "UL_B_F40,", "Pol,", "UL_A_M55_PREF,", "pol,"), "Pol,pol")
	checkFoldedDetailNames(t, details, 2)
	var ages []string
	for _, row := range details {
		ages = append(ages, row[3])
	}
	slices.Sort(ages)
	if !slices.Equal(ages, []string{"44", "64"}) {
		t.Errorf("first-month attained ages %v, want one report for each requested policy", ages)
	}
}

// Also exercise an ID shaped like the allocator's record suffix.
func TestAuditDetailCaseFoldedNames(t *testing.T) {
	_, details := auditULDetailReports(t, auditULWithIDs(t, "UL_A_M35_NEW,", "POL__record_2,", "UL_B_F40,", "POL,", "UL_A_M55_PREF,", "pol,"), "POL__record_2,POL,pol")
	checkFoldedDetailNames(t, details, 3)
}
