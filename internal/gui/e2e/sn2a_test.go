//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chromedp/chromedp/kb"
)

// SN2a: the standard field in sensitivity mode (
// SN2a_sensitivity_field): the menu, Base, Scale and Add, Value and
// Default, the tint, the three-state switch; on a gallery page (registered
// by this test only) and on Lapse of a sensitivity over the ALM starter.

// sensMenu is a field's source menu as drawn: each entry's label ("—" a
// rule), ticked ones ending in "✓"; the menu closed again.
func (e *env) sensMenu(sel string) []string {
	e.t.Helper()
	e.clickSel(sel + " .src")
	e.wait(`!!document.querySelector(".kmenu")`)
	var out []string
	e.js(`[...document.querySelector(".kmenu .kmitems").children].map((b) => b.tagName === "HR" ? "—" : b.tagName === "BUTTON" ? b.querySelector(".kml").textContent + (b.classList.contains("on") ? "✓" : "") : "")`, &out)
	e.js(`(document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })), true)`, nil)
	return out
}

// sensPick picks an entry (its value) of a field's source menu.
func (e *env) sensPick(sel, value string) {
	e.t.Helper()
	e.clickSel(sel + " .src")
	e.wait(`!!document.querySelector(".kmenu button[data-value='` + value + `']")`)
	e.clickSel(".kmenu button[data-value='" + value + "']")
}

// contrastOf is the contrast ratio of an element's text on the background
// its field draws (WCAG's formula).
const contrastOf = `((el, bgEl) => {
	const rgb = (c) => c.match(/[\d.]+/g).slice(0, 3).map(Number);
	const lum = (c) => { const [r, g, b] = rgb(c).map((v) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; }); return 0.2126 * r + 0.7152 * g + 0.0722 * b; };
	let bg = getComputedStyle(bgEl).backgroundColor;
	if (/rgba\(.*, 0\)/.test(bg) || bg === "transparent") bg = "rgb(255, 255, 255)";
	const a = lum(getComputedStyle(el).color), b = lum(bg);
	return (Math.max(a, b) + 0.05) / (Math.min(a, b) + 0.05);
})`

const sn2aGallery = `(async () => {
	const k = await import('/kit.js'), u = await import('/ui.js'), {pages} = await import('/shell.js');
	const {h} = u;
	const st = window.sn2a = { a: 'base', e: 'base', sw: 'base', ch: 'base', op: { a: '1', e: '1' }, typed: { a: '0.06', e: '' }, log: [] };
	const ownState = (id) => (['base', 'scale', 'add', 'value'].includes(st[id]) ? st[id] : '');
	const sens = (id, o) => ({
		get state() { return ownState(id); }, base: o.base, baseTitle: o.title, canScale: o.ops, canAdd: o.ops, every: !!o.every,
		get operand() { return st.op[id]; }, result: '',
		same: (t) => o.baseNum !== undefined && Number(t) === o.baseNum,
		get lose() { return st[id] !== 'base' && !((st[id] === 'scale' && Number(st.op[id]) === 1) || (st[id] === 'add' && Number(st.op[id]) === 0)); },
		pick: (v) => {
			st.log.push(id + ':' + v);
			if (v === 'scale' || v === 'add') st.op[id] = v === 'scale' ? '1' : '0';
			// One product: Value starts at the base's (the page's form does
			// this); every product: an empty box.
			st[id] = v === 'value' && !o.every ? 'valued' : v;
			draw();
		},
		operandSet: (x) => { st.op[id] = String(x); },
		ask: async (op, x) => '6% ' + (op === 'times' ? '×' : '+') + ' ' + x + ' = ' + (op === 'times' ? Math.round(60 * x) / 10 : Math.round(600 + 10000 * x) / 100) + '%',
	});
	const plainMenu = (mode) => k.sourceMenu({ mode, blank: 'no lapses', columns: [], tables: null });
	const row = (label, el) => h('div', { class: 'row', 'data-gallery-row': label }, h('div', { class: 'lbl' }, h('span', { text: label })), el);
	const field = (id, o) => k.sourceField({ name: o.name, mode: st[id] === 'default' ? 'default' : 'value', value: st[id] === 'default' ? '' : st.typed[id], unit: 'rate / year', blankMeaning: 'no lapses',
		sensitivity: sens(id, o), pick: true, menu: async () => ({ ...plainMenu(st[id] === 'default' ? 'default' : 'value'), pick: (v) => st.log.push(id + '-own:' + v) }),
		onValue: (t) => { st.typed[id] = t; if (st[id] === 'value' && t.trim() !== '') st[id] = 'typed'; } });
	let main;
	const draw = () => main.replaceChildren(h('h1', { text: 'Sensitivity field' }),
		h('section', { class: 'kgroup', id: 'g-fields' }, h('div', { class: 'gh', text: 'Lapse' }), h('div', { class: 'group' }, h('div', { class: 'field krows' }, h('div', { class: 'krowset' },
			row('Plain', k.sourceField({ name: 'Plain', value: '0.05', unit: 'rate / year', menu: async () => ({ ...plainMenu('value'), pick: () => {} }), pick: true })),
			row('Rate', field('a', { name: 'Rate', base: '6%', title: 'from liability_assumptions.yaml', baseNum: 0.06, ops: true })),
			row('Every', field('e', { name: 'Every', base: "each product's own", title: 'fda 6% · ul 4% · term varies by plan', every: true, ops: true })),
			row('Table input', k.sourceField({ name: 'Table input', mode: 'table', value: 'lapse_ul.csv', unit: 'table', sensitivity: { state: 'base', base: 'lapse_ul.csv', canScale: false, canAdd: false, pick: () => {} }, pick: true, menu: async () => ({ ...plainMenu('table'), pick: () => {} }) })),
			row('Conversion', u.segmented('Conversion', [['exponential', 'Exponential'], ['udd', 'UDD']], st.ch === 'base' ? 'exponential' : st.ch, (v) => { st.ch = v; draw(); },
				{ sensitivity: { state: st.ch === 'base' ? 'base' : '', base: 'Exponential', pick: () => { st.ch = 'base'; draw(); } } })))))),
		k.masterSwitch({ name: 'shock', label: 'Shock lapse', on: st.sw === 'on', sensitivity: { state: st.sw, base: 'on for 2 of 3', title: 'fda on · ul on · term off', pick: (v) => { st.sw = v; draw(); } } }));
	pages.register('sn2a-gallery', () => { main = document.getElementById('main'); draw(); });
	location.hash = '#/sn2a-gallery'; return true;
})()`

