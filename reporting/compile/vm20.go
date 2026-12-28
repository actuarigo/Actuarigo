package compile

// The VM-20 chapter's composition (US4): the minimum reserve of VM-20 2.A
// per exclusion test group and reserving category (vm20_minimum_reserve),
// its allocation to policies (2.C; vm20_allocation, through runner.Allocate
// with the step driver) and each block's part (vm20_block_reserve). The NPR,
// the deterministic and stochastic reserves and the exclusion tests are the
// chapter's own steps (US1b, US1c, US3a, US3b); these functions read their
// results and never project or solve. These calculations have not been
// vetted. Do not rely on them for valuation reporting.

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
)

// InformationFunctions are the derived functions whose scalars are a
// test's figures or a split's shares, not amounts: the analysis of change
// takes no movement of them (US4): the asset split's shares (US2b), the
// exclusion tests' ratios and sums (US3b).
var InformationFunctions = []string{"asset_split", "exclusion_ratio", "det_net_premium_test", "exclusion_skipped"}

// VM20Part is one exclusion test group's minimum reserve in one reserving
// category (VM-20 2.A): the sum of the policy minimum NPRs (NPR), the due
// and deferred premium asset (DPA), the deterministic and stochastic
// reserves taken for the category (DR, SR; HasDR, HasSR when calculated:
// the group's gates ran them), the excess over NPR − DPA and the reserve.
type VM20Part struct {
	Group, Category string
	NPR, DPA        float64
	DR, SR          float64
	HasDR, HasSR    bool
	Excess, Reserve float64
}

// The bases a VM-20 minimum reserve is on (VM-20 8.D): after reinsurance
// ceded (the minimum reserve, the blank) or before.
const (
	VM20Post = "post"
	VM20Pre  = "pre"
)

// vm20CategoryOrder are VM-20's reserving categories (2.A), in its order: the
// rule set's labels (regimes/us_stat/vm20/categories.yaml).
var vm20CategoryOrder = []string{"term", "ulsg", "all_other"}

// unitOfNode is the unit a node of a step per unit values (its ID's part
// after "unit="), "" for none.
func unitOfNode(id string) string {
	i := strings.LastIndex(id, "unit=")
	if i < 0 {
		return ""
	}
	return id[i+len("unit="):]
}

// lineCategories are, from a reserving categories' grouping result (unit
// → line → ids), each line's category.
func lineCategories(r *Result) map[string]string {
	out := map[string]string{}
	for cat, byLine := range r.Units {
		for line := range byLine {
			out[line] = cat
		}
	}
	return out
}

// solveSum is the sum of ids' solve values (their scalars; a gated-out
// step none: has false).
func solveSum(in rungraph.Inputs, ids []string) (v float64, has bool, why string) {
	r := collect(in, ids)
	if r.NotComputed != "" {
		return 0, false, r.NotComputed
	}
	for _, s := range r.Scalars {
		v += s.Value
		has = true
	}
	return v, has, ""
}

// vm20Bridge are a group's modeled reserve steps before reinsurance, for
// VM-20 8.C.18 on the minimum reserve after it (vm20Group).
type vm20Bridge struct {
	drIDs, srIDs, drCat, srCat []string
}

// notThere is why, or what is not there, as a not-computed reason.
func notThere(why, what string) string {
	if why != "" {
		return why
	}
	return "not computed: " + what + " is not there (VM-20 8.C.18)"
}

// nonGuaranteedYRT reports whether a group (its lines' records, line →
// records) cedes to a yearly renewable term treaty whose rates are not
// guaranteed (reinsurance.Treaty.NonGuaranteedRates), and why it cannot
// be valued: such a group also ceding to another treaty, whose modeled
// reserves after reinsurance would need the other treaties' cash flows
// without the non-guaranteed one's.
func (c *compiler) nonGuaranteedYRT(lines map[string][]string, group string) (bool, string) {
	ng, other := false, ""
	for _, line := range slices.Sorted(maps.Keys(lines)) {
		ts := c.model.Treaties(line)
		if ts == nil {
			continue
		}
		for _, t := range ts.Treaties {
			if t.NonGuaranteedRates {
				ng = true
			} else if other == "" {
				other = t.Name
			}
		}
	}
	if ng && other != "" {
		return false, fmt.Sprintf("not computed: %s cedes to a yearly renewable term treaty whose rates are not guaranteed and to treaty %s: its modeled reserves after reinsurance (VM-20 8.C.18) are calculated only for a group ceding to treaties whose rates are not guaranteed alone", group, other)
	}
	return ng, ""
}

