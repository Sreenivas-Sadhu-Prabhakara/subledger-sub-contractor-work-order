package subledger

import (
	"strings"
	"testing"
)

func mustSettle(t *testing.T, r *Register, order, asOf string) Settlement {
	t.Helper()
	s, err := r.Settle(order, day(asOf))
	if err != nil {
		t.Fatalf("Settle(%s): %v", order, err)
	}
	return s
}

func statementItem(t *testing.T, s Settlement, ref string) ItemPosition {
	t.Helper()
	for _, item := range s.Items {
		if item.Ref == ref {
			return item
		}
	}
	t.Fatalf("the statement has no item %s", ref)
	return ItemPosition{}
}

func statementLine(t *testing.T, s Settlement, label string) StatementLine {
	t.Helper()
	for _, line := range s.Lines {
		if line.Label == label {
			return line
		}
	}
	t.Fatalf("the statement has no line %q", label)
	return StatementLine{}
}

// ---------- nothing measured is not nothing due ----------

// To the contractor standing at the site office these are entirely different
// statements, and a tool that renders the first as "₹0.00 due" has told him
// his work came to nothing. This is the failure this test exists to prevent.
func TestNothingMeasuredNeverReadsAsNothingDue(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindAdvance, Amount: mustMoney("15000"),
		On: day("2026-06-05"), Ref: "cash, signed in the site book"}, fixtureToday)

	s := mustSettle(t, r, "WO-21", fixtureToday)
	if s.Outcome != OutcomeNothingMeasured {
		t.Fatalf("outcome is %q, want nothing-measured: %s", s.Outcome, s.Headline)
	}
	if !strings.Contains(s.Headline, "Nothing has been measured") {
		t.Errorf("the headline reads %q", s.Headline)
	}
	if strings.Contains(s.Headline, "is due") {
		t.Errorf("the headline presents an unmeasured order as a figure due: %q", s.Headline)
	}
	if s.Accounts.Measured || s.Accounts.MeasureLines != 0 {
		t.Errorf("the accounts claim %d measurements", s.Accounts.MeasureLines)
	}
	joined := strings.Join(s.Narrative, " ")
	if !strings.Contains(joined, "not the same as nothing being due") {
		t.Errorf("the statement does not draw the distinction in words: %v", s.Narrative)
	}
	if !strings.Contains(joined, "your money in the contractor's hands") {
		t.Errorf("the statement does not say what the outstanding advance is: %v", s.Narrative)
	}
	// The line itself says it too, so the figure is never read alone.
	if note := statementLine(t, s, "Work measured").Note; !strings.Contains(note, "nothing has been measured") {
		t.Errorf("the work-measured line reads %q beside its nought", note)
	}
	if s.Final {
		t.Error("an order with nothing measured was marked final")
	}
}

// An order whose only measurement has been reversed has nothing measured
// against it now, and says so — the reversal is in the history, not in the
// earned figure.
func TestAnOrderWhoseOnlyMeasurementWasReversedHasNothingMeasured(t *testing.T) {
	r := fixture(t)
	bill := mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	if _, err := r.Reverse(bill.Seq, "the sheet was for the neighbouring block", day(fixtureToday)); err != nil {
		t.Fatalf("Reverse: %v", err)
	}
	s := mustSettle(t, r, "WO-21", fixtureToday)
	if s.Outcome != OutcomeNothingMeasured {
		t.Errorf("outcome is %q after the only measurement was reversed: %s", s.Outcome, s.Headline)
	}
	if len(r.EntriesFor("WO-21")) != 2 {
		t.Error("the reversed measurement and its correction are not both in the ledger")
	}
}

// An item of a multi-item order with nothing against it is named, so a
// contractor reading the statement is not left to infer that his beam
// shuttering was worth nought.
func TestAnItemWithNothingMeasuredIsNamedOnTheStatement(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)

	s := mustSettle(t, r, "WO-21", fixtureToday)
	itemB := statementItem(t, s, "B")
	if itemB.Measured || itemB.Status != "nothing measured" {
		t.Errorf("item B reads %q", itemB.Status)
	}
	joined := strings.Join(s.Narrative, " ")
	if !strings.Contains(joined, "Item B") || !strings.Contains(joined, "not because it came to nought") {
		t.Errorf("the statement does not name the unmeasured item: %v", s.Narrative)
	}
}

