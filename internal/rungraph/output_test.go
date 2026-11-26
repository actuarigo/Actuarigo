package rungraph

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func hashOf(s string) store.Hash {
	sum := sha256.Sum256([]byte(s))
	return store.Hash(hex.EncodeToString(sum[:]))
}

func TestFileName(t *testing.T) {
	for id, want := range map[string]string{
		"ebs/base/block=deal7/scenario=3": "ebs__base__block-deal7__scenario-3",
		"lcf":                             "lcf",
		"a=b=c/d":                         "a-b-c__d",
	} {
		if got := FileName(id); got != want {
			t.Errorf("FileName(%q) = %q, want %q", id, got, want)
		}
	}
	for _, bad := range []string{"", ".hidden", "a\\b", "c:d"} {
		if _, err := fileBase(bad); err == nil {
			t.Errorf("fileBase(%q): no error", bad)
		}
	}
}

func sampleOutput(monthly string) *NodeOutput {
	return &NodeOutput{
		Key:    hashOf("node"),
		Engine: "v1.2.3",
		Scalars: []Scalar{
			{Name: "reserve", Level: "block", Owner: "deal7", Value: 1234567.8912345678},
			{Name: "bel", Level: "line", Owner: "fda", Value: 0.1 + 0.2, Scenario: 4, Provenance: []string{"line:fda:pv#4"}},
			{Name: "tiny", Level: "entity", Owner: "re", Value: -3.4e-300},
		},
		Notes:     []string{"Solve: on · 7 iterations · binding scenario 4", "quoted: \"x\", y"},
		Scenarios: &ScenarioTable{Columns: []string{"reserve", "ratio"}, Rows: []ScenarioRow{{Scenario: 1, Values: []float64{1.5, 0.3}}, {Scenario: 2, Values: []float64{-2, 1e20}}}},
		Monthly: MonthlyRef{Members: []string{"deal7", "deal8"}, Write: func(w io.Writer) error {
			_, err := io.WriteString(w, monthly)
			return err
		}},
	}
}

