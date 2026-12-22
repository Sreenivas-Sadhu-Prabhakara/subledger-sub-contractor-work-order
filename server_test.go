package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sreenivas-sadhu-prabhakara/subledger-sub-contractor-work-order/internal/subledger"
)

func testServer(t *testing.T) (*Server, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ledger.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatalf("OpenStore: %v", err)
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		t.Fatalf("embedded interface: %v", err)
	}
	return NewServer(store, ui), path
}

func call(t *testing.T, s *Server, method, path, body string) (int, string) {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, req)
	return rec.Code, rec.Body.String()
}

func mustCall(t *testing.T, s *Server, method, path, body string) map[string]any {
	t.Helper()
	code, text := call(t, s, method, path, body)
	if code != http.StatusOK {
		t.Fatalf("%s %s returned %d: %s", method, path, code, text)
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("%s %s did not return JSON: %v\n%s", method, path, err, text)
	}
	return out
}

func today() string { return subledger.Today().String() }

// seed puts a contractor, an order and one measurement on the ledger, all
// dated today so the write-up window never gets in the way of a test.
func seed(t *testing.T, s *Server) {
	t.Helper()
	mustCall(t, s, "POST", "/api/contractor",
		`{"code":"SC-04","name":"Mahesh Kumar","trade":"shuttering"}`)
	mustCall(t, s, "POST", "/api/order", fmt.Sprintf(`{
		"number":"WO-21","contractor":"SC-04",
		"scope":"Shuttering and de-shuttering to first-floor slab and beams",
		"issuedOn":%q,"retentionBps":500,
		"retentionEvent":"de-shuttering complete and the slab accepted by the site engineer",
		"items":[
			{"ref":"A","desc":"Shuttering to slab soffit","unit":"sqm","rate":"240.50","qty":"200"},
			{"ref":"B","desc":"Shuttering to beam sides","unit":"sqm","rate":"310.00","qty":"80"}
		]}`, today()))
	mustCall(t, s, "POST", "/api/entry", fmt.Sprintf(
		`{"order":"WO-21","kind":"measure","item":"A","qty":"120","on":%q}`, today()))
}

func TestTheWholeFlowOverTheAPI(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)
	mustCall(t, s, "POST", "/api/entry", fmt.Sprintf(
		`{"order":"WO-21","kind":"advance","amount":"10000","on":%q,"ref":"cash, site book"}`, today()))

	statement := mustCall(t, s, "GET", "/api/settlement?order=WO-21", "")
	if statement["outcome"] != "payable" {
		t.Fatalf("outcome is %v: %v", statement["outcome"], statement["headline"])
	}
	accounts := statement["accounts"].(map[string]any)
	if accounts["earned"].(float64) != 2886000 {
		t.Errorf("earned is %v, want 2,886,000 whole paise", accounts["earned"])
	}
	if accounts["retentionWithheld"].(float64) != 144300 {
		t.Errorf("retention withheld is %v, want 144,300 whole paise", accounts["retentionWithheld"])
	}
	if accounts["net"].(float64) != 1741700 {
		t.Errorf("the net position is %v, want 1,741,700 whole paise", accounts["net"])
	}
	// An advance never lands in the paid balance.
	if accounts["paid"].(float64) != 0 {
		t.Errorf("an advance was counted as a payment: paid reads %v", accounts["paid"])
	}
	headline := statement["headline"].(string)
	if !strings.Contains(headline, "₹17,417.00 is due to the contractor") {
		t.Errorf("the headline reads %q", headline)
	}

	panel := mustCall(t, s, "GET", "/api/panel", "")
	rows := panel["rows"].([]any)
	if len(rows) != 1 {
		t.Fatalf("the panel has %d rows", len(rows))
	}
	if rows[0].(map[string]any)["outcome"] != "payable" {
		t.Errorf("the panel row reads %v", rows[0])
	}
}

// An order with nothing measured must not come back over the API as a figure
// of nought either. The API is what any other tool would read, so the
// distinction has to survive the JSON.
func TestNothingMeasuredSurvivesTheAPI(t *testing.T) {
	s, _ := testServer(t)
	mustCall(t, s, "POST", "/api/contractor", `{"code":"SC-07","name":"Ravi Plumbing Works","trade":"plumbing"}`)
	mustCall(t, s, "POST", "/api/order", fmt.Sprintf(`{
		"number":"WO-31","contractor":"SC-07","scope":"Plumbing attendance, called as needed",
		"issuedOn":%q,
		"items":[{"ref":"A","desc":"Plumber, day rate","unit":"day","rate":"950.00"}]}`, today()))
	mustCall(t, s, "POST", "/api/entry", fmt.Sprintf(
		`{"order":"WO-31","kind":"advance","amount":"5000","on":%q}`, today()))

	statement := mustCall(t, s, "GET", "/api/settlement?order=WO-31", "")
	if statement["outcome"] != "nothing-measured" {
		t.Fatalf("outcome is %v: %v", statement["outcome"], statement["headline"])
	}
	if accounts := statement["accounts"].(map[string]any); accounts["measured"].(bool) {
		t.Error("the accounts claim something was measured")
	}
	if !strings.Contains(statement["headline"].(string), "Nothing has been measured") {
		t.Errorf("the headline reads %q", statement["headline"])
	}
}

