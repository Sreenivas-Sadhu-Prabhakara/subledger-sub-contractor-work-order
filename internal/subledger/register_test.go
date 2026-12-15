package subledger

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// ---------- fixture ----------

// The fixture is a small shuttering order on a real-shaped site: two items,
// one of them part-measured in the tests, five per cent retention with a
// stated release event, and a contractor paid partly in cash advances.
const (
	fixtureIssued = "2026-06-02"
	fixtureToday  = "2026-06-20"
	fixtureLater  = "2026-09-15"
)

func day(iso string) Date { return MustParseDate(iso) }

func fixture(t *testing.T) *Register {
	t.Helper()
	r := New()
	r.Settings.Builder = "Nandi Builders"
	r.Settings.Site = "Plot 14, Yelahanka"
	mustContractor(t, r, Contractor{Code: "sc 04", Name: "Mahesh Kumar", Trade: "shuttering"})
	mustContractor(t, r, Contractor{Code: "SC-07", Name: "Ravi Plumbing Works", Trade: "plumbing"})
	mustIssue(t, r, WorkOrder{
		Number:         "WO-21",
		Contractor:     "SC-04",
		Scope:          "Shuttering and de-shuttering to first-floor slab and beams, including props and staging",
		IssuedOn:       day(fixtureIssued),
		RetentionBps:   500,
		RetentionEvent: "de-shuttering complete and the slab accepted by the site engineer",
		Items: []Item{
			{Ref: "A", Desc: "Shuttering to slab soffit", Unit: UnitSqm, Rate: 24050, Qty: MustParseQty("200")},
			{Ref: "B", Desc: "Shuttering to beam sides", Unit: UnitSqm, Rate: 31000, Qty: MustParseQty("80")},
		},
	})
	return r
}

func mustContractor(t *testing.T, r *Register, in Contractor) Contractor {
	t.Helper()
	saved, err := r.AddContractor(in, day(fixtureIssued))
	if err != nil {
		t.Fatalf("AddContractor(%s): %v", in.Code, err)
	}
	return saved
}

func mustIssue(t *testing.T, r *Register, in WorkOrder) WorkOrder {
	t.Helper()
	saved, err := r.Issue(in, day(fixtureIssued))
	if err != nil {
		t.Fatalf("Issue(%s): %v", in.Number, err)
	}
	return saved
}

func mustAppend(t *testing.T, r *Register, in Entry, today string) Entry {
	t.Helper()
	saved, err := r.Append(in, day(today))
	if err != nil {
		t.Fatalf("Append(%s %s): %v", in.Kind, in.Order, err)
	}
	return saved
}

func mustAccounts(t *testing.T, r *Register, order string) Accounts {
	t.Helper()
	a, err := r.Accounts(order)
	if err != nil {
		t.Fatalf("Accounts(%s): %v", order, err)
	}
	return a
}

func measure(item, qty, on string) Entry {
	return Entry{Order: "WO-21", Kind: KindMeasure, Item: item, Qty: MustParseQty(qty), On: day(on)}
}

func MustParseQty(raw string) Qty {
	q, err := ParseQty(raw)
	if err != nil {
		panic(err)
	}
	return q
}

func mustMoney(raw string) Money {
	m, err := ParseMoney(raw)
	if err != nil {
		panic(err)
	}
	return m
}

// ---------- the work order as a written record ----------

func TestAWorkOrderWithoutAScopeIsRefused(t *testing.T) {
	r := fixture(t)
	_, err := r.Issue(WorkOrder{
		Number: "WO-22", Contractor: "SC-07", IssuedOn: day(fixtureIssued),
		Items: []Item{{Ref: "A", Desc: "CPVC lines", Unit: UnitRm, Rate: 18000}},
	}, day(fixtureIssued))
	if err == nil || !strings.Contains(err.Error(), "price list") {
		t.Fatalf("an order with rates and no scope was accepted: %v", err)
	}
}

func TestRetentionWithoutAStatedReleaseEventIsRefused(t *testing.T) {
	r := fixture(t)
	_, err := r.Issue(WorkOrder{
		Number: "WO-23", Contractor: "SC-07", Scope: "CPVC water lines to three bathrooms",
		IssuedOn: day(fixtureIssued), RetentionBps: 500,
		Items: []Item{{Ref: "A", Desc: "CPVC lines", Unit: UnitRm, Rate: 18000}},
	}, day(fixtureIssued))
	if err == nil || !strings.Contains(err.Error(), "money taken, not money retained") {
		t.Fatalf("retention was withheld with no stated release event: %v", err)
	}
}

