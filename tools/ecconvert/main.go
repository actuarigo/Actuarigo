// Command ecconvert rewrites the old expense and commission keys of
// liability assumption files into the lists of named items (EC1):
//
//	go run ./tools/ecconvert FILE...
//
// A one-off converter, not an upgrade rule (no actuarigo upgrade rule, no
// deprecation: before 1.0.0 keys move directly). It stays for models kept
// outside the repository and is deleted at 1.0.0.
//
// The keys it moves, each to one item, written only when the file sets the
// key to something other than none (0, [] or blank):
//
//	expenses.acquisition.per_policy                Acquisition per policy (acquisition, per_policy, rate, inflation)
//	expenses.acquisition.per_1000_face             Acquisition per 1,000 of face (acquisition, per_1000_face, rate)
//	expenses.acquisition.pct_of_first_year_premium Acquisition share of first-year premium (acquisition, premium, rate)
//	expenses.per_policy_annual                     Maintenance per policy (maintenance, per_policy, rate, inflation)
//	expenses.pct_of_premium                        Maintenance share of premium (maintenance, premium, rate)
//	expenses.pct_of_av                             Maintenance share of account value (maintenance, account_value, rate)
//	commissions.upfront_pct_of_premium             First-year commission (premium, rate, to policy year 1)
//	commissions.trail_pct_of_premium_by_policy_year Renewal commission (premium, rate_by_policy_year, from policy year 2)
//	commissions.upfront_pct_of_av                  First-year commission on account value (account_value, rate, to 1)
//	commissions.trail_pct_of_av_by_policy_year     Renewal commission on account value (account_value, rate_by_policy_year, from 2)
//	universal_life.commissions_on_premium.up_to_target_by_policy_year  Commission up to target (premium_up_to_target)
//	universal_life.commissions_on_premium.excess_by_policy_year        Commission in excess of target (premium_excess_of_target)
//
// (indexed_universal_life.commissions_on_premium the same). expenses.inflation
// goes onto the per policy items. A value moves as written (a number, a
// varies-by rule list, an in-force read, a table), its comments with it.
// A file that extends another and sets one of the old keys gets the base's
// whole list with its own values in place (a list in an extends child
// replaces the base's whole). An old key set to an operator over the base's
// value ({times: 1.1}, a sensitivity's) cannot move into an item, where the
// loader refuses it: the item gets the base's value with the operator
// applied (a number or a list of numbers resolved, a varies-by list's
// values resolved, an in-force read keeping it in apply:), and where the
// base's value cannot take it the file is not converted and the user
// restates the list. Every other key is kept as written. Each file
// is written atomically; every file is read before any is written, so a
// chain of files converts in one run.
package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: go run ./tools/ecconvert FILE...")
		os.Exit(2)
	}
	c := &converter{files: map[string]*doc{}}
	var errs []error
	paths := os.Args[1:]
	for _, p := range paths {
		if _, err := c.load(p); err != nil {
			errs = append(errs, err)
		}
	}
	out := map[string][]byte{}
	for _, p := range paths {
		b, changed, err := c.convert(p)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p, err))
			continue
		}
		if changed {
			out[p] = b
		}
	}
	if err := errors.Join(errs...); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, p := range paths {
		b, ok := out[p]
		if !ok {
			continue
		}
		info, err := os.Stat(p)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		if err := yamlx.WriteFileAtomic(p, b, info.Mode().Perm()); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Println("converted", p)
	}
	for _, w := range c.warnings {
		fmt.Fprintln(os.Stderr, "warning:", w)
	}
}

// placeholder is a starter template's @NAME@, which YAML cannot hold: it is
// read as a plain word and written back as it was.
var placeholder = regexp.MustCompile(`@([A-Z0-9_]+)@`)

func hide(s string) string { return placeholder.ReplaceAllString(s, "ECAT_${1}_ECAT") }

var hidden = regexp.MustCompile(`ECAT_([A-Z0-9_]+)_ECAT`)

func unhide(s string) string { return hidden.ReplaceAllString(s, "@${1}@") }

// doc is one file as read.
type doc struct {
	path    string
	lines   []string
	extends string // absolute; "" for none
}

type converter struct {
	files    map[string]*doc
	warnings []string
}

