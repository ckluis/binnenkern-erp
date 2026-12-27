package erp_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// The Payables account holds what the open bills say, less what suppliers
// still have to pay back.
func (a *suite) payablesAgree() {
	a.t.Helper()
	var lines, bills, returns []map[string]any
	for route, into := range map[string]*[]map[string]any{"posting_lines": &lines, "bills": &bills, "returns": &returns} {
		if e := json.Unmarshal([]byte(a.get("/api/"+route)), into); e != nil {
			a.t.Fatal(e)
		}
	}
	due := 0.0
	for _, x := range bills {
		if x["bil_status"] == "Draft" || x["bil_status"] == "Void" {
			continue
		}
		due += x["bil_balance_home"].(float64)
	}
	for _, x := range returns {
		due -= x["ret_balance_home"].(float64)
	}
	for _, l := range lines {
		if l["jln_lac_fk"] == 2000.0 {
			due -= l["jln_credit"].(float64) - l["jln_debit"].(float64)
		}
	}
	if math.Abs(due) > .001 {
		a.t.Fatalf("payables differ from the open bills by %.2f", due)
	}
}

// account adds up the debits less the credits of one ledger account.
func (a *suite) account(id float64) float64 {
	a.t.Helper()
	var lines []map[string]any
	if e := json.Unmarshal([]byte(a.get("/api/posting_lines")), &lines); e != nil {
		a.t.Fatal(e)
	}
	sum := 0.0
	for _, l := range lines {
		if l["jln_lac_fk"] == id {
			sum += l["jln_debit"].(float64) - l["jln_credit"].(float64)
		}
	}
	return math.Round(sum*100) / 100
}

func (a *suite) moved(account, from, want float64) {
	a.t.Helper()
	if got := math.Round((a.account(account)-from)*100) / 100; got != want {
		a.t.Fatalf("account %.0f moved by %.2f, wanted %.2f", account, got, want)
	}
}

