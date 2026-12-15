package subledger

import (
	"fmt"
	"strings"
)

// Outcome is what the statement actually says, as a word rather than a number,
// because the dangerous bug in a tool like this is a figure the reader
// interprets wrongly.
type Outcome string

const (
	// OutcomeNothingMeasured means no bill has been raised under the order at
	// all. It is deliberately not the same value as "nothing is due": to the
	// contractor standing at the site office those are completely different
	// statements, and a tool that renders the first as "₹0.00 due" has lied to
	// him.
	OutcomeNothingMeasured Outcome = "nothing-measured"
	// OutcomePayable means money is due to the contractor.
	OutcomePayable Outcome = "payable"
	// OutcomeRecovery means nothing is payable and the contractor is holding
	// more of the builder's money than his measured work covers.
	OutcomeRecovery Outcome = "recovery"
	// OutcomeNothingDue means the accounts come to nought right now, but
	// something is still open — retention held, or the order not closed.
	OutcomeNothingDue Outcome = "nothing-due"
	// OutcomeSettled means the order is closed, nothing is held, nothing is
	// outstanding and nothing is due. It is the only outcome that means the
	// account is finished with.
	OutcomeSettled Outcome = "settled"
)

// Label is the outcome in words for a heading.
func (o Outcome) Label() string {
	switch o {
	case OutcomeNothingMeasured:
		return "Nothing measured"
	case OutcomePayable:
		return "Payable to the contractor"
	case OutcomeRecovery:
		return "Recoverable from the contractor"
	case OutcomeNothingDue:
		return "Nothing due at this date"
	case OutcomeSettled:
		return "Settled"
	}
	return string(o)
}

// StatementLine is one line of the settlement statement. Every line carries
// the sequence numbers of the entries it was derived from, so any figure on
// the statement can be traced back to the lines that produced it — which is
// the only way a contractor can check a statement he did not write.
type StatementLine struct {
	Label  string `json:"label"`
	Amount Money  `json:"amount"`
	// Display is the amount formatted in the ledger's currency, so the
	// statement reads the same on screen, in print and in the CSV.
	Display string `json:"display"`
	// Role is how the line sits in the arithmetic: plus, less, subtotal, total
	// or memo. A memo line is information beside the statement, not part of
	// the sum.
	Role    string `json:"role"`
	Sources []int  `json:"sources"`
	Note    string `json:"note,omitempty"`
}

// ItemPosition is where one priced item of the work order stands.
type ItemPosition struct {
	Ref  string `json:"ref"`
	Desc string `json:"desc"`
	Unit Unit   `json:"unit"`
	// IssueRate is the rate the order was issued at and can never change.
	IssueRate Money `json:"issueRate"`
	// RateNow is the rate a measurement dated today would be taken at.
	RateNow Money `json:"rateNow"`
	// Revised is true when a revision has moved the rate since issue. The
	// measurements taken before it keep their own snapshotted rate.
	Revised bool `json:"revised"`
	// OrderedQty is nought on an item the order set no quantity for.
	OrderedQty  Qty  `json:"orderedQty"`
	MeasuredQty Qty  `json:"measuredQty"`
	Measured    bool `json:"measured"`
	// OverMeasured is true when more has been measured than was ordered.
	OverMeasured bool  `json:"overMeasured"`
	Earned       Money `json:"earned"`
	Retention    Money `json:"retention"`
	// Status is the item in words: nothing measured, part measured, fully
	// measured, over-measured, or an open item with no ordered quantity.
	Status string `json:"status"`
}

// Ordered reports whether the order set a quantity for this item at all.
func (i ItemPosition) Ordered() bool { return i.OrderedQty > 0 }

// RetentionEvent is one release or forfeiture, with the event it rested on.
type RetentionEvent struct {
	Seq      int    `json:"seq"`
	Kind     Kind   `json:"kind"`
	On       Date   `json:"on"`
	Amount   Money  `json:"amount"`
	Display  string `json:"display"`
	Event    string `json:"event"`
	Reversed bool   `json:"reversed"`
}