func TestSN2aFieldGallery(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.js(sn2aGallery, nil)
	e.wait(`!!document.querySelector("[data-gallery-row=Rate] .num")`)
	const rate = "[data-gallery-row=Rate]"
	const every = "[data-gallery-row=Every]"

	// 1. The menu: in sensitivity mode Base · Scale × · Add + · — first, the
	// rest TB's entries unchanged; out of it, as it was.
	var menus struct{ Plain, Sens, NoOps []string }
	e.js(`(async () => {
		const k = await import('/kit.js');
		const o = { mode: 'value', blank: 'no lapses', columns: [], tables: [{ label: 'Table…', value: 'drawer', drawer: { dir: '' } }] };
		const words = (m) => m.items.map((i) => i.rule ? '—' : i.label);
		return { Plain: words(k.sourceMenu(o)), Sens: words(k.sourceMenu({ ...o, sensitivity: { base: '6%', canScale: true, canAdd: true } })), NoOps: words(k.sourceMenu({ ...o, sensitivity: { base: '6%' } })) };
	})()`, &menus)
	if got := strings.Join(menus.Plain, " · "); got != "Default · Value · In-force column · Table… · — · Varies by…" {
		t.Errorf("the menu out of sensitivity mode: %s", got)
	}
	if got, want := strings.Join(menus.Sens, " · "), "Base · Scale × · Add + · — · "+strings.Join(menus.Plain, " · "); got != want {
		t.Errorf("the menu in sensitivity mode:\n got %s\nwant %s", got, want)
	}
	if got := strings.Join(menus.NoOps, " · "); !strings.HasPrefix(got, "Base · — · Default") {
		t.Errorf("an input that takes no operator offers Scale or Add: %s", got)
	}
	if got := strings.Join(e.sensMenu(rate), " · "); !strings.HasPrefix(got, "Base✓ · Scale × · Add + · — · Default · Value") {
		t.Errorf("the field's menu on Base: %s", got)
	}
	if got := strings.Join(e.sensMenu("[data-gallery-row='Table input']"), " · "); strings.Contains(got, "Scale") || strings.Contains(got, "Add +") {
		t.Errorf("a table-file input offers Scale or Add: %s", got)
	}

	// 2. Base: the same box, greyed, the base's value read only, its file
	// the tooltip; the same width and left edge as its neighbour; 4.5:1.
	var base struct {
		Source, Text, Title, Tab, Unit string
		Linked                         bool
		W, PlainW, L, PlainL           float64
		Contrast                       float64
	}
	e.js(`(() => { const n = document.querySelector("`+rate+` .num"), p = document.querySelector("[data-gallery-row=Plain] .num"), v = n.querySelector(".txt");
		return { Source: n.dataset.source, Text: v.textContent, Title: v.title, Tab: n.querySelector(".src").textContent, Unit: n.querySelector(".unit").textContent, Linked: n.classList.contains("linked"),
			W: n.getBoundingClientRect().width, PlainW: p.getBoundingClientRect().width, L: n.getBoundingClientRect().left, PlainL: p.getBoundingClientRect().left,
			Contrast: `+contrastOf+`(v, n) }; })()`, &base)
	if base.Source != "base" || base.Text != "6%" || base.Title != "from liability_assumptions.yaml" || base.Tab != "Base ▾" || base.Unit != "rate / year" || base.Linked {
		t.Errorf("a field on Base: %+v", base)
	}
	if base.W != base.PlainW || base.L != base.PlainL {
		t.Errorf("a field on Base is %.0f wide at %.0f, its neighbour %.0f at %.0f", base.W, base.L, base.PlainW, base.PlainL)
	}
	if base.Contrast < 4.5 {
		t.Errorf("the greyed base value's contrast is %.2f:1", base.Contrast)
	}
	// Clicking the value area opens the menu.
	e.clickSel(rate + " .txt.sbase")
	e.wait(`!!document.querySelector(".kmenu button[data-value=base].on")`)
	e.js(`(document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape" })), true)`, nil)

	// 3. Scale ×: the operand in the box, × the unit; 1 untinted, "no
	// change yet"; 1.1 tinted, the result the row's small line.
	e.sensPick(rate, "scale")
	e.wait(`document.querySelector("` + rate + ` .num").dataset.source === "scale"`)
	var op struct {
		Tab, Unit, Value, Note string
		Linked                 bool
	}
	read := func() {
		e.js(`(() => { const n = document.querySelector("`+rate+` .num"); return { Tab: n.querySelector(".src").textContent, Unit: n.querySelector(".unit").textContent, Value: n.querySelector("input").value,
			Note: (document.querySelector("`+rate+` [data-sens-result]") || {}).textContent || "", Linked: n.classList.contains("linked") }; })()`, &op)
	}
	read()
	if op.Tab != "Scale × ▾" || op.Unit != "×" || op.Value != "1" || op.Note != "no change yet" || op.Linked {
		t.Errorf("Scale at 1: %+v", op)
	}
	e.typeIn(rate+" input[data-operand]", "1.1")
	e.wait(`document.querySelector("` + rate + ` [data-sens-result]").textContent === "6% × 1.1 = 6.6%"`)
	read()
	if !op.Linked {
		t.Errorf("Scale 1.1 is not tinted: %+v", op)
	}
	// "10%" is 0.1, said so: never read as 1.1.
	e.typeIn(rate+" input[data-operand]", "10%")
	e.wait(`document.querySelector("` + rate + ` [data-sens-result]").textContent === "6% × 0.1 = 0.6%"`)
	e.typeIn(rate+" input[data-operand]", "1")
	read()
	if op.Note != "no change yet" || op.Linked {
		t.Errorf("Scale back at 1: %+v", op)
	}

	// 4. Add +: 0 untinted, 0.01 tinted with its result, the base's unit.
	e.sensPick(rate, "add")
	e.wait(`document.querySelector("` + rate + ` .num").dataset.source === "add"`)
	read()
	if op.Tab != "Add + ▾" || op.Unit != "rate / year" || op.Value != "0" || op.Note != "no change yet" || op.Linked {
		t.Errorf("Add at 0: %+v", op)
	}
	e.typeIn(rate+" input[data-operand]", "0.01")
	e.wait(`document.querySelector("` + rate + ` [data-sens-result]").textContent === "6% + 0.01 = 7%" && document.querySelector("` + rate + ` .num").classList.contains("linked")`)

	// 5. Base from a changed field asks first; Cancel keeps it.
	e.sensPick(rate, "base")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog", "Cancel")
	e.wait(`!document.querySelector("dialog") && document.querySelector("` + rate + ` .num").dataset.source === "add"`)
	e.sensPick(rate, "base")
	e.wait(`!!document.querySelector("dialog")`)
	e.click("dialog", "Use the base")
	e.wait(`document.querySelector("` + rate + ` .num").dataset.source === "base"`)

	// 6. Value on one product starts at the base's, untinted until it
	// differs; Default is tinted (none, on purpose).
	e.sensPick(rate, "value")
	e.wait(`document.querySelector("` + rate + ` .num").dataset.source === "value"`)
	var tint []bool
	e.js(`[document.querySelector("`+rate+` .num").classList.contains("linked")]`, &tint)
	if len(tint) != 1 || tint[0] {
		t.Error("a Value equal to the base's is tinted")
	}
	e.typeIn(rate+" .num input", "0.07")
	e.wait(`document.querySelector("` + rate + ` .num").classList.contains("linked")`)
	e.sensPick(rate, "default")
	e.wait(`document.querySelector("` + rate + ` .num").dataset.source === "default" && document.querySelector("` + rate + ` .num").classList.contains("linked")`)

	// 7. Every product: Base reads each product's own, the list its
	// tooltip; Value starts blank with its placeholder, and left blank the
	// field is on Base again.
	var ev struct{ Text, Title, Placeholder string }
	e.js(`(() => { const v = document.querySelector("`+every+` .txt"); return { Text: v.textContent, Title: v.title }; })()`, &ev)
	if ev.Text != "each product's own" || ev.Title != "fda 6% · ul 4% · term varies by plan" {
		t.Errorf("every product's Base: %+v", ev)
	}
	e.sensPick(every, "value")
	e.wait(`document.querySelector("` + every + ` .num").dataset.source === "value"`)
	e.js(`(() => { const i = document.querySelector("`+every+` .num input"); return { Placeholder: i.placeholder }; })()`, &ev)
	if ev.Placeholder != "type a value for every product" {
		t.Errorf("every product's Value: %+v", ev)
	}
	e.js(`(document.querySelector("`+every+` .num input").focus(), document.querySelector("`+every+` .num input").blur(), true)`, nil)
	e.wait(`document.querySelector("` + every + ` .num").dataset.source === "base"`)

	// 8. The switch: Base · On · Off, Base saying what the base has; On
	// and Off tinted. A choice: Base first.
	var sw struct {
		Labels []string
		Title  string
		State  string
	}
	e.js(`(() => { const s = document.querySelector("#feature-shock [data-sens-switch]"); return { Labels: [...s.querySelectorAll("label")].map((l) => l.textContent), Title: s.querySelector("label[data-switch=base]").title, State: s.dataset.sensSwitch }; })()`, &sw)
	if strings.Join(sw.Labels, " · ") != "Base · on for 2 of 3 · On · Off" || sw.Title != "fda on · ul on · term off" || sw.State != "base" {
		t.Errorf("the switch: %+v", sw)
	}
	e.clickSel("#feature-shock label[data-switch=off]")
	e.wait(`document.querySelector("#feature-shock [data-sens-switch]").dataset.sensSwitch === "off" && document.querySelector("#feature-shock .seg").classList.contains("linked")`)
	var choice []string
	e.js(`[...document.querySelectorAll("[data-gallery-row=Conversion] .seg label")].map((l) => l.textContent)`, &choice)
	if strings.Join(choice, " · ") != "Base · Exponential · Exponential · UDD" {
		t.Errorf("a choice in sensitivity mode: %v", choice)
	}

	// 9. Keyboard only: the Base value focused, ↓ opens the menu, ↓ to
	// Scale ×, Enter; the operand typed; Esc closes a menu and the focus
	// goes back to the field.
	e.js(`(document.querySelector("`+every+` .txt.sbase").focus(), true)`, nil)
	// ↓ opens it (Enter too; chromedp's Enter also sends a key press the
	// opened menu's first item would take).
	e.key(kb.ArrowDown)
	e.wait(`!!document.querySelector(".kmenu") && document.activeElement.dataset.value === "base"`)
	e.key(kb.ArrowDown)
	e.wait(`document.activeElement.dataset.value === "scale"`)
	e.key(kb.Enter)
	e.wait(`document.querySelector("` + every + ` .num").dataset.source === "scale"`)
	e.js(`(document.querySelector("`+every+` input[data-operand]").select(), true)`, nil)
	e.keys(every+" input[data-operand]", "2")
	e.wait(`/^6% × \d+ = \d+%$/.test(document.querySelector("` + every + ` [data-sens-result]").textContent) && document.querySelector("` + every + ` .num").classList.contains("linked")`)
	e.clickSel(every + " .src")
	e.wait(`!!document.querySelector(".kmenu")`)
	e.key(kb.Escape)
	e.wait(`!document.querySelector(".kmenu") && document.activeElement === document.querySelector("` + every + ` .src")`)
	e.screenshot("sn2a_gallery")
	e.noErrors("SN2a gallery")
}