// byUnit are, of ids (a step per other units, its expander's token), each
// unit's solve value under the group g (units "<g>/<category>"), by
// category.
func byUnit(in rungraph.Inputs, ids []string, g string) (map[string]float64, string) {
	out := map[string]float64{}
	for _, d := range resolveIDs(in, ids) {
		cat, ok := strings.CutPrefix(unitOfNode(d), g+"/")
		if !ok || strings.Contains(cat, "/") {
			continue
		}
		if _, nn := in[d].(rungraph.NotNeededOutput); nn {
			continue
		}
		r, why := result(in[d])
		if why != "" {
			return nil, why
		}
		for _, s := range r.Scalars {
			out[cat] += s.Value
		}
	}
	return out, ""
}

// vm20MinimumNode is vm20_minimum_reserve, of: [groups, categories, npr,
// dr, sr, dr by category, sr by category] (the exclusion test groups'
// grouping step and the reserving categories', then steps per the groups
// and, the last two, per the groups' categories, split: category): one node
// over every group (a step per units reads another step per units only so,
// fed by its expansion), VM-20 2.A for each category c of each group,
//
//	NPR_c + max(0, X_c − (NPR_c − DPA_c))
//
// X_c the category's DR (2.A.1.a, 2.A.2.b, 2.A.3.b) or the greater of DR
// and SR (2.A.1.b, 2.A.2.c, 2.A.3.c) as the group's gates ran them, none
// (2.A.2.a, 2.A.3.a: the NPR alone) when neither ran. The DR is less the
// group's allocated PIMR (4.A), the SR plus its additional amount and less
// the PIMR (5.F), both the valuation's (us_stat: vm20: amounts; blank 0).
// A group of two or more categories takes each category's DR as the
// group's allocated in proportion to the categories' own (4.C) and each
// category's own SR (5.G); its amounts by the categories' NPR. args: basis
// post (blank: the minimum reserve, NPR net of the credit for reinsurance)
// or pre (8.D: the gross NPR, the steps given the gross runs; an eighth
// input, the stochastic exclusion test before reinsurance, lets its notes
// say when a group passing that test has its reserves calculated because
// they are required after reinsurance). Its result:
// each group's reserve (an entity scalar owned by the group) and its parts
// (Result.VM20).
func (c *compiler) vm20MinimumNode(fs *fstep, m string, u *unitCtx, id string, groups [][]string, deps []string, emit emitter) (string, error) {
	fail := func(why string) (string, error) {
		c.requireInput(fs, why)
		n := missingNode(id, why)
		n.Deps = deps
		return emit(n)
	}
	basis, _ := fs.s.Derived.Args["basis"].(string)
	if basis == "" {
		basis = VM20Post
	}
	if u != nil || len(groups) != 7 && (basis != VM20Pre || len(groups) != 8) && (basis != VM20Post || len(groups) != 11) {
		return fail("vm20_minimum_reserve is one step over every group (no per), of: [groups, categories, npr, dr, sr, dr by category, sr by category] and, on basis pre, the stochastic exclusion test before reinsurance; on basis post, optionally the four before reinsurance (dr, sr, dr by category, sr by category) for 8.C.18")
	}
	if basis != VM20Post && basis != VM20Pre {
		return fail(fmt.Sprintf("vm20_minimum_reserve: basis %s is post or pre (blank: post)", basis))
	}
	amounts := c.setup.USStat.Chapters[fs.scope.chapter].Amounts
	name, words, catWords := fs.id, c.groupWords(fs), c.categoryWords(fs)
	// The ids of a step per units, by unit.
	perUnit := func(in rungraph.Inputs, ids []string) map[string][]string {
		out := map[string][]string{}
		for _, d := range resolveIDs(in, ids) {
			if u := unitOfNode(d); u != "" {
				out[u] = append(out[u], d)
			}
		}
		return out
	}
	return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		var units map[string]map[string][]string
		var cats map[string]string
		for k, ids := range map[int][]string{0: groups[0], 1: groups[1]} {
			for _, d := range resolveIDs(in, ids) {
				r, why := result(in[d])
				if why != "" {
					return &Result{NotComputed: why}, nil
				}
				if r != nil && r.Units != nil {
					if k == 0 {
						units = r.Units
					} else {
						cats = lineCategories(r)
					}
				}
			}
		}
		nprIDs, drIDs, srIDs := perUnit(in, groups[2]), perUnit(in, groups[3]), perUnit(in, groups[4])
		var ownTest map[string][]string // basis pre: the group's own stochastic exclusion test
		if len(groups) == 8 {
			ownTest = perUnit(in, groups[7])
		}
		var grossDR, grossSR map[string][]string // basis post: the modeled reserves before reinsurance (8.C.18)
		if len(groups) == 11 {
			grossDR, grossSR = perUnit(in, groups[7]), perUnit(in, groups[8])
		}
		out := &Result{}
		var info []string
		for _, group := range slices.Sorted(maps.Keys(units)) {
			var bridge *vm20Bridge
			if len(groups) == 11 {
				ng, why := c.nonGuaranteedYRT(units[group], words(group))
				if why != "" {
					return &Result{NotComputed: why}, nil
				}
				if ng {
					bridge = &vm20Bridge{drIDs: grossDR[group], srIDs: grossSR[group], drCat: groups[9], srCat: groups[10]}
				}
			}
			parts, notes, said, why := vm20Group(in, words, catWords, group, basis, cats, nprIDs[group], drIDs[group], srIDs[group], groups[5], groups[6], amounts[group], bridge)
			if why == "" && passedOwnTest(in, ownTest[group]) && slices.ContainsFunc(parts, func(p VM20Part) bool { return p.HasSR }) {
				// It passes its own test, so the stochastic reserve (and the
				// deterministic one with it) ran because the group must
				// calculate it after reinsurance.
				notes = append(notes, fmt.Sprintf("%s passes the stochastic exclusion test before reinsurance; its reserves before reinsurance are calculated because they are required after reinsurance.", capital(words(group))))
			}
			if vm20IndexOmission(why) {
				if out.VM20UnavailableGroups == nil {
					out.VM20UnavailableGroups = map[string]string{}
				}
				out.VM20UnavailableGroups[group] = fmt.Sprintf("not computed: the VM-20 minimum reserve for %s is unavailable: %s", words(group), strings.TrimPrefix(why, "not computed: "))
				continue
			}
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			total := 0.0
			for _, p := range parts {
				total += p.Reserve
				if p.HasSR {
					if a, given := amounts[group]; !given || a.Additional == 0 {
						line := "The VM-20 stochastic reserves have no additional amount for risks the models do not capture (VM-20 5.E): none is given, so it is 0."
						if !slices.Contains(info, line) {
							info = append(info, line)
						}
					}
				}
			}
			out.VM20 = append(out.VM20, parts...)
			out.Notes = append(out.Notes, notes...)
			info = append(info, said...)
			out.Scalars = append(out.Scalars, runner.Scalar{Name: name, Level: runner.LevelEntity, Owner: group, Value: total})
		}
		out.Information = info
		return out, nil
	}})
}

