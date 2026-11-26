//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// Assets › File formats: a bond layout built end to end from the CUSIP
// fixture and saved in formats/assets/ (its columns suggested, coupon type
// codes, percent coupons, the S&P preset, a column to vary by); edited
// (a new name, only that line changes); and a cash flow layout whose check
// against its holdings lists the one asset with flows and no holding.
func TestAssetFormatsWizard(t *testing.T) {
	e := newEnv(t)
	e.open("/assets/formats")
	e.wait(`!!document.getElementById("new-asset-format") && !!document.querySelector('[data-builtin="legacy_bond_holdings.yaml"]')`)
	e.js(`document.getElementById("new-asset-format").click()`, nil)
	e.dialogNext("What does the file hold?")
	e.wait(`location.hash === "#/assets/formats/new?record=bond_holdings" && !!document.querySelector("#step-1 button.primary")`)
	e.js(`document.querySelector("#step-1 button.primary").click()`, nil)
	e.pickSample([]string{"assets", "vendor_like"}, "bonds_sp.csv")
	// What the file holds was asked by New file format…: step 2 shows it,
	// with change, and no radios; the name starts as the file's.
	e.wait(`!!document.getElementById("w-delim") && !!document.querySelector('#step-2 [data-record-fixed="bond_holdings"]')`)
	var asked struct {
		Radios int    `json:"radios"`
		Change bool   `json:"change"`
		Name   string `json:"name"`
		Holder string `json:"holder"`
	}
	e.js(`(() => ({ radios: document.querySelectorAll('#step-2 input[type=radio]').length, change: !!document.getElementById("w-record-change"),
		name: document.getElementById("w-name") ? document.getElementById("w-name").value : "", holder: document.getElementById("w-name") ? document.getElementById("w-name").placeholder : "" }))()`, &asked)
	if asked.Radios != 0 || !asked.Change || asked.Name != "bonds sp" || asked.Holder != "e.g. Custodian bond holdings" {
		t.Errorf("step 2 and the name: %+v", asked)
	}

	var from map[string]string
	e.js(`(async () => { `+wizJS+`
		await click("#w-optional");
		const out = {};
		for (const s of document.querySelectorAll("#step-3 [data-from]")) out[s.dataset.from] = s.value === "none" ? "" : s.selectedOptions[0].textContent.split("  —  ")[0];
		return out; })()`, &from)
	want := map[string]string{"asset_id": "CUSIP", "coupon_type": "Coupon Type", "par": "Face", "book_value": "BV", "market_value": "MV", "coupon_rate": "Coupon",
		"maturity_date": "Maturity", "frequency": "Pay Freq", "rating": "S&P Rating", "asset_class": "Sector", "index": "Index", "spread": "Spread (bps)"}
	for f, c := range want {
		if from[f] != c {
			t.Errorf("%s is matched to %q, want %s", f, from[f], c)
		}
	}
	var how struct {
		Coupon, Fix, Frn, Rating, Blank, Notches string
		Reserved, Sinks, Calls                   bool
	}
	e.js(`(async () => { `+wizJS+`
		while (q("#step-3 .tag.suggested")) await click("#step-3 .tag.suggested");
		await choose('[data-scale="spread"]', "0.0001");
		return { Coupon: q('[data-scale="coupon_rate"]').value, Fix: q('#w-how-coupon_type [data-code="FIX"]').value, Frn: q('#w-how-coupon_type [data-code="FRN"]').value,
			Rating: q('#w-rating-codes [data-code="BBB-"]').value, Blank: q('[data-blank="rating"]').value, Notches: q("#w-notches").textContent,
			Reserved: !!q("#w-reserved"),
			Sinks: ["sink_start_date", "sink_amount", "sink_frequency", "sink_basis", "original_par"].every((n) => !!q('#step-3 [data-from="' + n + '"]')),
			Calls: ["call_date", "call_price", "make_whole_spread"].every((n) => !!q('#step-3 [data-from="' + n + '"]')) }; })()`, &how)
	// No field is reserved: the sinking fund fields (AM1a) and the call
	// fields (AM1b) are offered as optional fields.
	if how.Coupon != "0.01" || how.Fix != "fixed" || how.Frn != "float" || how.Rating != "BBB" || how.Blank != "NR" ||
		!strings.Contains(how.Notches, "can't tell A+ from A−") || how.Reserved || !how.Sinks || !how.Calls {
		t.Errorf("how values are written: %+v", how)
	}
	var counts struct{ Read, Rejected, Par, File string }
	e.js(`(async () => { `+wizJS+`
		await click('[data-attr="Issuer Type"]');
		await type("#w-name", "Custodian bonds");
		await settled();
		await until(() => q('#w-asset-summary [data-total="par"]'), "the summary");
		return { Read: q("[data-read]").textContent, Rejected: q("[data-rejected]").textContent, Par: q('#w-asset-summary [data-total="par"]').textContent, File: q("#w-file").value }; })()`, &counts)
	if counts.Read != "10" || counts.Rejected != "0 rejected" || counts.Par != "4,500,000" || counts.File != "custodian_bonds.yaml" {
		var step string
		e.js(`document.getElementById("step-6").textContent`, &step)
		t.Fatalf("the preview: %+v\n%.1200s", counts, step)
	}
	e.screenshot("asset_format_bonds")
	e.js(`document.getElementById("w-save").click()`, nil)
	e.wait(`location.hash.startsWith("#/assets/formats?layout=")`)
	saved := filepath.Join(e.td, "formats", "assets", "custodian_bonds.yaml")
	l, err := assets.LoadLayout(saved)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(filepath.Join(e.td, "assets", "vendor_like", "bonds_sp.csv"))
	bonds, _, err := assets.ReadBondHoldings(f, l, nil)
	f.Close()
	if err != nil || len(bonds) != 10 || bonds[0].CouponRate != 0.025 || bonds[0].BookValue != 985000 || bonds[0].MarketValue != 990000 || bonds[0].Rating != "AA" || bonds[1].Spread != 0.0125 || bonds[0].Attrs["issuer_type"] != "govt" {
		t.Fatalf("read through the saved layout: %v %+v", err, bonds)
	}
	e.wait(`!!document.querySelector('.card.fmtcard.target [data-record="bond_holdings"]')`)

	// Edit: a new name; only the name's line changes.
	before, _ := os.ReadFile(saved)
	e.js(`document.querySelector('[data-edit="`+saved+`"]').click()`, nil)
	e.wait(`location.hash.startsWith("#/assets/formats/edit") && !!document.querySelector("#step-1 button.primary")`)
	e.js(`document.querySelector("#step-1 button.primary").click()`, nil)
	e.pickSample(nil, "bonds_sp.csv") // the browser opens where it was last
	var fixed bool
	e.js(`(async () => { `+wizJS+`
		await type("#w-name", "Custodian bonds, edited");
		await settled();
		return !!q('#step-2 [data-record-fixed="bond_holdings"]') && !q("#w-record-change") && !q("#step-2 input[type=radio]"); })()`, &fixed)
	if !fixed {
		t.Error("an edited format's record can be changed")
	}
	e.js(`document.getElementById("w-save").click()`, nil)
	e.wait(`location.hash.startsWith("#/assets/formats?layout=")`)
	after, _ := os.ReadFile(saved)
	if d := lineDiff(before, after); len(d) != 2 || !strings.Contains(d[0], `name: "Custodian bonds, edited"`) {
		t.Errorf("the edit changed:\n%q", d)
	}

	// A cash flow layout, checked against the external holdings (read
	// through their own format).
	pools := `name: Pools
record: external_holdings
file: {type: delimited, delimiter: ",", header: true}
fields:
  asset_id: {column: CUSIP}
  par: {column: Par}
  book_value: {column: Book Value}
  market_value: {column: Market Value}
`
	os.WriteFile(filepath.Join(e.td, "formats", "assets", "pools.yaml"), []byte(pools), 0o644)
	e.open("/assets/formats/new?record=external_cashflows")
	e.wait(`!!document.querySelector("#step-1 button.primary")`)
	e.js(`document.querySelector("#step-1 button.primary").click()`, nil)
	e.pickSample(nil, "cashflows_long.csv")
	e.wait(`!!document.getElementById("w-delim") && !!document.querySelector('[data-record-fixed="external_cashflows"]') && !!document.getElementById("w-split")`)
	var flows struct {
		Split, Date, Scenario, Interest, Loss, Total string
		Flips                                        int
	}
	e.js(`(async () => { `+wizJS+`
		while (q("#step-3 .tag.suggested")) await click("#step-3 .tag.suggested");
		// The wizard redraws after each click: read once it has.
		await until(() => q('#w-split input:checked') && q('[data-date="date"]') && q('#w-field-scenario .wnote'), "the split, date and scenario");
		const out = { Split: q('#w-split input:checked').value, Date: q('[data-date="date"]').value, Scenario: q('#w-field-scenario .wnote').textContent,
			Flips: document.querySelectorAll("[data-flip]").length };
		while (q("[data-flip]")) await click("[data-flip]");
		await type("#w-name", "Vendor cash flows");
		await settled();
		const head = [...document.querySelectorAll("#w-records thead th")].map((x) => x.textContent);
		const first = [...document.querySelectorAll("#w-records tbody tr:first-child td")].map((x) => x.textContent);
		out.Interest = first[head.indexOf("interest")];
		out.Loss = first[head.indexOf("default loss")];
		out.Total = q('#w-flow-summary [data-total="interest"] strong').textContent;
		await click("#w-check");
		return out; })()`, &flows)
	if flows.Split != "split" || flows.Date != "MM/DD/YYYY" || !strings.Contains(flows.Scenario, "can't check they are the same scenarios") || flows.Flips != 5 ||
		flows.Interest != "5000" || flows.Loss != "0" || flows.Total != "87,165" {
		t.Errorf("the cash flow steps: %+v", flows)
	}
	e.pickSample(nil, "external_holdings.csv")
	var check struct{ Orphans, Missing, Matched string }
	e.js(`(async () => { `+wizJS+`
		const r = await until(() => q('#w-check-result [data-check="no_holding"]'), "the check");
		return { Orphans: r.textContent, Missing: q('#w-check-result [data-check="par_missing"] strong').textContent, Matched: q("#w-check-result li strong").textContent }; })()`, &check)
	if !strings.HasPrefix(check.Orphans, "1 assets with cash flows but no holding: XTRA1") || check.Missing != "0" || check.Matched != "3" {
		t.Errorf("the check against the holdings: %+v", check)
	}
	e.screenshot("asset_format_cashflows")
	e.noErrors("asset formats")
}

