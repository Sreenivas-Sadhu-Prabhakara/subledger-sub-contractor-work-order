package main

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"

	"github.com/sreenivas-sadhu-prabhakara/subledger-sub-contractor-work-order/internal/subledger"
)

// maxBodyBytes caps every request body. The interface never sends anything
// large; a work order with two hundred items is well inside this.
const maxBodyBytes = 2 << 20 // 2 MiB

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin: the interface is served from the binary and talks
// to /api on the same loopback address. There is no other origin involved and
// no outbound request of any kind.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux()}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A local tool still sets the headers that stop a stray page in another
	// tab from reading what somebody's sub-contractors are owed.
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/panel", s.handlePanel)
	s.mux.HandleFunc("GET /api/entries", s.handleEntries)
	s.mux.HandleFunc("GET /api/accounts", s.handleAccounts)
	s.mux.HandleFunc("GET /api/settlement", s.handleSettlement)
	s.mux.HandleFunc("GET /api/rate", s.handleRate)
	s.mux.HandleFunc("GET /api/withholding", s.handleWithholding)
	s.mux.HandleFunc("GET /api/ledger.csv", s.handleLedgerCSV)
	s.mux.HandleFunc("GET /api/settlement.csv", s.handleSettlementCSV)

	s.mux.HandleFunc("POST /api/contractor", s.handleAddContractor)
	s.mux.HandleFunc("POST /api/order", s.handleIssueOrder)
	s.mux.HandleFunc("POST /api/entry", s.handleAppendEntry)
	s.mux.HandleFunc("POST /api/reverse", s.handleReverse)
	s.mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
}

// ---------- reads ----------

type kindInfo struct {
	Code        subledger.Kind `json:"code"`
	Label       string         `json:"label"`
	NeedsAmount bool           `json:"needsAmount"`
	NeedsItem   bool           `json:"needsItem"`
	NeedsEvent  bool           `json:"needsEvent"`
}

type unitInfo struct {
	Code  subledger.Unit `json:"code"`
	Label string         `json:"label"`
}

type currencyInfo struct {
	Code      subledger.Currency `json:"code"`
	Label     string             `json:"label"`
	Symbol    string             `json:"symbol"`
	MinorName string             `json:"minorName"`
}

type stateResponse struct {
	Today       subledger.Date              `json:"today"`
	DataFile    string                      `json:"dataFile"`
	Settings    subledger.Settings          `json:"settings"`
	Contractors []subledger.Contractor      `json:"contractors"`
	Orders      []subledger.WorkOrder       `json:"orders"`
	Kinds       []kindInfo                  `json:"kinds"`
	Units       []unitInfo                  `json:"units"`
	Currencies  []currencyInfo              `json:"currencies"`
	Hooks       []subledger.WithholdingHook `json:"withholdingHooks"`
	Limits      limitsInfo                  `json:"limits"`
	// LabelNotice is set when the saved withholding label names a replaced
	// section; NewLabel is the label the user can take instead.
	LabelNotice string `json:"labelNotice"`
	NewLabel    string `json:"newLabel"`
}

