package period

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
)

func TestStepRowsFromDisplayGraph(t *testing.T) {
	model, setup := fixture(t, testPlan)
	p, err := open(t, setup, model).New(model, "2026-01-31", "none")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	results, err := p.ReadResults(ReadbackOptions{})
	if err != nil {
		t.Fatal(err)
	}
	var want []DisplayScalar
	for _, b := range results {
		for _, row := range b.Rows {
			if row.Step == "total" {
				want = append(want, row)
			}
		}
	}
	if len(want) == 0 || want[0].Value == nil {
		t.Fatal("fixture did not produce a total")
	}
	encode := func(rows []DisplayScalar) []byte {
		t.Helper()
		raw, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	check := func(o ReadbackOptions) {
		t.Helper()
		rows, err := p.ReadStepRows(o, "total")
		if err != nil || !bytes.Equal(encode(rows), encode(want)) {
			t.Fatalf("step rows %s, want %s, error %v", encode(rows), encode(want), err)
		}
	}
	dir := filepath.Join(p.Dir, ResultsFolder)
	graph := filepath.Join(dir, DisplayGraphFile)
	readGraph := false
	check(ReadbackOptions{ReadFile: func(path string) ([]byte, error) {
		if path == graph {
			readGraph = true
		}
		return os.ReadFile(path)
	}})
	if !readGraph {
		t.Fatal("step ownership was not read from the execution graph")
	}

	// The run publishes its graph before its final requirements file.
	missing := ReadbackOptions{ReadFile: func(path string) ([]byte, error) {
		if path == filepath.Join(p.Dir, RequirementsFile) {
			return nil, os.ErrNotExist
		}
		return os.ReadFile(path)
	}}
	if rows, err := p.ReadStepRows(missing, "total"); err == nil || len(rows) != 0 {
		t.Fatalf("read an unfinished close: %v %v", rows, err)
	}

	// A broken graph is different from a close predating graph retention.
	for _, path := range []string{graph, filepath.Join(dir, rungraph.FileName(want[0].Node)+scalarsFile)} {
		o := ReadbackOptions{ReadFile: func(file string) ([]byte, error) {
			if file == path {
				return []byte("invalid: ["), nil
			}
			return os.ReadFile(file)
		}}
		if _, err := p.ReadStepRows(o, "total"); err == nil {
			t.Errorf("accepted damaged %s", path)
		}
	}
	// A retained scalar without a graph owner must not leak into a total.
	raw, err := os.ReadFile(graph)
	if err != nil {
		t.Fatal(err)
	}
	g, err := DecodeDisplayGraph(raw)
	if err != nil {
		t.Fatal(err)
	}
	// An alias can point outside the requested step. Keep only the
	// target and check that the original scalar file is not read.
	var target string
	for _, b := range results {
		for _, row := range b.Rows {
			if row.Step == "pv" && row.Value != nil {
				target = row.Node
			}
		}
	}
	if target == "" {
		t.Fatal("fixture did not produce a present value")
	}
	g.Nodes = []DisplayGraphNode{{ID: target, State: "finished"}}
	g.Aliases = map[string]string{want[0].Node: target}
	if err := writeDisplayGraph(p.Dir, g); err != nil {
		t.Fatal(err)
	}
	rows, err := p.ReadStepRows(ReadbackOptions{}, "total")
	if err != nil || len(rows) == 0 || rows[0].Node != target || rows[0].Step != "total" || rows[0].Value == nil {
		t.Fatalf("aliased total: %v %v", rows, err)
	}
	g.Aliases[want[0].Node] = "t/missing"
	if err := writeDisplayGraph(p.Dir, g); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ReadStepRows(ReadbackOptions{}, "total"); err == nil {
		t.Fatal("accepted missing alias target")
	}
	g.Nodes = []DisplayGraphNode{{ID: "t/unrelated", State: "finished"}}
	g.Aliases = nil
	if err := writeDisplayGraph(p.Dir, g); err != nil {
		t.Fatal(err)
	}
	if rows, err := p.ReadStepRows(ReadbackOptions{}, "total"); err != nil || len(rows) != 0 {
		t.Fatalf("unowned total: %v %v", rows, err)
	}
	g.Snapshot = "different"
	if err := writeDisplayGraph(p.Dir, g); err != nil {
		t.Fatal(err)
	}
	if _, err := p.ReadStepRows(ReadbackOptions{}, "total"); err == nil {
		t.Fatal("accepted stale graph")
	}
	if err := os.WriteFile(graph, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	scalar := filepath.Join(dir, rungraph.FileName(want[0].Node)+scalarsFile)
	if err := os.Rename(scalar, scalar+".hidden"); err != nil {
		t.Fatal(err)
	}
	if rows, err := p.ReadStepRows(ReadbackOptions{}, "total"); err != nil || len(rows) != 0 {
		t.Fatalf("missing scalar: %v %v", rows, err)
	}
	if err := os.Rename(scalar+".hidden", scalar); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(graph); err != nil {
		t.Fatal(err)
	}
	check(ReadbackOptions{})
}
