package compile

import (
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
)

// ifrs17PartWords are the IFRS 17 steps' parts in plain words: the
// fulfillment cash flows' components and coverage unit bands
// (ifrs17_fcf), the risk adjustment's pieces (ifrs17_ra) and the CSM
// step's balances and items (ifrs17_csm). TestIFRS17PartWords holds
// every part to a row.
var ifrs17PartWords = map[string]string{
	IFRS17Premiums:            "premiums",
	IFRS17Claims:              "claims",
	IFRS17InvestmentComponent: "investment components",
	IFRS17Expenses:            "expenses",
	IFRS17Acquisition:         "insurance acquisition cash flows",
	IFRS17NotAttributable:     "cash flows not attributable to the contracts",
	IFRS17Loans:               "policy loans",
	IFRS17Outflows:            "outflows",
	IFRS17FCFPV:               "present value of the cash flows",
	IFRS17CoverageUnitsFuture: "future coverage units",
	"cu_band_1":               "future coverage units within 1 year",
	"cu_band_2":               "future coverage units 1 to 2 years ahead",
	"cu_band_3":               "future coverage units 2 to 3 years ahead",
	"cu_band_4":               "future coverage units 3 to 4 years ahead",
	"cu_band_5":               "future coverage units 4 to 5 years ahead",
	"cu_band_6":               "future coverage units 5 to 10 years ahead",
	"cu_band_7":               "future coverage units over 10 years ahead",
	IFRS17RACombined:          "combined stress losses",
	IFRS17RASupplied:          "supplied risk adjustment",
	IFRS17RASuppliedOutflows:  "outflows of the supplied risk adjustment",
	IFRS17CSMPart:             "CSM",
	IFRS17LossComponent:       "loss component",
	IFRS17CSMNew:              "contracts initially recognized",
	IFRS17CSMAccretion:        "accretion of interest",
	IFRS17CSMModelSetup:       "change in methodology",
	IFRS17CSMExperience:       "experience",
	IFRS17CSMNonEconomic:      "change in non-financial assumptions",
	IFRS17CSMPremiumExp:       "premium experience",
	IFRS17CSMInvCompExp:       "investment component experience",
	IFRS17CSMLCReversal:       "reversal of the loss component",
	IFRS17CSMLossOnOnerous:    "loss on onerous contracts",
	IFRS17CSMLCAllocation:     "loss component allocated",
	IFRS17CSMRelease:          "CSM released",
	IFRS17CSMLCAllocRA:        "loss component allocated against the risk adjustment",
	IFRS17AcqUnrecovered:      "insurance acquisition cash flows not yet recovered",
	IFRS17AcqRecovery:         "insurance acquisition cash flows recovered",
	IFRS17OCIAccumulated:      "accumulated other comprehensive income",
	IFRS17OutstandingClaims:   "outstanding claims",
	IFRS17LossRecovery:        "loss-recovery component",
}

// IFRS17PartWords is an IFRS 17 step's part in plain words ("" for a name
// that is no part).
func IFRS17PartWords(part string) string {
	if w, ok := ifrs17PartWords[part]; ok {
		return w
	}
	if s, ok := strings.CutPrefix(part, "loss_"); ok {
		if w := IFRS17StressWords(s); w != "" {
			return "loss under the " + w + " stress"
		}
	}
	return ""
}

// IFRS17NoBlock is the block part of the cohorts of an entity's products
// in no block the structure declares (P2): it can never be a block's name
// (a name takes only letters, digits, _ and -), so those cohorts never
// share a cohort or a block total with a block named like their entity.
// The pages read it as "No block".
const IFRS17NoBlock = "(no block)"

// IFRS17Cohort is an IFRS 17 cohort's label read into its place (IP1
// §4.1): block/product/issue year/profitability/entity, the product
// reporting.IFRS17WholeBlock in a block by whole block and the block
// IFRS17NoBlock where the line is in no block. A cohort of reinsurance
// held is held/<treaty>/<issue year>/<entity> (Held, the treaty in Block).
// A label imported with no entity part has one part fewer (Entity "").
type IFRS17Cohort struct {
	Held                                     bool
	Block, Product, IssueYear, Profitability string
	Entity                                   string
}

// NoBlock reports whether the cohort is of products in no block.
func (c IFRS17Cohort) NoBlock() bool { return !c.Held && c.Block == IFRS17NoBlock }

// ParseIFRS17Cohort reads a cohort's label; ok is false for a text that is
// no cohort's label. A cohort of reinsurance held and an issued cohort are
// told apart by the label's shape (heldParts), not by its first part
// alone: a block may be named held.
func ParseIFRS17Cohort(label string) (c IFRS17Cohort, ok bool) {
	return IFRS17Known{}.Parse(label)
}

// IFRS17Known are a model's names that settle whether a four-part label
// starting with held is a cohort of reinsurance held (held/<treaty>/
// <issue year>/<entity>) or an issued cohort of a block named held
// imported with no entity (held/<product>/<issue year>/<profitability>),
// where the shape alone can mislead (a treaty named like a product type,
// an entity like a profitability label): the label is held when its
// second part is a treaty of the model, or, with no treaty known, when
// its fourth is an entity of the model. Readers that know neither read
// the shape (heldParts).
type IFRS17Known struct {
	Treaties, Entities []string
}

