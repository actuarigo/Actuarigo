package yamlx

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func asWritten(_, s string) string { return strings.TrimSpace(s) }

func linkNode(t *testing.T, text string) *Node {
	t.Helper()
	n, err := parseNode([]byte("k: "+text+"\n"), "t.yaml")
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return n.Get("k")
}

// resolved is a list's links resolved against a base, on one line.
func resolved(t *testing.T, base, list *Node) *Node {
	t.Helper()
	b, c := &Node{Kind: MapNode}, &Node{Kind: MapNode}
	if base != nil {
		b.set("k", base.clone(), Pos{})
	}
	c.set("k", list.clone(), Pos{})
	if err := ResolveRuleLinks(b, c, asWritten); err != nil {
		t.Fatal(err)
	}
	return c.Get("k")
}

func TestLinkRules(t *testing.T) {
	sexes := "[{sex: female, value: 70}, {sex: male, value: 50}, {value: 1}]"
	for _, c := range []struct {
		name, base, list, prior, want string
	}{
		{"one row typed", sexes, "[{sex: female, value: 80}, {sex: male, value: 50}, {value: 1}]", "", "[{sex: female, value: 80}, {from_base: true}]"},
		{"the page's form, the base's rules after", sexes, "[{sex: female, value: 80}, {sex: male, value: 50}, {sex: female, value: 70}, {sex: male, value: 50}, {value: 1}]", "", "[{sex: female, value: 80}, {from_base: true}]"},
		{"any other typed too", sexes, "[{sex: female, value: 80}, {sex: male, value: 50}, {value: 2}]", "", "[{sex: female, value: 80}, {sex: male, from_base: true}, {value: 2}]"},
		{"every row typed", sexes, "[{sex: female, value: 80}, {sex: male, value: 60}, {value: 2}]", "", ""},
		{"nothing typed", sexes, sexes, "", ""},
		{"another field than the base's", sexes, "[{plan: A, value: 80}, {plan: B, sex: female, value: 70}, {plan: B, sex: male, value: 50}, {plan: B, value: 1}, {value: 2}]", "", "[{plan: A, value: 80}, {plan: B, from_base: true}, {value: 2}]"},
		{"over one value", "50", "[{sex: female, value: 80}, {sex: male, value: 50}, {value: 2}]", "", "[{sex: female, value: 80}, {sex: male, from_base: true}, {value: 2}]"},
		{"over a table", "{from_table: a.csv}", "[{sex: female, value: 80}, {sex: male, from_table: a.csv}, {value: 2}]", "", "[{sex: female, value: 80}, {sex: male, from_base: true}, {value: 2}]"},
		{"over a column", "{from_inforce: adj, default: 1}", "[{sex: female, value: 80}, {from_inforce: adj, default: 1}]", "", "[{sex: female, value: 80}, {from_base: true}]"},
		{"every row typed as the base's one value", "50", "[{sex: female, plan: A, value: 50}, {sex: male, value: 50}, {value: 50}]", "", "[{sex: female, plan: A, from_base: true}, {sex: male, from_base: true}, {from_base: true}]"},
		{"over a blank", "", "[{sex: female, value: 80}]", "", "[{sex: female, value: 80}, {from_base: true}]"},
		{"a later age band typed", "[{issue_age: [0, 49], value: 1}, {issue_age: [50, 99], value: 2}]", "[{issue_age: [0, 49], value: 1}, {issue_age: [50, 99], value: 3}]", "", "[{issue_age: [50, 99], value: 3}, {from_base: true}]"},
		{"schedules", "[{sex: female, value: [1, 2]}, {value: [3]}]", "[{sex: female, value: [1, 5]}, {value: [3]}]", "", "[{sex: female, value: [1, 5]}, {from_base: true}]"},
		{"a rule the file held of its own", sexes, "[{sex: female, value: 80}, {sex: male, value: 50}, {value: 1}]", "[{sex: male, value: 50}, {from_base: true}]", "[{sex: female, value: 80}, {sex: male, value: 50}, {from_base: true}]"},
		{"a list written whole before", sexes, "[{sex: female, value: 80}, {sex: male, value: 50}, {value: 1}]", "[{sex: female, value: 75}, {sex: male, value: 50}, {value: 1}]", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			var base, prior *Node
			if c.base != "" {
				base = linkNode(t, c.base)
			}
			if c.prior != "" {
				prior = linkNode(t, c.prior)
			}
			got := LinkRules(linkNode(t, c.list), base, RuleLinks{Word: asWritten, Prior: prior})
			text := ""
			if got != nil {
				text = got.Flow()
			}
			if text != c.want {
				t.Fatalf("got  %s\nwant %s", text, c.want)
			}
		})
	}
	// What a page says is the file's own while the base says the same.
	own := HeldRules(linkNode(t, "[{sex: female, value: 80}, {sex: male, value: 50}, {value: 1}, {plan: A, from_base: true}]"), linkNode(t, sexes), asWritten)
	if len(own) != 2 || RuleConditions(own[0]) != "{sex: male}" || RuleConditions(own[1]) != "{}" {
		t.Errorf("held: %v", own)
	}
	// Released, a held rule follows the base.
	held := linkNode(t, "[{sex: male, value: 50}, {from_base: true}]")
	if got := LinkRules(linkNode(t, "[{sex: female, value: 80}, {sex: male, value: 50}, {value: 1}]"), linkNode(t, sexes), RuleLinks{Word: asWritten, Prior: held, Released: func(*Node) bool { return true }}); got == nil || got.Flow() != "[{sex: female, value: 80}, {from_base: true}]" {
		t.Errorf("released: %v", got)
	}
}

