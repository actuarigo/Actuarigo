//go:build e2e

package e2e

// A rule with no value runs exactly as the field left at Default runs, for
// the policies it matches (owner, 2026-12-13: a rule with no value means
// the field's own blank): for each field the replay finds on a named
// item's page, the line run with the field given as rules, one with no
// value, against the line run with the field left out, policy by policy
// (each matched policy's monthly detail and its policy summary row), under
// each Varies by key: sex (a catch-all with no value, and a rule for men
// with no value), the band (an in-force attribute) and the plan.

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/goccy/go-yaml"
)

// delYAML removes the value at a dotted path (setYAML's) from a document
// decoded with ordered maps; false when it is not there.
func delYAML(doc any, path string) (any, bool) {
	i := strings.LastIndex(path, ".")
	parent, leaf := path[:i], path[i+1:]
	holder, ok := yamlAtOrdered(doc, parent)
	ms, isMap := holder.(yaml.MapSlice)
	if !ok || !isMap {
		return nil, false
	}
	out := ms[:0:0]
	found := false
	for _, it := range ms {
		if fmt.Sprint(it.Key) == leaf {
			found = true
			continue
		}
		out = append(out, it)
	}
	if !found {
		return doc, true
	}
	return setYAML(doc, parent, out)
}

// yamlAtOrdered is yamlAt on a document decoded with ordered maps.
func yamlAtOrdered(doc any, path string) (any, bool) {
	cur := doc
	for _, part := range strings.Split(path, ".") {
		m := pathPart.FindStringSubmatch(part)
		ms, ok := cur.(yaml.MapSlice)
		if m == nil || !ok {
			return nil, false
		}
		found := false
		for _, it := range ms {
			if fmt.Sprint(it.Key) == m[1] {
				cur, found = it.Value, true
			}
		}
		if !found {
			return nil, false
		}
		if m[2] != "" {
			var n int
			fmt.Sscan(m[2], &n)
			l, ok := cur.([]any)
			if !ok || n >= len(l) {
				return nil, false
			}
			cur = l[n]
		}
	}
	return cur, true
}

// withBaseField writes the page's file with the field set to v (nil: left
// out) and returns its bytes as they were; false when the field's place
// cannot hold it.
func (e *env) withBaseField(p isPage, key string, v any) bool {
	e.t.Helper()
	if v != nil {
		return e.writeBaseField(p, key, v)
	}
	path := filepath.Join(e.td, p.file)
	raw, _ := os.ReadFile(path)
	var doc any
	if err := yaml.UnmarshalWithOptions(raw, &doc, yaml.UseOrderedMap()); err != nil {
		e.t.Fatal(err)
	}
	doc, ok := delYAML(doc, e.fieldPathOf(p, key))
	if !ok {
		return false
	}
	out, _ := yaml.Marshal(doc)
	return os.WriteFile(path, out, 0o644) == nil
}

// lineRun runs the model's line, every policy's detail and the policy
// summary, into a folder of its own: the line's output folder.
func (e *env) lineRun(line string) (string, error) {
	e.t.Helper()
	var spec string
	for _, l := range strings.Split(itemSrcProjection, "\n") {
		if strings.Contains(l, "{name: "+line+",") {
			spec = l
		}
	}
	proj := filepath.Join(e.td, "is_run_"+line+".yaml")
	head := itemSrcProjection[:strings.Index(itemSrcProjection, "lines_of_business:")]
	if err := os.WriteFile(proj, []byte(head+"lines_of_business:\n"+spec+"\n"), 0o644); err != nil {
		e.t.Fatal(err)
	}
	out, err := os.MkdirTemp(e.t.TempDir(), "run")
	if err != nil {
		e.t.Fatal(err)
	}
	err = runner.Run(context.Background(), runner.Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Out: out, Detail: "all", PolicySummary: true, Workers: 2, Batch: 100})
	return filepath.Join(out, line), err
}

// inforceRows are the line's in-force copy's records, by header.
func (e *env) inforceRows(line string) []map[string]string {
	e.t.Helper()
	f, err := os.Open(filepath.Join(e.td, "is_"+line+".csv"))
	if err != nil {
		e.t.Fatal(err)
	}
	defer f.Close()
	recs, err := csv.NewReader(f).ReadAll()
	if err != nil {
		e.t.Fatal(err)
	}
	var out []map[string]string
	for _, r := range recs[1:] {
		m := map[string]string{}
		for j, h := range recs[0] {
			m[h] = r[j]
		}
		out = append(out, m)
	}
	return out
}

