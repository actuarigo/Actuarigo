package archtest

import (
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// noticeBuilds are the builds THIRD_PARTY_NOTICES.md covers: both programs,
// for each platform and processor, plain, with the desktop window and as
// the release packages are built (-tags desktop,production,
// tools/package_beta.sh).
var noticeBuilds = struct {
	targets [][2]string
	tags    []string
}{
	targets: [][2]string{{"windows", "amd64"}, {"windows", "arm64"}, {"darwin", "arm64"}, {"darwin", "amd64"}, {"linux", "amd64"}, {"linux", "arm64"}},
	tags:    []string{"", "desktop", "desktop,production"},
}

// noticeHeading is a module's heading in THIRD_PARTY_NOTICES.md:
// "### <module path> <version>".
var noticeHeading = regexp.MustCompile(`(?m)^### (\S+) (v\S+)$`)

// noticedModules reads the "path version" of each module heading in the
// notices file's text.
func noticedModules(text string) []string {
	var out []string
	for _, m := range noticeHeading.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1]+" "+m[2])
	}
	return out
}

// missingNotices reports each built module (by "path version") that the
// notices do not list, and each module the notices list that no build uses.
func missingNotices(built, noticed []string) []string {
	var out []string
	for _, m := range built {
		if !slices.Contains(noticed, m) {
			out = append(out, "the programs are built from module "+m+", which THIRD_PARTY_NOTICES.md does not list: add its section (\"### "+m+"\"), its licence and the notice its licence asks for, and its row in the table")
		}
	}
	for _, m := range noticed {
		if !slices.Contains(built, m) {
			out = append(out, "THIRD_PARTY_NOTICES.md lists module "+m+", which no build of the programs uses (at that version): update or remove its section and its row")
		}
	}
	return out
}

func TestMissingNotices(t *testing.T) {
	built := []string{"example.com/a v1.0.0", "example.com/b v2.1.0"}
	text := "# Notices\n\n### example.com/a v1.0.0\n\nMIT\n\n#### example.com/a's parts\n\n### example.com/old v0.1.0\n"
	got := missingNotices(built, noticedModules(text))
	if len(got) != 2 || !strings.Contains(got[0], "example.com/b v2.1.0") || !strings.Contains(got[1], "example.com/old v0.1.0") {
		t.Errorf("missingNotices: %q", got)
	}
	if got := missingNotices(built[:1], noticedModules(text)[:1]); len(got) != 0 {
		t.Errorf("a listed module is reported: %q", got)
	}
}

// TestThirdPartyNotices: every third-party module the programs
// (cmd/actuarigo-gui, cmd/actuarigo) are built from, in each build
// noticeBuilds names, has its section in THIRD_PARTY_NOTICES.md at its
// version, and the file lists no module that no build uses. A new
// dependency, or a new version, fails until its notice is written.
func TestThirdPartyNotices(t *testing.T) {
	var built []string
	for _, target := range noticeBuilds.targets {
		for _, tags := range noticeBuilds.tags {
			cmd := exec.Command("go", "list", "-tags", tags, "-deps", "-f", "{{with .Module}}{{.Path}} {{.Version}}{{end}}", "./cmd/actuarigo-gui", "./cmd/actuarigo")
			cmd.Dir = "../.."
			cmd.Env = append(os.Environ(), "GOOS="+target[0], "GOARCH="+target[1], "CGO_ENABLED=1")
			cmd.Stderr = os.Stderr
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("go list -tags %q (%s/%s): %v", tags, target[0], target[1], err)
			}
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				if line == "" || strings.HasPrefix(line, module+" ") || line == module {
					continue
				}
				if !slices.Contains(built, line) {
					built = append(built, line)
				}
			}
		}
	}
	raw, err := os.ReadFile("../../THIRD_PARTY_NOTICES.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range missingNotices(built, noticedModules(string(raw))) {
		t.Error(msg)
	}
	slices.Sort(built)
	t.Logf("%d third-party modules in the builds: %s", len(built), strings.Join(built, ", "))
}
