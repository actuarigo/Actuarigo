package yamlx

import (
	"regexp"
	"strings"
)

// excerptLine is a line of the decoder's annotated source excerpt: a
// numbered source line ("   3 | text", ">  4 | text") or the caret under
// it.
var excerptLine = regexp.MustCompile(`^\s*(>\s*)?\d+ \|( |$)|^\s*\^\s*$`)

// decoderPos is the decoder's "[line:column] " position.
var decoderPos = regexp.MustCompile(`\[(\d+):\d+\] `)

// Brief is err on one line: the decoder's reasons without the annotated
// source excerpt it prints under each (so a file read as YAML that is not
// YAML is never printed back), its "[4:1]" positions as "line 4: ", and
// several reasons joined by "; ". Used by the scenario layout loaders
// (SCN_1); nil stays nil.
func Brief(err error) error {
	if err == nil {
		return nil
	}
	var keep []string
	for _, l := range strings.Split(err.Error(), "\n") {
		if excerptLine.MatchString(l) || strings.TrimSpace(l) == "" {
			continue
		}
		keep = append(keep, decoderPos.ReplaceAllString(strings.TrimSpace(l), "line $1: "))
	}
	return &briefError{text: strings.Join(keep, "; "), err: err}
}

type briefError struct {
	text string
	err  error
}

func (e *briefError) Error() string { return e.text }
func (e *briefError) Unwrap() error { return e.err }

// linePos is the decoder's "[line:column] " position, both kept.
var linePos = regexp.MustCompile(`\[(\d+):(\d+)\] `)

// ShortMessage is Brief on a message's text, one line per error: the
// excerpt left out (excerptLine), its "[4:3] " position written "line 4,
// column 3: ". The GUI shows every engine message so (EM_1); the command
// line prints the whole message.
func ShortMessage(msg string) string {
	var keep []string
	for _, l := range strings.Split(msg, "\n") {
		if excerptLine.MatchString(l) {
			continue
		}
		keep = append(keep, l)
	}
	return linePos.ReplaceAllString(strings.TrimRight(strings.Join(keep, "\n"), "\n"), "line $1, column $2: ")
}