type limitsInfo struct {
	MaxRetentionBps  int64  `json:"maxRetentionBps"`
	MaxWriteUpDays   int    `json:"maxWriteUpDays"`
	CheckCurrentRule string `json:"checkCurrentRules"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{
		Today:       subledger.Today(),
		DataFile:    s.store.Path(),
		Contractors: []subledger.Contractor{},
		Orders:      []subledger.WorkOrder{},
		Hooks:       subledger.WithholdingHooks(),
		Limits: limitsInfo{
			MaxRetentionBps:  subledger.MaxRetentionBps,
			MaxWriteUpDays:   subledger.MaxWriteUpDays,
			CheckCurrentRule: subledger.CheckCurrentRules,
		},
	}
	for _, k := range subledger.AllKinds() {
		out.Kinds = append(out.Kinds, kindInfo{
			Code: k, Label: k.Label(),
			NeedsAmount: k.NeedsAmount(), NeedsItem: k.NeedsItem(), NeedsEvent: k.NeedsEvent(),
		})
	}
	for _, u := range subledger.AllUnits() {
		out.Units = append(out.Units, unitInfo{Code: u, Label: u.Label()})
	}
	for _, c := range subledger.AllCurrencies() {
		out.Currencies = append(out.Currencies, currencyInfo{
			Code: c, Label: c.Label(), Symbol: c.Symbol(), MinorName: c.MinorName(),
		})
	}
	s.store.Read(func(ledger *subledger.Register) {
		out.Settings = ledger.Settings
		out.LabelNotice, out.NewLabel = ledger.Settings.Withholding.LabelNotice(subledger.Today()), subledger.ContractorLabel2025
		out.Contractors = append(out.Contractors, ledger.Contractors...)
		out.Orders = append(out.Orders, ledger.Orders...)
	})
	writeJSON(w, http.StatusOK, out)
}

type panelRow struct {
	Order      subledger.WorkOrder `json:"order"`
	Contractor string              `json:"contractor"`
	Trade      string              `json:"trade"`
	Closed     bool                `json:"closed"`
	Outcome    subledger.Outcome   `json:"outcome"`
	Headline   string              `json:"headline"`
	Accounts   subledger.Accounts  `json:"accounts"`
	Draft      bool                `json:"draft"`
	Flags      int                 `json:"flags"`
}

// handlePanel is the board: one row per work order, worst news first.
func (s *Server) handlePanel(w http.ResponseWriter, r *http.Request) {
	asOf, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	rows := []panelRow{}
	var failure error
	s.store.Read(func(ledger *subledger.Register) {
		for _, order := range ledger.Orders {
			statement, err := ledger.Settle(order.Number, asOf)
			if err != nil {
				failure = err
				return
			}
			rows = append(rows, panelRow{
				Order: order, Contractor: statement.Payee.Name, Trade: statement.Payee.Trade,
				Closed: statement.Closed, Outcome: statement.Outcome, Headline: statement.Headline,
				Accounts: statement.Accounts, Draft: statement.Draft, Flags: len(statement.Flags),
			})
		}
	})
	if failure != nil {
		writeError(w, http.StatusInternalServerError, failure)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"asOf": asOf, "rows": rows})
}

func (s *Server) handleEntries(w http.ResponseWriter, r *http.Request) {
	order, err := s.orderParam(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	type row struct {
		subledger.Entry
		Retention  subledger.Money `json:"retention"`
		ReversedBy int             `json:"reversedBy,omitempty"`
	}
	rows := []row{}
	var failure error
	s.store.Read(func(ledger *subledger.Register) {
		entries := ledger.Entries
		if order != "" {
			entries = ledger.EntriesFor(order)
		}
		for _, e := range entries {
			retention, err := e.Retention()
			if err != nil {
				failure = err
				return
			}
			by, _ := ledger.Reversed(e.Seq)
			rows = append(rows, row{Entry: e, Retention: retention, ReversedBy: by})
		}
	})
	if failure != nil {
		writeError(w, http.StatusInternalServerError, failure)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"order": order, "entries": rows})
}

func (s *Server) handleAccounts(w http.ResponseWriter, r *http.Request) {
	order, err := s.orderParam(r, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out subledger.Accounts
	var failure error
	s.store.Read(func(ledger *subledger.Register) {
		out, failure = ledger.Accounts(order)
	})
	if failure != nil {
		writeError(w, http.StatusInternalServerError, failure)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleSettlement(w http.ResponseWriter, r *http.Request) {
	statement, status, err := s.settlement(r)
	if err != nil {
		writeError(w, status, err)
		return
	}
	writeJSON(w, http.StatusOK, statement)
}

func (s *Server) settlement(r *http.Request) (subledger.Settlement, int, error) {
	order, err := s.orderParam(r, true)
	if err != nil {
		return subledger.Settlement{}, http.StatusBadRequest, err
	}
	asOf, err := asOfParam(r)
	if err != nil {
		return subledger.Settlement{}, http.StatusBadRequest, err
	}
	var out subledger.Settlement
	var failure error
	s.store.Read(func(ledger *subledger.Register) {
		out, failure = ledger.Settle(order, asOf)
	})
	if failure != nil {
		return subledger.Settlement{}, http.StatusNotFound, failure
	}
	return out, http.StatusOK, nil
}

type rateResponse struct {
	Order string          `json:"order"`
	Item  string          `json:"item"`
	On    subledger.Date  `json:"on"`
	Rate  subledger.Money `json:"rate"`
	Unit  subledger.Unit  `json:"unit"`
	// RevisedBySeq is the entry that set this rate, nought when the rate is
	// still the one the order was issued at.
	RevisedBySeq int `json:"revisedBySeq"`
	// IssueRate is what the order itself says, which never changes.
	IssueRate subledger.Money `json:"issueRate"`
	Note      string          `json:"note"`
}

// handleRate answers what rate a measurement dated on a given day would be
// taken at. The interface asks before it posts, so the clerk sees the figure
// that is about to be frozen onto the line rather than discovering it after.
func (s *Server) handleRate(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	order, err := s.orderParam(r, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	item := subledger.NormaliseCode(query.Get("item"))
	if item == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("name the item of the work order"))
		return
	}
	on, err := asOfParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	out := rateResponse{Order: order, Item: item, On: on}
	found := false
	s.store.Read(func(ledger *subledger.Register) {
		rate, unit, from, ok := ledger.RateAt(order, item, on)
		if !ok {
			return
		}
		found = true
		out.Rate, out.Unit, out.RevisedBySeq = rate, unit, from
		if wo, exists := ledger.Order(order); exists {
			if line, onOrder := wo.Item(item); onOrder {
				out.IssueRate = line.Rate
			}
		}
	})
	if !found {
		writeError(w, http.StatusNotFound, fmt.Errorf("work order %s has no item %s", order, item))
		return
	}
	if out.RevisedBySeq == 0 {
		out.Note = "the rate the order was issued at"
	} else {
		out.Note = fmt.Sprintf("revised by line %d, effective on or before %s; measurements already taken keep their own rate", out.RevisedBySeq, out.On)
	}
	writeJSON(w, http.StatusOK, out)
}

type withholdingResponse struct {
	Active     bool            `json:"active"`
	Confirmed  bool            `json:"confirmed"`
	Unverified bool            `json:"unverified"`
	Gross      subledger.Money `json:"gross"`
	YearToDate subledger.Money `json:"yearToDate"`
	Amount     subledger.Money `json:"amount"`
	Reason     string          `json:"reason"`
	Warning    string          `json:"warning,omitempty"`
}

// handleWithholding prices the user's own withholding figures against a payout.
// It never asserts a rate: the figures are the user's, the reason says so, and
// an unconfirmed figure comes back with a warning attached rather than a clean
// number. gross is the payout being priced; from and to bound the contractor's
// earlier payments, from the start of the tax year unless from says otherwise.
func (s *Server) handleWithholding(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	gross, err := subledger.ParseMoney(query.Get("gross"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	contractor := subledger.NormaliseCode(query.Get("contractor"))
	from, err := subledger.ParseDate(query.Get("from"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	to, err := subledger.ParseDate(query.Get("to"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}

	out := withholdingResponse{Gross: gross}
	var failure error
	s.store.Read(func(ledger *subledger.Register) {
		withholding := ledger.Settings.Withholding
		out.Active, out.Confirmed, out.Unverified = withholding.Active, withholding.Confirmed, withholding.Unverified()
		on := to
		if on.Zero() {
			on = subledger.Today()
		}
		withholding.Label = withholding.LabelFor(on, on)
		if from.Zero() {
			from = subledger.TaxYearStart(ledger.Settings.Currency, on)
		}
		var earlier []subledger.Money
		if contractor != "" {
			out.YearToDate, failure = ledger.YearToDateGross(contractor, from, to)
			if failure != nil {
				return
			}
			if earlier, failure = ledger.EarlierPayments(contractor, from, to); failure != nil {
				return
			}
		}
		out.Amount, out.Reason, failure = withholding.Due(gross, earlier)
	})
	if failure != nil {
		writeError(w, http.StatusBadRequest, failure)
		return
	}
	if out.Unverified {
		out.Warning = "This figure comes from a rate and a threshold nobody has confirmed against the current rules. Confirm them in settings, with a note of where they came from, before you deduct on it."
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleLedgerCSV(w http.ResponseWriter, r *http.Request) {
	order, err := s.orderParam(r, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="sub-contractor-ledger.csv"`)
	// The status line goes out with the first byte, so a write that fails
	// part-way can only stop. Nothing is lost: an export does not touch the
	// data file and the builder simply downloads it again.
	s.store.Read(func(ledger *subledger.Register) {
		_ = subledger.WriteLedgerCSV(w, ledger, order)
	})
}

