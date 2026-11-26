package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// ulsgOpeningsLine writes, in dir, the ULSG test line with each guarantee
// given its own openings (EM_3): the basis with extra added under each
// guarantee (a map from guarantee name to its YAML lines), its table paths
// made absolute, read with the in-force file and layout given. It returns
// the projection file.
func ulsgOpeningsLine(t *testing.T, dir, inforce, layout string, extra map[string]string) string {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(td, "liability_assumptions_ulsg.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	basis := string(raw)
	for _, f := range []string{"../tables/", "interest_scenarios_3.yaml", "ul_coi_select_ultimate.csv", "ul_sc_per_1000.csv", "ulsg_coi.csv", "ulsg_min_prem.csv"} {
		basis = strings.ReplaceAll(basis, " "+f, " "+filepath.Join(td, f)+map[bool]string{true: "/"}[strings.HasSuffix(f, "/")])
	}
	for name, lines := range extra {
		at := "    - name: " + name + "\n"
		if !strings.Contains(basis, at) {
			t.Fatalf("the basis has no guarantee %s", name)
		}
		basis = strings.Replace(basis, at, at+lines, 1)
	}
	bp := filepath.Join(dir, "basis.yaml")
	os.WriteFile(bp, []byte(basis), 0o644)
	os.WriteFile(filepath.Join(dir, "reserves_av.yaml"), []byte("method: account_value\n"), 0o644)
	p := filepath.Join(dir, "projection.yaml")
	os.WriteFile(p, []byte("valuation_date: 2026-01-31\nhorizon_years: 50\ntime_step: monthly\nlines_of_business:\n  - name: ulsg\n    product: ul\n    inforce: "+inforce+
		"\n    inforce_layout: "+layout+"\n    assumptions: "+bp+"\n    reserves: reserves_av.yaml\n"), 0o644)
	return p
}

// runULSGOpenings runs the line of projection p into a new folder.
func runULSGOpenings(t *testing.T, p string) string {
	t.Helper()
	out := t.TempDir()
	o := Options{Projection: p, Reserves: "none", Nonforfeiture: "none", Financials: "../../testdata/financials.yaml", Out: out, Detail: "all", PolicySummary: true}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(out, "ulsg")
}

// A shadow account guarantee whose opening_value is a value opens every
// policy's shadow account at it, whatever the record's
// shadow_account_value.
func TestULSGOpeningValue(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	p := ulsgOpeningsLine(t, dir, filepath.Join(td, "modelpoints_ulsg.csv"), filepath.Join(td, "inforce/actuarigo_ulsg.yaml"),
		map[string]string{"nlg": "      opening_value: 1000\n"})
	pol := readCSV(t, filepath.Join(runULSGOpenings(t, p), "policy_summary.csv"))
	c := column(t, pol, "opening_shadow_values")
	for _, r := range pol[1:] {
		if r[c] == "" {
			continue
		}
		if x, err := strconv.ParseFloat(r[c], 64); err != nil || x != 1000 {
			t.Errorf("%s opens its shadow account at %q, want 1000", r[0], r[c])
		}
	}
}

// The guarantees' openings read on each guarantee from the in-force file
// (from_inforce, a column per guarantee: what Product features writes)
// project exactly as the record's shadow_account_value, sg_premiums_paid
// and sg_minimum_due on the ULSG test line: every output the same.
func TestULSGOpeningsFromInforceMatchRecord(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	record := runULSGOpenings(t, ulsgOpeningsLine(t, t.TempDir(), filepath.Join(td, "modelpoints_ulsg.csv"), filepath.Join(td, "inforce/actuarigo_ulsg.yaml"), nil))

	// The file with a column per guarantee: the legacy cells split at |,
	// one value for every premium guarantee given to each.
	dir := t.TempDir()
	rows := readCSV(t, filepath.Join(td, "modelpoints_ulsg.csv"))
	ix := map[string]int{}
	for i, h := range rows[0] {
		ix[h] = i
	}
	part := func(cell string, k int) string {
		ps := strings.Split(cell, "|")
		if len(ps) == 1 {
			return ps[0]
		}
		return ps[k]
	}
	var b bytes.Buffer
	b.WriteString(strings.Join(append(rows[0], "NLG_SHADOW", "MIN85_PAID", "SPEC_PAID", "MIN85_DUE", "SPEC_DUE"), ",") + "\n")
	for _, r := range rows[1:] {
		paid, due := r[ix["sg_premiums_paid"]], r[ix["sg_minimum_due"]]
		b.WriteString(strings.Join(append(r, r[ix["shadow_account_value"]], part(paid, 0), part(paid, 1), part(due, 0), part(due, 1)), ",") + "\n")
	}
	inforce := filepath.Join(dir, "inforce.csv")
	os.WriteFile(inforce, b.Bytes(), 0o644)
	raw, _ := os.ReadFile(filepath.Join(td, "inforce/actuarigo_ulsg.yaml"))
	lay := string(raw)
	for _, f := range []string{"shadow_account_value", "sg_premiums_paid", "sg_minimum_due"} {
		at := strings.Index(lay, "  "+f+":")
		if at < 0 {
			t.Fatalf("the layout has no %s", f)
		}
		end := strings.Index(lay[at:], "\n")
		lay = lay[:at] + lay[at+end+1:]
	}
	lay += "\nattributes:\n"
	for _, c := range []string{"NLG_SHADOW", "MIN85_PAID", "SPEC_PAID", "MIN85_DUE", "SPEC_DUE"} {
		lay += "  " + strings.ToLower(c) + ": {column: " + c + ", kind: number}\n"
	}
	layout := filepath.Join(dir, "layout.yaml")
	os.WriteFile(layout, []byte(lay), 0o644)
	read := runULSGOpenings(t, ulsgOpeningsLine(t, dir, inforce, layout, map[string]string{
		"nlg":   "      opening_value: {from_inforce: nlg_shadow}\n",
		"min85": "      premiums_paid: {from_inforce: min85_paid}\n      minimum_due: {from_inforce: min85_due}\n",
		"spec":  "      premiums_paid: {from_inforce: spec_paid}\n      minimum_due: {from_inforce: spec_due}\n",
	}))

	des, err := os.ReadDir(record)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, de := range des {
		if de.IsDir() || !strings.HasSuffix(de.Name(), ".csv") {
			continue
		}
		a, _ := os.ReadFile(filepath.Join(record, de.Name()))
		c, err := os.ReadFile(filepath.Join(read, de.Name()))
		if err != nil {
			t.Errorf("%s: %v", de.Name(), err)
			continue
		}
		if de.Name() == "policy_summary.csv" { // the attributes read are columns of their own
			a, c = keepColumns(t, a, c)
		}
		// Which files were read (their hashes and paths) differs, not the
		// numbers.
		var prov []string
		for _, h := range strings.Split(strings.SplitN(string(a), "\n", 2)[0], ",") {
			if strings.HasSuffix(h, "_sha256") || strings.HasSuffix(h, "_sources") {
				prov = append(prov, h)
			}
		}
		a, c = dropColumns(t, a, prov...), dropColumns(t, c, prov...)
		if !bytes.Equal(a, c) {
			t.Errorf("%s differs between the record's openings and the guarantees' own", de.Name())
		}
		n++
	}
	if n < 3 {
		t.Fatalf("compared %d files", n)
	}
}

// keepColumns are two CSV files with only the columns both have.
func keepColumns(t *testing.T, a, b []byte) ([]byte, []byte) {
	t.Helper()
	head := func(x []byte) []string { return strings.Split(strings.SplitN(string(x), "\n", 2)[0], ",") }
	ha, hb := head(a), head(b)
	var drop []string
	for _, h := range hb {
		if !strings.Contains(","+strings.Join(ha, ",")+",", ","+h+",") {
			drop = append(drop, h)
		}
	}
	keep := func(x []byte, hs []string) []byte {
		var out []string
		for _, line := range strings.Split(string(x), "\n") {
			cells := strings.Split(line, ",")
			var kept []string
			for i, c := range cells {
				if i < len(hs) && slicesContains(drop, hs[i]) {
					continue
				}
				kept = append(kept, c)
			}
			out = append(out, strings.Join(kept, ","))
		}
		return []byte(strings.Join(out, "\n"))
	}
	return keep(a, ha), keep(b, hb)
}

func slicesContains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}
