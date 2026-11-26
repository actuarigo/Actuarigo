package period

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// balancesPlan reads the opening tp per block (zero for a block the
// opening lacks) and writes the closing tp per block.
const balancesPlan = `format_version: 1
regime: t
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: opening, kind: balances, per: block, read: [tp], opening: {tp: zero_if_absent}}
  - {id: base, kind: run}
  - {id: pv, kind: derived, fn: pv_at_curve, per: block, of: [base], args: {curve: market.flat_test}}
  - {id: tp, kind: compose, fn: sum, level: block, per: block, of: [pv]}
  - {id: close, kind: balances, write: [tp]}
`

// strictPlan is balancesPlan with no zero_if_absent: a missing opening is a
// requirement.
var strictPlan = strings.Replace(balancesPlan, ", opening: {tp: zero_if_absent}", "", 1)

// chainFixture is fixture with two blocks (a: term, b: term_b) in entity
// re_bm, and a function that moves the model's valuation date.
func chainFixture(t *testing.T, plan string) (Model, *Folder, func(date string)) {
	t.Helper()
	m, setup := fixture(t, plan)
	dir := filepath.Dir(m.Projection)
	write(t, filepath.Join(dir, "blocks.yaml"), "format_version: 1\nblocks:\n"+
		"  - {name: a, entity: re_bm, fungibility: pooled, lines: [term]}\n"+
		"  - {name: b, entity: re_bm, fungibility: pooled, lines: [term_b]}\n")
	line := func(name string) string {
		return "  - name: " + name + "\n    product: term\n    inforce: inforce/term.csv\n    inforce_layout: inforce/layout.yaml\n    assumptions: term.yaml\n"
	}
	at := func(date string) {
		write(t, m.Projection, "valuation_date: "+date+"\nhorizon_years: 10\ntime_step: monthly\n"+
			"valuations: [{name: v, file: reporting.yaml}]\nstructure: {entities: entities.yaml, blocks: blocks.yaml}\nlines_of_business:\n"+line("term")+line("term_b"))
	}
	at("2026-01-31")
	return m, open(t, setup, m), at
}