// sn2aEnv is the ALM starter with two sensitivities: lapse_all over every
// product and lapse_fda over its one product, both changing nothing yet.
func sn2aEnv(t *testing.T) (*env, string) {
	t.Helper()
	dir := t.TempDir()
	model := filepath.Join(dir, "testdata", "examples_legacy", "alm")
	copyExcept(t, filepath.Join("../../..", "testdata", "examples_legacy", "alm"), model, "")
	copyExcept(t, filepath.Join("../../..", "tables"), filepath.Join(dir, "tables"), "")
	os.MkdirAll(filepath.Join(model, "sens"), 0o755)
	os.WriteFile(filepath.Join(model, "sensitivities.yaml"), []byte("format_version: 2\n\nsensitivities:\n  - name: lapse_all\n    all_lines: sens/all_lapse_all.yaml\n  - name: lapse_fda\n    lines:\n      fda: sens/fda_lapse_fda.yaml\n"), 0o644)
	os.WriteFile(filepath.Join(model, "sens", "all_lapse_all.yaml"), []byte("format_version: 2\n"), 0o644)
	os.WriteFile(filepath.Join(model, "sens", "fda_lapse_fda.yaml"), []byte("format_version: 2\n\nextends: ../liability_assumptions.yaml\n"), 0o644)
	run, _ := os.ReadFile(filepath.Join(model, "run.yaml"))
	run = []byte(strings.Replace(string(run), "out: ../../../output/starter_alm", "out: "+filepath.Join(dir, "out"), 1) + "sensitivities: sensitivities.yaml\n")
	os.WriteFile(filepath.Join(model, "e2e_run.yaml"), run, 0o644)
	parallel(t)
	return startStarter(t, model), model
}

