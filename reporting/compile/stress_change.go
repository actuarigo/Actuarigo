package compile

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// A stress declared by what it changes (plan.StressDecl.Change, EB1a): the
// engine writes its sensitivity file and the file's every-product
// assumptions file itself, from the shock the member reads, in the form a
// package's stress files had (sensitivities: [{name, all_lines}], the
// target's operator). The files are named by their content, so members
// with the same shock share them, and so share their lines' stressed
// projections by key; a re-run (Verify) writes the same bytes.

// stressChange is the stress declared by its change of the name, in the
// step's plan or its basis's, nil for none.
func stressChange(fs *fstep, name string) *plan.StressDecl {
	if d := fs.p.StressChange(name); d != nil {
		return d
	}
	if fs.b != nil && fs.b.plan != nil {
		return fs.b.plan.StressChange(name)
	}
	return nil
}

// StressMultiplier is the operand a change applies for a shock: 1 + shock
// (up) or 1 − shock (down) for times; the shock or minus it for plus. The
// shock is taken as the decimal it is written as, so 0.40 up is 1.4
// exactly as typed.
func StressMultiplier(c *plan.StressComparisonDecl, shock float64) (float64, error) {
	r, ok := new(big.Rat).SetString(yamlx.FormatNumber(shock))
	if !ok {
		return 0, fmt.Errorf("shock %v is not a number", shock)
	}
	if c.Direction == "down" {
		r.Neg(r)
	}
	if c.Operator == "times" {
		r.Add(r, big.NewRat(1, 1))
	}
	f, _ := r.Float64()
	return f, nil
}

// stressShock is the shock the member of fs reads for d, or why it reads
// none (the member's setting requirement: a block with no shock and no
// default keeps the requirement its lapse cost has).
func (c *compiler) stressShock(fs *fstep, d *plan.StressDecl) (float64, string) {
	name := d.ShockSetting
	settings := fs.settings
	if settingDecls(fs.p)[name].Per != "" {
		local, why := structureSettingsForMemberReads(fs, fs.memberContext, []string{name}, c.model.Structure())
		if why != "" {
			return 0, why
		}
		settings = local.settings
	}
	v, ok := settings[name]
	if !ok {
		return 0, fmt.Sprintf("setting %s of %s is not set: %s not computed", name, fs.p.Regime, fs.id)
	}
	x, ok := toFloat(v)
	if !ok {
		return 0, fmt.Sprintf("setting %s of %s: %v is not a number: %s not computed", name, fs.p.Regime, v, fs.id)
	}
	return x, ""
}

// stressChangeFile is the sensitivity file the engine writes for the
// member of fs under d, or why the member has none.
func (c *compiler) stressChangeFile(fs *fstep, d *plan.StressDecl) (string, string, error) {
	shock, why := c.stressShock(fs, d)
	if why != "" {
		return "", why, nil
	}
	multiplier, err := StressMultiplier(d.Change, shock)
	if err != nil {
		return "", err.Error(), nil
	}
	overlay := stressOverlay(d.Change, multiplier)
	sum := sha256.Sum256(overlay)
	stem := d.Name + "." + hex.EncodeToString(sum[:])[:12]
	sens := []byte(fmt.Sprintf("# Written by the engine: %s, setting %s = %s, %s %s.\n%s: 2\nsensitivities:\n  - {name: %s, all_lines: %s}\n",
		d.Name, d.ShockSetting, yamlx.FormatNumber(shock), d.Change.Target, operandText(d.Change.Operator, multiplier), yamlx.FormatVersionKey, d.Name, stem+".lines.yaml"))
	dir := c.stressFolder()
	file := filepath.Join(dir, stem+".yaml")
	if c.stressWritten == nil {
		c.stressWritten = map[string]bool{}
	}
	if !c.stressWritten[file] {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", "", err
		}
		for _, f := range []struct {
			path string
			data []byte
		}{{filepath.Join(dir, stem+".lines.yaml"), overlay}, {file, sens}} {
			if got, err := os.ReadFile(f.path); err != nil || !bytes.Equal(got, f.data) {
				if err := yamlx.WriteFileAtomic(f.path, f.data, 0o644); err != nil {
					return "", "", err
				}
			}
			// A signed close holds them: they go into the period's store.
			if c.in.Blobs != nil {
				if _, _, err := c.in.Blobs.Put(bytes.NewReader(f.data)); err != nil {
					return "", "", err
				}
			}
		}
		c.stressWritten[file] = true
	}
	return file, "", nil
}

