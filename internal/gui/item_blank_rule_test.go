package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A list item's number given rules, one of them with no value (a Varies by
// row left blank), saves as a rule with no value, patched into the file
// as the rest of it stands (it was a whole rewrite of the file, in JSON),
// and reopens with that rule blank; the file loads (owner, 2026-12-13:
// the rule is the number's blank for its policies).
func TestItemBlankRuleSaved(t *testing.T) {
	td := copyTree(t)
	p := filepath.Join(td, "liability_assumptions_fia.yaml")
	s := fixtureRun(t, p)
	d := apiGetDoc(t, s, docLiability, p, "fia")
	items := d.Values["commissions.items"].([]any)
	items[0].(map[string]any)["to_policy_year"] = []any{
		map[string]any{"when": map[string]any{"sex": "female"}, "value": 4.0},
		map[string]any{"when": map[string]any{"sex": "male"}, "value": nil},
		map[string]any{"when": map[string]any{}, "value": nil},
	}
	out := apiSaveDoc(t, s, reqFrom(d, "fia"))
	if out["saved"] != true || out["ok"] != true || out["mode"] != "patched" {
		t.Fatalf("%v", out)
	}
	raw, _ := os.ReadFile(p)
	if !hasRules(string(raw), "      ", "to_policy_year", "{sex: female, value: 4}", "{sex: male}", "{}") {
		t.Errorf("the saved item has no to_policy_year rules female 4, male blank, others blank:\n%s", raw)
	}
	again := apiGetDoc(t, s, docLiability, p, "fia")
	rules, _ := again.Values["commissions.items"].([]any)[0].(map[string]any)["to_policy_year"].([]any)
	if len(rules) != 3 || rules[1].(map[string]any)["value"] != nil || rules[2].(map[string]any)["value"] != nil || len(again.Errors) > 0 {
		t.Errorf("reopened as %v, errors %v", rules, again.Errors)
	}
}

// A rule with no value saves under every Varies by key, its first rule
// one too (it was taken for no rule list at all, "… is not a number"): a
// treaty's share by plan, the plans but one left blank, and a
// commission's end year by band.
func TestItemBlankRuleSavedEveryKey(t *testing.T) {
	td := copyTree(t)
	p := filepath.Join(td, "reinsurance_preneed.yaml")
	s := fixtureRun(t, filepath.Join(td, "liability_assumptions.yaml"))
	d := apiGetDoc(t, s, docReinsurance, p, "")
	d.Values["treaties"].([]any)[0].(map[string]any)["quota_share"] = []any{
		map[string]any{"when": map[string]any{"plan": []any{"A1"}}, "value": nil},
		map[string]any{"when": map[string]any{"plan": []any{"MP5"}}, "value": 0.5},
		map[string]any{"when": map[string]any{}, "value": nil},
	}
	out := apiSaveDoc(t, s, docReq{Kind: d.Kind, Path: p, Values: d.Values})
	if out["saved"] != true || out["mode"] != "patched" {
		t.Fatalf("the treaty's share by plan: %v", out)
	}
	raw, _ := os.ReadFile(p)
	if !hasRules(string(raw), "    ", "quota_share", "{plan: A1}", "{plan: MP5, value: 0.50}", "{}") {
		t.Errorf("the saved treaty has no quota_share rules A1 blank, MP5 0.5, others blank:\n%s", raw)
	}

	fp := filepath.Join(td, "liability_assumptions_fia.yaml")
	fs := fixtureRun(t, fp)
	fd := apiGetDoc(t, fs, docLiability, fp, "fia")
	fd.Values["commissions.items"].([]any)[0].(map[string]any)["to_policy_year"] = []any{
		map[string]any{"when": map[string]any{"band": "A"}, "value": nil},
		map[string]any{"when": map[string]any{}, "value": 3.0},
	}
	out = apiSaveDoc(t, fs, reqFrom(fd, "fia"))
	if out["saved"] != true || out["mode"] != "patched" {
		t.Fatalf("the end year by band: %v", out)
	}
	raw, _ = os.ReadFile(fp)
	if !hasRules(string(raw), "      ", "to_policy_year", "{band: A}", "{value: 3}") {
		t.Errorf("the saved commission has no to_policy_year rules band A blank, others 3:\n%s", raw)
	}
}

// hasRules reports whether text gives key (at indent ind) the rules, in
// order, as a block list or as a flow list (an item list's save patches
// only what changed, in the file's own style: yamlx.PatchSourceValues).
func hasRules(text, ind, key string, rules ...string) bool {
	block := ind + key + ":\n"
	for _, r := range rules {
		block += ind + "  - " + r + "\n"
	}
	return strings.Contains(text, block) || strings.Contains(text, ind+key+": ["+strings.Join(rules, ", ")+"]\n")
}