// sensKeys are a sensitivity file's lines, comments and blanks left out.
func sensKeys(t *testing.T, path string) string {
	t.Helper()
	raw, _ := os.ReadFile(path)
	var keys []string
	for _, l := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(l) != "" && !strings.HasPrefix(strings.TrimSpace(l), "#") {
			keys = append(keys, strings.TrimSpace(l))
		}
	}
	return strings.Join(keys, "|")
}

func TestSN2aLapseEveryProduct(t *testing.T) {
	e, model := sn2aEnv(t)
	file := filepath.Join(model, "sens", "all_lapse_all.yaml")
	e.open(sensRoute("lapse_all", "", "lapse"))
	const scale, add, rates = "[id='field-lapse.scalar']", "[id='field-lapse.additive']", "[id='field-lapse.rates_by_policy_year']"
	e.wait(`!!document.querySelector("` + scale + ` .num[data-source=base]")`)
	e.js(`(document.querySelector(".kpage").scrollIntoView(), true)`, nil)
	e.screenshot("sn2a_lapse_every_before")

	// Every field of Lapse in sensitivity mode: no "each line's own · Set"
	// for the standard fields, no Set | × | +, no Clear.
	var page struct {
		Unset, OpMode, Clear int
		Rates, RatesTitle    string
		W                    []float64
		L                    []float64
	}
	e.js(`(() => { const sec = document.querySelector(".kpage"); const nums = ["lapse.rates_by_policy_year", "lapse.scalar", "lapse.additive"].map((k) => document.querySelector("[id='field-" + k + "'] .num"));
		return { Unset: [...sec.querySelectorAll(".field.unset")].filter((f) => /^lapse\.(rates_by_policy_year|scalar|additive|monthly_conversion)$/.test(f.dataset.key)).length,
			OpMode: sec.querySelectorAll(".opmode").length, Clear: [...sec.querySelectorAll("button")].filter((b) => b.textContent === "Clear").length,
			Rates: nums[0].querySelector(".txt").textContent, RatesTitle: nums[0].querySelector(".txt").title,
			W: nums.map((n) => n.getBoundingClientRect().width), L: nums.map((n) => n.getBoundingClientRect().left) }; })()`, &page)
	if page.Unset != 0 || page.OpMode != 0 || page.Clear != 0 {
		t.Errorf("old controls on Lapse: %+v", page)
	}
	if page.Rates == "" || page.W[0] != page.W[1] || page.W[1] != page.W[2] || page.L[0] != page.L[1] || page.L[1] != page.L[2] {
		t.Errorf("Base fields: %+v", page)
	}
	if got := strings.Join(e.sensMenu(scale), " · "); !strings.HasPrefix(got, "Base✓ · Scale × · Add + · — · Default") || !strings.HasSuffix(got, "Varies by…") {
		t.Errorf("Scale's menu: %s", got)
	}

	// Scale × 1.1: tinted, the result line the server's; Add left at 0 and
	// Value picked but not typed write nothing.
	e.sensPick(scale, "scale")
	e.wait(`document.querySelector("` + scale + ` .num").dataset.source === "scale"`)
	e.typeIn(scale+" input[data-operand]", "1.1")
	e.wait(`(document.querySelector("` + scale + ` [data-sens-result]") || {}).textContent === "each product's own × 1.1" && document.querySelector("` + scale + ` .num").classList.contains("linked")`)
	e.sensPick(add, "add")
	e.wait(`document.querySelector("` + add + ` .num").dataset.source === "add" && !document.querySelector("` + add + ` .num").classList.contains("linked")`)
	e.sensPick(rates, "value")
	e.wait(`document.querySelector("` + rates + ` .num").dataset.source === "value" && document.querySelector("` + rates + ` .num input").placeholder === "type a value for every product"`)

	// The shock lapse's switch: Base · off; On, then Off, then Base again
	// writes nothing.
	var lbl string
	e.js(`document.querySelector("#feature-skew label[data-switch=base]").textContent`, &lbl)
	if lbl != "Base · off" {
		t.Errorf("the shock lapse's Base reads %q", lbl)
	}
	e.clickSel("#feature-skew label[data-switch=on]")
	e.wait(`document.querySelector("#feature-skew [data-sens-switch]").dataset.sensSwitch === "on" && !!document.querySelector("#feature-skew [id='field-lapse.skew_by_policy_year']")`)
	e.clickSel("#feature-skew label[data-switch=base]")
	e.wait(`document.querySelector("#feature-skew [data-sens-switch]").dataset.sensSwitch === "base"`)
	var saved bool
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	if got := sensKeys(t, file); got != "format_version: 2|lapse:|scalar: {times: 1.1}" {
		t.Errorf("the every-product file: %s", got)
	}

	// Default writes the none-value; the shock lapse's switch On writes
	// the feature on.
	e.open("/sensitivities/all")
	e.open(sensRoute("lapse_all", "", "lapse"))
	e.wait(`document.querySelector("` + scale + ` .num").dataset.source === "scale"`)
	e.sensPick(add, "default")
	e.wait(`document.querySelector("` + add + ` .num").dataset.source === "default" && document.querySelector("` + add + ` .num").classList.contains("linked")`)
	e.clickSel("#feature-skew label[data-switch=on]")
	e.wait(`document.querySelector("#feature-skew [data-sens-switch]").dataset.sensSwitch === "on"`)
	e.js(`(document.querySelector(".kpage").scrollIntoView(), true)`, nil)
	e.screenshot("sn2a_lapse_every_after")
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	got := sensKeys(t, file)
	for _, w := range []string{"scalar: {times: 1.1}", "additive: ~"} {
		if !strings.Contains(got, w) {
			t.Errorf("the every-product file lacks %q: %s", w, got)
		}
	}
	// The shock lapse On with nothing typed writes nothing of its own
	// (SN2b QA: P6, P7; SN2a's open defect 3): its rows are drawn, each on
	// Base, until one is typed.
	if strings.Contains(got, "skew_by_policy_year") {
		t.Errorf("On with nothing typed wrote the shock's keys: %s", got)
	}
	e.noErrors("SN2a every product")
}

