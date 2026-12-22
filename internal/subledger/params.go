package subledger

import (
	"fmt"
	"strings"
)

// Every number in this file is either a structural limit of the tool or a
// default the user changes. None of it is a statutory rate, a threshold or a
// deadline quoted from anywhere, because this tool quotes none: a deduction
// rate on a contractor's bill depends on the market, the year, the status of
// the payee and whether a permanent account number was furnished at all, and
// anything hardcoded here would be wrong somewhere on the day it shipped.

const (
	// DefaultWriteUpDays is how far back a line may be dated. A site office
	// writes the book up weekly; a month gives room for that without leaving
	// the ledger open to a measurement being slipped in behind a settlement
	// that has already been handed over.
	DefaultWriteUpDays = 31
	// MaxWriteUpDays caps that window. A ledger that can be dated a year back
	// is not a contemporaneous record of anything.
	MaxWriteUpDays = 185

	// DefaultRetentionBps is nought. The tool withholds nothing it was not
	// told to withhold: retention is a term of the work order, and a tool that
	// volunteers a deduction from a petty contractor's bill has done harm.
	DefaultRetentionBps int64 = 0
	// MaxRetentionBps is the largest retention this tool will accept on a work
	// order — twenty per cent. Anything above it is a mistyped figure, and the
	// cap is also what stops a retention wiping out a bill entirely.
	MaxRetentionBps int64 = 2000
	// MaxWithholdingBps caps a withholding rate at fifty per cent, which is
	// well above any rate in use and catches a percentage typed into a
	// basis-points field.
	MaxWithholdingBps int64 = 5000

	// MaxLineAmount is the largest amount one entry may carry: a thousand
	// crore in minor units. No sub-contractor bill is near it, and capping it
	// is what lets the ledger sum a lifetime of entries into an int64 without
	// ever having to think about overflow at the call sites.
	MaxLineAmount Money = 1_000_000_000_000
	// MaxRate is the largest rate a work-order item may carry, in minor units
	// per whole unit: a crore a unit. Together with MaxQty it keeps every
	// extension inside an int64.
	MaxRate Money = 10_000_000_00
	// MaxQty is the largest measured quantity one line may carry, in
	// thousandths: a million units.
	MaxQty Qty = 1_000_000 * QtyScale
)

// CheckCurrentRules is the label every figure in this tool that came from
// outside it carries — in the interface, in the exports, in the CSV and in the
// README. It is not decoration. A contractor withholding rate and the
// threshold it bites at are set by the finance legislation of the year and by
// regulations under it; the figures move, and a tool that prints one without
// this sentence beside it is inviting somebody to rely on it.
const CheckCurrentRules = "check current rules"

// Withholding is tax deducted or withheld at source on a payout, entirely as
// the user configures it.
//
// The tool ships it switched off, with no rate and no threshold. It computes
// what the user's own figures produce, it says every time it does so that the
// figures are the user's, and it asserts no rate, no threshold and no
// effective date of its own. Two real hooks are named — see WithholdingHooks —
// but naming a provision is not the same as quoting a rate under it, and this
// tool does the first and refuses the second.
type Withholding struct {
	// Active switches the deduction on. Off by default.
	Active bool `json:"active"`
	// Label is what goes on the settlement statement: ContractorLabel2025, "EWT
	// per RR 2-98", whatever the user's own accountant told them to write.
	Label string `json:"label"`
	// BasisPoints is the rate in hundredths of a per cent: 100 is 1%, 200 is
	// 2%. Basis points because the rates in use are quoted in halves and
	// quarters of a per cent.
	BasisPoints int64 `json:"basisPoints"`
	// PerPaymentThreshold brings in a single payment above it, whatever the
	// year's total. Nought means the user has set no such threshold.
	PerPaymentThreshold Money `json:"perPaymentThreshold"`
	// YearThreshold is the aggregate for the tax year that, once passed, brings
	// every payment of the year into withholding. Nought means no such threshold.
	YearThreshold Money `json:"yearThreshold"`
	// Source is where the user got the rate and the threshold: the circular,
	// the regulation, the date on it, or the name of the person who told them.
	// It is printed beside every figure the deduction produces.
	Source string `json:"source"`
	// Confirmed is the user stating that they have checked the rate and the
	// threshold above against the current rules. Until it is set, every
	// statement the tool produces is stamped DRAFT and refuses to be marked
	// final — an unverified rate is a structural block here, not a footnote.
	Confirmed bool `json:"confirmed"`
}

