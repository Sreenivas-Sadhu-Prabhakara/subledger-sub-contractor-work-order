package subledger

import (
	"strings"
	"testing"
)

// Retention is where a sub-contractor ledger goes wrong, so it is modelled as
// three separate things and tested as three separate things: money withheld
// from a bill, money released on a stated event, and money forfeited. The
// first is the contractor's, owed to him later. The third is not his and never
// will be. Conflating them is how a contractor comes to be told he has been
// paid in full while five per cent of every bill he raised has quietly gone.

// Retention is taken on what was measured, never on what was ordered. An item
// part-measured at 120 of 200 sqm carries retention on the 120.
func TestRetentionIsOnTheMeasuredPartNotTheOrderedQuantity(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)

	a := mustAccounts(t, r, "WO-21")
	// 120 sqm at ₹240.50 = ₹28,860.00; five per cent of that is ₹1,443.00.
	if a.Earned != mustMoney("28860") {
		t.Fatalf("earned is %s, want 28,860.00", a.Earned)
	}
	if a.RetentionWithheld != mustMoney("1443") {
		t.Errorf("retention withheld is %s, want 1,443.00 — five per cent of what was measured", a.RetentionWithheld)
	}
	// Five per cent of the whole ordered quantity would be ₹2,405.00. If that
	// figure ever appears, the tool is withholding against work nobody has done.
	if a.RetentionWithheld == mustMoney("2405") {
		t.Error("retention was taken on the ordered quantity rather than the measured quantity")
	}
	if a.Certified != mustMoney("27417") {
		t.Errorf("certified is %s, want 27,417.00", a.Certified)
	}

	statement := mustSettle(t, r, "WO-21", fixtureToday)
	itemA := statementItem(t, statement, "A")
	if itemA.Status != "120 of 200 measured" {
		t.Errorf("item A reads %q", itemA.Status)
	}
	if itemA.Retention != mustMoney("1443") {
		t.Errorf("item A's retention reads %s", itemA.Retention)
	}
}

// The rounding on a retention is stated and symmetric: ₹240.50 at five per
// cent is ₹12.025, which goes to ₹12.03 — half away from zero, so the
// contractor is never shorted — and the reversal of that bill gives back
// exactly ₹12.03, so nothing is stranded in the held balance.
func TestRetentionRoundsHalfAwayFromZeroAndReversesExactly(t *testing.T) {
	r := fixture(t)
	bill := mustAppend(t, r, measure("A", "1", "2026-06-10"), fixtureToday)
	if bill.Amount != mustMoney("240.50") {
		t.Fatalf("the bill is %s, want 240.50", bill.Amount)
	}
	withheld, err := bill.Retention()
	if err != nil {
		t.Fatalf("Retention: %v", err)
	}
	if withheld != mustMoney("12.03") {
		t.Fatalf("retention on ₹240.50 at 5%% is %s, want 12.03 (12.025 rounded half away from zero)", withheld)
	}

	if _, err := r.Reverse(bill.Seq, "measured against the wrong slab", day(fixtureToday)); err != nil {
		t.Fatalf("Reverse: %v", err)
	}
	a := mustAccounts(t, r, "WO-21")
	if a.RetentionWithheld != 0 {
		t.Errorf("after the reversal %s of retention is still withheld; a rounded retention did not cancel exactly", a.RetentionWithheld)
	}
	if a.RetentionHeld != 0 {
		t.Errorf("after the reversal %s of retention is still held", a.RetentionHeld)
	}
}

