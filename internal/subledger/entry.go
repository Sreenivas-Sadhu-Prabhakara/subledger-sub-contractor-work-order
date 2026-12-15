package subledger

import (
	"fmt"
	"strings"
)

// Kind is what an entry records. The sign an entry has against every balance
// is fixed by its kind and is never typed in: an amount in this ledger is
// always a positive number of paise or centavos, and whether it is money
// earned, money advanced, money recovered or money withheld is decided by
// which line it went on.
//
// The one exception is a correction, which carries the exact negation of the
// entry it reverses — see Register.Reverse.
type Kind string

const (
	// KindMeasure is work measured and accepted against an item of a work
	// order. Its amount is the snapshotted rate times the measured quantity,
	// frozen at the moment it is posted. This is the only kind that increases
	// what the contractor has earned.
	KindMeasure Kind = "measure"
	// KindAdvance is cash handed over before the work is measured. It is not a
	// payment for work and it never touches the earned balance; it sits in its
	// own account until it is recovered.
	KindAdvance Kind = "advance"
	// KindRecover is an advance recovered against measured work. It reduces
	// the advance outstanding and reduces what is due, because the contractor
	// already has that money.
	KindRecover Kind = "recover"
	// KindPayment is money actually paid against measured work — a bill
	// payment, not an advance.
	KindPayment Kind = "payment"
	// KindDeduct is anything else taken off what is due: tax withheld at
	// source, material issued from the builder's store, damage agreed. Every
	// deduction must say what it is for.
	KindDeduct Kind = "deduct"
	// KindRetentionRelease is retention released on the event the work order
	// stated. It adds to what is due.
	KindRetentionRelease Kind = "retain-release"
	// KindRetentionForfeit is retention the contractor will not receive —
	// defects not rectified, work redone by somebody else at the builder's
	// cost. It leaves the held balance and never becomes payable, which is
	// exactly why it is a separate kind from a release.
	KindRetentionForfeit Kind = "retain-forfeit"
	// KindReviseRate changes an item's rate from its own date forward. It
	// carries no amount. Measurements already posted keep the rate they were
	// measured at.
	KindReviseRate Kind = "revise-rate"
	// KindClose closes a work order: no more work may be measured under it.
	// Retention outlives the closure, which is the usual reason a closed order
	// is not a settled one.
	KindClose Kind = "close"
)

// AllKinds is every kind, in the order they are shown.
func AllKinds() []Kind {
	return []Kind{
		KindMeasure, KindAdvance, KindRecover, KindPayment, KindDeduct,
		KindRetentionRelease, KindRetentionForfeit, KindReviseRate, KindClose,
	}
}

// ParseKind reads a kind from the interface or a CSV column. An unknown kind
// is an error and never a default, because a mistyped kind silently treated as
// a payment would misstate every balance after it.
func ParseKind(raw string) (Kind, error) {
	text := strings.ToLower(strings.TrimSpace(raw))
	for _, k := range AllKinds() {
		if text == string(k) {
			return k, nil
		}
	}
	return "", fmt.Errorf("%q is not a kind of entry: use measure, advance, recover, payment, deduct, retain-release, retain-forfeit, revise-rate or close", raw)
}

// Label is the kind in words, for a statement line or a dropdown.
func (k Kind) Label() string {
	switch k {
	case KindMeasure:
		return "Work measured"
	case KindAdvance:
		return "Advance paid"
	case KindRecover:
		return "Advance recovered"
	case KindPayment:
		return "Payment made"
	case KindDeduct:
		return "Deduction"
	case KindRetentionRelease:
		return "Retention released"
	case KindRetentionForfeit:
		return "Retention forfeited"
	case KindReviseRate:
		return "Rate revised"
	case KindClose:
		return "Work order closed"
	}
	return string(k)
}

// NeedsAmount reports whether the kind carries money. A rate revision and a
// closure do not.
func (k Kind) NeedsAmount() bool { return k != KindReviseRate && k != KindClose }

// NeedsItem reports whether the kind is against one item of the work order
// rather than against the order as a whole.
func (k Kind) NeedsItem() bool { return k == KindMeasure || k == KindReviseRate }

// NeedsEvent reports whether the kind must name the event it rests on. A
// retention release, a forfeiture and a closure all must: each is the moment
// money changes character, and "released" with no stated reason is the defect
// this tool is built against.
func (k Kind) NeedsEvent() bool {
	return k == KindRetentionRelease || k == KindRetentionForfeit || k == KindClose
}

