package gui

// The read-backs of an asset class's Holdings, Current balances and
// Classification pages (AC2b), beside the liability ones (describe.go):
// the words are made here from the class's holdings file as read
// (classSummary), so they say what the engine loads, and the page draws
// them as they are. Holdings: the records, the file and the as-of date,
// how many columns feed input pages and how many are not used. Current
// balances: the records and each balance's total, then how the market
// value is used. Classification: the records by rating and the shares by
// sector (and by property type or collateral where the file reads them).

import (
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
)

// wordPart is a run of a read-back's words, bold or not.
type wordPart struct {
	Text string `json:"text"`
	Bold bool   `json:"bold,omitempty"`
}

// classWords are a class's three read-backs.
type classWords struct {
	Holdings       []wordPart `json:"holdings"`
	Balances       []wordPart `json:"balances"`
	Classification []wordPart `json:"classification"`
}

// classNoun is what a class type's records are called: loan, bond,
// tranche or holding (one, many).
func classNoun(typ string) (string, string) {
	switch typ {
	case assets.ClassCML:
		return "loan", "loans"
	case assets.ClassBonds, assets.ClassScheduleBA:
		return "bond", "bonds"
	case assets.ClassCMBS, assets.ClassCLO, assets.ClassABS, assets.ClassStructured:
		return "tranche", "tranches"
	}
	return "holding", "holdings"
}

