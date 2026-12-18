package gui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/projection"
)

const vendorLike = "../../testdata/assets/vendor_like/"

// Every record a loader accepts is in the wizard's list, with its own
// catalog, and the list holds nothing else.
func TestLayoutCatalogsListEveryRecord(t *testing.T) {
	accepted := append([]*layout.Catalog{projection.InforceCatalog()}, assets.Catalogs()...)
	for _, c := range accepted {
		wc := wizardCatalogOf(c.RecordName())
		if wc == nil || wc.cat != c {
			t.Errorf("record %s: not listed with its catalog", c.RecordName())
		}
	}
	if len(layoutCatalogs) != len(accepted) {
		t.Errorf("%d records listed, the loaders accept %d", len(layoutCatalogs), len(accepted))
	}
	if layoutCatalogs[0].Record != layout.InForce {
		t.Errorf("the in-force record is not first: %s", layoutCatalogs[0].Record)
	}
	// The roles are readAssetFile's: the part each record's file plays in a
	// portfolio (holdings.js offers a portfolio the records with one).
	roles := map[string]string{assets.RecordBondHoldings: "holdings", assets.RecordMortgageHoldings: "holdings", assets.RecordStructuredHoldings: "holdings", assets.RecordExternalHoldings: "holdings", assets.RecordExternalCashflows: "cashflows",
		assets.RecordPrincipalSchedule: "holdings", assets.RecordBondCallSchedule: "holdings", assets.RecordMortgagePenalties: "holdings"}
	for _, c := range layoutCatalogs {
		if c.Role != roles[c.Record] {
			t.Errorf("record %s: role %q, a portfolio reads it as %q", c.Record, c.Role, roles[c.Record])
		}
	}
	rec := httptest.NewRecorder()
	handle((&Server{}).layoutCatalogs)(rec, httptest.NewRequest("GET", "/api/layouts/catalogs", nil))
	var got struct {
		Catalogs []struct {
			Record string        `json:"record"`
			Name   string        `json:"name"`
			Help   string        `json:"help"`
			Fields []wizardField `json:"fields"`
		} `json:"catalogs"`
		Presets []ratingPreset `json:"rating_presets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Catalogs) != len(layoutCatalogs) || len(got.Presets) != 3 {
		t.Fatalf("catalogs %d, presets %d", len(got.Catalogs), len(got.Presets))
	}
	for _, c := range got.Catalogs {
		if c.Name == "" || c.Help == "" || len(c.Fields) == 0 {
			t.Errorf("%s: name %q help %q, %d fields", c.Record, c.Name, c.Help, len(c.Fields))
		}
		for _, f := range c.Fields {
			if f.Reserved != assets.IsReservedIn(c.Record, f.Name) {
				t.Errorf("%s.%s: reserved %v", c.Record, f.Name, f.Reserved)
			}
		}
	}
}

// The red line (AM3d): the structured record's help and its structure
// field's, and the mortgage record's, say which assets stay external.
func TestAssetLayoutRedLineHelp(t *testing.T) {
	rec := httptest.NewRecorder()
	handle((&Server{}).layoutCatalogs)(rec, httptest.NewRequest("GET", "/api/layouts/catalogs", nil))
	var got struct {
		Catalogs []struct {
			Record string        `json:"record"`
			Help   string        `json:"help"`
			Fields []wizardField `json:"fields"`
		} `json:"catalogs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	help := map[string]string{}
	for _, c := range got.Catalogs {
		help[c.Record] = c.Help
		for _, f := range c.Fields {
			help[c.Record+"."+f.Name] = f.Help
		}
	}
	for key, want := range map[string]string{
		assets.RecordStructuredHoldings:                "residual and equity tranches and esoteric ABS are not internal records: use external cash flows",
		assets.RecordStructuredHoldings + ".structure": "agency and non-agency RMBS and CMOs",
		assets.RecordMortgageHoldings:                  "a private credit loan or note can be a bond or mortgage row with statement_schedule BA",
	} {
		if !strings.Contains(help[key], want) {
			t.Errorf("%s help %q lacks %q", key, help[key], want)
		}
	}
}

// The presets map every code the spec lists onto the scheme's grades.
func TestRatingPresets(t *testing.T) {
	grades := map[string][]string{assets.RatingsLetters: {"AAA", "AA", "A", "BBB", "BB", "B", "CCC", "NR"}, assets.RatingsNAIC: {"1", "2", "3", "4", "5", "6"}}
	want := map[string]map[string]string{
		"sp": {"AAA": "AAA", "AA+": "AA", "AA": "AA", "AA−": "AA", "A+": "A", "A-": "A", "BBB+": "BBB", "BBB": "BBB", "BBB-": "BBB", "BB+": "BB", "BB-": "BB",
			"B+": "B", "B-": "B", "CCC+": "CCC", "CCC-": "CCC", "CC": "CCC", "C": "CCC", "D": "CCC", "NR": "NR", "WR": "NR", "aa+": "AA"},
		"moodys": {"Aaa": "AAA", "Aa1": "AA", "Aa2": "AA", "Aa3": "AA", "A1": "A", "A3": "A", "Baa1": "BBB", "Baa3": "BBB", "Ba1": "BB", "Ba3": "BB", "B1": "B", "B3": "B",
			"Caa1": "CCC", "Caa3": "CCC", "Ca": "CCC", "C": "CCC", "NR": "NR", "WR": "NR"},
		"naic": {"1.A": "1", "1.G": "1", "2.A": "2", "2.C": "2", "3.B": "3", "4.C": "4", "5.A": "5", "5.C": "5", "6": "6", "1": "1", "4": "4", "1B": "1"},
	}
	for i := range ratingPresets {
		p := &ratingPresets[i]
		w := want[p.ID]
		if w == nil {
			t.Errorf("preset %s is not tested", p.ID)
			continue
		}
		for _, g := range p.Codes {
			if !slices.Contains(grades[p.Scheme], g) {
				t.Errorf("%s: grade %q is not in the %s scheme", p.ID, g, p.Scheme)
			}
		}
		codes := make([]string, 0, len(w))
		for c := range w {
			codes = append(codes, c)
		}
		got := p.apply(append(codes, "XYZ"))
		for c, g := range w {
			if got[c] != g {
				t.Errorf("%s: %q maps to %q, want %q", p.ID, c, got[c], g)
			}
		}
		if _, ok := got["XYZ"]; ok {
			t.Errorf("%s: maps a code it does not know", p.ID)
		}
		if p.Scheme == assets.RatingsLetters && p.Blank != "NR" {
			t.Errorf("%s: blank is %q, want NR", p.ID, p.Blank)
		}
	}
	if _, ok := ratingPresets[2].Codes["1.H"]; ok {
		t.Error("NAIC 1.H is not a designation")
	}
}

// col is a spec reading a column by its header.
func col(c string) *specState { return &specState{Column: ptr(c)} }

// spBondsState is the S&P bond file's layout as the wizard builds it.
func spBondsState(t *testing.T) *layoutState {
	t.Helper()
	yes := true
	coupon, spread, mat := col("Coupon"), col("Spread (bps)"), col("Maturity")
	coupon.Scale, spread.Scale, mat.DateFormat = ptr(0.01), ptr(0.0001), ptr("MM/DD/YYYY")
	ctype := col("Coupon Type")
	ctype.Values = map[string]string{"FIX": "fixed", "FIXED": "fixed", "FRN": "float"}
	rating := col("S&P Rating")
	rating.Values = ratingPresets[0].apply([]string{"AA+", "A-", "AAA", "AA", "BBB-", "BB+", "BBB", "NR", "A+"})
	rating.Blank = ptr("NR")
	return &layoutState{Name: "Custodian bonds", Record: assets.RecordBondHoldings, File: fileState{Type: "delimited", Delimiter: ",", Header: &yes},
		Fields: map[string]*specState{"asset_id": col("CUSIP"), "coupon_type": ctype, "par": col("Face"), "book_value": col("BV"), "market_value": col("MV"),
			"coupon_rate": coupon, "maturity_date": mat, "frequency": col("Pay Freq"), "rating": rating, "asset_class": col("Sector"), "index": col("Index"), "spread": spread},
		Attributes: map[string]*specState{"issuer_type": col("Issuer Type")}}
}

// A bond file with CUSIP/Face/BV/MV headers, percent coupons and S&P
// ratings: sniffed (its columns suggested), previewed, saved and read by
// the assets package's loader and reader.
func TestAssetLayoutBonds(t *testing.T) {
	sample := vendorLike + "bonds_sp.csv"
	sn := sniff(disk, sniffReq{Path: sample, Record: assets.RecordBondHoldings})
	if sn.Error != "" || sn.Records != 10 || sn.Wide {
		t.Fatalf("sniff: %+v", sn)
	}
	want := map[string]int{"asset_id": 0, "coupon_type": 2, "par": 3, "book_value": 4, "market_value": 5, "coupon_rate": 6, "maturity_date": 7,
		"frequency": 8, "rating": 9, "asset_class": 10, "index": 11, "spread": 12}
	for f, i := range want {
		if got, ok := sn.Suggest[f]; !ok || got != i {
			t.Errorf("suggested for %s: column %d (%v), want %d", f, got, ok, i)
		}
	}
	st := spBondsState(t)
	s := &Server{}
	p := s.previewAssets(wizardCatalogOf(st.Record), renderLayout(st, sample, nil, time.Now()), &previewReq{Path: sample}, st)
	if len(p.Errors) != 0 || p.Read != 10 || p.Accepted != 10 || p.Rejected != 0 {
		t.Fatalf("preview: errors %+v read %d accepted %d rejected %d %+v", p.Errors, p.Read, p.Accepted, p.Rejected, p.Rejects)
	}
	if p.Totals["par"] != 4500000 || p.Totals["book_value"] != 4420500 {
		t.Errorf("totals %v", p.Totals)
	}
	var corp *assetHoldings
	for i, h := range p.Assets.Holdings {
		if h.Class == "corporate" {
			corp = &p.Assets.Holdings[i]
		}
	}
	if len(p.Assets.Holdings) != 3 || corp == nil || corp.Count != 8 || corp.Kind != holdingBond {
		t.Errorf("holdings by sector: %+v", p.Assets.Holdings)
	}
	if r := p.Rows[0]; r["coupon_rate"] != "0.025" || r["rating"] != "AA" || r["maturity_date"] != "2031-05-15" || r["issuer_type"] != "govt" {
		t.Errorf("first record: %v", r)
	}
	if r := p.Rows[9]; r["rating"] != "NR" {
		t.Errorf("a blank rating: %v", r)
	}
	// An unmapped rating code is the rating's rejection, by value.
	delete(st.Fields["rating"].Values, "BB+")
	bad := s.previewAssets(wizardCatalogOf(st.Record), renderLayout(st, sample, nil, time.Now()), &previewReq{Path: sample}, st)
	if bad.Rejected != 1 || bad.ByValue["rating"]["BB+"] != 1 || bad.Rejects[0].Columns["rating"] != "S&P Rating" {
		t.Errorf("an unmapped code: %d rejected, by value %v, %+v", bad.Rejected, bad.ByValue, bad.Rejects)
	}
	// call_date is read, not reserved (AM1b): mapped to the maturity
	// column, each row is the call date's rejection (not before maturity).
	st = spBondsState(t)
	st.Fields["call_date"] = &specState{Column: ptr("Maturity"), DateFormat: ptr("MM/DD/YYYY")}
	res := s.previewAssets(wizardCatalogOf(st.Record), renderLayout(st, sample, nil, time.Now()), &previewReq{Path: sample}, st)
	if res.Rejected != 10 || !strings.Contains(res.Rejects[0].Reason, "must be before maturity_date") || strings.Contains(res.Rejects[0].Reason, "not modeled yet") {
		t.Logf("%+v %v", res.Rejects[0], res.ByField)
		t.Errorf("call_date: %d rejected, reasons %v", res.Rejected, res.Reasons)
	}

	// Saved: the record is written, and the file loads in the assets
	// package's loader and reads the same bonds.
	dir := t.TempDir()
	path := filepath.Join(dir, "formats", "assets", "custodian.yaml")
	st = spBondsState(t)
	req := saveLayoutReq{Path: path, Sample: sample, Columns: sampleColumns(t, sample), Layout: st}
	raw, err := layoutBytes(disk, req, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "\nrecord: bond_holdings\n") || !strings.HasPrefix(string(raw), "# Bond holdings layout for bonds_sp.csv") ||
		!strings.Contains(string(raw), "# not used: Description") {
		t.Errorf("the file:\n%s", raw)
	}
	if err := disk.Write(path, raw); err != nil {
		t.Fatal(err)
	}
	l, err := assets.LoadLayout(path)
	if err != nil || l.Catalog() != assets.BondHoldingsCatalog() {
		t.Fatalf("loading the saved layout: %v", err)
	}
	f, err := os.Open(sample)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	bonds, _, err := assets.ReadBondHoldings(f, l, nil)
	if err != nil || len(bonds) != 10 || bonds[1].Floating != true || bonds[1].Spread != 0.0125 || bonds[1].Attrs["issuer_type"] != "financial" {
		t.Fatalf("reading through the saved layout: %v, %d bonds %+v", err, len(bonds), bonds)
	}
	// Opened again (Edit), it is the same state and saves unchanged.
	back, err := fromYAML(raw, path)
	if err != nil || back.Record != assets.RecordBondHoldings {
		t.Fatalf("opened: %v %+v", err, back)
	}
	req.Edit, req.Layout = true, jsonState(t, back)
	again, err := layoutBytes(disk, req, time.Now())
	if err != nil || string(again) != string(raw) {
		t.Errorf("edited unchanged: %v %q", err, lineDiff(raw, again))
	}
	// Assets › File formats lists it, and the built-in layouts.
	info := describeAssetLayout(raw, path)
	if info.Name != "Custodian bonds" || info.Kind != "Bond holdings" || info.Error != "" || len(info.Fields) != 13 {
		t.Errorf("described: %+v", info)
	}
	if got := assetLayoutsIn(dir); len(got) != 1 || got[0] != path {
		t.Errorf("asset layouts in %s: %v", dir, got)
	}
}

// A Moody's-rated pipe file with a title row and YYYYMMDD dates.
func TestAssetLayoutMoodys(t *testing.T) {
	sample := vendorLike + "bonds_moodys.txt"
	sn := sniff(disk, sniffReq{Path: sample, Record: assets.RecordBondHoldings})
	if sn.Delimiter != "|" || sn.SkipRows != 1 || !sn.Header || sn.Records != 7 {
		t.Fatalf("sniff: %q skip %d header %v records %d", sn.Delimiter, sn.SkipRows, sn.Header, sn.Records)
	}
	for f, c := range map[string]string{"asset_id": "SEC_ID", "par": "PAR_AMT", "rating": "MOODYS", "coupon_rate": "CPN_RATE", "maturity_date": "MAT_DT", "coupon_type": "CPN_TYPE"} {
		if i, ok := sn.Suggest[f]; !ok || sn.Columns[i].Name != c {
			t.Errorf("suggested for %s: %v %v, want %s", f, i, ok, c)
		}
	}
	var ratings sniffColumn
	for _, c := range sn.Columns {
		if c.Name == "MOODYS" {
			ratings = c
		}
	}
	yes := true
	ctype, mat, rating := col("CPN_TYPE"), col("MAT_DT"), col("MOODYS")
	ctype.Values, mat.DateFormat = map[string]string{"F": "fixed", "V": "float"}, ptr("YYYYMMDD")
	rating.Values = ratingPresets[1].apply(ratings.Values)
	if len(rating.Values) != len(ratings.Values) {
		t.Errorf("the Moody's preset maps %v of %v", rating.Values, ratings.Values)
	}
	st := &layoutState{Name: "Moody's extract", Record: assets.RecordBondHoldings, File: fileState{Type: "delimited", Delimiter: "|", Header: &yes, SkipRows: 1},
		Fields: map[string]*specState{"asset_id": col("SEC_ID"), "coupon_type": ctype, "par": col("PAR_AMT"), "book_value": col("BOOK_VAL"), "market_value": col("MKT_VAL"),
			"coupon_rate": col("CPN_RATE"), "maturity_date": mat, "frequency": col("FREQ"), "rating": rating, "asset_class": col("CLASS"), "index": col("IDX"), "spread": col("SPRD")}}
	p := (&Server{}).previewAssets(wizardCatalogOf(st.Record), renderLayout(st, sample, nil, time.Now()), &previewReq{Path: sample}, st)
	if len(p.Errors) != 0 || p.Accepted != 7 || p.Rejected != 0 {
		t.Fatalf("preview: %+v accepted %d %+v", p.Errors, p.Accepted, p.Rejects)
	}
	got := map[string]string{}
	for _, r := range p.Rows {
		got[r["asset_id"]] = r["rating"]
	}
	if got["BND001"] != "AA" || got["BND002"] != "BBB" || got["BND005"] != "CCC" || got["BND006"] != "AAA" || got["BND007"] != "NR" {
		t.Errorf("ratings read: %v", got)
	}
}

// externalHoldingsState is the external holdings file's layout.
func externalHoldingsState() *layoutState {
	yes := true
	naic := col("NAIC")
	naic.Values = ratingPresets[2].apply([]string{"1.B", "2.A", "2.C", "1.A"})
	return &layoutState{Name: "Vendor pools", Record: assets.RecordExternalHoldings, File: fileState{Type: "delimited", Delimiter: ",", Header: &yes},
		Fields: map[string]*specState{"asset_id": col("CUSIP"), "par": col("Par"), "book_value": col("Book Value"), "market_value": col("Market Value"),
			"rating": naic, "asset_class": col("Sector"), "vendor_duration": col("Eff Duration")},
		Attributes: map[string]*specState{"manager": col("Manager")}}
}

// The external holdings file.
func TestAssetLayoutExternalHoldings(t *testing.T) {
	sample := vendorLike + "external_holdings.csv"
	sn := sniff(disk, sniffReq{Path: sample, Record: assets.RecordExternalHoldings})
	for f, c := range map[string]string{"asset_id": "CUSIP", "par": "Par", "book_value": "Book Value", "market_value": "Market Value", "rating": "NAIC", "asset_class": "Sector", "vendor_duration": "Eff Duration"} {
		if i, ok := sn.Suggest[f]; !ok || sn.Columns[i].Name != c {
			t.Errorf("suggested for %s: %v %v, want %s", f, i, ok, c)
		}
	}
	st := externalHoldingsState()
	p := (&Server{}).previewAssets(wizardCatalogOf(st.Record), renderLayout(st, sample, nil, time.Now()), &previewReq{Path: sample}, st)
	if len(p.Errors) != 0 || p.Accepted != 3 || p.Totals["par"] != 3500000 || len(p.Assets.Holdings) != 2 || p.Assets.Holdings[0].Kind != holdingExternal {
		t.Fatalf("preview: %+v accepted %d totals %v holdings %+v", p.Errors, p.Accepted, p.Totals, p.Assets.Holdings)
	}
	if p.Rows[0]["rating"] != "1" || p.Rows[0]["manager"] != "Alpha" {
		t.Errorf("first record: %v", p.Rows[0])
	}
}

// cashflowsState is the long cash flow file's layout: dates MM/DD/YYYY,
// the flows' signs flipped, principal split, balances.
func cashflowsState() *layoutState {
	yes := true
	neg := func(c string) *specState { sp := col(c); sp.Scale = ptr(-1.0); return sp }
	date := col("Proj Date")
	date.DateFormat = ptr("MM/DD/YYYY")
	return &layoutState{Name: "Vendor cash flows", Record: assets.RecordExternalCashflows, File: fileState{Type: "delimited", Delimiter: ",", Header: &yes},
		Fields: map[string]*specState{"asset_id": col("Asset ID"), "date": date, "interest": neg("Interest"), "scheduled_principal": neg("Sched Prin"),
			"prepayment": neg("Prepay"), "default_loss": neg("Default"), "recovery": neg("Recovery"),
			"par_balance": col("Par Bal"), "book_value_balance": col("Book Bal"), "market_value_balance": col("MV Bal")},
		Attributes: map[string]*specState{}}
}

// A long cash flow file: previewed, checked against its holdings (each
// mismatch), and its first asset's balances against the engine's par.
func TestAssetLayoutCashflows(t *testing.T) {
	dir := t.TempDir()
	sample := vendorLike + "cashflows_long.csv"
	sn := sniff(disk, sniffReq{Path: sample, Record: assets.RecordExternalCashflows})
	if sn.Wide {
		t.Error("a long file is not wide")
	}
	for f, c := range map[string]string{"asset_id": "Asset ID", "date": "Proj Date", "interest": "Interest", "scheduled_principal": "Sched Prin", "prepayment": "Prepay",
		"default_loss": "Default", "recovery": "Recovery", "par_balance": "Par Bal", "book_value_balance": "Book Bal", "market_value_balance": "MV Bal"} {
		if i, ok := sn.Suggest[f]; !ok || sn.Columns[i].Name != c {
			t.Errorf("suggested for %s: %v %v, want %s", f, i, ok, c)
		}
	}
	// The holdings' layout, saved where the wizard saves it.
	hl := filepath.Join(dir, "formats", "assets", "pools.yaml")
	if err := disk.Write(hl, renderLayout(externalHoldingsState(), "", nil, time.Now())); err != nil {
		t.Fatal(err)
	}
	st := cashflowsState()
	s := &Server{}
	read := func(holdings string) *previewResp {
		return s.previewAssets(wizardCatalogOf(st.Record), renderLayout(st, sample, nil, time.Now()), &previewReq{Path: sample, Holdings: holdings, HoldingsLayout: hl}, st)
	}
	p := read(vendorLike + "external_holdings.csv")
	if len(p.Errors) != 0 || p.Read != 24 || p.Accepted != 24 || p.Rejected != 0 {
		t.Fatalf("preview: %+v read %d accepted %d %+v", p.Errors, p.Read, p.Accepted, p.Rejects)
	}
	a := p.Assets
	if a.Flows.Assets != 4 || a.Flows.Scenarios != 0 || a.Flows.Totals["principal"] != 3600000-14000 ||
		a.Flows.Totals["default_loss"] != 10000 || a.Flows.Totals["recovery"] != 4000 {
		t.Errorf("summary: %+v", a.Flows)
	}
	c := a.Check
	if c == nil || c.Error != "" || c.Matched != 3 || c.NoHolding.Count != 1 || c.NoHolding.IDs[0] != "XTRA1" || c.NoFlows.Count != 0 || c.ParMissing.Count != 0 {
		t.Fatalf("against its holdings: %+v", c)
	}
	r := a.Reconcile
	if r == nil || r.Asset != "POOL1" || r.FromFlows || r.OpeningPar != 1000000 || len(r.Rows) != 3 || r.Rows[0].Date != "2026-02-28" ||
		r.Rows[0].EnginePar != *r.Rows[0].Par || r.Rows[2].EnginePar != 790000 || *r.Rows[2].Market != 774200 {
		t.Errorf("reconciliation: %+v %+v", r, r.Rows)
	}
	// Each mismatch: a holding with no flows, flows with no holding, par
	// apart.
	c = read(vendorLike + "external_holdings_mismatch.csv").Assets.Check
	if c.Error != "" || c.NoFlows.Count != 1 || c.NoFlows.IDs[0] != "HOLD9" || !slices.Equal(c.NoHolding.IDs, []string{"POOL2", "XTRA1"}) ||
		c.ParMissing.Count != 1 || c.ParMissing.IDs[0] != "PP1" {
		t.Errorf("the mismatches: %+v", c)
	}
	// The legacy holdings CSV, through the built-in layout.
	legacy := filepath.Join(dir, "legacy.csv")
	disk.Write(legacy, []byte("asset_id,source,par,book_value,market_value,cashflow_id\nP1,external,1000000,1000000,990000,POOL1\n"))
	p = s.previewAssets(wizardCatalogOf(st.Record), renderLayout(st, sample, nil, time.Now()), &previewReq{Path: sample, Holdings: legacy, HoldingsLayout: assets.BuiltinLegacyHoldings}, st)
	if c := p.Assets.Check; c.Error != "" || c.Matched != 1 || c.NoHolding.Count != 3 {
		t.Errorf("against a legacy file: %+v", c)
	}
	// Signs not flipped: the flows are negative. Every row paying principal
	// is refused at the row, naming the negative scheduled principal (as a
	// negative default loss or recovery already was).
	for _, n := range []string{"interest", "scheduled_principal", "prepayment", "default_loss", "recovery"} {
		st.Fields[n].Scale = nil
	}
	if p := read(vendorLike + "external_holdings.csv"); p.Read != 24 || p.Rejected != 19 || len(p.Rejects) == 0 ||
		!strings.Contains(p.Rejects[0].Reason, "scheduled_principal = -50000 must not be negative") {
		t.Errorf("unflipped: read %d rejected %d %+v", p.Read, p.Rejected, p.Rejects)
	}
	// The layout as a whole: neither date nor month.
	st = cashflowsState()
	delete(st.Fields, "date")
	if errs := read("").Errors; len(errs) != 1 || errs[0].Step != 3 || !strings.Contains(errs[0].Message, "map one of date") {
		t.Errorf("no date: %+v", errs)
	}
	// Saved, it loads in the assets package's loader.
	st = cashflowsState()
	raw, err := layoutBytes(disk, saveLayoutReq{Path: filepath.Join(dir, "formats", "assets", "flows.yaml"), Sample: sample, Layout: st}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if l, err := assets.ParseLayout(raw, "flows.yaml"); err != nil || l.Catalog() != assets.ExternalCashflowsCatalog() {
		t.Errorf("the saved layout: %v\n%s", err, raw)
	}
}

// A per-scenario file by month, and a wide one (detected, refused).
func TestAssetLayoutScenariosAndWide(t *testing.T) {
	sample := vendorLike + "cashflows_scenarios.csv"
	yes := true
	st := &layoutState{Name: "Scenario flows", Record: assets.RecordExternalCashflows, File: fileState{Type: "delimited", Delimiter: ",", Header: &yes},
		Fields: map[string]*specState{"asset_id": col("CUSIP"), "scenario": col("Scen"), "month": col("Month"), "interest": col("Int"), "principal": col("Prin")}}
	sn := sniff(disk, sniffReq{Path: sample, Record: assets.RecordExternalCashflows})
	for f, i := range map[string]int{"asset_id": 0, "scenario": 1, "month": 2, "interest": 3, "principal": 4} {
		if sn.Suggest[f] != i {
			t.Errorf("suggested for %s: %d, want %d", f, sn.Suggest[f], i)
		}
	}
	p := (&Server{}).previewAssets(wizardCatalogOf(st.Record), renderLayout(st, sample, nil, time.Now()), &previewReq{Path: sample, Holdings: vendorLike + "external_holdings.csv"}, st)
	if len(p.Errors) != 0 || p.Accepted != 54 || p.Assets.Flows.Scenarios != 3 || p.Assets.Flows.Assets != 3 {
		t.Fatalf("scenarios: %+v accepted %d %+v", p.Errors, p.Accepted, p.Assets.Flows)
	}
	if c := p.Assets.Check; c.Error != "choose the holdings file's format" {
		t.Errorf("no holdings format: %+v", c)
	}
	if wide := sniff(disk, sniffReq{Path: vendorLike + "cashflows_wide.csv", Record: assets.RecordExternalCashflows}); !wide.Wide {
		t.Error("the wide file is not detected")
	}
	if wide := sniff(disk, sniffReq{Path: vendorLike + "cashflows_wide.csv", Record: assets.RecordBondHoldings}); wide.Wide {
		t.Error("only a cash flow file is refused as wide")
	}
}

// A fixed-width bond file reads through the asset catalog as a delimited
// one does.
func TestAssetLayoutFixedWidth(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "bonds.txt")
	disk.Write(sample, []byte("BOND000001F 0001000000 0000990000 0000985000 0.05000 2031-06-30 2\nBOND000002F 0000500000 0000500000 0000495000 0.04000 2029-12-31 2\n"))
	at := func(start, length int) *specState { return &specState{Start: ptr(start), Length: ptr(length)} }
	ctype := at(11, 1)
	ctype.Values = map[string]string{"F": "fixed"}
	st := &layoutState{Name: "Fixed bonds", Record: assets.RecordBondHoldings, File: fileState{Type: "fixed_width"},
		Fields: map[string]*specState{"asset_id": at(1, 10), "coupon_type": ctype, "par": at(13, 10), "book_value": at(24, 10), "market_value": at(35, 10),
			"coupon_rate": at(46, 7), "maturity_date": at(54, 10), "frequency": at(65, 1)}}
	p := (&Server{}).previewAssets(wizardCatalogOf(st.Record), renderLayout(st, sample, nil, time.Now()), &previewReq{Path: sample}, st)
	if len(p.Errors) != 0 || p.Accepted != 2 || p.Totals["par"] != 1500000 {
		t.Errorf("fixed width: %+v accepted %d %v %+v", p.Errors, p.Accepted, p.Totals, p.Rejects)
	}
}

// A bond principal schedule file (AM1a): its columns suggested, previewed
// with the run's checks (an amount not above 0 rejected),
// and its amounts totaled.
func TestAssetLayoutPrincipalSchedule(t *testing.T) {
	sample := filepath.Join(t.TempDir(), "sinks.csv")
	if err := os.WriteFile(sample, []byte("CUSIP,Pay Date,Amount\nS1,2030-06-30,100000\nS1,2031-06-30,250000\nS2,2032-01-31,-5\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sn := sniff(disk, sniffReq{Path: sample, Record: assets.RecordPrincipalSchedule})
	for f, c := range map[string]string{"asset_id": "CUSIP", "date": "Pay Date", "amount": "Amount"} {
		if i, ok := sn.Suggest[f]; !ok || sn.Columns[i].Name != c {
			t.Errorf("suggested for %s: %v %v, want %s", f, i, ok, c)
		}
	}
	yes := true
	st := &layoutState{Name: "Sinks", Record: assets.RecordPrincipalSchedule, File: fileState{Type: "delimited", Delimiter: ",", Header: &yes},
		Fields: map[string]*specState{"asset_id": col("CUSIP"), "date": col("Pay Date"), "amount": col("Amount")}, Attributes: map[string]*specState{}}
	p := (&Server{}).previewAssets(wizardCatalogOf(st.Record), renderLayout(st, sample, nil, time.Now()), &previewReq{Path: sample}, st)
	if len(p.Errors) != 0 || p.Read != 3 || p.Accepted != 2 || p.Rejected != 1 || p.Totals["amount"] != 350000 {
		t.Fatalf("preview: %+v read %d accepted %d rejected %d totals %v", p.Errors, p.Read, p.Accepted, p.Rejected, p.Totals)
	}
}