// WithholdingHook names a real provision a user may be withholding under, with
// no rate and no threshold attached to it.
type WithholdingHook struct {
	// Market is "IN" or "PH".
	Market string `json:"market"`
	// Label is the suggested statement label.
	Label string `json:"label"`
	// Provision is the instrument, named exactly as far as it can be named
	// with confidence and no further.
	Provision string `json:"provision"`
	// Note says what the tool does not know about it.
	Note string `json:"note"`
}

// WithholdingHooks are the two provisions this tool offers as a starting
// label. Each is a name the user can look up; none carries a rate, a threshold
// or an effective date, because those are exactly the figures that move.
func WithholdingHooks() []WithholdingHook {
	return []WithholdingHook{
		{
			Market:    "IN",
			Label:     ContractorLabel2025,
			Provision: "Section 393(1), Table Sl. No. 6(i), of the Income-tax Act, 2025, for a credit or payment from 1 April 2026; section 194C of the Income-tax Act, 1961 before that — deduction of tax at source on payments to contractors.",
			Note: "This is the one a payment to a building sub-contractor is normally deducted under, with payment code 1023 " +
				"when the sub-contractor is an individual or HUF and 1024 for anyone else. A company, firm or society must " +
				"deduct. An individual or HUF deducts only if last year's turnover was above ₹1 crore (business) or ₹50 lakh " +
				"(profession); below that, leave withholding off. Either threshold is enough on its own. " +
				"This tool ships no rate and no threshold for it: both depend on the status of the payee, on whether a " +
				"permanent account number was furnished, and on the finance legislation of the year. Enter the figures " +
				"your own adviser gave you and record where they came from.",
		},
		{
			Market:    "PH",
			Label:     "EWT (expanded withholding tax)",
			Provision: "Expanded withholding tax on income payments to contractors, under the National Internal Revenue Code as implemented by Revenue Regulations No. 2-98, as amended",
			Note: "RR 2-98 is the regulation that governs creditable withholding at source and it has been amended many " +
				"times. This tool ships no rate and no threshold for it. The certificate you issue against what you " +
				"withhold is BIR Form 2307; a companion Open MSME tool tracks those certificates.",
		},
	}
}

// Validate keeps a typo from producing an absurd deduction. Somebody who means
// 2% and types 2 into a basis-points field gets 0.02%, which is harmless;
// somebody who types 200 into a percentage field would get 200%.
func (w Withholding) Validate() error {
	if w.BasisPoints < 0 || w.BasisPoints > MaxWithholdingBps {
		return fmt.Errorf("a withholding rate of %d basis points is not a rate this tool will apply; basis points are hundredths of a per cent, so 2%% is 200", w.BasisPoints)
	}
	if w.PerPaymentThreshold < 0 || w.YearThreshold < 0 {
		return fmt.Errorf("a threshold cannot be negative")
	}
	if len(w.Label) > 120 || len(w.Source) > 400 {
		return fmt.Errorf("that withholding label or source note is too long for a statement line")
	}
	if w.Active && w.BasisPoints == 0 {
		return fmt.Errorf("withholding is switched on with a rate of nought; enter the rate your own adviser gave you, or switch it off")
	}
	if w.Confirmed && strings.TrimSpace(w.Source) == "" {
		return fmt.Errorf("say where the rate and threshold came from before confirming them; a confirmed figure with no source is the same guess with a tick beside it")
	}
	return nil
}