// A select with an option that carries no value submits its own label text, and
// in this catalog that bug has already exported an empty register. The server
// does not trust the form: an order parameter that arrives blank, or naming an
// order that does not exist, is an error rather than a silent "everything".
func TestABlankWorkOrderParameterIsRefusedRatherThanTreatedAsEverything(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)

	for _, path := range []string{
		"/api/settlement?order=",
		"/api/ledger.csv?order=",
		"/api/accounts?order=",
		"/api/settlement.csv?order=",
	} {
		code, body := call(t, s, "GET", path, "")
		if code != http.StatusBadRequest {
			t.Errorf("%s returned %d, want 400: %s", path, code, body)
		}
		if !strings.Contains(body, "came through blank") {
			t.Errorf("%s did not say the selection was blank: %s", path, body)
		}
	}

	// A label submitted as a value — the exact shape of the bug — is refused
	// by name rather than matching nothing and exporting nothing.
	code, body := call(t, s, "GET", "/api/settlement?order=%E2%80%94+choose+a+work+order+%E2%80%94", "")
	if code != http.StatusBadRequest || !strings.Contains(body, "no work order") {
		t.Errorf("a placeholder label was accepted as a work order: %d %s", code, body)
	}

	// With no parameter at all the ledger export is the whole ledger, which is
	// a different and deliberate question.
	code, csvBody := call(t, s, "GET", "/api/ledger.csv", "")
	if code != http.StatusOK || !strings.Contains(csvBody, "WO-21") {
		t.Errorf("the unfiltered export returned %d: %s", code, csvBody)
	}
}

// The sequence number, the posting date and the correction link belong to the
// register. If the interface could set them it could backdate a line or forge
// a correction, and the ledger would stop being evidence of anything.
func TestTheInterfaceCannotForgeASequenceOrACorrection(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)

	saved := mustCall(t, s, "POST", "/api/entry", fmt.Sprintf(
		`{"order":"WO-21","kind":"advance","amount":"5000","on":%q,"seq":999,"corrects":1,"postedOn":"2001-01-01"}`, today()))
	if saved["seq"].(float64) == 999 {
		t.Error("the interface set its own sequence number")
	}
	if _, forged := saved["corrects"]; forged {
		t.Errorf("the interface forged a correction: %v", saved)
	}
	if saved["postedOn"] != today() {
		t.Errorf("the posting date reads %v, want today", saved["postedOn"])
	}

	// A correction goes through the one door that exists for it, and that door
	// demands a reason.
	code, body := call(t, s, "POST", "/api/reverse", `{"seq":1,"reason":""}`)
	if code != http.StatusBadRequest || !strings.Contains(body, "why") {
		t.Errorf("a line was reversed with no reason: %d %s", code, body)
	}
}

func TestTheRateEndpointSaysWhatWillBeSnapshotted(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)

	out := mustCall(t, s, "GET", "/api/rate?order=WO-21&item=A", "")
	if out["rate"].(float64) != 24050 {
		t.Errorf("the rate reads %v, want 24,050 whole paise", out["rate"])
	}
	if out["revisedBySeq"].(float64) != 0 || !strings.Contains(out["note"].(string), "issued at") {
		t.Errorf("an un-revised rate reads %v", out)
	}

	mustCall(t, s, "POST", "/api/entry", fmt.Sprintf(
		`{"order":"WO-21","kind":"revise-rate","item":"A","rate":"265.00","on":%q,"reason":"props hired dearer"}`, today()))
	revised := mustCall(t, s, "GET", "/api/rate?order=WO-21&item=A", "")
	if revised["rate"].(float64) != 26500 {
		t.Errorf("after the revision the rate reads %v", revised["rate"])
	}
	if revised["issueRate"].(float64) != 24050 {
		t.Errorf("the issue rate reads %v; it can never change", revised["issueRate"])
	}
	if !strings.Contains(revised["note"].(string), "keep their own rate") {
		t.Errorf("the note reads %q", revised["note"])
	}

	code, body := call(t, s, "GET", "/api/rate?order=WO-21&item=Z", "")
	if code != http.StatusNotFound {
		t.Errorf("an unpriced item returned %d: %s", code, body)
	}
}

