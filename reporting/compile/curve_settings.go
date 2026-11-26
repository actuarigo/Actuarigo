package compile

import (
	"fmt"
	"strings"
)

// resolveCurveSetting accepts a curve name, setting.name, or a snapshot
// reference such as market.setting.name. Settings carry only the curve name;
// the plan retains which market snapshot supplies it.
func resolveCurveSetting(ref string, settings map[string]any) (string, string) {
	prefix, key, found := strings.Cut(ref, "setting.")
	if !found {
		return ref, ""
	}
	if prefix != "" && !strings.HasSuffix(prefix, ".") {
		return ref, ""
	}
	value, ok := settings[key]
	name, isText := value.(string)
	if !ok || !isText || strings.TrimSpace(name) == "" {
		return "", fmt.Sprintf("curve setting %s is not set to a market snapshot curve name: affected value not computed", key)
	}
	return prefix + name, ""
}

// requireCurveInput retains the input identity known by the curve reader;
// no consumer has to recover a setting or file from an English sentence.
func (c *compiler) requireCurveInput(fs *fstep, ref, what string) {
	resolved, why := resolveCurveSetting(ref, fs.settings)
	if why != "" {
		_, key, _ := strings.Cut(ref, "setting.")
		c.requireInputRef(fs, "setting", key, fs.memberContext, what)
		return
	}
	_, curve, _ := strings.Cut(resolved, ".")
	files := c.in.Files["market"]
	kind, target := "curve", curve
	if _, file, why := c.snapshot("curve " + ref); why != "" {
		kind, target = "file", file
	}
	c.requireInputRef(fs, kind, target, fs.memberContext, what)
	input := &c.req.Inputs[len(c.req.Inputs)-1]
	input.Source = "market"
	if len(files) > 0 {
		input.File = files[0]
	}
}