// stressFolder is where the engine writes the stress files: the period's
// work folder (removed after the run), else the scenario sets' folder,
// else a folder of the system's temporary folder (a compile outside a
// period: the GUI's checks), the files named by content either way.
func (c *compiler) stressFolder() string {
	switch {
	case c.in.Work != "":
		return filepath.Join(c.in.Work, "stresses")
	case c.in.ScenarioSets != "":
		return filepath.Join(c.in.ScenarioSets, "stresses")
	}
	return filepath.Join(os.TempDir(), "actuarigo-stresses")
}

// operandText is the operand in words, with at least two decimals as a
// multiplier is usually written (× 1.40).
func operandText(operator string, x float64) string {
	s := yamlx.FormatNumber(x)
	if !strings.ContainsAny(s, "eE") {
		whole, frac, _ := strings.Cut(s, ".")
		for len(frac) < 2 {
			frac += "0"
		}
		s = whole + "." + frac
	}
	if operator == "times" {
		return "× " + s
	}
	return "+ " + s
}

// stressOverlay is the every-product assumptions file: the target's
// operator, format_version 2 (lapse: {scalar: {times: 1.25}}).
func stressOverlay(c *plan.StressComparisonDecl, x float64) []byte {
	parts := strings.Split(c.Target, ".")
	body := fmt.Sprintf("{%s: %s}", c.Operator, yamlx.FormatNumber(x))
	for i := len(parts) - 1; i >= 1; i-- {
		body = fmt.Sprintf("{%s: %s}", parts[i], body)
	}
	return []byte(fmt.Sprintf("%s: 2\n%s: %s\n", yamlx.FormatVersionKey, parts[0], body))
}

// StressChangeText is a declared change's read-back for one shock, in
// plain words: "lapse rates × 1.4".
func StressChangeText(c *plan.StressComparisonDecl, shock float64) string {
	x, err := StressMultiplier(c, shock)
	if err != nil {
		return ""
	}
	what := c.Target
	if head, _, _ := strings.Cut(c.Target, "."); head == "lapse" {
		what = "lapse rates"
	}
	return what + " " + operandText(c.Operator, x)
}

// StressChangeFailure is the requirement when the stress file the program
// writes for a declared change does not load for a member (an engine
// fault, never an input's): in plain words, naming neither the file nor
// the key it changes (EB3).
func StressChangeFailure(c *plan.StressComparisonDecl, member string) string {
	what := "assumption"
	if head, _, _ := strings.Cut(c.Target, "."); head == "lapse" {
		what = "lapse rate"
	}
	way := map[string]string{"up": "increase", "down": "decrease"}[c.Direction]
	for _, prefix := range []string{"block=", "entity="} {
		member = strings.TrimPrefix(member, prefix)
	}
	where := ""
	if member != "" {
		where = " for " + member
	}
	return fmt.Sprintf("The %s %s stress the program applies could not be applied%s. This is a fault of the program, not of an input.", what, way, where)
}

// sensitivityFailure is the requirement when member m's sensitivity file
// sens does not load (err): a declared change's in plain words
// (StressChangeFailure), any other file's naming the file and the error.
func (c *compiler) sensitivityFailure(fs *fstep, m, sens string, err error) string {
	if s, ok := strings.CutPrefix(m, "stress="); ok {
		if d := stressChange(fs, s); d != nil {
			return StressChangeFailure(d.Change, fs.memberContext)
		}
	}
	return fmt.Sprintf("stress or overlay file %s does not load as a sensitivity file: %v", filepath.Base(sens), err)
}
