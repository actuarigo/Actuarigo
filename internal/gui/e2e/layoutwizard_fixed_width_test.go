//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/chromedp/chromedp"
)

func TestWizardFixedWidthCharacterBreaks(t *testing.T) {
	e := newEnv(t)
	const file = "fixed-width-unicode.txt"
	path := filepath.Join(e.td, file)
	// U+10400 occupies two JavaScript code units and the emoji are wider
	// than a monospace character. They each count as one ruler slot.
	data := "\ufeff😀😀😀😀😀0000𐐀fixed0001000000000099000000009850000.050002031-06-302\n" +
		"BOND000002fixed0000500000000050000000004950000.040002029-12-312" + strings.Repeat(" ", 2048) + "\n"
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	e.open("/assets/formats")
	e.wait(`!!document.getElementById("new-asset-format")`)
	e.js(`document.getElementById("new-asset-format").click()`, nil)
	e.dialogNext("What does the file hold?")
	e.wait(`!!document.querySelector("#step-1 button.primary")`)
	e.js(`document.querySelector("#step-1 button.primary").click()`, nil)
	e.pickSample(nil, file)
	e.wait(`!!document.querySelector("#w-fwgrid .fwline:not(.ruler) .fwcol")`)
	var aligned bool
	e.js(`(() => {
		const [ruler, mixed, plain] = document.querySelectorAll("#w-fwgrid .fwline");
		const right = ruler.getBoundingClientRect().right;
		return [mixed, plain].every(row => Math.abs(row.getBoundingClientRect().right - right) < 1) &&
			plain.querySelector(".fwcol").childElementCount === 0;
	})()`, &aligned)
	if !aligned {
		t.Fatal("ASCII text and padding must align with the ruler without per-character elements")
	}
	var pointer [2]float64
	e.js(`(() => {
		const column = document.querySelector("#w-fwgrid .fwline:not(.ruler) .fwcol");
		const walker = document.createTreeWalker(column, NodeFilter.SHOW_TEXT);
		let left = 5;
		for (let node; (node = walker.nextNode()); ) {
			const chars = Array.from(node.textContent);
			if (left > chars.length) { left -= chars.length; continue; }
			const end = chars.slice(0, left).join("").length;
			const range = new Range();
			range.setStart(node, end - chars[left - 1].length);
			range.setEnd(node, end);
			const r = range.getBoundingClientRect();
			return [r.right, r.top + r.height / 2];
		}
		throw new Error("the sample has fewer than five characters");
	})()`, &pointer)
	if err := chromedp.Run(e.ctx, chromedp.MouseClickXY(pointer[0], pointer[1])); err != nil {
		t.Fatal(err)
	}
	e.wait(`document.querySelector("#w-breaks")?.value === "5" &&
		document.querySelector("#w-fwgrid .fwline:not(.ruler) .fwcol").textContent === "😀😀😀😀😀"`)
	// Its breaks are positions: 10,15,25 is three of them (below), as no list
	// of amounts reads it (ACT-428).
	// A break that is not a whole number marks the box, and none is used
	// (12x was read as 12, the others left out).
	for _, text := range []string{"12x, 20", "0x10", "7.5"} {
		e.js(`(async () => { `+wizJS+` await type("#w-breaks", `+jsString(text)+`); return true; })()`, nil)
		e.wait(`document.querySelector("#w-breaks").value === ` + jsString(text) + ` && document.querySelector("#w-breaks").classList.contains("invalid") &&
			document.querySelector("#w-fwgrid .fwline:not(.ruler) .fwcol").textContent === "😀😀😀😀😀"`)
	}
	e.js(`(async () => { `+wizJS+`
		await type("#w-breaks", "10,15,25,35,45,52,62");
		await until(() => q("#w-fwgrid .fwline:not(.ruler) .fwcol:nth-child(3)")?.textContent === "0001000000", "character breaks");
		await click("[data-next='1']");
		await click("[data-next='2']");
		await click("#w-optional");
		for (const [index, field] of ["asset_id", "coupon_type", "par", "book_value", "market_value", "coupon_rate", "maturity_date", "frequency"].entries()) {
			await choose('[data-from="' + field + '"]', "col:" + index);
		}
		await click("[data-next='3']");
		await click("[data-next='4']");
		await click("[data-next='5']");
		await settled();
		await type("#w-name", "Fixed width Unicode");
		return true;
	})()`, nil)
	e.wait(`document.querySelector('#w-asset-summary [data-total="par"]')?.textContent.includes("1,500,000") && document.querySelector("[data-rejected]")?.textContent === "0 rejected"`)
	e.js(`document.getElementById("w-save").click()`, nil)
	e.wait(`location.hash.startsWith("#/assets/formats?layout=")`)
	saved := filepath.Join(e.td, "formats", "assets", "fixed_width_unicode.yaml")
	l, err := assets.LoadLayout(saved)
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	bonds, _, err := assets.ReadBondHoldings(f, l, nil)
	if err != nil || len(bonds) != 2 || bonds[0].ID != "😀😀😀😀😀0000𐐀" || bonds[0].Par != 1000000 || bonds[1].Par != 500000 {
		t.Fatalf("read through the saved character layout: %v, %+v", err, bonds)
	}
	e.noErrors("the fixed-width character wizard")
}