// passedOwnTest says the exclusion test nodes ids (one group's) all ran
// and passed.
func passedOwnTest(in rungraph.Inputs, ids []string) bool {
	if len(ids) == 0 {
		return false
	}
	for _, d := range ids {
		r, _ := result(in[d])
		if r == nil || r.Bool == nil || !*r.Bool {
			return false
		}
	}
	return true
}

// nprParts gives add each net premium reserve of an NPR step's result r with
// its line: the per-record values (formula_reserve records: true), then the
// lines' totals (a formula_reserve without records). x is the opening
// reserve on basis pre (the gross NPR) and, on basis post, net of the credit
// for reinsurance ceded (the policy minimum NPR, VM-20 3.E); d the deferred
// premium asset at the valuation date, nil when the line's basis has none.
func nprParts(r *Result, basis string, add func(line string, x float64, d *float64)) {
	for _, v := range r.Records {
		x := v.Gross
		if basis == VM20Post {
			x = v.Value // the policy minimum NPR (3.E)
		}
		add(v.Line, x, &v.DPA)
	}
	for line, vs := range r.Lines {
		for _, v := range vs {
			a := v.Total()
			if a == nil {
				continue
			}
			x := a.OpeningReserve
			if basis == VM20Post && a.NPR != nil {
				x -= a.NPR.OpeningCredit // the policy minimum NPR (3.E)
			}
			var d *float64
			if a.DeferredPremium != nil {
				d = &a.DeferredPremium.Opening
			}
			add(line, x, d)
		}
	}
}

// keptNPR is nprParts over the records kept alone (line → record; nil every
// record): a pool's part of its units (sr_pool.go). A step's lines' totals
// without records are given whole.
func keptNPR(r *Result, basis string, kept map[string]map[string]bool, add func(line string, x float64, d *float64)) {
	if kept != nil && len(r.Records) > 0 {
		only := &Result{}
		for _, v := range r.Records {
			if kept[v.Line][v.ID] {
				only.Records = append(only.Records, v)
			}
		}
		r = only
	}
	nprParts(r, basis, add)
}