// Unverified reports whether the tool is applying a figure nobody has checked.
// While this is true every statement is stamped DRAFT.
func (w Withholding) Unverified() bool { return w.Active && !w.Confirmed }

// NewTaxActFrom is the day the Income-tax Act 2025 took over from the 1961 Act.
// The earlier of credit or payment decides: up to 31 March 2026 a payment to a
// contractor is under section 194C, from this day under section 393(1), Table
// Sl. No. 6(i). Checked 22 December 2026:
// https://www.incometax.gov.in/iec/foportal/help/all-topics/e-filing-services/tds-compliance
var NewTaxActFrom = Date{Year: 2026, Month: 4, Day: 1}

// The names of the contractor provision in the two Acts, as a statement label.
const (
	ContractorLabel1961 = "TDS u/s 194C"
	ContractorLabel2025 = "TDS u/s 393(1), Table Sl. No. 6(i)"
)

// LabelFor is the label for payments from one day to another. A user who takes
// the 2025 name still gets the old name for the old Act's period, and both for
// one that runs across 1 April 2026. Any other label is printed as typed.
func (w Withholding) LabelFor(from, to Date) string {
	switch {
	case w.Label != ContractorLabel2025 || !from.Before(NewTaxActFrom):
		return strings.TrimSpace(w.Label)
	case to.Before(NewTaxActFrom):
		return ContractorLabel1961
	}
	return ContractorLabel1961 + " to 31 March 2026, then " + ContractorLabel2025
}

// LabelNotice says when the saved label names a section that has been replaced.
// The label is the user's, so it is never changed for them. Empty when there is
// nothing to say.
func (w Withholding) LabelNotice(today Date) string {
	plain := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(w.Label))
	if today.Before(NewTaxActFrom) || !strings.Contains(plain, "194C") {
		return ""
	}
	return fmt.Sprintf("Your withholding label, %q, names section 194C of the Income-tax Act, 1961. Since 1 April 2026 the same rule is section 393(1), Table Sl. No. 6(i), of the Income-tax Act, 2025. With the new label, statements go on printing the old one for the days up to 31 March 2026.", w.Label)
}

// TaxYearStart is the first day of the tax year a day falls in: 1 April in
// India, 1 January in the Philippines.
func TaxYearStart(c Currency, on Date) Date {
	if c == PHP {
		return Date{Year: on.Year, Month: 1, Day: 1}
	}
	if on.Month < 4 {
		return Date{Year: on.Year - 1, Month: 4, Day: 1}
	}
	return Date{Year: on.Year, Month: 4, Day: 1}
}

// TaxedBase is how much of one tax year's payments the thresholds bring in.
// Either one is enough. A payment above the per-payment threshold is taxed on
// its own. Once the year's total is above the year threshold every payment of
// the year is taxed, the earlier ones too. With no threshold set, everything is.
// The rule for contractors in India, before and after 1 April 2026: s.194C(5),
// now s.393(1), with a worked example of the catch-up.
// https://taxguru.in/income-tax/section-194c-tds-payment-contractor.html
// https://www.aubsp.com/income-tax-act-2025-section-393
func (w Withholding) TaxedBase(payments []Money) (Money, error) {
	var total, single Money
	var err error
	for _, p := range payments {
		if total, err = AddMoney(total, p); err != nil {
			return 0, err
		}
		if w.PerPaymentThreshold > 0 && p > w.PerPaymentThreshold {
			single += p
		}
	}
	if (w.PerPaymentThreshold == 0 && w.YearThreshold == 0) || (w.YearThreshold > 0 && total > w.YearThreshold) {
		return max(total, 0), nil
	}
	return single, nil
}

