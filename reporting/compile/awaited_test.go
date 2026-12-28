package compile

import (
	"context"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// What the steps of an undecided gate say (whenGate): the test they wait
// for when it names its group and cause (Result.Awaited), and otherwise the
// gate itself, also when no test is undecided and a setting the when reads
// is unset (then nothing is named to wait for).
func TestUndecidedGateWords(t *testing.T) {
	const awaited = "the stochastic exclusion test of block wl, All Other, whose benefits are ceded in full"
	pass := true
	for _, c := range []struct {
		name, when string
		settings   map[string]any
		ok         *Result
		want       string
	}{
		{"the test names its cause", "not ok", nil, &Result{NotComputed: "not computed: x", Awaited: awaited}, "not computed: waits for " + awaited},
		{"the test names none", "not ok", nil, &Result{NotComputed: "not computed: x"}, "not computed: the gate not ok: ok is not computed, so the step is not run"},
		{"a setting unset", "setting.method == b and not ok", map[string]any{}, &Result{Bool: &pass}, "not computed: the gate setting.method == b and not ok:  is not computed, so the step is not run"},
	} {
		e, err := plan.ParseWhen(c.when)
		if err != nil {
			t.Fatal(err)
		}
		out, err := whenGate(e, c.settings, c.when, map[string][]string{"ok": {"ok"}}, nil)(context.Background(), rungraph.Inputs{"ok": c.ok})
		if err != nil {
			t.Fatal(err)
		}
		gate, _ := out.(rungraph.Gate)
		r, _ := gate.Undecided.(*Result)
		if r == nil || r.NotComputed != c.want {
			t.Errorf("%s: %+v, want %q", c.name, r, c.want)
		}
	}
}
