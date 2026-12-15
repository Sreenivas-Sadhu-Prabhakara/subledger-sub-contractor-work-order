package subledger

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
)

// The two layouts in this file are **this tool's own**. Neither is a
// prescribed form, a statutory register or a payer export, and nothing here
// should be filed as one. They exist so the ledger can be read in a
// spreadsheet, kept with the job file and handed to an accountant, and they
// are defined here and nowhere else.
//
// Amounts are written as plain decimals with two places and no symbol and no
// grouping, which is the form a spreadsheet parses as a number and sorts
// correctly. The minor-unit integers the tool computes in are the authority;
// these are a rendering of them.

// LedgerCSVHeader is the column layout of the ledger export.
var LedgerCSVHeader = []string{
	"seq", "order", "contractor", "kind", "event_date", "posted_date", "write_up_lag_days",
	"item", "unit", "quantity", "rate", "amount", "retention_rate_pct", "retention_withheld",
	"event", "reference", "note", "corrects_seq", "reversed_by_seq", "reason",
}

// WriteLedgerCSV writes every entry, or only those against one work order when
// order is not empty.
//
// Each line carries the retention derived from its own snapshotted rate, so
// the export shows where the retention came from rather than only the total.
func WriteLedgerCSV(w io.Writer, r *Register, order string) error {
	writer := csv.NewWriter(w)
	if err := writer.Write(LedgerCSVHeader); err != nil {
		return err
	}
	order = NormaliseCode(order)
	for _, e := range r.Entries {
		if order != "" && e.Order != order {
			continue
		}
		contractor := ""
		if wo, ok := r.Order(e.Order); ok {
			contractor = wo.Contractor
		}
		retention, err := e.Retention()
		if err != nil {
			return err
		}
		reversedBy := ""
		if by, ok := r.Reversed(e.Seq); ok {
			reversedBy = strconv.Itoa(by)
		}
		corrects := ""
		if e.Corrects != 0 {
			corrects = strconv.Itoa(e.Corrects)
		}
		retentionRate := ""
		if e.RetentionBps != 0 {
			retentionRate = FormatBasisPoints(e.RetentionBps)
		}
		row := []string{
			strconv.Itoa(e.Seq), e.Order, contractor, string(e.Kind),
			e.On.String(), e.PostedOn.String(), strconv.Itoa(e.WriteUpLag()),
			e.Item, string(e.Unit), e.Qty.String(), e.Rate.String(), e.Amount.String(),
			retentionRate, retention.String(),
			e.Event, e.Ref, e.Note, corrects, reversedBy, e.Reason,
		}
		if err := writer.Write(row); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

// WriteSettlementCSV writes one settlement statement: the heading, the items,
// the arithmetic and the retention history, in the order they are read.
//
// It is a statement, not a table, so the file is a sequence of labelled
// sections rather than one rectangle. A spreadsheet opens it; a parser should
// use the JSON API instead.
func WriteSettlementCSV(w io.Writer, s Settlement) error {
	writer := csv.NewWriter(w)
	rows := [][]string{
		{"Settlement statement", s.Order.Number},
		{"builder", s.Builder},
		{"site", s.Site},
		{"contractor", s.Payee.Code + " " + s.Payee.Name},
		{"trade", s.Payee.Trade},
		{"scope", s.Order.Scope},
		{"issued on", s.Order.IssuedOn.String()},
		{"as at", s.AsOf.String()},
		{"currency", string(s.Currency) + " (amounts in whole " + s.Currency.MinorName() + ", shown as decimals)"},
		{"retention rate", s.Retention.RateDisplay},
		{"retention release event", s.Retention.Event},
		{"closed", boolWord(s.Closed), s.ClosedOn.String(), s.CloseEvent},
		{"outcome", string(s.Outcome), s.Outcome.Label()},
		{"headline", s.Headline},
	}
	if s.Draft {
		rows = append(rows, []string{"DRAFT", "this statement rests on a figure that has not been confirmed against current rules"})
		for _, reason := range s.DraftReasons {
			rows = append(rows, []string{"DRAFT", reason})
		}
	}
	rows = append(rows, []string{}, []string{"Items"},
		[]string{"ref", "description", "unit", "rate_at_issue", "rate_now", "ordered_qty", "measured_qty", "earned", "retention", "status"})
	for _, item := range s.Items {
		rows = append(rows, []string{
			item.Ref, item.Desc, string(item.Unit), item.IssueRate.String(), item.RateNow.String(),
			item.OrderedQty.String(), item.MeasuredQty.String(), item.Earned.String(),
			item.Retention.String(), item.Status,
		})
	}

	rows = append(rows, []string{}, []string{"Statement"},
		[]string{"label", "role", "amount", "from_entries", "note"})
	for _, line := range s.Lines {
		rows = append(rows, []string{line.Label, line.Role, line.Amount.String(), joinSeqs(line.Sources), line.Note})
	}

	rows = append(rows, []string{}, []string{"Retention"},
		[]string{"seq", "kind", "date", "amount", "event", "reversed"})
	for _, event := range s.Retention.History {
		rows = append(rows, []string{
			strconv.Itoa(event.Seq), string(event.Kind), event.On.String(),
			event.Amount.String(), event.Event, boolWord(event.Reversed),
		})
	}
	rows = append(rows, []string{"held", "", "", s.Retention.Held.String(), s.Retention.HeldAsText})

	rows = append(rows, []string{}, []string{"Advance account"},
		[]string{"advanced", s.Advance.Advanced.String()},
		[]string{"recovered", s.Advance.Recovered.String()},
		[]string{"outstanding", s.Advance.Outstanding.String()},
		[]string{"covered by measured work", s.Advance.RecoverableNow.String()},
		[]string{"not covered by measured work", s.Advance.NotCoveredByWork.String()})

	if len(s.Narrative) > 0 {
		rows = append(rows, []string{}, []string{"Notes"})
		for _, text := range s.Narrative {
			rows = append(rows, []string{text})
		}
	}
	if len(s.Flags) > 0 {
		rows = append(rows, []string{}, []string{"Flags"})
		for _, text := range s.Flags {
			rows = append(rows, []string{text})
		}
	}
	if len(s.FinalBlockers) > 0 {
		rows = append(rows, []string{}, []string{"Not a final settlement because"})
		for _, text := range s.FinalBlockers {
			rows = append(rows, []string{text})
		}
	}
	rows = append(rows, []string{},
		[]string{"This layout is this tool's own. It is not a prescribed form or a statutory register; check anything you file against the current prescribed form."})

	for _, row := range rows {
		if err := writer.Write(row); err != nil {
			return err
		}
	}
	writer.Flush()
	return writer.Error()
}

func boolWord(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

func joinSeqs(seqs []int) string {
	out := ""
	for i, seq := range seqs {
		if i > 0 {
			out += " "
		}
		out += fmt.Sprintf("%d", seq)
	}
	return out
}
