package compile

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
)

// A group ceding only to yearly renewable term treaties whose rates are not
// guaranteed (VM-20 8.C.18), by hand: each category's modeled reserves
// after reinsurance are its own before it (8.D.2: without the ceded
// reinsurance) less its credit, whatever rule its deterministic reserve is
// allocated by, and so the group's sums. What each category publishes is
// its net premium reserve and any excess of the greater modeled reserve.
func TestVM20NonGuaranteedYRTSplit(t *testing.T) {
	type list = []float64
	order := []string{"ulsg", "term", "all_other"}
	gross, net, stochastic := list{300, 100}, list{100, 90}, list{700, 200}
	in4C, byNPR := "in proportion (VM-20 4.C)", "is allocated by net premium reserve before reinsurance"
	for _, c := range []struct {
		name            string
		gross, net, dpa list
		own             list // the categories' own deterministic reserves
		dr              float64
		sr              list // their own stochastic reserves; nil: not calculated
		amt             reporting.GroupAmounts
		before, srWant  list // their modeled reserves before reinsurance
		held            float64
		said            string
	}{
		{"opposite sign to the group's", gross, net, nil, list{400, -1000}, 900, nil, reporting.GroupAmounts{}, list{1525, -625}, nil, 1325 + 90, byNPR},
		{"opposite sign, with deferred premiums", gross, net, list{20, 5}, list{400, -1000}, 900, nil, reporting.GroupAmounts{}, list{1525, -625}, nil, 1345 + 90, byNPR},
		{"nearly cancel", gross, net, nil, list{1000, -999}, 41, stochastic, reporting.GroupAmounts{}, list{1030, -989}, stochastic, 830 + 190, byNPR},
		{"all zero", gross, net, nil, list{0, 0}, 800, stochastic, reporting.GroupAmounts{}, list{600, 200}, stochastic, 500 + 190, "are zero: the group's is allocated to them by net premium reserve before reinsurance"},
		{"in proportion", gross, net, nil, list{1000, 500}, 3000, stochastic, reporting.GroupAmounts{}, list{2000, 1000}, stochastic, 1800 + 990, in4C},
		{"net premium reserves before reinsurance no share", list{300, -10}, net, nil, list{1000, -999}, 41, nil, reporting.GroupAmounts{}, list{1020, -979}, nil, 820 + 90, "is allocated equally, as their net premium reserves before reinsurance"},
		{"none before reinsurance, some after", list{300, 0}, net, nil, list{400, -1000}, 900, nil, reporting.GroupAmounts{}, list{1900, -1000}, nil, 1700 + 90, byNPR},
		{"with PIMR", gross, net, nil, list{1000, 500}, 3000, stochastic, reporting.GroupAmounts{PIMR: 1000}, list{1250, 750}, list{-50, -50}, 1050 + 740, in4C},
		{"with an additional amount", gross, net, nil, list{1000, 500}, 3000, stochastic, reporting.GroupAmounts{Additional: 4000}, list{2000, 1000}, list{3700, 1200}, 3500 + 1190, in4C},
		{"with both", gross, net, nil, list{1000, 500}, 3000, stochastic, reporting.GroupAmounts{PIMR: 40, Additional: 80}, list{1970, 990}, list{730, 210}, 1770 + 980, in4C},
		{"three categories", list{300, 100, 100}, list{100, 90, 40}, nil, list{500, 500, -1100}, 900, list{700, 200, 100}, reporting.GroupAmounts{PIMR: 50}, list{1070, 690, -910}, list{670, 190, 90}, 870 + 680 + 40, byNPR},
	} {
		n := len(c.own)
		scalar := func(v float64) *Result { return &Result{Scalars: []runner.Scalar{{Value: v}}} }
		npr, in := &Result{}, rungraph.Inputs{"dr": scalar(c.dr), "sr": scalar(850)}
		cats := map[string]string{}
		var drCat, srCat, srIDs []string
		for i := range n {
			v := RecordValue{Line: order[i], Gross: c.gross[i], Value: c.net[i]}
			if c.dpa != nil {
				v.DPA = c.dpa[i]
			}
			npr.Records = append(npr.Records, v)
			cats[order[i]] = order[i]
			drCat = append(drCat, "dr/unit=g/"+order[i])
			in[drCat[i]] = scalar(c.own[i])
			if c.sr != nil {
				srCat, srIDs = append(srCat, "sr/unit=g/"+order[i]), []string{"sr"}
				in[srCat[i]] = scalar(c.sr[i])
			}
		}
		in["npr"] = npr
		same := func(s string) string { return s }
		run := func(basis string, bridge *vm20Bridge) ([]VM20Part, string) {
			parts, said, _, why := vm20Group(in, same, same, "g", basis, cats, []string{"npr"}, []string{"dr"}, srIDs, drCat, srCat, c.amt, bridge)
			if why != "" || len(parts) != n {
				t.Fatalf("%s, %s: %q %+v", c.name, basis, why, parts)
			}
			slices.SortFunc(parts, func(a, b VM20Part) int {
				return slices.Index(order, a.Category) - slices.Index(order, b.Category)
			})
			return parts, strings.Join(said, "\n")
		}
		before, _ := run(VM20Pre, nil)
		after, notes := run(VM20Post, &vm20Bridge{drIDs: []string{"dr"}, srIDs: srIDs, drCat: drCat, srCat: srCat})
		near := func(what string, got, want float64) {
			if math.Abs(got-want) > 1e-9 {
				t.Errorf("%s: %s: %v, want %v", c.name, what, got, want)
			}
		}
		var held, credits, dr, sr, wantSR float64
		for i := range n {
			credit := c.gross[i] - c.net[i]
			near(order[i]+"'s deterministic reserve before reinsurance", before[i].DR, c.before[i])
			near(order[i]+"'s deterministic reserve after", after[i].DR, c.before[i]-credit)
			if c.sr != nil {
				near(order[i]+"'s stochastic reserve before reinsurance", before[i].SR, c.srWant[i])
				near(order[i]+"'s stochastic reserve after", after[i].SR, c.srWant[i]-credit)
				wantSR += c.sr[i]
			}
			held, credits, dr, sr = held+after[i].Reserve, credits+credit, dr+after[i].DR, sr+after[i].SR
		}
		near("the categories' deterministic reserves", dr, c.dr-c.amt.PIMR-credits)
		if c.sr != nil {
			near("the categories' stochastic reserves", sr, wantSR+c.amt.Additional-c.amt.PIMR-credits)
		}
		near("the group's published reserve", held, c.held)
		if !strings.Contains(notes, c.said) {
			t.Errorf("%s: the notes do not say %q: %q", c.name, c.said, notes)
		}
	}
}
