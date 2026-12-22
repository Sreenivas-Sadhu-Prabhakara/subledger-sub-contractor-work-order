package subledger

import (
	"fmt"
	"sort"
	"strings"
)

// Register is the whole ledger: the contractors, the work orders issued to
// them, and every line posted under those orders.
//
// Three rules hold everywhere in this file and are the reason the tool is
// worth running at all.
//
//  1. Nothing is edited and nothing is deleted. A contractor is added, a work
//     order is issued, an entry is appended. A mistake is corrected by
//     appending a reversal that names the line it cancels and says why.
//  2. There is no stored balance. Every figure the tool shows — earned,
//     retained, advanced, recovered, due — is computed by replaying the
//     entries, every time it is asked for. A stored total is a second version
//     of the truth, and the two versions diverge on the day somebody fixes a
//     bug in one of them. TestNoStoredBalanceFieldAnywhere states this as a
//     fact about the serialised data so that adding one breaks the build.
//  3. What happened and when it was written down are different fields. On is
//     the day the work was measured or the cash changed hands; PostedOn is the
//     day the ledger heard about it.
type Register struct {
	Settings    Settings     `json:"settings"`
	Contractors []Contractor `json:"contractors"`
	Orders      []WorkOrder  `json:"orders"`
	Entries     []Entry      `json:"entries"`
}

// New starts an empty ledger with default settings.
func New() *Register {
	return &Register{
		Settings:    DefaultSettings(),
		Contractors: []Contractor{},
		Orders:      []WorkOrder{},
		Entries:     []Entry{},
	}
}

// Normalise repairs anything a hand-edited or older data file left out: nil
// slices, missing settings, codes in the wrong case, sequence numbers that
// were never assigned.
func (r *Register) Normalise() {
	if r.Contractors == nil {
		r.Contractors = []Contractor{}
	}
	if r.Orders == nil {
		r.Orders = []WorkOrder{}
	}
	if r.Entries == nil {
		r.Entries = []Entry{}
	}
	r.Settings.Normalise()
	for i := range r.Contractors {
		r.Contractors[i].Code = NormaliseCode(r.Contractors[i].Code)
	}
	for i := range r.Orders {
		r.Orders[i].Number = NormaliseCode(r.Orders[i].Number)
		r.Orders[i].Contractor = NormaliseCode(r.Orders[i].Contractor)
		if r.Orders[i].Seq == 0 {
			r.Orders[i].Seq = i + 1
		}
		for j := range r.Orders[i].Items {
			r.Orders[i].Items[j].Ref = NormaliseCode(r.Orders[i].Items[j].Ref)
		}
	}
	for i := range r.Entries {
		r.Entries[i].Order = NormaliseCode(r.Entries[i].Order)
		r.Entries[i].Item = NormaliseCode(r.Entries[i].Item)
		if r.Entries[i].Seq == 0 {
			r.Entries[i].Seq = i + 1
		}
	}
}

// ---------- contractors ----------

// Contractor finds a contractor by code.
func (r *Register) Contractor(code string) (Contractor, bool) {
	code = NormaliseCode(code)
	for _, c := range r.Contractors {
		if c.Code == code {
			return c, true
		}
	}
	return Contractor{}, false
}

// AddContractor puts a contractor on the ledger. A code already in use is
// refused rather than merged: two people behind one code is how a balance ends
// up belonging to nobody.
func (r *Register) AddContractor(in Contractor, today Date) (Contractor, error) {
	if err := in.validate(); err != nil {
		return Contractor{}, err
	}
	if _, exists := r.Contractor(in.Code); exists {
		return Contractor{}, fmt.Errorf("contractor %s is already on the ledger; a code is never reused", in.Code)
	}
	in.PostedOn = today
	r.Contractors = append(r.Contractors, in)
	return in, nil
}

// ---------- work orders ----------

// Order finds a work order by its number.
func (r *Register) Order(number string) (WorkOrder, bool) {
	number = NormaliseCode(number)
	for _, o := range r.Orders {
		if o.Number == number {
			return o, true
		}
	}
	return WorkOrder{}, false
}

