package compile

import (
	"context"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

const memberPlan = `format_version: 1
regime: members
settings:
  - {name: amount, kind: number, per: block}
  - {name: ecr, kind: number, per: entity}
steps:
  - {id: value, kind: derived, per: block, fn: scale, args: {by: setting.amount}}
  - {id: entity_value, kind: derived, per: block, fn: scale, args: {by: setting.ecr}}
`

func memberGraph(t *testing.T, text string, settings map[string]any) (*rungraph.Graph, Requirements, error) {
	t.Helper()
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", text))
	return Compile(reporting.Setup{Settings: map[string]map[string]any{p.Regime: settings}}, []*plan.Plan{p}, fixture(t), Inputs{})
}

func memberValues(t *testing.T, g *rungraph.Graph) map[string]*Result {
	t.Helper()
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]*Result{}
	for _, n := range rep.Nodes {
		v, ok := rep.Output(n.ID)
		if !ok {
			t.Fatalf("no output for %s: %+v", n.ID, n)
		}
		r, ok := v.(*Result)
		if !ok {
			t.Fatalf("%s: %T", n.ID, v)
		}
		out[n.ID] = r
	}
	return out
}

// A plan's own setting may carry a default (EB1a): a basis or member the
// setup gives no value reads it; a value the setup gives wins, the setup's
// own default: too.
func TestPlanSettingDefault(t *testing.T) {
	text := strings.Replace(memberPlan, "{name: amount, kind: number, per: block}", "{name: amount, kind: number, per: block, default: 3}", 1)
	for _, tc := range []struct {
		name     string
		amount   any
		trad, wl float64
	}{
		{"absent", nil, 3, 3},
		{"one member", map[string]any{"blocks": map[string]any{"trad": 9}}, 9, 3},
		{"the setup's default", map[string]any{"default": 5, "blocks": map[string]any{"trad": 9}}, 9, 5},
		{"bare", 7, 7, 7},
		// A blank written in the setup runs at the default (kickback 1).
		{"written blank", "blank", 3, 3},
		{"written empty", "", 3, 3},
		{"blank member", map[string]any{"blocks": map[string]any{"trad": nil, "wl": 4}}, 3, 4},
		{"blank setup default", map[string]any{"default": nil, "blocks": map[string]any{"trad": 9}}, 9, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			settings := map[string]any{"ecr": 17}
			if tc.amount == "blank" {
				settings["amount"] = nil
			} else if tc.amount != nil {
				settings["amount"] = tc.amount
			}
			g, req, err := memberGraph(t, text, settings)
			if err != nil || !req.Empty() {
				t.Fatalf("compile: %v %v", err, req.Sentences())
			}
			values := memberValues(t, g)
			for owner, want := range map[string]float64{"trad": tc.trad, "wl": tc.wl} {
				if r := values["members/value/block="+owner]; r.NotComputed != "" || len(r.Scalars) != 1 || r.Scalars[0].Value != want {
					t.Errorf("%s: %+v, want %g", owner, r, want)
				}
			}
		})
	}
	bad := strings.Replace(memberPlan, "{name: amount, kind: number, per: block}", "{name: amount, kind: number, per: block, default: {blocks: {trad: 1}}}", 1)
	if _, err := plan.LoadWith(write(t, t.TempDir(), "plan.yaml", bad), registry(t)); err == nil || !strings.Contains(err.Error(), "default is one value") {
		t.Fatalf("a member-map default accepted: %v", err)
	}
	wrong := strings.Replace(memberPlan, "{name: amount, kind: number, per: block}", "{name: amount, kind: number, per: block, default: many}", 1)
	if _, _, err := memberGraph(t, wrong, map[string]any{"ecr": 17}); err == nil || !strings.Contains(err.Error(), "default") {
		t.Fatalf("a default of the wrong kind accepted: %v", err)
	}
}