// The base changes in form after the link is written: what a linked record
// then gets.
func TestResolveRuleLinks(t *testing.T) {
	const list = "[{sex: female, value: 80}, {sex: male, from_base: true}, {value: 2}]"
	for _, c := range []struct{ base, want string }{
		{"[{sex: male, value: 55}, {value: 1}]", "[{sex: female, value: 80}, {sex: male, value: 55}, {value: 2}]"},
		{"[{plan: A, value: 5}, {value: 6}]", "[{sex: female, value: 80}, {sex: male, plan: A, value: 5}, {sex: male, value: 6}, {value: 2}]"},
		{"[{sex: [male, unisex], value: 5}]", "[{sex: female, value: 80}, {sex: male, value: 5}, {value: 2}]"},
		{"0.05", "[{sex: female, value: 80}, {sex: male, value: 0.05}, {value: 2}]"},
		{"[1, 2]", "[{sex: female, value: 80}, {sex: male, value: [1, 2]}, {value: 2}]"},
		{"{from_table: b.csv}", "[{sex: female, value: 80}, {sex: male, from_table: b.csv}, {value: 2}]"},
		{"{from_inforce: grp, codes: {A: 1, B: 2}, default: B}", "[{sex: female, value: 80}, {sex: male, grp: A, value: 1}, {sex: male, grp: B, value: 2}, {sex: male, value: 2}, {value: 2}]"},
		// No value for these records: blank, not the rule after.
		{"", "[{sex: female, value: 80}, {sex: male}, {value: 2}]"},
		{"~", "[{sex: female, value: 80}, {sex: male}, {value: 2}]"},
		{"[]", "[{sex: female, value: 80}, {sex: male}, {value: 2}]"},
		// Rules, and none for these records: none here, not the rule after.
		{"[{sex: female, value: 5}]", `[{sex: female, value: 80}, {sex: male, from_base: ""}, {value: 2}]`},
		{"[{sex: male}, {value: 5}]", "[{sex: female, value: 80}, {sex: male}, {value: 2}]"},
		{"[{sex: male, plan: A, value: 5}]", `[{sex: female, value: 80}, {sex: male, plan: A, value: 5}, {sex: male, from_base: ""}, {value: 2}]`},
		{"{from_inforce: grp, codes: {A: 1}}", `[{sex: female, value: 80}, {sex: male, grp: A, value: 1}, {sex: male, from_base: grp}, {value: 2}]`},
	} {
		var base *Node
		if c.base != "" {
			base = linkNode(t, c.base)
		}
		if got := resolved(t, base, linkNode(t, list)).Flow(); got != c.want {
			t.Errorf("over %s\ngot  %s\nwant %s", c.base, got, c.want)
		}
	}
	// A base that covers every linked record by several rules adds none.
	for _, c := range []struct{ base, list, want string }{
		{"[{sex: male, value: 1}, {sex: female, value: 2}]", "[{smoker: S, value: 3}, {from_base: true}]", "[{smoker: S, value: 3}, {sex: male, value: 1}, {sex: female, value: 2}]"},
		{"[{sex: male, value: 1}, {sex: female, value: 2}]", "[{plan: A, from_base: true}, {value: 3}]", "[{plan: A, sex: male, value: 1}, {plan: A, sex: female, value: 2}, {value: 3}]"},
		{"[{sex: male, plan: A, value: 1}, {sex: female, value: 2}, {plan: B, value: 4}]", "[{plan: [A, B], from_base: true}, {value: 3}]", "[{plan: A, sex: male, value: 1}, {plan: [A, B], sex: female, value: 2}, {plan: B, value: 4}, {value: 3}]"},
		{"[{qnq: {at_most: 3}, value: 1}, {qnq: {at_least: 3}, value: 2}]", "[{qnq: {between: [1, 5]}, from_base: true}, {value: 3}]", "[{qnq: {between: [1, 3]}, value: 1}, {qnq: {between: [3, 5]}, value: 2}, {value: 3}]"},
		{"[{qnq: {between: [3, 7]}, value: 1}]", "[{qnq: {at_least: 3}, from_base: true}, {value: 3}]", `[{qnq: {between: [3, 7]}, value: 1}, {qnq: {at_least: 3}, from_base: ""}, {value: 3}]`},
		// Left out: a value between two ranges, an age past the last band, a
		// plan no rule names. With no rule after the link, nothing is added.
		{"[{qnq: {at_most: 3}, value: 1}, {qnq: {at_least: 4}, value: 2}]", "[{qnq: {between: [1, 5]}, from_base: true}, {value: 3}]", "[{qnq: {between: [1, 3]}, value: 1}, {qnq: {between: [4, 5]}, value: 2}, {qnq: {between: [1, 5]}, from_base: \"\"}, {value: 3}]"},
		{"[{issue_age: [0, 49], value: 1}, {issue_age: [50, 99], value: 2}]", "[{sex: male, value: 3}, {from_base: true}]", "[{sex: male, value: 3}, {issue_age: [0, 49], value: 1}, {issue_age: [50, 99], value: 2}]"},
		{"[{plan: A, value: 1}, {plan: B, value: 2}]", "[{sex: male, value: 3}, {from_base: true}]", "[{sex: male, value: 3}, {plan: A, value: 1}, {plan: B, value: 2}]"},
	} {
		if got := resolved(t, linkNode(t, c.base), linkNode(t, c.list)).Flow(); got != c.want {
			t.Errorf("%s over %s\ngot  %s\nwant %s", c.list, c.base, got, c.want)
		}
	}
	// A key whose loader tells the key left out from a blank rule: marked, so
	// the rows typed stay, unless they take every record.
	for list, want := range map[string]string{
		"[{sex: male, value: 3}, {from_base: true}]":                          "[{sex: male, value: 3}, {from_base: left out}]",
		"[{sex: male, value: 3}, {sex: female, value: 4}, {from_base: true}]": "[{sex: male, value: 3}, {sex: female, value: 4}]",
		"[{from_base: true}]": "",
	} {
		c := &Node{Kind: MapNode}
		c.set("k", linkNode(t, list), Pos{})
		if err := ResolveRuleLinks(&Node{Kind: MapNode}, c, asWritten, "k"); err != nil {
			t.Fatal(err)
		}
		got := ""
		if n := c.Get("k"); n != nil {
			got = n.Flow()
		}
		if got != want {
			t.Errorf("%s over a key left out gives %q, want %q", list, got, want)
		}
	}
	if got := resolved(t, nil, linkNode(t, "[{sex: male, from_base: true}, {from_base: true}]")); got != nil {
		t.Errorf("only links over a blank give %s, want the key left out", got.Flow())
	}
	ages := resolved(t, linkNode(t, "[{issue_age: [0, 49], value: 1}, {issue_age: [50, 99], value: 2}]"), linkNode(t, "[{issue_age: [40, 60], from_base: true}, {value: 9}]"))
	if got := ages.Flow(); got != "[{issue_age: [40, 49], value: 1}, {issue_age: [50, 60], value: 2}, {value: 9}]" {
		t.Error(got)
	}
}

