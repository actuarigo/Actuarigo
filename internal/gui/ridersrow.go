package gui

// The product page's Riders row (SPEC_V9): the in-force riders and their
// amounts, a list group (listrow.go) read one column per rider (an amount
// or a Y/N flag column each), as code and amount pairs (RDR_CD_1 +
// RDR_AMT_1, …) or, legacy, from one cell (NAME or NAME=amount, separated
// by |). A code maps to a rider the product defines, or is ignored: its
// entry is dropped and the policy kept (V0c's ignore). What a rider's
// amount column holds follows its kind (riderMeaning).

import (
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// ridersGroup is the catalogue's aligned riders and their amounts.
var ridersGroup = &listGroup{
	Names: "riders",
	Values: []listValue{
		{Field: "rider_amounts", Role: "amount", Label: "Amount column", None: "None: no amount"},
	},
	Fields: []string{"riders", "rider_amounts"},
	Label:  "Riders", Item: "rider", Items: "riders", Ignorable: true,
	Words: map[string]string{
		"how":          "Your file holds riders as",
		"columnsLabel": "One column per rider",
		"pairsLabel":   "Code and amount pairs",
		"oneText":      "One cell, codes separated by | (legacy)",
		"which":        "Which rider each code is",
		"meaningLabel": "The amount column is",
		"defineText":   "Define a new rider",
		"offerOne":     "1",
		"summary":      "held",
	},
	takes: func(product string) bool { return projection.ProductTakes(product, "riders") },
	defined: func(b *assumptions.Basis) ([]listItem, bool) {
		if b == nil {
			return nil, false
		}
		out := make([]listItem, len(b.Riders))
		for i, r := range b.Riders {
			out[i] = listItem{Name: r.Name, Kind: string(r.Kind), Meaning: riderMeaning(r),
				SecondLife: r.Kind == assumptions.RiderTerm && r.Life == assumptions.LifeSecondary}
		}
		return out, true
	},
	// held: one column per rider, a cell holds the rider when it is Y or
	// an amount other than 0 (projection's rule: blank, 0 and N do not).
	held: func(cell string) bool {
		names := projection.HeldRiderNames("R", cell, true)
		return len(names) == 1
	},
}

// riderMeaning is what a rider's amount column holds, by its kind: its
// face, the share of the face accelerated, the claim benefit, or nothing
// (a claim cost on the base's premium or face).
func riderMeaning(r *assumptions.Rider) string {
	switch r.Kind {
	case assumptions.RiderAccidentalDeath, assumptions.RiderTerm:
		return "the rider's face"
	case assumptions.RiderAcceleratedCI:
		return "the share of the face accelerated"
	case assumptions.RiderClaimCost:
		switch r.BenefitBasis {
		case assumptions.BenefitFixed:
			return "the claim benefit"
		case assumptions.BenefitFace:
			return "not used (the claim cost is on the base's face)"
		}
		return "not used (the claim cost is on the base premium)"
	}
	return ""
}
