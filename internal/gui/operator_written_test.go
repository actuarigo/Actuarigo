package gui

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A sensitivity's Scale or Add on a number its product leaves out is what
// the file holds, never a blank in its place (ACT-425): a fee of the default
// 0 + 5 was shown as 5, saved as ~ and run as 0. Every number that takes an
// operator, on every product that has it.
func TestOperatorWrittenOverAbsentKey(t *testing.T) {
	tried := 0
	var refused []string
	for _, p := range productIDs() {
		dir := filepath.Join(t.TempDir(), p)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		s := replayLineModel(t, dir)
		base, sens := filepath.Join(dir, p+".yaml"), filepath.Join(dir, "sens", p+"_replay.yaml")
		own := read(t, sens)
		for _, f := range assumptionFields {
			if !f.Operator || f.Group == "" || f.Kind != kindVNumber || !f.appliesTo(p) {
				continue
			}
			block, leaf := f.Group, strings.TrimPrefix(f.Key, f.Group+".")
			if leaf == f.Key || strings.Contains(leaf, ".") {
				continue
			}
			// The product has the block, the key left out of it.
			text := "format_version: 2\n"
			for i, k := range strings.Split(block, ".") {
				text += strings.Repeat("  ", i) + k + ":\n"
			}
			text += strings.Repeat("  ", strings.Count(block, ".")+1) + "{}\n"
			for _, op := range []fieldOp{{Op: "times", Operand: 0.5}, {Op: "plus", Operand: 1}} {
				if err := os.WriteFile(base, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(sens, []byte(own), 0o644); err != nil {
					t.Fatal(err)
				}
				d := &replayDoc{s: s, kind: docLiability, product: p, path: sens, base: base}
				req := reqFrom(d.open(t), p)
				req.Values = maps.Clone(req.Values)
				req.Values[f.Key] = nil // as the page sends a base's left out number
				req.Overrides = append(slices.Clone(req.Overrides), f.Key)
				req.Operators = map[string]fieldOp{f.Key: op}
				if f.Feature != "" {
					req.On = append(slices.Clone(req.On), f.Feature)
				}
				if out := apiSaveDoc(t, s, req); out["saved"] != true {
					// Refused: only for the value made, at this input.
					if got := joinedErrors(out); out["refused"] != true || !strings.Contains(got, "must be") && !strings.Contains(got, "is outside") {
						t.Errorf("%s, %s %s: not saved: %s", p, f.Key, op.text(), got)
					}
					refused = append(refused, p+" "+f.Key+" "+op.text())
					continue
				}
				tried++
				if got := read(t, sens); !strings.Contains(got, fmt.Sprintf("%s: %s", leaf, op.text())) {
					t.Errorf("%s, %s %s: saved, the file holds\n%s", p, f.Key, op.text(), got)
				}
				// The file reads back with the operator, not the base's blank.
				if again := d.open(t); again.Operators[f.Key] != op {
					t.Errorf("%s, %s %s: reopened as %v", p, f.Key, op.text(), again.Operators[f.Key])
				}
			}
		}
	}
	t.Logf("%d saved, %d refused: %s", tried, len(refused), strings.Join(refused, "; "))
	if tried < 40 {
		t.Errorf("only %d saves tried: the walk no longer reaches the numbers", tried)
	}
}

// A Scale over a base that holds the key blank (key: ~) is never refused as
// a rule with no value: the page sends the base's blank with the operator,
// and the save says the loader's own reason (ACT-425).
func TestOperatorOverBlankKeyNotBlamedOnARule(t *testing.T) {
	refused := 0
	for _, p := range productIDs() {
		dir := filepath.Join(t.TempDir(), p)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		s := replayLineModel(t, dir)
		base, sens := filepath.Join(dir, p+".yaml"), filepath.Join(dir, "sens", p+"_replay.yaml")
		own := read(t, sens)
		for _, f := range assumptionFields {
			if !f.Operator || !f.appliesTo(p) {
				continue
			}
			text := "format_version: 2\n"
			keys := strings.Split(f.Key, ".")
			for i, k := range keys {
				text += strings.Repeat("  ", i) + k + ":"
				if i == len(keys)-1 {
					text += " ~"
				}
				text += "\n"
			}
			if err := os.WriteFile(base, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(sens, []byte(own), 0o644); err != nil {
				t.Fatal(err)
			}
			d := &replayDoc{s: s, kind: docLiability, product: p, path: sens, base: base}
			req := reqFrom(d.open(t), p)
			req.Overrides = append(slices.Clone(req.Overrides), f.Key)
			req.Operators = map[string]fieldOp{f.Key: {Op: "times", Operand: 1.1}}
			out := apiSaveDoc(t, s, req)
			if out["ok"] != true {
				refused++
			}
			if got := joinedErrors(out); strings.Contains(got, "has no value; give it one") {
				t.Errorf("%s, %s: %s", p, f.Key, got)
			}
		}
	}
	if refused == 0 {
		t.Error("no operator over a blank key gave a reason: the walk no longer reaches them")
	}
}

// A block switched off in a sensitivity is off in its file, whatever
// operator the save still names inside it.
func TestSwitchedOffBlockWithAnOperator(t *testing.T) {
	tried := 0
	for _, p := range productIDs() {
		dir := filepath.Join(t.TempDir(), p)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		s := replayLineModel(t, dir)
		base, sens := filepath.Join(dir, p+".yaml"), filepath.Join(dir, "sens", p+"_replay.yaml")
		own := read(t, sens)
		for _, f := range assumptionFields {
			if !f.Operator || f.Group == "" || f.Feature == "" || f.Kind != kindVNumber || !f.appliesTo(p) || !strings.HasPrefix(f.Key, f.Group+".") {
				continue
			}
			if slices.ContainsFunc(assumptionFields, func(g assumptionField) bool { return g.Group == f.Group && g.Feature != f.Feature }) {
				continue // its block holds more than the feature
			}
			text := "format_version: 2\n"
			keys := strings.Split(f.Key, ".")
			for i, k := range keys {
				text += strings.Repeat("  ", i) + k + ":"
				if i == len(keys)-1 {
					text += " 1"
				}
				text += "\n"
			}
			for file, body := range map[string]string{base: text, sens: own} {
				if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			d := &replayDoc{s: s, kind: docLiability, product: p, path: sens, base: base}
			req := reqFrom(d.open(t), p)
			req.Values, req.Overrides = maps.Clone(req.Values), slices.Clone(req.Overrides)
			req.Operators = map[string]fieldOp{f.Key: {Op: "times", Operand: 0.5}}
			for _, g := range assumptionFields { // as the page switches it off
				if g.Feature == f.Feature && g.appliesTo(p) {
					req.Values[g.Key] = nil
					req.Overrides = append(req.Overrides, g.Key)
				}
			}
			req.On = slices.DeleteFunc(slices.Clone(req.On), func(x string) bool { return x == f.Feature })
			if out := apiSaveDoc(t, s, req); out["saved"] != true {
				t.Errorf("%s, %s: not saved: %s", p, f.Key, joinedErrors(out))
				continue
			}
			tried++
			if again := d.open(t); len(again.Operators) != 0 || slices.Contains(again.On, f.Feature) {
				t.Errorf("%s, %s: switched off, reopened on with %v:\n%s", p, f.Key, again.Operators, read(t, sens))
			}
		}
	}
	if tried < 20 {
		t.Errorf("only %d blocks tried", tried)
	}
}