func TestMemberSettings(t *testing.T) {
	t.Run("invalid declaration", func(t *testing.T) {
		text := strings.Replace(memberPlan, "kind: number, per: block", "kind: number, per: stress", 1)
		_, err := plan.LoadWith(write(t, t.TempDir(), "plan.yaml", text), registry(t))
		if err == nil || !strings.Contains(err.Error(), "not block, entity or line") {
			t.Fatalf("%v", err)
		}
	})
	t.Run("map requires per declaration", func(t *testing.T) {
		text := strings.Replace(memberPlan, "kind: number, per: block", "kind: number", 1)
		_, _, err := memberGraph(t, text, map[string]any{"amount": map[string]any{"blocks": map[string]any{"trad": 1}}})
		if err == nil || !strings.Contains(err.Error(), "declared per:") {
			t.Fatalf("%v", err)
		}
	})
	for _, tc := range []struct {
		name     string
		amount   any
		trad, wl float64
	}{
		{"bare", 5, 5, 5},
		{"default", map[string]any{"default": 5, "blocks": map[string]any{"trad": 9}}, 9, 5},
		{"members", map[string]any{"blocks": map[string]any{"trad": 9, "wl": 4}}, 9, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g, req, err := memberGraph(t, memberPlan, map[string]any{"amount": tc.amount, "ecr": map[string]any{"entities": map[string]any{"re_bm": 17}}})
			if err != nil || !req.Empty() {
				t.Fatalf("compile: %v %v", err, req.Sentences())
			}
			values := memberValues(t, g)
			for owner, want := range map[string]float64{"trad": tc.trad, "wl": tc.wl} {
				r := values["members/value/block="+owner]
				if r.NotComputed != "" || len(r.Scalars) != 1 || r.Scalars[0].Value != want || r.Scalars[0].Owner != owner {
					t.Errorf("%s: %+v", owner, r)
				}
				if got := values["members/entity_value/block="+owner].Scalars[0].Value; got != 17 {
					t.Errorf("entity setting via block %s: %g", owner, got)
				}
			}
		})
	}
	t.Run("unknown member", func(t *testing.T) {
		_, _, err := memberGraph(t, memberPlan, map[string]any{"amount": map[string]any{"blocks": map[string]any{"unknown": 1}}})
		if err == nil || !strings.Contains(err.Error(), "unknown block \"unknown\"") {
			t.Fatalf("%v", err)
		}
	})
	t.Run("missing only this member", func(t *testing.T) {
		g, req, err := memberGraph(t, memberPlan, map[string]any{"amount": map[string]any{"blocks": map[string]any{"trad": 8}}, "ecr": 17})
		if err != nil {
			t.Fatal(err)
		}
		if len(req.Inputs) != 1 || len(req.Inputs[0].Nodes) != 1 || req.Inputs[0].Nodes[0] != "members/value/block=wl" || !strings.Contains(req.Inputs[0].What, "amount is not set for block wl") {
			t.Fatalf("%+v", req)
		}
		values := memberValues(t, g)
		if values["members/value/block=trad"].Scalars[0].Value != 8 || values["members/value/block=wl"].NotComputed == "" {
			t.Fatal(values)
		}
	})
	t.Run("above declared level", func(t *testing.T) {
		text := strings.Replace(memberPlan, "id: value, kind: derived, per: block", "id: value, kind: derived, per: entity", 1)
		_, req, err := memberGraph(t, text, map[string]any{"amount": 8, "ecr": 17})
		if err != nil || len(req.Inputs) != 1 || !strings.Contains(req.Inputs[0].What, "per-block setting amount above its member level") {
			t.Fatalf("%v %v", err, req.Sentences())
		}
	})
	t.Run("invalid envelope and member values", func(t *testing.T) {
		for _, value := range []any{map[string]any{"entities": map[string]any{"re_bm": 1}}, map[string]any{"per": "block"}, map[string]any{"blocks": map[string]any{"trad": "not a number"}}, map[string]any{"default": "bad"}} {
			if _, _, err := memberGraph(t, memberPlan, map[string]any{"amount": value}); err == nil {
				t.Errorf("accepted %v", value)
			}
		}
	})
}