// ---------- advances exceeding measured work ----------

// The dangerous rendering here is a minus sign. A contractor handed a
// statement showing "−₹32,583.00 paid" reads it as a payment that went wrong.
// It is a recovery: money he is holding that his measured work does not cover,
// and the statement has to say that in words.
func TestAdvancesExceedingMeasuredWorkReadAsARecoveryAndNotANegativePayment(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindAdvance, Amount: mustMoney("60000"),
		On: day("2026-06-05"), Ref: "three cash advances, signed in the site book"}, fixtureToday)
	// Recover everything the measured work can carry: certified ₹27,417.00.
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindRecover, Amount: mustMoney("27417"),
		On: day("2026-06-18")}, fixtureToday)

	s := mustSettle(t, r, "WO-21", fixtureToday)
	if s.Outcome != OutcomeRecovery {
		t.Fatalf("outcome is %q, want recovery: %s", s.Outcome, s.Headline)
	}
	if s.Accounts.Net != -mustMoney("32583") {
		t.Fatalf("the net position is %s, want -32,583.00", s.Accounts.Net)
	}
	if !strings.Contains(s.Headline, "Nothing is payable") || !strings.Contains(s.Headline, "recoverable from the contractor") {
		t.Errorf("the headline reads %q", s.Headline)
	}
	if strings.Contains(s.Headline, "-₹") || strings.Contains(s.Headline, "₹-") {
		t.Errorf("the headline shows a negative figure rather than naming it a recovery: %q", s.Headline)
	}
	joined := strings.Join(s.Narrative, " ")
	if !strings.Contains(joined, "money owed to you, not a payment") {
		t.Errorf("the statement does not say the figure is a recovery: %v", s.Narrative)
	}
	if !strings.Contains(joined, "negative payment") {
		t.Errorf("the statement does not warn against posting it as a negative payment: %v", s.Narrative)
	}
	// It also says what releasing the held retention would do to the recovery.
	if !strings.Contains(joined, "down to ₹31,140.00") {
		t.Errorf("the statement does not price the effect of releasing the retention: %v", s.Narrative)
	}

	if s.Advance.Outstanding != mustMoney("32583") {
		t.Errorf("advance outstanding is %s", s.Advance.Outstanding)
	}
	if s.Advance.RecoverableNow != 0 {
		t.Errorf("recoverable now is %s; the measured work has already been exhausted", s.Advance.RecoverableNow)
	}
	if s.Advance.NotCoveredByWork != mustMoney("32583") {
		t.Errorf("not covered by measured work is %s", s.Advance.NotCoveredByWork)
	}
	// The paid balance is untouched: nothing was paid for work here.
	if s.Accounts.Paid != 0 {
		t.Errorf("an advance has been counted as a payment: paid reads %s", s.Accounts.Paid)
	}
}

// ---------- the payable case ----------

func TestThePayableCaseNamesTheFigureAndTheRetentionHeldBack(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindAdvance, Amount: mustMoney("10000"),
		On: day("2026-06-05")}, fixtureToday)

	s := mustSettle(t, r, "WO-21", fixtureToday)
	if s.Outcome != OutcomePayable {
		t.Fatalf("outcome is %q: %s", s.Outcome, s.Headline)
	}
	// Certified ₹27,417.00 less ₹10,000.00 of advance still outstanding.
	if s.Accounts.Net != mustMoney("17417") {
		t.Fatalf("the net position is %s, want 17,417.00", s.Accounts.Net)
	}
	if !strings.Contains(s.Headline, "₹17,417.00 is due to the contractor") {
		t.Errorf("the headline reads %q", s.Headline)
	}
	joined := strings.Join(s.Narrative, " ")
	if !strings.Contains(joined, "₹1,443.00 of retention is held back and is not in the figure above") {
		t.Errorf("the statement does not say retention is outside the figure: %v", s.Narrative)
	}
	if !strings.Contains(joined, "accepted by the site engineer") {
		t.Errorf("the statement does not name the release event: %v", s.Narrative)
	}
}