// policyFiles are a policy's monthly detail and its policy summary row.
// sameRun compares a policy's detail (a and b) and its policy summary
// rows (as and bs, each its header line, a newline, its row), column by
// column: every column both give is the same in every month, and a column
// only one gives is zero throughout (a column the line writes for its
// other policies: a recapture fee they pay). "" when the same, else the
// first difference.
func sameRun(a, b []byte, as, bs string) string {
	table := func(raw []byte) map[string][]string {
		recs, _ := csv.NewReader(bytes.NewReader(raw)).ReadAll()
		out := map[string][]string{}
		if len(recs) == 0 {
			return out
		}
		for j, h := range recs[0] {
			for _, r := range recs[1:] {
				if j < len(r) {
					out[h] = append(out[h], r[j])
				}
			}
		}
		return out
	}
	zero := func(xs []string) bool {
		for _, x := range xs {
			if f, err := strconv.ParseFloat(x, 64); err != nil || f != 0 {
				return false
			}
		}
		return true
	}
	for _, pair := range [][2][]byte{{a, b}, {[]byte(as), []byte(bs)}} {
		ta, tb := table(pair[0]), table(pair[1])
		if len(ta) == 0 && len(tb) == 0 {
			continue
		}
		for h, xs := range ta {
			ys, ok := tb[h]
			switch {
			case !ok && !zero(xs):
				return "column " + h + " only at Default, not zero"
			case ok && !slices.Equal(xs, ys):
				return "column " + h + " differs"
			}
		}
		for h, ys := range tb {
			if _, ok := ta[h]; !ok && !zero(ys) {
				return "column " + h + " only with the rule, not zero"
			}
		}
	}
	return ""
}

func policyFiles(dir, id string) (detail []byte, summary string) {
	detail, _ = os.ReadFile(filepath.Join(dir, id+"_cashflows.csv"))
	f, err := os.Open(filepath.Join(dir, "policy_summary.csv"))
	if err != nil {
		return detail, ""
	}
	defer f.Close()
	recs, _ := csv.NewReader(f).ReadAll()
	for _, r := range recs {
		if len(r) > 0 && r[0] == id {
			return detail, strings.Join(recs[0], ",") + "\n" + strings.Join(r, ",")
		}
	}
	return detail, ""
}

// blankRuleVariant is a rule list with no value for the policies matched
// (match), and the rule's words for a message.
type blankRuleVariant struct {
	name  string
	rules func(v any) any
	match func(r map[string]string) bool
}