func TestAWorkOrderIsIssuedOnceAndNeverReIssued(t *testing.T) {
	r := fixture(t)
	_, err := r.Issue(WorkOrder{
		Number: "wo 21", Contractor: "SC-04", Scope: "something else entirely",
		IssuedOn: day(fixtureIssued),
		Items:    []Item{{Ref: "A", Desc: "x", Unit: UnitNos, Rate: 100}},
	}, day(fixtureToday))
	if err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("WO-21 was re-issued under a differently-spelled number: %v", err)
	}
}

// The register exposes no way to edit or delete anything. This test states
// that as a fact about the API so that adding such a method breaks the build
// rather than quietly becoming the path somebody uses.
func TestTheRegisterExposesNoEditOrDeletePath(t *testing.T) {
	forbidden := []string{"update", "edit", "delete", "remove", "replace", "setentry", "setorder"}
	typ := reflect.TypeOf(&Register{})
	for i := 0; i < typ.NumMethod(); i++ {
		name := strings.ToLower(typ.Method(i).Name)
		for _, bad := range forbidden {
			if strings.Contains(name, bad) {
				t.Errorf("Register has method %s; this ledger is append-only and a correction is a new entry", typ.Method(i).Name)
			}
		}
	}
}

// There is no stored balance anywhere in the serialised ledger. Every figure
// the tool shows is replayed from the entries. This test walks the whole
// serialised tree so that adding a cached total — at any depth, in any struct
// — breaks the build.
func TestNoStoredBalanceFieldAnywhere(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindAdvance, Amount: mustMoney("15000"), On: day("2026-06-05"), Ref: "cash, signed in the site book"}, fixtureToday)

	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var tree any
	if err := json.Unmarshal(raw, &tree); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	banned := []string{"balance", "outstanding", "runningtotal", "closing"}
	var walk func(node any, path string)
	walk = func(node any, path string) {
		switch v := node.(type) {
		case map[string]any:
			for key, child := range v {
				flat := strings.ToLower(strings.ReplaceAll(key, "_", ""))
				for _, bad := range banned {
					if strings.Contains(flat, bad) {
						t.Errorf("%s%s is a stored %s; every balance in this tool is derived by replaying the entries", path, key, bad)
					}
				}
				walk(child, path+key+".")
			}
		case []any:
			for _, child := range v {
				walk(child, path)
			}
		}
	}
	walk(tree, "")
}

// ---------- the rate snapshot ----------

// This is the defect the tool exists to prevent. A verbal rate is one that two
// people remember differently a month later; writing it down only helps if
// what was written down cannot afterwards be changed. A rate revised in
// September must not reach back and rewrite what was earned in June.
func TestARateRevisionCannotRewriteWorkAlreadyEarned(t *testing.T) {
	r := fixture(t)
	june := mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)

	// 120 sqm at ₹240.50 = ₹28,860.00
	if june.Rate != 24050 || june.Unit != UnitSqm {
		t.Fatalf("the measurement snapshotted rate %s unit %s", june.Rate, june.Unit)
	}
	if june.Amount != mustMoney("28860") {
		t.Fatalf("June earned %s, want 28,860.00", june.Amount)
	}
	earnedBefore := mustAccounts(t, r, "WO-21").Earned

	mustAppend(t, r, Entry{
		Order: "WO-21", Kind: KindReviseRate, Item: "A", Rate: mustMoney("265.00"),
		On: day("2026-09-01"), Reason: "steel props hired at a higher rate from September; agreed with the contractor",
	}, fixtureLater)

	// The posted line is untouched and so is the balance it produced.
	stored, ok := r.EntryBySeq(june.Seq)
	if !ok {
		t.Fatal("the June measurement has gone from the ledger")
	}
	if stored.Rate != 24050 || stored.Amount != mustMoney("28860") {
		t.Errorf("the June line now reads rate %s amount %s; a revision rewrote earned work", stored.Rate, stored.Amount)
	}
	if got := mustAccounts(t, r, "WO-21").Earned; got != earnedBefore {
		t.Errorf("earned moved from %s to %s when the rate was revised", earnedBefore, got)
	}

	// Work measured after the revision is taken at the new rate.
	september := mustAppend(t, r, measure("A", "40", "2026-09-10"), fixtureLater)
	if september.Rate != mustMoney("265.00") {
		t.Errorf("the September measurement was taken at %s, want 265.00", september.Rate)
	}
	if september.Amount != mustMoney("10600") {
		t.Errorf("September earned %s, want 10,600.00", september.Amount)
	}
}