// Entry is one line of the ledger. It is written once and never changed.
//
// Nothing in this struct is edited after it is appended. A mistake is
// corrected by appending a reversal that points back at the line it cancels
// and then appending the right line, so the ledger shows what was recorded,
// when, and what it was changed to — which is the only thing that makes it
// worth anything when a contractor who was paid in cash on a verbal rate asks
// six months later what he was paid for.
type Entry struct {
	// Seq is the line number: 1, 2, 3, assigned by the register, never reused
	// and never renumbered, so a reference to line 41 means the same thing for
	// as long as the file exists.
	Seq int `json:"seq"`
	// Order is the work-order number the line belongs to. Every entry belongs
	// to one: an advance handed over against no written order is the problem
	// this tool exists to end, and a settlement statement is only complete
	// because nothing can sit outside the order it relates to.
	Order string `json:"order"`
	Kind  Kind   `json:"kind"`
	// On is the day the thing happened: the day the work was measured, the day
	// the cash was handed over, the day the retention fell due.
	On Date `json:"on"`
	// PostedOn is the day the ledger received the line, set by the tool and
	// never by the person typing. The gap between the two is the write-up lag,
	// and it is shown rather than hidden.
	PostedOn Date   `json:"postedOn"`
	Note     string `json:"note,omitempty"`

	// Item is the work-order item reference, for a measurement or a revision.
	Item string `json:"item,omitempty"`
	// Qty is the measured quantity in thousandths of a unit.
	Qty Qty `json:"qty,omitempty"`
	// Rate is the snapshot: for a measurement, the item's rate as it stood on
	// the day the work was measured; for a revision, the new rate from that
	// day forward. Snapshotting is the point — a rate revised in July cannot
	// reach back and rewrite what was earned in May, because May's line holds
	// May's rate and the amount computed from it.
	Rate Money `json:"rate,omitempty"`
	// Unit is the snapshot of the item's unit, so a statement line reads
	// correctly without having to go back to the order.
	Unit Unit `json:"unit,omitempty"`
	// RetentionBps is the snapshot of the work order's retention rate on the
	// day of the measurement. The retention withheld on this bill is derived
	// from it and from the amount, never stored.
	RetentionBps int64 `json:"retentionBps,omitempty"`

	// Amount is the line's value in minor units. For a measurement it is the
	// frozen result of the snapshotted rate times the measured quantity, as
	// computed on the day it was posted. For a correction it is the exact
	// negation of the line being reversed.
	Amount Money `json:"amount,omitempty"`

	// Event is what the line rests on: the event that released the retention,
	// the defect that forfeited it, the completion that closed the order.
	Event string `json:"event,omitempty"`
	// Ref is a payment reference or receipt note — a cheque number, a UPI or
	// GCash reference, "signed in the cash book". Free text, because what a
	// petty contractor signs for is not a structured field.
	Ref string `json:"ref,omitempty"`

	// Corrects is the Seq of the line this entry reverses, nought for an
	// ordinary line.
	Corrects int `json:"corrects,omitempty"`
	// Reason is why: required on a correction and on a rate revision, because
	// both are moments where the record changes and an unexplained change to a
	// record of money owed is worse than no record.
	Reason string `json:"reason,omitempty"`
}

// Correction reports whether the entry reverses an earlier line.
func (e Entry) Correction() bool { return e.Corrects != 0 }

// Retention is what was withheld on this line, derived from the snapshotted
// retention rate and the line's own amount. It is nought for every kind but a
// measurement.
//
// Because ApplyRate rounds half away from zero, which is symmetric, the
// retention derived from a reversal is the exact negation of the retention
// derived from the measurement it cancels: reversing a bill cannot leave a
// paisa of retention stranded in the held balance.
func (e Entry) Retention() (Money, error) {
	if e.Kind != KindMeasure || e.RetentionBps == 0 {
		return 0, nil
	}
	return ApplyRate(e.Amount, e.RetentionBps)
}

// WriteUpLag is how many days passed between the event and the line going in.
func (e Entry) WriteUpLag() int { return DaysBetween(e.On, e.PostedOn) }

func (e *Entry) trim() {
	e.Order = NormaliseCode(e.Order)
	e.Item = NormaliseCode(e.Item)
	e.Note = strings.TrimSpace(e.Note)
	e.Event = strings.TrimSpace(e.Event)
	e.Ref = strings.TrimSpace(e.Ref)
	e.Reason = strings.TrimSpace(e.Reason)
}

