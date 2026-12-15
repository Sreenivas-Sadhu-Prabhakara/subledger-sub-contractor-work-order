package subledger

import (
	"fmt"
	"strings"
)

// Unit is what a work-order rate is quoted per. These are the units a petty
// contractor's rate is actually agreed in on an Indian or Philippine site.
type Unit string

const (
	// UnitCum is the cubic metre — concrete, earthwork, masonry in volume.
	UnitCum Unit = "cum"
	// UnitSqm is the square metre — plaster, tiling, shuttering, painting.
	UnitSqm Unit = "sqm"
	// UnitRm is the running metre — skirting, pipework, conduit, beading.
	UnitRm Unit = "rm"
	// UnitKg is the kilogram — reinforcement steel, fabrication.
	UnitKg Unit = "kg"
	// UnitTonne is the metric tonne, for steel quoted by weight.
	UnitTonne Unit = "tonne"
	// UnitNos is a count of things — fittings, doors, points.
	UnitNos Unit = "nos"
	// UnitDay is a day of labour, for work hired on daily wages.
	UnitDay Unit = "day"
	// UnitBag is a bag, for work priced per bag of cement consumed.
	UnitBag Unit = "bag"
	// UnitLumpSum is the whole job for one price. The quantity on a lump-sum
	// item is the fraction of it completed, so 0.4 of a lump sum is a part
	// measurement of a job priced as a whole.
	UnitLumpSum Unit = "lumpsum"
)

// AllUnits is every unit a rate can be quoted in, in the order they are shown.
func AllUnits() []Unit {
	return []Unit{UnitCum, UnitSqm, UnitRm, UnitKg, UnitTonne, UnitNos, UnitDay, UnitBag, UnitLumpSum}
}

// ParseUnit reads a unit. It has no default: a rate with no unit is the verbal
// agreement this tool exists to replace, so an empty unit is an error rather
// than a silent guess.
func ParseUnit(raw string) (Unit, error) {
	text := strings.ToLower(strings.TrimSpace(raw))
	switch text {
	case "cum", "m3", "cu.m", "cubic metre", "cubic meter":
		return UnitCum, nil
	case "sqm", "m2", "sq.m", "square metre", "square meter":
		return UnitSqm, nil
	case "rm", "m", "metre", "meter", "running metre":
		return UnitRm, nil
	case "kg", "kilo", "kilogram":
		return UnitKg, nil
	case "tonne", "mt", "ton", "tons":
		return UnitTonne, nil
	case "nos", "no", "nr", "each", "ea", "pcs", "piece":
		return UnitNos, nil
	case "day", "days", "daily":
		return UnitDay, nil
	case "bag", "bags":
		return UnitBag, nil
	case "lumpsum", "lump sum", "ls", "job":
		return UnitLumpSum, nil
	}
	return "", fmt.Errorf("%q is not a unit this tool knows: use cum, sqm, rm, kg, tonne, nos, day, bag or lumpsum", raw)
}

// Label is the unit written out, for a statement column.
func (u Unit) Label() string {
	switch u {
	case UnitCum:
		return "cubic metre (cum)"
	case UnitSqm:
		return "square metre (sqm)"
	case UnitRm:
		return "running metre (rm)"
	case UnitKg:
		return "kilogram (kg)"
	case UnitTonne:
		return "metric tonne"
	case UnitNos:
		return "number (nos)"
	case UnitDay:
		return "day"
	case UnitBag:
		return "bag"
	case UnitLumpSum:
		return "lump sum"
	}
	return string(u)
}

// Contractor is one petty or sub-contractor on the site.
//
// The tax identifier is optional and is held for one reason: whether a
// permanent account number or a taxpayer identification number was furnished
// changes the rate a payout is deducted at. It is never written to a log and
// never appears in the name of an export. Which rate it leads to is a
// different tool's question — see the README.
type Contractor struct {
	// Code is the short identifier every work order and entry refers to —
	// "SC-04", "STEEL-1". Assigned by the user and never reused.
	Code string `json:"code"`
	Name string `json:"name"`
	// Trade is what they do: steel, shuttering, plumbing, plastering.
	Trade string `json:"trade"`
	// TaxID is the PAN or TIN, if they gave one. Blank is a fact, not a gap.
	TaxID string `json:"taxId,omitempty"`
	Phone string `json:"phone,omitempty"`
	Note  string `json:"note,omitempty"`
	// PostedOn is the day the contractor was added to the ledger.
	PostedOn Date `json:"postedOn"`
}

