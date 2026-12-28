package compile

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ExclusionOutcome identifies the result of a VM-20 exclusion test.
type ExclusionOutcome string

const (
	ExclusionPassed            ExclusionOutcome = "passed"
	ExclusionFailed            ExclusionOutcome = "failed"
	ExclusionCertified         ExclusionOutcome = "certified"
	ExclusionNotRun            ExclusionOutcome = "not_run"
	ExclusionTerm              ExclusionOutcome = "not_available_term"
	ExclusionMaterialGuarantee ExclusionOutcome = "failed_material_guarantee"
)

func (o ExclusionOutcome) Words() string {
	switch o {
	case ExclusionPassed:
		return "Passed"
	case ExclusionFailed, ExclusionMaterialGuarantee:
		return "Failed"
	case ExclusionCertified:
		return "Certified"
	case ExclusionNotRun:
		return "Not run"
	case ExclusionTerm:
		return "Not available for term"
	}
	return ""
}

func exclusionOutcome(pass bool) ExclusionOutcome {
	if pass {
		return ExclusionPassed
	}
	return ExclusionFailed
}

// ReserveReason identifies why a close did not calculate a reserve.
type ReserveReason string

const (
	ReserveNoScenarioFile ReserveReason = "no_scenario_file"
	ReserveNoMoodysSeries ReserveReason = "no_moodys_series"
	ReservePassed         ReserveReason = "passed"
	ReserveCertified      ReserveReason = "certified"
	ReserveNotRun         ReserveReason = "not_run"
	ReserveNotCalculated  ReserveReason = "not_calculated"
)

func (r ReserveReason) Words() string {
	switch r {
	case ReserveNoScenarioFile:
		return "No scenario file"
	case ReserveNoMoodysSeries:
		return "No Moody's series"
	case ReservePassed:
		return "Passed the test"
	case ReserveCertified:
		return "Certified"
	case ReserveNotRun:
		return "Test not run"
	case ReserveNotCalculated:
		return "Not calculated"
	}
	return ""
}

// CloseInput tells readers which input prevented a calculation. Ref is the
// scenario set's name or the reserve interest rate field ("series" or "seed").
type CloseInput struct {
	Reason ReserveReason `yaml:"reason" json:"reason"`
	Ref    string        `yaml:"ref,omitempty" json:"ref,omitempty"`
}

// CloseInputSource links a typed reason to the compiler diagnostic carried
// by the result nodes. The diagnostic's unchanged text remains in the log.
type CloseInputSource struct {
	Basis, Diagnostic string
	Input             CloseInput
}

func (c *compiler) noteCloseInput(fs *fstep, why string, input CloseInput) {
	if input.Reason != "" && !c.built {
		source := CloseInputSource{Basis: fs.b.name, Diagnostic: why, Input: input}
		if !slices.Contains(c.req.CloseInputs, source) {
			c.req.CloseInputs = append(c.req.CloseInputs, source)
		}
	}
}

func (c *compiler) nprCloseInput(fs *fstep) CloseInput {
	rates := c.setup.USStat.Chapters[fs.scope.chapter].NPRRates
	if rates == nil {
		return CloseInput{Reason: ReserveNoMoodysSeries, Ref: "series"}
	}
	if rates.SeedYear == 0 {
		return CloseInput{Reason: ReserveNoMoodysSeries, Ref: "seed"}
	}
	return CloseInput{}
}

// EntityNotValued is a close's count and sentence for one basis, entity
// and reason. Text uses that entity's count and issue dates.
type EntityNotValued struct {
	Basis  string `yaml:"basis" json:"basis"`
	Entity string `yaml:"entity" json:"entity"`
	Reason string `yaml:"reason" json:"reason"`
	Count  int    `yaml:"count" json:"count" blank:"0" blankclass:"feature"`
	Text   string `yaml:"text" json:"text"`
}

type entityLeftOutKey struct{ basis, entity, product, reason string }

func (c *compiler) addEntityLeftOut(basis, entity, product, reason string, issued time.Time) {
	key := entityLeftOutKey{basis, entity, product, reason}
	if c.entityLeftOut == nil {
		c.entityLeftOut = map[entityLeftOutKey]*gap{}
	}
	g := c.entityLeftOut[key]
	if g == nil {
		g = &gap{}
		c.entityLeftOut[key] = g
	}
	g.add(issued)
}

func (c *compiler) entityNotValued() []EntityNotValued {
	var out []EntityNotValued
	at := map[[3]string]int{}
	for _, row := range c.counts.rows {
		for _, nv := range row.NotValued {
			key := [3]string{row.Basis, row.Entity, nv.Reason}
			i, ok := at[key]
			if !ok {
				i = len(out)
				at[key] = i
				out = append(out, EntityNotValued{Basis: row.Basis, Entity: row.Entity, Reason: nv.Reason})
			}
			out[i].Count += nv.Count
		}
	}
	for i := range out {
		row := &out[i]
		subject, verb := "records are", "were"
		if row.Count == 1 {
			subject, verb = "record is", "was"
		}
		// In-force rejection reasons already have a plural subject.
		if reason, ok := strings.CutPrefix(row.Reason, "the in-force reader rejects them"); ok {
			noun := "records"
			if row.Count == 1 {
				noun = "record"
			}
			row.Text = fmt.Sprintf("%d %s %s rejected by the in-force reader%s.", row.Count, noun, verb, reason)
		} else {
			row.Text = fmt.Sprintf("%d %s not valued: %s.", row.Count, subject, row.Reason)
		}
	}
	for key, g := range c.entityLeftOut {
		i, ok := at[[3]string{key.basis, key.entity, key.reason}]
		if ok && g.n == out[i].Count {
			out[i].Text = refusedText(key.product, key.reason, *g)
		}
	}
	return out
}

// VM20NetNPR totals policy minimum NPRs for a group, with the per-policy
// rounding of the existing reserves CSV. The same rounded entries produce
// the group total in policy order and its reserving-category totals.
func VM20NetNPR(npr, categories *Result) (float64, map[string]float64, bool) {
	if npr == nil || categories == nil || npr.NotComputed != "" || categories.NotComputed != "" || len(npr.Records) == 0 {
		return 0, nil, false
	}
	records := slices.Clone(npr.Records)
	slices.SortStableFunc(records, func(a, b RecordValue) int {
		if d := strings.Compare(a.Line, b.Line); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
	lineCat := lineCategories(categories)
	byCategory := map[string]float64{}
	var total float64
	for _, r := range records {
		// A record in this group's NPR is valued on its line's category.
		v, _ := yamlx.ParseFinite(vm20CSVText(r.Value)) // a projected finite amount
		total += v
		byCategory[lineCat[r.Line]] += v
	}
	return total, byCategory, true
}