func (c *converter) load(p string) (*doc, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return nil, err
	}
	if d, ok := c.files[abs]; ok {
		return d, nil
	}
	raw, err := os.ReadFile(abs)
	if err != nil {
		return nil, err
	}
	text := hide(string(raw))
	var top struct {
		Extends string `yaml:"extends"`
	}
	if err := yaml.Unmarshal([]byte(text), &top); err != nil {
		return nil, fmt.Errorf("%s: %w", p, err)
	}
	d := &doc{path: abs, lines: strings.Split(text, "\n")}
	if top.Extends != "" {
		d.extends = filepath.Join(filepath.Dir(abs), top.Extends)
	}
	c.files[abs] = d
	return d, nil
}

// entry is one key of a block: its leading comment and blank lines, its key
// line's indent and what follows the colon, and its continuation lines.
type entry struct {
	lead   []string
	indent int
	key    string
	rest   string // after "key:", its comment included
	cont   []string
	dir    string // the folder of the file it is from
	file   string // the file it is from (absolute)
	sub    []*entry
}

// block is a mapping: its lines [start, end) in the file (the key line
// first) and its entries.
type block struct {
	start, end int
	entries    []*entry
	trailing   []string
}

var keyLine = regexp.MustCompile(`^(\s*)([A-Za-z_][A-Za-z0-9_]*):(.*)$`)

func indentOf(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }

func blankOrComment(s string) bool {
	t := strings.TrimSpace(s)
	return t == "" || strings.HasPrefix(t, "#")
}

// topBlock finds the top-level key's block, nil when the file has none.
func topBlock(lines []string, key string) *block {
	for i, l := range lines {
		m := keyLine.FindStringSubmatch(l)
		if m == nil || m[1] != "" || m[2] != key {
			continue
		}
		end := i + 1
		for j := i + 1; j < len(lines); j++ {
			if strings.TrimSpace(lines[j]) == "" {
				continue
			}
			if indentOf(lines[j]) == 0 {
				break
			}
			end = j + 1
		}
		b := &block{start: i, end: end}
		b.entries, b.trailing = parseEntries(lines[i+1 : end])
		return b
	}
	return nil
}

// parseEntries groups a block's body lines into its entries.
func parseEntries(body []string) ([]*entry, []string) {
	ci := -1
	for _, l := range body {
		if !blankOrComment(l) {
			ci = indentOf(l)
			break
		}
	}
	var out []*entry
	var pending []string
	var cur *entry
	for _, l := range body {
		switch {
		case strings.TrimSpace(l) == "":
			pending = append(pending, l)
		case blankOrComment(l) && (cur == nil || indentOf(l) <= ci):
			pending = append(pending, l)
		case indentOf(l) > ci && cur != nil:
			cur.cont = append(cur.cont, pending...)
			pending = nil
			cur.cont = append(cur.cont, l)
		default:
			m := keyLine.FindStringSubmatch(l)
			if m == nil {
				if cur != nil {
					cur.cont = append(cur.cont, pending...)
					pending = nil
					cur.cont = append(cur.cont, l)
				}
				continue
			}
			cur = &entry{lead: pending, indent: len(m[1]), key: m[2], rest: m[3]}
			pending = nil
			out = append(out, cur)
		}
	}
	return out, pending
}

func find(es []*entry, key string) *entry {
	for _, e := range es {
		if e.key == key {
			return e
		}
	}
	return nil
}

// valueText is what follows the colon, its comment left out.
func valueText(rest string) string {
	if i := strings.Index(rest, " #"); i >= 0 {
		rest = rest[:i]
	}
	if strings.HasPrefix(strings.TrimSpace(rest), "#") {
		return ""
	}
	return strings.TrimSpace(rest)
}

// isNone reports whether an entry sets its key to none: 0, [] or blank.
func (e *entry) isNone() bool {
	for _, l := range e.cont {
		if !blankOrComment(l) {
			return false
		}
	}
	switch v := valueText(e.rest); v {
	case "", "~", "null", "[]", "[0]", "[0.0]":
		return true
	default:
		return strings.Trim(v, "0.") == "" && strings.ContainsAny(v, "0")
	}
}

