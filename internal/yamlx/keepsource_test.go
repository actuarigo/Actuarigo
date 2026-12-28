package yamlx

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func keep(t *testing.T, before, proposed, want string) {
	t.Helper()
	if got := KeepSource([]byte(before), []byte(proposed), nil); string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A save writes a list whole, in its own order and spelling: the file
// keeps its own but for the value changed.
func TestKeepSourceList(t *testing.T) {
	before := "treaties:\n  - name: a\n    share: 0.40   # board\n  - name: b\n    # on what a leaves\n    retained: true    # once\n    rates:\n      table: t.csv   # made up\n      scalar: 1.00\n"
	keep(t, before,
		"treaties:\n  - name: a\n    share: 0.2\n  - name: b\n    rates: {table: t.csv, scalar: 2}\n    retained: true\n",
		strings.NewReplacer("0.40", "0.2", "1.00", "2").Replace(before))
}

// A value of another kind is written as the save has it; a one-line map
// with settings taken out and put in keeps the save's order.
func TestKeepSourceOtherKind(t *testing.T) {
	keep(t, "a:\n  - {plan: X, value: [1.0, 2.0]}\n  - {value: [3.0]}\n", "a: [1, 2]\n", "a: [1, 2]\n")
	keep(t, "c:\n  renewal: {tenor: 5y, scalar: 1.0, spread: -0.0100}   # set yearly\n",
		"c:\n  renewal: {earned_rate: {portfolio: ALL}, spread: -0.01}\n",
		"c:\n  renewal: {earned_rate: {portfolio: ALL}, spread: -0.0100}   # set yearly\n")
}

// A list of blocks a save adds to an item stays one, at the item's place.
func TestKeepSourceAddedList(t *testing.T) {
	keep(t, "c:\n- name: x   # own\n  type: e\n", "c:\n  - name: x\n    type: e\n    flows:\n      - file: a.csv\n        layout: a.yaml\n",
		"c:\n- name: x   # own\n  type: e\n  flows:\n    - file: a.csv\n      layout: a.yaml\n")
	keep(t, "c: []\n", "c:\n  - name: x\n    type: e\n", "c:\n  - name: x\n    type: e\n")
}

// Identical rows: none is in doubt while their text is the same, or their
// order tells them apart.
func TestKeepSourceIdenticalRows(t *testing.T) {
	rows := func(r ...string) string { return "scalar:\n  - " + strings.Join(r, "\n  - ") + "\n" }
	male, plan, all := "{sex: male, value: 0.8}", "{plan: T10, value: 0.90}   # study", "{value: 1.10}"
	bare := func(s string) string {
		return strings.NewReplacer("   # study", "", "   # one", "", "   # two", "", "0.90", "0.9", "1.10", "1.1").Replace(s)
	}
	one, two := male+"   # one", male+"   # two"
	for _, c := range []struct{ was, is []string }{
		{[]string{male, male, plan, all}, []string{male, male, all}},             // another removed
		{[]string{male, male, plan, all}, []string{male, plan, all}},             // a copy removed
		{[]string{male, male, plan, all}, []string{male, male, male, plan, all}}, // a copy added
		{[]string{one, two, plan, all}, []string{one, two, all}},
		{[]string{one, plan, two, all}, []string{plan, two, all}}, // the order says which
		{[]string{one, plan, two, all}, []string{one, plan, all}},
	} {
		keep(t, rows(c.was...), bare(rows(c.is...)), rows(c.is...))
	}
	// Two notes and nothing to tell the rows apart: the one the save took
	// out goes; not known, the first stays. A row's value changed in the
	// same save makes no difference.
	three, other := male+"   # three", "{sex: male, value: 0.7}"
	for _, c := range []struct {
		was, page []string
		gone      []int
		is        []string
	}{
		{[]string{one, two, all}, []string{one, all}, nil, []string{one, all}},
		{[]string{one, two, all}, []string{one, all}, []int{0}, []string{two, all}},
		{[]string{one, two, all}, []string{one, all}, []int{1}, []string{one, all}},
		{[]string{one, two, three, all}, []string{one, two, all}, []int{1}, []string{one, three, all}},
		{[]string{one, two, three, all}, []string{one, all}, []int{0, 1}, []string{three, all}},
		{[]string{male, two, three, all}, []string{male, all}, nil, []string{two, all}},
		{[]string{one, two, all}, []string{one, all}, []int{0, 2}, []string{one, all}}, // not this save's
		{[]string{one, two, plan}, []string{other, plan}, nil, []string{other + "   # one", plan}},
		{[]string{one, two, plan}, []string{other, plan}, []int{0}, []string{other + "   # two", plan}},
		{[]string{one, two, three, plan}, []string{other, male, plan}, []int{1}, []string{other + "   # one", three, plan}},
	} {
		got := KeepSource([]byte(rows(c.was...)), []byte(strings.ReplaceAll(bare(rows(c.page...)), "   # three", "")), Removed{"scalar": c.gone})
		if want := rows(c.is...); string(got) != want {
			t.Errorf("%v removed %v:\n%swant\n%s", c.was, c.gone, got, want)
		}
	}
}

// A long list is compared in bounded memory and time, one row changed or
// every one.
func TestKeepSourceLongList(t *testing.T) {
	const n = 2500
	text := func(value func(i int) string, note bool) string {
		var b strings.Builder
		b.WriteString("r:\n")
		for i := range n {
			fmt.Fprintf(&b, "  - {plan: P%d, value: %s}", i, value(i))
			if note {
				fmt.Fprintf(&b, "   # n%d", i)
			}
			b.WriteString("\n")
		}
		return b.String()
	}
	long := func(int) string { return "0.50" }
	before := text(long, true)
	keep(t, before, strings.Replace(text(func(int) string { return "0.5" }, false), "P1500, value: 0.5}", "P1500, value: 0.7}", 1),
		strings.Replace(before, "P1500, value: 0.50}", "P1500, value: 0.7}", 1))
	keep(t, before, text(func(int) string { return "0.7" }, false), strings.ReplaceAll(before, "0.50", "0.7"))
	same := "r:\n" + strings.Repeat("  - {value: 1.0, plan: A}   # n\n", n)
	keep(t, same, "r:\n"+strings.Repeat("  - {value: 1, plan: A}\n", n-1), "r:\n"+strings.Repeat("  - {value: 1.0, plan: A}   # n\n", n-1))
}

// A byte-order mark stays first, and the format_version line after it is
// the file's one.
func TestVersionAfterByteOrderMark(t *testing.T) {
	const mark = "\ufeff"
	for raw, want := range map[string]string{
		mark + "format_version: 2   # shape\na: 1\n": mark + "format_version: 2   # shape\na: 1\n",
		mark + "format_version: 1\na: 1\n":           mark + "format_version: 2\na: 1\n",
		mark + "a: 1\n":                              mark + "format_version: 2\n\na: 1\n",
	} {
		got, err := SetVersion([]byte(raw), 2)
		if err != nil || string(got) != want {
			t.Errorf("%q: %q, %v", raw, got, err)
		}
		if v, err := Version(got); v != 2 || err != nil {
			t.Errorf("%q: version %d, %v", got, v, err)
		}
	}
}

// A row's copy, written in another form and without a note, taken out
// again: the row that was there stays, a note on either copy kept.
func TestKeepSourceCopyRemoved(t *testing.T) {
	for _, c := range [][2]string{
		{"r:\n  - {a: 1, v: 0.80}\n  - a: 1\n    v: 0.8\n  - {v: 3}\n", "r:\n  - {a: 1, v: 0.80}\n  - {v: 3}\n"},
		{"r:\n  - {a: 1, v: 0.80}\n  - {a: 1, v: 0.8}   # June\n  - {v: 3}\n", "r:\n  - {a: 1, v: 0.8}   # June\n  - {v: 3}\n"},
	} {
		keep(t, c[0], "r:\n  - {a: 1, v: 0.8}\n  - {v: 3}\n", c[1])
	}
	// A row added beside rows on one line each is on one line.
	keep(t, "r:\n  - {a: 1, v: 0.80}\n", "r:\n  - a: 1\n    v: 0.8\n  - a: 2\n    v: 3\n", "r:\n  - {a: 1, v: 0.80}\n  - {a: 2, v: 3}\n")
}

// A number whose shortest form is an exponent stays a number.
func TestKeepSourceSmallNumber(t *testing.T) {
	before := "r:\n  - {a: 1, v: 0.0001}   # one\n  - {a: 2, v: 0.80}   # two\n"
	for _, v := range []string{"0.00005", "0.000000012", "123456789012.0"} {
		keep(t, before, "r:\n  - {a: 1, v: "+v+"}\n  - {a: 2, v: 0.8}\n", strings.Replace(before, "0.0001", v, 1))
	}
}

// A note goes with its own row: not to one put in its place, nor, where
// rows have their comments above them, to the row that comes first.
func TestKeepSourceNotesStayWithRows(t *testing.T) {
	keep(t, "r:\n  - {p: 1, v: 1}   # n1\n  - {p: 2, v: 2}   # n2\n  - {p: 3, v: 3}   # n3\n",
		"r:\n  - {p: 3, v: 3}\n  - {q: 9, v: 9}\n  - {p: 1, v: 1}\n",
		"r:\n  - {p: 3, v: 3}   # n3\n  - {q: 9, v: 9}\n  - {p: 1, v: 1}   # n1\n")
	own := "r:\n  # one\n  - {p: 1, v: 1}\n  # two\n  - {p: 2, v: 2}\n"
	keep(t, own, "r:\n  - {p: 2, v: 2}\n  - {p: 1, v: 1}\n", "r:\n  # two\n  - {p: 2, v: 2}\n  # one\n  - {p: 1, v: 1}\n")
	keep(t, own, "r:\n  - {p: 2, v: 2}\n", "r:\n  # two\n  - {p: 2, v: 2}\n")
	// One above the first row alone heads the list.
	keep(t, "r:\n  # by plan\n  - {p: 1, v: 1}\n  - {p: 2, v: 2}\n", "r:\n  - {p: 2, v: 2}\n", "r:\n  # by plan\n  - {p: 2, v: 2}\n")
}

// Random saves of a list of noted rules, rows added, removed, moved and
// edited together: a row left alone keeps its line, one whose value alone
// changed its note, and no note goes to another row.
func TestKeepSourceRandomSaves(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	type row struct{ plan, value int }
	for n := range 3000 {
		var was []row
		line := map[int]string{}
		before := "r:\n"
		for p := range 2 + r.IntN(6) {
			w := row{p, r.IntN(4)}
			was = append(was, w)
			line[p] = fmt.Sprintf("  - {plan: P%d,  value: %d.50}   # n%d\n", p, w.value, p)
			before += line[p]
		}
		var is []row
		for _, w := range was {
			switch r.IntN(5) {
			case 0: // removed
			case 1:
				is = append(is, row{w.plan, w.value + 10})
			default:
				is = append(is, w)
			}
		}
		for i := range r.IntN(3) {
			is = slices.Insert(is, r.IntN(len(is)+1), row{100 + i, 20 + i})
		}
		if r.IntN(2) == 0 {
			r.Shuffle(len(is), func(i, j int) { is[i], is[j] = is[j], is[i] })
		}
		if len(is) == 0 {
			continue
		}
		proposed, want := "r:\n", "r:\n"
		for _, w := range is {
			text := fmt.Sprintf("  - {plan: P%d, value: %d.5}\n", w.plan, w.value)
			proposed += text
			switch {
			case w.plan >= 100:
				want += text
			case w == was[w.plan]:
				want += line[w.plan]
			default:
				want += fmt.Sprintf("  - {plan: P%d,  value: %d.5}   # n%d\n", w.plan, w.value, w.plan)
			}
		}
		got := KeepSource([]byte(before), []byte(proposed), nil)
		if string(got) != want {
			t.Fatalf("save %d\nfile\n%sgot\n%swant\n%s", n, before, got, want)
		}
	}
}

// Numbers compare as the loaders read them, whatever their spelling: one
// left alone keeps it, and one changed to what another reader would make
// of the old text is written.
func TestKeepSourceNumberSpellings(t *testing.T) {
	before := "r:\n  - {a: 1, v: 1e-3}\n  - {a: 2, v: 010}\n  - {a: 3, v: +5}\n  - {a: 4, v: 1_000}\n  - {a: 5, v: 150.00}\n"
	same := "r:\n  - {a: 1, v: 0.001}\n  - {a: 2, v: 10}\n  - {a: 3, v: 5}\n  - {a: 4, v: 1000}\n  - {a: 5, v: 150}\n"
	keep(t, before, same, before)
	keep(t, before, strings.Replace(same, "0.001", "0.002", 1), strings.Replace(before, "1e-3", "0.002", 1))
	keep(t, before, strings.Replace(same, "v: 10}", "v: 8}", 1), strings.Replace(before, "010", "8", 1))
	// Quoted, it is text.
	keep(t, "r:\n  - {plan: \"1e3\", v: 1.0}\n", "r:\n  - {plan: 1000, v: 1}\n", "r:\n  - {plan: 1000, v: 1.0}\n")
}

// A block written anew with a key put first keeps the note on its line and
// the comment above what was its first.
func TestKeepSourceBlockNote(t *testing.T) {
	keep(t, "a:\n  g:   # of g\n    # of x\n    x: 1.0\n", "a:\n  g:\n    w: 2\n    x: 1\n", "a:\n  g:   # of g\n    # of x\n    w: 2\n    x: 1.0\n")
}

// A block of one value, written anew with another, keeps the value's note.
func TestKeepSourceOneValueNote(t *testing.T) {
	keep(t, "a:\n  f: 0.0120   # ours\nb: 1\n", "a:\n  f: 0.013\nb: 1\n", "a:\n  f: 0.013   # ours\nb: 1\n")
	keep(t, "a:\n  f: 0.0120   # ours\n", "a:\n  f: ~\n", "a:\n  f: ~   # ours\n")
	keep(t, "a:\n  f: 1.20   # ours\n", "a:\n  f: 1.3    # ours\n", "a:\n  f: 1.3    # ours\n") // in its column, as patched
}

// A number of a list changed in place keeps its note, its neighbors theirs.
func TestKeepSourceNumberList(t *testing.T) {
	before := "r:\n  - 0.070   # year 1\n  - 0.070   # year 2\n  - 0.050   # after\n"
	keep(t, before, "r: [0.07, 0.06, 0.05]\n", strings.Replace(before, "0.070   # year 2", "0.06   # year 2", 1))
	keep(t, "r: [1.00,1.00,1.30]   # by year\n", "r: [1, 2, 1.3]\n", "r: [1.00,2,1.30]   # by year\n")
}

// A key a save adds keeps the quotes it needs.
func TestKeepSourceQuotedKeys(t *testing.T) {
	keep(t, "f:\n  s: {v: {\"1\": M}}   # sex\n", "f:\n  s: {v: {\"1\": M, \"3\": F, 'a: b': F}}\n", "f:\n  s: {v: {\"1\": M, \"3\": F, \"a: b\": F}}   # sex\n")
	keep(t, "f:\n  s: {v: {\"1\": M, \"2\": F}}   # sex\n", "f:\n  s: {v: {\"1\": M, \"3\": F}}\n", "f:\n  s: {v: {\"1\": M, \"3\": F}}   # sex\n")
	keep(t, "f:\n  s:\n    \"1\": M   # men\n", "f:\n  s:\n    \"1\": M\n    \"3\": F\n", "f:\n  s:\n    \"1\": M   # men\n    \"3\": F\n")
	// A date needs none.
	keep(t, "c: {2026-01-31: 1.0}   # by close\n", "c: {2026-01-31: 1, \"2026-02-28\": 2}\n", "c: {2026-01-31: 1.0, 2026-02-28: 2}   # by close\n")
}

// Only numbers compare across spellings: text that reads as one, and a rule
// that says one, are other values, written as the save has them.
func TestKeepSourceOtherForms(t *testing.T) {
	for _, c := range [][2]string{{"2", `"2"`}, {`"2"`, "2"}, {"true", `"true"`}, {`"true"`, "true"}, {"[{value: 0.80}]", "0.8"}, {"0.80", "[{value: 0.8}]"}} {
		keep(t, "r:\n  - {a: "+c[0]+", b: 1.0}   # n\n", "r:\n  - {a: "+c[1]+", b: 1}\n", "r:\n  - {a: "+c[1]+", b: 1.0}   # n\n")
	}
}