// RetentionPosition separates the three states money withheld from a bill can
// be in. Conflating them is the single most common way a retention account
// goes wrong: withheld money is the contractor's, owed to him later; forfeited
// money is not his and never will be; and held is what is left of the first
// after the other two.
type RetentionPosition struct {
	// Rate is the order's retention rate, fixed at issue.
	Rate int64 `json:"rate"`
	// RateDisplay is that rate as a percentage.
	RateDisplay string `json:"rateDisplay"`
	// Event is what the order said has to happen before it is released.
	Event      string           `json:"event"`
	Withheld   Money            `json:"withheld"`
	Released   Money            `json:"released"`
	Forfeited  Money            `json:"forfeited"`
	Held       Money            `json:"held"`
	HeldAsText string           `json:"heldAsText"`
	History    []RetentionEvent `json:"history"`
}

// AdvancePosition is the advance account, kept entirely apart from the work
// account. An advance is the builder's money in the contractor's pocket; it
// becomes a payment for work only when it is recovered against measured work,
// and until then it belongs in its own column.
type AdvancePosition struct {
	Advanced    Money `json:"advanced"`
	Recovered   Money `json:"recovered"`
	Outstanding Money `json:"outstanding"`
	// RecoverableNow is how much of the outstanding advance the measured work
	// on the ledger right now would cover.
	RecoverableNow Money `json:"recoverableNow"`
	// NotCoveredByWork is the rest: advance the contractor holds that no
	// measured work covers. On a final settlement this is money he owes back.
	NotCoveredByWork Money `json:"notCoveredByWork"`
}

// Settlement is the statement for one work order: what was advanced, what was
// earned, what was retained and what is due, each figure traceable to the
// lines it came from.
type Settlement struct {
	Builder  string     `json:"builder"`
	Site     string     `json:"site"`
	Currency Currency   `json:"currency"`
	AsOf     Date       `json:"asOf"`
	Order    WorkOrder  `json:"order"`
	Payee    Contractor `json:"payee"`

	Closed     bool   `json:"closed"`
	ClosedOn   Date   `json:"closedOn"`
	CloseEvent string `json:"closeEvent"`

	Accounts  Accounts          `json:"accounts"`
	Items     []ItemPosition    `json:"items"`
	Lines     []StatementLine   `json:"lines"`
	Retention RetentionPosition `json:"retention"`
	Advance   AdvancePosition   `json:"advance"`

	Outcome Outcome `json:"outcome"`
	// Headline is the one sentence the statement exists to say.
	Headline string `json:"headline"`
	// Narrative is the explanation under it, in whole sentences, because a
	// column of figures has never once settled an argument on a building site.
	Narrative []string `json:"narrative"`
	// Flags are the things that are not wrong but are not right either, each
	// stated loudly rather than left for the reader to notice.
	Flags []string `json:"flags"`

	// Draft is set whenever the statement rests on a figure nobody has
	// confirmed against the current rules. While it is set the statement is
	// stamped DRAFT and cannot be marked final.
	Draft        bool     `json:"draft"`
	DraftReasons []string `json:"draftReasons"`
	// Final means this account is finished with. FinalBlockers says what is
	// standing in the way when it is not.
	Final         bool     `json:"final"`
	FinalBlockers []string `json:"finalBlockers"`
}