func TestSN2aLapseOneProduct(t *testing.T) {
	e, model := sn2aEnv(t)
	file := filepath.Join(model, "sens", "fda_lapse_fda.yaml")
	before, _ := os.ReadFile(file)
	e.open(sensRoute("lapse_fda", "fda", "lapse"))
	const scale, add, rates = "[id='field-lapse.scalar']", "[id='field-lapse.additive']", "[id='field-lapse.rates_by_policy_year']"
	e.wait(`!!document.querySelector("` + scale + ` .num[data-source=base]")`)

	// Base on one product: the base's own value, its file the tooltip.
	var b struct{ Rates, Title string }
	e.js(`(() => { const v = document.querySelector("`+rates+` .num .txt"); return { Rates: v.textContent, Title: v.title }; })()`, &b)
	if !strings.Contains(b.Rates, "varies by plan") || b.Title != "from liability_assumptions.yaml" {
		t.Errorf("the rates on Base: %+v", b)
	}

	// Value untouched (it starts at the base's) and Scale at 1 save no key.
	e.sensPick(add, "value")
	e.wait(`document.querySelector("` + add + ` .num").dataset.source === "value" && !document.querySelector("` + add + ` .num").classList.contains("linked")`)
	e.sensPick(scale, "scale")
	e.wait(`document.querySelector("` + scale + ` .num").dataset.source === "scale" && document.querySelector("` + scale + ` [data-sens-result]").textContent === "no change yet"`)
	var saved bool
	e.js(saveClick, &saved)
	if raw, _ := os.ReadFile(file); string(raw) != string(before) {
		t.Errorf("an untouched Value and Scale 1 wrote:\n%s", raw)
	}

	// Scale 1.1: the server's result over the base's scale; saved.
	e.open("/sensitivities/all")
	e.open(sensRoute("lapse_fda", "fda", "lapse"))
	e.wait(`!!document.querySelector("` + scale + ` .num[data-source=base]")`)
	e.sensPick(scale, "scale")
	e.wait(`document.querySelector("` + scale + ` .num").dataset.source === "scale"`)
	e.typeIn(scale+" input[data-operand]", "1.1")
	e.wait(`/× 1\.1 = 1\.1/.test((document.querySelector("` + scale + ` [data-sens-result]") || {}).textContent || "") && document.querySelector("` + scale + ` .num").classList.contains("linked")`)

	// Varies by… opens in place: the field picker at the field, then the
	// rows under it in its group.
	e.sensPick(add, "more:Varies by…")
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-by] button[data-value='dim:plan']:not(:disabled)")`)
	e.clickSel(".kmenu[data-menu=varies-by] button[data-value='dim:plan']")
	e.wait(`document.querySelector("` + add + ` [data-varied]").dataset.view === "expanded"`)
	var rows []string
	e.js(`[...document.querySelectorAll("`+add+` [data-branch], `+add+` [data-branch-rest]")].map((r) => r.querySelector(".lbl span").textContent)`, &rows)
	if strings.Join(rows, "|") != "SPDA5|SPDA7|Any other plan" {
		t.Errorf("Varies by Plan's rows: %v", rows)
	}
	// QA 2: every row starts on Base, the head untinted; nothing typed,
	// nothing is written.
	var onBase struct {
		Rows   []string
		Linked int
	}
	readRows := func(sel string) {
		e.js(`(() => ({ Rows: [...document.querySelectorAll("`+sel+` [data-branch] .num, `+sel+` [data-branch-rest] .num")].map((n) => n.dataset.source), Linked: document.querySelectorAll("`+sel+` .num.linked").length }))()`, &onBase)
	}
	readRows(add)
	if strings.Join(onBase.Rows, ",") != "base,base,base" || onBase.Linked != 0 {
		t.Errorf("Varies by's rows from Base: %+v", onBase)
	}
	// The rates on Base (a schedule varying by plan): Varies by… opens its
	// rows in place, each on Base, nothing tinted.
	e.sensPick(rates, "more:Varies by…")
	e.wait(`document.querySelector("` + rates + ` [data-varied]").dataset.view === "expanded"`)
	readRows(rates)
	if strings.Join(onBase.Rows, ",") != "base,base,base" || onBase.Linked != 0 {
		t.Errorf("the rates' rows from Base: %+v", onBase)
	}
	e.js(saveClick, &saved)
	if got := sensKeys(t, file); strings.Contains(got, "additive") || strings.Contains(got, "rates_by_policy_year") {
		t.Errorf("Varies by with nothing typed wrote: %s", got)
	}
	// One row typed: that row alone is written (the base leaves the
	// addition blank, so no rule follows it).
	e.open("/sensitivities/all")
	e.open(sensRoute("lapse_fda", "fda", "lapse"))
	e.wait(`!!document.querySelector("` + add + ` .num[data-source=base]")`)
	e.sensPick(add, "more:Varies by…")
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-by] button[data-value='dim:plan']:not(:disabled)")`)
	e.clickSel(".kmenu[data-menu=varies-by] button[data-value='dim:plan']")
	e.wait(`document.querySelector("` + add + ` [data-varied]").dataset.view === "expanded"`)
	e.sensPick(add+" [data-branch=SPDA5]", "value")
	e.wait(`!!document.querySelector("` + add + ` [data-branch=SPDA5] .num input")`)
	e.typeIn(add+" [data-branch=SPDA5] .num input", "0.01")
	e.js(saveClick, &saved)
	if got := sensKeys(t, file); !strings.Contains(got, "additive:|- {plan: SPDA5, value: 0.01}") || strings.Contains(got, "SPDA7") {
		t.Errorf("one row typed wrote: %s", got)
	}
	e.open("/sensitivities/all")
	e.open(sensRoute("lapse_fda", "fda", "lapse"))
	e.wait(`document.querySelector("` + scale + ` .num").dataset.source === "scale"`)

	// The switch Off on a feature the base has off writes nothing; On
	// writes it on.
	e.clickSel("#feature-skew label[data-switch=on]")
	e.wait(`document.querySelector("#feature-skew [data-sens-switch]").dataset.sensSwitch === "on" && !!document.querySelector("[id='field-lapse.skew_by_policy_year'] .num input")`)
	e.typeIn("[id='field-lapse.skew_by_policy_year'] .num input", "0.5")
	e.js(`(document.getElementById("section-Surrenders").scrollIntoView(), true)`, nil)
	e.screenshot("sn2a_lapse_one")
	e.js(saveClick, &saved)
	if !saved {
		t.Fatal("not saved")
	}
	got := sensKeys(t, file)
	if !strings.Contains(got, "scalar: {times: 1.1}") || !strings.Contains(got, "skew_by_policy_year:") {
		t.Errorf("the product's sensitivity file: %s", got)
	}
	e.noErrors("SN2a one product")
}