// ---------- traceability ----------

// Every figure on the statement names the lines it came from. A contractor can
// only check a statement he did not write if he can get from a total back to
// the measurements behind it.
func TestEveryFigureOnTheStatementIsTraceableToItsEntries(t *testing.T) {
	r := fixture(t)
	first := mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	second := mustAppend(t, r, measure("B", "40", "2026-06-12"), fixtureToday)
	advance := mustAppend(t, r, Entry{Order: "WO-21", Kind: KindAdvance,
		Amount: mustMoney("10000"), On: day("2026-06-05")}, fixtureToday)
	deduction := mustAppend(t, r, Entry{Order: "WO-21", Kind: KindDeduct,
		Amount: mustMoney("2400"), On: day("2026-06-16"), Note: "12 bags of cement issued from the store at ₹200.00"}, fixtureToday)

	s := mustSettle(t, r, "WO-21", fixtureToday)
	measured := statementLine(t, s, "Work measured")
	if len(measured.Sources) != 2 || measured.Sources[0] != first.Seq || measured.Sources[1] != second.Seq {
		t.Errorf("the work-measured line cites %v, want the two measurements %d and %d", measured.Sources, first.Seq, second.Seq)
	}
	if got := statementLine(t, s, "Advance outstanding").Sources; len(got) != 1 || got[0] != advance.Seq {
		t.Errorf("the advance line cites %v, want line %d", got, advance.Seq)
	}
	if got := statementLine(t, s, "Deductions").Sources; len(got) != 1 || got[0] != deduction.Seq {
		t.Errorf("the deductions line cites %v, want line %d", got, deduction.Seq)
	}
	// And the arithmetic the lines show actually ties together.
	a := s.Accounts
	if a.Certified != a.Earned-a.RetentionWithheld+a.RetentionReleased {
		t.Errorf("certified %s does not reconcile with earned %s less retention %s", a.Certified, a.Earned, a.RetentionWithheld)
	}
	if a.WorkAccount != a.Certified-a.Deducted-a.Recovered-a.Paid {
		t.Errorf("the work account %s does not reconcile", a.WorkAccount)
	}
	if a.Net != a.WorkAccount-a.AdvanceOutstanding {
		t.Errorf("the net position %s does not reconcile", a.Net)
	}
	if a.RetentionHeld != a.RetentionWithheld-a.RetentionReleased-a.RetentionForfeited {
		t.Errorf("the retention held %s does not reconcile", a.RetentionHeld)
	}
}

func TestADeductionMustSayWhatItIsFor(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	_, err := r.Append(Entry{Order: "WO-21", Kind: KindDeduct,
		Amount: mustMoney("2400"), On: day("2026-06-16")}, day(fixtureToday))
	if err == nil || !strings.Contains(err.Error(), "what it is for") {
		t.Fatalf("an unexplained deduction went onto a petty contractor's bill: %v", err)
	}
}

// ---------- unverified statutory figures ----------