// OrdersFor is every order issued to one contractor, oldest first.
func (r *Register) OrdersFor(contractor string) []WorkOrder {
	contractor = NormaliseCode(contractor)
	out := []WorkOrder{}
	for _, o := range r.Orders {
		if o.Contractor == contractor {
			out = append(out, o)
		}
	}
	return out
}

// Issue writes a work order into the ledger. It is the written record of a
// deal that was made out loud, and once issued it is never edited.
//
// A work order may be dated well before the day it is written in: a builder
// adopting this tool halfway through a job has orders already running, and
// refusing to record them would leave the money they govern outside the
// ledger. The gap is kept and shown, not hidden.
func (r *Register) Issue(in WorkOrder, today Date) (WorkOrder, error) {
	if err := in.validate(); err != nil {
		return WorkOrder{}, err
	}
	if _, exists := r.Order(in.Number); exists {
		return WorkOrder{}, fmt.Errorf("work order %s already exists; a work order is issued once and never re-issued. Issue a new number for revised work", in.Number)
	}
	if _, known := r.Contractor(in.Contractor); !known {
		return WorkOrder{}, fmt.Errorf("no contractor %s is on the ledger; add the contractor first", in.Contractor)
	}
	if in.IssuedOn.After(today) {
		return WorkOrder{}, fmt.Errorf("work order %s is dated %s, which is in the future", in.Number, in.IssuedOn)
	}
	in.Seq = len(r.Orders) + 1
	in.PostedOn = today
	r.Orders = append(r.Orders, in)
	return in, nil
}

// Closed reports whether the order has been closed, and the entry that closed
// it. A closure that has been reversed does not count, which is how an order
// closed by mistake is re-opened.
func (r *Register) Closed(order string) (bool, Entry) {
	order = NormaliseCode(order)
	reversed := r.reversedSeqs()
	var last Entry
	found := false
	for _, e := range r.Entries {
		if e.Order != order || e.Kind != KindClose || e.Correction() {
			continue
		}
		if _, undone := reversed[e.Seq]; undone {
			continue
		}
		last, found = e, true
	}
	return found, last
}

// RateAt is the rate in force for an item on a given day: the rate the order
// was issued at, unless a revision dated on or before that day has replaced
// it. It returns the rate, the unit, and the sequence number of the revision
// it came from — nought when the rate is still the one on the order.
//
// The day that matters is the day the work was done, not the day it was
// written up. Work measured in June is earned at June's rate even if the line
// goes in after a July revision.
func (r *Register) RateAt(order, item string, on Date) (Money, Unit, int, bool) {
	wo, ok := r.Order(order)
	if !ok {
		return 0, "", 0, false
	}
	line, ok := wo.Item(item)
	if !ok {
		return 0, "", 0, false
	}
	rate, from := line.Rate, 0
	reversed := r.reversedSeqs()
	for _, e := range r.revisions(order, item) {
		if _, undone := reversed[e.Seq]; undone {
			continue
		}
		if e.On.After(on) {
			continue
		}
		rate, from = e.Rate, e.Seq
	}
	return rate, line.Unit, from, true
}