func nodeOut(t *testing.T, dir, node string) *rungraph.NodeOutput {
	t.Helper()
	o, err := rungraph.ReadScalars(filepath.Join(dir, ResultsFolder), node)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func value(t *testing.T, dir, node string) float64 {
	t.Helper()
	o := nodeOut(t, dir, node)
	if len(o.Scalars) != 1 {
		t.Fatalf("%s: %+v", node, o.Scalars)
	}
	return o.Scalars[0].Value
}

func runSign(t *testing.T, p *Period) {
	t.Helper()
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("period %s: open %v failed %v", p.Date, res.Open, res.Failed)
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
}

// Close → open: the first period writes tp per block; the next period's
// read returns it with the same owners.
func TestBalancesCloseToOpen(t *testing.T) {
	m, f, at := chainFixture(t, balancesPlan)
	p1, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p1.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 {
		t.Fatalf("open: %v", res.Open)
	}
	// No prior, no import: zero_if_absent gives zero with a note.
	o := nodeOut(t, p1.Dir, "t/opening/block=a")
	if notes := withoutNotice(o.Notes); len(o.Scalars) != 1 || o.Scalars[0].Value != 0 || o.Scalars[0].Owner != "a" || o.Scalars[0].Level != "block" ||
		len(notes) != 1 || !strings.Contains(notes[0], "opening tp of block a is zero") {
		t.Errorf("opening on a first period: %+v", o)
	}
	if _, err := os.Stat(filepath.Join(p1.Dir, BalancesFile)); !os.IsNotExist(err) {
		t.Errorf("balances.csv before sign-off: %v", err)
	}
	if err := p1.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	tpA, tpB := value(t, p1.Dir, "t/tp/block=a"), value(t, p1.Dir, "t/tp/block=b")
	if tpA == 0 || tpB == 0 {
		t.Fatalf("tp %v %v", tpA, tpB)
	}
	rows, err := ReadBalances(filepath.Join(p1.Dir, BalancesFile))
	if err != nil {
		t.Fatal(err)
	}
	want := []compile.BalanceRow{
		{Basis: "t", Entity: "re_bm", Block: "a", Name: "tp", Kind: "amount", Value: tpA, Node: "t/tp/block=a"},
		{Basis: "t", Entity: "re_bm", Block: "b", Name: "tp", Kind: "amount", Value: tpB, Node: "t/tp/block=b"},
	}
	if !slices.Equal(rows, want) {
		t.Errorf("balances.csv:\n%+v\nwant\n%+v", rows, want)
	}
	if _, err := os.Stat(filepath.Join(p1.Dir, balancesRun)); !os.IsNotExist(err) {
		t.Errorf("balances.run.csv in a signed period: %v", err)
	}

	at("2026-02-28")
	p2, err := f.New(m, "2026-02-28", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	runSign(t, p2)
	for blk, v := range map[string]float64{"a": tpA, "b": tpB} {
		o := nodeOut(t, p2.Dir, "t/opening/block="+blk)
		if len(o.Scalars) != 1 || o.Scalars[0].Value != v || o.Scalars[0].Owner != blk || o.Scalars[0].Level != "block" || len(withoutNotice(o.Notes)) != 0 {
			t.Errorf("opening of block %s: %+v, want %v", blk, o, v)
		}
	}
	for _, d := range []string{"2026-01-31", "2026-02-28"} {
		if _, err := f.Verify(context.Background(), d); err != nil {
			t.Errorf("verify %s: %v", d, err)
		}
	}
	// A signed balances.csv edited: the period no longer verifies.
	path := filepath.Join(p1.Dir, BalancesFile)
	raw, _ := os.ReadFile(path)
	write(t, path, strings.Replace(string(raw), "amount", "count", 1))
	if _, err := f.Verify(context.Background(), "2026-01-31"); err == nil || !strings.Contains(err.Error(), "changed since sign-off") {
		t.Errorf("verify of an edited balances.csv: %v", err)
	}
}

// A missing opening is a requirement (never a silent zero); an opening
// import set on the period answers it.
func TestBalancesMissingOpening(t *testing.T) {
	m, f, _ := chainFixture(t, strictPlan)
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, s := range res.Open {
		if strings.Contains(s, "no opening tp for block a in basis t") || strings.Contains(s, "no opening tp for block b in basis t") {
			found++
		}
	}
	if found != 2 || !strings.Contains(strings.Join(res.Open, "\n"), "import opening balances") {
		t.Errorf("open: %v", res.Open)
	}
	if err := p.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "sign-off waits") {
		t.Errorf("sign with a missing opening: %v", err)
	}
	imp := write(t, filepath.Join(t.TempDir(), "opening.csv"), "basis,entity,block,unit,name,kind,value,ref,node\n"+
		"t,re_bm,a,,tp,amount,1250.5,,\nt,re_bm,b,,tp,amount,-3,,\n")
	bad := write(t, filepath.Join(t.TempDir(), "bad.csv"), "basis,entity,block,unit,name,kind,value,ref,node\nt,re_bm,a,,tp,amount,NaN,,\n")
	if err := p.SetOpening(bad); err == nil || !strings.Contains(err.Error(), "not a finite number") {
		t.Errorf("a NaN opening: %v", err)
	}
	if err := p.SetOpening(imp); err != nil {
		t.Fatal(err)
	}
	if err := p.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "run it first") {
		t.Errorf("sign after a new opening, before a run: %v", err)
	}
	runSign(t, p)
	if v := value(t, p.Dir, "t/opening/block=a"); v != 1250.5 {
		t.Errorf("opening a %v", v)
	}
	if v := value(t, p.Dir, "t/opening/block=b"); v != -3 {
		t.Errorf("opening b %v", v)
	}
	if _, err := f.Verify(context.Background(), "2026-01-31"); err != nil {
		t.Error(err)
	}
}

// An opening import given at New on a first period is stored by hash in
// the period's inputs, and survives Refresh.
func TestBalancesOpeningImportAtNew(t *testing.T) {
	m, f, _ := chainFixture(t, strictPlan)
	// A bad import is refused at New.
	m.Opening = write(t, filepath.Join(t.TempDir(), "bad.csv"), "basis,name\n")
	if _, err := f.New(m, "2026-01-31", ""); err == nil || !strings.Contains(err.Error(), "opening balances") {
		t.Errorf("bad import: %v", err)
	}
	m.Opening = write(t, filepath.Join(t.TempDir(), "opening.csv"), "basis,entity,block,unit,name,kind,value,ref,node\n"+
		"t,re_bm,a,,tp,amount,7,,\nt,re_bm,b,,tp,amount,8,,\nother,re_bm,,,csm,amount,1,,\n")
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	opening := func() []Input {
		in, err := p.Inputs()
		if err != nil {
			t.Fatal(err)
		}
		var out []Input
		for _, r := range in {
			if r.Role == RoleOpening {
				out = append(out, r)
			}
		}
		return out
	}
	got := opening()
	if len(got) != 1 || got[0].File != m.Opening || !f.st.Has(got[0].Hash) || len(p.Meta.Inputs[RoleOpening]) != 1 {
		t.Fatalf("opening inputs: %+v %v", got, p.Meta.Inputs[RoleOpening])
	}
	files, _ := p.Files()
	if err := p.Refresh(files); err != nil {
		t.Fatal(err)
	}
	if again := opening(); len(again) != 1 || again[0].Hash != got[0].Hash {
		t.Errorf("after refresh: %+v", again)
	}
	runSign(t, p)
	if v := value(t, p.Dir, "t/opening/block=a"); v != 7 {
		t.Errorf("opening a %v", v)
	}
}