// Every tier reads back as written: scalars to the bit, scenarios, and the
// monthly file decompresses to exactly the bytes Write wrote.
func TestWriteOutputRoundTrip(t *testing.T) {
	dir := t.TempDir()
	monthly := strings.Repeat("group,month,net_cash_flow\nTOTAL,1,12.5\n", 1000)
	id := "ebs/base/block=deal7"
	o := sampleOutput(monthly)
	if err := WriteOutput(dir, id, o); err != nil {
		t.Fatal(err)
	}
	got, err := ReadScalars(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Key != o.Key || got.Engine != o.Engine || !reflect.DeepEqual(got.Scalars, o.Scalars) || !reflect.DeepEqual(got.Notes, o.Notes) {
		t.Errorf("scalars read back as %+v, wrote %+v", got, o)
	}
	if got.Monthly.LCF != "" || !slices.Equal(got.Monthly.Members, o.Monthly.Members) || got.Monthly.Write != nil {
		t.Errorf("monthly read back as %+v", got.Monthly)
	}
	sc, err := ReadScenarios(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(sc, o.Scenarios) {
		t.Errorf("scenarios read back as %+v, wrote %+v", sc, o.Scenarios)
	}
	r, err := OpenMonthly(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(r)
	r.Close()
	if err != nil || string(b) != monthly {
		t.Errorf("monthly decompressed to %d bytes (%v), wrote %d", len(b), err, len(monthly))
	}
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	want := []string{"ebs__base__block-deal7.monthly.csv.gz", "ebs__base__block-deal7.scalars.yaml", "ebs__base__block-deal7.scenarios.csv"}
	if !slices.Equal(names, want) {
		t.Errorf("results folder holds %v, want %v", names, want)
	}
	if tmp, _ := os.ReadDir(filepath.Join(dir, tmpFolder)); len(tmp) != 0 {
		t.Errorf("temp files left: %v", tmp)
	}
	head, _ := os.ReadFile(filepath.Join(dir, "ebs__base__block-deal7.scalars.yaml"))
	if !bytes.HasPrefix(head, []byte("format_version: 1\nnode: ebs/base/block=deal7\n")) {
		t.Errorf("scalars file starts %q", head[:min(60, len(head))])
	}
	if _, err := ReadScalars(dir, "other"); err == nil {
		t.Error("ReadScalars of a node with no file: no error")
	}
}

// A writer stopped after the scalars (a crash) leaves a readable scalars
// file and nothing after it: no scenarios file, no monthly file, no partial
// file, and no stale later file from an earlier write of the node.
func TestWriteOutputStopsAfterScalars(t *testing.T) {
	dir := t.TempDir()
	id := "plan/reserve"
	if err := WriteOutput(dir, id, sampleOutput("old\n")); err != nil {
		t.Fatal(err)
	}
	crash := errors.New("killed")
	afterFile = func(path string) error {
		if strings.HasSuffix(path, scalarsSuffix) {
			return crash
		}
		return nil
	}
	defer func() { afterFile = nil }()
	o := sampleOutput("new\n")
	o.Scalars[0].Value = 99
	if err := WriteOutput(dir, id, o); !errors.Is(err, crash) {
		t.Fatalf("WriteOutput = %v, want the injected stop", err)
	}
	got, err := ReadScalars(dir, id)
	if err != nil || got.Scalars[0].Value != 99 {
		t.Fatalf("scalars after the stop: %+v, %v", got, err)
	}
	for _, s := range []string{scenariosSuffix, monthlySuffix} {
		if _, err := os.Stat(filepath.Join(dir, FileName(id)+s)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s exists after a stop at the scalars (%v)", s, err)
		}
	}
	if sc, err := ReadScenarios(dir, id); sc != nil || err != nil {
		t.Errorf("ReadScenarios = %v, %v; want none", sc, err)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".tmp") {
			t.Errorf("partial file %s", e.Name())
		}
	}

	// Stopped inside the monthly write (Write fails): no monthly file,
	// no temp file.
	afterFile = nil
	o.Monthly.Write = func(w io.Writer) error { io.WriteString(w, "half"); return crash }
	if err := WriteOutput(dir, id, o); !errors.Is(err, crash) {
		t.Fatalf("WriteOutput = %v, want the monthly writer's error", err)
	}
	if _, err := os.Stat(filepath.Join(dir, FileName(id)+monthlySuffix)); !errors.Is(err, os.ErrNotExist) {
		t.Error("a monthly file exists after its writer failed")
	}
	if tmp, _ := os.ReadDir(filepath.Join(dir, tmpFolder)); len(tmp) != 0 {
		t.Errorf("temp files left: %v", tmp)
	}
}

// A node whose monthly output is an LCF entry writes no copy: its scalars
// name the key, which reads back and opens the same bytes from the store.
func TestMonthlyRefLCFRoundTrip(t *testing.T) {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	entry := "an LCF entry's bytes"
	h, _, err := st.Put(strings.NewReader(entry))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := WriteOutput(dir, "base/lcf", &NodeOutput{Key: hashOf("k"), Monthly: MonthlyRef{LCF: h, Members: []string{"fda"}}}); err != nil {
		t.Fatal(err)
	}
	got, err := ReadScalars(dir, "base/lcf")
	if err != nil {
		t.Fatal(err)
	}
	if got.Monthly.LCF != h {
		t.Fatalf("monthly LCF read back as %q, wrote %q", got.Monthly.LCF, h)
	}
	r, err := st.Open(got.Monthly.LCF)
	if err != nil {
		t.Fatal(err)
	}
	b, err := io.ReadAll(r)
	r.Close()
	if err != nil || string(b) != entry {
		t.Errorf("the store opened %q (%v)", b, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "base__lcf"+monthlySuffix)); !errors.Is(err, os.ErrNotExist) {
		t.Error("a monthly file was written for an LCF reference")
	}
	if err := WriteOutput(dir, "both", &NodeOutput{Monthly: MonthlyRef{LCF: h, Write: func(io.Writer) error { return nil }}}); err == nil {
		t.Error("an LCF reference and a monthly writer together: no error")
	}
}

func TestWriteOutputRejects(t *testing.T) {
	dir := t.TempDir()
	for name, o := range map[string]*NodeOutput{
		"NaN scalar":   {Scalars: []Scalar{{Name: "r", Value: math.NaN()}}},
		"Inf scenario": {Scenarios: &ScenarioTable{Columns: []string{"r"}, Rows: []ScenarioRow{{Scenario: 1, Values: []float64{math.Inf(1)}}}}},
		"short row":    {Scenarios: &ScenarioTable{Columns: []string{"r", "s"}, Rows: []ScenarioRow{{Scenario: 1, Values: []float64{1}}}}},
		"dup column":   {Scenarios: &ScenarioTable{Columns: []string{"r", "r"}}},
		"bad key":      {Key: "XYZ"},
		"too many":     {Scenarios: &ScenarioTable{Columns: []string{"r"}, Rows: make([]ScenarioRow, 10_001)}},
	} {
		if err := WriteOutput(dir, "n", o); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("a rejected output wrote %v", entries)
	}
}

func TestNamedScenarioOutput(t *testing.T) {
	dir := t.TempDir()
	table := &ScenarioTable{Named: true, Note: yamlx.UnvettedNote, Columns: []string{"required_starting_assets", "binding"}, Rows: []ScenarioRow{{Scenario: 1, Name: "base, quoted", Values: []float64{123.456, 1}}, {Scenario: 2, Name: "down", Values: []float64{100, 0}}}}
	if err := WriteOutput(dir, "basis/solve", &NodeOutput{Scenarios: table}); err != nil {
		t.Fatal(err)
	}
	got, err := ReadScenarios(dir, "basis/solve")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Named || got.Note != table.Note || len(got.Rows) != 2 || got.Rows[0].Name != table.Rows[0].Name || got.Rows[0].Values[0] != 123.456 || got.Rows[1].Values[1] != 0 {
		t.Fatalf("round trip %+v", got)
	}
	raw, err := os.ReadFile(filepath.Join(dir, FileName("basis/solve"), "scenarios.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(table.Note)) {
		t.Fatal("CSV notice missing")
	}
}

func TestLegacyUnnamedScenarioBytes(t *testing.T) {
	dir := t.TempDir()
	if err := WriteOutput(dir, "old/node", sampleOutput("")); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, FileName("old/node")+".scenarios.csv"))
	if err != nil {
		t.Fatal(err)
	}
	const before = "scenario,reserve,ratio\n1,1.5,0.3\n2,-2,1e+20\n"
	if string(raw) != before {
		t.Fatalf("legacy unnamed CSV bytes moved: %q", raw)
	}
}

func TestLegacyNumericNameColumn(t *testing.T) {
	dir := t.TempDir()
	out := &NodeOutput{Scenarios: &ScenarioTable{Columns: []string{"name"}, Rows: []ScenarioRow{{Scenario: 1, Values: []float64{12.5}}}}}
	if err := WriteOutput(dir, "legacy", out); err != nil {
		t.Fatal(err)
	}
	got, err := ReadScenarios(dir, "legacy")
	if err != nil || got.Named || got.Rows[0].Values[0] != 12.5 {
		t.Fatalf("legacy numeric name column changed: %+v %v", got, err)
	}
}
