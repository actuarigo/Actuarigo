package runner

// A sensitivity re-projects a line only when the line's LCF key (lcfKey)
// under the sensitivity differs from its key in the base run (VB01_3a):
// its overlay (lineOverlay.Hash), its assumptions, its sales plan or its
// NIER path. A line reading the asset pool's earned rate is keyed by the
// solve's path, known only once the other lines are projected: it is
// projected (each pass through the store, keyed by its path) when its own
// key changes, when another line's does, or when the sensitivity
// overrides the financials or the asset pool (the solve's inputs, which
// the key does not list); otherwise the base's solve stands.
//
// prepareSensitivities' rules (the lines named, every line under
// all_lines, the lines crediting the earned rate under a financials
// override, the pool's readers when anything changes) are kept as
// sensitivityRun.rules, which TestSensitivityKeysMatchRules compares with
// the keys' choice.

import (
	"slices"

	"github.com/actuarigo/actuarigo/projection"
)

// Why a sensitivity projects a line (sensitivityRun.reason), in the run
// log's "projected (...)".
const (
	reasonOverlay = "overlay changed"
	reasonPlan    = "sales plan changed"
	reasonEarned  = "earned rate changed"
	reasonPool    = "reads the asset pool's earned rate"
	reasonInputs  = "inputs changed"
)

// sensKeys works out the lines' keys for prepareSensitivities: the base
// run's once, each sensitivity's as it is decided. Files are hashed once
// for all of them.
type sensKeys struct {
	o      Options
	sh     shared // the base run's, recording no input (inputs nil)
	base   map[string]lcfKey
	prep   map[string]*preparedLine // the base run's lines, prepared
	hashes map[string]string        // file SHA-256s by path
}

func newSensKeys(o Options, sh shared) *sensKeys {
	sh.inputs = nil // a key is worked out, not a run's input recorded
	return &sensKeys{o: o, sh: sh, base: map[string]lcfKey{}, prep: map[string]*preparedLine{}, hashes: map[string]string{}}
}

// sum is a file's SHA-256, hashed once (through the run's store's record
// of hashes when it has a disk store).
func (sk *sensKeys) sum(path string) (string, error) {
	if h, ok := sk.hashes[path]; ok {
		return h, nil
	}
	h, err := sk.sh.lcf.sum(path)
	if err != nil {
		return "", err
	}
	sk.hashes[path] = h
	return h, nil
}

// key is the line's key on sh: prepared on sh, with no anchoring factors
// given (a sensitivity's projection is given the base run's; the base
// worked them out from the same inputs) and no earned rate pool path.
func (sk *sensKeys) key(line projection.Line, sh shared, inforceSHA string) (lcfKey, *preparedLine, error) {
	pl, err := prepareLine(line, sh)
	if err != nil {
		return lcfKey{}, nil, err
	}
	pl.inforceSHA = inforceSHA
	overlay, err := lineOverlayHash(sh, line.Name)
	if err != nil {
		return lcfKey{}, nil, err
	}
	k, err := pl.lcfKey(sk.o, sh, overlay, nil, sk.sum)
	return k, pl, err
}

// baseKey is the line's key in the base run.
func (sk *sensKeys) baseKey(line projection.Line) (lcfKey, *preparedLine, error) {
	if k, ok := sk.base[line.Name]; ok {
		return k, sk.prep[line.Name], nil
	}
	k, pl, err := sk.key(line, sk.sh, "")
	if err != nil {
		return k, nil, err
	}
	sk.base[line.Name], sk.prep[line.Name] = k, pl
	return k, pl, nil
}

// decide sets the lines the sensitivity projects by their keys
// (sr.project, sr.portfolio, sr.reason), keeping the rules' choice in
// sr.rules. A line the rules leave out and its key projects is projected on
// its own assumptions, under the sensitivity's overlay.
func (sr *sensitivityRun) decide(sk *sensKeys, lines []projection.Line) error {
	sr.rules = map[string]bool{}
	for name := range sr.project {
		sr.rules[name] = true
	}
	shS := sk.sh
	if sr.finCfg != nil {
		shS.finCfg = sr.finCfg
	}
	shS.overlays, shS.sensitivity = sr.overlays, sr.Name
	sr.reason = map[string]string{}
	coupled := map[string]bool{}
	changed := sr.finCfg != nil // the solve's financials or asset pool
	for _, line := range lines {
		kB, pB, err := sk.baseKey(line)
		if err != nil {
			return lineErr(line.Name, err)
		}
		over, ok := sr.project[line.Name]
		if !ok {
			over = line
		}
		sha := ""
		if over.Inforce == line.Inforce {
			sha = pB.inforceSHA
		}
		kS, pS, err := sk.key(over, shS, sha)
		if err != nil {
			return lineErr(line.Name, err)
		}
		if readsPool(pS.basis, shS.finCfg) {
			coupled[line.Name] = true
			if kS.Hash() != kB.Hash() || !readsPool(pB.basis, sk.sh.finCfg) {
				changed = true
			}
			continue
		}
		if kS.Hash() == kB.Hash() {
			continue
		}
		changed = true
		sr.reason[line.Name] = keyReason(kB, kS)
	}
	if changed {
		for name := range coupled {
			sr.reason[name] = reasonPool
		}
	}
	sr.rewrite = map[string]projection.Line{}
	for name, over := range sr.project {
		if _, ok := sr.reason[name]; !ok {
			if sr.AllLines != "" && !coupled[name] {
				sr.rewrite[name] = over
			}
			delete(sr.project, name)
		}
	}
	for _, line := range lines {
		if _, ok := sr.reason[line.Name]; ok {
			if _, ok := sr.project[line.Name]; !ok {
				sr.project[line.Name] = line
			}
		}
		sr.portfolio[line.Name] = coupled[line.Name] && changed
	}
	return nil
}

// keyReason is why two keys of a line differ, as the run log says it.
func keyReason(base, sens lcfKey) string {
	switch {
	case base.Plan != sens.Plan || base.Cells != sens.Cells:
		return reasonPlan
	case base.Basis != sens.Basis || base.Overlay != sens.Overlay || !slices.Equal(base.BasisInputs, sens.BasisInputs):
		return reasonOverlay
	case base.Earned != sens.Earned:
		return reasonEarned
	}
	return reasonInputs
}
