package gui

// The limited death benefit on the product page (SPEC_L3): the
// limited_death_benefit block (SPEC_L2, assumptions/limiteddeathbenefit.go),
// a switch of its own under Product features, drawn per varies-by rule by
// web/limiteddb.js (the schedule by policy month on the range editor, the
// face the share applies to, accidental deaths); and the share of deaths
// that are accidental (accidental_death_share), in the Mortality block,
// shown and required only while some rule pays accidental deaths the full
// face. The block's read-back (describeLimitedDeathBenefit) reads each
// rule through the loader (assumptions.ReadLimitedDeathBenefit).

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
)

// limitedKey and accidentalKey are the two keys.
const (
	limitedKey    = "limited_death_benefit"
	accidentalKey = "accidental_death_share"
)

// limitedDescription is the chunk's line.
const limitedDescription = "What the policy pays on death while the benefit is limited. In each month it pays the greater, or the lesser, " +
	"of the premiums paid to date times the multiple, and the face times the share of face. After the last row it pays the full face."

// limitedChunk is Product features' Limited death benefit, under its
// switch.
func limitedChunk() layoutItem {
	return pageSwitch(limitedKey, field(limitedKey).readBack())
}

// accidentalShown: some rule of the limited death benefit pays accidental
// deaths the full face.
func accidentalShown() *shownWhen {
	return &shownWhen{Key: limitedKey, Inner: "accidental_deaths", Value: "full_face"}
}

// accidentalItem is the accidental share in the Mortality block: shown,
// and required, only while accidentalShown holds.
func accidentalItem() layoutItem {
	return blankStart(accidentalKey).when(accidentalShown()).
		help("Share of deaths in a month that are accidental, by attained age. Read only while a limited death benefit pays accidental deaths the full face.")
}

// ruleSets reports whether a varies-by value (the page's rule list, or a
// plain value) has a rule whose value sets inner to want.
func ruleSets(v any, inner, want string) bool {
	var vals []any
	if rules, ok := v.([]any); ok {
		for _, r := range rules {
			if m, ok := r.(map[string]any); ok {
				if _, isRule := m["when"]; isRule {
					vals = append(vals, m["value"])
					continue
				}
			}
			vals = append(vals, r)
		}
	} else {
		vals = []any{v}
	}
	for _, x := range vals {
		if m, ok := x.(map[string]any); ok && fmt.Sprint(m[inner]) == want {
			return true
		}
	}
	return false
}

// emitLimitedDeathBenefit writes a limited_death_benefit value: none, or
// {face, accidental_deaths, periods}, each key only when given, each
// period {to_month, face_share, premiums_multiple, pays} with to_month
// left out on an open last period, premiums_multiple at 0 and pays at
// greater left out (the loader's defaults), as SPEC_L2 writes them.
func emitLimitedDeathBenefit(v any) (string, error) {
	if s, ok := v.(string); ok {
		if strings.TrimSpace(s) == "none" {
			return "none", nil
		}
		return "", fmt.Errorf("limited death benefit %q: give the periods, or none for no limit", s)
	}
	m, ok := v.(map[string]any)
	if !ok {
		return "", errors.New("expected none or the periods")
	}
	for k := range m {
		switch k {
		case "face", "accidental_deaths", "periods":
		default:
			return "", fmt.Errorf("%s is not a key of the limited death benefit", k)
		}
	}
	var fields []string
	for _, k := range []string{"face", "accidental_deaths"} {
		if s, _ := m[k].(string); strings.TrimSpace(s) != "" {
			fields = append(fields, k+": "+yamlString(s))
		}
	}
	ps, _ := m["periods"].([]any)
	parts := make([]string, len(ps))
	for i, p := range ps {
		pm, ok := p.(map[string]any)
		if !ok {
			return "", fmt.Errorf("periods[%d]: expected to_month, face_share, premiums_multiple and pays", i)
		}
		f := &flowMap{m: pm}
		for k := range pm {
			if !strings.Contains(" to_month face_share premiums_multiple pays ", " "+k+" ") {
				return "", fmt.Errorf("periods[%d]: %s is not a key of a period", i, k)
			}
		}
		f.number("to_month", false)
		f.number("face_share", false)
		if f.has("premiums_multiple") {
			if x, err := num(pm["premiums_multiple"]); err != nil || x != 0 {
				f.number("premiums_multiple", false)
			}
		}
		if s, _ := pm["pays"].(string); s != "" && s != "greater" {
			f.add("pays", yamlString(s))
		}
		if f.err != nil {
			return "", fmt.Errorf("periods[%d].%w", i, f.err)
		}
		parts[i] = f.String()
	}
	fields = append(fields, "periods: ["+strings.Join(parts, ", ")+"]")
	return "{" + strings.Join(fields, ", ") + "}", nil
}