// validateShape checks everything about an entry that can be judged without
// looking at the rest of the ledger: the fields its kind needs and the fields
// its kind must not carry.
//
// snapshotted says whether the register has already stamped the rate, the unit
// and the retention rate onto a measurement. Append validates twice — once on
// what the caller sent, to reject a nonsense quantity before any lookup, and
// once after the snapshot, to check what is actually about to be stored.
//
// The checks that need the ledger — that the order exists, that the item is on
// it, that there is enough retention held to release, that the order is not
// already closed — live on the Register, because only it can see them.
func (e *Entry) validateShape(snapshotted bool) error {
	e.trim()
	if e.Order == "" {
		return fmt.Errorf("every line belongs to a work order; none was named")
	}
	kind, err := ParseKind(string(e.Kind))
	if err != nil {
		return err
	}
	e.Kind = kind
	if e.On.Zero() {
		return fmt.Errorf("a line needs the date the thing happened")
	}
	if len(e.Note) > 600 || len(e.Event) > 400 || len(e.Reason) > 600 || len(e.Ref) > 120 {
		return fmt.Errorf("that note is longer than this ledger will hold")
	}

	if !kind.NeedsItem() {
		e.Item, e.Qty, e.Unit, e.RetentionBps = "", 0, "", 0
		if kind != KindReviseRate {
			e.Rate = 0
		}
	}
	if !kind.NeedsEvent() {
		e.Event = ""
	}
	if kind != KindPayment && kind != KindAdvance && kind != KindRecover {
		e.Ref = ""
	}

	switch kind {
	case KindMeasure:
		if e.Item == "" {
			return fmt.Errorf("a measurement must say which item of the work order it is against")
		}
		if e.Qty <= 0 && !e.Correction() {
			return fmt.Errorf("a measured quantity must be more than nothing; nothing measured is recorded by not measuring, not by measuring nought")
		}
		if e.Qty > MaxQty {
			return fmt.Errorf("that quantity is larger than this tool will hold")
		}
		if snapshotted {
			if e.Rate <= 0 {
				return fmt.Errorf("a measurement carries the rate it was measured at; none was snapshotted")
			}
			if e.RetentionBps < 0 || e.RetentionBps > MaxRetentionBps {
				return fmt.Errorf("the retention snapshotted onto this measurement is not a rate this tool will apply")
			}
		}
	case KindReviseRate:
		if e.Item == "" {
			return fmt.Errorf("a rate revision must say which item it changes")
		}
		if e.Rate <= 0 {
			return fmt.Errorf("a revised rate must be more than nothing")
		}
		if e.Rate > MaxRate {
			return fmt.Errorf("that revised rate is larger than this tool will hold; check where the decimal point went")
		}
		if e.Reason == "" {
			return fmt.Errorf("say why the rate changed. A rate that moves without a recorded reason is the verbal agreement again")
		}
		e.Amount = 0
	case KindClose:
		if e.Event == "" {
			return fmt.Errorf("say what closes the order — the work finished, the contractor left, the scope was taken off him")
		}
		e.Amount = 0
	case KindDeduct:
		if e.Note == "" {
			return fmt.Errorf("a deduction must say what it is for. An unexplained deduction from a petty contractor's bill is not a record anybody can stand behind")
		}
	case KindRetentionRelease, KindRetentionForfeit:
		if e.Event == "" {
			return fmt.Errorf("say what event %s rests on; the work order named one when the retention was agreed", strings.ToLower(kind.Label()))
		}
	}

	if kind == KindMeasure && !snapshotted && !e.Correction() {
		// The amount of a measurement is the register's to compute from the
		// snapshotted rate, so whatever the caller sent is ignored here and
		// overwritten there.
		e.Amount = 0
	}
	if kind.NeedsAmount() && !(kind == KindMeasure && !snapshotted) {
		if e.Correction() {
			if e.Amount == 0 {
				return fmt.Errorf("a correction carries the exact negation of the line it cancels; this one carries nothing")
			}
		} else if e.Amount <= 0 {
			return fmt.Errorf("an amount must be more than nothing; the kind of line decides whether it is earned, advanced, recovered or withheld, so it is never typed as a negative")
		}
	}
	if e.Amount > MaxLineAmount || e.Amount < -MaxLineAmount {
		return fmt.Errorf("%s is larger than any single line this ledger will hold; check where the decimal point went", e.Amount)
	}
	if e.Correction() && e.Reason == "" {
		return fmt.Errorf("a correction must say why; an unexplained change to a record of money owed is worse than no record")
	}
	return nil
}
