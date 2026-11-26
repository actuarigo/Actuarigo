package reserves

import (
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// TestProductFlagsReproduceLists checks the feature table's flags
// (projection/products.go) against the product lists reserves/ kept before
// OT1g, product by product: each accessor says what its list said, for
// every product type.
func TestProductFlagsReproduceLists(t *testing.T) {
	// The lists as they were when OT1g removed them.
	lists := []struct {
		name string
		old  []string
		flag func(string) bool
	}{
		{"tabularCostProducts", []string{projection.ProductTerm}, projection.ProductTakesTabularCost},
		{"xxxProducts", []string{projection.ProductTerm}, projection.ProductValuedByModel830},
		{"usStatULProducts", []string{projection.ProductUL, projection.ProductISWL, projection.ProductIUL}, projection.ProductStatUniversalLife}, // UC2a: ISWL is fixed premium universal life; UC2b: IUL on AG 36
		{"usStatLifeProducts", []string{projection.ProductPreneed, projection.ProductWholeLife, projection.ProductTerm, projection.ProductEndowment}, projection.ProductStatLife},
		{"vm20NPRProducts", []string{projection.ProductTerm, projection.ProductWholeLife, projection.ProductEndowment, projection.ProductUL, projection.ProductISWL, projection.ProductIUL}, func(p string) bool { return projection.ProductVM20Category(p) != "" }},
		{"usStatDeferred", nil, projection.ProductStatDeferred},
		{"no cash values (reserves.go, CheckLine)", []string{projection.ProductSPIA}, func(p string) bool { return !projection.ProductHasCashValues(p) }},
	}
	for _, l := range lists {
		for _, p := range append(slices.Clone(projection.ProductTypes), "", "no_such_product") {
			if got, want := l.flag(p), slices.Contains(l.old, p); got != want {
				t.Errorf("%s: product %q: the feature table says %v, the list said %v", l.name, p, got, want)
			}
		}
	}
	// The method registry stays in reserves/ (usStatMethods): the flags
	// agree with it.
	for _, p := range projection.ProductTypes {
		_, ul := usStatMethods[p].(usStatUL)
		_, iswl := usStatMethods[p].(usStatISWL) // UC2a: fixed premium universal life
		_, iul := usStatMethods[p].(usStatIUL)   // UC2b: Model 585 on AG 36
		if got := ul || iswl || iul; got != projection.ProductStatUniversalLife(p) {
			t.Errorf("product %s: usStatMethods values it by Model 585 (usStatUL, usStatISWL or usStatIUL) %v, the feature table says %v", p, got, projection.ProductStatUniversalLife(p))
		}
		if usStatMethods[p] != nil && projection.ProductStatDeferred(p) {
			t.Errorf("product %s has a us_stat method and is deferred in the feature table", p)
		}
	}
	// The category switch of parseVM20NPR (us_stat_vm20_npr.go): whole life
	// and endowment are All Other, UL is ULSG, term the Term category
	// (o.npr ""), every other product none.
	category := map[string]string{
		projection.ProductTerm:      projection.VM20Term,
		projection.ProductWholeLife: projection.VM20AllOther,
		projection.ProductEndowment: projection.VM20AllOther,
		projection.ProductUL:        projection.VM20ULSG,
		projection.ProductISWL:      projection.VM20AllOther, // UC2a
		projection.ProductIUL:       projection.VM20AllOther,
	}
	for _, p := range projection.ProductTypes {
		if got := projection.ProductVM20Category(p); got != category[p] {
			t.Errorf("product %s: VM-20 category %q, want %q", p, got, category[p])
		}
		// What parseVM20NPR sets on a band of the product, a refused
		// product's included.
		o := &usStatLifeOptions{method: methodVM20NPR}
		o.parseVM20NPR("k", p, map[string]any{})
		want := map[string]string{projection.VM20AllOther: nprAllOther, projection.VM20ULSG: nprULSG}[category[p]]
		if o.npr != want {
			t.Errorf("product %s: parseVM20NPR sets category %q, want %q", p, o.npr, want)
		}
	}
	// The refusals keep their words: the same products, the same messages.
	for p, want := range map[string]string{
		"no_such_product": "us_stat has no method for product no_such_product",
	} {
		if got := noUSStatMethod(p).Error(); got != want {
			t.Errorf("noUSStatMethod(%s): %q, want %q", p, got, want)
		}
	}
	// CheckLine: the account_value message's hand-typed list names exactly
	// the products with an account value, and cash_value refuses spia.
	withAV := []string{projection.ProductFDA, projection.ProductFIA, projection.ProductUL, projection.ProductISWL, projection.ProductIUL}
	noCV := []string{projection.ProductSPIA}
	for _, p := range projection.ProductTypes {
		if got, want := projection.ProductTakesAccountValue(p), slices.Contains(withAV, p); got != want {
			t.Errorf("product %s: takes an account value %v, the account_value message's list says %v", p, got, want)
		}
		for _, method := range []string{"account_value", "cash_value"} {
			var want string
			switch {
			case method == "account_value" && !slices.Contains(withAV, p):
				want = "r.yaml: method account_value is for products fda, fia, ul, iswl and iul, which have an account value; product " + p + " has none"
			case method == "cash_value" && slices.Contains(noCV, p):
				want = "r.yaml: method cash_value needs cash values, which product spia does not have"
			}
			var got string
			if err := (&Basis{Method: method, SourceFile: "r.yaml"}).CheckLine(p, true); err != nil {
				got = err.Error()
			}
			if got != want {
				t.Errorf("CheckLine(%s) on method %s: %q, want %q", p, method, got, want)
			}
		}
	}
}