// Restating the prior changes the read node's key; the successor's re-run
// reads the restated close and records it. While the prior is open, the
// opening is a requirement; a signed successor no longer verifies.
func TestBalancesRestatement(t *testing.T) {
	m, f, at := chainFixture(t, balancesPlan)
	p1, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	runSign(t, p1)
	h1, _ := p1.Signed()
	at("2026-02-28")
	p2, err := f.New(m, "2026-02-28", "2026-01-31")
	if err != nil {
		t.Fatal(err)
	}
	runSign(t, p2)
	k1 := nodeOut(t, p2.Dir, "t/opening/block=a").Key
	if p2.Meta.PriorSigned != h1 {
		t.Errorf("prior_signed %q, want %q", p2.Meta.PriorSigned, h1)
	}
	if _, err := f.Verify(context.Background(), "2026-02-28"); err != nil {
		t.Fatal(err)
	}
	// Re-open the prior (VB01_7a's Reopen, by hand: rename, drop SIGNED).
	reopen := func(date string) *Period {
		t.Helper()
		if err := os.Rename(filepath.Join(f.Dir, date), filepath.Join(f.Dir, date+".tmp")); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(filepath.Join(f.Dir, date+".tmp", SignedFile)); err != nil {
			t.Fatal(err)
		}
		p, err := f.Get(date)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	p1 = reopen("2026-01-31")
	if _, err := f.Verify(context.Background(), "2026-02-28"); err == nil || !strings.Contains(err.Error(), "re-opened or restated") {
		t.Errorf("verify on a re-opened prior: %v", err)
	}
	p2 = reopen("2026-02-28")
	// The run proceeds while the prior is open (VB01_11e): re-opened by
	// hand, it recorded no last signed close, so the opening is a
	// requirement, prior_signed is empty and sign-off waits.
	res, err := p2.Run(context.Background())
	if err != nil {
		t.Fatalf("run with the prior re-opened: %v", err)
	}
	if !slices.ContainsFunc(res.Open, func(s string) bool {
		return strings.Contains(s, "the prior period 2026-01-31 is not signed: its closing balances are not final")
	}) {
		t.Errorf("run with the prior re-opened: open %v", res.Open)
	}
	if p2.Meta.PriorSigned != "" {
		t.Errorf("prior_signed %q on no close", p2.Meta.PriorSigned)
	}
	if err := p2.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "sign-off waits") {
		t.Errorf("sign with the prior re-opened: %v", err)
	}
	// Re-sign the prior (a new SIGNED: another signer), re-run the successor.
	if _, err := p1.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := p1.Sign("B. Actuary"); err != nil {
		t.Fatal(err)
	}
	h2, _ := p1.Signed()
	if h2 == h1 {
		t.Fatal("the restated prior has the same SIGNED")
	}
	// Run the successor on that close, then restate the prior under it:
	// sign-off waits while the prior is open, and after it is re-signed,
	// until the successor is re-run.
	if _, err := p2.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	p1 = reopen("2026-01-31")
	if err := p2.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "sign-off waits: the prior period 2026-01-31 is not signed: sign it off, then re-run this period") {
		t.Errorf("sign with the prior re-opened: %v", err)
	}
	if _, err := p1.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := p1.Sign("C. Actuary"); err != nil {
		t.Fatal(err)
	}
	h3, _ := p1.Signed()
	if h3 == h2 {
		t.Fatal("the second restatement has the same SIGNED")
	}
	if err := p2.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "re-opened or restated since this run") {
		t.Errorf("sign on a stale opening: %v", err)
	}
	h2 = h3
	runSign(t, p2)
	k2 := nodeOut(t, p2.Dir, "t/opening/block=a").Key
	if k2 == k1 || k2 == "" {
		t.Errorf("read key %s after the restatement, %s before", k2, k1)
	}
	if b := nodeOut(t, p2.Dir, "t/tp/block=a").Key; b != "" && b == k2 {
		t.Error("tp keyed on the opening")
	}
	if p2.Meta.PriorSigned != h2 {
		t.Errorf("prior_signed %q, want %q", p2.Meta.PriorSigned, h2)
	}
	if _, err := f.Verify(context.Background(), "2026-02-28"); err != nil {
		t.Error(err)
	}
}

