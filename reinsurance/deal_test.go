package reinsurance

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

const dealBody = `deal: "  Closed block 2026 "
treaties:
  - name: fw
    form: modco
    reinsurer: Reinsurer A
    quota_share: 0.8
    allowance_pct_of_premium_by_policy_year: [0.02]
    modco_rate: 0.04
`

const ownBody = `treaties:
  - name: yrt_xs
    form: yrt
    excess_of_retention: 100
    retention_basis: proportional
    applies_to_retained: true
    rates: {table: yrt.csv, scalar: 1}
`

// deal: and reinsurer are labels: trimmed, on each treaty, at most 100
// characters, never blank.
func TestDealAndReinsurer(t *testing.T) {
	ts := mustLoad(t, dealBody)
	if ts.Deal != "Closed block 2026" || ts.Treaties[0].Deal != "Closed block 2026" || ts.Treaties[0].Reinsurer != "Reinsurer A" || ts.Treaties[0].File != ts.SourceFile {
		t.Fatalf("%+v %+v", ts, ts.Treaties[0])
	}
	if got := mustLoad(t, ownBody).Treaties[0]; got.Deal != "" || got.Reinsurer != "" {
		t.Errorf("not a deal: %+v", got)
	}
	wantErr(t, strings.Replace(dealBody, "Reinsurer A", strings.Repeat("x", MaxLabel+1), 1), "reinsurer", "longer than 100 characters")
	wantErr(t, strings.Replace(dealBody, `"  Closed block 2026 "`, `" "`, 1), "deal is blank")
	if ts := mustLoad(t, strings.Replace(dealBody, "Reinsurer A", strings.Repeat("é", MaxLabel), 1)); len([]rune(ts.Treaties[0].Reinsurer)) != MaxLabel {
		t.Errorf("100 characters refused")
	}
}

// Join: one file as loaded; several in list order with the names unique
// across them, the sha256 of the files' sha256s, the retention defaults
// worked out on the joined set; overrides on copies only.
func TestJoin(t *testing.T) {
	deal, own := mustLoad(t, dealBody), mustLoad(t, ownBody)
	if got, err := Join([]Link{{Treaties: deal}}); err != nil || got != deal {
		t.Fatalf("one file: %v %v", got, err)
	}
	if got, err := Join(nil); err != nil || got != nil {
		t.Fatalf("none: %v %v", got, err)
	}
	j, err := Join([]Link{{Treaties: deal}, {Treaties: own}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(j.Names(), ",") != "fw,yrt_xs" || j.SourceFile != deal.SourceFile+"; "+own.SourceFile || len(j.Joined) != 2 {
		t.Fatalf("joined %v %s", j.Names(), j.SourceFile)
	}
	sum := sha256.Sum256([]byte(deal.SourceSHA256 + "\n" + own.SourceSHA256))
	if j.SourceSHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("sha256 %s", j.SourceSHA256)
	}
	if j.Treaties[0] == deal.Treaties[0] || j.Treaties[1] == own.Treaties[0] {
		t.Error("a join shares the loaded files' treaties")
	}
	// The YRT's proportional retention beside the deal's modco is warned of
	// on the line, not in its own file (which has no coinsurance or modco).
	if len(own.Warnings) != 0 || len(j.Warnings) != 1 || !strings.Contains(j.Warnings[0], "yrt_xs") {
		t.Errorf("warnings: own %v, joined %v", own.Warnings, j.Warnings)
	}
	if strings.Join(j.Deals(), ",") != "Closed block 2026" {
		t.Errorf("deals %v", j.Deals())
	}

	if _, err := Join([]Link{{Treaties: deal}, {Treaties: deal}}); err == nil || !strings.Contains(err.Error(), "treaty fw is in both "+deal.SourceFile+" and "+deal.SourceFile) {
		t.Errorf("duplicate: %v", err)
	}

	over := map[string]assumptions.Varying[[]float64]{"fw": assumptions.Flat([]float64{0.05})}
	o, err := Join([]Link{{Treaties: deal, AllowanceOverrides: over}})
	if err != nil {
		t.Fatal(err)
	}
	if o == deal || o.Treaties[0] == deal.Treaties[0] || o.SourceSHA256 != deal.SourceSHA256 || o.SourceFile != deal.SourceFile {
		t.Fatal("an override changes the loaded file, or the line's labels")
	}
	if v := o.Treaties[0].Allowance.Values()[0]; len(v) != 1 || v[0] != 0.05 {
		t.Errorf("overridden allowance %v", v)
	}
	if v := deal.Treaties[0].Allowance.Values()[0]; v[0] != 0.02 {
		t.Errorf("the file's allowance %v", v)
	}
	for _, c := range []struct {
		name string
		ts   *Treaties
		want string
	}{{"nope", deal, "treaty nope is not in the file"}, {"yrt_xs", own, "treaty yrt_xs is yrt, which has no allowance"}} {
		_, err := Join([]Link{{Treaties: c.ts, AllowanceOverrides: map[string]assumptions.Varying[[]float64]{c.name: assumptions.Flat([]float64{0.05})}}})
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), c.ts.SourceFile) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	if _, err := Join([]Link{{Treaties: deal, AllowanceOverrides: map[string]assumptions.Varying[[]float64]{"fw": assumptions.Flat([]float64{-0.1})}}}); err == nil {
		t.Error("a negative allowance override loads")
	}
}