// Whatever rows are typed over whatever rules, the linked list gives every
// record what the full list gives; after the base changes, a record of a
// row left on Base gets the changed base's value and one of a typed row
// keeps the typed one. The records are matched by a reader of this test's
// own.
func TestLinkRulesRecords(t *testing.T) {
	rng := rand.New(rand.NewSource(164))
	sexes, plans := []string{"female", "male"}, []string{"A", "B", "C"}
	type record map[string]string
	var records []record
	ages := []string{"0", "15", "29", "30", "31", "45", "59", "60", "61", "80"}
	for _, s := range sexes {
		for _, p := range plans {
			for _, a := range ages {
				for _, q := range []string{"1", "4", "7"} {
					records = append(records, record{"sex": s, "plan": p, "issue_age": a, "qnq": q})
				}
			}
		}
	}
	inRange := func(k string, c *Node, at string) bool {
		x, _ := strconv.Atoi(at)
		num := func(n *Node) int { v, _ := strconv.Atoi(n.Raw); return v }
		if k == "issue_age" {
			return num(c.Items[0]) <= x && x <= num(c.Items[1])
		}
		switch v := c.Values[0]; c.Keys[0] {
		case "between":
			return num(v.Items[0]) <= x && x <= num(v.Items[1])
		case "at_least":
			return num(v) <= x
		default:
			return x <= num(v)
		}
	}
	value := func(n *Node, r record) string {
		if n == nil {
			return "none"
		}
		if n.Kind == ScalarNode {
			return n.Raw
		}
		for _, it := range n.Items {
			ok := true
			for i, k := range it.Keys {
				if k == "value" {
					continue
				}
				if k == "issue_age" || k == "qnq" {
					ok = ok && inRange(k, it.Values[i], r[k])
					continue
				}
				words := []string{it.Values[i].Str}
				if it.Values[i].Kind == SeqNode {
					words = nil
					for _, x := range it.Values[i].Items {
						words = append(words, x.Str)
					}
				}
				hit := false
				for _, w := range words {
					hit = hit || w == r[k]
				}
				ok = ok && hit
			}
			if ok {
				return it.Get("value").Raw
			}
		}
		return "none"
	}
	next := 0
	randomConds := func() string {
		var cond []string
		if rng.Intn(2) == 0 {
			cond = append(cond, "sex: "+sexes[rng.Intn(2)])
		}
		if len(cond) == 0 || rng.Intn(2) == 0 {
			p := plans[rng.Intn(3)]
			if q := plans[rng.Intn(3)]; q != p && rng.Intn(3) == 0 {
				p = "[" + p + ", " + q + "]"
			}
			cond = append(cond, "plan: "+p)
		}
		if rng.Intn(3) == 0 {
			lo := 5 * rng.Intn(14)
			cond = append(cond, fmt.Sprintf("issue_age: [%d, %d]", lo, lo+rng.Intn(50)))
		}
		if rng.Intn(4) == 0 {
			lo := rng.Intn(6)
			cond = append(cond, []string{fmt.Sprintf("qnq: {between: [%d, %d]}", lo, lo+rng.Intn(4)), fmt.Sprintf("qnq: {at_least: %d}", lo), fmt.Sprintf("qnq: {at_most: %d}", lo)}[rng.Intn(3)])
		}
		return strings.Join(cond, ", ")
	}
	randomBase := func() string {
		var rules []string
		for range rng.Intn(5) {
			next++
			rules = append(rules, fmt.Sprintf("{%s, value: %d}", randomConds(), next))
		}
		next++
		return "[" + strings.Join(append(rules, fmt.Sprintf("{value: %d}", next)), ", ") + "]"
	}
	links := 0
	for range 4000 {
		base := linkNode(t, randomBase())
		// The rules editor: some of the base's rules given another value.
		edited := base.clone()
		typed := map[int]bool{}
		for i, it := range edited.Items {
			if rng.Intn(3) == 0 {
				next++
				typed[i] = true
				it.set("value", &Node{Kind: ScalarNode, Raw: fmt.Sprint(next)}, Pos{})
			}
		}
		// Or a row of its own typed before the base's rules, over a part
		// of their ranges.
		if rng.Intn(3) == 0 {
			next++
			own := linkNode(t, fmt.Sprintf("[{%s, value: %d}]", randomConds(), next)).Items[0]
			edited.Items = append([]*Node{own}, edited.Items...)
			moved := map[int]bool{0: true}
			for i := range typed {
				moved[i+1] = true
			}
			typed = moved
		}
		linked := LinkRules(edited, base, RuleLinks{Word: asWritten})
		if linked == nil {
			continue
		}
		links++
		back := resolved(t, base, linked)
		changed := base.clone() // every rule's value + 1000000
		for _, it := range changed.Items {
			it.set("value", &Node{Kind: ScalarNode, Raw: "1" + fmt.Sprintf("%06s", it.Get("value").Raw)}, Pos{})
		}
		later := resolved(t, changed, linked)
		typedValue := map[string]bool{}
		for i := range typed {
			typedValue[edited.Items[i].Get("value").Raw] = true
		}
		for _, r := range records {
			want := value(edited, r)
			if got := value(back, r); got != want {
				t.Fatalf("%v gets %s, want %s\nbase %s\nlist %s\nlink %s", r, got, want, base.Flow(), edited.Flow(), linked.Flow())
			}
			if !typedValue[want] {
				want = value(changed, r)
			}
			if got := value(later, r); got != want {
				t.Fatalf("after the base changes %v gets %s, want %s\nbase %s\nlist %s\nlink %s", r, got, want, base.Flow(), edited.Flow(), linked.Flow())
			}
		}
	}
	if links < 1000 {
		t.Fatalf("only %d lists linked", links)
	}
}

func TestRuleLinksInFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	opts := Options{RuleWord: asWritten, NamedItems: []string{"items"}, Operators: true, PathKeys: []string{"table", "**.from_table"}}
	write("base.yaml", `table: {from_inforce: grp, codes: {G: gi.csv, S: si.csv}, default: S}
rate: [{sex: female, value: 7}, {value: 5}]
items:
  - {name: a, rate: 2}
  - {name: b, rate: 3}
`)
	mid := write("sens/mid.yaml", `extends: ../base.yaml
table: [{sex: male, value: own.csv}, {from_base: true}]
items:
  replace_by_name:
    - {name: a, rate: 4}
`)
	doc, _, _, err := LoadMergedWith(mid, opts)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"table": "[{sex: male, value: own.csv}, {grp: G, value: ../gi.csv}, {grp: S, value: ../si.csv}, {value: ../si.csv}]",
		"items": "[{name: a, rate: 4}, {name: b, rate: 3}]",
	} {
		if got := doc.At(key).Flow(); got != want {
			t.Errorf("%s\ngot  %s\nwant %s", key, got, want)
		}
	}
	// A file over that one: a link, and an operator over linked rules.
	leaf := write("leaf.yaml", "extends: sens/mid.yaml\nrate: {times: 2}\ntable: [{plan: P, value: p.csv}, {from_base: true}]\n")
	if doc, _, _, err = LoadMergedWith(leaf, opts); err != nil {
		t.Fatal(err)
	}
	if got := doc.At("table").Flow(); got != "[{plan: P, value: p.csv}, {sex: male, value: sens/own.csv}, {grp: G, value: gi.csv}, {grp: S, value: si.csv}, {value: si.csv}]" {
		t.Error(got)
	}
	// A line's own file over the every-product file's change: the rows left
	// to the base take that change too, as a key it leaves out does.
	line := opts
	line.Layers = []Layer{{Path: write("all.yaml", "rate: {times: 10}\n")},
		{Path: write("sens/line.yaml", "extends: ../base.yaml\nrate: [{sex: male, value: 4}, {from_base: true}]\n"), Edit: func(n *Node) error { n.Delete(ExtendsKey); return nil }}}
	if doc, _, _, err = LoadMergedWith(filepath.Join(dir, "base.yaml"), line); err != nil {
		t.Fatal(err)
	}
	if got := doc.At("rate").Flow(); got != "[{sex: male, value: 4}, {sex: female, value: 70}, {value: 50}]" {
		t.Error(got)
	}
	for text, want := range map[string]string{
		"rate: [{sex: male, from_base: true}, {value: 1}]\n":                                                            "needs a base",
		"extends: base.yaml\nrate: [{sex: male, from_base: true, value: 1}]\n":                                          "no value beside it",
		"extends: base.yaml\nrate: [{sex: male, from_base: false}, {value: 1}]\n":                                       "from_base is true",
		"extends: base.yaml\nitems: [{name: a, rate: [{from_base: true}]}]\n":                                           "not for a value inside a list's item",
		"extends: base.yaml\nitems: {replace_by_name: [{name: a, rate: [{sex: male, value: 1}, {from_base: true}]}]}\n": "not for a value inside a list's item",
	} {
		if _, _, _, err := LoadMergedWith(write("bad.yaml", text), opts); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", text, err)
		}
	}
}
