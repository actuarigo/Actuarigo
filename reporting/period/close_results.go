package period

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// CloseResultsFile records results used by the valuation pages beside the
// close's existing node results, reserve tables and requirements.
const CloseResultsFile = "close_results.yaml"

// CloseResults are the close's own reporting readback.
type CloseResults struct {
	FormatVersion       int                       `yaml:"format_version" blank:"0" blankclass:"feature"`
	VM20Groups          []VM20GroupResult         `yaml:"vm20_groups,omitempty"`
	ExclusionGroupNames map[string][]string       `yaml:"exclusion_group_names,omitempty"`
	EntityNotValued     []compile.EntityNotValued `yaml:"entity_not_valued,omitempty"`
	MissingInputs       []CloseMissingInput       `yaml:"missing_inputs,omitempty"`
}

// CloseMissingInput supplies the note's link target beside the reason.
type CloseMissingInput struct {
	Basis              string `yaml:"basis"`
	compile.CloseInput `yaml:",inline"`
}

// ExclusionTestResult has either an outcome or a calculation reason.
type ExclusionTestResult struct {
	Outcome compile.ExclusionOutcome `yaml:"outcome,omitempty"`
	Reason  compile.CloseInput       `yaml:"reason,omitempty"`
}

// VM20GroupResult gives the group's tests and the policy minimum NPR
// after reinsurance. A nil reserve value means no amount was calculated.
type VM20GroupResult struct {
	Basis               string              `yaml:"basis"`
	Group               string              `yaml:"group"`
	StochasticTest      ExclusionTestResult `yaml:"stochastic_test"`
	DeterministicTest   ExclusionTestResult `yaml:"deterministic_test"`
	GrossStochasticTest ExclusionTestResult `yaml:"gross_stochastic_test"`
	NetNPR              *float64            `yaml:"net_npr,omitempty" blank:"no amount was calculated" blankclass:"feature"`
	NetNPRByCategory    map[string]float64  `yaml:"net_npr_by_category,omitempty" blank:"no amount was calculated for that category" blankclass:"feature"`
	NPRReason           compile.CloseInput  `yaml:"npr_reason,omitempty"`
	DeterministicReason compile.CloseInput  `yaml:"deterministic_reason,omitempty"`
	StochasticReason    compile.CloseInput  `yaml:"stochastic_reason,omitempty"`
	MinimumReason       compile.CloseInput  `yaml:"minimum_reason,omitempty"`
}

// DecodeCloseResults reads the same result through an injected filesystem.
func DecodeCloseResults(raw []byte) (*CloseResults, error) {
	version, err := yamlx.Version(raw)
	if err != nil {
		return nil, err
	}
	if version > FormatVersion {
		return nil, fmt.Errorf("close results format_version %d is newer than %d", version, FormatVersion)
	}
	var results CloseResults
	if _, err := yamlx.Parse(raw, CloseResultsFile, &results); err != nil {
		return nil, err
	}
	return &results, nil
}