// vm20Group is one exclusion test group's VM20Parts (vm20MinimumNode),
// from its NPR, DR and SR nodes (a gated-out step's member collects no
// value: not calculated) and, for a group of two or more categories, the
// steps by category; notes in plain labels; why when an input is not
// computed.
//
// With bridge (basis post: a group ceding only to yearly renewable term
// treaties whose rates are not guaranteed), the DR and SR the group's
// gates select after reinsurance are those before reinsurance (bridge's
// steps), each category's less its credit for the reinsurance, its NPR
// before less after (VM-20 8.C.18, with no margin, applied before the
// amounts). What goes to the categories by NPR then goes by their NPR
// before reinsurance: the reserve before reinsurance excludes the ceded
// reinsurance (8.D.2), so each category's after it is its own before less
// its credit.
func vm20Group(in rungraph.Inputs, words, catWords func(string) string, group, basis string, cats map[string]string, nprIDs, drIDs, srIDs, drCat, srCat []string, amt reporting.GroupAmounts, bridge *vm20Bridge) ([]VM20Part, []string, []string, string) {
	npr, dpa, gross := map[string]float64{}, map[string]float64{}, map[string]float64{}
	for _, d := range nprIDs {
		r, why := result(in[d])
		if why != "" {
			return nil, nil, nil, why
		}
		if r == nil {
			continue
		}
		nprParts(r, basis, func(line string, x float64, d *float64) {
			npr[cats[line]] += x
			if d != nil {
				dpa[cats[line]] += *d
			}
		})
		if bridge != nil {
			nprParts(r, VM20Pre, func(line string, x float64, _ *float64) { gross[cats[line]] += x })
		}
	}
	if len(npr) == 0 {
		return nil, nil, nil, fmt.Sprintf("not computed: the net premium reserve of %s has no line valued", words(group))
	}
	dr, hasDR, why := solveSum(in, drIDs)
	if why != "" {
		return nil, nil, nil, why
	}
	sr, hasSR, why := solveSum(in, srIDs)
	if why != "" {
		return nil, nil, nil, why
	}
	var notes, info []string // info: the notes the close says itself
	if bridge != nil {
		// 8.C.18: the gates are this side's; the values before reinsurance.
		var has bool
		if hasDR {
			if dr, has, why = solveSum(in, bridge.drIDs); why != "" || !has {
				return nil, nil, nil, notThere(why, "the deterministic reserve before reinsurance of "+words(group))
			}
		}
		if hasSR {
			if sr, has, why = solveSum(in, bridge.srIDs); why != "" || !has {
				return nil, nil, nil, notThere(why, "the stochastic reserve before reinsurance of "+words(group))
			}
		}
		drCat, srCat = bridge.drCat, bridge.srCat
		if hasDR || hasSR {
			notes = append(notes, fmt.Sprintf("%s cedes only to yearly renewable term treaties whose rates are not guaranteed: its modeled reserves after reinsurance are those before reinsurance less the credit for the reinsurance, its net premium reserve before less after (VM-20 8.C.18, with no margin)", capital(words(group))))
		}
	}
	// The NPRs by which what is the group's goes to its categories.
	share, side := npr, ""
	if bridge != nil {
		share, side = gross, " before reinsurance"
	}
	order := slices.Sorted(maps.Keys(npr))
	sort.SliceStable(order, func(i, j int) bool {
		return slices.Index(vm20CategoryOrder, order[i]) < slices.Index(vm20CategoryOrder, order[j])
	})
	totalNPR := 0.0
	for _, cat := range order {
		totalNPR += npr[cat]
	}
	// split is total to the categories pro rata to values (runner.Allocate),
	// by their NPR (share: the NPR step's per-record values summed by
	// category, driver step:<npr>) when values are nil, or equally when the values
	// sum to zero or less.
	split := func(total float64, driver string, values map[string]float64) map[string]float64 {
		if values == nil {
			values = share
		}
		parts, err := runner.Allocate(runner.Scalar{Name: group, Level: runner.LevelEntity, Owner: group, Value: total}, order, driver, values)
		if err != nil {
			eq := map[string]float64{}
			for _, cat := range order {
				eq[cat] = 1
			}
			parts, _ = runner.Allocate(runner.Scalar{Name: group, Level: runner.LevelEntity, Owner: group, Value: total}, order, "specified", eq)
		}
		out := map[string]float64{}
		for i, cat := range order {
			if i < len(parts) {
				out[cat] = parts[i].Value
			}
		}
		return out
	}
	byNPR := runner.StepDriverPrefix + "npr"
	drOf, srOf := map[string]float64{}, map[string]float64{}
	if len(order) == 1 {
		drOf[order[0]], srOf[order[0]] = dr, sr
	} else {
		// VM-20 4.C: the group's DR allocated to its categories in
		// proportion to their own; 5.G: each category's own SR.
		if hasDR {
			own, why := byUnit(in, drCat, group)
			if why != "" {
				return nil, nil, nil, why
			}
			if len(own) != len(order) {
				// 4.C allocates by the categories' own: without them all,
				// no category's part can be published.
				return nil, nil, nil, fmt.Sprintf("not computed: %s holds more than one reserving category and its categories' own deterministic reserves (VM-20 4.C) are not all there", words(group))
			}
			values := make([]float64, len(order))
			for i, cat := range order {
				values[i] = own[cat]
			}
			sum := sumValues(values)
			// What goes by NPR: equal parts when the NPRs are no share.
			nprs := make([]float64, len(order))
			for i, cat := range order {
				nprs[i] = share[cat]
			}
			weights, equal := sharesOf(nprs)
			by := "by net premium reserve" + side
			if equal {
				by = "equally, as their net premium reserves" + side + " sum to zero or less or have opposite signs"
			}
			shares, rule := splitByOwn(dr, values, weights)
			for i, x := range shares {
				drOf[order[i]] = x
			}
			switch {
			case rule.kept():
				said := make([]string, len(order))
				for i, cat := range order {
					said[i] = fmt.Sprintf("%s %.2f", catWords(cat), own[cat])
				}
				reason := "have opposite signs and nearly cancel"
				if rule == splitOtherSign {
					reason = "sum to an amount of the opposite sign to the group's"
				}
				line := fmt.Sprintf("%s: its categories' own deterministic reserves %s (%s), so the group's is not allocated in proportion to them. Each category keeps its own, and the difference between their sum, %.2f, and the group's, %.2f, is allocated %s. VM-20 4.C does not say what to do in this case.", capital(words(group)), reason, strings.Join(said, ", "), sum, dr, by)
				notes, info = append(notes, line), append(info, line)
			case rule == splitWeightsOnly:
				notes = append(notes, fmt.Sprintf("%s: its categories' own deterministic reserves are zero: the group's is allocated to them %s", capital(words(group)), by))
			case math.Abs(sum-dr) > 1e-9*math.Max(1, math.Abs(dr)):
				notes = append(notes, fmt.Sprintf("%s: its categories' own deterministic reserves sum to %.2f and the group's is %.2f: the group's is allocated to them in proportion (VM-20 4.C)", capital(words(group)), sum, dr))
			}
		}
		if hasSR {
			own, why := byUnit(in, srCat, group)
			if why != "" {
				return nil, nil, nil, why
			}
			if len(own) != len(order) {
				return nil, nil, nil, fmt.Sprintf("not computed: %s holds more than one reserving category and its categories' stand-alone stochastic reserves (VM-20 5.G) are not all there", words(group))
			}
			maps.Copy(srOf, own)
		}
	}
	var parts []VM20Part
	pimr, add := split(amt.PIMR, byNPR, nil), split(amt.Additional, byNPR, nil) // the group's amounts by NPR
	for _, cat := range order {
		p := VM20Part{Group: group, Category: cat, NPR: npr[cat], DPA: dpa[cat], HasDR: hasDR, HasSR: hasSR}
		credit := 0.0
		if bridge != nil {
			credit = gross[cat] - npr[cat] // 8.C.18: the category's credit
		}
		if hasDR {
			p.DR = drOf[cat] - credit - pimr[cat] // less the allocated PIMR (4.A)
		}
		if hasSR {
			p.SR = srOf[cat] - credit + add[cat] - pimr[cat] // 5.F
		}
		formula := "the net premium reserve alone (VM-20 2.A.2.a, 2.A.3.a)"
		x, has := 0.0, false
		switch {
		case hasDR && hasSR:
			x, has = max(p.DR, p.SR), true
			formula = "the excess of the greater of the deterministic and stochastic reserves over the net premium reserve less the due and deferred premium asset (VM-20 2.A.1.b, 2.A.2.c, 2.A.3.c)"
		case hasDR:
			x, has = p.DR, true
			formula = "the excess of the deterministic reserve over the net premium reserve less the due and deferred premium asset (VM-20 2.A.1.a, 2.A.2.b, 2.A.3.b)"
		case hasSR:
			x, has = p.SR, true
			formula = "the excess of the stochastic reserve over the net premium reserve less the due and deferred premium asset"
		}
		if has {
			p.Excess = max(0, x-(p.NPR-p.DPA))
		}
		p.Reserve = p.NPR + p.Excess
		parts = append(parts, p)
		notes = append(notes, fmt.Sprintf("%s, %s: net premium reserve %.2f plus %.2f, %s", capital(words(group)), catWords(cat), p.NPR, p.Excess, formula))
	}
	return parts, notes, info, ""
}