func (s *Server) handleSettlementCSV(w http.ResponseWriter, r *http.Request) {
	statement, status, err := s.settlement(r)
	if err != nil {
		writeError(w, status, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	// The filename carries the work-order number and nothing else. A
	// contractor's name or tax number never goes into the name of a file that
	// is about to land in somebody's downloads folder.
	w.Header().Set("Content-Disposition", `attachment; filename="settlement-statement.csv"`)
	_ = subledger.WriteSettlementCSV(w, statement)
}

// ---------- writes ----------

func (s *Server) handleAddContractor(w http.ResponseWriter, r *http.Request) {
	var in subledger.Contractor
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved subledger.Contractor
	if err := s.store.Write(func(ledger *subledger.Register) error {
		var err error
		saved, err = ledger.AddContractor(in, subledger.Today())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleIssueOrder(w http.ResponseWriter, r *http.Request) {
	var in subledger.WorkOrder
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved subledger.WorkOrder
	if err := s.store.Write(func(ledger *subledger.Register) error {
		var err error
		saved, err = ledger.Issue(in, subledger.Today())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handleAppendEntry(w http.ResponseWriter, r *http.Request) {
	var in subledger.Entry
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	// A posted line's sequence, posting date and correction link are the
	// register's to assign. Taking them from the request would let the
	// interface backdate a line or forge a correction.
	in.Seq, in.PostedOn, in.Corrects = 0, subledger.Date{}, 0
	var saved subledger.Entry
	if err := s.store.Write(func(ledger *subledger.Register) error {
		var err error
		saved, err = ledger.Append(in, subledger.Today())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

type reverseRequest struct {
	Seq    int    `json:"seq"`
	Reason string `json:"reason"`
}

func (s *Server) handleReverse(w http.ResponseWriter, r *http.Request) {
	var in reverseRequest
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var saved subledger.Entry
	if err := s.store.Write(func(ledger *subledger.Register) error {
		var err error
		saved, err = ledger.Reverse(in.Seq, in.Reason, subledger.Today())
		return err
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in subledger.Settings
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.Write(func(ledger *subledger.Register) error {
		if err := in.Validate(); err != nil {
			return err
		}
		ledger.Settings = in
		ledger.Normalise()
		return nil
	}); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	s.handleState(w, r)
}

// ---------- plumbing ----------

// orderParam reads the work-order number from the query.
//
// An absent parameter means the whole ledger where that is a sensible
// question, and a parameter that is present but empty is an error rather than
// a silent "everything". A select with an option that has no value submits its
// own label text, and in this catalog that bug has already exported an empty
// register once: the server does not trust the form.
func (s *Server) orderParam(r *http.Request, required bool) (string, error) {
	values := r.URL.Query()
	if !values.Has("order") {
		if required {
			return "", fmt.Errorf("name the work order")
		}
		return "", nil
	}
	order := subledger.NormaliseCode(values.Get("order"))
	if order == "" {
		return "", fmt.Errorf("the work order came through blank. Choose one from the list rather than leaving the box empty")
	}
	known := false
	s.store.Read(func(ledger *subledger.Register) {
		_, known = ledger.Order(order)
	})
	if !known {
		return "", fmt.Errorf("no work order %s is on this ledger", order)
	}
	return order, nil
}

// asOfParam reads the day being asked about. The interface normally leaves it
// off and gets today, but a statement can be asked for as at an earlier date.
func asOfParam(r *http.Request) (subledger.Date, error) {
	raw := r.URL.Query().Get("asOf")
	if strings.TrimSpace(raw) == "" {
		raw = r.URL.Query().Get("on")
	}
	if strings.TrimSpace(raw) == "" {
		return subledger.Today(), nil
	}
	parsed, err := subledger.ParseDate(raw)
	if err != nil {
		return subledger.Date{}, err
	}
	if parsed.Zero() {
		return subledger.Today(), nil
	}
	return parsed, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