// Retention is released on a stated event, part of it if that is what was
// agreed, and the statement says what the event was.
func TestRetentionIsReleasedOnAStatedEventBeforeFinalSettlement(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	release := mustAppend(t, r, Entry{
		Order: "WO-21", Kind: KindRetentionRelease, Amount: mustMoney("1000"),
		On: day("2026-06-18"), Event: "slab de-shuttered and accepted by the site engineer on 17 June",
	}, fixtureToday)

	a := mustAccounts(t, r, "WO-21")
	if a.RetentionReleased != mustMoney("1000") {
		t.Fatalf("released is %s", a.RetentionReleased)
	}
	if a.RetentionHeld != mustMoney("443") {
		t.Errorf("held is %s, want 443.00 (1,443.00 withheld less 1,000.00 released)", a.RetentionHeld)
	}
	if a.Certified != mustMoney("28417") {
		t.Errorf("certified is %s, want 28,417.00 — the release adds to what the contractor may be paid", a.Certified)
	}

	statement := mustSettle(t, r, "WO-21", fixtureToday)
	if len(statement.Retention.History) != 1 || statement.Retention.History[0].Seq != release.Seq {
		t.Fatalf("the release does not appear in the retention history: %+v", statement.Retention.History)
	}
	if !strings.Contains(statement.Retention.History[0].Event, "accepted by the site engineer") {
		t.Errorf("the release does not carry the event it rested on: %q", statement.Retention.History[0].Event)
	}
	if !strings.Contains(statement.Retention.HeldAsText, "releasable on") {
		t.Errorf("the held figure does not say what releases it: %q", statement.Retention.HeldAsText)
	}
	// The order is not closed, so this is not a final settlement and says so.
	if statement.Final {
		t.Error("an open order with retention held was reported as finally settled")
	}
}

func TestRetentionReleasedWithNoStatedEventIsRefused(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	_, err := r.Append(Entry{Order: "WO-21", Kind: KindRetentionRelease,
		Amount: mustMoney("500"), On: day("2026-06-18")}, day(fixtureToday))
	if err == nil || !strings.Contains(err.Error(), "say what event") {
		t.Fatalf("retention was released with no stated event: %v", err)
	}
}

func TestMoreRetentionCannotBeReleasedThanIsHeld(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	_, err := r.Append(Entry{Order: "WO-21", Kind: KindRetentionRelease,
		Amount: mustMoney("2000"), On: day("2026-06-18"), Event: "handover"}, day(fixtureToday))
	if err == nil || !strings.Contains(err.Error(), "more retention than is held") {
		t.Fatalf("more retention was released than was ever withheld: %v", err)
	}
	if got := mustAccounts(t, r, "WO-21").RetentionReleased; got != 0 {
		t.Errorf("a refused release changed the balances: released reads %s", got)
	}
}

// Withheld and forfeited are different states and the statement must not blur
// them. Forfeited money leaves the held balance and never becomes payable: it
// is money the contractor's bills were docked and that he will not see.
func TestForfeitedRetentionIsNotWithheldRetention(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	mustAppend(t, r, Entry{
		Order: "WO-21", Kind: KindRetentionForfeit, Amount: mustMoney("1443"),
		On: day("2026-06-19"), Event: "honeycombing to beam soffits not made good; repaired by the main contractor at his cost",
	}, fixtureToday)

	a := mustAccounts(t, r, "WO-21")
	if a.RetentionForfeited != mustMoney("1443") {
		t.Fatalf("forfeited is %s", a.RetentionForfeited)
	}
	if a.RetentionHeld != 0 {
		t.Errorf("held is %s after the whole of it was forfeited", a.RetentionHeld)
	}
	if a.RetentionReleased != 0 {
		t.Error("a forfeiture was counted as a release; forfeited money never becomes payable")
	}
	// Certified never rises on a forfeiture: the money is not the contractor's.
	if a.Certified != mustMoney("27417") {
		t.Errorf("certified is %s, want 27,417.00 — a forfeiture must not add to what is payable", a.Certified)
	}

	statement := mustSettle(t, r, "WO-21", fixtureToday)
	found := false
	for _, flag := range statement.Flags {
		if strings.Contains(flag, "forfeited") && strings.Contains(flag, "will not be paid to him") {
			found = true
		}
	}
	if !found {
		t.Errorf("the statement does not say plainly that forfeited retention will not be paid: %v", statement.Flags)
	}
}