// blankRuleRun runs the line with the page's field key given by each
// variant and left out, and compares the matched policies' files; it
// reports each difference or failed run (o.fail), and the variants it
// cannot build (o.notRun). The file is left as it started.
func (e *env) blankRuleRun(p isPage, key string, o tripObs) {
	t := e.t
	t.Helper()
	path := filepath.Join(e.td, p.file)
	start := readBytes(t, path)
	defer os.WriteFile(path, start, 0o644)
	if strings.HasPrefix(key, "initial_ceding_commission") {
		// A ceding commission at inception needs the treaty's effective
		// (the date it is paid): the treaty takes effect at the valuation
		// date in every run here, Default's among them.
		fp := e.fieldPathOf(p, key)
		var doc any
		if err := yaml.UnmarshalWithOptions(start, &doc, yaml.UseOrderedMap()); err != nil {
			t.Fatal(err)
		}
		if doc, ok := setYAML(doc, fp[:strings.LastIndex(fp, ".")]+".effective", "valuation_date"); ok {
			out, _ := yaml.Marshal(doc)
			os.WriteFile(path, out, 0o644)
			start = readBytes(t, path)
		}
	}
	v := srcKindOf(key)
	// The other policies' value: the field's own where the file gives it
	// a number (a test value can break another of the item's rules, a
	// start year after its end year), else a test value.
	var val any = numOf(v.vals[0])
	if strings.HasSuffix(key, "_by_policy_year") {
		val = []any{val}
	}
	switch o := e.origField(p, false, key).(type) {
	case float64, uint64, int64:
		val = o
	case []any:
		if len(o) > 0 {
			if _, isRule := o[0].(map[string]any); !isRule {
				val = o
			}
		}
	}
	rows := e.inforceRows(p.line)
	var plans []string
	for _, r := range rows {
		if !slices.Contains(plans, r["plan_code"]) {
			plans = append(plans, r["plan_code"])
		}
	}
	rule := func(kv ...any) yaml.MapSlice {
		var m yaml.MapSlice
		for i := 0; i+1 < len(kv); i += 2 {
			m = append(m, yaml.MapItem{Key: kv[i], Value: kv[i+1]})
		}
		return m
	}
	variants := []blankRuleVariant{
		{"sex: a catch-all with no value", func(v any) any { return []any{rule("sex", "female", "value", v), rule()} }, func(r map[string]string) bool { return r["sex"] == "M" }},
		{"sex: a rule for men with no value", func(v any) any { return []any{rule("sex", "female", "value", v), rule("sex", "male")} }, func(r map[string]string) bool { return r["sex"] == "M" }},
		{"band: a rule for band B with no value", func(v any) any {
			return []any{rule(srcBand, "A", "value", v), rule(srcBand, "B"), rule("value", v)}
		}, func(r map[string]string) bool { return r[srcBand] == "B" }},
	}
	if len(plans) >= 2 {
		p0, p1 := plans[0], plans[1]
		variants = append(variants, blankRuleVariant{"plan: a rule for plan " + p1 + " with no value", func(v any) any {
			return []any{rule("plan", p0, "value", v), rule("plan", p1), rule("value", v)}
		}, func(r map[string]string) bool { return r["plan_code"] == p1 }})
	}
	os.WriteFile(path, start, 0o644)
	if !e.withBaseField(p, key, nil) {
		o.notRun("a rule with no value: the field's place in the file is not a block")
		return
	}
	def, err := e.lineRun(p.line)
	defer os.RemoveAll(filepath.Dir(def))
	if err != nil && strings.Contains(err.Error(), "missing required key") {
		// The field left out does not load (a coinsurance share with no
		// layer): no Default to run against.
		o.notRun("a rule with no value: the field left at Default does not load: " + err.Error()[strings.LastIndex(err.Error(), ": ")+2:])
		return
	}
	if err != nil {
		// The field left at Default does not run (a solve that needs the
		// field): nothing to run a blank rule against.
		o.notRun("a rule with no value: the field left at Default does not run: " + err.Error())
		return
	}
	// The values tried for the other policies: val, then 1 and 0 (a
	// value that runs for everyone: a test value can need another key,
	// a ceding commission its date).
	tries := []any{val, 1.0, 0.0}
	if _, vec := val.([]any); vec {
		tries = []any{val, []any{1.0}, []any{0.0}}
	}
	for _, vr := range variants {
		what := "a rule with no value (" + vr.name + ")"
		o.ran(what)
		var got string
		var err error
		ran := false
		var whys []string
		for _, x := range tries {
			os.WriteFile(path, start, 0o644)
			if !e.withBaseField(p, key, x) {
				break
			}
			everyone, err2 := e.lineRun(p.line)
			os.RemoveAll(filepath.Dir(everyone)) // a run's folder kept only while compared: the disk
			if err2 != nil {
				whys = append(whys, err2.Error())
				continue // x does not run for everyone: not a value for the others
			}
			os.WriteFile(path, start, 0o644)
			if !e.withBaseField(p, key, vr.rules(x)) {
				break
			}
			got, err = e.lineRun(p.line)
			defer os.RemoveAll(filepath.Dir(got)) // removed with the field's runs
			ran = true
			break
		}
		if !ran {
			o.notRun(what + ": no value runs here for the other policies: " + strings.Join(whys, "; "))
			continue
		}
		if err != nil {
			o.fail(what, "the run stops: "+err.Error())
			continue
		}
		n := 0
		for _, r := range rows {
			if !vr.match(r) {
				continue
			}
			n++
			ad, as := policyFiles(def, r["id"])
			bd, bs := policyFiles(got, r["id"])
			if why := sameRun(ad, bd, as, bs); why != "" {
				o.fail(what, "policy "+r["id"]+" runs otherwise than with the field at Default: "+why)
			}
		}
		if n == 0 {
			o.notRun(what + ": no policy of the line matches")
		}
	}
}

// TestItemBlankRuleRunsAsDefault is the package doc above, for every field
// of every named item's page of the replay (itemReplayPages) that offers
// a table, a column and Varies by, on the product.
func TestItemBlankRuleRunsAsDefault(t *testing.T) {
	var mu sync.Mutex
	var lines []string
	t.Run("pages", func(t *testing.T) {
		for _, p := range itemReplayPages {
			t.Run(p.line+"/"+strings.ReplaceAll(p.route, "/", "_"), func(t *testing.T) {
				e := newItemSrcEnv(t)
				e.isOpen(p, false)
				for _, key := range e.isRows(p) {
					where := p.name + " " + p.line + "/" + p.route + " › " + key
					e.blankRuleRun(p, key, tripObs{
						ran: func(string) {},
						fail: func(what, why string) {
							t.Errorf("%s › %s: %s", where, what, why)
							mu.Lock()
							lines = append(lines, "FAIL "+where+" › "+what+": "+why)
							mu.Unlock()
						},
						notRun: func(why string) {
							mu.Lock()
							lines = append(lines, "NOT RUN "+where+" › "+why)
							mu.Unlock()
						},
						restored: func() {},
					})
				}
			})
		}
	})
	sort.Strings(lines)
	t.Log(strings.Join(lines, "\n"))
	if p := os.Getenv("BLANK_RULE_REPORT"); p != "" {
		os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	}
}