// revisions are an item's rate revisions in the order they take effect:
// earliest effective date first, and for two revisions on the same day the one
// posted later wins, because it is the later decision.
func (r *Register) revisions(order, item string) []Entry {
	order, item = NormaliseCode(order), NormaliseCode(item)
	out := []Entry{}
	for _, e := range r.Entries {
		if e.Kind == KindReviseRate && e.Order == order && e.Item == item && !e.Correction() {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(a, b int) bool {
		if out[a].On.Before(out[b].On) {
			return true
		}
		if out[b].On.Before(out[a].On) {
			return false
		}
		return out[a].Seq < out[b].Seq
	})
	return out
}

// ---------- entries ----------

// EntryBySeq finds a line by its number.
func (r *Register) EntryBySeq(seq int) (Entry, bool) {
	for _, e := range r.Entries {
		if e.Seq == seq {
			return e, true
		}
	}
	return Entry{}, false
}

// EntriesFor is every line against one order, in the order they were posted.
func (r *Register) EntriesFor(order string) []Entry {
	order = NormaliseCode(order)
	out := []Entry{}
	for _, e := range r.Entries {
		if e.Order == order {
			out = append(out, e)
		}
	}
	return out
}

// reversedSeqs maps the sequence number of every reversed line to the line
// that reversed it.
func (r *Register) reversedSeqs() map[int]int {
	out := map[int]int{}
	for _, e := range r.Entries {
		if e.Correction() {
			out[e.Corrects] = e.Seq
		}
	}
	return out
}

// Reversed reports whether a line has been cancelled, and by which line.
func (r *Register) Reversed(seq int) (int, bool) {
	by, ok := r.reversedSeqs()[seq]
	return by, ok
}

// Append posts a line to the ledger.
//
// For a measurement it snapshots the rate in force on the day of the
// measurement, the item's unit and the order's retention rate onto the line,
// and computes the amount from the snapshot. The caller does not get to supply
// the amount of a measurement: the interface must never be able to post a bill
// whose total disagrees with its own rate and quantity.
func (r *Register) Append(in Entry, today Date) (Entry, error) {
	if err := in.validateShape(false); err != nil {
		return Entry{}, err
	}
	order, ok := r.Order(in.Order)
	if !ok {
		return Entry{}, fmt.Errorf("no work order %s is on the ledger; issue the order before posting anything under it", in.Order)
	}
	if in.On.Before(order.IssuedOn) {
		return Entry{}, fmt.Errorf("that line is dated %s, before work order %s was issued on %s", in.On, order.Number, order.IssuedOn)
	}
	if in.On.After(today) {
		return Entry{}, fmt.Errorf("that line is dated %s, which is in the future", in.On)
	}
	if lag := DaysBetween(in.On, today); lag > r.Settings.WriteUpDays {
		return Entry{}, fmt.Errorf("that line is dated %s, %d days back, and this ledger is written up within %d days. Widen the write-up window in settings if the site office really is that far behind, so the decision is recorded rather than assumed",
			in.On, lag, r.Settings.WriteUpDays)
	}

	if in.Kind.NeedsItem() {
		if _, onOrder := order.Item(in.Item); !onOrder {
			return Entry{}, fmt.Errorf("work order %s has no item %s. Work outside the order needs its own order, not a line against an item that was never priced", order.Number, in.Item)
		}
	}
	if closed, by := r.Closed(order.Number); closed {
		switch in.Kind {
		case KindMeasure, KindAdvance, KindReviseRate, KindClose:
			return Entry{}, fmt.Errorf("work order %s was closed on %s (%s). Retention may still be released and payments may still be made, but no more work may be measured, advanced against or re-rated. Reverse line %d to re-open it",
				order.Number, by.On, by.Event, by.Seq)
		}
	}

	if in.Kind == KindMeasure && !in.Correction() {
		rate, unit, _, found := r.RateAt(order.Number, in.Item, in.On)
		if !found {
			return Entry{}, fmt.Errorf("work order %s has no item %s", order.Number, in.Item)
		}
		amount, err := Extend(rate, in.Qty)
		if err != nil {
			return Entry{}, err
		}
		if amount <= 0 {
			return Entry{}, fmt.Errorf("that rate and quantity come to nothing once rounded to the whole %s", r.Settings.Currency.MinorName())
		}
		in.Rate, in.Unit, in.RetentionBps, in.Amount = rate, unit, order.RetentionBps, amount
	}
	if err := in.validateShape(true); err != nil {
		return Entry{}, err
	}

	in.Seq = r.nextSeq()
	in.PostedOn = today
	r.Entries = append(r.Entries, in)
	if err := r.checkInvariants(order.Number); err != nil {
		r.Entries = r.Entries[:len(r.Entries)-1]
		return Entry{}, err
	}
	return in, nil
}

func (r *Register) nextSeq() int {
	highest := 0
	for _, e := range r.Entries {
		if e.Seq > highest {
			highest = e.Seq
		}
	}
	return highest + 1
}

// Reverse cancels a line by appending its exact negation.
//
// The original stays in the ledger, untouched, with the correction beside it.
// A measurement's reversal carries the same snapshotted rate, unit and
// retention rate, so the retention withheld on the bill reverses with it and
// nothing is left stranded in the held balance.
func (r *Register) Reverse(seq int, reason string, today Date) (Entry, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return Entry{}, fmt.Errorf("say why the line is being reversed")
	}
	original, ok := r.EntryBySeq(seq)
	if !ok {
		return Entry{}, fmt.Errorf("there is no line %d in this ledger", seq)
	}
	if original.Correction() {
		return Entry{}, fmt.Errorf("line %d is itself a correction; post the right line rather than reversing a reversal", seq)
	}
	if by, already := r.Reversed(seq); already {
		return Entry{}, fmt.Errorf("line %d was already reversed by line %d", seq, by)
	}

	correction := Entry{
		Order:        original.Order,
		Kind:         original.Kind,
		On:           today,
		Note:         original.Note,
		Item:         original.Item,
		Qty:          -original.Qty,
		Rate:         original.Rate,
		Unit:         original.Unit,
		RetentionBps: original.RetentionBps,
		Amount:       -original.Amount,
		Event:        original.Event,
		Ref:          original.Ref,
		Corrects:     seq,
		Reason:       reason,
	}
	// A correction is dated the day it is made, not the day of the line it
	// cancels: it is a new fact about the record, and back-dating it would
	// hide when the mistake was noticed. The write-up window therefore never
	// stands in the way of a correction.
	if original.On.After(today) {
		correction.On = original.On
	}
	if err := correction.validateShape(true); err != nil {
		return Entry{}, err
	}
	correction.Seq = r.nextSeq()
	correction.PostedOn = today
	r.Entries = append(r.Entries, correction)
	if err := r.checkInvariants(original.Order); err != nil {
		r.Entries = r.Entries[:len(r.Entries)-1]
		return Entry{}, err
	}
	return correction, nil
}