// The only figure in this tool that comes from outside it is the withholding
// rate. While it is unconfirmed the statement is stamped DRAFT and cannot be
// marked final — the unverified state is structurally blocking, not a
// footnote.
func TestAnUnconfirmedWithholdingRateStampsTheStatementDraft(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "200", "2026-06-10"), fixtureToday)
	mustAppend(t, r, measure("B", "80", "2026-06-12"), fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindPayment, Amount: mustMoney("69255"),
		On: day("2026-06-18")}, fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindRetentionRelease, Amount: mustMoney("3645"),
		On: day("2026-06-19"), Event: "accepted"}, fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindPayment, Amount: mustMoney("3645"),
		On: day("2026-06-19")}, fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindClose, On: day("2026-06-19"),
		Event: "complete and accepted"}, fixtureToday)

	clean := mustSettle(t, r, "WO-21", fixtureToday)
	if clean.Draft {
		t.Fatalf("a statement with no statutory figure in it was stamped draft: %v", clean.DraftReasons)
	}
	if !clean.Final {
		t.Fatalf("the settled order is not final; blockers: %v", clean.FinalBlockers)
	}

	r.Settings.Withholding = Withholding{Active: true, Label: "TDS u/s 194C", BasisPoints: 100}
	draft := mustSettle(t, r, "WO-21", fixtureToday)
	if !draft.Draft {
		t.Error("an unconfirmed withholding rate did not stamp the statement draft")
	}
	if draft.Final {
		t.Error("a draft statement was marked final")
	}
	if len(draft.DraftReasons) == 0 || !strings.Contains(draft.DraftReasons[0], "confirmed against the current rules") {
		t.Errorf("the draft reason reads %v", draft.DraftReasons)
	}

	r.Settings.Withholding.Confirmed = true
	r.Settings.Withholding.Source = "rate given by our chartered accountant, 12 June 2026"
	confirmed := mustSettle(t, r, "WO-21", fixtureToday)
	if confirmed.Draft || !confirmed.Final {
		t.Errorf("a confirmed figure still blocks the statement: draft=%v blockers=%v", confirmed.Draft, confirmed.FinalBlockers)
	}
}

// The tool asserts no rate of its own. It prices the user's figures, names
// them as the user's, and says to check the current rules every time.
func TestWithholdingAssertsNoRateOfItsOwn(t *testing.T) {
	if (Withholding{}).Active {
		t.Error("withholding ships switched on")
	}
	if (Withholding{}).BasisPoints != 0 {
		t.Error("withholding ships with a rate")
	}
	for _, hook := range WithholdingHooks() {
		if hook.Provision == "" {
			t.Errorf("hook %s names no provision", hook.Label)
		}
		for _, digit := range []string{"%", " per cent"} {
			if strings.Contains(hook.Note, digit) && !strings.Contains(hook.Note, "no rate") {
				t.Errorf("hook %s quotes a rate: %q", hook.Label, hook.Note)
			}
		}
	}

	w := Withholding{Active: true, Label: ContractorLabel2025, BasisPoints: 200,
		PerPaymentThreshold: mustMoney("30000"), Source: "our CA's note of 1 April 2026"}
	amount, reason, err := w.Due(mustMoney("50000"), nil)
	if err != nil {
		t.Fatalf("Due: %v", err)
	}
	if amount != mustMoney("1000") {
		t.Errorf("2%% of ₹50,000.00 is %s, want 1,000.00", amount)
	}
	if !strings.Contains(reason, "at the rate you set") || !strings.Contains(reason, CheckCurrentRules) {
		t.Errorf("the reason does not attribute the figure to the user: %q", reason)
	}

	// Below the user's own threshold nothing is withheld, and the reason says
	// which threshold and whose it is.
	amount, reason, err = w.Due(mustMoney("12000"), nil)
	if err != nil {
		t.Fatalf("Due: %v", err)
	}
	if amount != 0 {
		t.Errorf("below the threshold %s was withheld", amount)
	}
	if !strings.Contains(reason, "thresholds you set") {
		t.Errorf("the reason reads %q", reason)
	}
}

func TestAConfirmedFigureNeedsASource(t *testing.T) {
	w := Withholding{Active: true, BasisPoints: 200, Confirmed: true}
	if err := w.Validate(); err == nil || !strings.Contains(err.Error(), "with a tick beside it") {
		t.Fatalf("a figure was confirmed with no source: %v", err)
	}
	if err := (Withholding{Active: true}).Validate(); err == nil {
		t.Error("withholding was switched on with a rate of nought")
	}
	if err := (Withholding{BasisPoints: 20000}).Validate(); err == nil {
		t.Error("a percentage typed into a basis-points field was accepted")
	}
}

// ---------- variations ----------