// History over three signed periods in date order, the start's opening
// import, from (inclusive, or the setup's history_from), and the gap.
func TestHistory(t *testing.T) {
	m, f, at := chainFixture(t, testPlan)
	actuals := func(p *Period, body string) {
		write(t, filepath.Join(p.Dir, ActualsFile), "basis,item,amount\n"+body)
	}
	m.Opening = write(t, filepath.Join(t.TempDir(), "opening.csv"), "basis,entity,block,unit,name,kind,value,ref,node\n"+
		"t,re_bm,,,claims_ratio,rate,0.6,,\nu,re_bm,,,claims_ratio,rate,0.5,,\n")
	dates := []string{"2026-01-31", "2026-02-28", "2026-03-31"}
	prior := ""
	for i, d := range dates {
		at(d)
		p, err := f.New(m, d, prior)
		if err != nil {
			t.Fatal(err)
		}
		m.Opening = ""
		actuals(p, "t,claims,"+string(rune('1'+i))+"\nu,claims,99\n")
		runSign(t, p)
		prior = d
	}
	h, err := f.History("t", "", "2026-03-31")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range h.Periods {
		if len(p.Rows) != 1 || p.Signed == "" {
			t.Errorf("period %s: %+v", p.Date, p)
		}
		got = append(got, p.Date+":"+p.Rows[0][2])
	}
	if !slices.Equal(got, []string{"2026-01-31:1", "2026-02-28:2", "2026-03-31:3"}) || !slices.Equal(h.Header, []string{"basis", "item", "amount"}) {
		t.Errorf("history %v %v", got, h.Header)
	}
	if h.Start != "2026-01-31" || len(h.Opening) != 1 || h.Opening[0].Name != "claims_ratio" || h.Opening[0].Value != 0.6 {
		t.Errorf("start %q opening %+v", h.Start, h.Opening)
	}
	// On the index (VB01_13b, Q83): the same history from 7a's Index.
	if hx, err := f.HistoryOf(scan(t, f), "t", "", "2026-03-31"); err != nil || !reflect.DeepEqual(hx, h) {
		t.Errorf("HistoryOf %+v %v, History %+v", hx, err, h)
	}
	// HistoryOf reads the index it is given, not the folder: an index whose
	// 2026-01-31 entry does not carry the basis gives a history without it,
	// starting at 2026-02-28.
	x := scan(t, f)
	for i := range x.Periods {
		if x.Periods[i].Date == "2026-01-31" {
			x.Periods[i].Bases = nil
		}
	}
	if hx, err := f.HistoryOf(x, "t", "", "2026-03-31"); err != nil || len(hx.Periods) != 2 || hx.Periods[0].Date != "2026-02-28" || hx.Start != "2026-02-28" {
		t.Errorf("HistoryOf on an edited index: %+v %v", hx, err)
	}
	// From (inclusive, VB01_13b): the setup's history_from, or given; the
	// history starts at that period.
	f.setup.HistoryFrom = map[string]string{"t": "2026-02-28"}
	for _, from := range []string{"", "2026-02-28"} {
		h, err := f.History("t", from, "2026-03-31")
		if err != nil {
			t.Fatal(err)
		}
		if len(h.Periods) != 2 || h.Periods[0].Date != "2026-02-28" || h.Start != "" || h.From != "2026-02-28" {
			t.Errorf("from %q: %+v", from, h)
		}
	}
	// From the chain's first period: all three, and its start.
	if h, err := f.History("t", "2026-01-31", "2026-03-31"); err != nil || len(h.Periods) != 3 || h.Start != "2026-01-31" {
		t.Errorf("from the first period: %+v %v", h, err)
	}
	f.setup.HistoryFrom = nil
	// A gap: a period whose prior is not signed.
	at("2026-04-30")
	p4, err := f.New(m, "2026-04-30", "2026-03-31")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p4.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.History("t", "", "2026-04-30"); err == nil || !strings.Contains(err.Error(), "needs 2026-04-30, which is not signed") {
		t.Errorf("history to an open period: %v", err)
	}
	if err := p4.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	// A missing period: 2026-05-31 signed, its successor run and signed on
	// it, then the folder taken away (a run refuses a missing prior, VB01_7a).
	at("2026-05-31")
	p5, err := f.New(m, "2026-05-31", "2026-04-30")
	if err != nil {
		t.Fatal(err)
	}
	runSign(t, p5)
	at("2026-06-30")
	p6, err := f.New(m, "2026-06-30", "2026-05-31")
	if err != nil {
		t.Fatal(err)
	}
	runSign(t, p6)
	if err := os.RemoveAll(filepath.Join(f.Dir, "2026-05-31")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.History("t", "", "2026-06-30"); err == nil || !strings.Contains(err.Error(), "needs 2026-05-31, which is not signed") {
		t.Errorf("history over a missing period: %v", err)
	}
	// A signed period with no actuals.csv has no rows, and says so.
	if h, err := f.History("t", "", "2026-04-30"); err != nil || len(h.NoActuals) != 1 || h.NoActuals[0] != "2026-04-30" {
		t.Errorf("a period without actuals: %+v %v", h, err)
	}
}

// The balances.csv reader's refusals.
func TestReadBalances(t *testing.T) {
	head := "basis,entity,block,unit,name,kind,value,ref,node\n"
	hash := strings.Repeat("ab", 32)
	for name, c := range map[string]struct{ body, want string }{
		"header":     {"basis,name\n", "header"},
		"kind":       {head + "t,e,,,x,money,1,,\n", "kind"},
		"inf":        {head + "t,e,,,x,amount,+Inf,,\n", "not a finite number"},
		"curve ref":  {head + "t,e,,,x,curve,0,nothash,\n", "blob hash"},
		"amount ref": {head + "t,e,,,x,amount,0," + hash + ",\n", "curve only"},
		"twice":      {head + "t,e,,,x,amount,1,,\nt,e,,,x,amount,2,,\n", "row 2's too"},
		"no basis":   {head + ",e,,,x,amount,1,,\n", "basis is blank"},
		"width":      {head + "t,e,,,x,amount,1\n", "row 2: 7 columns, the header has 9"},
	} {
		path := write(t, filepath.Join(t.TempDir(), "b.csv"), c.body)
		if _, err := ReadBalances(path); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	path := write(t, filepath.Join(t.TempDir(), "b.csv"), head+"t,e,,,curve_x,curve,0,"+hash+",n\n")
	if rows, err := ReadBalances(path); err != nil || len(rows) != 1 || rows[0].Ref != hash {
		t.Errorf("a curve: %+v %v", rows, err)
	}
	// Written sorted, values exact.
	rows := []compile.BalanceRow{{Basis: "z", Name: "a", Kind: "amount", Value: 0.1}, {Basis: "a", Entity: "e", Name: "b", Kind: "amount", Value: 1.0 / 3}}
	back := write(t, filepath.Join(t.TempDir(), "w.csv"), string(balancesBytes(rows)))
	got, err := ReadBalances(back)
	if err != nil || len(got) != 2 || got[0].Basis != "a" || got[0].Value != 1.0/3 || got[1].Value != 0.1 {
		t.Errorf("round trip: %+v %v", got, err)
	}
}

// A written balance's kind (VB01_13b, Q84): write: [{name, kind}] puts the
// kind in balances.csv; a bare name is an amount.
func TestBalanceWriteKind(t *testing.T) {
	m, f, _ := chainFixture(t, strings.Replace(balancesPlan, "write: [tp]", "write: [{name: tp, kind: rate}]", 1))
	p, err := f.New(m, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	runSign(t, p)
	rows, err := ReadBalances(filepath.Join(p.Dir, BalancesFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Kind != "rate" || rows[1].Kind != "rate" {
		t.Errorf("balances.csv %+v", rows)
	}
}

// withoutNotice drops the plan's unvetted notice (a test plan declares no
// vetting, so it carries the standard one) from a node's notes.
func withoutNotice(notes []string) []string {
	var out []string
	for _, n := range notes {
		if n != plan.DefaultVettingNote {
			out = append(out, n)
		}
	}
	return out
}