// VM20Record is one policy's VM-20 reserve (2.C): its line, record id,
// block, exclusion test group and category; its policy minimum NPR, the
// excess allocated to it and its reserve, after reinsurance ceded and
// before (8.D).
type VM20Record struct {
	Line, ID, Block, Group, Category string
	NPR, Excess, Reserve             float64
	NPRPre, ExcessPre, ReservePre    float64
}

// VM20ReservesFile is the per-policy file a close writes from the VM-20
// allocation (US4), and VM20ReservesHeader its columns.
const VM20ReservesFile = "vm20_reserves.csv"

// VM20ReservesHeader are vm20_reserves.csv's columns.
var VM20ReservesHeader = []string{"line", "policy", "block", "group", "category", "minimum_npr", "allocated_excess", "reserve", "npr_pre_reinsurance", "allocated_excess_pre_reinsurance", "reserve_pre_reinsurance"}

func vm20CSVText(x float64) string { return strconv.FormatFloat(x, 'f', 6, 64) }

// VM20Rows are the records as vm20_reserves.csv's rows.
func VM20Rows(recs []VM20Record) [][]string {
	f := vm20CSVText
	out := make([][]string, 0, len(recs))
	for _, r := range recs {
		out = append(out, []string{r.Line, r.ID, r.Block, r.Group, r.Category, f(r.NPR), f(r.Excess), f(r.Reserve), f(r.NPRPre), f(r.ExcessPre), f(r.ReservePre)})
	}
	return out
}