// A wide cash flow file is refused, with the converter's name.
func TestAssetFormatsWide(t *testing.T) {
	e := newEnv(t)
	e.open("/assets/formats/new?record=external_cashflows")
	e.wait(`!!document.querySelector("#step-1 button.primary")`)
	e.js(`document.querySelector("#step-1 button.primary").click()`, nil)
	e.pickSample([]string{"assets", "vendor_like"}, "cashflows_wide.csv")
	var wide struct {
		Text   string
		Closed bool
	}
	e.js(`(async () => { `+wizJS+`
		const b = await until(() => q("#w-wide"), "the wide banner");
		return { Text: b.textContent, Closed: q("#step-3").classList.contains("closed") }; })()`, &wide)
	if !strings.Contains(wide.Text, "tools/convert_asset_cashflows.py") || !wide.Closed {
		t.Errorf("a wide file: %+v", wide)
	}
	e.noErrors("wide")
}

// A bond layout saved before that maps a call column (reserved until AM1b)
// opens with no reserved-field warning: call_date is read, shown mapped on
// step 3.
func TestAssetFormatCallField(t *testing.T) {
	e := newEnv(t)
	os.MkdirAll(filepath.Join(e.td, "formats", "assets"), 0o755)
	old := filepath.Join(e.td, "formats", "assets", "old_bonds.yaml")
	os.WriteFile(old, []byte("name: Old bonds\nrecord: bond_holdings\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  asset_id: {column: CUSIP}\n  par: {column: Face}\n  book_value: {column: BV}\n  market_value: {column: MV}\n  coupon_rate: {column: Coupon, scale: 0.01}\n  maturity_date: {column: Maturity, date_format: MM/DD/YYYY}\n  frequency: {column: Pay Freq}\n  call_date: {column: Description}\n"), 0o644)
	e.open("/assets/formats/edit?layout=" + enc(old) + "&sample=" + enc(filepath.Join(e.td, "assets", "vendor_like", "bonds_sp.csv")))
	e.wait(`!!document.querySelector('#step-3 [data-from="asset_id"]')`)
	var got struct {
		Reserved int    `json:"reserved"`
		Call     string `json:"call"`
	}
	e.js(`(async () => { `+wizJS+`
		if (q("#w-optional")) await click("#w-optional");
		const s = q('#step-3 [data-from="call_date"]');
		return { reserved: document.querySelectorAll("#step-3 [data-reserved], #w-reserved").length, call: s ? s.selectedOptions[0].textContent.split("  —  ")[0] : "" }; })()`, &got)
	if got.Reserved != 0 || got.Call != "Description" {
		t.Errorf("the call field: %+v (want no reserved warning, call_date from Description)", got)
	}
	e.noErrors("call field")
}