// TaxIDOnFile reports whether an identifier was furnished at all, which is the
// fact the withholding rate turns on.
func (c Contractor) TaxIDOnFile() bool { return strings.TrimSpace(c.TaxID) != "" }

func (c *Contractor) validate() error {
	c.Code = NormaliseCode(c.Code)
	c.Name = strings.TrimSpace(c.Name)
	c.Trade = strings.TrimSpace(c.Trade)
	c.TaxID = strings.ToUpper(strings.TrimSpace(c.TaxID))
	c.Phone = strings.TrimSpace(c.Phone)
	c.Note = strings.TrimSpace(c.Note)
	if c.Code == "" {
		return fmt.Errorf("a contractor needs a short code: it is what every work order and every entry refers to")
	}
	if len(c.Code) > 24 {
		return fmt.Errorf("that contractor code is too long; keep it short enough to write on a measurement sheet")
	}
	if c.Name == "" {
		return fmt.Errorf("a contractor needs a name; a code on its own is not a record of who was paid")
	}
	if len(c.Name) > 160 || len(c.Trade) > 80 || len(c.Note) > 400 {
		return fmt.Errorf("that contractor's details are longer than this ledger will hold")
	}
	if len(c.TaxID) > 32 || len(c.Phone) > 32 {
		return fmt.Errorf("that identifier is longer than any PAN or TIN")
	}
	return nil
}

// Item is one priced line of a work order: a description, a unit, and the rate
// agreed for it.
//
// The rate is fixed when the order is issued and is never edited. That is the
// whole point of the tool — a verbal rate is one that can be remembered
// differently by two people a month later, and writing it down only helps if
// what was written down cannot afterwards be changed. A rate that has to move
// moves by a revision entry (KindReviseRate) which takes effect from its own
// date forward; every measurement already taken keeps the rate it was measured
// at, snapshotted onto the entry itself.
type Item struct {
	// Ref is the item's short reference within the order — "A", "1", "RCC".
	Ref  string `json:"ref"`
	Desc string `json:"desc"`
	Unit Unit   `json:"unit"`
	// Rate is minor units per whole unit, as agreed at issue: 185050 is
	// ₹1,850.50 the cubic metre.
	Rate Money `json:"rate"`
	// Qty is the quantity ordered, in thousandths. Nought means the order set
	// no quantity — a rate agreed for whatever gets done — which is a
	// different thing from an order for nothing, and the tool says so rather
	// than treating an open item as fully measured.
	Qty Qty `json:"qty,omitempty"`
}

// Ordered reports whether the item carries an ordered quantity at all.
func (i Item) Ordered() bool { return i.Qty > 0 }

func (i *Item) validate() error {
	i.Ref = NormaliseCode(i.Ref)
	i.Desc = strings.TrimSpace(i.Desc)
	if i.Ref == "" {
		return fmt.Errorf("every item of a work order needs a reference, so a measurement can name which item it is against")
	}
	if len(i.Ref) > 16 {
		return fmt.Errorf("item reference %q is too long; a letter or a number is enough", i.Ref)
	}
	if i.Desc == "" {
		return fmt.Errorf("item %s needs a description: a rate against nothing in words is the verbal agreement this tool replaces", i.Ref)
	}
	if len(i.Desc) > 400 {
		return fmt.Errorf("the description of item %s is longer than this ledger will hold", i.Ref)
	}
	unit, err := ParseUnit(string(i.Unit))
	if err != nil {
		return fmt.Errorf("item %s: %w", i.Ref, err)
	}
	i.Unit = unit
	if i.Rate <= 0 {
		return fmt.Errorf("item %s needs a rate of more than nothing; that rate is the written record of what was agreed", i.Ref)
	}
	if i.Rate > MaxRate {
		return fmt.Errorf("the rate on item %s is larger than this tool will hold; check where the decimal point went", i.Ref)
	}
	if i.Qty < 0 {
		return fmt.Errorf("the ordered quantity on item %s cannot be negative", i.Ref)
	}
	if i.Qty > MaxQty {
		return fmt.Errorf("the ordered quantity on item %s is larger than this tool will hold", i.Ref)
	}
	return nil
}