// render is the entry's value under newKey at indent.
func (e *entry) render(indent int, newKey string) []string {
	out := []string{strings.Repeat(" ", indent) + newKey + ":" + e.rest}
	shift := indent - e.indent
	for _, l := range e.cont {
		if strings.TrimSpace(l) == "" {
			out = append(out, "")
			continue
		}
		if shift >= 0 {
			out = append(out, strings.Repeat(" ", shift)+l)
		} else {
			n := min(-shift, indentOf(l))
			out = append(out, l[n:])
		}
	}
	return out
}

// sub parses an entry's continuation lines as a mapping (acquisition,
// commissions_on_premium).
func (e *entry) subEntries() []*entry {
	if e.sub == nil {
		e.sub, _ = parseEntries(e.cont)
		for _, s := range e.sub {
			s.dir, s.file = e.dir, e.file
		}
	}
	return e.sub
}

// The old keys.
var (
	oldExpense    = []string{"per_policy_annual", "pct_of_premium", "pct_of_av", "inflation", "acquisition"}
	oldCommission = []string{"upfront_pct_of_premium", "trail_pct_of_premium_by_policy_year", "upfront_pct_of_av", "trail_pct_of_av_by_policy_year"}
	ulBlocks      = []string{"universal_life", "indexed_universal_life"}
)

// sources are a file's old keys' entries, by list, merged over its base's
// when it extends one.
type sources struct {
	expense    map[string]*entry // per_policy_annual, ..., acq.per_policy, ...
	commission map[string]*entry // upfront_pct_of_premium, ..., up_to_target, excess
}

func entriesOf(d *doc) (exp, comm map[string]*entry) {
	exp, comm = map[string]*entry{}, map[string]*entry{}
	dir := filepath.Dir(d.path)
	if b := topBlock(d.lines, "expenses"); b != nil {
		for _, e := range b.entries {
			e.dir, e.file = dir, d.path
			if e.key == "acquisition" {
				for _, s := range e.subEntries() {
					exp["acq."+s.key] = s
				}
				continue
			}
			if contains(oldExpense, e.key) {
				exp[e.key] = e
			}
		}
	}
	if b := topBlock(d.lines, "commissions"); b != nil {
		for _, e := range b.entries {
			e.dir, e.file = dir, d.path
			if contains(oldCommission, e.key) {
				comm[e.key] = e
			}
		}
	}
	for _, ul := range ulBlocks {
		b := topBlock(d.lines, ul)
		if b == nil {
			continue
		}
		if e := find(b.entries, "commissions_on_premium"); e != nil {
			e.dir, e.file = dir, d.path
			for _, s := range e.subEntries() {
				switch s.key {
				case "up_to_target_by_policy_year":
					comm["up_to_target"] = s
				case "excess_by_policy_year":
					comm["excess"] = s
				}
			}
		}
	}
	return exp, comm
}

// resolved is a file's old keys merged over its base chain's.
func (c *converter) resolved(d *doc) (sources, error) {
	var s sources
	if d.extends != "" {
		base, err := c.load(d.extends)
		if err != nil {
			return s, err
		}
		if s, err = c.resolved(base); err != nil {
			return s, err
		}
	} else {
		s = sources{expense: map[string]*entry{}, commission: map[string]*entry{}}
	}
	exp, comm := entriesOf(d)
	s.expense, s.commission = merge(s.expense, exp), merge(s.commission, comm)
	return s, nil
}