// checkInvariants replays the order's balances and refuses anything that has
// driven one of them negative. One check in one place covers every kind and
// every reversal: a recovery larger than the advance outstanding, a retention
// release larger than the retention held, an advance reversed after it has
// been recovered, a measurement reversed after its retention has gone out.
//
// Each message says what to do instead, because the operator is a site clerk
// and "invariant violated" is not an instruction.
func (r *Register) checkInvariants(order string) error {
	accounts, err := r.Accounts(order)
	if err != nil {
		return err
	}
	switch {
	case accounts.AdvanceOutstanding < 0:
		return fmt.Errorf("that would recover %s more advance than is outstanding on work order %s. Recover only what was advanced, or reverse the advance itself",
			(-accounts.AdvanceOutstanding).Format(r.Settings.Currency), order)
	case accounts.RetentionHeld < 0:
		return fmt.Errorf("that would release or forfeit %s more retention than is held on work order %s. Reverse the release that has already gone out before reversing the bill it came from",
			(-accounts.RetentionHeld).Format(r.Settings.Currency), order)
	case accounts.Earned < 0 || accounts.RetentionWithheld < 0:
		return fmt.Errorf("that would leave work order %s with less than nothing measured against it", order)
	case accounts.Advanced < 0 || accounts.Recovered < 0 || accounts.Paid < 0 || accounts.Deducted < 0 ||
		accounts.RetentionReleased < 0 || accounts.RetentionForfeited < 0:
		return fmt.Errorf("that would leave one of work order %s's own totals below nothing; reverse the lines in the order they were posted", order)
	}
	return nil
}

// ---------- derived balances ----------