// Settle builds the statement for one work order as at a given day.
func (r *Register) Settle(order string, asOf Date) (Settlement, error) {
	wo, ok := r.Order(order)
	if !ok {
		return Settlement{}, fmt.Errorf("no work order %s is on the ledger", NormaliseCode(order))
	}
	accounts, err := r.Accounts(wo.Number)
	if err != nil {
		return Settlement{}, err
	}
	currency := r.Settings.Currency
	payee, known := r.Contractor(wo.Contractor)
	if !known {
		// The order cannot be issued without the contractor, so this only
		// happens to a hand-edited file. Say so rather than printing a blank.
		payee = Contractor{Code: wo.Contractor, Name: "— not on the ledger; check the data file —"}
	}

	s := Settlement{
		Builder:       strings.TrimSpace(r.Settings.Builder),
		Site:          strings.TrimSpace(r.Settings.Site),
		Currency:      currency,
		AsOf:          asOf,
		Order:         wo,
		Payee:         payee,
		Accounts:      accounts,
		Items:         r.itemPositions(wo, asOf),
		Narrative:     []string{},
		Flags:         []string{},
		DraftReasons:  []string{},
		FinalBlockers: []string{},
	}
	if closed, by := r.Closed(wo.Number); closed {
		s.Closed, s.ClosedOn, s.CloseEvent = true, by.On, by.Event
	}

	s.Retention = r.retentionPosition(wo, accounts, currency)
	s.Advance = advancePosition(accounts)
	s.Lines = statementLines(r, wo, accounts, currency)
	s.narrate()
	s.stampDraft(r.Settings)
	return s, nil
}

func (r *Register) itemPositions(wo WorkOrder, asOf Date) []ItemPosition {
	out := make([]ItemPosition, 0, len(wo.Items))
	for _, item := range wo.Items {
		rateNow, _, from, _ := r.RateAt(wo.Number, item.Ref, asOf)
		measured := r.MeasuredQty(wo.Number, item.Ref)
		earned, _ := r.EarnedOnItem(wo.Number, item.Ref)
		retention, _ := ApplyRate(earned, wo.RetentionBps)

		pos := ItemPosition{
			Ref:         item.Ref,
			Desc:        item.Desc,
			Unit:        item.Unit,
			IssueRate:   item.Rate,
			RateNow:     rateNow,
			Revised:     from != 0,
			OrderedQty:  item.Qty,
			MeasuredQty: measured,
			Measured:    measured != 0,
			Earned:      earned,
			Retention:   retention,
		}
		switch {
		case !pos.Measured:
			pos.Status = "nothing measured"
		case !item.Ordered():
			pos.Status = fmt.Sprintf("%s measured; the order set no quantity for this item", measured)
		case measured > item.Qty:
			pos.OverMeasured = true
			pos.Status = fmt.Sprintf("%s measured against %s ordered — more than was ordered", measured, item.Qty)
		case measured == item.Qty:
			pos.Status = "fully measured"
		default:
			pos.Status = fmt.Sprintf("%s of %s measured", measured, item.Qty)
		}
		out = append(out, pos)
	}
	return out
}

func (r *Register) retentionPosition(wo WorkOrder, accounts Accounts, currency Currency) RetentionPosition {
	pos := RetentionPosition{
		Rate:        wo.RetentionBps,
		RateDisplay: FormatBasisPoints(wo.RetentionBps),
		Event:       wo.RetentionEvent,
		Withheld:    accounts.RetentionWithheld,
		Released:    accounts.RetentionReleased,
		Forfeited:   accounts.RetentionForfeited,
		Held:        accounts.RetentionHeld,
		History:     []RetentionEvent{},
	}
	for _, e := range r.EntriesFor(wo.Number) {
		if e.Kind != KindRetentionRelease && e.Kind != KindRetentionForfeit {
			continue
		}
		_, reversed := r.Reversed(e.Seq)
		pos.History = append(pos.History, RetentionEvent{
			Seq: e.Seq, Kind: e.Kind, On: e.On, Amount: e.Amount,
			Display: e.Amount.Format(currency), Event: e.Event, Reversed: reversed,
		})
	}
	switch {
	case wo.RetentionBps == 0:
		pos.HeldAsText = "no retention is withheld under this work order"
	case pos.Held > 0:
		pos.HeldAsText = fmt.Sprintf("%s is held, releasable on: %s", pos.Held.Format(currency), wo.RetentionEvent)
	case pos.Withheld == 0:
		pos.HeldAsText = fmt.Sprintf("%s retention applies to this order, but nothing has been measured for it to be withheld from", pos.RateDisplay)
	default:
		pos.HeldAsText = "nothing is held: all of it has been released or forfeited"
	}
	return pos
}

