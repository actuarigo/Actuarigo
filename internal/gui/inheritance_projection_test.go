package gui

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

type resetModel struct {
	td, base, path, product, points, layout string
	line                                    string // the projection's line, in sensitivity mode
	server                                  *Server
}

func resetFixture(t *testing.T, mode, product, file, points, layout string) resetModel {
	t.Helper()
	td := copyTree(t)
	base := filepath.Join(td, file+".yaml")
	m := resetModel{td, base, base, product, points, layout, "", &Server{}}
	if mode == "direct" {
		return m
	}
	m.path = filepath.Join(td, "sens", mode+".yaml")
	writeTestFile(t, m.path, "format_version: 2\nextends: ../"+file+".yaml\nbasis_name: reset_test\n")
	if mode == "sensitivity" {
		line := product
		if product == "fda" {
			line = "fda_re" // projection.yaml names this line after its reinsurance.
		}
		m.line = line
		run := filepath.Join(td, "reset_run.yaml")
		writeTestFile(t, run, "projection: projection.yaml\nsensitivities: reset_sens.yaml\n")
		writeTestFile(t, filepath.Join(td, "reset_sens.yaml"), "format_version: 2\nsensitivities:\n  - name: reset_test\n    lines:\n      "+line+": sens/sensitivity.yaml\n")
		m.server = &Server{prefs: prefs{RunFile: run}}
	}
	if m.server.sensitivityOverride(m.path) != (mode == "sensitivity") {
		t.Fatal("wrong document mode", mode)
	}
	return m
}

func (m resetModel) edit(t *testing.T, path, key string, value any) docResp {
	t.Helper()
	d := apiGetDoc(t, m.server, docLiability, path, m.product)
	req := reqFrom(d, m.product)
	if value == nil {
		req.Overrides = slices.DeleteFunc(req.Overrides, func(k string) bool { return k == key })
		delete(req.Operators, key)
		req.Values[key] = d.BaseValues[key]
	} else {
		req.Values[key] = value
		if d.ExtendsPath != "" && !slices.Contains(req.Overrides, key) {
			req.Overrides = append(req.Overrides, key)
		}
	}
	if out := apiSaveDoc(t, m.server, req); out["saved"] != true {
		t.Fatalf("save %s: %v", key, out["errors"])
	}
	return apiGetDoc(t, m.server, docLiability, path, m.product)
}

// Compare every month independently, including policies on different rule branches.
type resetMonth struct{ Deaths, Expenses, Surrenders, Commissions float64 }
type resetFlows map[string][]resetMonth

func (m resetModel) project(t *testing.T, path string) resetFlows {
	t.Helper()
	rates, err := scenarios.LoadInterestRates(filepath.Join(m.td, "interest_scenarios_3.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := assumptions.LoadBasisWith(path, assumptions.LoadOptions{InterestRates: &rates})
	if err != nil {
		t.Fatal(err)
	}
	layout, err := projection.LoadInforceLayout(filepath.Join(m.td, "inforce", m.layout+".yaml"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(m.td, m.points+".csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	points, err := projection.ReadInforce(f, layout, m.product)
	if err != nil {
		t.Fatal(err)
	}
	cfg := projection.Config{Product: m.product, HorizonMonths: 24, ValuationDate: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)}
	out := resetFlows{}
	for _, p := range points {
		r, err := projection.Project(p, b, cfg)
		if err != nil {
			t.Fatal(err)
		}
		c := r.Flows
		for i := range cfg.HorizonMonths {
			out[p.ID] = append(out[p.ID], resetMonth{c.Deaths[i], c.Expenses[i], c.Surrenders[i], c.Commissions[i]})
		}
	}
	if len(out) < 2 || len(out) != len(points) {
		t.Fatal("need distinct policies")
	}
	return out
}

func (want resetFlows) difference(got resetFlows) error {
	if len(want) != len(got) {
		return fmt.Errorf("policy counts differ")
	}
	for id, months := range want {
		if len(months) != len(got[id]) {
			return fmt.Errorf("%s: missing months", id)
		}
		for i, v := range months {
			if w := got[id][i]; v != w {
				return fmt.Errorf("%s month %d: got %+v, want %+v", id, i+1, w, v)
			}
		}
	}
	return nil
}

func (want resetFlows) check(t *testing.T, got resetFlows) {
	t.Helper()
	if err := want.difference(got); err != nil {
		t.Error(err)
	}
}

// runSens runs the line through the runner with file as its one
// sensitivity (the runner's own sensitivity path, not the loader alone):
// that sensitivity's output folder.
func (m resetModel) runSens(t *testing.T, file string) string {
	t.Helper()
	dir := t.TempDir()
	sens := filepath.Join(dir, "sens.yaml")
	writeTestFile(t, sens, "format_version: 2\nsensitivities:\n  - name: compare\n    lines:\n      "+m.line+": "+file+"\n")
	o := runner.Options{Projection: filepath.Join(m.td, "projection.yaml"), Out: filepath.Join(dir, "out"), Lines: m.line, Sensitivities: sens,
		Nonforfeiture: filepath.Join(m.td, "nonforfeiture", "preneed_us_snfl.yaml"), Financials: "none", Workers: 1, Log: io.Discard}
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(o.Out, "sensitivities", "compare")
}

// sensDiff is outputDiff of file's runner results against control's, the
// two files' own names and hashes read as control's.
func (m resetModel) sensDiff(t *testing.T, file, control string) string {
	t.Helper()
	pairs := [][2]string{{sha(readFile(t, file)), sha(readFile(t, control))}, {file, control}, {filepath.Base(file), filepath.Base(control)}}
	return outputDiff(m.runSens(t, control), m.runSens(t, file), pairs)
}

func (m resetModel) protect(t *testing.T, paths ...string) func() {
	t.Helper()
	snapshot := map[string][]byte{}
	for _, p := range paths {
		path := filepath.Join(m.td, p)
		snapshot[path] = readFile(t, path)
	}
	return func() {
		t.Helper()
		for path, raw := range snapshot {
			if !bytes.Equal(raw, readFile(t, path)) {
				t.Errorf("changed shared input %s", path)
			}
		}
	}
}
