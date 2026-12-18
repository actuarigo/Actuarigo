package compile

import (
	"context"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

const selectorPlan = `format_version: 1
regime: members
settings:
  - {name: shock, kind: number}
steps:
  - {id: a, kind: derived, fn: scale, args: {by: 4}}
  - {id: b, kind: derived, fn: scale, args: {by: 4}}
  - {id: x, kind: derived, fn: scale, args: {by: 10}}
  - {id: y, kind: derived, fn: scale, args: {by: 20}}
  - {id: floored, kind: derived, fn: difference, of: [a,b], args: {floor: 0}}
  - {id: scaled, kind: derived, fn: scale, of: [x], args: {by: 2, divide_by: setting.shock}}
  - {id: selected, kind: derived, fn: select_max, of: [a,b], args: {take: [x,y]}}
`

func TestLapseBuiltins(t *testing.T) {
	for _, tc := range []struct {
		name        string
		a           string
		floor, want float64
	}{{"below", "2", 0, 0}, {"at", "4", 0, 0}, {"above", "7", 0, 3}, {"negative floor", "2", -1, -1}} {
		t.Run(tc.name, func(t *testing.T) {
			text := strings.Replace(selectorPlan, "by: 4}", "by: "+tc.a+"}", 1)
			if tc.floor < 0 {
				text = strings.Replace(text, "floor: 0", "floor: -1", 1)
			}
			graph, req, err := memberGraph(t, text, map[string]any{"shock": 2})
			if err != nil || !req.Empty() {
				t.Fatalf("%v %v", err, req.Sentences())
			}
			out := memberValues(t, graph)
			if out["members/floored"].Scalars[0].Value != tc.want {
				t.Fatal(out["members/floored"])
			}
			if out["members/scaled"].Scalars[0].Value != 10 {
				t.Fatal(out["members/scaled"])
			}
		})
	}
	t.Run("missing plain floor is a typed requirement", func(t *testing.T) {
		text := strings.Replace(selectorPlan, "kind: number}", "kind: number}\n  - {name: minimum, kind: number}", 1)
		text = strings.Replace(text, "floor: 0", "floor: setting.minimum", 1)
		text = strings.Replace(text, "by: 4}", "by: 2}", 1)
		g, req, err := memberGraph(t, text, map[string]any{"shock": 2})
		if err != nil || len(req.Inputs) != 1 {
			t.Fatalf("%v %+v", err, req)
		}
		input := req.Inputs[0]
		if input.Kind != "setting" || input.Ref != "minimum" || !strings.Contains(input.What, "floor minimum") {
			t.Fatalf("floor source %+v", input)
		}
		if value := memberValues(t, g)["members/floored"]; value.NotComputed == "" {
			t.Fatalf("missing floor silently computed unfloored value: %+v", value)
		}
		// Omitting the argument retains the legacy arithmetic, even with the
		// unrelated setting still absent: 2 - 4 is -2, not an implicit zero floor.
		text = strings.Replace(text, ", args: {floor: setting.minimum}", "", 1)
		g, req, err = memberGraph(t, text, map[string]any{"shock": 2})
		if err != nil || !req.Empty() {
			t.Fatalf("legacy difference %v %v", err, req.Sentences())
		}
		if value := memberValues(t, g)["members/floored"]; value.NotComputed != "" || value.Scalars[0].Value != -2 {
			t.Fatalf("legacy difference changed %+v", value)
		}
	})

	t.Run("tie keeps first", func(t *testing.T) {
		g, req, err := memberGraph(t, selectorPlan, map[string]any{"shock": 2})
		if err != nil || !req.Empty() {
			t.Fatalf("%v %v", err, req.Sentences())
		}
		v := memberValues(t, g)["members/selected"]
		if v.Scalars[0].Value != 10 || !strings.Contains(strings.Join(v.Notes, " "), "x") {
			t.Fatal(v)
		}
	})
	// A divide_by setting of zero switches that direction off (ACT-10
	// group 29): zero, with a note, and no requirement.
	t.Run("zero divisor switches the direction off", func(t *testing.T) {
		g, req, err := memberGraph(t, selectorPlan, map[string]any{"shock": 0})
		if err != nil || !req.Empty() {
			t.Fatalf("%v %v", err, req.Sentences())
		}
		scaled := memberValues(t, g)["members/scaled"]
		if scaled.NotComputed != "" || len(scaled.Scalars) != 1 || scaled.Scalars[0].Value != 0 ||
			len(scaled.Notes) != 1 || !strings.HasPrefix(scaled.Notes[0], DirectionOffNotePrefix) {
			t.Fatalf("scaled %+v", scaled)
		}
	})
	t.Run("missing take propagates", func(t *testing.T) {
		text := strings.Replace(selectorPlan, "by: 20", "by: setting.shock", 1)
		g, _, err := memberGraph(t, text, nil)
		if err != nil {
			t.Fatal(err)
		}
		out, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		value, _ := out.Output("members/selected")
		if value.(*Result).NotComputed == "" {
			t.Fatal("missing nonbinding take ignored")
		}
	})
	t.Run("ranking precedes scaling", func(t *testing.T) {
		text := strings.Replace(selectorPlan, "by: 4}", "by: 5}", 1)
		g, req, err := memberGraph(t, text, map[string]any{"shock": 2})
		if err != nil || !req.Empty() {
			t.Fatalf("%v %v", err, req.Sentences())
		}
		value := memberValues(t, g)["members/selected"]
		if value.Scalars[0].Value != 10 {
			t.Fatal(value)
		}
	})
	for _, take := range []string{"[]", "[x]"} {
		t.Run("invalid take "+take, func(t *testing.T) {
			text := strings.Replace(selectorPlan, "[x,y]", take, 1)
			g, req, err := memberGraph(t, text, map[string]any{"shock": 2})
			if err != nil || req.Empty() {
				t.Fatalf("%v %v", err, req.Sentences())
			}
			if memberValues(t, g)["members/selected"].NotComputed == "" {
				t.Fatal("invalid pair computed")
			}
		})
	}

	for _, tc := range []struct{ name, old, new string }{{"unknown take", "take: [x,y]", "take: [x,unknown]"}, {"take cycle", "take: [x,y]", "take: [x,selected]"}} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := plan.LoadWith(write(t, t.TempDir(), "plan.yaml", strings.Replace(selectorPlan, tc.old, tc.new, 1)), registry(t))
			if err == nil {
				t.Fatal("invalid dependency accepted")
			}
		})
	}
}
