package erp_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

func TestReturns(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: demo(t), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	o.InitDatabase = o.DatabaseURL != ""
	a := open(t, o)
	worth := a.stockAgrees()
	credit := func(invoice, version, lines string, status int) string {
		return a.do("POST", "/api/actions/credit_invoice", `{"id":`+invoice+`,"version":`+version+`,"crd_date":"2026-12-21","crd_reason":"Arrived broken"`+lines+`}`, status)
	}

	// Four tablets are credited, and three of them can be sold again. The
	// credit is 4 x 1120 less 8%, plus tax. The goods return at their old cost.
	revision := a.get("/api/revision")
	has(t, a.do("POST", "/api/actions/credit_invoice/preview", `{"id":4,"version":1,"credit_lines":[{"crl_ivl_fk":9,"crl_quantity":4,"crl_returned":3}]}`, 200),
		`"crd_amount":{"input":"4461.63","text":"$4,461.63"}`, `"crd_balance":{"input":"0.00"`)
	if a.get("/api/revision") != revision {
		t.Fatal("a preview was saved")
	}
	has(t, credit("4", "1", `,"credit_lines":[{"crl_ivl_fk":9,"crl_quantity":4,"crl_returned":3}]`, 200), `"inv_credited":4461.63`, `"inv_balance":21611.03`, `"inv_status":"Open"`)
	has(t, a.get("/api/credits/3"), `"crd_amount":4461.63`, `"crd_applied":4461.63`, `"crd_balance":0`, `"crd_cost":2367`)
	has(t, a.get("/postings/17"), "Product sales", "Sales tax payable", "Receivables", "Inventory", "Cost of sales", "$2,367.00")
	has(t, a.get("/products/8"), "CRD-3")
	has(t, a.get("/deliveries/4"), "3 of 20")
	if got := a.stockAgrees(); got != worth+2367 {
		t.Fatalf("stock is worth %.2f after a return, wanted %.2f", got, worth+2367)
	}
	credit("4", "1", "", 409)
	version := "2"

	// No more than was invoiced, and no more back than was credited.
	has(t, credit("4", version, `,"credit_lines":[{"crl_ivl_fk":9,"crl_quantity":17,"crl_returned":0}]`, 422), "Rugged tablet: Left to credit cannot go below zero")
	has(t, credit("4", version, `,"credit_lines":[{"crl_ivl_fk":9,"crl_quantity":1,"crl_returned":2}]`, 422), "Credited but not returned cannot go below zero")
	a.do("POST", "/api/actions/void_invoice", `{"id":4,"version":2}`, 409)

	// The rest of an unpaid invoice closes it without a payment, to the cent.
	has(t, credit("4", version, "", 200), `"inv_balance":0`, `"inv_status":"Credited"`, `"inv_left":0`)
	credit("4", "3", "", 409)
	has(t, a.get("/invoices/4"), "20 of 20", "CRD-4")
	a.stockAgrees()

	// Small credits round one by one and still add up to the invoice.
	code := a.taxCode("Reduced 10%", "10")
	a.do("POST", "/api/orders", `{"sor_name":"Odd cents","sor_acc_fk":1,"order_lines":[{"sol_name":"Clip","sol_quantity":3,"sol_price":0.33,"sol_discount":50,"sol_txc_fk":`+code+`,"sol_lac_fk":4000}]}`, 200)
	a.do("POST", "/api/actions/book_order", `{"id":7,"version":1}`, 200)
	a.do("POST", "/api/actions/release_order", `{"id":7,"version":2}`, 200)
	a.do("POST", "/api/actions/deliver_order", `{"id":7,"version":3,"dlv_date":"2026-12-21"}`, 200)
	for _, v := range []string{"1", "2", "3"} {
		credit("5", v, `,"credit_lines":[{"crl_ivl_fk":11,"crl_quantity":1,"crl_returned":0}]`, 200)
	}
	has(t, a.get("/api/invoices/5"), `"inv_amount":0.55`, `"inv_credited":0.55`, `"inv_balance":0`, `"inv_status":"Credited"`)

	// Goods from a new delivery go back at the cost they left with, even when
	// the average has changed since.
	a.do("POST", "/api/actions/deliver_order", `{"id":6,"version":1,"dlv_date":"2026-12-21","delivery_lines":[{"dll_sol_fk":16,"dll_quantity":10}]}`, 200)
	a.do("POST", "/api/actions/count_stock", `{"id":9,"version":3,"cnt_quantity":100,"cnt_price":90,"cnt_date":"2026-12-21","cnt_reason":"Found a box"}`, 200)
	credit("6", "1", `,"credit_lines":[{"crl_ivl_fk":12,"crl_quantity":2,"crl_returned":2}]`, 200)
	has(t, a.get("/api/credits/8"), `"crd_cost":144`)
	a.stockAgrees()

	// A partly paid invoice: the credit first clears what is due. The rest is
	// money the customer gets back, in one refund or more.
	has(t, credit("3", "1", "", 200), `"inv_status":"Paid"`, `"inv_balance":0`)
	has(t, a.get("/credits/9"), "Refund due", "$20,000.00", "Record refund")
	refund := func(version, amount, reference string, status int) string {
		return a.do("POST", "/api/actions/refund_credit", `{"id":9,"version":`+version+`,"pay_amount":`+amount+`,"pay_date":"2026-12-21","pay_reference":"`+reference+`"}`, status)
	}
	has(t, refund("1", "20000.01", "REF-1", 422), "To refund cannot go below zero")
	has(t, refund("1", "5000", "REF-1", 200), `"crd_balance":15000`)
	has(t, refund("2", "15000", "REF-2", 200), `"crd_balance":0`)
	refund("3", "1", "REF-3", 409)
	has(t, a.get("/credits/9"), "Refunded", "REF-1", "REF-2")
	has(t, a.get("/api/invoices/3"), `"inv_paid":20000`)
	has(t, a.get("/payments"), "CRD-9")
	a.stockAgrees()
	a.receivablesAgree()
	has(t, a.get("/ledger"), "In balance")

	// Credit notes are only written by the action, and they are final.
	a.do("POST", "/api/credits", `{"crd_name":"Gift","crd_inv_fk":1,"crd_acc_fk":4,"crd_date":"2026-12-21","crd_reason":"None"}`, 422)
	a.do("PATCH", "/api/credits/1", `{"crd_version":1,"crd_reason":"Other"}`, 422)
	a.do("POST", "/api/actions/reverse_entry", `{"id":17,"version":1}`, 409)
	has(t, a.get("/api/reports/working_capital"), `"refunds"`, "922.45")
}