// vm20AllocationNode is vm20_allocation, of: [groups, post, pre,
// categories] (the exclusion test groups' grouping step, the minimum
// reserves after and before reinsurance, vm20_minimum_reserve, and the
// reserving categories' grouping step) and args: {npr: <the NPR
// step>}: each group's excess in each category allocated to its policies in
// proportion to their policy minimum NPRs (VM-20 2.C, its best efforts:
// the excess only within the group and category that produced it), each
// policy's reserve its minimum NPR plus its part, through runner.Allocate
// with the NPR step as the driver (step:<npr>); the policies' NPRs the NPR
// step's own per-record values (formula_reserve records: true; no second
// projection). Its result: the records (the close's
// vm20_reserves.csv), each block's reserve (a block scalar, its name the
// step's), and each entity's VM-20 reserve, pre-reinsurance reserve, credit
// and each category's after and before reinsurance (entity scalars named as
// the close's balances: vm20_reserve_pre, vm20_credit, vm20_<category>,
// vm20_<category>_pre). An entity with a block the chapter does not value
// has no entity scalar.
func (c *compiler) vm20AllocationNode(fs *fstep, m string, id string, groups [][]string, deps []string, emit emitter) (string, error) {
	fail := func(why string) (string, error) {
		c.requireInput(fs, why)
		n := missingNode(id, why)
		n.Deps = deps
		return emit(n)
	}
	ref, _ := fs.s.Derived.Args["npr"].(string)
	t, _ := c.refStep(fs, ref)
	if len(groups) != 5 || t == nil || t.s.Derived == nil || t.s.Derived.Fn != "formula_reserve" && t.s.Derived.Fn != vm20NPRHeldFn {
		return fail("vm20_allocation reads [groups, post, pre, categories, npr] (npr the net premium reserve step, records: true)")
	}
	st := c.model.Structure()
	blockOf, entityOf := map[string]string{}, map[string]string{}
	if st != nil {
		for _, b := range st.Blocks {
			entityOf[b.Name] = b.Entity
			for _, l := range b.Lines {
				blockOf[l] = b.Name
			}
		}
	}
	withheld := c.withheldEntities(fs.b, fs.scope.chapter)
	name, driver, words, catWords := fs.id, runner.StepDriverPrefix+t.id, c.groupWords(fs), c.categoryWords(fs)
	return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		var units map[string]map[string][]string
		for _, d := range resolveIDs(in, groups[0]) {
			r, why := result(in[d])
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			if r != nil && r.Units != nil {
				units = r.Units
			}
		}
		unavailableGroups := map[string]string{}
		parts := func(ids []string) (map[[2]string]VM20Part, string) {
			out := map[[2]string]VM20Part{}
			for _, d := range resolveIDs(in, ids) {
				r, why := result(in[d])
				if why != "" {
					return nil, why
				}
				if r == nil {
					continue
				}
				for group, why := range r.VM20UnavailableGroups {
					if old := unavailableGroups[group]; old == "" || why < old {
						unavailableGroups[group] = why
					}
				}
				for _, p := range r.VM20 {
					out[[2]string{p.Group, p.Category}] = p
				}
			}
			return out, ""
		}
		post, why := parts(groups[1])
		if why != "" {
			return &Result{NotComputed: why}, nil
		}
		pre, why := parts(groups[2])
		if why != "" {
			return &Result{NotComputed: why}, nil
		}
		// Each record's group, and the lines to project.
		groupOf := map[string]map[string]string{} // line → id → group
		for g, byLine := range units {
			for line, ids := range byLine {
				if groupOf[line] == nil {
					groupOf[line] = map[string]string{}
				}
				for _, rid := range ids {
					groupOf[line][rid] = g
				}
			}
		}
		unavailableBlocks, unavailableEntities := map[string]string{}, map[string]bool{}
		for _, group := range slices.Sorted(maps.Keys(unavailableGroups)) {
			for line := range units[group] {
				block := blockOf[line]
				if unavailableBlocks[block] == "" {
					unavailableBlocks[block] = unavailableGroups[group]
				}
				unavailableEntities[entityOf[block]] = true
			}
		}
		for e, why := range withheld {
			if why != "" {
				unavailableEntities[e] = true // no total over its other blocks
			}
		}
		// Each record's policy minimum NPR and gross NPR: the NPR step's
		// per-record values (no second projection).
		var recs []VM20Record
		for _, d := range resolveIDs(in, groups[4]) {
			r, why := result(in[d])
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			if r == nil {
				continue
			}
			for _, v := range r.Records {
				if g, ok := groupOf[v.Line][v.ID]; ok {
					recs = append(recs, VM20Record{Line: v.Line, ID: v.ID, Block: blockOf[v.Line], Group: g, NPR: v.Value, NPRPre: v.Gross})
				}
			}
		}
		// Each record's category: its line's (the reserving categories).
		var lineCat map[string]string
		for _, d := range resolveIDs(in, groups[3]) {
			r, why := result(in[d])
			if why != "" {
				return &Result{NotComputed: why}, nil
			}
			if r != nil && r.Units != nil {
				lineCat = lineCategories(r)
			}
		}
		for i := range recs {
			recs[i].Category = lineCat[recs[i].Line]
		}
		recs = slices.DeleteFunc(recs, func(rec VM20Record) bool {
			k := [2]string{rec.Group, rec.Category}
			_, hasPost := post[k]
			_, hasPre := pre[k]
			return !hasPost || !hasPre
		})
		var notes []string
		alloc := func(get func(*VM20Record) *float64, excess func(*VM20Record) *float64, total func(*VM20Record) *float64, ps map[[2]string]VM20Part) error {
			byPart := map[[2]string][]int{}
			for i := range recs {
				k := [2]string{recs[i].Group, recs[i].Category}
				byPart[k] = append(byPart[k], i)
			}
			for _, k := range slices.SortedFunc(maps.Keys(byPart), func(a, b [2]string) int { return strings.Compare(a[0]+a[1], b[0]+b[1]) }) {
				idx := byPart[k]
				p, ok := ps[k]
				ex := 0.0
				if ok {
					ex = p.Excess
				}
				members := make([]string, len(idx))
				values := map[string]float64{}
				for j, i := range idx {
					members[j] = recs[i].Line + "/" + recs[i].ID
					values[members[j]] = *get(&recs[i])
				}
				out, err := runner.Allocate(runner.Scalar{Name: name, Level: runner.LevelEntity, Owner: k[0], Value: ex}, members, driver, values)
				if err != nil {
					// Minimum NPRs summing to zero or less: equal parts.
					eq := map[string]float64{}
					for _, mb := range members {
						eq[mb] = 1
					}
					if out, err = runner.Allocate(runner.Scalar{Name: name, Level: runner.LevelEntity, Owner: k[0], Value: ex}, members, driver, eq); err != nil {
						return err
					}
					notes = append(notes, fmt.Sprintf("%s, %s: its policies' minimum net premium reserves sum to zero or less, so its excess is allocated to them equally", capital(words(k[0])), catWords(k[1])))
				}
				for j, i := range idx {
					*excess(&recs[i]) = out[j].Value
					*total(&recs[i]) = *get(&recs[i]) + out[j].Value
				}
			}
			return nil
		}
		if err := alloc(func(r *VM20Record) *float64 { return &r.NPR }, func(r *VM20Record) *float64 { return &r.Excess }, func(r *VM20Record) *float64 { return &r.Reserve }, post); err != nil {
			return nil, err
		}
		if err := alloc(func(r *VM20Record) *float64 { return &r.NPRPre }, func(r *VM20Record) *float64 { return &r.ExcessPre }, func(r *VM20Record) *float64 { return &r.ReservePre }, pre); err != nil {
			return nil, err
		}
		sort.Slice(recs, func(i, j int) bool {
			if recs[i].Line != recs[j].Line {
				return recs[i].Line < recs[j].Line
			}
			return recs[i].ID < recs[j].ID
		})
		out := &Result{VM20Records: recs, Notes: notes, VM20UnavailableBlocks: unavailableBlocks}
		blocks := map[string]float64{}
		type tot struct{ post, pre map[string]float64 }
		ent := map[string]*tot{}
		for _, r := range recs {
			blocks[r.Block] += r.Reserve
			e := entityOf[r.Block]
			if ent[e] == nil {
				ent[e] = &tot{post: map[string]float64{}, pre: map[string]float64{}}
			}
			ent[e].post[r.Category] += r.Reserve
			ent[e].pre[r.Category] += r.ReservePre
		}
		for _, b := range slices.Sorted(maps.Keys(blocks)) {
			if unavailableBlocks[b] == "" {
				out.Scalars = append(out.Scalars, runner.Scalar{Name: name, Level: runner.LevelBlock, Owner: b, Value: blocks[b]})
			}
		}
		for _, e := range slices.Sorted(maps.Keys(ent)) {
			if unavailableEntities[e] {
				continue
			}
			t := ent[e]
			sumPost, sumPre := 0.0, 0.0
			for _, cat := range vm20CategoryOrder {
				sumPost += t.post[cat]
				sumPre += t.pre[cat]
				out.Scalars = append(out.Scalars, runner.Scalar{Name: "vm20_" + cat, Level: runner.LevelEntity, Owner: e, Value: t.post[cat]},
					runner.Scalar{Name: "vm20_" + cat + "_pre", Level: runner.LevelEntity, Owner: e, Value: t.pre[cat]})
			}
			out.Scalars = append(out.Scalars, runner.Scalar{Name: "vm20_reserve_entity", Level: runner.LevelEntity, Owner: e, Value: sumPost},
				runner.Scalar{Name: "vm20_reserve_pre", Level: runner.LevelEntity, Owner: e, Value: sumPre},
				runner.Scalar{Name: "vm20_credit", Level: runner.LevelEntity, Owner: e, Value: sumPre - sumPost})
		}
		return out, nil
	}})
}