// The rate that applies is the one in force on the day the work was done, not
// the day the line was written up. A site office a week behind must not book
// June's work at September's rate.
func TestTheRateInForceIsTheOneOnTheDayTheWorkWasDone(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, Entry{
		Order: "WO-21", Kind: KindReviseRate, Item: "A", Rate: mustMoney("265.00"),
		On: day("2026-09-01"), Reason: "revised from September",
	}, fixtureLater)

	// Measured on 31 August, written up on 15 September.
	late := mustAppend(t, r, measure("A", "10", "2026-08-31"), fixtureLater)
	if late.Rate != 24050 {
		t.Errorf("work done on 31 August was booked at %s; the rate on that day was 240.50", late.Rate)
	}
	if late.WriteUpLag() != 15 {
		t.Errorf("the write-up lag reads %d days, want 15", late.WriteUpLag())
	}
	if late.On == late.PostedOn {
		t.Error("the event date and the posting date are the same; they are different facts and must be kept apart")
	}
}

func TestARateRevisionMustSayWhy(t *testing.T) {
	r := fixture(t)
	_, err := r.Append(Entry{
		Order: "WO-21", Kind: KindReviseRate, Item: "A", Rate: mustMoney("265"), On: day("2026-06-10"),
	}, day(fixtureToday))
	if err == nil || !strings.Contains(err.Error(), "verbal agreement") {
		t.Fatalf("a rate moved with no recorded reason: %v", err)
	}
}

// ---------- amounts are the register's to compute ----------

func TestTheMeasuredAmountIsComputedAndNotSupplied(t *testing.T) {
	r := fixture(t)
	posted := mustAppend(t, r, Entry{
		Order: "WO-21", Kind: KindMeasure, Item: "B", Qty: MustParseQty("10"),
		On: day("2026-06-12"), Amount: mustMoney("999999"),
	}, fixtureToday)
	// 10 sqm at ₹310.00 = ₹3,100.00, whatever the caller claimed.
	if posted.Amount != mustMoney("3100") {
		t.Fatalf("the posted amount is %s; the interface was allowed to supply its own total", posted.Amount)
	}
}

func TestWorkCannotBeMeasuredAgainstAnItemTheOrderNeverPriced(t *testing.T) {
	r := fixture(t)
	_, err := r.Append(measure("Z", "10", "2026-06-12"), day(fixtureToday))
	if err == nil || !strings.Contains(err.Error(), "no item Z") {
		t.Fatalf("work was measured against an unpriced item: %v", err)
	}
}

func TestNothingMayBePostedBeforeTheOrderWasIssued(t *testing.T) {
	r := fixture(t)
	_, err := r.Append(measure("A", "10", "2026-06-01"), day(fixtureToday))
	if err == nil || !strings.Contains(err.Error(), "before work order") {
		t.Fatalf("work was measured a day before the order existed: %v", err)
	}
}

func TestTheLedgerIsWrittenUpWithinItsOwnWindow(t *testing.T) {
	r := fixture(t)
	r.Settings.WriteUpDays = 7
	_, err := r.Append(measure("A", "10", "2026-06-05"), day(fixtureToday))
	if err == nil || !strings.Contains(err.Error(), "written up within 7 days") {
		t.Fatalf("a line fifteen days back went in under a seven-day window: %v", err)
	}
	// Inside the window it goes in.
	mustAppend(t, r, measure("A", "10", "2026-06-15"), fixtureToday)
}

func TestNothingMayBeDatedInTheFuture(t *testing.T) {
	r := fixture(t)
	_, err := r.Append(measure("A", "10", "2026-06-25"), day(fixtureToday))
	if err == nil || !strings.Contains(err.Error(), "in the future") {
		t.Fatalf("a line was dated after today: %v", err)
	}
}

// ---------- corrections ----------