const memberWhenPlan = `format_version: 1
regime: members
settings:
  - {name: method, kind: choice, per: block, values: [sba, standard]}
steps:
  - {id: sba, kind: derived, per: block, fn: scale, args: {by: 10}, when: "setting.method == sba"}
  - {id: standard, kind: derived, per: block, fn: scale, args: {by: 20}, when: "setting.method == standard"}
  - {id: total, kind: compose, per: entity, fn: sum, level: entity, of: [sba, standard]}
  - {id: sba_total, kind: compose, per: entity, fn: sum, level: entity, of: [sba]}
`

func TestWhenPerMember(t *testing.T) {
	g, req, err := memberGraph(t, memberWhenPlan, map[string]any{"method": map[string]any{"default": "standard", "blocks": map[string]any{"trad": "sba"}}})
	if err != nil || !req.Empty() {
		t.Fatalf("%v %v", err, req.Sentences())
	}
	values := memberValues(t, g)
	if values["members/sba/block=wl"] != nil || values["members/standard/block=trad"] != nil {
		t.Fatal("false member gates emitted nodes")
	}
	if got := values["members/total/entity=re_bm"].Scalars[0].Value; got != 30 {
		t.Errorf("total %g", got)
	}
	g, req, err = memberGraph(t, memberWhenPlan, map[string]any{"method": "standard"})
	if err != nil || !req.Empty() {
		t.Fatalf("%v %v", err, req.Sentences())
	}
	r := memberValues(t, g)["members/sba_total/entity=re_bm"]
	if r.NotComputed != "" || len(r.Scalars) != 1 || r.Scalars[0].Value != 0 || len(r.Notes) == 0 {
		t.Fatalf("all members gated: %+v", r)
	}
}

func TestWhenPerMemberBeforeBodySettings(t *testing.T) {
	text := strings.Replace(memberWhenPlan, "steps:", "  - {name: sigma, kind: number, per: block}\nsteps:", 1)
	text = strings.Replace(text, "args: {by: 10}", "args: {by: setting.sigma}", 1)
	g, req, err := memberGraph(t, text, map[string]any{
		"method": map[string]any{"default": "standard", "blocks": map[string]any{"trad": "sba"}},
		"sigma":  map[string]any{"blocks": map[string]any{"trad": 10}},
	})
	if err != nil || !req.Empty() {
		t.Fatalf("a false member gate required body settings: %v %v", err, req.Sentences())
	}
	if got := memberValues(t, g)["members/total/entity=re_bm"].Scalars[0].Value; got != 30 {
		t.Errorf("total %g", got)
	}
	_, req, err = memberGraph(t, text, map[string]any{"method": map[string]any{"blocks": map[string]any{"trad": "sba"}}, "sigma": 10})
	if err != nil || len(req.Inputs) != 2 {
		t.Fatalf("missing gate setting: %v %v", err, req.Sentences())
	}
}