// WorkOrder is the written record of a deal that was made out loud.
//
// It is issued once and never edited and never deleted. Anything that happens
// to it afterwards — a rate revised, work measured, the order closed — is an
// entry in the ledger that refers back to it, so the order as issued stays
// readable alongside everything that was done under it.
type WorkOrder struct {
	// Seq is the order of issue in this ledger, assigned by the register.
	Seq int `json:"seq"`
	// Number is the builder's own work-order number, unique in the ledger.
	Number string `json:"number"`
	// Contractor is the code of the contractor it was issued to.
	Contractor string `json:"contractor"`
	// Scope is the work in the user's own words. Required: a work order with
	// rates and no scope is a price list, and the dispute is never about the
	// price alone.
	Scope string `json:"scope"`
	// IssuedOn is the day the order was given — the day the deal was struck,
	// which may be before it was written into this tool.
	IssuedOn Date `json:"issuedOn"`
	// PostedOn is the day it was written in here, set by the tool. The gap
	// between the two is shown rather than hidden.
	PostedOn Date `json:"postedOn"`
	// RetentionBps is the retention withheld from every bill under this order,
	// in basis points, fixed at issue. Nought means none is withheld.
	RetentionBps int64 `json:"retentionBps"`
	// RetentionEvent is what has to happen before the retention is released.
	// Required whenever retention is withheld: money held back without a
	// stated event for its release is money taken, not money retained.
	RetentionEvent string `json:"retentionEvent,omitempty"`
	Items          []Item `json:"items"`
	Note           string `json:"note,omitempty"`
}

// Item finds an item by its reference.
func (w WorkOrder) Item(ref string) (Item, bool) {
	ref = NormaliseCode(ref)
	for _, item := range w.Items {
		if item.Ref == ref {
			return item, true
		}
	}
	return Item{}, false
}

// Retains reports whether anything is withheld from bills under this order.
func (w WorkOrder) Retains() bool { return w.RetentionBps > 0 }

func (w *WorkOrder) validate() error {
	w.Number = NormaliseCode(w.Number)
	w.Contractor = NormaliseCode(w.Contractor)
	w.Scope = strings.TrimSpace(w.Scope)
	w.RetentionEvent = strings.TrimSpace(w.RetentionEvent)
	w.Note = strings.TrimSpace(w.Note)

	if w.Number == "" {
		return fmt.Errorf("a work order needs a number")
	}
	if len(w.Number) > 32 {
		return fmt.Errorf("that work-order number is too long")
	}
	if w.Contractor == "" {
		return fmt.Errorf("a work order is issued to a contractor; none was named")
	}
	if w.Scope == "" {
		return fmt.Errorf("say what the work is. A work order with rates and no scope is a price list, and the argument is never only about the price")
	}
	if len(w.Scope) > 2000 || len(w.Note) > 1000 {
		return fmt.Errorf("that scope or note is longer than this ledger will hold")
	}
	if w.IssuedOn.Zero() {
		return fmt.Errorf("a work order needs the day it was issued")
	}
	if w.RetentionBps < 0 || w.RetentionBps > MaxRetentionBps {
		return fmt.Errorf("retention must be between 0 and %s; %s is a mistyped figure",
			FormatBasisPoints(MaxRetentionBps), FormatBasisPoints(w.RetentionBps))
	}
	if w.RetentionBps > 0 && w.RetentionEvent == "" {
		return fmt.Errorf("say what has to happen before the retention is released — handover, the end of the defect liability period, a certificate. Money held back with no stated event for its release is money taken, not money retained")
	}
	if w.RetentionBps == 0 {
		w.RetentionEvent = ""
	}
	if len(w.RetentionEvent) > 400 {
		return fmt.Errorf("that release event is longer than this ledger will hold")
	}
	if len(w.Items) == 0 {
		return fmt.Errorf("a work order needs at least one priced item")
	}
	if len(w.Items) > 200 {
		return fmt.Errorf("a work order with more than 200 items belongs in more than one work order")
	}
	seen := map[string]bool{}
	for index := range w.Items {
		if err := w.Items[index].validate(); err != nil {
			return err
		}
		if seen[w.Items[index].Ref] {
			return fmt.Errorf("item reference %s appears twice in this work order", w.Items[index].Ref)
		}
		seen[w.Items[index].Ref] = true
	}
	return nil
}

// NormaliseCode puts a contractor code, a work-order number or an item
// reference into the one form it is stored and matched in: trimmed, upper
// case, inner runs of whitespace collapsed to a single hyphen.
//
// Codes get typed twice — once when the contractor is added and once on every
// entry — and "sc 04", "SC-04" and "sc-04" are the same contractor to the
// person typing them. A ledger that treats them as three contractors shows
// three balances, none of which is right.
func NormaliseCode(raw string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		switch {
		case r == ' ' || r == '\t' || r == '\n' || r == '_':
			space = true
		default:
			if space && b.Len() > 0 {
				b.WriteRune('-')
			}
			space = false
			b.WriteRune(r)
		}
	}
	return b.String()
}