// CloseResults reads the saved results, or nil for a close without the file.
func (p *Period) CloseResults() (*CloseResults, error) {
	raw, err := yamlx.ReadFile(filepath.Join(p.Dir, CloseResultsFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return DecodeCloseResults(raw)
}

func writeCloseResults(dir string, pr *prepared, req compile.Requirements, rep *rungraph.Report) error {
	names := compile.ExclusionGroupNames(pr.setup, pr.plans, pr.model)
	out := CloseResults{FormatVersion: FormatVersion, ExclusionGroupNames: names, EntityNotValued: req.EntityNotValued}
	causes := map[string]map[string]compile.CloseInput{}
	for _, in := range req.CloseInputs {
		if causes[in.Basis] == nil {
			causes[in.Basis] = map[string]compile.CloseInput{}
		}
		causes[in.Basis][in.Diagnostic] = in.Input
		out.addMissingInput(in.Basis, in.Input)
	}
	for _, p := range pr.plans {
		reader := closeGroupReader{rep: rep, base: p.Regime + "/vm20.", causes: causes[p.Regime]}
		groups := reader.result("groups")
		if groups == nil {
			continue
		}
		for _, group := range slices.Sorted(maps.Keys(groups.Units)) {
			reader.group = group
			row := reader.vm20Group()
			row.Basis, row.Group = p.Regime, group
			out.VM20Groups = append(out.VM20Groups, row)
			out.addMissingInput(p.Regime, row.NPRReason)
		}
	}
	if len(out.VM20Groups)+len(out.ExclusionGroupNames)+len(out.EntityNotValued)+len(out.MissingInputs) == 0 {
		return nil
	}
	raw, err := yamlMarshal(out)
	if err != nil {
		return err
	}
	// An IFRS 17 close's results carry its basis's notice, as its other
	// outputs do (P1). Other bases' files are as before.
	var head strings.Builder
	for _, p := range pr.plans {
		if p.Regime != reporting.IFRS17Regime {
			continue
		}
		for _, note := range planNotices([]*plan.Plan{p}) {
			head.WriteString("# " + note + "\n")
		}
	}
	raw = append([]byte(head.String()), raw...)
	return yamlx.WriteFileAtomic(filepath.Join(dir, CloseResultsFile), raw, 0o644)
}

func (out *CloseResults) addMissingInput(basis string, input compile.CloseInput) {
	item := CloseMissingInput{Basis: basis, CloseInput: input}
	if input.Ref != "" && !slices.Contains(out.MissingInputs, item) {
		out.MissingInputs = append(out.MissingInputs, item)
	}
}

type closeGroupReader struct {
	rep    *rungraph.Report
	base   string
	group  string
	causes map[string]compile.CloseInput
}

func (r closeGroupReader) unitID(step string) string {
	return r.base + step + "/unit=" + r.group
}

func (r closeGroupReader) result(step string) *compile.Result {
	out, _ := r.rep.Output(r.base + step)
	res, _ := out.(*compile.Result)
	return res
}

func (r closeGroupReader) test(step string) ExclusionTestResult {
	id := r.unitID(step)
	output, _ := r.rep.Output(id)
	if res, ok := output.(*compile.Result); ok && res.Exclusion != "" {
		return ExclusionTestResult{Outcome: res.Exclusion}
	}
	return ExclusionTestResult{Reason: r.reason(id)}
}

func (r closeGroupReader) reason(id string) compile.CloseInput {
	node, exists := r.rep.Node(id)
	if !exists {
		return compile.CloseInput{}
	}
	out, _ := r.rep.Output(id)
	res, ok := out.(*compile.Result)
	if ok && res.NotComputed != "" {
		if res.CloseInput.Reason != "" {
			return res.CloseInput
		}
		// The test and reserve compositions carry the NPR node's original
		// diagnostic if that input failed after compilation.
		if npr := r.result("npr/unit=" + r.group); npr != nil && npr.NotComputed == res.NotComputed && npr.CloseInput.Reason != "" {
			return npr.CloseInput
		}
		why := strings.TrimPrefix(res.NotComputed, "not computed: ")
		if cause := r.causes[why]; cause.Reason != "" {
			return cause
		}
		for _, dep := range r.rep.Dependencies(id) {
			x, _ := r.rep.Output(dep)
			gate, ok := x.(rungraph.Gate)
			if !ok || gate.Undecided == nil {
				continue
			}
			for _, test := range r.rep.Dependencies(dep) {
				if cause := r.reason(test); cause.Ref != "" {
					return cause
				}
			}
			return compile.CloseInput{Reason: compile.ReserveNotRun}
		}
		return compile.CloseInput{Reason: compile.ReserveNotCalculated}
	}
	if node.State == rungraph.Failed || node.State == rungraph.Skipped {
		return compile.CloseInput{Reason: compile.ReserveNotCalculated}
	}
	return compile.CloseInput{}
}

func (r closeGroupReader) reserveReason(step string, test ExclusionTestResult) compile.CloseInput {
	if n, ok := r.rep.Node(r.unitID(step)); ok && n.State == rungraph.NotNeeded {
		if test.Outcome == compile.ExclusionCertified {
			return compile.CloseInput{Reason: compile.ReserveCertified}
		}
		return compile.CloseInput{Reason: compile.ReservePassed}
	}
	return r.reason(r.unitID(step))
}

func (r closeGroupReader) vm20Group() VM20GroupResult {
	row := VM20GroupResult{
		StochasticTest: r.test("set_ok"), DeterministicTest: r.test("det_ok"),
		GrossStochasticTest: r.test("set_ok_gross"),
	}
	npr := r.result("npr/unit=" + r.group)
	if total, byCategory, ok := compile.VM20NetNPR(npr, r.result("categories")); ok {
		row.NetNPR, row.NetNPRByCategory = &total, byCategory
	} else {
		row.NPRReason = r.reason(r.unitID("npr"))
	}
	row.DeterministicReason = r.reserveReason("dr_max", row.DeterministicTest)
	row.StochasticReason = r.reserveReason("sr_max", row.StochasticTest)
	minimum := r.result("minimum")
	if minimum == nil || !slices.ContainsFunc(minimum.Scalars, func(s runner.Scalar) bool { return s.Owner == r.group }) {
		row.MinimumReason = r.reason(r.base + "minimum")
		if row.MinimumReason.Reason == "" {
			row.MinimumReason.Reason = compile.ReserveNotCalculated
		}
		for _, why := range []compile.CloseInput{row.NPRReason, row.DeterministicReason, row.StochasticReason} {
			if why.Reason != "" && why.Reason != compile.ReservePassed && why.Reason != compile.ReserveCertified {
				row.MinimumReason = why
				break
			}
		}
	}
	return row
}