func TestReversalIsTheOnlyCorrection(t *testing.T) {
	r := fixture(t)
	wrong := mustAppend(t, r, measure("A", "150", "2026-06-10"), fixtureToday)
	if got := mustAccounts(t, r, "WO-21").Earned; got != mustMoney("36075") {
		t.Fatalf("earned before the correction is %s, want 36,075.00", got)
	}

	correction, err := r.Reverse(wrong.Seq, "measured 120 sqm, 150 entered; re-checked against the measurement sheet", day(fixtureToday))
	if err != nil {
		t.Fatalf("Reverse: %v", err)
	}
	if correction.Corrects != wrong.Seq || correction.Amount != -wrong.Amount {
		t.Errorf("the correction is %+v; it must be the exact negation of line %d", correction, wrong.Seq)
	}
	if correction.Rate != wrong.Rate || correction.RetentionBps != wrong.RetentionBps {
		t.Error("the correction did not carry the snapshotted rate and retention of the line it cancels")
	}
	if got := mustAccounts(t, r, "WO-21").Earned; got != 0 {
		t.Errorf("earned after the correction is %s, want nothing", got)
	}

	// The original is still there, untouched, with the correction beside it.
	original, ok := r.EntryBySeq(wrong.Seq)
	if !ok {
		t.Fatal("the reversed line has gone from the ledger")
	}
	if original.Qty != MustParseQty("150") || original.Amount != mustMoney("36075") {
		t.Error("the reversed line was altered rather than cancelled")
	}
	if by, reversed := r.Reversed(wrong.Seq); !reversed || by != correction.Seq {
		t.Error("the ledger does not show which line cancelled the original")
	}
}

func TestACorrectionMustSayWhy(t *testing.T) {
	r := fixture(t)
	posted := mustAppend(t, r, measure("A", "10", "2026-06-10"), fixtureToday)
	if _, err := r.Reverse(posted.Seq, "   ", day(fixtureToday)); err == nil {
		t.Fatal("a line was reversed with no reason given")
	}
}

func TestAReversalIsNotItselfReversed(t *testing.T) {
	r := fixture(t)
	posted := mustAppend(t, r, measure("A", "10", "2026-06-10"), fixtureToday)
	correction, err := r.Reverse(posted.Seq, "wrong sheet", day(fixtureToday))
	if err != nil {
		t.Fatalf("Reverse: %v", err)
	}
	if _, err := r.Reverse(correction.Seq, "changed my mind", day(fixtureToday)); err == nil {
		t.Error("a correction was reversed; post the right line instead")
	}
	if _, err := r.Reverse(posted.Seq, "again", day(fixtureToday)); err == nil {
		t.Error("the same line was reversed twice")
	}
}

// A correction is dated the day it is made, so the record shows when the
// mistake was noticed. The write-up window never stands in the way of one.
func TestACorrectionIsNeverBlockedByTheWriteUpWindow(t *testing.T) {
	r := fixture(t)
	posted := mustAppend(t, r, measure("A", "10", "2026-06-10"), fixtureToday)
	r.Settings.WriteUpDays = 1
	correction, err := r.Reverse(posted.Seq, "measurement sheet was for a different slab", day(fixtureLater))
	if err != nil {
		t.Fatalf("a correction was blocked by the write-up window: %v", err)
	}
	if correction.On != day(fixtureLater) {
		t.Errorf("the correction is dated %s; it should carry the day it was made", correction.On)
	}
}

// ---------- the advance account ----------

func TestAnAdvanceIsNotAPaymentForWork(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindAdvance, Amount: mustMoney("15000"),
		On: day("2026-06-05"), Ref: "cash, signed in the site book"}, fixtureToday)

	a := mustAccounts(t, r, "WO-21")
	if a.Advanced != mustMoney("15000") {
		t.Errorf("advanced reads %s", a.Advanced)
	}
	if a.Paid != 0 {
		t.Errorf("an advance landed in the paid balance (%s); it is not a payment for work", a.Paid)
	}
	if a.Earned != 0 {
		t.Errorf("an advance landed in the earned balance (%s)", a.Earned)
	}
	if a.AdvanceOutstanding != mustMoney("15000") {
		t.Errorf("advance outstanding reads %s", a.AdvanceOutstanding)
	}
}