// QA 1: In-force column on both pages; a choice's Base and labels; a key
// the file sets to none opens on Default and an edit elsewhere keeps it.
func TestSN2aInforceChoicesBlanked(t *testing.T) {
	e, model := sn2aEnv(t)
	all := filepath.Join(model, "sens", "all_lapse_all.yaml")
	one := filepath.Join(model, "sens", "fda_lapse_fda.yaml")
	os.WriteFile(all, []byte("format_version: 2\n\nlapse:\n  scalar: {times: 1.1}\n  additive: ~\n"), 0o644)
	os.WriteFile(one, []byte("format_version: 2\n\nextends: ../liability_assumptions.yaml\nlapse:\n  additive: ~\n  monthly_conversion: udd\n"), 0o644)
	const scale, add, conv = "[id='field-lapse.scalar']", "[id='field-lapse.additive']", "[id='field-lapse.monthly_conversion']"
	for _, c := range []struct{ name, route, file string }{
		{"every product", sensRoute("lapse_all", "", "lapse"), all},
		// The product's one line, found with no line in the route.
		{"one product", sensRoute("lapse_fda", "fda", "lapse"), one},
	} {
		e.open("/sensitivities/all")
		e.open(c.route)
		e.wait(`!!document.querySelector("` + add + ` .num")`)
		// In-force column offered, its flyout the file's columns.
		var cols struct {
			Disabled bool
			Small    string
			Plan     bool
		}
		e.clickSel(scale + " .src")
		e.wait(`!!document.querySelector(".kmenu [data-sub=columns]")`)
		e.js(`(() => { const b = document.querySelector(".kmenu [data-sub=columns]"); return { Disabled: b.disabled, Small: (b.querySelector("small") || {}).textContent || "", Plan: [...document.querySelectorAll(".kflyout button")].some((x) => x.textContent.startsWith("plan_code")) }; })()`, &cols)
		e.key(kb.Escape)
		if cols.Disabled || cols.Small == "No in-force file yet" || !cols.Plan {
			t.Errorf("%s: In-force column %+v", c.name, cols)
		}
		// Opened and saved with no edit: the same bytes (QA 2).
		if c.file == all {
			was, _ := os.ReadFile(all)
			var ok bool
			e.js(`(document.getElementById("unsaved").classList.remove("hidden"), true)`, nil)
			e.js(saveClick, &ok)
			if now, _ := os.ReadFile(all); string(now) != string(was) {
				t.Errorf("an untouched save of an every-product file that blanks a key changed it:\n%s", now)
			}
			e.open("/sensitivities/all")
			e.open(c.route)
			e.wait(`!!document.querySelector("` + add + ` .num")`)
		}
		// The file's additive: ~ is Default, tinted.
		var st []string
		e.js(`(() => { const n = document.querySelector("`+add+` .num"); return [n.dataset.source, String(n.classList.contains("linked"))]; })()`, &st)
		if strings.Join(st, " ") != "default true" {
			t.Errorf("%s: a key the file sets to none is drawn %v", c.name, st)
		}
		// The choice: the product page's labels; Base the base's choice.
		var labels []string
		e.js(`[...document.querySelectorAll("`+conv+` .seg label")].map((l) => l.textContent)`, &labels)
		if strings.Join(labels, " | ") != "Base · Exponential | Exponential | UDD" {
			t.Errorf("%s: the conversion reads %v", c.name, labels)
		}
		// An edit elsewhere keeps additive: ~.
		if c.file == one {
			e.sensPick(scale, "scale")
			e.wait(`!!document.querySelector("` + scale + ` input[data-operand]")`)
		}
		e.typeIn(scale+" input[data-operand]", "1.2")
		var saved bool
		e.js(saveClick, &saved)
		if got := sensKeys(t, c.file); !strings.Contains(got, "additive: ~") || !strings.Contains(got, "scalar: {times: 1.2}") {
			t.Errorf("%s: after an edit to Scale the file is %s", c.name, got)
		}
	}
	// Every product's Varies by: one row per value across the products'
	// files, each product's count the tooltip.
	e.open("/sensitivities/all")
	e.open(sensRoute("lapse_all", "", "lapse"))
	e.wait(`!!document.querySelector("` + add + ` .num")`)
	e.sensPick(add, "more:Varies by…")
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-by] button[data-value='dim:plan']:not(:disabled)")`)
	e.clickSel(".kmenu[data-menu=varies-by] button[data-value='dim:plan']")
	e.wait(`document.querySelector("` + add + ` [data-varied]").dataset.view === "expanded"`)
	var per string
	e.js(`document.querySelector("`+add+` [data-branch=SPDA5] [data-per-line]").title`, &per)
	if per != "fda 2 policies" {
		t.Errorf("a row's per-product tooltip: %q", per)
	}
	// Each row on Base; one typed, that row alone is written (QA 2).
	var src []string
	e.js(`[...document.querySelectorAll("`+add+` [data-branch] .num")].map((n) => n.dataset.source)`, &src)
	if strings.Join(src, ",") != "base,base" {
		t.Errorf("every product's rows: %v", src)
	}
	e.sensPick(add+" [data-branch=SPDA7]", "value")
	e.wait(`!!document.querySelector("` + add + ` [data-branch=SPDA7] .num input")`)
	e.typeIn(add+" [data-branch=SPDA7] .num input", "0.02")
	var ok bool
	e.js(saveClick, &ok)
	if got := sensKeys(t, all); !strings.Contains(got, "- {plan: SPDA7, value: 0.02}") || strings.Contains(got, "SPDA5") {
		t.Errorf("every product, one row typed: %s", got)
	}
	e.noErrors("SN2a QA 1")
}

