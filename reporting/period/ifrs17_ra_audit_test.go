package period

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
)

// suppliedLine is a line added to the payout fixture beside spia: records
// from to to of spia.csv (1-based) with ids prefixed, policy_count set to
// count on the records up to scaleTo, valued by a supplied amount.
type suppliedLine struct {
	name, prefix      string
	from, to, scaleTo int
	count             string
	amount            float64
}

// recordsOf are spia.csv's records from to to, ids prefixed, policy_count
// count on the records up to scaleTo.
func recordsOf(t *testing.T, src string, l suppliedLine) string {
	t.Helper()
	rows := strings.Split(readText(t, src), "\n")
	out := []string{rows[0]}
	for i := 1; i < len(rows); i++ {
		if rows[i] == "" || i < l.from || i > l.to {
			continue
		}
		f := strings.Split(rows[i], ",")
		f[0] = l.prefix + f[0]
		if i <= l.scaleTo {
			f[5] = l.count
		}
		out = append(out, strings.Join(f, ","))
	}
	return strings.Join(out, "\n") + "\n"
}

// suppliedAmountsClose signs the payout fixture's first close with the
// added lines in spia's block (cohorts by whole block), every line valued
// by its supplied amount (spia's spiaAmount), and returns the signed
// close's folder.
func suppliedAmountsClose(t *testing.T, spiaAmount float64, added ...suppliedLine) string {
	t.Helper()
	model, _, dir := ifrs17Fixture(t, "payout")
	src := filepath.Join(dir, "inforce", "spia.csv")
	lines, names := "", []string{"spia"}
	supplied := fmt.Sprintf("      spia: {amount: %g}\n", spiaAmount)
	for _, l := range added {
		lines += "  - name: " + l.name + "\n    product: spia\n    inforce: inforce/" + l.name + ".csv\n    inforce_layout: ../inforce/spia_layout.yaml\n    assumptions: ../assumptions/spia.yaml\n"
		write(t, filepath.Join(dir, "inforce", l.name+".csv"), recordsOf(t, src, l))
		names = append(names, l.name)
		supplied += fmt.Sprintf("      %s: {amount: %g}\n", l.name, l.amount)
	}
	write(t, model.Projection, readText(t, model.Projection)+lines)
	blocks := filepath.Join(dir, "blocks.yaml")
	write(t, blocks, strings.Replace(readText(t, blocks), "lines: [spia]", "lines: ["+strings.Join(names, ", ")+"]", 1))
	val := filepath.Join(dir, "valuations", "ifrs17.yaml")
	raw := strings.Replace(readText(t, val), "  current_curve: ifrs_rf\n", `  current_curve: ifrs_rf
  ra_method: {entities: {payout_co: supplied}}
  ra_supplied:
    lines:
`+supplied, 1)
	raw = strings.Replace(raw, ", actuals: ../actuals/2026-01-31.csv", "", 1)
	write(t, val, raw+`ifrs17:
  blocks:
    payout: {cohorts_by: whole_block}
`)
	f, p, run := ifrs17Close(t, model)
	if len(run.Open) != 0 || len(run.Failed) != 0 {
		t.Fatalf("open %v failed %v", run.Open, run.Failed)
	}
	sign(t, f, "2026-01-31")
	return filepath.Join(filepath.Dir(p.Dir), "2026-01-31")
}

// byOwner is a node's scalars summed by owner.
func byOwner(t *testing.T, signed, node string) map[string]float64 {
	t.Helper()
	out, err := rungraph.ReadScalars(filepath.Join(signed, "results"), node)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]float64{}
	for _, sc := range out.Scalars {
		m[sc.Owner] += sc.Value
	}
	return m
}

// checkSupplied checks the products' amounts and carried ratios, the
// cohorts' risk adjustments and the entity's.
func checkSupplied(t *testing.T, signed string, amounts, cohorts, ratios map[string]float64, entity, ratioTol float64) {
	t.Helper()
	if got := scalar(t, signed, "ifrs17/ra_entity/entity=payout_co"); math.Abs(got-entity) > 0.005 {
		t.Errorf("entity risk adjustment %.6f, want %.2f", got, entity)
	}
	got := byOwner(t, signed, "ifrs17/ra_amount")
	for line, amount := range amounts {
		if math.Abs(got[line]-amount) > 0.005 {
			t.Errorf("product %s risk adjustment %.6f, supplied %.2f", line, got[line], amount)
		}
	}
	for cohort, want := range cohorts {
		n := "ifrs17/ra/unit=payout/whole_block/2026/" + cohort + "/payout_co"
		if got := scalar(t, signed, n); math.Abs(got-want) > 0.005 {
			t.Errorf("cohort %s risk adjustment %.6f, want %.6f", cohort, got, want)
		}
	}
	ratio := byOwner(t, signed, "ifrs17/ra_ratio")
	for line, want := range ratios {
		if math.Abs(ratio[line]-want) > ratioTol {
			t.Errorf("product %s risk adjustment ratio %.12f, want %.12f", line, ratio[line], want)
		}
	}
}

