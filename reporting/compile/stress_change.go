package compile

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// A stress declared by what it changes (plan.StressDecl.Change, EB1a): the
// engine writes its sensitivity file and the file's every-product
// assumptions file itself, from the shock the member reads, in the form a
// package's stress files had (sensitivities: [{name, all_lines}], the
// target's operator; an expense items change, each line's own file:
// ExpenseItemsKey). The files are named by their content, so members
// with the same shock share them, and so share their lines' stressed
// projections by key; a re-run (Verify) writes the same bytes.

// stressChange is the stress declared by its change of the name, in the
// step's plan or its basis's, nil for none.
func stressChange(fs *fstep, name string) *plan.StressDecl {
	if d := fs.p.StressChange(name); d != nil {
		return d
	}
	if fs.b != nil && fs.b.plan != nil {
		return fs.b.plan.StressChange(name)
	}
	return nil
}

// StressMultiplier is the operand a change applies for a shock: 1 + shock
// (up) or 1 − shock (down) for times; the shock or minus it for plus. The
// shock is taken as the decimal it is written as, so 0.40 up is 1.4
// exactly as typed.
func StressMultiplier(c *plan.StressComparisonDecl, shock float64) (float64, error) {
	r, ok := new(big.Rat).SetString(yamlx.FormatNumber(shock))
	if !ok {
		return 0, fmt.Errorf("shock %v is not a number", shock)
	}
	if c.Direction == "down" {
		r.Neg(r)
	}
	if c.Operator == "times" {
		r.Add(r, big.NewRat(1, 1))
	}
	f, _ := r.Float64()
	return f, nil
}

// stressShock is the shock the member of fs reads for d, or why it reads
// none (the member's setting requirement: a block with no shock and no
// default keeps the requirement its lapse cost has).
func (c *compiler) stressShock(fs *fstep, d *plan.StressDecl) (float64, string) {
	name := d.ShockSetting
	settings := fs.settings
	if settingDecls(fs.p)[name].Per != "" {
		member := fs.memberContext
		if member == "" {
			member = fs.shockMember // an assumption cell's member (cellNodes)
		}
		local, why := structureSettingsForMemberReads(fs, member, []string{name}, c.model.Structure())
		if why != "" {
			return 0, why
		}
		settings = local.settings
	}
	v, ok := settings[name]
	if !ok {
		return 0, fmt.Sprintf("setting %s of %s is not set: %s not computed", name, fs.p.Regime, fs.id)
	}
	x, ok := yamlx.YAMLNumber(v)
	if !ok {
		return 0, fmt.Sprintf("setting %s of %s: %v is not a number: %s not computed", name, fs.p.Regime, v, fs.id)
	}
	return x, ""
}

// takenChange is a change of several keys (targets:) with only the keys a
// line of the model takes: the engine refuses an all-lines file that
// changes a key no line of the run has (an account value expense on a
// model with no account value product). A single target is as declared.
func (c *compiler) takenChange(d *plan.StressComparisonDecl) *plan.StressComparisonDecl {
	if len(d.Targets) == 0 {
		return d
	}
	out := *d
	out.Targets = slices.DeleteFunc(slices.Clone(d.Targets), func(k string) bool {
		return !slices.ContainsFunc(c.model.Lines(), func(l projection.Line) bool { return projection.TakesKey(l.Product, k) })
	})
	if len(out.Targets) == 0 {
		return d
	}
	return &out
}