// A work order can be closed with retention still held — that is the normal
// case, not an error — and the statement must say so rather than reading as
// finished.
func TestAWorkOrderClosedWithRetentionStillHeldIsNotSettled(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "200", "2026-06-10"), fixtureToday)
	mustAppend(t, r, measure("B", "80", "2026-06-12"), fixtureToday)
	// Earned ₹48,100.00 + ₹24,800.00 = ₹72,900.00; retention ₹3,645.00;
	// certified ₹69,255.00, all of it paid.
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindPayment, Amount: mustMoney("69255"),
		On: day("2026-06-18"), Ref: "NEFT 20260618 0094"}, fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindClose, On: day("2026-06-19"),
		Event: "slab and beams complete, de-shuttered and accepted"}, fixtureToday)

	statement := mustSettle(t, r, "WO-21", fixtureToday)
	if statement.Accounts.RetentionHeld != mustMoney("3645") {
		t.Fatalf("retention held is %s, want 3,645.00", statement.Accounts.RetentionHeld)
	}
	if statement.Accounts.Net != 0 {
		t.Fatalf("the net position is %s, want nothing", statement.Accounts.Net)
	}
	if statement.Outcome == OutcomeSettled {
		t.Error("an order with retention still held was reported as settled")
	}
	if statement.Outcome != OutcomeNothingDue {
		t.Errorf("outcome is %q, want nothing-due", statement.Outcome)
	}
	if statement.Final {
		t.Error("a statement with retention still held was marked final")
	}
	closedFlag := false
	for _, flag := range statement.Flags {
		if strings.Contains(flag, "closed") && strings.Contains(flag, "A closed order is not a settled one") {
			closedFlag = true
		}
	}
	if !closedFlag {
		t.Errorf("the statement does not say a closed order with retention held is not settled: %v", statement.Flags)
	}

	// Release it on the stated event and the order settles.
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindRetentionRelease, Amount: mustMoney("3645"),
		On: day("2026-09-10"), Event: "defect liability period ended; no defects outstanding"}, fixtureLater)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindPayment, Amount: mustMoney("3645"),
		On: day("2026-09-12"), Ref: "NEFT 20260912 0171"}, fixtureLater)

	settled := mustSettle(t, r, "WO-21", fixtureLater)
	if settled.Outcome != OutcomeSettled {
		t.Errorf("after the retention was released and paid the outcome is %q, want settled: %s", settled.Outcome, settled.Headline)
	}
	if !settled.Final {
		t.Errorf("the settled order is not marked final; blockers: %v", settled.FinalBlockers)
	}
}

// Retention cannot be withheld under an order that never said what releases
// it, and an order with no retention says so rather than showing nought.
func TestAnOrderWithNoRetentionSaysSo(t *testing.T) {
	r := fixture(t)
	mustIssue(t, r, WorkOrder{
		Number: "WO-30", Contractor: "SC-07", Scope: "CPVC water lines to three bathrooms, day rate",
		IssuedOn: day(fixtureIssued),
		Items:    []Item{{Ref: "A", Desc: "Plumber, day rate", Unit: UnitDay, Rate: mustMoney("950")}},
	})
	mustAppend(t, r, Entry{Order: "WO-30", Kind: KindMeasure, Item: "A",
		Qty: MustParseQty("6"), On: day("2026-06-15")}, fixtureToday)

	statement := mustSettle(t, r, "WO-30", fixtureToday)
	if statement.Retention.HeldAsText != "no retention is withheld under this work order" {
		t.Errorf("an order with no retention reads %q", statement.Retention.HeldAsText)
	}
	if statement.Accounts.Certified != mustMoney("5700") {
		t.Errorf("certified is %s, want 5,700.00 — six days at ₹950.00", statement.Accounts.Certified)
	}
}
