// Tooling probe: expose the public ETI factors for the sourced Python check.
// No expected values or actuarial oracle arithmetic lives in this probe.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reserves"
)

func main() {
	if len(os.Args) != 2 {
		panic("usage: snfl_probe basis.yaml")
	}
	b, err := reserves.LoadUSSNFL(os.Args[1])
	must(err)
	mp := projection.ModelPoint{ID: "FASSEL", IssueAge: 35, Face: 1000, PolicyCount: 1,
		IssueDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), PremiumMode: projection.Annual,
		PayYears: 20, ModalPremium: 30}
	s := projection.NonforfeitureSchedule{CashValue: make([]float64, 241), WantETI: true}
	must(b.PolicyValues(&mp, &s))
	out := map[int][]float64{}
	for _, year := range []int{5, 10, 15, 18, 19} {
		k := 12 * year
		for y := 1; k+12*y <= s.ETI.End(); y++ {
			out[year] = append(out[year], s.ETI.TermNSP(k, 12*y))
		}
	}
	must(json.NewEncoder(os.Stdout).Encode(out))
}
func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
