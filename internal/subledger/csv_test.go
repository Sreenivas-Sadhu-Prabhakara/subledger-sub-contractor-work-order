package subledger

import (
	"encoding/csv"
	"strings"
	"testing"
)

func TestLedgerCSVCarriesTheSnapshotAndTheDerivedRetention(t *testing.T) {
	r := fixture(t)
	bill := mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindAdvance, Amount: mustMoney("15000"),
		On: day("2026-06-05"), Ref: "cash, site book"}, fixtureToday)
	if _, err := r.Reverse(bill.Seq, "wrong slab", day(fixtureToday)); err != nil {
		t.Fatalf("Reverse: %v", err)
	}

	var out strings.Builder
	if err := WriteLedgerCSV(&out, r, ""); err != nil {
		t.Fatalf("WriteLedgerCSV: %v", err)
	}
	rows, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
	if err != nil {
		t.Fatalf("the export is not valid CSV: %v", err)
	}
	if len(rows) != 4 {
		t.Fatalf("the export has %d rows, want a header and three entries", len(rows))
	}
	header := rows[0]
	index := map[string]int{}
	for i, name := range header {
		index[name] = i
	}
	for _, needed := range []string{"rate", "retention_withheld", "reversed_by_seq", "write_up_lag_days", "contractor"} {
		if _, ok := index[needed]; !ok {
			t.Fatalf("the export has no %s column: %v", needed, header)
		}
	}

	measured := rows[1]
	if measured[index["rate"]] != "240.50" {
		t.Errorf("the measurement exports rate %q, want the snapshotted 240.50", measured[index["rate"]])
	}
	if measured[index["retention_withheld"]] != "1443.00" {
		t.Errorf("the measurement exports retention %q, want 1443.00", measured[index["retention_withheld"]])
	}
	if measured[index["reversed_by_seq"]] == "" {
		t.Error("the reversed measurement does not say which line cancelled it")
	}
	if measured[index["contractor"]] != "SC-04" {
		t.Errorf("the measurement exports contractor %q", measured[index["contractor"]])
	}

	correction := rows[3]
	if correction[index["retention_withheld"]] != "-1443.00" {
		t.Errorf("the correction exports retention %q, want -1443.00 so the two cancel", correction[index["retention_withheld"]])
	}
}

// The order filter is a real filter, not a silent "everything". A blank value
// is the server's problem to reject; here the contract is simply that naming
// an order narrows the export to it.
func TestLedgerCSVFiltersByWorkOrder(t *testing.T) {
	r := fixture(t)
	mustIssue(t, r, WorkOrder{
		Number: "WO-31", Contractor: "SC-07", Scope: "Plumbing attendance, day rate",
		IssuedOn: day(fixtureIssued),
		Items:    []Item{{Ref: "A", Desc: "Plumber, day rate", Unit: UnitDay, Rate: mustMoney("950")}},
	})
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-31", Kind: KindMeasure, Item: "A",
		Qty: MustParseQty("6"), On: day("2026-06-15")}, fixtureToday)

	var out strings.Builder
	if err := WriteLedgerCSV(&out, r, "wo 31"); err != nil {
		t.Fatalf("WriteLedgerCSV: %v", err)
	}
	rows, err := csv.NewReader(strings.NewReader(out.String())).ReadAll()
	if err != nil {
		t.Fatalf("the export is not valid CSV: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("the filtered export has %d rows, want a header and one entry", len(rows))
	}
	if rows[1][1] != "WO-31" {
		t.Errorf("the filtered export carries %q", rows[1][1])
	}
}

func TestSettlementCSVStatesThatTheLayoutIsThisToolsOwn(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, measure("A", "120", "2026-06-10"), fixtureToday)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindAdvance, Amount: mustMoney("10000"),
		On: day("2026-06-05")}, fixtureToday)

	var out strings.Builder
	if err := WriteSettlementCSV(&out, mustSettle(t, r, "WO-21", fixtureToday)); err != nil {
		t.Fatalf("WriteSettlementCSV: %v", err)
	}
	text := out.String()
	if _, err := csv.NewReader(strings.NewReader(text)).ReadAll(); err == nil {
		// A statement is a sequence of labelled sections of differing widths,
		// which encoding/csv reads only with FieldsPerRecord disabled. That is
		// expected; the check below is what matters.
		_ = err
	}
	for _, needed := range []string{
		"Settlement statement", "Advance account", "not covered by measured work",
		"retention release event", "this tool's own",
	} {
		if !strings.Contains(text, needed) {
			t.Errorf("the settlement export is missing %q", needed)
		}
	}
	if !strings.Contains(text, "17417.00") {
		t.Errorf("the settlement export does not carry the net figure:\n%s", text)
	}
}

func TestSettlementCSVOfAnUnmeasuredOrderSaysSoRatherThanShowingNought(t *testing.T) {
	r := fixture(t)
	mustAppend(t, r, Entry{Order: "WO-21", Kind: KindAdvance, Amount: mustMoney("15000"),
		On: day("2026-06-05")}, fixtureToday)

	var out strings.Builder
	if err := WriteSettlementCSV(&out, mustSettle(t, r, "WO-21", fixtureToday)); err != nil {
		t.Fatalf("WriteSettlementCSV: %v", err)
	}
	text := out.String()
	if !strings.Contains(text, "nothing-measured") {
		t.Error("the export does not carry the nothing-measured outcome")
	}
	if !strings.Contains(text, "Nothing has been measured") {
		t.Error("the export does not say in words that nothing has been measured")
	}
}