func TestMeasuringBeyondTheOrderedQuantityIsFlaggedLoudly(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "200", "2026-06-10"), fixtureToday)
	mustAppend(t, r, measure("A", "15", "2026-06-14"), fixtureToday)

	s := mustSettle(t, r, "WO-21", fixtureToday)
	item := statementItem(t, s, "A")
	if !item.OverMeasured {
		t.Fatal("215 sqm measured against 200 ordered was not flagged")
	}
	found := false
	for _, flag := range s.Flags {
		if strings.Contains(flag, "beyond the quantity ordered") && strings.Contains(flag, "variation belongs in writing") {
			found = true
		}
	}
	if !found {
		t.Errorf("the over-measurement is not flagged on the statement: %v", s.Flags)
	}
}

func TestAnItemWithNoOrderedQuantityIsNotReportedAsFullyMeasured(t *testing.T) {
	r := fixture(t)
	mustIssue(t, r, WorkOrder{
		Number: "WO-31", Contractor: "SC-07", Scope: "Plumbing attendance, called as needed, day rate",
		IssuedOn: day(fixtureIssued),
		Items:    []Item{{Ref: "A", Desc: "Plumber, day rate", Unit: UnitDay, Rate: mustMoney("950")}},
	})
	mustAppend(t, r, Entry{Order: "WO-31", Kind: KindMeasure, Item: "A",
		Qty: MustParseQty("6"), On: day("2026-06-15")}, fixtureToday)

	item := statementItem(t, mustSettle(t, r, "WO-31", fixtureToday), "A")
	if item.OverMeasured {
		t.Error("an item with no ordered quantity was reported as over-measured")
	}
	if !strings.Contains(item.Status, "the order set no quantity") {
		t.Errorf("an open item reads %q", item.Status)
	}
}

// Paying more than the measured work supports is not refused — a builder may
// have paid and not yet written up the measurement — but it is never silent.
func TestPayingMoreThanTheMeasuredWorkSupportsIsFlagged(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "10", "2026-06-10"), fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindPayment, Amount: mustMoney("5000"),
		On: day("2026-06-18")}, fixtureToday)

	s := mustSettle(t, r, "WO-21", fixtureToday)
	if s.Accounts.WorkAccount >= 0 {
		t.Fatalf("the work account is %s, expected it to be overdrawn", s.Accounts.WorkAccount)
	}
	found := false
	for _, flag := range s.Flags {
		if strings.Contains(flag, "more has been paid, deducted or recovered") {
			found = true
		}
	}
	if !found {
		t.Errorf("an overdrawn work account is not flagged: %v", s.Flags)
	}
}

func TestSettlingAnOrderThatIsNotOnTheLedgerIsAnError(t *testing.T) {
	if _, err := fixture(t).Settle("WO-99", day(fixtureToday)); err == nil {
		t.Error("a statement was produced for an order that does not exist")
	}
}

// A withholding threshold is tested against the year's certified work, and the
// window is the user's own: the two markets this tool serves do not start a
// tax year on the same day and the tool asserts neither.
func TestYearToDateGrossIsSummedOverTheUsersOwnWindow(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	mustAppend(t, r, measure("B", "40", "2026-06-12"), fixtureToday)

	total, err := r.YearToDateGross("SC-04", day("2026-04-01"), day("2027-03-31"))
	if err != nil {
		t.Fatalf("YearToDateGross: %v", err)
	}
	if total != mustMoney("41260") {
		t.Errorf("the year to date is %s, want 41,260.00", total)
	}
	narrow, err := r.YearToDateGross("SC-04", day("2026-06-11"), day("2026-06-30"))
	if err != nil {
		t.Fatalf("YearToDateGross: %v", err)
	}
	if narrow != mustMoney("12400") {
		t.Errorf("the narrow window is %s, want 12,400.00", narrow)
	}
	if other, _ := r.YearToDateGross("SC-07", Date{}, Date{}); other != 0 {
		t.Errorf("a different contractor's work was counted: %s", other)
	}
}