func merge(base, over map[string]*entry) map[string]*entry {
	out := map[string]*entry{}
	for k, v := range base {
		out[k] = v
	}
	for k, v := range over {
		out[k] = v
	}
	return out
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// item is one list item to write.
type item struct {
	from     string // the old key in sources
	name     string
	countsAs string // expenses only
	on       string
	rateKey  string
	period   []string // "from_policy_year: 2"
	inflates bool
	lead     string // the old key's comment line, written above the item (the acquisition block's)
}

var expenseItems = []item{
	{from: "acq.per_policy", name: "Acquisition per policy", countsAs: "acquisition", on: "per_policy", rateKey: "rate", inflates: true},
	{from: "acq.per_1000_face", name: "Acquisition per 1,000 of face", countsAs: "acquisition", on: "per_1000_face", rateKey: "rate"},
	{from: "acq.pct_of_first_year_premium", name: "Acquisition share of first-year premium", countsAs: "acquisition", on: "premium", rateKey: "rate"},
	{from: "per_policy_annual", name: "Maintenance per policy", countsAs: "maintenance", on: "per_policy", rateKey: "rate", inflates: true},
	{from: "pct_of_premium", name: "Maintenance share of premium", countsAs: "maintenance", on: "premium", rateKey: "rate"},
	{from: "pct_of_av", name: "Maintenance share of account value", countsAs: "maintenance", on: "account_value", rateKey: "rate"},
}

var commissionItems = []item{
	{from: "upfront_pct_of_premium", name: "First-year commission", on: "premium", rateKey: "rate", period: []string{"to_policy_year: 1"}},
	{from: "trail_pct_of_premium_by_policy_year", name: "Renewal commission", on: "premium", rateKey: "rate_by_policy_year", period: []string{"from_policy_year: 2"}},
	{from: "upfront_pct_of_av", name: "First-year commission on account value", on: "account_value", rateKey: "rate", period: []string{"to_policy_year: 1"}},
	{from: "trail_pct_of_av_by_policy_year", name: "Renewal commission on account value", on: "account_value", rateKey: "rate_by_policy_year", period: []string{"from_policy_year: 2"}},
	{from: "up_to_target", name: "Commission up to target", on: "premium_up_to_target", rateKey: "rate_by_policy_year"},
	{from: "excess", name: "Commission in excess of target", on: "premium_excess_of_target", rateKey: "rate_by_policy_year"},
}

// itemLines writes the list's items from src, the values from a file in
// dir; own is whether src's entries are the file's own (their leading
// comments kept).
func (c *converter) itemLines(path string, items []item, src map[string]*entry, inflation *entry, dir string, extra map[string][]string) ([]string, error) {
	var out []string
	inflationUsed := false
	for _, it := range items {
		e := src[it.from]
		if e == nil || e.isNone() {
			continue
		}
		applied, err := c.applied(e, it.from)
		if err != nil {
			return nil, err
		}
		if applied == nil {
			if err := c.checkDir(path, e, dir); err != nil {
				return nil, err
			}
		} else if none(applied) {
			continue
		}
		out = append(out, extra[it.from]...)
		if e.dir == dir {
			for _, l := range e.lead {
				if strings.TrimSpace(l) == "" {
					continue
				}
				out = append(out, "    "+strings.TrimSpace(l))
			}
		}
		out = append(out, "    - name: "+it.name)
		if it.countsAs != "" {
			out = append(out, "      counts_as: "+it.countsAs)
		}
		out = append(out, "      charged_on: "+it.on)
		if applied != nil {
			out = append(out, "      "+it.rateKey+": "+applied.Flow())
		} else {
			out = append(out, e.render(6, it.rateKey)...)
		}
		if it.inflates && inflation != nil && !inflation.isNone() {
			inf, err := c.applied(inflation, "inflation")
			if err != nil {
				return nil, err
			}
			if inf == nil {
				if err := c.checkDir(path, inflation, dir); err != nil {
					return nil, err
				}
			}
			if !inflationUsed && inflation.dir == dir {
				for _, l := range inflation.lead {
					if strings.TrimSpace(l) != "" {
						out = append(out, "      "+strings.TrimSpace(l))
					}
				}
			}
			inflationUsed = true
			if inf != nil {
				out = append(out, "      inflation: "+inf.Flow())
			} else {
				out = append(out, inflation.render(6, "inflation")...)
			}
		}
		for _, p := range it.period {
			out = append(out, "      "+p)
		}
	}
	return out, nil
}

// errOperator is the refusal of an old key's operator over a base value
// that cannot take it.
func errOperator(e *entry, key, why string) error {
	return fmt.Errorf("%s %s is an operator over the base's value, and %s; an operator can't change one item of a list, so this file is not converted: restate the list in it by hand, each item with its own rate (or, for every expense at once, set expenses.scale)",
		oldName(key), valueText(e.rest), why)
}

// oldName is an old key's dotted name, for messages.
func oldName(key string) string {
	switch {
	case strings.HasPrefix(key, "acq."):
		return "expenses.acquisition." + strings.TrimPrefix(key, "acq.")
	case key == "up_to_target":
		return "commissions_on_premium.up_to_target_by_policy_year"
	case key == "excess":
		return "commissions_on_premium.excess_by_policy_year"
	case contains(oldExpense, key):
		return "expenses." + key
	}
	return "commissions." + key
}

// node is an entry's value as a tree.
func (e *entry) node() (*yamlx.Node, error) {
	text := "v:" + e.rest + "\n" + strings.Join(e.cont, "\n") + "\n"
	if e.indent > 0 {
		lines := strings.Split(text, "\n")
		for i := 1; i < len(lines); i++ {
			lines[i] = strings.TrimPrefix(lines[i], strings.Repeat(" ", e.indent))
		}
		text = strings.Join(lines, "\n")
	}
	root, err := yamlx.ParseText([]byte(unhide(text)), e.file)
	if err != nil {
		return nil, err
	}
	return root.Get("v"), nil
}

// applied is, for an entry written as an operator over the base's value
// (key's, in the file's base chain), that value with the operator applied
// (yamlx.ApplyOperator: what an operator written over it would give); nil
// for an entry that is not an operator.
func (c *converter) applied(e *entry, key string) (*yamlx.Node, error) {
	n, err := e.node()
	if err != nil {
		return nil, err
	}
	ops, ok, err := yamlx.PendingOps(n, oldName(key))
	if !ok {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	d := c.files[e.file]
	if d == nil || d.extends == "" {
		return nil, errOperator(e, key, "the file extends nothing")
	}
	base, err := c.load(d.extends)
	if err != nil {
		return nil, err
	}
	s, err := c.resolved(base)
	if err != nil {
		return nil, err
	}
	be := s.expense[key]
	if be == nil {
		be = s.commission[key]
	}
	if be == nil {
		return nil, errOperator(e, key, "the base does not set it")
	}
	bn, err := c.applied(be, key)
	if err != nil {
		return nil, err
	}
	if bn == nil {
		if bn, err = be.node(); err != nil {
			return nil, err
		}
		if bn == nil || bn.Kind == yamlx.NullNode {
			return nil, errOperator(e, key, "the base leaves it blank")
		}
		if be.dir != filepath.Dir(e.file) && bn.Flow() != "" && (strings.Contains(bn.Flow(), "from_table") || strings.Contains(bn.Flow(), ".csv")) {
			return nil, errOperator(e, key, "the base's value names a file in another folder")
		}
	}
	for _, op := range ops {
		if bn, err = yamlx.ApplyOperator(bn, op, oldName(key)); err != nil {
			return nil, errOperator(e, key, "the base's value cannot take it ("+err.Error()+")")
		}
	}
	return bn, nil
}

// none reports whether a resolved value is none (0 or an empty list).
func none(n *yamlx.Node) bool {
	f := n.Flow()
	return f == "[]" || n.Kind == yamlx.ScalarNode && !n.IsStr && strings.Trim(f, "0.") == "" && strings.Contains(f, "0")
}

// checkDir refuses a value read from another folder's file that names a
// file (its path would be relative to the other folder).
func (c *converter) checkDir(path string, e *entry, dir string) error {
	if e.dir == dir {
		return nil
	}
	text := e.rest + strings.Join(e.cont, "\n")
	if strings.Contains(text, "from_table") || strings.Contains(text, ".csv") {
		return fmt.Errorf("a value from %s names a file relative to its folder; move it by hand", e.dir)
	}
	if regexp.MustCompile(`\b(times|plus|add|minus|scale)\b`).MatchString(text) {
		c.warnings = append(c.warnings, fmt.Sprintf("%s: a value from the base applies an operator; check it", path))
	}
	return nil
}

func (c *converter) convert(p string) ([]byte, bool, error) {
	d, err := c.load(p)
	if err != nil {
		return nil, false, err
	}
	dir := filepath.Dir(d.path)
	ownExp, ownComm := entriesOf(d)
	if len(ownExp) == 0 && len(ownComm) == 0 {
		return nil, false, nil
	}
	src, err := c.resolved(d)
	if err != nil {
		return nil, false, err
	}
	lines := slices(d.lines)
	type edit struct {
		start, end int
		with       []string
	}
	var edits []edit

	// The UL blocks lose commissions_on_premium.
	for _, ul := range ulBlocks {
		b := topBlock(lines, ul)
		if b == nil {
			continue
		}
		if e := find(b.entries, "commissions_on_premium"); e != nil {
			s, n := locate(lines, b, e)
			edits = append(edits, edit{s, s + n, nil})
		}
	}

	if len(ownExp) > 0 {
		b := topBlock(lines, "expenses")
		var acqLead map[string][]string
		if b != nil {
			if a := find(b.entries, "acquisition"); a != nil && a.dir == dir {
				if cm := comment(a.rest); cm != "" {
					first := firstSet(expenseItems[:3], src.expense)
					if first != "" {
						acqLead = map[string][]string{first: {"    " + cm}}
					}
				}
			}
		}
		items, err := c.itemLines(p, expenseItems, src.expense, src.expense["inflation"], dir, acqLead)
		if err != nil {
			return nil, false, err
		}
		var body []string
		if len(items) > 0 {
			body = append([]string{"  items:"}, items...)
		} else {
			body = []string{"  items: []"}
		}
		if b != nil {
			for _, e := range b.entries {
				if contains(oldExpense, e.key) {
					continue
				}
				body = append(body, e.lead...)
				body = append(body, e.render(2, e.key)...)
			}
			body = append(body, b.trailing...)
			edits = append(edits, edit{b.start + 1, b.end, body})
		}
	}

	needComm := len(ownComm) > 0
	if needComm {
		items, err := c.itemLines(p, commissionItems, src.commission, nil, dir, nil)
		if err != nil {
			return nil, false, err
		}
		b := topBlock(lines, "commissions")
		var body []string
		switch {
		case len(items) > 0:
			body = append([]string{"  items:"}, items...)
		case b != nil:
			body = []string{"  items: []"}
		}
		if b != nil {
			for _, e := range b.entries {
				if contains(oldCommission, e.key) {
					continue
				}
				body = append(body, e.lead...)
				body = append(body, e.render(2, e.key)...)
			}
			body = append(body, b.trailing...)
			edits = append(edits, edit{b.start + 1, b.end, body})
		} else if len(body) > 0 {
			// A new commissions block: after the expenses block, else
			// before the first UL block.
			at := -1
			if e := topBlock(lines, "expenses"); e != nil {
				at = e.end
			} else {
				for _, ul := range ulBlocks {
					if u := topBlock(lines, ul); u != nil {
						at = u.start
						break
					}
				}
			}
			if at < 0 {
				return nil, false, fmt.Errorf("nowhere to put the commissions block")
			}
			ins := append([]string{"commissions:"}, body...)
			if at < len(lines) && strings.TrimSpace(lines[at-1]) != "" {
				ins = append([]string{""}, ins...)
			}
			edits = append(edits, edit{at, at, ins})
		}
	}

	// Apply the edits from the last.
	for i := 0; i < len(edits); i++ {
		for j := i + 1; j < len(edits); j++ {
			if edits[j].start > edits[i].start {
				edits[i], edits[j] = edits[j], edits[i]
			}
		}
	}
	for _, e := range edits {
		lines = append(lines[:e.start], append(slices(e.with), lines[e.end:]...)...)
	}
	text := strings.Join(lines, "\n")
	var check any
	if err := yaml.Unmarshal([]byte(text), &check); err != nil {
		return nil, false, fmt.Errorf("the converted file does not read: %w\n%s", err, text)
	}
	return []byte(unhide(text)), !bytes.Equal([]byte(unhide(text)), []byte(unhide(strings.Join(d.lines, "\n")))), nil
}

func slices(xs []string) []string { return append([]string(nil), xs...) }

func comment(rest string) string {
	if i := strings.Index(rest, "#"); i >= 0 {
		return strings.TrimSpace(rest[i:])
	}
	return ""
}

func firstSet(items []item, src map[string]*entry) string {
	for _, it := range items {
		if e := src[it.from]; e != nil && !e.isNone() {
			return it.from
		}
	}
	return ""
}

// locate is the line index and count of entry e of block b, its leading
// lines included.
func locate(lines []string, b *block, e *entry) (int, int) {
	i := b.start + 1
	for _, x := range b.entries {
		n := len(x.lead) + 1 + len(x.cont)
		if x == e {
			return i, n
		}
		i += n
	}
	panic("entry not in block")
}