// QA 2: on a sensitivity's page a column no attribute reads is greyed, not
// offered and refused; one an attribute reads is picked, and the in-force
// format is not written (P9).
func TestSN2aInforceUnreadGreyed(t *testing.T) {
	e, model := sn2aEnv(t)
	layout := filepath.Join(model, "inforce_layout.yaml")
	raw, _ := os.ReadFile(layout)
	raw = append(raw, []byte("\nattributes:\n  lapse_load: {column: pay_years}\n")...)
	os.WriteFile(layout, raw, 0o644)
	file := filepath.Join(model, "sens", "fda_lapse_fda.yaml")
	const add = "[id='field-lapse.additive']"
	e.open(sensRoute("lapse_fda", "fda", "lapse"))
	e.wait(`!!document.querySelector("` + add + ` .num[data-source=base]")`)
	e.clickSel(add + " .src")
	e.wait(`!!document.querySelector(".kmenu [data-sub=columns]")`)
	var cols map[string]string
	e.js(`Object.fromEntries([...document.querySelectorAll(".kflyout button")].map((b) => [b.querySelector(".kml").textContent, (b.disabled ? "greyed " : "") + ((b.querySelector("small") || {}).textContent || "")]))`, &cols)
	if cols["issue_age"] != "greyed not read yet" || cols["policy_count"] != "greyed not read yet" || strings.HasPrefix(cols["pay_years"], "greyed") {
		t.Errorf("the flyout's columns: %v", cols)
	}
	e.clickSel(".kmenu [data-sub=columns]")
	e.wait(`!!document.querySelector(".kflyout button[data-value='inforce:pay_years']:not(:disabled)")`)
	e.clickSel(".kflyout button[data-value='inforce:pay_years']")
	e.wait(`document.querySelector("` + add + ` .num").dataset.source === "inforce"`)
	var saved bool
	e.js(saveClick, &saved)
	if got := sensKeys(t, file); !strings.Contains(got, "lapse_load") {
		t.Errorf("the column pick: %s", got)
	}
	if now, _ := os.ReadFile(layout); string(now) != string(raw) {
		t.Errorf("a sensitivity wrote the in-force format:\n%s", now)
	}
	e.noErrors("SN2a unread columns")
}
