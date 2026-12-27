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

// The Receivables account holds what the open invoices say, less the credit
// customers still have.
func (a *suite) receivablesHold() {
	a.t.Helper()
	due := 0.0
	for route, key := range map[string]string{"invoices": "inv_balance_home", "credits": "crd_balance_home"} {
		var rows []map[string]any
		if e := json.Unmarshal([]byte(a.get("/api/"+route)), &rows); e != nil {
			a.t.Fatal(e)
		}
		for _, x := range rows {
			switch {
			case route == "credits":
				due -= x[key].(float64)
			case x["inv_status"] != "Void":
				due += x[key].(float64)
			}
		}
	}
	if math.Abs(due-a.account(1100)) > .001 {
		a.t.Fatalf("receivables differ from the open invoices by %.2f", due-a.account(1100))
	}
}

func TestCreditUse(t *testing.T) {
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
	}
	a := open(t, o)
	as := func(token string) { a.token = token }
	agree := func() {
		t.Helper()
		as("admin")
		a.receivablesHold()
		a.payablesAgree()
		has(t, a.get("/ledger"), "In balance")
		as("finance")
	}
	agree()
	entries := a.get("/api/postings")
	use := func(credit, version, invoice string, status int) string {
		return a.do("POST", "/api/actions/use_credit", `{"id":`+credit+`,"version":`+version+`,"cru_inv_paid_fk":`+invoice+`,"cru_date":"2026-12-21"}`, status)
	}

	// The credit lists only the open invoices of its own customer.
	page := a.get("/credits/2")
	has(t, page, "Use on an invoice", "INV-1 · $56,000.00 due · Enterprise support", "$922.45 is left")
	if strings.Contains(page, "INV-3 ·") || strings.Contains(page, "INV-4 ·") {
		t.Fatal("offers the invoice of another customer")
	}
	has(t, a.get("/invoices/1"), "has $922.45 left on", "/credits/2")
	has(t, use("2", "1", "3", 422), "does not fit this record")
	has(t, use("2", "1", "2", 422), "does not fit this record")
	has(t, a.do("POST", "/api/actions/use_credit/preview", `{"id":2,"version":1,"cru_inv_paid_fk":1}`, 200),
		`"cru_amount":{"input":"922.45","text":"$922.45"}`, `"cru_left":{"input":"55077.55"`, `"crd_balance":{"input":"0.00"`, `"problem":""`)
	for _, token := range []string{"ops", "buyer"} {
		as(token)
		use("2", "1", "1", 403)
	}
	as("finance")
	has(t, use("2", "1", "1", 200), `"crd_used":922.45`, `"crd_balance":0`)
	has(t, a.get("/api/invoices/1"), `"inv_used":922.45`, `"inv_balance":55077.55`, `"inv_status":"Open"`)
	use("2", "2", "1", 409)
	has(t, a.get("/credits/2"), "Used on", "INV-1", "Used</span>")
	has(t, a.get("/invoices/1"), "Paid with credit", "CRD-2", "Partly paid")
	agree()
	if a.get("/api/postings") != entries {
		t.Fatal("using a credit wrote a journal entry")
	}
	// An invoice that took credit can no longer be voided.
	invoice := a.version("invoices", 1, "inv")
	a.do("POST", "/api/actions/void_invoice", `{"id":1,"version":`+invoice+`}`, 409)

	// A credit larger than the invoice closes it and keeps the rest.
	as("admin")
	a.do("POST", "/api/orders", `{"sor_name":"Spare clips","sor_acc_fk":4,"order_lines":[{"sol_name":"Clip","sol_quantity":3,"sol_price":33.33,"sol_lac_fk":4000}]}`, 200)
	a.do("POST", "/api/actions/book_order", `{"id":7,"version":1}`, 200)
	a.do("POST", "/api/actions/release_order", `{"id":7,"version":2}`, 200)
	a.do("POST", "/api/actions/deliver_order", `{"id":7,"version":3,"dlv_date":"2026-12-21"}`, 200)
	as("finance")
	a.do("POST", "/api/actions/collect_invoice", `{"id":1,"version":`+invoice+`,"pay_amount":55077.55,"pay_date":"2026-12-21","pay_reference":"ACH-1"}`, 200)
	invoice = a.version("invoices", 1, "inv")
	has(t, a.do("POST", "/api/actions/credit_invoice", `{"id":1,"version":`+invoice+`,"crd_date":"2026-12-21","crd_reason":"Two hours less","credit_lines":[{"crl_ivl_fk":2,"crl_quantity":2,"crl_returned":0}]}`, 200), `"inv_status":"Paid"`)
	has(t, use("3", "1", "5", 200), `"crd_used":99.99`, `"crd_balance":300.01`)
	has(t, a.get("/api/invoices/5"), `"inv_balance":0`, `"inv_status":"Paid"`)
	agree()
	// With no open invoice left, only a refund remains.
	page = a.get("/credits/3")
	has(t, page, "Record refund", "Refund due")
	if strings.Contains(page, "/api/actions/use_credit") {
		t.Fatal("offers a credit without an invoice")
	}
	has(t, a.get("/api/capabilities?resource=credits&id=3"), "There is no invoice to choose.")
	a.do("POST", "/api/actions/refund_credit", `{"id":3,"version":2,"pay_amount":300.01,"pay_date":"2026-12-21","pay_reference":"BACK-1"}`, 200)
	agree()

	// The same for a supplier: bill 4 is the only open one.
	has(t, a.get("/bills/4"), "owes you $180.00 on", "/returns/1")
	has(t, a.get("/returns/1"), "Use on a bill", "BIL-4 · $11,925.00 due · Tablet restock")
	pay := func(bill string, status int) string {
		return a.do("POST", "/api/actions/use_return", `{"id":1,"version":1,"rtu_bil_paid_fk":`+bill+`,"rtu_date":"2026-12-21"}`, status)
	}
	has(t, pay("3", 422), "does not fit this record")
	as("buyer")
	pay("4", 403)
	as("finance")
	has(t, pay("4", 200), `"ret_used":180`, `"ret_balance":0`)
	has(t, a.get("/api/bills/4"), `"bil_used":180`, `"bil_balance":11745`, `"bil_status":"Open"`)
	has(t, a.get("/bills/4"), "Paid with credit", "RET-1")
	agree()
	a.do("POST", "/api/actions/settle_bill", `{"id":4,"version":`+a.version("bills", 4, "bil")+`,"pay_amount":11745,"pay_date":"2026-12-21","pay_reference":"WIRE-4"}`, 200)
	has(t, a.get("/api/bills/4"), `"bil_status":"Paid"`)
	agree()

	// Uses are only written by the action, and other roles do not see them.
	as("admin")
	a.do("POST", "/api/credit_uses", `{"cru_crd_fk":2,"cru_inv_paid_fk":3}`, 422)
	a.do("PATCH", "/api/credit_uses/1", `{"cru_version":1,"cru_date":"2026-12-01"}`, 422)
	as("ops")
	page = a.get("/credits/2")
	if strings.Contains(page, "INV-1") || strings.Contains(page, "/api/actions/use_credit") {
		t.Fatal("fulfillment sees the invoice")
	}
}

