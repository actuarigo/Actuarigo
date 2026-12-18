package gui

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reserves"
)

// The product's reserve method (PJ2b): the methods a product's Valuation
// settings offer and its legacy US statutory settings file, asked of the
// server so the page keeps no list of its own (web/pages/product.js
// reserveRows).

// reserveChoice is an entry of the Reserve method dropdown: its value (""
// for None), its label and its small print.
type reserveChoice struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Small string `json:"small,omitempty"`
}

// reserveChoices are the dropdown's entries in its order, every one: the
// page shows those the product can use (reserveOffers).
var reserveChoices = []reserveChoice{
	{Value: "", Label: "None", Small: "No reserve is calculated"},
	{Value: "pv_cash_flows", Label: "Present value of cash flows", Small: "At the product's discount rate (Modeling)"},
	{Value: "account_value", Label: "Account value"},
	{Value: "cash_value", Label: "Cash value"},
	{Value: "us_stat", Label: "Legacy US statutory", Small: "Unvetted"},
}

// statutoryFile is the Settings file row: the file's name, the page's red
// line when it cannot be found or read, and the program's refusal (a
// muted line under the row) when it reads but is not understood.
type statutoryFile struct {
	Name  string `json:"name,omitempty"`
	Error string `json:"error,omitempty"`
	Note  string `json:"note,omitempty"`
}

// productReserveResp is GET /api/product/reserve's answer.
type productReserveResp struct {
	// Methods are the entries the product can use, in order, None first.
	Methods []reserveChoice `json:"methods"`
	// Refused are the methods the product cannot use, each with why in the
	// page's words as its small print: the row's while the model's file
	// holds it.
	Refused []reserveChoice `json:"refused"`
	// Legacy is whether the legacy US statutory chapter has a method for
	// the product (the Legacy US statutory reserve group is shown).
	Legacy    bool           `json:"legacy"`
	Statutory *statutoryFile `json:"statutory,omitempty"`
}

func (s *Server) productReserveRoutes() {
	s.mux.HandleFunc("GET /api/product/reserve", handle(s.productReserve))
}

// productReserve answers for the model's line ?line=, with its settings
// file the one ?statutory_basis= names when ?picked=1 (a file picked on
// the page and not saved yet; none when blank), else the line's.
func (s *Server) productReserve(r *http.Request) (any, error) {
	q := r.URL.Query()
	model := s.modelPath()
	if model == "" {
		return nil, notFound(errors.New("no model is open"))
	}
	lines, err := s.parsed.projectionLines(model)
	if err != nil {
		return nil, err
	}
	var line *lineForm
	for i := range lines {
		if lines[i].Name == q.Get("line") {
			line = &lines[i]
		}
	}
	if line == nil {
		return nil, notFound(fmt.Errorf("the model has no product %s", q.Get("line")))
	}
	dir := filepath.Dir(model)
	statPath := line.StatutoryBasis
	if q.Get("picked") == "1" {
		statPath = q.Get("statutory_basis")
	}
	var stat *reserves.Basis
	var file *statutoryFile
	if statPath = strings.TrimSpace(statPath); statPath != "" {
		stat, file = s.statutorySettings(resolve(dir, statPath))
	}
	methods, refused := reserveOffers(line.Product, s.lineCashValues(dir, line), stat)
	return productReserveResp{Methods: methods, Refused: refused, Legacy: reserves.CheckProduct("us_stat", line.Product, false) == nil, Statutory: file}, nil
}

// statutorySettings reads a legacy US statutory settings file: its basis
// when it loads; its row's words either way.
func (s *Server) statutorySettings(path string) (*reserves.Basis, *statutoryFile) {
	file := &statutoryFile{Name: filepath.Base(path)}
	if _, err := disk.Read(path); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			file.Error = "The Legacy US statutory settings file " + file.Name + " cannot be found."
		} else {
			file.Error = "The Legacy US statutory settings file " + file.Name + " cannot be read."
		}
		return nil, file
	}
	b, err := reserves.NewStatutory(path, false)
	if err != nil {
		file.Note = uiMessage(err).Text
		return nil, file
	}
	return b, file
}

// lineCashValues is whether a line has cash values, as the run asks
// (runner's checkLineBasis): a product with an account value, a
// nonforfeiture basis (the line's own, else the current projection's run
// file's), or cash values in its assumptions.
func (s *Server) lineCashValues(dir string, line *lineForm) bool {
	if projection.ProductTakesAccountValue(line.Product) {
		return true
	}
	given := func(p string) bool { p = strings.TrimSpace(p); return p != "" && p != "none" }
	if given(line.Nonforfeiture) {
		return true
	}
	if s.prefs.RunFile != "" {
		if rf, err := runner.LoadRunFile(s.prefs.RunFile); err == nil && given(rf.Nonforfeiture) {
			return true
		}
	}
	if line.Assumptions == "" {
		return false
	}
	b, err := s.parsed.basisWith(resolve(dir, line.Assumptions), "", assumptions.LoadOptions{})
	return err == nil && b != nil && len(b.CashValues.Values()) > 0
}

// reserveOffers are the dropdown's entries a product can use, each method
// asked its CheckLine (reserves.CheckProduct; us_stat, with a settings
// file that loads, asked its basis's CheckLine, its bands included), and
// the others, each with why it is refused.
func reserveOffers(product string, cashValues bool, stat *reserves.Basis) (out, refused []reserveChoice) {
	for _, c := range reserveChoices {
		var err error
		switch {
		case c.Value == "":
		case c.Value == "us_stat" && stat != nil:
			err = stat.CheckLine(product, cashValues)
		default:
			err = reserves.CheckProduct(c.Value, product, cashValues)
		}
		if err != nil {
			refused = append(refused, reserveChoice{Value: c.Value, Label: c.Label, Small: refusalWords(c.Value, product, err)})
			continue
		}
		out = append(out, c)
	}
	return out, refused
}

// refusalWords is why a product cannot use a method, in the page's words.
func refusalWords(method, product string, err error) string {
	switch method {
	case "account_value":
		return "Account value is for products with an account value; this product has none."
	case "cash_value":
		if !projection.ProductHasCashValues(product) {
			return "Cash value needs cash values, which this product does not have."
		}
		return "Cash value needs cash values: this product has no nonforfeiture basis and its assumptions give none."
	case "us_stat":
		if reserves.CheckProduct(method, product, false) != nil {
			return "Legacy US statutory has no method for this product."
		}
		return uiMessage(err).Text
	}
	return uiMessage(err).Text
}