func TestSupplierReturns(t *testing.T) {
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
		{Login: "purchasing", User: 2, Role: "buyer", Secret: "buyer"},
		{Login: "lead", User: 3, Role: "buyer", Secret: "lead"},
	}
	a := open(t, o)
	as := func(token string) { a.token = token }
	agree := func() {
		t.Helper()
		as("admin")
		a.stockAgrees()
		a.payablesAgree()
		has(t, a.get("/ledger"), "In balance")
	}
	agree()

	// Tax that cannot be reclaimed is part of the cost, in stock and in an
	// expense alike. The tablet costs 700 plus 10%, the freight 50 plus 10%.
	as("admin")
	ten, high := a.taxCode("Reduced 10%", "10"), a.taxCode("High 21%", "21")
	as("buyer")
	has(t, a.do("POST", "/api/purchases", `{"pur_name":"Taxed","pur_sup_fk":1,"purchase_lines":[{"pul_prd_fk":8,"pul_quantity":10,"pul_price":700,"pul_txc_fk":`+ten+`},{"pul_name":"Freight","pul_quantity":1,"pul_price":50,"pul_txc_fk":`+ten+`,"pul_lac_fk":6000}]}`, 200),
		`"pur_subtotal":7050`, `"pur_tax":705`, `"pur_amount":7755`, `"pur_reclaim":false`)
	as("lead")
	a.do("POST", "/api/actions/approve_purchase", `{"id":8,"version":1}`, 200)
	has(t, a.get("/purchases/8"), "Tax is part of the cost", "$705.00")
	as("admin")
	worth, expense, reclaim := a.stockAgrees(), a.account(6000), a.account(1300)
	as("ops")
	a.do("POST", "/api/actions/receive_purchase", `{"id":8,"version":2,"rcp_date":"2026-12-21"}`, 200)
	agree()
	if got := a.stockAgrees() - worth; got != 7700 {
		t.Fatalf("stock rose by %.2f", got)
	}
	a.moved(6000, expense, 55)
	a.moved(1300, reclaim, 0)
	has(t, a.get("/api/bills/5"), `"bil_amount":7755`, `"bil_tax":705`)

	// Three tablets are credited, and two of them leave the warehouse. Stock
	// drops by its average, (5 x 789 + 7700) / 15, and the rest is a variance.
	variance := a.account(5100)
	as("ops")
	send := func(id, version, lines string, status int) string {
		return a.do("POST", "/api/actions/return_receipt", `{"id":`+id+`,"version":`+version+`,"ret_date":"2026-12-21","ret_reason":"Screens flicker"`+lines+`}`, status)
	}
	has(t, a.get("/receipts/5"), "return_lines", "15 free in stock")
	has(t, a.do("POST", "/api/actions/return_receipt/preview", `{"id":5,"version":1,"return_lines":[{"rtl_rcl_fk":8,"rtl_quantity":3,"rtl_returned":2}]}`, 200), `"ret_amount":{"input":"2310.00","text":"$2,310.00"}`, `"problem":""`)
	has(t, send("5", "1", `,"return_lines":[{"rtl_rcl_fk":8,"rtl_quantity":11,"rtl_returned":0}]`, 422), "Left to return cannot go below zero")
	has(t, send("5", "1", `,"return_lines":[{"rtl_rcl_fk":8,"rtl_quantity":1,"rtl_returned":2}]`, 422), "Credited but not sent back cannot go below zero")
	has(t, send("5", "1", `,"return_lines":[{"rtl_rcl_fk":8,"rtl_quantity":3,"rtl_returned":2}]`, 200), `"rcp_left":8`)
	send("5", "1", "", 409)
	page := a.get("/returns/2")
	has(t, page, "Screens flicker", "RCP-5", "Rugged tablet", "$2,310.00")
	if strings.Contains(page, "BIL-") || strings.Contains(page, "JRN-") {
		t.Fatal("fulfillment sees the bill")
	}
	agree()
	has(t, a.get("/api/returns/2"), `"ret_applied":2310`, `"ret_balance":0`, `"ret_cost":1552.67`, `"ret_gain":757.33`)
	a.moved(5100, variance, -757.33)
	has(t, a.get("/bills/5"), "RET-2", "$5,445.00")
	has(t, a.get("/products/8"), "RET-2")
	has(t, a.get("/receipts/5"), "3 of 10")

	// The rest of an unpaid bill closes it without a payment.
	as("ops")
	has(t, send("5", "2", "", 200), `"rcp_left":0`)
	send("5", "3", "", 409)
	agree()
	has(t, a.get("/api/bills/5"), `"bil_balance":0`, `"bil_status":"Credited"`)
	a.moved(6000, expense, 0)

	// This supplier charges tax you get back, so it stays out of the cost.
	// Uneven amounts returned one by one still add up to the bill.
	as("buyer")
	a.do("PATCH", "/api/suppliers/2", `{"sup_version":1,"sup_reclaim":true}`, 200)
	has(t, a.do("POST", "/api/purchases", `{"pur_name":"Cables","pur_sup_fk":2,"purchase_lines":[{"pul_prd_fk":9,"pul_quantity":3,"pul_price":0.33,"pul_txc_fk":`+high+`}]}`, 200), `"pur_tax":0.21`, `"pur_amount":1.2`, `"pur_reclaim":true`)
	as("lead")
	a.do("POST", "/api/actions/approve_purchase", `{"id":9,"version":1}`, 200)
	as("ops")
	a.do("POST", "/api/actions/receive_purchase", `{"id":9,"version":2,"rcp_date":"2026-12-21"}`, 200)
	agree()
	a.moved(1300, reclaim, .21)
	has(t, a.get("/api/receipts/6"), `"rcp_stock":0.99`, `"rcp_reclaimed":0.21`)

	// The bill is part paid, so the returns first clear what is due.
	as("finance")
	a.do("POST", "/api/actions/settle_bill", `{"id":6,"version":1,"pay_amount":0.5,"pay_date":"2026-12-21","pay_reference":"WIRE-6"}`, 200)
	send("6", "1", "", 403)
	as("buyer")
	for _, v := range []string{"1", "2", "3"} {
		send("6", v, `,"return_lines":[{"rtl_rcl_fk":10,"rtl_quantity":1,"rtl_returned":1}]`, 200)
	}
	agree()
	a.moved(1300, reclaim, 0)
	has(t, a.get("/api/bills/6"), `"bil_credited":0.7`, `"bil_balance":0`, `"bil_status":"Paid"`)

	// What was already paid comes back in one refund or more.
	as("finance")
	has(t, a.get("/returns"), "Refund due", "Supplier returns")
	has(t, a.get("/returns/1"), "Record refund", "The supplier owes you $180.00")
	refund := func(version, amount, reference string, status int) string {
		return a.do("POST", "/api/actions/refund_return", `{"id":1,"version":`+version+`,"pay_amount":`+amount+`,"pay_date":"2026-12-21","pay_reference":"`+reference+`"}`, status)
	}
	has(t, refund("1", "180.01", "BACK-1", 422), "Refund due cannot go below zero")
	has(t, refund("1", "100", "BACK-1", 200), `"ret_balance":80`)
	has(t, refund("2", "80", "BACK-2", 200), `"ret_balance":0`)
	refund("3", "1", "BACK-3", 409)
	has(t, a.get("/payments"), "RET-1")
	has(t, a.get("/returns/1"), "Refunded", "BACK-1", "BACK-2")
	as("ops")
	a.do("POST", "/api/actions/refund_return", `{"id":1,"version":3,"pay_amount":1,"pay_date":"2026-12-21","pay_reference":"BACK-4"}`, 403)
	agree()

	// Goods that are no longer there cannot be sent back, only credited.
	as("ops")
	a.do("POST", "/api/actions/deliver_order", `{"id":6,"version":1,"dlv_date":"2026-12-21","delivery_lines":[{"dll_sol_fk":15,"dll_quantity":6}]}`, 200)
	has(t, send("4", "1", "", 422), "On hand cannot go below zero")
	has(t, a.get("/receipts/4"), `max="0"`)
	send("4", "1", `,"return_lines":[{"rtl_rcl_fk":7,"rtl_quantity":5,"rtl_returned":0}]`, 200)
	agree()

	// Returns are only written by the action, and they are final.
	a.do("POST", "/api/returns", `{"ret_name":"Gift","ret_rcp_fk":1,"ret_bil_fk":2,"ret_sup_fk":4,"ret_reason":"None"}`, 422)
	a.do("PATCH", "/api/returns/1", `{"ret_version":3,"ret_reason":"Other"}`, 422)
}

