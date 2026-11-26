package compile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// A per_close setting is read from the close's own at_close entry, else the
// latest earlier one (carried, and said), never from a later one; typed in
// the wrong place it is an error naming where it belongs (EB2a §3).
func TestForClose(t *testing.T) {
	dir := t.TempDir()
	planFile := filepath.Join(dir, "regimes", "c", "plan.yaml")
	if err := os.MkdirAll(filepath.Dir(planFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(planFile, []byte("format_version: 1\nregime: c\nsettings:\n  - {name: ecr, kind: number, per: entity, per_close: true, label: Modified ECR}\n  - {name: rate, kind: rate}\nsteps:\n  - {id: inforce, kind: snapshot, source: inforce}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := plan.Load(planFile)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Settings[0].PerClose || p.Settings[1].PerClose {
		t.Fatalf("per_close not read: %+v", p.Settings)
	}
	load := func(body string) reporting.Setup {
		t.Helper()
		f := filepath.Join(dir, "v.yaml")
		if err := os.WriteFile(f, []byte("basis: regimes/c\n"+body), 0o644); err != nil {
			t.Fatal(err)
		}
		s, err := reporting.LoadSetup(f, "v")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := load("settings: {rate: 0.06}\nat_close:\n  2026-09-30: {ecr: {entities: {re: 5000}}}\n  2027-03-31: {ecr: 9000}\n")
	dec, carried, err := ForClose(s, []*plan.Plan{p}, "2026-12-31")
	if err != nil {
		t.Fatal(err)
	}
	if got := dec.Settings["c"]["ecr"]; got == nil || dec.Settings["c"]["rate"] != 0.06 {
		t.Errorf("December's settings %v", dec.Settings)
	}
	if len(carried) != 1 || carried[0].Text() != "Modified ECR carried from 30 Sep 2026." {
		t.Errorf("carried %+v", carried)
	}
	if s.Settings["c"]["ecr"] != nil {
		t.Error("ForClose changed the setup it was given")
	}
	sep, carried, err := ForClose(s, []*plan.Plan{p}, "2026-09-30")
	if err != nil || len(carried) != 0 || sep.Settings["c"]["ecr"] == nil {
		t.Errorf("September's own entry: %v %+v %v", sep.Settings, carried, err)
	}
	jun, _, err := ForClose(s, []*plan.Plan{p}, "2026-06-30")
	if err != nil || jun.Settings["c"]["ecr"] != nil {
		t.Errorf("an entry after the close was read: %v %v", jun.Settings, err)
	}
	for body, want := range map[string]string{
		"settings: {ecr: 1}\n":                   "ecr is given for each close: put it under at_close",
		"at_close: {2026-09-30: {rate: 0.05}}\n": "rate is a standing setting: put it under settings",
		"at_close: {2026-09-30: {nope: 1}}\n":    "nope is not a setting of c",
	} {
		if _, _, err := ForClose(load(body), []*plan.Plan{p}, "2026-09-30"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", body, err, want)
		}
	}
}