func advancePosition(a Accounts) AdvancePosition {
	pos := AdvancePosition{
		Advanced:    a.Advanced,
		Recovered:   a.Recovered,
		Outstanding: a.AdvanceOutstanding,
	}
	available := a.WorkAccount
	if available < 0 {
		available = 0
	}
	pos.RecoverableNow = pos.Outstanding
	if available < pos.RecoverableNow {
		pos.RecoverableNow = available
	}
	pos.NotCoveredByWork = pos.Outstanding - pos.RecoverableNow
	return pos
}

// statementLines lays the arithmetic out in the order a contractor reads it,
// each line naming the entries it came from.
func statementLines(r *Register, wo WorkOrder, a Accounts, currency Currency) []StatementLine {
	sources := map[Kind][]int{}
	for _, e := range r.EntriesFor(wo.Number) {
		sources[e.Kind] = append(sources[e.Kind], e.Seq)
	}
	line := func(label string, amount Money, role string, src []int, note string) StatementLine {
		if src == nil {
			src = []int{}
		}
		return StatementLine{
			Label: label, Amount: amount, Display: amount.Format(currency),
			Role: role, Sources: src, Note: note,
		}
	}

	measuredNote := "work measured and accepted, at the rate snapshotted onto each measurement"
	if !a.Measured {
		measuredNote = "nothing has been measured against this work order"
	}

	out := []StatementLine{
		line("Work measured", a.Earned, "plus", sources[KindMeasure], measuredNote),
		line("Retention withheld", a.RetentionWithheld, "less", sources[KindMeasure],
			fmt.Sprintf("%s of every bill under this order, fixed when it was issued", FormatBasisPoints(wo.RetentionBps))),
		line("Retention released", a.RetentionReleased, "plus", sources[KindRetentionRelease],
			"retention released on the event the order stated"),
		line("Certified for payment", a.Certified, "subtotal", nil,
			"what the measured work entitles the contractor to, after retention"),
		line("Deductions", a.Deducted, "less", sources[KindDeduct],
			"tax withheld, material issued, anything else agreed — each entry says what it is for"),
		line("Advance recovered", a.Recovered, "less", sources[KindRecover],
			"advance already in the contractor's hands, set against this work"),
		line("Paid against this order", a.Paid, "less", sources[KindPayment],
			"payments for work; advances are not payments and are not in this line"),
		line("Balance on the work account", a.WorkAccount, "subtotal", nil, ""),
		line("Advance outstanding", a.AdvanceOutstanding, "less", sources[KindAdvance],
			"advances paid, less what has been recovered — the builder's money still out"),
		line("Net position", a.Net, "total", nil,
			"the work account less the advance still outstanding"),
	}
	if a.RetentionForfeited != 0 {
		out = append(out, line("Retention forfeited", a.RetentionForfeited, "memo", sources[KindRetentionForfeit],
			"withheld and not released — this money will not be paid to the contractor"))
	}
	if a.RetentionHeld != 0 {
		out = append(out, line("Retention still held", a.RetentionHeld, "memo", nil,
			"not in the net position above; it falls due on the event the order stated"))
	}
	return out
}