// Due works out what the user's own figures say should be withheld from a
// payout of this size, given the contractor's earlier payments in the tax
// year. It returns the amount and the reason, and the reason always names the
// user's figures rather than any authority's, because they are the user's.
func (w Withholding) Due(gross Money, earlier []Money) (Money, string, error) {
	if !w.Active || w.BasisPoints == 0 || gross <= 0 {
		return 0, "no withholding is configured", nil
	}
	before, err := w.TaxedBase(earlier)
	if err != nil {
		return 0, "", err
	}
	base, err := w.TaxedBase(append(append([]Money{}, earlier...), gross))
	if err != nil {
		return 0, "", err
	}
	base -= before
	if base <= 0 {
		return 0, fmt.Sprintf("within the thresholds you set (%s for one payment, %s for the tax year; 0.00 means none) — %s",
			w.PerPaymentThreshold, w.YearThreshold, CheckCurrentRules), nil
	}
	amount, err := ApplyRate(base, w.BasisPoints)
	if err != nil {
		return 0, "", err
	}
	label := strings.TrimSpace(w.Label)
	if label == "" {
		label = "withholding"
	}
	source := strings.TrimSpace(w.Source)
	if source == "" {
		source = "no source recorded"
	}
	caughtUp := ""
	if base > gross {
		caughtUp = fmt.Sprintf(" and on %s paid earlier in the tax year, because the year threshold is passed", base-gross)
	}
	return amount, fmt.Sprintf("%s at %s on this payout%s, at the rate you set (%s) — %s",
		label, FormatBasisPoints(w.BasisPoints), caughtUp, source, CheckCurrentRules), nil
}

// FormatBasisPoints renders a rate the way it is quoted: 500 reads 5%, 750
// reads 7.5%, 125 reads 1.25%.
func FormatBasisPoints(bps int64) string {
	sign := ""
	if bps < 0 {
		sign, bps = "-", -bps
	}
	whole, frac := bps/100, bps%100
	switch {
	case frac == 0:
		return fmt.Sprintf("%s%d%%", sign, whole)
	case frac%10 == 0:
		return fmt.Sprintf("%s%d.%d%%", sign, whole, frac/10)
	default:
		return fmt.Sprintf("%s%d.%02d%%", sign, whole, frac)
	}
}

// Settings are the ledger's own parameters, all of them the user's.
type Settings struct {
	// Builder is the name that goes at the head of a settlement statement.
	Builder string `json:"builder"`
	// Site is the project or site the ledger covers, printed beside it.
	Site     string   `json:"site"`
	Currency Currency `json:"currency"`
	// WriteUpDays is how far back an entry may be dated.
	WriteUpDays int         `json:"writeUpDays"`
	Withholding Withholding `json:"withholding"`
}

// DefaultSettings is what a fresh ledger starts with: the rupee, a month of
// write-up room, and no withholding, because that last one is not ours to
// assume.
func DefaultSettings() Settings {
	return Settings{Currency: INR, WriteUpDays: DefaultWriteUpDays}
}

// Validate checks the settings as a set and returns the first thing wrong.
func (s *Settings) Validate() error {
	currency, err := ParseCurrency(string(s.Currency))
	if err != nil {
		return err
	}
	s.Currency = currency
	if s.WriteUpDays < 1 || s.WriteUpDays > MaxWriteUpDays {
		return fmt.Errorf("the write-up window must be between 1 and %d days; a ledger that can be dated a year back is not a contemporaneous record", MaxWriteUpDays)
	}
	if len(s.Builder) > 160 || len(s.Site) > 160 {
		return fmt.Errorf("that name is too long for a statement heading")
	}
	return s.Withholding.Validate()
}

// Normalise fills in anything a hand-edited or older data file left out.
func (s *Settings) Normalise() {
	if s.Currency == "" {
		s.Currency = INR
	}
	if s.WriteUpDays <= 0 || s.WriteUpDays > MaxWriteUpDays {
		s.WriteUpDays = DefaultWriteUpDays
	}
}