// Parse reads a cohort's label as ParseIFRS17Cohort does, settling a
// four-part label starting with held by the names known.
func (k IFRS17Known) Parse(label string) (IFRS17Cohort, bool) {
	parts := strings.Split(label, "/")
	held := heldParts(parts)
	if len(parts) == 4 && parts[0] == IFRS17HeldPrefix {
		switch {
		case len(k.Treaties) > 0:
			held = slices.Contains(k.Treaties, parts[1])
		case len(k.Entities) > 0:
			held = slices.Contains(k.Entities, parts[3])
		}
	}
	return parseIFRS17CohortAs(parts, held)
}

// parseIFRS17CohortAs reads a label's parts as a cohort of reinsurance
// held's (held) or an issued cohort's.
func parseIFRS17CohortAs(parts []string, held bool) (c IFRS17Cohort, ok bool) {
	if held {
		if len(parts) != 3 && len(parts) != 4 || parts[0] != IFRS17HeldPrefix {
			return c, false
		}
		c.Held, c.Block, c.IssueYear = true, parts[1], parts[2]
		if len(parts) == 4 {
			c.Entity = parts[3]
		}
		return c, true
	}
	switch len(parts) {
	case 5:
		c.Entity = parts[4]
		fallthrough
	case 4:
		c.Block, c.Product, c.IssueYear, c.Profitability = parts[0], parts[1], parts[2], parts[3]
		if c.Product == reporting.IFRS17WholeBlock {
			c.Product = ""
		}
		return c, true
	}
	return c, false
}

// heldParts reports whether a label's parts are a cohort of reinsurance
// held's: held/<treaty>/<issue year>[/<entity>], three or four parts. An
// issued cohort has four or five (<block>/<product>/<issue year>/
// <profitability>[/<entity>]), its block possibly named held; four parts
// starting with held are an issued cohort imported with no entity when
// the second is a product type (or the whole block's) and the fourth a
// profitability label, else a cohort of reinsurance held.
func heldParts(parts []string) bool {
	if parts[0] != IFRS17HeldPrefix {
		return false
	}
	switch len(parts) {
	case 3:
		return true
	case 4:
		issued := slices.Contains(IFRS17Profitabilities, parts[3]) && (parts[1] == reporting.IFRS17WholeBlock || projection.ProductLabel(parts[1]) != "")
		return !issued
	}
	return false
}

// ifrs17ProfitabilityWords are the profitability labels (groups.yaml) in
// words.
var ifrs17ProfitabilityWords = map[string]string{
	"onerous":             "Onerous",
	"other":               "Other",
	"no_significant_risk": "No significant possibility of becoming onerous",
}

// IFRS17Profitabilities are the profitability labels groups.yaml gives.
var IFRS17Profitabilities = []string{"onerous", "no_significant_risk", "other"}

// IFRS17ProfitabilityWords is a profitability label in words ("Other").
func IFRS17ProfitabilityWords(p string) string {
	if w, ok := ifrs17ProfitabilityWords[p]; ok {
		return w
	}
	return NameWords(p)
}

// IFRS17ProductWords is a product type in words, by the name its product
// page shows ("Whole life"); "" for the whole block's cohorts.
func IFRS17ProductWords(p string) string {
	if p == "" || p == reporting.IFRS17WholeBlock {
		return ""
	}
	if w := projection.ProductLabel(p); w != "" {
		return w
	}
	return NameWords(p)
}

// IFRS17CohortWords is a cohort's label in words (IP1 §4.8, the Terms):
// "Whole life 2025 · Other", "2025 · Other" in a block by whole block, and
// a cohort of reinsurance held its issue year ("2026"). Its block (or
// treaty) and entity say which block's it is. A text that is no cohort's
// label is returned as it is.
func IFRS17CohortWords(label string) string {
	c, ok := ParseIFRS17Cohort(label)
	if !ok {
		return label
	}
	if c.Held {
		return c.IssueYear
	}
	head := c.IssueYear
	if w := IFRS17ProductWords(c.Product); w != "" {
		head = w + " " + head
	}
	return head + " · " + IFRS17ProfitabilityWords(c.Profitability)
}

// NameWords is a name in words: its underscores spaces, its first letter
// capital ("retained_life" reads "Retained life").
func NameWords(name string) string {
	if name == "" {
		return ""
	}
	name = strings.ReplaceAll(name, "_", " ")
	return strings.ToUpper(name[:1]) + name[1:]
}

// GroupLabelWords is an IFRS 17 cohort in words in a message (IP1 §4.8):
// "cohort Whole life 2025 · Other, Retained life" (its label,
// IFRS17CohortWords, then the block, or the entity where the line is in no
// block, "in no block" when an imported label names no entity); in a block
// by whole block "cohort 2025 · Other, Retained life";
// a cohort of reinsurance held "cohort of reinsurance held under Coins term
// 50, 2026, Ifrs co". Any other basis's unit, whose label is no cohort's,
// reads as a group with its parts as a list ("group a, b").
func GroupLabelWords(label string) string {
	c, ok := ParseIFRS17Cohort(label)
	if !ok {
		return "group " + strings.ReplaceAll(label, "/", ", ")
	}
	if c.Held {
		out := "cohort of reinsurance held under " + NameWords(c.Block) + ", " + c.IssueYear
		if c.Entity != "" {
			out += ", " + NameWords(c.Entity)
		}
		return out
	}
	if c.NoBlock() {
		if c.Entity == "" {
			return "cohort " + IFRS17CohortWords(label) + ", in no block"
		}
		return "cohort " + IFRS17CohortWords(label) + ", " + NameWords(c.Entity)
	}
	return "cohort " + IFRS17CohortWords(label) + ", " + NameWords(c.Block)
}