func TestReturnRoles(t *testing.T) {
	apart(t)
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: demo(t), Identities: []bk.Identity{
		{Login: "operations", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "controller", User: 1, Role: "finance", Secret: "finance"},
	}})
	a.token = "ops"
	has(t, a.get("/credits/2"), "Temperature sensor")
	a.do("POST", "/api/actions/credit_invoice", `{"id":2,"version":1,"crd_date":"2026-12-21","crd_reason":"Late"}`, 403)
	a.do("POST", "/api/actions/credit_invoice/preview", `{"id":2,"version":1}`, 403)
	a.token = "finance"
	has(t, a.get("/credits"), "Refunds to send")
	has(t, a.get("/credits/2"), "Record refund")
	has(t, a.rpc("tools/call", `{"name":"act_credit_invoice","arguments":{"id":1,"version":1,"crd_date":"2026-12-21","crd_reason":"Fewer hours","credit_lines":[{"crl_ivl_fk":2,"crl_quantity":10,"crl_returned":0}]}}`), `"inv_balance":54000`)
}

// The saved workspace is from the version before credit notes. Its invoices
// can be credited, but their goods are not tied to a delivery line.
func TestUpgradeCredits(t *testing.T) {
	apart(t)
	b, e := os.ReadFile("testdata/before-credits.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	worth := a.stockAgrees()
	has(t, a.get("/ledger"), "In balance")
	page := a.get("/invoices/5")
	has(t, page, "Partly paid", "crl_quantity")
	if strings.Contains(page, "data-follows") {
		t.Fatal("offers to restock goods without a known cost")
	}
	has(t, a.do("POST", "/api/actions/credit_invoice", `{"id":5,"version":3,"crd_date":"2026-12-21","crd_reason":"Cancelled"}`, 200), `"inv_status":"Paid"`)
	has(t, a.get("/api/credits/1"), `"crd_balance":1000`, `"crd_cost":0`)
	if a.stockAgrees() != worth {
		t.Fatal("a credit without returned goods changed the stock")
	}
	a.receivablesAgree()
}