func (a *suite) version(route string, id int, prefix string) string {
	a.t.Helper()
	var rows []map[string]any
	if e := json.Unmarshal([]byte(a.get("/api/"+route)), &rows); e != nil {
		a.t.Fatal(e)
	}
	for _, x := range rows {
		if x[prefix+"_id"] == float64(id) {
			b, _ := json.Marshal(x[prefix+"_version"])
			return string(b)
		}
	}
	a.t.Fatal("no record", route, id)
	return ""
}

// The saved workspace is from the version before credits could be used. It has
// a credit of customer 6 and one of supplier 2, each with another open document.
func TestUpgradeCreditUse(t *testing.T) {
	apart(t)
	b, e := os.ReadFile("testdata/before-credit-use.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	a.receivablesHold()
	a.payablesAgree()
	has(t, a.get("/api/credits/2"), `"crd_used":0`, `"crd_balance":922.45`)
	a.do("POST", "/api/actions/use_credit", `{"id":2,"version":`+a.version("credits", 2, "crd")+`,"cru_inv_paid_fk":5,"cru_date":"2026-12-21"}`, 200)
	has(t, a.get("/api/invoices/5"), `"inv_status":"Paid"`, `"inv_used":500`)
	has(t, a.get("/api/credits/2"), `"crd_balance":422.45`)
	a.do("POST", "/api/actions/use_return", `{"id":2,"version":`+a.version("returns", 2, "ret")+`,"rtu_bil_paid_fk":6,"rtu_date":"2026-12-21"}`, 200)
	has(t, a.get("/api/bills/6"), `"bil_balance":4948.5`, `"bil_used":1948.5`)
	a.receivablesHold()
	a.payablesAgree()
	has(t, a.get("/ledger"), "In balance")
}