func TestMoreAdvanceCannotBeRecoveredThanIsOutstanding(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindAdvance, Amount: mustMoney("15000"), On: day("2026-06-05")}, fixtureToday)

	_, err := r.Append(Entry{Order: "WO-21", Kind: KindRecover, Amount: mustMoney("20000"), On: day("2026-06-18")}, day(fixtureToday))
	if err == nil || !strings.Contains(err.Error(), "more advance than is outstanding") {
		t.Fatalf("more was recovered than was ever advanced: %v", err)
	}
	// And the refused line left nothing behind.
	if got := mustAccounts(t, r, "WO-21").Recovered; got != 0 {
		t.Errorf("a refused recovery changed the balances: recovered reads %s", got)
	}
}

func TestAnAdvanceCannotBeReversedOnceItHasBeenRecovered(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	advance := mustAppend(t, r, Entry{Order: "WO-21", Kind: KindAdvance, Amount: mustMoney("15000"), On: day("2026-06-05")}, fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindRecover, Amount: mustMoney("15000"), On: day("2026-06-18")}, fixtureToday)

	_, err := r.Reverse(advance.Seq, "the advance was never actually handed over", day(fixtureToday))
	if err == nil || !strings.Contains(err.Error(), "more advance than is outstanding") {
		t.Fatalf("an advance already recovered was reversed, leaving the advance account negative: %v", err)
	}
}

// ---------- closing ----------

func TestAClosedOrderTakesNoMoreWork(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "200", "2026-06-10"), fixtureToday)
	closure := mustAppend(t, r, Entry{Order: "WO-21", Kind: KindClose,
		On: day("2026-06-19"), Event: "slab de-shuttered and accepted by the site engineer"}, fixtureToday)

	if _, err := r.Append(measure("B", "10", "2026-06-19"), day(fixtureToday)); err == nil {
		t.Error("work was measured against a closed order")
	}
	// Retention and payment still move after a closure, which is the whole
	// reason a closed order is not a settled one.
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindPayment, Amount: mustMoney("1000"), On: day("2026-06-19")}, fixtureToday)

	// Reversing the closure re-opens the order.
	if _, err := r.Reverse(closure.Seq, "closed by mistake; the beam shuttering is still to be measured", day(fixtureToday)); err != nil {
		t.Fatalf("Reverse the closure: %v", err)
	}
	if closed, _ := r.Closed("WO-21"); closed {
		t.Error("the order is still closed after its closure was reversed")
	}
	mustAppend(t, r, measure("B", "10", "2026-06-19"), fixtureToday)
}

func TestAClosureMustNameWhatClosedIt(t *testing.T) {
	r := fixture(t)
	_, err := r.Append(Entry{Order: "WO-21", Kind: KindClose, On: day("2026-06-19")}, day(fixtureToday))
	if err == nil || !strings.Contains(err.Error(), "what closes the order") {
		t.Fatalf("an order was closed with no stated reason: %v", err)
	}
}

// ---------- shape of the data ----------

func TestEveryBalanceSurvivesSaveAndLoad(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindAdvance, Amount: mustMoney("15000"), On: day("2026-06-05")}, fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindRecover, Amount: mustMoney("15000"), On: day("2026-06-18")}, fixtureToday)
	before := mustAccounts(t, r, "WO-21")

	raw, err := json.Marshal(r)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	reloaded := New()
	if err := json.Unmarshal(raw, reloaded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	reloaded.Normalise()

	after := mustAccounts(t, reloaded, "WO-21")
	if after != before {
		t.Errorf("after save and load the accounts read %+v, want %+v", after, before)
	}
}

func TestAnUnknownKindIsNeverTreatedAsADefault(t *testing.T) {
	if _, err := ParseKind("payout"); err == nil {
		t.Error("an unknown kind parsed; a mistyped kind silently treated as a payment misstates every balance after it")
	}
	if _, err := ParseKind(""); err == nil {
		t.Error("an empty kind parsed")
	}
	if _, err := ParseUnit(""); err == nil {
		t.Error("an empty unit parsed; a rate with no unit is the verbal agreement this tool replaces")
	}
}

func TestCodesAreMatchedHoweverTheyAreTyped(t *testing.T) {
	cases := map[string]string{
		"sc 04": "SC-04", "SC-04": "SC-04", " sc-04 ": "SC-04", "sc_04": "SC-04",
	}
	for raw, want := range cases {
		if got := NormaliseCode(raw); got != want {
			t.Errorf("NormaliseCode(%q) = %q, want %q", raw, got, want)
		}
	}
	if _, found := fixture(t).Contractor("sc 04"); !found {
		t.Error("the same contractor typed differently was not found")
	}
}
