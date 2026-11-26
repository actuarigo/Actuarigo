package runner

import (
	"strconv"
	"strings"
)

func yn(b bool) string {
	if b {
		return "Y"
	}
	return "N"
}

func g(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }

// optNum writes a value that may not be given; nil is a blank.
func optNum(x *float64) string {
	if x == nil {
		return ""
	}
	return strconv.FormatFloat(*x, 'f', 6, 64)
}

func pcts(p []float64) string {
	s := make([]string, len(p))
	for i, v := range p {
		s[i] = g(v)
	}
	return strings.Join(s, "|")
}
