package compile

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestSetupEntityScope(t *testing.T) {
	model := fixture(t)
	st := model.Structure()
	other := st.Entities[0]
	other.Name = "other"
	st.Entities = append(st.Entities, other)
	st.Blocks[1].Entity = "other"
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: scoped
steps:
 - {id: value, kind: derived, per: block, fn: scale, args: {by: 7}}
 - {id: total, kind: compose, per: entity, fn: sum, level: entity, of: [value]}
`))
	bare, _, err := Compile(reporting.Setup{}, []*plan.Plan{p}, model, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	inherited, _, err := Compile(reporting.Setup{Scope: map[string]reporting.BasisScope{"scoped": {}}}, []*plan.Plan{p}, model, Inputs{})
	if err != nil {
		t.Fatal(err)
	}
	if GraphHash(bare) != GraphHash(inherited) {
		t.Fatal("absent entity scope changed graph")
	}
	for _, tc := range []struct{ name, block string }{{st.Entities[0].Name, "trad"}, {"other", "wl"}} {
		t.Run(tc.name, func(t *testing.T) {
			g, req, err := Compile(reporting.Setup{Scope: map[string]reporting.BasisScope{"scoped": {Entities: []string{tc.name}}}}, []*plan.Plan{p}, model, Inputs{})
			if err != nil || !req.Empty() {
				t.Fatalf("%v %v", err, req.Sentences())
			}
			ids := []string{}
			for _, n := range g.Nodes() {
				ids = append(ids, n.ID)
				if strings.Contains(n.ID, "block=") && !strings.Contains(n.ID, "block="+tc.block) {
					t.Fatalf("out-of-scope block %s", n.ID)
				}
				if strings.Contains(n.ID, "entity=") && !strings.Contains(n.ID, "entity="+tc.name) {
					t.Fatalf("out-of-scope entity %s", n.ID)
				}
			}
			if len(ids) != 2 {
				t.Fatalf("scope graph %v", ids)
			}
			values := memberValues(t, g)
			if len(values) != 2 {
				t.Fatal(values)
			}
		})
	}
	empty, req, err := Compile(reporting.Setup{Scope: map[string]reporting.BasisScope{"scoped": {Entities: []string{}}}}, []*plan.Plan{p}, model, Inputs{})
	if err != nil || !req.Empty() || len(empty.Nodes()) != 0 {
		t.Fatalf("empty: %v %v %v", err, req.Sentences(), empty)
	}
	for _, sc := range []map[string]reporting.BasisScope{{"scoped": {Entities: []string{"unknown"}}}, {"unknown": {}}} {
		if _, _, err := Compile(reporting.Setup{Scope: sc}, []*plan.Plan{p}, model, Inputs{}); err == nil || !strings.Contains(err.Error(), "unknown") {
			t.Fatalf("scope accepted %v: %v", sc, err)
		}
	}
}

func TestEffectiveSettingsReadback(t *testing.T) {
	model := fixture(t)
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", memberPlan))
	setup := reporting.Setup{Settings: map[string]map[string]any{"members": {"amount": map[string]any{"default": 3, "blocks": map[string]any{"wl": 8}}, "ecr": map[string]any{"entities": map[string]any{"re_bm": 11}}}}}
	values, err := EffectiveSettings(setup, p, model)
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, v := range values {
		if v.Declaration.Name == "amount" {
			found[v.Member] = true
			want := 3
			if v.Member == "block=wl" {
				want = 8
			}
			if !v.Set || v.Value != want || v.Requirement != "" {
				t.Fatalf("effective: %+v", v)
			}
		}
		if v.Declaration.Name == SettingCollarEarnedBaseShare && (!v.Set || v.Value != v.Declaration.Default) {
			t.Fatalf("registered default lost: %+v", v)
		}
	}
	if len(found) != 2 {
		t.Fatal(found)
	}
	setup.Settings["members"]["amount"] = map[string]any{"blocks": map[string]any{"wl": 8}}
	values, err = EffectiveSettings(setup, p, model)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range values {
		if v.Declaration.Name == "amount" && v.Member == "block=trad" && (v.Set || v.Requirement == "") {
			t.Fatalf("missing value silently computed: %+v", v)
		}
	}
}

func TestEffectiveScopePlainSettingsAndNone(t *testing.T) {
	model := fixture(t)
	st := model.Structure()
	other := st.Entities[0]
	other.Name = "other"
	st.Entities = append(st.Entities, other)
	st.Blocks[1].Entity = "other"
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", "format_version: 1\nregime: plain\nsettings: [{name: amount, kind: number}]\nsteps: [{id: value, kind: derived, fn: scale, args: {by: setting.amount}}]\n"))
	setup := reporting.Setup{Settings: map[string]map[string]any{"plain": {"amount": 1}}}
	all, err := EffectiveScope(setup, p, st, model.Lines())
	if err != nil || !all.All || all.Empty || len(all.Blocks) != 2 {
		t.Fatalf("all: %+v %v", all, err)
	}
	setup.Scope = map[string]reporting.BasisScope{"plain": {Entities: []string{}}}
	none, err := EffectiveScope(setup, p, st, model.Lines())
	if err != nil || !none.Empty || none.All || len(none.Entities) != 0 || len(none.Blocks) != 0 {
		t.Fatalf("none: %+v %v", none, err)
	}
	setup.Scope["plain"] = reporting.BasisScope{Entities: []string{"other"}}
	selected, err := EffectiveScope(setup, p, st, model.Lines())
	if err != nil || selected.All || len(selected.Blocks) != 1 || selected.Blocks[0] != "wl" || len(selected.Entities) != 1 || selected.Entities[0] != "other" {
		t.Fatalf("selected: %+v %v", selected, err)
	}
}