// Payments to a contractor in India: 1%, on a single payment above 30,000 or a
// tax year above 1,00,000. Either is enough.
func TestEitherThresholdIsEnough(t *testing.T) {
	w := Withholding{Active: true, Label: ContractorLabel2025, BasisPoints: 100,
		PerPaymentThreshold: mustMoney("30000"), YearThreshold: mustMoney("100000")}
	cases := []struct {
		name    string
		gross   string
		earlier []Money
		want    string
	}{
		{"one payment above its limit, the year far below", "40000", nil, "400"},
		{"exactly the single limit", "30000", nil, "0"},
		{"one rupee above it", "30001", nil, "300.01"},
		{"exactly the year limit", "30000", []Money{mustMoney("40000"), mustMoney("30000")}, "0"},
		// 1 + the 60,000 never taxed; the 40,000 was taxed when it was paid.
		{"one rupee above the year limit", "1", []Money{mustMoney("40000"), mustMoney("30000"), mustMoney("30000")}, "600.01"},
		{"after the year limit, only this payment", "10000", []Money{mustMoney("60000"), mustMoney("60000")}, "100"},
	}
	for _, c := range cases {
		got, reason, err := w.Due(mustMoney(c.gross), c.earlier)
		if err != nil || got != mustMoney(c.want) {
			t.Errorf("%s: %s, want %s (%s, %v)", c.name, got, c.want, reason, err)
		}
	}
}

func TestEarlierPaymentsAreSplitWhereMoneyWentOut(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "10", "2026-06-10"), fixtureToday)
	mustAppend(t, r, measure("A", "20", "2026-06-11"), fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindPayment, Amount: mustMoney("5000"), On: day("2026-06-12")}, fixtureToday)
	third := mustAppend(t, r, measure("A", "30", "2026-06-13"), fixtureToday)
	got, unpaid, err := r.workByPayment("SC-04", day("2026-04-01"), day("2027-03-31"))
	if err != nil || !unpaid || len(got) != 2 || got[0] != mustMoney("7215") || got[1] != mustMoney("7215") {
		t.Fatalf("payments %v, %v", got, err)
	}
	// The next payment is for the work not paid yet, so that is not an earlier one.
	if earlier, err := r.EarlierPayments("sc-04", day("2026-04-01"), day("2027-03-31")); err != nil || len(earlier) != 1 {
		t.Errorf("earlier payments %v, %v", earlier, err)
	}
	if _, err := r.Reverse(third.Seq, "measured twice", day(fixtureToday)); err != nil {
		t.Fatal(err)
	}
	if got, _, _ = r.workByPayment("SC-04", day("2026-04-01"), day("2027-03-31")); len(got) != 2 || got[1] != 0 {
		t.Errorf("a cancelled measurement still counts: %v", got)
	}
}

// contractorTax is 1% on a payment above 30,000 or a year above 1,00,000.
func contractorTax(r *Register) {
	r.Settings.Withholding = Withholding{Active: true, Label: ContractorLabel2025, BasisPoints: 100, Confirmed: true,
		Source: "our CA", PerPaymentThreshold: mustMoney("30000"), YearThreshold: mustMoney("100000")}
}

// Work paid for week by week in advance, with no payment line in between, is
// not one large payment.
func TestAdvancesEndAPaymentToo(t *testing.T) {
	r := fixture(t)
	line := func(kind Kind, on, amount string) {
		mustAppend(t, r, Entry{Order: "WO-21", Kind: kind, Amount: mustMoney(amount), On: day(on)}, fixtureToday)
	}
	for _, d := range []string{"2026-06-03", "2026-06-10", "2026-06-17"} {
		line(KindAdvance, d, "14000")
		mustAppend(t, r, measure("A", "60", d), fixtureToday) // 14,430, less 5% retention
	}
	got, _, err := r.workByPayment("SC-04", day("2026-04-01"), day("2027-03-31"))
	if err != nil || len(got) != 3 {
		t.Fatalf("three weeks in advance: %v, %v", got, err)
	}
}