// assets: a deal's own assets (VB01_2c): kind and portfolio, deals only,
// funds_withheld only on modco.
func TestDealAssets(t *testing.T) {
	trust := dealBody + "assets:\n  kind: trust\n  portfolio: tr07\n"
	ts := mustLoad(t, trust)
	if a := ts.Assets; a == nil || a.Kind != AssetsTrust || a.Portfolio != "tr07" || ts.Treaties[0].Assets != ts.Assets {
		t.Fatalf("%+v", ts.Assets)
	}
	if mustLoad(t, dealBody).Assets != nil {
		t.Error("assets without the key")
	}
	if fw := mustLoad(t, dealBody+"assets:\n  kind: funds_withheld\n  portfolio: p\n"); fw.Assets.Kind != AssetsFundsWithheld {
		t.Errorf("%+v", fw.Assets)
	}
	wantErr(t, ownBody+"assets:\n  kind: trust\n  portfolio: tr07\n", "assets: is a deal's key: add deal: or remove it")
	coins := strings.Replace(dealBody, "form: modco", "form: coinsurance", 1)
	coins = strings.Replace(coins, "    modco_rate: 0.04\n", "", 1)
	wantErr(t, coins+"assets:\n  kind: funds_withheld\n  portfolio: p\n", "funds_withheld needs every treaty to be modco")
	wantErr(t, dealBody+"assets:\n  portfolio: p\n", "assets.kind")
	wantErr(t, dealBody+"assets:\n  kind: trust\n", "assets.portfolio")
	wantErr(t, dealBody+"assets:\n  kind: escrow\n  portfolio: p\n", "escrow")
}

// intercompany: a deal ceded between two entities of the model (VB01_4c):
// the assumed lines, deals only, a non-empty list of distinct names.
func TestDealIntercompany(t *testing.T) {
	ts := mustLoad(t, dealBody+"intercompany:\n  assumed_by: [deal7_assumed_wl, deal7_assumed_term]\n")
	if ic := ts.Intercompany; ic == nil || !slices.Equal(ic.AssumedBy, []string{"deal7_assumed_wl", "deal7_assumed_term"}) || ts.Treaties[0].Intercompany != ic {
		t.Fatalf("%+v", ts.Intercompany)
	}
	if mustLoad(t, dealBody).Intercompany != nil {
		t.Error("intercompany without the key")
	}
	wantErr(t, ownBody+"intercompany:\n  assumed_by: [x]\n", "intercompany: is a deal's key: add deal: or remove it")
	wantErr(t, dealBody+"intercompany: {}\n", "intercompany.assumed_by")
	wantErr(t, dealBody+"intercompany:\n  assumed_by: []\n", "intercompany.assumed_by")
	wantErr(t, dealBody+"intercompany:\n  assumed_by: [a, a]\n", "names line a twice")
	wantErr(t, dealBody+"intercompany:\n  assumed_by: [a, ' ']\n", "is blank")
	wantErr(t, dealBody+"intercompany:\n  assumed_by: [a]\n  share: 0.5\n", "share")
}