// vm20BlockNode is vm20_block_reserve per block, of: [allocation]: the
// block's part of the allocation (its block scalar); with basis: pre, the
// block's policies' reserves before reinsurance (OT2a: the US stat basis's
// reserve before reinsurance per block).
func (c *compiler) vm20BlockNode(fs *fstep, m string, id string, groups [][]string, deps []string, emit emitter) (string, error) {
	block, ok := strings.CutPrefix(m, "block=")
	basis, _ := fs.s.Derived.Args["basis"].(string)
	if !ok || len(groups) != 1 || basis != "" && basis != VM20Post && basis != VM20Pre {
		c.requireInput(fs, "vm20_block_reserve is per block, of: [the VM-20 allocation step], its basis post (blank) or pre")
		return emit(missingNode(id, fs.missing))
	}
	name := fs.id
	return emit(rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		r := collect(in, groups[0])
		if r.NotComputed != "" {
			return r, nil
		}
		var pre float64
		for _, d := range resolveIDs(in, groups[0]) {
			a, _ := result(in[d])
			if a == nil {
				continue
			}
			if why := a.VM20UnavailableBlocks[block]; why != "" {
				return &Result{NotComputed: why}, nil
			}
			if basis == VM20Pre {
				for _, rec := range a.VM20Records {
					if rec.Block == block {
						pre += rec.ReservePre
					}
				}
			}
		}
		if basis == VM20Pre {
			return &Result{Scalars: []runner.Scalar{{Name: name, Level: runner.LevelBlock, Owner: block, Value: pre}}}, nil
		}
		v := 0.0
		for _, s := range r.Scalars {
			if s.Level == runner.LevelBlock && s.Owner == block {
				v += s.Value
			}
		}
		return &Result{Scalars: []runner.Scalar{{Name: name, Level: runner.LevelBlock, Owner: block, Value: v}}}, nil
	}})
}