func TestTheWithholdingPreviewWarnsWhileTheRateIsUnconfirmed(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)
	mustCall(t, s, "PUT", "/api/settings", `{
		"builder":"Nandi Builders","site":"Plot 14","currency":"INR","writeUpDays":31,
		"withholding":{"active":true,"label":"TDS u/s 194C","basisPoints":200,
			"perPaymentThreshold":0,"yearThreshold":0,"source":"","confirmed":false}}`)

	state := mustCall(t, s, "GET", "/api/state", "")
	if state["labelNotice"].(string) == "" || state["newLabel"].(string) != subledger.ContractorLabel2025 {
		t.Errorf("a label naming section 194C raised no notice: %v", state["labelNotice"])
	}

	out := mustCall(t, s, "GET", "/api/withholding?gross=50000", "")
	if out["amount"].(float64) != 100000 {
		t.Errorf("2%% of ₹50,000.00 is %v, want 100,000 whole paise", out["amount"])
	}
	if !out["unverified"].(bool) {
		t.Error("an unconfirmed rate came back as verified")
	}
	if !strings.Contains(out["warning"].(string), "nobody has confirmed") {
		t.Errorf("the preview carries no warning: %v", out)
	}
	if !strings.Contains(out["reason"].(string), "at the rate you set") {
		t.Errorf("the reason does not attribute the figure to the user: %v", out["reason"])
	}

	// And the statement is stamped DRAFT while that is true.
	statement := mustCall(t, s, "GET", "/api/settlement?order=WO-21", "")
	if !statement["draft"].(bool) {
		t.Error("the statement was not stamped draft while the rate is unconfirmed")
	}
}

func TestSwitchingWithholdingOnWithNoRateIsRefused(t *testing.T) {
	s, _ := testServer(t)
	code, body := call(t, s, "PUT", "/api/settings", `{
		"builder":"","site":"","currency":"INR","writeUpDays":31,
		"withholding":{"active":true,"label":"TDS","basisPoints":0,
			"perPaymentThreshold":0,"yearThreshold":0,"source":"","confirmed":false}}`)
	if code != http.StatusBadRequest || !strings.Contains(body, "rate of nought") {
		t.Errorf("withholding was switched on with no rate: %d %s", code, body)
	}
}

func TestBadInputOverTheAPIIsRefusedByName(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)
	cases := map[string]string{
		`{"order":"WO-21","kind":"payout","amount":"100","on":"` + today() + `"}`:                "not a kind of entry",
		`{"order":"WO-21","kind":"measure","item":"A","qty":"0","on":"` + today() + `"}`:         "more than nothing",
		`{"order":"WO-99","kind":"advance","amount":"100","on":"` + today() + `"}`:               "no work order",
		`{"order":"WO-21","kind":"retain-release","amount":"100","on":"` + today() + `"}`:        "say what event",
		`{"order":"WO-21","kind":"advance","amount":"100.555","on":"` + today() + `"}`:           "two decimal places",
		`{"order":"WO-21","kind":"advance","amount":100.55,"on":"` + today() + `"}`:              "whole minor units",
		`{"order":"WO-21","kind":"recover","amount":"100","on":"` + today() + `"}`:               "more advance than is outstanding",
		`{"order":"WO-21","kind":"measure","item":"A","qty":"1","on":"2001-01-01","nonsense":1}`: "could not read the request",
	}
	for body, want := range cases {
		code, got := call(t, s, "POST", "/api/entry", body)
		if code != http.StatusBadRequest {
			t.Errorf("%s returned %d, want 400: %s", body, code, got)
			continue
		}
		if !strings.Contains(got, want) {
			t.Errorf("%s returned %q, want it to mention %q", body, got, want)
		}
	}
}

// The ledger holds what somebody's sub-contractors were paid. It is written
// with owner-only permissions.
func TestTheDataFileIsOwnerOnly(t *testing.T) {
	s, path := testServer(t)
	seed(t, s)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Errorf("the data file is %04o, want 0600", mode)
	}
}

// The export filename carries the work-order number and nothing else: a
// contractor's name or tax number never goes into the name of a file that is
// about to land in somebody's downloads folder.
func TestExportFilenamesCarryNoIdentifiers(t *testing.T) {
	s, _ := testServer(t)
	seed(t, s)
	for _, path := range []string{"/api/ledger.csv", "/api/settlement.csv?order=WO-21"} {
		req := httptest.NewRequest("GET", path, nil)
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		disposition := rec.Header().Get("Content-Disposition")
		if strings.Contains(disposition, "Mahesh") || strings.Contains(disposition, "SC-04") {
			t.Errorf("%s names an identifier in its filename: %q", path, disposition)
		}
		if !strings.Contains(disposition, ".csv") {
			t.Errorf("%s returned no filename: %q", path, disposition)
		}
	}
}

func TestTheInterfaceIsServedFromTheBinary(t *testing.T) {
	s, _ := testServer(t)
	code, body := call(t, s, "GET", "/", "")
	if code != http.StatusOK {
		t.Fatalf("GET / returned %d", code)
	}
	if !strings.Contains(body, "SubLedger") {
		t.Error("the served page is not this tool's interface")
	}
	// No outbound anything: the page loads only what the binary serves.
	for _, forbidden := range []string{"http://", "https://cdn", "googleapis", "unpkg"} {
		if strings.Contains(body, forbidden) && !strings.Contains(body, "sreenivas-sadhu-prabhakara.github.io") {
			t.Errorf("the interface references %q", forbidden)
		}
	}
}

// A ledger that will not parse is never silently replaced with an empty one:
// "no contractor is owed anything" is the most dangerous sentence this tool
// could print.
func TestAnUnreadableLedgerStopsTheToolRatherThanStartingEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.json")
	if err := os.WriteFile(path, []byte("{ this is not json"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("the tool started on a ledger it could not read")
	}
}