func TestAuditIFRS17SuppliedAmountsByProduct(t *testing.T) {
	signed := suppliedAmountsClose(t, 1200,
		suppliedLine{name: "spia_copy", prefix: "copy_", from: 1, to: math.MaxInt, amount: 3600})
	// For either product, its supplied amount A is allocated across cohorts
	// in proportion to its own outflows: sum_i A * O_i / sum_i O_i = A.
	// Sharing a cohort does not change A. The entity totals 1200+3600=4800.
	//
	// Worked by hand. The copy's records are the original's, so each
	// product has the same PV of outflows in each of the two cohorts:
	//   onerous O_on = 3,173,148.495066 / 2 = 1,586,574.247533
	//   other   O_ot = 3,046,186.421992 / 2 = 1,523,093.210996
	//   product O    = O_on + O_ot          = 3,109,667.458529
	// spia (A = 1,200): onerous 1,200 x O_on/O = 612.248455, other
	// 1,200 x O_ot/O = 587.751545; 612.248455 + 587.751545 = 1,200.
	// spia_copy (A = 3,600): 1,836.745365 + 1,763.254635 = 3,600.
	// Cohort onerous 612.248455 + 1,836.745365 = 2,448.993820 (= 4,800 x
	// O_on/O); other 587.751545 + 1,763.254635 = 2,351.006180.
	// Carried ratio A / O: spia 1,200 / 3,109,667.458529 = 0.000385893,
	// spia_copy 3,600 / 3,109,667.458529 = 0.001157680, three times it.
	checkSupplied(t, signed,
		map[string]float64{"spia": 1200, "spia_copy": 3600},
		map[string]float64{"onerous": 2448.993820, "other": 2351.006180},
		map[string]float64{"spia": 0.000385893, "spia_copy": 0.001157680},
		4800, 5e-10)
	ratio := byOwner(t, signed, "ifrs17/ra_ratio")
	if math.Abs(ratio["spia_copy"]-3*ratio["spia"]) > 1e-12 {
		t.Errorf("ratios %.12f and %.12f: the second should be three times the first", ratio["spia"], ratio["spia_copy"])
	}
}

// Three products share the payout cohorts with unequal outflows, so a
// cohort's risk adjustment shared by the supplied amounts alone (ignoring
// each product's own outflows by cohort) would not pass. spia is the
// fixture's 36 records; spia_b records 1-18 with records 1-9 at 3
// policies; spia_c records 25-36. PVs of outflows the run reports:
//
//	O_{spia,on} = 1,586,574.247533  O_{spia,ot} = 1,523,093.210996  O_spia = 3,109,667.458529
//	O_{b,on}    = 1,502,194.151175  O_{b,ot}    = 1,603,741.055390  O_b    = 3,105,935.206565
//	O_{c,on}    =   555,598.024822  O_{c,ot}    =   558,232.547090  O_c    = 1,113,830.571913
//
// (cohort sums 3,644,366.423530 and 3,685,066.813476 = ra_supplied_outflows).
// Each product's cohort share A_p x O_{p,c} / O_p:
//
//	spia   (1,200): onerous 612.248455   other 587.751545   -> 1,200
//	spia_b (2,500): onerous 1,209.131913 other 1,290.868087 -> 2,500
//	spia_c (700):   onerous 349.172152   other 350.827848   -> 700
//
// Cohorts: onerous 2,170.552520, other 2,229.447480 (total 4,400).
// Carried ratios A_p / O_p: spia 0.000385893352, spia_b 0.000804910545,
// spia_c 0.000628461830.
// Pooling the amounts in each cohort and sharing them by outflows would
// give 1,866.413614 / 1,864.949126 / 668.637260 and ratios all about
// 0.0006002.
func TestIFRS17SuppliedAmountsUnequalOutflows(t *testing.T) {
	signed := suppliedAmountsClose(t, 1200,
		suppliedLine{name: "spia_b", prefix: "b_", from: 1, to: 18, scaleTo: 9, count: "3", amount: 2500},
		suppliedLine{name: "spia_c", prefix: "c_", from: 25, to: 36, amount: 700})
	checkSupplied(t, signed,
		map[string]float64{"spia": 1200, "spia_b": 2500, "spia_c": 700},
		map[string]float64{"onerous": 2170.552520, "other": 2229.447480},
		map[string]float64{"spia": 0.000385893352, "spia_b": 0.000804910545, "spia_c": 0.000628461830},
		4400, 5e-13)
}
