package erp_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// statement adds up a report by the type of its accounts, debits less credits.
func (a *suite) statement(report, period string) map[string]float64 {
	a.t.Helper()
	var accounts []struct {
		ID   int    `json:"lac_id"`
		Type string `json:"lac_type"`
	}
	var x struct {
		Collections map[string]struct {
			Balances []struct {
				Value string
				Net   json.Number
			} `json:"balances"`
		} `json:"collections"`
	}
	if e := json.Unmarshal([]byte(a.get("/api/ledger")), &accounts); e != nil {
		a.t.Fatal(e)
	}
	if e := json.Unmarshal([]byte(a.get("/api/reports/"+report+"?period="+period)), &x); e != nil {
		a.t.Fatal(e)
	}
	key, sums := "now", map[string]float64{}
	if report == "trial_balance" {
		key = "ledger"
	}
	for _, b := range x.Collections[key].Balances {
		n, e := b.Net.Float64()
		if e != nil {
			a.t.Fatal(e)
		}
		for _, account := range accounts {
			if b.Value == strconv.Itoa(account.ID) {
				sums[account.Type] += n
			}
		}
	}
	return sums
}

// Both statements hold the same amounts as the trial balance, and each period
// is the difference between two balance sheets.
func (a *suite) statementsAgree() {
	a.t.Helper()
	near := func(what string, x, y float64) {
		a.t.Helper()
		if math.Abs(x-y) > .001 {
			a.t.Fatalf("%s: %.2f and %.2f", what, x, y)
		}
	}
	trial, all, stand := a.statement("trial_balance", "all"), a.statement("income", "all"), a.statement("balance", "all")
	for _, kind := range []string{"Asset", "Liability", "Equity", "Income", "Expense"} {
		near(kind+" in the income report", all[kind], trial[kind])
		near(kind+" in the balance report", stand[kind], trial[kind])
	}
	last := map[string]float64{}
	for _, month := range []string{"2026-09", "2026-10", "2026-11", "2026-12"} {
		flow, now := a.statement("income", month), a.statement("balance", month)
		sum := 0.0
		for _, kind := range []string{"Asset", "Liability", "Equity", "Income", "Expense"} {
			near(month+" "+kind, now[kind], last[kind]+flow[kind])
			sum += now[kind]
		}
		near(month+" balance sheet", sum, 0)
		last = now
	}
}

func TestStatementsAndClosing(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: demo(t), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	o.InitDatabase = o.DatabaseURL != ""
	if o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "alex", User: 1, Role: "admin", Secret: "admin"},
		{Login: "operations", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "controller", User: 4, Role: "finance", Secret: "finance"},
	}
	a := open(t, o)
	a.token = "finance"
	a.statementsAgree()
	has(t, a.get("/income?period=2026-11"), "November 2026", "$37,094.00", "$11,534.00", "$2,554.00", "October 2026", "/ledger/4000?period=2026-11")
	has(t, a.get("/balance?period=2026-12"), "Through Dec 31, 2026", "Liabilities and equity equal assets", "$489,695.79", "$73,601.65")
	has(t, a.get("/ledger/1000?period=2026-11"), "Opening balance", "$250,000.00", "$263,933.32", "Show all dates")

	// October is closed in the example. The next one is November.
	entry := func(day string, status int) string {
		return a.do("POST", "/api/postings", `{"jrn_name":"Rent","jrn_date":"`+day+`","posting_lines":[{"jln_lac_fk":6000,"jln_debit":100},{"jln_lac_fk":1000,"jln_credit":100}]}`, status)
	}
	has(t, a.get("/periods"), "Oct 31, 2026", "Next: November 2026", "Close November 2026")
	has(t, entry("2026-10-31", 422), "The books are closed through Oct 31, 2026.")
	entry("2026-11-30", 200)
	has(t, a.do("POST", "/api/periods", `{"per_end":"2026-11-30","per_name":"Checked"}`, 200), `"per_status":"Closed"`, `"per_usr_fk":4`)
	entry("2026-11-30", 422)
	a.do("POST", "/api/periods", `{"per_end":"2026-11-30"}`, 422)
	a.do("PATCH", "/api/periods/2", `{"per_version":1,"per_end":"2026-11-01"}`, 403)

	// Payments, deliveries and receipts post entries, so they stay out too, and
	// a refused one leaves nothing behind.
	before := a.get("/api/payments")
	has(t, a.do("POST", "/api/actions/collect_invoice", `{"id":1,"version":1,"pay_amount":10,"pay_date":"2026-11-15","pay_reference":"ACH-1"}`, 422), "closed through Nov 30, 2026")
	if a.get("/api/payments") != before {
		t.Fatal("a refused payment was saved")
	}
	a.do("POST", "/api/actions/collect_invoice", `{"id":1,"version":1,"pay_amount":10,"pay_date":"2026-12-15","pay_reference":"ACH-1"}`, 200)
	// Reversing an old entry posts today.
	a.do("POST", "/api/actions/reverse_entry", `{"id":17,"version":1}`, 200)
	a.statementsAgree()

	// Fulfillment sees neither the statements nor the periods, and meets the
	// same lock.
	a.token = "ops"
	a.do("GET", "/api/reports/income", "", 403)
	a.do("GET", "/api/periods", "", 404)
	a.do("POST", "/api/periods", `{"per_end":"2026-11-29"}`, 403)
	has(t, a.do("POST", "/api/actions/receive_purchase", `{"id":2,"version":1,"rcp_date":"2026-11-15"}`, 422), "closed through")

	// Finance closes, an administrator reopens, latest first.
	a.token = "finance"
	a.do("POST", "/api/actions/reopen_period", `{"id":2,"version":1}`, 403)
	a.token = "admin"
	has(t, a.do("POST", "/api/actions/reopen_period", `{"id":1,"version":1}`, 422), "undo the latest one first")
	a.do("POST", "/api/actions/reopen_period", `{"id":2,"version":1}`, 200)
	a.token = "finance"
	entry("2026-11-30", 200)
	has(t, a.get("/periods"), "Close again")
	a.do("POST", "/api/actions/close_again", `{"id":2,"version":2}`, 200)
	entry("2026-11-30", 422)
	a.statementsAgree()
}

// A workspace from before closing opens with nothing closed.
func TestUpgradeToPeriods(t *testing.T) {
	apart(t)
	b, e := os.ReadFile("testdata/before-periods.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/api/ledger/5000"), `"lac_direct":true`)
	has(t, a.get("/api/ledger/6000"), `"lac_direct":false`)
	has(t, a.get("/periods"), "Nothing is closed yet", "Next: October 2026")
	has(t, a.get("/income?period=2026-10"), "October 2026", "$3,300.00")
	a.statementsAgree()
	a.do("POST", "/api/periods", `{"per_end":"2026-10-31"}`, 200)
	a.do("POST", "/api/postings", `{"jrn_name":"Late","jrn_date":"2026-10-30","posting_lines":[{"jln_lac_fk":6000,"jln_debit":1},{"jln_lac_fk":1000,"jln_credit":1}]}`, 422)
	a = open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/periods"), "Oct 31, 2026")
}