// stressChangeFile is the sensitivity file the engine writes for the
// member of fs under d, or why the member has none.
func (c *compiler) stressChangeFile(fs *fstep, d *plan.StressDecl) (string, string, error) {
	shock, why := c.stressShock(fs, d)
	if why != "" {
		return "", why, nil
	}
	multiplier, err := StressMultiplier(d.Change, shock)
	if err != nil {
		return "", err.Error(), nil
	}
	dir := c.stressFolder()
	change := c.takenChange(d.Change)
	head := fmt.Sprintf("# Written by the engine: %s, setting %s = %s, %s %s.\n%s: 2\nsensitivities:\n",
		d.Name, d.ShockSetting, yamlx.FormatNumber(shock), strings.Join(d.Change.Keys(), ", "), operandText(d.Change.Operator, multiplier), yamlx.FormatVersionKey)
	var parts []stressPart // the files the sensitivity file names, by suffix
	var entry func(stem string) string
	if slices.Equal(change.Keys(), []string{ExpenseItemsKey}) {
		if parts, err = c.expenseItemsOverlays(dir, change, multiplier); err != nil {
			return "", err.Error(), nil
		}
		entry = func(stem string) string {
			names := make([]string, len(parts))
			for i, p := range parts {
				names[i] = p.line + ": " + stem + p.suffix
			}
			return fmt.Sprintf("  - {name: %s, lines: {%s}}\n", d.Name, strings.Join(names, ", "))
		}
	} else {
		parts = []stressPart{{suffix: ".lines.yaml", data: stressOverlay(change, multiplier)}}
		entry = func(stem string) string {
			return fmt.Sprintf("  - {name: %s, all_lines: %s}\n", d.Name, stem+".lines.yaml")
		}
	}
	h := sha256.New()
	for _, p := range parts {
		h.Write(p.data)
	}
	stem := d.Name + "." + hex.EncodeToString(h.Sum(nil))[:12]
	sens := []byte(head + entry(stem))
	file := filepath.Join(dir, stem+".yaml")
	if c.stressWritten == nil {
		c.stressWritten = map[string]bool{}
	}
	if !c.stressWritten[file] {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", "", err
		}
		files := make([]stressPart, 0, len(parts)+1)
		for _, p := range parts {
			files = append(files, stressPart{suffix: filepath.Join(dir, stem+p.suffix), data: p.data})
		}
		for _, f := range append(files, stressPart{suffix: file, data: sens}) {
			if got, err := os.ReadFile(f.suffix); err != nil || !bytes.Equal(got, f.data) {
				if err := yamlx.WriteFileAtomic(f.suffix, f.data, 0o644); err != nil {
					return "", "", err
				}
			}
			// A signed close holds them: they go into the period's store.
			if c.in.Blobs != nil {
				if _, _, err := c.in.Blobs.Put(bytes.NewReader(f.data)); err != nil {
					return "", "", err
				}
			}
		}
		c.stressWritten[file] = true
	}
	return file, "", nil
}

// stressPart is one file a stress's sensitivity file names: its name's
// suffix after the stem, its content and, for a line's own file, the line.
type stressPart struct {
	suffix, line string
	data         []byte
}

// ExpenseItemsKey is the change of the maintenance expenses: each expense
// item that counts as maintenance (counts_as blank or maintenance) has its
// rate (rate or rate_by_policy_year) changed, acquisition items and the
// premium tax as they are. A list is replaced whole and an operator as an
// item's rate is refused, so the engine writes each line's own file: the line's
// list as its assumptions merge it, each maintenance rate resolved as an
// operator over it would be (yamlx.ApplyOperator: a number or a list
// pre-multiplied, a table or an in-force read keeping the operator in
// apply:), the file extending the line's assumptions. Every line is named,
// so a linked line reads its own list, not its parent's.
const ExpenseItemsKey = "expenses.items"

