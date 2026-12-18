package compile

// IFRS 17's risk adjustment (IF2c): the stresses' losses of a group and
// their combination, by a correlation matrix the user gives or, blank, by
// the largest of each pair and the sum (D17). Paragraph numbers are IFRS
// 17's.

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// IFRS17RAStresses are the risk adjustment's stresses (the plan's declared
// stresses of these names), in the order the combination reads them.
var IFRS17RAStresses = []string{"mortality_up", "longevity", "lapse_up", "lapse_down", "expense_up"}

// ifrs17StressWords are the stresses in plain words, for the close's lines.
var ifrs17StressWords = map[string]string{
	"mortality_up": "mortality increase", "longevity": "longevity", "lapse_up": "lapse increase",
	"lapse_down": "lapse decrease", "expense_up": "expense increase",
}

// IFRS17StressWords is a stress's name in plain words ("" for none of the
// risk adjustment's).
func IFRS17StressWords(stress string) string { return ifrs17StressWords[stress] }

// ReadRACorrelation reads a risk adjustment correlation matrix
// (readLabeledMatrix, the correlation compose's reader): a CSV whose
// header row names the five stresses (IFRS17RAStresses, in any order)
// after an empty or label cell, and each further row a stress's name and
// its correlations. The matrix comes back in IFRS17RAStresses' order. A
// stress missing or named twice, an entry that is not a number, outside
// −1 to 1, a diagonal entry that is not 1, or two entries that are not
// equal across the diagonal is an error naming the cell. notPSD reports a
// matrix that is not positive semi-definite (it is used as given): the
// scenario generators' Cholesky factor of the matrix moved toward the
// identity by 1e-9 does not exist.
func ReadRACorrelation(path string) (mx [][]float64, notPSD bool, err error) {
	m, err := readLabeledMatrix(path)
	if err != nil {
		return nil, false, err
	}
	n := len(IFRS17RAStresses)
	if len(m.Cols) != n {
		return nil, false, fmt.Errorf("the header names %d stresses: it names the five stresses (%s) after a label cell", len(m.Cols), strings.Join(IFRS17RAStresses, ", "))
	}
	if len(m.Vals) != n {
		return nil, false, fmt.Errorf("%d rows of numbers: the matrix has a row for each of the five stresses (%s)", len(m.Vals), strings.Join(IFRS17RAStresses, ", "))
	}
	index := func(name, where string, seen []bool) (int, error) {
		i := slices.Index(IFRS17RAStresses, name)
		if i < 0 {
			return 0, fmt.Errorf("%s %q is not one of the stresses %s", where, name, strings.Join(IFRS17RAStresses, ", "))
		}
		if seen[i] {
			return 0, fmt.Errorf("%s %q is named twice", where, name)
		}
		seen[i] = true
		return i, nil
	}
	cols := make([]int, n)
	seenCol := make([]bool, n)
	for j, name := range m.Cols {
		if cols[j], err = index(name, fmt.Sprintf("column %d", j+2), seenCol); err != nil {
			return nil, false, err
		}
	}
	mx = make([][]float64, n)
	for i := range mx {
		mx[i] = make([]float64, n)
	}
	seenRow := make([]bool, n)
	for r, vals := range m.Vals {
		i, err := index(m.Rows[r], fmt.Sprintf("row %d", r+2), seenRow)
		if err != nil {
			return nil, false, err
		}
		if len(vals) != n {
			return nil, false, fmt.Errorf("row %s has %d numbers, for the header's %d stresses", m.Rows[r], len(vals), n)
		}
		for j, x := range vals {
			if x < -1 || x > 1 {
				return nil, false, fmt.Errorf("row %s, column %s: %v is outside -1 to 1", m.Rows[r], IFRS17RAStresses[cols[j]], x)
			}
			mx[i][cols[j]] = x
		}
	}
	for i := range n {
		if mx[i][i] != 1 {
			return nil, false, fmt.Errorf("row %s, column %s: %v on the diagonal, which is 1", IFRS17RAStresses[i], IFRS17RAStresses[i], mx[i][i])
		}
		for j := i + 1; j < n; j++ {
			if mx[i][j] != mx[j][i] {
				return nil, false, fmt.Errorf("row %s, column %s: %v, but row %s, column %s is %v: the matrix is symmetric", IFRS17RAStresses[i], IFRS17RAStresses[j], mx[i][j], IFRS17RAStresses[j], IFRS17RAStresses[i], mx[j][i])
			}
		}
	}
	// Moved toward the identity, a semi-definite matrix is definite and
	// one with a negative eigenvalue (below rounding) is not.
	const eps = 1e-9
	moved := make([][]float64, n)
	for i := range moved {
		moved[i] = make([]float64, n)
		for j := range moved[i] {
			moved[i][j] = mx[i][j] / (1 + eps)
		}
		moved[i][i] = 1
	}
	_, err = generate.Cholesky(moved, "")
	return mx, err != nil, nil
}

// CombineRALosses is a group's combined loss from its stresses' losses (in
// IFRS17RAStresses' order): with a matrix, sqrt(lᵀ C l) (the correlation
// compose's aggregate; a matrix not positive semi-definite that gives a
// negative sum under the root gives 0, negative says so); blank (D17), the
// larger of the two lapse losses, plus the larger of the mortality and
// longevity losses, plus the expense loss.
func CombineRALosses(losses []float64, mx [][]float64) (combined float64, negative bool, err error) {
	if len(losses) != len(IFRS17RAStresses) {
		return 0, false, fmt.Errorf("the risk adjustment combines %d losses, not %d", len(IFRS17RAStresses), len(losses))
	}
	if mx == nil {
		return math.Max(losses[2], losses[3]) + math.Max(losses[0], losses[1]) + losses[4], false, nil
	}
	in := make([]runner.Scalar, len(losses))
	for i, l := range losses {
		in[i] = runner.Scalar{Name: "loss_" + IFRS17RAStresses[i], Value: l}
	}
	v, err := runner.Compose("correlation", runner.ComposeArgs{Name: "combined", Correlation: mx}, in)
	if err != nil && strings.Contains(err.Error(), "under the root") {
		return 0, true, nil
	}
	return v.Value, false, err
}

// IFRS17NotPSDText is the close's line for an entity's matrix that is not
// positive semi-definite (said once).
func IFRS17NotPSDText(entity string) string {
	return fmt.Sprintf("%s: the risk adjustment correlation matrix is not positive semi-definite; it is used as given.", entity)
}

// IFRS17NoShockText is the close's line for a stress with no shock for an
// entity (said once per stress).
func IFRS17NoShockText(entity, stress string) string {
	return fmt.Sprintf("%s: no %s shock is given, so the %s stress is not run and adds nothing to the risk adjustment.", entity, ifrs17StressWords[stress], ifrs17StressWords[stress])
}