// The saved workspace is from the version before purchase tax and supplier
// returns. Its receipts can be returned, because each one has a bill.
func TestUpgradeSupplierReturns(t *testing.T) {
	apart(t)
	b, e := os.ReadFile("testdata/before-returns.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	a.stockAgrees()
	a.payablesAgree()
	has(t, a.get("/api/ledger/1300"), "Tax to reclaim")
	has(t, a.get("/api/purchases/6"), `"pur_tax":0`, `"pur_amount":32060`)
	has(t, a.get("/api/bills/5"), `"bil_amount":4235`, `"bil_balance":3235`)
	var receipt struct {
		Version json.Number `json:"rcp_version"`
	}
	if e = json.Unmarshal([]byte(a.get("/api/receipts/5")), &receipt); e != nil {
		t.Fatal(e)
	}
	a.do("POST", "/api/actions/return_receipt", `{"id":5,"version":`+receipt.Version.String()+`,"ret_date":"2026-12-21","ret_reason":"Wrong model"}`, 200)
	has(t, a.get("/api/returns/1"), `"ret_amount":4235`, `"ret_applied":3235`, `"ret_balance":1000`)
	has(t, a.get("/api/bills/5"), `"bil_status":"Paid"`)
	a.stockAgrees()
	a.payablesAgree()
	has(t, a.get("/ledger"), "In balance")
}
