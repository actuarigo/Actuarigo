package compile

// The VM-20 chapter's net premium reserve basis (US4): the chapter ships
// its valuation basis as a template (reserves/<method>.template.yaml, the
// vm20_npr bands of every product it values), and the compile writes it
// into the close's work folder with the valuation's VM-20 net premium
// reserve interest rates (us_stat: <chapter>: npr_rates: the Moody's
// averages series, copied beside it, and the seed) and the shipped 2017 CSO
// (tables.Prescribed). The user types none of the basis. These calculations
// have not been vetted. Do not rely on them for valuation reporting.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/tables"
)

// nprWhy is why fs's chapter's net premium reserve basis cannot be
// written, in labels, "" when it can (nprBasis): no interest rate inputs,
// or a compile outside a close (no work folder).
func (c *compiler) nprWhy(fs *fstep) string {
	rates := c.setup.USStat.Chapters[fs.scope.chapter].NPRRates
	switch {
	case rates == nil:
		return "VM-20's net premium reserve sets its valuation interest rate from the Moody's averages (VM-20 3.C.2): give " + nprBasisWords + ". Not computed."
	case rates.SeedYear == 0:
		return "VM-20's net premium reserve needs the seed year its valuation interest rates start from (VM-20 3.C.2): give the year in " + nprBasisWords + ". Not computed."
	case c.in.ScenarioSets == "":
		return "VM-20's net premium reserve basis is written in a close's work folder: run it in a close. Not computed."
	}
	return ""
}

// nprTemplate is a reserve method's template in its plan's package, ""
// when the method has none (its reserves/<method>.yaml is used as it is).
func nprTemplate(fs *fstep, method string) string {
	p := filepath.Join(fs.p.Dir, "reserves", method+".template.yaml")
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

// nprBasisWords is what the net premium reserve's interest rate inputs are
// called on the valuation's page (internal/gui's valuationMeta).
const nprBasisWords = "the valuation's VM-20 net premium reserve interest rates (Moody's averages and seed year)"

// nprBasis writes a reserve method's template filled for fs's chapter
// into the compile's work folder and returns its reserves file; why is
// the requirement, in labels, when it cannot be written: no interest rate
// inputs, or a compile outside a close (no work folder).
func (c *compiler) nprBasis(fs *fstep, method, template string) (file, why string, err error) {
	file, why, _, err = c.nprBasisWithInput(fs, method, template)
	return
}

func (c *compiler) nprBasisWithInput(fs *fstep, method, template string) (file, why string, input CloseInput, err error) {
	if why := c.nprWhy(fs); why != "" {
		return "", why, c.nprCloseInput(fs), nil
	}
	rates := c.setup.USStat.Chapters[fs.scope.chapter].NPRRates
	series := settingPath(c.setup, rates.Series)
	body, rerr := yamlx.ReadFile(series)
	if rerr != nil {
		return "", fmt.Sprintf("the Moody's averages file %s of %s cannot be read: not computed", filepath.Base(series), nprBasisWords), CloseInput{Reason: ReserveNoMoodysSeries, Ref: "series"}, nil
	}
	tmpl, err := yamlx.ReadFile(template)
	if err != nil {
		return "", "", CloseInput{}, err
	}
	cso, err := shippedTable(tables.CSO2017LoadedANB)
	if err != nil {
		return "", "", CloseInput{}, err
	}
	num := func(k string) string { return strconv.FormatFloat(rates.Seed[k], 'g', -1, 64) }
	seed := fmt.Sprintf("{year: %d, le10: %s, 10to20: %s, gt20: %s}", rates.SeedYear, num("le10"), num("10to20"), num("gt20"))
	sum := sha256.Sum256(body)
	seriesSHA := hex.EncodeToString(sum[:])
	basis := strings.ReplaceAll(strings.ReplaceAll(string(tmpl), "{{seed}}", seed), "{{series_sha256}}", seriesSHA)
	if strings.Contains(basis, nprOptionPricingToken) {
		pricing, err := nprOptionPricing(c.setup.USStat.Chapters[fs.scope.chapter].OptionPricing)
		if err != nil {
			return "", "", CloseInput{}, err
		}
		basis = strings.ReplaceAll(basis, nprOptionPricingToken, pricing)
	}
	key := sha256.Sum256([]byte(basis))
	dir := filepath.Join(c.in.ScenarioSets, "reserves", method+"-"+hex.EncodeToString(key[:8]))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", CloseInput{}, err
	}
	for name, b := range map[string][]byte{
		"basis.yaml":                           []byte(basis),
		"moodys.csv":                           body,
		filepath.Base(tables.CSO2017LoadedANB): cso,
		"reserves.yaml":                        []byte("# VM-20 net premium reserve (US4), written by the compile from " + filepath.Base(template) + "\nmethod: us_stat\nvaluation_basis: basis.yaml\n"),
	} {
		if err := yamlx.WriteFileAtomic(filepath.Join(dir, name), b, 0o644); err != nil {
			return "", "", CloseInput{}, err
		}
	}
	return filepath.Join(dir, "reserves.yaml"), "", CloseInput{}, nil
}

// shippedTable reads a shipped table from tables.Prescribed.
func shippedTable(name string) ([]byte, error) {
	b, err := fs.ReadFile(tables.Prescribed, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("the shipped table %s is not in this build", name)
	}
	return b, err
}