// expenseItemsOverlays are each line's file of an ExpenseItemsKey change
// (in the model's line order), written to be read from dir.
func (c *compiler) expenseItemsOverlays(dir string, change *plan.StressComparisonDecl, x float64) ([]stressPart, error) {
	op := yamlx.Op{Times: change.Operator == "times", Operand: x, Text: yamlx.FormatNumber(x)}
	to, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	var out []stressPart
	for _, l := range c.model.Lines() {
		if l.Assumptions == "" {
			continue
		}
		base, err := filepath.Abs(l.Assumptions)
		if err != nil {
			return nil, err
		}
		doc, err := runner.MergedLiability(base, to)
		if err != nil {
			return nil, fmt.Errorf("line %s: %w", l.Name, err)
		}
		extends := filepath.ToSlash(base)
		if rel, err := filepath.Rel(to, base); err == nil {
			extends = filepath.ToSlash(rel)
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%s: 2\nextends: %q\n", yamlx.FormatVersionKey, extends)
		if items := doc.At(ExpenseItemsKey); items != nil && items.Kind == yamlx.SeqNode && len(items.Items) > 0 {
			for i, it := range items.Items {
				if it.Kind != yamlx.MapNode {
					continue
				}
				if ca := it.Get("counts_as"); ca != nil && strings.EqualFold(strings.TrimSpace(ca.Str), "acquisition") {
					continue
				}
				for k, key := range it.Keys {
					if key != "rate" && key != "rate_by_policy_year" || it.Values[k].Kind == yamlx.NullNode {
						continue
					}
					r, err := yamlx.ApplyOperator(it.Values[k], op, fmt.Sprintf("%s[%d].%s", ExpenseItemsKey, i, key))
					if err != nil {
						return nil, fmt.Errorf("line %s: %w", l.Name, err)
					}
					it.Values[k] = r
				}
			}
			text, _ := items.Canonical()
			b.WriteString("expenses:\n  items:\n")
			for _, line := range strings.SplitAfter(strings.TrimSuffix(string(text), "\n"), "\n") {
				b.WriteString("    " + line)
			}
			b.WriteString("\n")
		}
		out = append(out, stressPart{suffix: "." + l.Name + ".yaml", line: l.Name, data: []byte(b.String())})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("the model has no lines with assumptions")
	}
	return out, nil
}

// stressFolder is where the engine writes the stress files: the period's
// work folder (removed after the run), else the scenario sets' folder,
// else a folder of the system's temporary folder (a compile outside a
// period: the GUI's checks), the files named by content either way.
func (c *compiler) stressFolder() string {
	switch {
	case c.in.Work != "":
		return filepath.Join(c.in.Work, "stresses")
	case c.in.ScenarioSets != "":
		return filepath.Join(c.in.ScenarioSets, "stresses")
	}
	return filepath.Join(os.TempDir(), "actuarigo-stresses")
}

// operandText is the operand in words, with at least two decimals as a
// multiplier is usually written (× 1.40).
func operandText(operator string, x float64) string {
	s := yamlx.FormatNumber(x)
	if !strings.ContainsAny(s, "eE") {
		whole, frac, _ := strings.Cut(s, ".")
		for len(frac) < 2 {
			frac += "0"
		}
		s = whole + "." + frac
	}
	if operator == "times" {
		return "× " + s
	}
	return "+ " + s
}

// stressOverlay is the every-product assumptions file: each target's
// operator, format_version 2 (lapse: {scalar: {times: 1.25}}); keys under
// one parent share its map, in the order declared.
func stressOverlay(c *plan.StressComparisonDecl, x float64) []byte {
	type node struct {
		keys []string
		kids map[string]*node
	}
	root := &node{kids: map[string]*node{}}
	for _, key := range c.Keys() {
		n := root
		for _, part := range strings.Split(key, ".") {
			kid := n.kids[part]
			if kid == nil {
				kid = &node{kids: map[string]*node{}}
				n.kids[part] = kid
				n.keys = append(n.keys, part)
			}
			n = kid
		}
	}
	leaf := fmt.Sprintf("{%s: %s}", c.Operator, yamlx.FormatNumber(x))
	var flow func(n *node) string
	flow = func(n *node) string {
		if len(n.keys) == 0 {
			return leaf
		}
		parts := make([]string, len(n.keys))
		for i, k := range n.keys {
			parts[i] = k + ": " + flow(n.kids[k])
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s: 2\n", yamlx.FormatVersionKey)
	for _, k := range root.keys {
		fmt.Fprintf(&b, "%s: %s\n", k, flow(root.kids[k]))
	}
	return []byte(b.String())
}

// changeWords are a declared change's assumption in plain words, for its
// read-back and its failure: the rates it scales, or "assumption".
func changeWords(c *plan.StressComparisonDecl) (text, failure string) {
	keys := c.Keys()
	if len(keys) == 0 {
		return "", "assumption"
	}
	head, _, _ := strings.Cut(keys[0], ".")
	for _, k := range keys[1:] {
		if h, _, _ := strings.Cut(k, "."); h != head {
			return strings.Join(keys, ", "), "assumption"
		}
	}
	switch head {
	case "lapse":
		return "lapse rates", "lapse rate"
	case "mortality":
		return "mortality rates", "mortality rate"
	case "expenses":
		return "expenses", "expense"
	}
	return strings.Join(keys, ", "), "assumption"
}

// StressChangeText is a declared change's read-back for one shock, in
// plain words: "lapse rates × 1.4", "mortality rates × 1.15", "expenses ×
// 1.10".
func StressChangeText(c *plan.StressComparisonDecl, shock float64) string {
	x, err := StressMultiplier(c, shock)
	if err != nil {
		return ""
	}
	what, _ := changeWords(c)
	return what + " " + operandText(c.Operator, x)
}

// StressChangeFailure is the requirement when the stress file the program
// writes for a declared change does not load for a member (an engine
// fault, never an input's): in plain words, naming neither the file nor
// the key it changes (EB3).
func StressChangeFailure(c *plan.StressComparisonDecl, member string) string {
	_, what := changeWords(c)
	way := map[string]string{"up": "increase", "down": "decrease"}[c.Direction]
	for _, prefix := range []string{"block=", "entity="} {
		member = strings.TrimPrefix(member, prefix)
	}
	where := ""
	if member != "" {
		where = " for " + member
	}
	return fmt.Sprintf("The %s %s stress the program applies could not be applied%s. This is a fault of the program, not of an input.", what, way, where)
}

// sensitivityFailure is the requirement when member m's sensitivity file
// sens does not load (err): a declared change's in plain words
// (StressChangeFailure), any other file's naming the file and the error.
func (c *compiler) sensitivityFailure(fs *fstep, m, sens string, err error) string {
	if s, ok := strings.CutPrefix(m, "stress="); ok {
		if d := stressChange(fs, s); d != nil {
			return StressChangeFailure(d.Change, fs.memberContext)
		}
	}
	return fmt.Sprintf("stress or overlay file %s does not load as a sensitivity file: %v", filepath.Base(sens), err)
}