// Accounts is every balance for one work order, derived by replaying its
// entries. Nothing here is stored anywhere: call it again after a line is
// posted and the figures move, call it on a reloaded file and they are the
// same, because they are a function of the entries and of nothing else.
//
// The two accounts are kept apart deliberately. An advance is not a payment
// for work: it is the builder's money in the contractor's pocket, recoverable
// whether or not anything is ever measured. Mixing the two is how a settlement
// statement comes to show a figure that nobody can explain.
type Accounts struct {
	Order string `json:"order"`
	// MeasureLines is how many measurements stand against the order — not
	// counting ones that have been reversed. Nought means nothing has been
	// measured, which is a different thing from nothing being due.
	MeasureLines int  `json:"measureLines"`
	Measured     bool `json:"measured"`

	// The work account.
	Earned             Money `json:"earned"`
	RetentionWithheld  Money `json:"retentionWithheld"`
	RetentionReleased  Money `json:"retentionReleased"`
	RetentionForfeited Money `json:"retentionForfeited"`
	RetentionHeld      Money `json:"retentionHeld"`
	Certified          Money `json:"certified"`
	Deducted           Money `json:"deducted"`
	Paid               Money `json:"paid"`
	Recovered          Money `json:"recovered"`
	// WorkAccount is what is left on the work account: certified for payment,
	// less deductions, less advances recovered against it, less what has
	// already been paid.
	WorkAccount Money `json:"workAccount"`

	// The advance account.
	Advanced Money `json:"advanced"`
	// AdvanceOutstanding is advances paid less advances recovered: the
	// builder's money still in the contractor's hands.
	AdvanceOutstanding Money `json:"advanceOutstanding"`

	// Net is the two accounts brought together — the work account less the
	// advance still outstanding. Positive is payable to the contractor,
	// negative is recoverable from him, and the settlement statement says
	// which in words rather than showing a minus sign and leaving it there.
	Net Money `json:"net"`
}

// Accounts replays one work order.
func (r *Register) Accounts(order string) (Accounts, error) {
	order = NormaliseCode(order)
	out := Accounts{Order: order}
	reversed := r.reversedSeqs()

	add := func(target *Money, v Money) error {
		sum, err := AddMoney(*target, v)
		if err != nil {
			return err
		}
		*target = sum
		return nil
	}

	for _, e := range r.Entries {
		if e.Order != order {
			continue
		}
		if e.Kind == KindMeasure && !e.Correction() {
			if _, undone := reversed[e.Seq]; !undone {
				out.MeasureLines++
			}
		}
		var err error
		switch e.Kind {
		case KindMeasure:
			if err = add(&out.Earned, e.Amount); err != nil {
				return out, err
			}
			retention, retErr := e.Retention()
			if retErr != nil {
				return out, retErr
			}
			err = add(&out.RetentionWithheld, retention)
		case KindAdvance:
			err = add(&out.Advanced, e.Amount)
		case KindRecover:
			err = add(&out.Recovered, e.Amount)
		case KindPayment:
			err = add(&out.Paid, e.Amount)
		case KindDeduct:
			err = add(&out.Deducted, e.Amount)
		case KindRetentionRelease:
			err = add(&out.RetentionReleased, e.Amount)
		case KindRetentionForfeit:
			err = add(&out.RetentionForfeited, e.Amount)
		}
		if err != nil {
			return out, err
		}
	}

	out.Measured = out.MeasureLines > 0
	out.RetentionHeld = out.RetentionWithheld - out.RetentionReleased - out.RetentionForfeited
	out.Certified = out.Earned - out.RetentionWithheld + out.RetentionReleased
	out.WorkAccount = out.Certified - out.Deducted - out.Recovered - out.Paid
	out.AdvanceOutstanding = out.Advanced - out.Recovered
	out.Net = out.WorkAccount - out.AdvanceOutstanding
	return out, nil
}

// MeasuredQty is how much of one item has been measured, net of corrections.
func (r *Register) MeasuredQty(order, item string) Qty {
	order, item = NormaliseCode(order), NormaliseCode(item)
	var total Qty
	for _, e := range r.Entries {
		if e.Kind == KindMeasure && e.Order == order && e.Item == item {
			total += e.Qty
		}
	}
	return total
}