// countWord is a count in words up to ten, else in figures.
func countWord(n int) string {
	if n >= 0 && n <= 10 {
		return []string{"no", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"}[n]
	}
	return fmt.Sprintf("%d", n)
}

// thousands is n with commas: 1,836.
func thousands(n int64) string {
	s := fmt.Sprintf("%d", n)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// moneyWords is an amount as the read-backs write it: in millions from a
// million ($1,836.4m, $2.1m), else whole ($480,000).
func moneyWords(x float64) string {
	a := math.Abs(x)
	short := func(d float64, unit string) string {
		v := math.Round(x/d*10) / 10
		whole := int64(v)
		return fmt.Sprintf("$%s.%d%s", thousands(whole), int64(math.Abs(math.Round((v-float64(whole))*10))), unit)
	}
	if a >= 1e6 {
		return short(1e6, "m")
	}
	return "$" + thousands(int64(math.Round(x)))
}

// classFeeds counts the holdings fields read from a column whose home is
// another section of the class's page (assetHomes): the Holdings page's
// "Columns used by input pages".
func classFeeds(s *classSummary) int {
	n := 0
	for _, h := range assetHomes {
		if !h.holdingsField(s.Type) || !h.homeFor(s.Type) || h.Section == asecHoldings {
			continue
		}
		if mp := s.Mapped[h.Key]; mp != nil && len(mp.Columns) > 0 {
			n++
		}
	}
	return n
}

// classWordsOf are a class's read-backs, from its summary.
func classWordsOf(s *classSummary) classWords {
	one, many := classNoun(s.Type)
	records := func() string {
		if s.Records == 1 {
			return "1 " + one
		}
		return thousands(int64(s.Records)) + " " + many
	}
	if !s.Exists {
		none := []wordPart{{Text: "No holdings file yet."}}
		return classWords{Holdings: none, Balances: none, Classification: none}
	}
	var w classWords
	// Holdings.
	asOf := ""
	if s.AsOf != "" {
		asOf = " as of " + s.AsOf
	}
	feeds := upperFirst(countWord(s.Feeds)) + map[bool]string{true: " column feeds", false: " columns feed"}[s.Feeds == 1] + " input pages"
	unused := "every column is read"
	if n := len(s.Unused); n > 0 {
		unused = countWord(n) + map[bool]string{true: " is", false: " are"}[n == 1] + " not used"
	}
	w.Holdings = []wordPart{{Text: records(), Bold: true}, {Text: " from " + filepath.Base(s.Inforce) + asOf + ". " + feeds + "; " + unused + makeWholeNote(s) + "." + flowsWords(s)}}
	// Current balances.
	parWord := map[string]string{assets.ClassCML: "outstanding", assets.ClassCMBS: "current face", assets.ClassCLO: "current face", assets.ClassABS: "current face", assets.ClassStructured: "current face"}[s.Type]
	if parWord == "" {
		parWord = "par"
	}
	var parts []wordPart
	var items [][2]string
	for _, k := range []struct{ key, words string }{{"par", parWord}, {"book_value", "book value"}, {"market_value", "market value"}, {"accrued_interest", "accrued interest"}} {
		if v, ok := s.Totals[k.key]; ok {
			items = append(items, [2]string{moneyWords(v), k.words})
		}
	}
	parts = append(parts, wordPart{Text: records(), Bold: true})
	if len(items) == 0 {
		parts = append(parts, wordPart{Text: ": no balance is read from the file."})
	} else {
		parts = append(parts, wordPart{Text: ": "})
		for i, it := range items {
			sep := ""
			switch {
			case i == 0:
			case i == len(items)-1:
				sep = " and "
			default:
				sep = ", "
			}
			parts = append(parts, wordPart{Text: sep}, wordPart{Text: it[0], Bold: true}, wordPart{Text: " " + it[1]})
		}
		parts = append(parts, wordPart{Text: "."})
	}
	flows := "projected flows"
	if s.Type == assets.ClassExternal {
		flows = "cash flows"
	}
	parts = append(parts, wordPart{Text: fmt.Sprintf(" Each %s's market spread is solved so its %s price to its market value.", one, flows)})
	w.Balances = parts
	// Classification.
	var groups []string
	if c, ok := s.counts["rating"]; ok {
		order := []string{}
		if s.Scale != nil {
			order = s.Scale.Ratings
		}
		var bits []string
		seen := map[string]bool{}
		for _, r := range order {
			for v, n := range c {
				if strings.EqualFold(strings.TrimSpace(v), r) && n > 0 {
					bits = append(bits, fmt.Sprintf("%s %s", thousands(int64(n)), r))
					seen[v] = true
				}
			}
		}
		var rest []string
		blank := 0
		for v, n := range c {
			if seen[v] {
				continue
			}
			if strings.TrimSpace(v) == "" {
				blank += n
				continue
			}
			rest = append(rest, v)
		}
		sort.Strings(rest)
		for _, v := range rest {
			bits = append(bits, fmt.Sprintf("%s %s", thousands(int64(c[v])), v))
		}
		if blank > 0 {
			bits = append(bits, thousands(int64(blank))+" not rated")
		}
		if len(bits) > 0 {
			groups = append(groups, strings.Join(bits, ", "))
		}
	}
	for _, key := range []string{"asset_class", "property_type", "collateral"} {
		c, ok := s.counts[key]
		if !ok {
			continue
		}
		total := 0
		type share struct {
			v string
			n int
		}
		var sh []share
		for v, n := range c {
			total += n
			if strings.TrimSpace(v) == "" {
				v = "blank"
			}
			if i := slices.IndexFunc(sh, func(x share) bool { return x.v == v }); i >= 0 {
				sh[i].n += n
			} else {
				sh = append(sh, share{v, n})
			}
		}
		if total == 0 {
			continue
		}
		sort.Slice(sh, func(i, j int) bool { return sh[i].n > sh[j].n || sh[i].n == sh[j].n && sh[i].v < sh[j].v })
		var bits []string
		for _, x := range sh {
			bits = append(bits, fmt.Sprintf("%s %d%%", strings.ReplaceAll(x.v, "_", " "), int(math.Round(100*float64(x.n)/float64(total)))))
		}
		groups = append(groups, strings.Join(bits, ", "))
	}
	if len(groups) == 0 {
		w.Classification = []wordPart{{Text: "No rating or sector is read from the file."}}
	} else {
		w.Classification = []wordPart{{Text: strings.Join(groups, "; ") + "."}}
	}
	return w
}

// flowsWords is an external class's cash flow files in a sentence for the
// Holdings read-back: the scenarios the files hold paths for and the
// holdings with one set only ("" for another class type, or no file read).
func flowsWords(s *classSummary) string {
	if s.Type != assets.ClassExternal || s.flows.Holdings == 0 {
		return ""
	}
	if s.flows.Scenarios == 0 {
		return " The cash flow files give one set of flows for each holding, used in every scenario."
	}
	one := "no holding has one set only"
	switch n := s.flows.OneSet; n {
	case 0:
	case 1:
		one = "1 holding has one set only"
	default:
		one = fmt.Sprintf("%d holdings have one set only", n)
	}
	return fmt.Sprintf(" The cash flow files hold %d %s; %s.", s.flows.Scenarios, map[bool]string{true: "scenario", false: "scenarios"}[s.flows.Scenarios == 1], one)
}