// narrate turns the figures into the sentences the statement is actually for.
// It is the part of this tool that decides what the reader believes, so it
// says the awkward things out loud: that nothing has been measured, that a
// figure is a recovery and not a payment, that an order can be closed and
// still not settled.
func (s *Settlement) narrate() {
	a := s.Accounts
	c := s.Currency
	number := s.Order.Number

	switch {
	case !a.Measured:
		s.Outcome = OutcomeNothingMeasured
		s.Headline = fmt.Sprintf("Nothing has been measured against work order %s.", number)
		s.Narrative = append(s.Narrative,
			"No work has been measured under this order, so there is no earned figure to pay against. That is not the same as nothing being due: it means no bill has been raised yet.")
		if a.Advanced != 0 {
			s.Narrative = append(s.Narrative, fmt.Sprintf(
				"%s has been advanced and %s is still outstanding. With nothing measured, the whole of that outstanding advance is your money in the contractor's hands — not a payment for work.",
				a.Advanced.Format(c), a.AdvanceOutstanding.Format(c)))
		}
		if a.Paid != 0 {
			s.Flags = append(s.Flags, fmt.Sprintf(
				"%s has been paid against this order as a payment for work, although nothing has been measured. Either the measurement has not been written up, or the payment was an advance posted on the wrong line.",
				a.Paid.Format(c)))
		}
	case a.Net > 0:
		s.Outcome = OutcomePayable
		s.Headline = fmt.Sprintf("%s is due to the contractor on work order %s.", a.Net.Format(c), number)
		s.Narrative = append(s.Narrative, fmt.Sprintf(
			"%s of work has been measured. After %s of retention withheld, %s of deductions, %s of advance recovered and %s already paid, and after setting off %s of advance still outstanding, %s is due.",
			a.Earned.Format(c), a.RetentionWithheld.Format(c), a.Deducted.Format(c),
			a.Recovered.Format(c), a.Paid.Format(c), a.AdvanceOutstanding.Format(c), a.Net.Format(c)))
	case a.Net < 0:
		owed := -a.Net
		s.Outcome = OutcomeRecovery
		s.Headline = fmt.Sprintf("Nothing is payable on work order %s. %s is recoverable from the contractor.", number, owed.Format(c))
		s.Narrative = append(s.Narrative, fmt.Sprintf(
			"This is money owed to you, not a payment. %s was advanced against %s of measured work; %s of the advance has been recovered, which leaves %s outstanding and more than the measured work covers.",
			a.Advanced.Format(c), a.Earned.Format(c), a.Recovered.Format(c), a.AdvanceOutstanding.Format(c)))
		s.Narrative = append(s.Narrative,
			"Recover it against further measured work under a live order, or collect it. Do not post it as a payment: a recovery entered as a negative payment is how a contractor comes to be shown as having been paid money he never received.")
		if a.RetentionHeld > 0 {
			after := owed - a.RetentionHeld
			if after < 0 {
				after = 0
			}
			s.Narrative = append(s.Narrative, fmt.Sprintf(
				"%s of retention is still held. Releasing it on the stated event (%s) would bring the amount recoverable down to %s.",
				a.RetentionHeld.Format(c), s.Order.RetentionEvent, after.Format(c)))
		}
	default:
		if s.Closed && a.RetentionHeld == 0 && a.AdvanceOutstanding == 0 {
			s.Outcome = OutcomeSettled
			s.Headline = fmt.Sprintf("Work order %s is settled: closed, nothing held, nothing outstanding, nothing due.", number)
		} else {
			s.Outcome = OutcomeNothingDue
			s.Headline = fmt.Sprintf("Nothing is due on work order %s at %s.", number, s.AsOf)
			s.Narrative = append(s.Narrative, fmt.Sprintf(
				"%s of measured work has been fully accounted for. The account is square at this date, but it is not finished with.",
				a.Earned.Format(c)))
		}
	}

	if a.WorkAccount < 0 {
		s.Flags = append(s.Flags, fmt.Sprintf(
			"%s more has been paid, deducted or recovered against this order than the measured work supports. Check whether a measurement is missing or a payment went against the wrong order.",
			(-a.WorkAccount).Format(c)))
	}
	if s.Closed && a.RetentionHeld > 0 {
		s.Flags = append(s.Flags, fmt.Sprintf(
			"This work order was closed on %s, but %s of retention is still held. A closed order is not a settled one: the retention falls due on %s.",
			s.ClosedOn, a.RetentionHeld.Format(c), s.Order.RetentionEvent))
	}
	if a.RetentionForfeited > 0 {
		s.Flags = append(s.Flags, fmt.Sprintf(
			"%s of retention has been forfeited. That money was withheld from the contractor's bills and will not be paid to him; it is not part of anything due above.",
			a.RetentionForfeited.Format(c)))
	}
	for _, item := range s.Items {
		if item.OverMeasured {
			s.Flags = append(s.Flags, fmt.Sprintf(
				"Item %s has been measured beyond the quantity ordered (%s). A variation belongs in writing before it is paid for.",
				item.Ref, item.Status))
		}
		if item.Revised && item.Measured {
			s.Narrative = append(s.Narrative, fmt.Sprintf(
				"Item %s has been re-rated since issue: %s at issue, %s today. Every measurement already taken keeps the rate it was measured at, so the earned figure above has not moved.",
				item.Ref, item.IssueRate.Format(c), item.RateNow.Format(c)))
		}
		if !item.Measured && item.Ordered() {
			s.Narrative = append(s.Narrative, fmt.Sprintf(
				"Item %s (%s ordered) has nothing measured against it. It contributes nothing to the figures above because no work under it has been measured, not because it came to nought.",
				item.Ref, item.OrderedQty))
		}
	}

	if s.Order.Retains() && a.RetentionHeld > 0 && s.Outcome == OutcomePayable {
		s.Narrative = append(s.Narrative, fmt.Sprintf(
			"%s of retention is held back and is not in the figure above. It falls due on: %s.",
			a.RetentionHeld.Format(c), s.Order.RetentionEvent))
	}

	// Not closed, something held, something due: each is a reason this is not
	// a final settlement, and each is named rather than implied.
	if !s.Closed {
		s.FinalBlockers = append(s.FinalBlockers, "the work order has not been closed")
	}
	if a.RetentionHeld != 0 {
		s.FinalBlockers = append(s.FinalBlockers, fmt.Sprintf("%s of retention is still held", a.RetentionHeld.Format(c)))
	}
	if a.AdvanceOutstanding != 0 {
		s.FinalBlockers = append(s.FinalBlockers, fmt.Sprintf("%s of advance is still outstanding", a.AdvanceOutstanding.Format(c)))
	}
	if a.WorkAccount != 0 {
		s.FinalBlockers = append(s.FinalBlockers, fmt.Sprintf("%s is still on the work account", a.WorkAccount.Format(c)))
	}
	s.Final = len(s.FinalBlockers) == 0 && a.Measured
	if !a.Measured && len(s.FinalBlockers) == 0 {
		s.FinalBlockers = append(s.FinalBlockers, "nothing has been measured under this order")
	}
}

// stampDraft marks the statement as resting on a figure nobody has confirmed.
// The one figure in this tool that comes from outside it — the withholding
// rate and the threshold it bites at — is a setting, and an unconfirmed one
// blocks a final statement rather than earning a footnote.
func (s *Settlement) stampDraft(settings Settings) {
	if settings.Withholding.Unverified() {
		s.Draft = true
		s.DraftReasons = append(s.DraftReasons, fmt.Sprintf(
			"Withholding is switched on at %s, labelled %q, and has not been confirmed against the current rules. Confirm the rate and the threshold in settings, with a note of where they came from, before this statement is relied on.",
			FormatBasisPoints(settings.Withholding.BasisPoints),
			strings.TrimSpace(settings.Withholding.Label)))
		s.Final = false
		s.FinalBlockers = append(s.FinalBlockers, "the withholding rate has not been confirmed against current rules")
	}
}