// EarnedOnItem is what one item has earned, net of corrections.
func (r *Register) EarnedOnItem(order, item string) (Money, error) {
	order, item = NormaliseCode(order), NormaliseCode(item)
	var total Money
	for _, e := range r.Entries {
		if e.Kind == KindMeasure && e.Order == order && e.Item == item {
			sum, err := AddMoney(total, e.Amount)
			if err != nil {
				return 0, err
			}
			total = sum
		}
	}
	return total, nil
}

// EarlierPayments is the payments already made to a contractor in a window,
// for pricing the next one: work measured and not yet paid out is left off,
// because that is what the next payment is for.
func (r *Register) EarlierPayments(contractor string, from, to Date) ([]Money, error) {
	out, unpaid, err := r.workByPayment(contractor, from, to)
	if unpaid {
		out = out[:len(out)-1]
	}
	return out, err
}

// workByPayment splits the work measured for a contractor, across all their
// orders within a window, into the payments it was paid out in: each is the work
// measured since the last payment to them that still stands. An advance given
// mostly ahead of the work starts a payment too, and the first measurement it
// does not mostly cover starts the next: otherwise work paid for month by month
// in advance would run together into one large payment. That is what withholding
// thresholds are tested against. A reversal comes off the payment its
// measurement was in. The second result says the last of them is not paid yet.
func (r *Register) workByPayment(contractor string, from, to Date) ([]Money, bool, error) {
	contractor = NormaliseCode(contractor)
	entries := append([]Entry{}, r.Entries...)
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].On.Before(entries[j].On) })
	out := []Money{}
	open, ahead := false, false // ahead: the open payment was made by an advance
	in := map[int]int{}         // line number to payment
	var balance Money           // owed to the contractor before the line
	for _, e := range entries {
		if order, ok := r.Order(e.Order); !ok || order.Contractor != contractor {
			continue
		}
		owed, moved := balance, Money(0)
		switch e.Kind {
		case KindMeasure:
			retention, err := e.Retention()
			if err != nil {
				return nil, false, err
			}
			moved = e.Amount - retention
		case KindRetentionRelease:
			moved = e.Amount
		case KindAdvance, KindPayment, KindDeduct:
			moved = -e.Amount
		}
		var err error
		if balance, err = AddMoney(balance, moved); err != nil {
			return nil, false, err
		}
		if !e.On.Within(from, to) {
			continue
		}
		if _, reversed := r.Reversed(e.Seq); e.Corrects == 0 && !reversed {
			switch {
			case e.Kind == KindPayment:
				open, ahead = false, false
			case e.Kind == KindAdvance && 2*owed < e.Amount:
				open, ahead = false, true
			case e.Kind == KindMeasure && ahead && owed <= 0 && -2*owed < e.Amount:
				open, ahead = false, false
			}
		}
		if e.Kind != KindMeasure {
			continue
		}
		at, known := in[e.Corrects]
		if !known {
			if !open {
				out, open = append(out, 0), true
			}
			at = len(out) - 1
		}
		in[e.Seq] = at
		if out[at], err = AddMoney(out[at], e.Amount); err != nil {
			return nil, false, err
		}
	}
	return out, open && !ahead, nil
}

// YearToDateGross is what has been certified to a contractor across all their
// orders within a window, which is what a withholding threshold is tested
// against. The window is the user's own: a financial year does not start on
// the same day in both markets this tool serves, and the tool asserts neither.
func (r *Register) YearToDateGross(contractor string, from, to Date) (Money, error) {
	contractor = NormaliseCode(contractor)
	var total Money
	for _, e := range r.Entries {
		if e.Kind != KindMeasure || !e.On.Within(from, to) {
			continue
		}
		order, ok := r.Order(e.Order)
		if !ok || order.Contractor != contractor {
			continue
		}
		sum, err := AddMoney(total, e.Amount)
		if err != nil {
			return 0, err
		}
		total = sum
	}
	return total, nil
}