// Withholding that is switched on must show on the statement: the tool never
// deducts it, so silence reads as if there were none.
func TestTheStatementSaysWhatToWithhold(t *testing.T) {
	r := fixture(t)
	contractorTax(r)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday) // 28,860
	s := mustSettle(t, r, "WO-21", fixtureToday)
	if len(s.Flags) != 0 || !strings.Contains(strings.Join(s.Narrative, " "), "Nothing to withhold so far") {
		t.Fatalf("below both thresholds: flags %v, narrative %v", s.Flags, s.Narrative)
	}
	mustAppend(t, r, measure("B", "40", "2026-06-12"), fixtureToday) // 41,260 in one payment
	s = mustSettle(t, r, "WO-21", fixtureToday)
	if len(s.Flags) != 1 || !strings.Contains(s.Flags[0], "TDS u/s 393(1), Table Sl. No. 6(i) at 1% on ₹41,260.00 is ₹412.60") ||
		!strings.Contains(s.Flags[0], "post it as a deduction line") || !strings.Contains(s.Flags[0], "No PAN is recorded") {
		t.Fatalf("above the single threshold: %v", s.Flags)
	}
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindDeduct, Amount: mustMoney("412.60"), Note: "TDS", On: day("2026-06-13")}, fixtureToday)
	if s = mustSettle(t, r, "WO-21", fixtureToday); len(s.Flags) != 0 || !strings.Contains(strings.Join(s.Narrative, " "), "Check that the tax is one of them") {
		t.Errorf("deducted: flags %v, narrative %v", s.Flags, s.Narrative)
	}
	r.Settings.Withholding.Active = false
	if s = mustSettle(t, r, "WO-21", fixtureToday); strings.Contains(strings.Join(s.Narrative, " "), "withhold") {
		t.Errorf("withholding is off: %v", s.Narrative)
	}
}

func TestLookingBackLeavesLaterLinesOut(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "10", "2026-06-10"), fixtureToday)
	mustAppend(t, r, measure("A", "20", "2026-06-11"), fixtureToday)
	if s := mustSettle(t, r, "WO-21", "2026-06-10"); s.Accounts.Earned != mustMoney("2405") {
		t.Errorf("as at 10 June: %s earned, want 2,405.00", s.Accounts.Earned)
	}
	if s := mustSettle(t, r, "WO-21", fixtureToday); s.Accounts.Earned != mustMoney("7215") {
		t.Errorf("today: %s earned", s.Accounts.Earned)
	}
}

func TestTheTaxYearStartsWhereTheMarketStartsIt(t *testing.T) {
	for _, c := range []struct {
		currency Currency
		on, want string
	}{{INR, "2026-03-31", "2025-04-01"}, {INR, "2026-04-01", "2026-04-01"}, {PHP, "2026-03-31", "2026-01-01"}} {
		if got := TaxYearStart(c.currency, day(c.on)); got != day(c.want) {
			t.Errorf("%s on %s: %s, want %s", c.currency, c.on, got, c.want)
		}
	}
}

func TestTheLabelFollowsTheAct(t *testing.T) {
	r := fixture(t)
	r.Settings.Withholding = Withholding{Active: true, Label: ContractorLabel2025, BasisPoints: 100}
	for on, want := range map[string]string{"2026-03-31": `"TDS u/s 194C"`, "2026-04-01": `"TDS u/s 393(1), Table Sl. No. 6(i)"`} {
		if s := mustSettle(t, r, "WO-21", on); !strings.Contains(s.DraftReasons[0], want) {
			t.Errorf("%s: %s", on, s.DraftReasons[0])
		}
	}

	// A saved label is never changed for the user; they are told.
	old := Withholding{Label: "TDS u/s 194C"}
	if old.LabelFor(day("2026-03-01"), day("2026-12-22")) != "TDS u/s 194C" {
		t.Error("the user's own label was changed")
	}
	if old.LabelNotice(day("2026-03-31")) != "" || old.LabelNotice(day("2026-04-01")) == "" {
		t.Error("the notice does not start on 1 April 2026")
	}
}