// emitAgeBands writes attained age bands, [{to_age: 64, share: 0.1},
// {share: 0.04}]: to_age left out on the open last band.
func emitAgeBands(v any) (string, error) {
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return "", errors.New("give the share by attained age band")
	}
	parts := make([]string, len(list))
	for i, b := range list {
		bm, ok := b.(map[string]any)
		if !ok {
			return "", fmt.Errorf("band %d: expected to_age and share", i+1)
		}
		f := &flowMap{m: bm}
		f.number("to_age", false)
		f.number("share", true)
		if f.err != nil {
			return "", fmt.Errorf("band %d: %w", i+1, f.err)
		}
		parts[i] = f.String()
	}
	return "[" + strings.Join(parts, ", ") + "]", nil
}

// limitedNoneWords is no limit: the full face from issue.
const limitedNoneWords = "A death pays the full face from issue."

// describeLimitedDeathBenefit puts a limited_death_benefit value (the
// page's rule list) in words, rule by rule, each read through the loader.
func describeLimitedDeathBenefit(f assumptionField, _ string, value any, key string) described {
	return describeRules(f, value, key, limitedNoneWords, func(raw []byte) (string, error) {
		l, err := assumptions.ReadLimitedDeathBenefit(raw)
		if err != nil {
			return "", err
		}
		return limitedWords(l), nil
	})
}

// limitedWords is a limited death benefit in words: "In policy months 1
// to 6 a death pays the lesser of 1.1 times the premiums paid and the
// current face; in months 7 to 12 the greater of 35% of the current face
// and the premiums paid. From month 25, the full face. Accidental deaths
// are paid the full face while the benefit is limited."
func limitedWords(l *assumptions.LimitedDeathBenefit) string {
	if l == nil {
		return limitedNoneWords
	}
	face := "the face"
	if l.InitialFace {
		face = "the face at issue"
	}
	var periods []string
	from := 1
	for i, p := range l.Periods {
		months := "from month " + strconv.Itoa(from) + " on"
		switch {
		case p.ToMonth == from:
			months = "in month " + strconv.Itoa(from)
		case p.ToMonth > 0:
			months = "in months " + strconv.Itoa(from) + " to " + strconv.Itoa(p.ToMonth)
		}
		if i == 0 {
			months = "In policy " + strings.TrimPrefix(months, "in ")
			if p.ToMonth == 0 {
				months = "From issue"
			}
		}
		share := shareWord(p.FaceShare) + " of " + face
		prem := "the premiums paid"
		if p.PremiumsMultiple != 1 {
			prem = timesWord(p.PremiumsMultiple) + " times the premiums paid"
		}
		var pays string
		switch {
		case p.PremiumsMultiple == 0:
			pays = share
		case p.Lesser:
			pays = "the lesser of " + prem + " and " + share
		default:
			pays = "the greater of " + prem + " and " + share
		}
		if i == 0 {
			periods = append(periods, months+" a death pays "+pays)
		} else {
			periods = append(periods, months+", "+pays)
		}
		from = p.ToMonth + 1
	}
	out := strings.Join(periods, "; ") + "."
	if end := l.End(); end > 0 {
		out += " From month " + strconv.Itoa(end+1) + ", the full face."
	}
	if l.AccidentalFullFace {
		out += " Accidental deaths are paid the full face while the benefit is limited."
	}
	return out
}