func TestWhenPerMemberBeforeRunInputs(t *testing.T) {
	text := `format_version: 1
regime: members
settings:
  - {name: method, kind: choice, per: block, values: [sba, standard]}
steps:
  - {id: sba, kind: run, per: block, scenarios: market.missing, when: "setting.method == sba"}
  - {id: total, kind: compose, per: entity, fn: sum, level: entity, of: [sba]}
`
	g, req, err := memberGraph(t, text, map[string]any{"method": "standard"})
	if err != nil || !req.Empty() {
		t.Fatalf("inactive branch required run inputs: %v %v", err, req.Sentences())
	}
	r := memberValues(t, g)["members/total/entity=re_bm"]
	if r.NotComputed != "" || len(r.Scalars) != 1 || r.Scalars[0].Value != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestWhenPerMemberWithDynamicGate(t *testing.T) {
	text := strings.Replace(memberWhenPlan, "steps:", "steps:\n  - {id: yes, kind: derived, fn: scale, args: {by: 1}}\n  - {id: enabled, kind: derived, of: [yes], fn: gate, args: {op: '>', than: 0}}", 1)
	text = strings.ReplaceAll(text, "setting.method == sba", "setting.method == sba and enabled")
	text = strings.Replace(text, "steps:", "  - {name: sigma, kind: number, per: block}\nsteps:", 1)
	text = strings.Replace(text, "args: {by: 10}", "args: {by: setting.sigma}", 1)
	g, req, err := memberGraph(t, text, map[string]any{"method": map[string]any{"default": "standard", "blocks": map[string]any{"trad": "sba"}}, "sigma": map[string]any{"blocks": map[string]any{"trad": 10}}})
	if err != nil || !req.Empty() {
		t.Fatalf("%v %v", err, req.Sentences())
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := rep.Output("members/sba/block=wl"); exists {
		t.Error("statically false mixed gate retained its member")
	}
	for member, want := range map[string]bool{"trad": true} {
		v, exists := rep.Output("members/sba/block=" + member + "/gate")
		gate, ok := v.(rungraph.Gate)
		if !exists || !ok || gate.Open != want {
			t.Errorf("%s gate: %T %+v", member, v, v)
		}
	}
}

func TestWhenPerMemberKnownTrueBypassesDynamicGate(t *testing.T) {
	text := strings.Replace(memberWhenPlan, "steps:", "steps:\n  - {id: no, kind: derived, fn: scale, args: {by: 0}}\n  - {id: enabled, kind: derived, of: [no], fn: gate, args: {op: '>', than: 0}}", 1)
	text = strings.Replace(text, "setting.method == sba", "setting.method == sba or enabled", 1)
	g, req, err := memberGraph(t, text, map[string]any{"method": "sba"})
	if err != nil || !req.Empty() {
		t.Fatalf("%v %v", err, req.Sentences())
	}
	for _, n := range g.Nodes() {
		if strings.Contains(n.ID, "/gate") {
			t.Errorf("known true member kept dynamic gate %s", n.ID)
		}
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := rep.Output("members/total/entity=re_bm")
	if r, ok := v.(*Result); !ok || r.NotComputed != "" || r.Scalars[0].Value != 20 {
		t.Fatalf("known true OR: %+v", v)
	}
}

func TestWhenPerMemberCacheCannotBypassClosedGate(t *testing.T) {
	m, reg := fixture(t), registry(t)
	text := strings.Replace(memberWhenPlan, "steps:", "steps:\n  - {id: no, kind: derived, fn: scale, args: {by: 0}}\n  - {id: enabled, kind: derived, of: [no], fn: gate, args: {op: '>', than: 0}}", 1)
	text = strings.Replace(text, "setting.method == sba", "setting.method == sba and enabled", 1)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", text))
	setup := reporting.Setup{Settings: map[string]map[string]any{"members": {"method": "sba"}}}
	g, req, err := Compile(setup, []*plan.Plan{p}, m, Inputs{})
	if err != nil || !req.Empty() {
		t.Fatalf("%v %v", err, req.Sentences())
	}
	cache := mapCache{}
	for _, n := range g.Nodes() {
		if strings.HasPrefix(n.ID, "members/sba/block=") && !strings.HasSuffix(n.ID, "/gate") {
			cache[n.Key] = &Result{}
		}
	}
	g, req, err = Compile(setup, []*plan.Plan{p}, m, Inputs{Cache: cache})
	if err != nil || !req.Empty() {
		t.Fatalf("%v %v", err, req.Sentences())
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, member := range []string{"trad", "wl"} {
		n, _ := rep.Node("members/sba/block=" + member)
		if n.State != rungraph.NotNeeded {
			t.Errorf("closed gate served cached %s: %s", member, n.State)
		}
	}
}

func TestMemberSettingsKeys(t *testing.T) {
	m, reg := fixture(t), registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", memberPlan))
	compile := func(trad float64) map[string]store.Hash {
		g, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"members": {"amount": map[string]any{"default": 4, "blocks": map[string]any{"trad": trad}}, "ecr": 17}}}, []*plan.Plan{p}, m, Inputs{})
		if err != nil || !req.Empty() {
			t.Fatalf("%v %v", err, req.Sentences())
		}
		keys := map[string]store.Hash{}
		for _, n := range g.Nodes() {
			keys[n.ID] = n.Key
		}
		return keys
	}
	a, b := compile(8), compile(9)
	for id, key := range a {
		if id == "members/value/block=trad" {
			if key == "" || key == b[id] {
				t.Errorf("changed member key %q", key)
			}
		} else if key != b[id] {
			t.Errorf("unrelated %s key moved", id)
		}
	}
}

func TestMemberSettingsKeysAcrossRungs(t *testing.T) {
	m, reg := fixture(t), registry(t)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", memberPlan))
	setup := reporting.Setup{Settings: map[string]map[string]any{"members": {"amount": map[string]any{"default": 4, "blocks": map[string]any{"trad": 8}}, "ecr": 17}}}
	g := &rungraph.Graph{}
	for _, prefix := range []string{"aoc/members/opening/", "aoc/members/closing/"} {
		req, err := CompileInto(g, prefix, setup, []*plan.Plan{p}, m, Inputs{})
		if err != nil || !req.Empty() {
			t.Fatalf("%s: %v %v", prefix, err, req.Sentences())
		}
	}
	if len(g.Nodes()) != 4 || len(g.Aliases()) != 4 {
		t.Fatalf("identical member computations did not deduplicate across rungs: %d nodes, %v", len(g.Nodes()), g.Aliases())
	}
}

func TestMemberSettingsKeysIncludeUnkeyedInputs(t *testing.T) {
	m, reg := fixture(t), registry(t)
	text := strings.Replace(memberPlan, "steps:", "  - {name: base_amount, kind: number}\nsteps:\n  - {id: base, kind: derived, fn: scale, args: {by: setting.base_amount}}", 1)
	text = strings.Replace(text, "id: value, kind: derived, per: block", "id: value, kind: derived, per: block, of: [base]", 1)
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", text))
	key := func(amount float64) store.Hash {
		g, req, err := Compile(reporting.Setup{Settings: map[string]map[string]any{"members": {"amount": 2, "ecr": 17, "base_amount": amount}}}, []*plan.Plan{p}, m, Inputs{})
		if err != nil || !req.Empty() {
			t.Fatalf("%v %v", err, req.Sentences())
		}
		for _, n := range g.Nodes() {
			if n.ID == "members/value/block=trad" {
				return n.Key
			}
		}
		t.Fatal("member not emitted")
		return ""
	}
	if a, b := key(3), key(4); a == "" || a == b {
		t.Fatalf("unkeyed input change did not invalidate member: %s %s", a, b)
	}
}

func TestPlainSettingsGraphUnchanged(t *testing.T) {
	m, reg := fixture(t), registry(t)
	text := strings.ReplaceAll(memberPlan, ", per: block}", "}")
	text = strings.ReplaceAll(text, ", per: entity}", "}")
	p := load(t, reg, write(t, t.TempDir(), "plan.yaml", text))
	setup := reporting.Setup{Settings: map[string]map[string]any{"members": {"amount": 5, "ecr": 17}}}
	g, req, err := Compile(setup, []*plan.Plan{p}, m, Inputs{})
	if err != nil || !req.Empty() {
		t.Fatalf("%v %v", err, req.Sentences())
	}
	// The old graph's derived nodes were unkeyed, with no dependencies.
	want := hashText("members/entity_value/block=trad  ", "members/entity_value/block=wl  ", "members/value/block=trad  ", "members/value/block=wl  ")
	if got := GraphHash(g); got != want {
		t.Fatalf("plain settings graph moved: %s != %s", got, want)
	}
}
