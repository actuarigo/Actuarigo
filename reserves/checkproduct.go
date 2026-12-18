package reserves

import "github.com/actuarigo/actuarigo/projection"

// CheckProduct is CheckLine asked before the method's basis is built, for a
// page offering a product's reserve methods: each method but us_stat is
// built with no keys and asked CheckLine; us_stat, whose bands are read
// from a settings file not yet named, only whether it has a method for
// the product (CheckLine on a built us_stat basis also asks its bands).
// cashValues is CheckLine's.
func CheckProduct(method, product string, cashValues bool) error {
	if method == "us_stat" {
		if usStatMethods[product] == nil {
			return noUSStatMethod(product)
		}
		return nil
	}
	b, err := New(projection.ReserveSetting{Method: method}, false)
	if err != nil {
		return err
	}
	return b.CheckLine(product, cashValues)
}
