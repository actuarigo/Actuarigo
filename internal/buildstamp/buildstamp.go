// Package buildstamp is the one reader of the running binary's build
// information (debug.ReadBuildInfo: its module version, VCS revision and
// whether the tree had local changes) and the one maker of the stamp that
// names the build: "actuarigo <version> (rev <first 12 of the commit>)",
// "+modified" after the commit for a build with local changes, "rev
// unknown" for a build that records none (CL2a, P12). A run records the
// stamp in run_inputs.csv, run_manifest.yaml, its log and the statements
// workbook; -version prints it. Standard library only: the runner, the
// reporting tree, the GUI and the commands import it.
package buildstamp

import (
	"runtime/debug"
	"strings"
)

// ShortRevision is how many characters of the commit the stamp shows.
const ShortRevision = 12

// Info is what a build records about itself. A test passes its own; the
// running binary's is Read().
type Info struct {
	// Module is the main module's version ("(devel)" for a build from a
	// checkout, "" when the binary records no build information).
	Module string
	// Revision is the VCS commit, "" when the build records none (a test
	// binary, a build with -buildvcs=false).
	Revision string
	// Modified is whether the tree had local changes.
	Modified bool
}

// Read is the running binary's build information; the zero Info when it
// records none.
func Read() Info {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return Info{}
	}
	in := Info{Module: bi.Main.Version}
	for _, s := range bi.Settings {
		switch s.Key {
		case "vcs.revision":
			in.Revision = s.Value
		case "vcs.modified":
			in.Modified = s.Value == "true"
		}
	}
	return in
}

// Stamp is the running binary's stamp for the build version version
// ("" is "dev").
func Stamp(version string) string { return Of(version, Read()) }

// Of is the stamp of the build version version ("" is "dev") with the
// build information in.
func Of(version string, in Info) string {
	rev := in.Revision
	if len(rev) > ShortRevision {
		rev = rev[:ShortRevision]
	}
	return format(version, rev, in.Modified)
}

// Engine is the stamp with the whole commit: the engine a valuation's
// close records in period.yaml (reporting/period's Engine), kept as it
// was before CL2a so that every close stored before it still checks.
func Engine(version string, in Info) string {
	return format(version, in.Revision, in.Modified)
}

// format is the stamp's words: rev is the commit as shown, "" for none.
func format(version, rev string, modified bool) string {
	if version == "" {
		version = "dev"
	}
	if rev == "" {
		rev = "unknown"
	} else if modified {
		rev += "+modified"
	}
	return "actuarigo " + version + " (rev " + rev + ")"
}

// Parse reads a stamp back: the version and the commit as the stamp shows
// it ("" for "rev unknown" or a stamp written before CL2a, which named the
// version alone: "actuarigo 0.1.0"). ok is false for text that is not a
// stamp.
func Parse(stamp string) (version, rev string, ok bool) {
	rest, found := strings.CutPrefix(stamp, "actuarigo ")
	if !found || rest == "" {
		return "", "", false
	}
	version, paren, hasRev := strings.Cut(rest, " (rev ")
	if !hasRev {
		if strings.ContainsAny(rest, " ()") {
			return "", "", false
		}
		return rest, "", true
	}
	rev, found = strings.CutSuffix(paren, ")")
	if !found || version == "" || rev == "" {
		return "", "", false
	}
	if rev == "unknown" {
		rev = ""
	}
	return version, rev, true
}

// Short is a stamp's commit as a page shows it: its first ShortRevision
// characters, with "+modified" kept; "" for none.
func Short(rev string) string {
	base, mod := strings.CutSuffix(rev, "+modified")
	if len(base) > ShortRevision {
		base = base[:ShortRevision]
	}
	if mod {
		return base + "+modified"
	}
	return base
}

// Words is how a page names the build of a stamp: "Actuarigo 0.2.0
// (abc123def456)", or "Actuarigo 0.1.0" for a run with no commit recorded;
// "" for text that is not a stamp.
func Words(stamp string) string {
	version, rev, ok := Parse(stamp)
	if !ok {
		return ""
	}
	if rev == "" {
		return "Actuarigo " + version
	}
	return "Actuarigo " + version + " (" + Short(rev) + ")"
}