// New file format offers the bond call schedule (AM1b), and its record
// opens the wizard.
func TestAssetFormatCallSchedule(t *testing.T) {
	e := newEnv(t)
	e.open("/assets/formats")
	e.wait(`!!document.getElementById("new-asset-format")`)
	e.js(`document.getElementById("new-asset-format").click()`, nil)
	e.wait(`!!document.querySelector("dialog") && document.querySelector("dialog").textContent.includes("Bond call schedule")`)
	e.open("/assets/formats/new?record=" + assets.RecordBondCallSchedule)
	e.wait(`!!document.querySelector("#step-1 button.primary")`)
	e.noErrors("call schedule")
}

// New file format offers structured holdings (AM2c), and its record opens
// the wizard.
func TestAssetFormatStructured(t *testing.T) {
	e := newEnv(t)
	e.open("/assets/formats")
	e.wait(`!!document.getElementById("new-asset-format")`)
	e.js(`document.getElementById("new-asset-format").click()`, nil)
	e.wait(`!!document.querySelector("dialog") && document.querySelector("dialog").textContent.includes("Structured holdings")`)
	e.open("/assets/formats/new?record=" + assets.RecordStructuredHoldings)
	e.wait(`!!document.querySelector("#step-1 button.primary")`)
	e.noErrors("structured holdings")
}

// New file format offers the mortgage prepayment penalties (AM2a), and its
// record opens the wizard.
func TestAssetFormatMortgagePenalties(t *testing.T) {
	e := newEnv(t)
	e.open("/assets/formats")
	e.wait(`!!document.getElementById("new-asset-format")`)
	e.js(`document.getElementById("new-asset-format").click()`, nil)
	e.wait(`!!document.querySelector("dialog") && document.querySelector("dialog").textContent.includes("Mortgage prepayment penalties")`)
	e.open("/assets/formats/new?record=" + assets.RecordMortgagePenalties)
	e.wait(`!!document.querySelector("#step-1 button.primary")`)
	e.noErrors("mortgage penalties")
}
