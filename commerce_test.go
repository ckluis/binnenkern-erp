package erp_test

import (
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

func TestCommerce(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: demo(t), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	a := open(t, o)
	for _, r := range []string{"orders", "invoices", "purchases", "bills", "postings", "deliveries", "receipts", "credits"} {
		has(t, a.get("/"+r), `class="register"`)
		has(t, a.get("/"+r+"/1"), `class="doc"`, `class="lines`)
	}
	for _, r := range []string{"payments", "suppliers"} {
		has(t, a.get("/"+r), `class="register"`)
		has(t, a.get("/"+r+"/1"), `class="doc narrow"`)
	}
	has(t, a.get("/accounts/4"), "Enterprise support", "Open invoices", "New order")
	has(t, a.get("/opportunities/103"), "Sales order #1")
	if s := a.rpc("tools/list", "{}"); strings.Contains(s, "update_payments") || strings.Contains(s, "create_payments") {
		t.Fatal("direct financial writes advertised")
	}

	// The preview and the saved order price lines the same way.
	order := `"sor_name":"Dock refit","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":1,"sol_quantity":3,"sol_discount":10},{"sol_prd_fk":3,"sol_quantity":2.5}]`
	has(t, a.do("POST", "/api/orders", `{`+order+`}`, 200), `"sor_id":7`, `"sor_status":"Draft"`)
	// 3 x 1850 less 10% is 4995, plus 500 of untaxed work. Tax is 412.09.
	has(t, a.get("/api/orders/7"), `"sor_subtotal":5495`, `"sor_tax":412.09`, `"sor_amount":5907.09`)
	has(t, a.get("/orders/7"), "$5,907.09", "Book order", `name="order_lines[0][sol_quantity]"`)
	a.do("POST", "/api/orders", `{"sor_name":"Empty","sor_acc_fk":1,"order_lines":[]}`, 422)
	a.do("PATCH", "/api/orders/7", `{"sor_amount":1,"sor_version":1}`, 422)

	a.do("POST", "/api/actions/release_order", `{"id":7,"version":1}`, 409)
	a.do("POST", "/api/actions/book_order", `{"id":7,"version":1}`, 200)
	a.do("PATCH", "/api/orders/7", `{"sor_name":"Changed after booking","sor_version":2}`, 422)
	a.do("POST", "/api/actions/release_order", `{"id":7,"version":2}`, 200)
	a.do("POST", "/api/actions/deliver_order", `{"id":7,"version":3,"dlv_date":"2026-12-21"}`, 200)
	a.do("POST", "/api/actions/deliver_order", `{"id":7,"version":3,"dlv_date":"2026-12-21"}`, 409)
	has(t, a.get("/orders/7"), "INV-5", "JRN-17", "DLV-5")
	has(t, a.get("/api/invoices/5"), `"inv_amount":5907.09`, `"inv_balance":5907.09`)
	has(t, a.get("/postings/17"), "Cost of sales", "$3,360.00", "Receivables", "Product sales", "Services", "Sales tax payable", "$412.09")

	// Payments can be partial, but never more than what is due.
	pay := `"pay_date":"2026-12-21","pay_reference":`
	a.do("POST", "/api/actions/collect_invoice", `{"id":5,"version":1,"pay_amount":5907.10,`+pay+`"BANK-41"}`, 422)
	has(t, a.rpc("tools/call", `{"name":"act_collect_invoice","arguments":{"id":5,"version":1,"pay_amount":907.09,`+pay+`"BANK-42"}}`), "Open")
	has(t, a.get("/invoices/5"), "Partly paid", "$5,000.00", "BANK-42")
	a.do("POST", "/api/actions/collect_invoice", `{"id":5,"version":2,"pay_amount":1000,`+pay+`"BANK-42"}`, 422)
	a.do("POST", "/api/actions/void_invoice", `{"id":5,"version":2}`, 409)
	has(t, a.do("POST", "/api/actions/collect_invoice", `{"id":5,"version":2,"pay_amount":5000,`+pay+`"BANK-43"}`, 200), `"inv_status":"Paid"`)

	// Winning a deal drafts an order that sales can still change.
	a.do("POST", "/api/actions/win_deal", `{"id":100,"version":1}`, 200)
	has(t, a.get("/orders/8"), "Route optimization", "Book order", "data-calculate")

	// A purchase records who asked for it, and that person cannot approve it.
	a.do("POST", "/api/purchases", `{"pur_name":"Hosting","pur_sup_fk":3,"pur_usr_fk":2,"purchase_lines":[{"pul_name":"Servers","pul_quantity":4,"pul_price":110,"pul_lac_fk":6100}]}`, 422)
	has(t, a.do("POST", "/api/purchases", `{"pur_name":"Hosting","pur_sup_fk":3,"purchase_lines":[{"pul_name":"Servers","pul_quantity":4,"pul_price":110,"pul_lac_fk":6100}]}`, 200), `"pur_usr_fk":1`)
	has(t, a.get("/api/purchases/8"), `"pur_amount":440`)
	a.do("POST", "/api/actions/approve_purchase", `{"id":8,"version":1}`, 403)
	a.do("POST", "/api/actions/receive_purchase", `{"id":2,"version":1,"rcp_date":"2026-12-21","rcp_reference":"DN-4471"}`, 200)
	has(t, a.get("/purchases/2"), "BIL-5")
	has(t, a.get("/api/receipts"), `"rcp_reference":"DN-4471"`)
	a.do("POST", "/api/actions/settle_bill", `{"id":1,"version":1,"pay_amount":1200,`+pay+`"PAY-12"}`, 200)
	has(t, a.get("/bills/1"), "Partly paid", "$2,000.00")

	// Entries balance to the cent, and a posted entry is reversed, not edited.
	entry := func(credit string) string {
		return `{"jrn_name":"Accrual","posting_lines":[{"jln_lac_fk":6000,"jln_debit":500.25},{"jln_lac_fk":2000,"jln_credit":` + credit + `}]}`
	}
	a.do("POST", "/api/postings", `{}`, 422)
	a.do("POST", "/api/postings", entry("500.24"), 422)
	has(t, a.do("POST", "/api/postings", entry("500.25"), 200), `"jrn_id":22`)
	a.do("PATCH", "/api/postings/22", `{"jrn_name":"Other","jrn_version":1}`, 422)
	a.do("POST", "/api/actions/reverse_entry", `{"id":22,"version":1}`, 200)
	has(t, a.get("/postings/23"), "$500.25", "Operating expenses")
	has(t, a.get("/ledger"), "In balance", "Total assets")
	has(t, a.get("/ledger/1100"), "journal lines by posting date")
}

func TestCommerceRoles(t *testing.T) {
	apart(t)
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: demo(t), Identities: []bk.Identity{
		{Login: "operations", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "purchasing", User: 2, Role: "buyer", Secret: "buyer"},
		{Login: "controller", User: 1, Role: "finance", Secret: "finance"},
		{Login: "sales", User: 1, Role: "rep", Secret: "rep"},
	}})
	a.token = "rep"
	a.do("POST", "/api/actions/release_order", `{"id":1,"version":1}`, 403)
	if strings.Contains(a.rpc("tools/list", "{}"), "act_collect_invoice") {
		t.Fatal("rep has finance tool")
	}
	a.token = "buyer"
	has(t, a.get("/purchases/1"), "Approve purchase")
	a.do("POST", "/api/actions/approve_purchase", `{"id":1,"version":1}`, 200)
	a.token = "ops"
	has(t, a.get("/orders/1"), "Release order")
	a.do("POST", "/api/actions/receive_purchase", `{"id":1,"version":2,"rcp_date":"2026-12-21"}`, 200)
	a.do("POST", "/api/actions/settle_bill", `{"id":1,"version":1,"pay_amount":1,"pay_date":"2026-12-21","pay_reference":"ABC"}`, 403)
	a.token = "finance"
	has(t, a.get("/bills"), "Warehouse site survey")
	has(t, a.rpc("tools/call", `{"name":"act_settle_bill","arguments":{"id":1,"version":1,"pay_amount":3200,"pay_date":"2026-12-21","pay_reference":"BANK-123"}}`), "Paid")
	has(t, a.get("/api/reports/trial_balance"), "278033.32")
}

func TestScenariosAndLocales(t *testing.T) {
	apart(t)
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app"})
	has(t, a.get("/api/evaluations?replay=1"), "Order to cash", "Purchase to payment")
	for locale, want := range map[string]string{"en-US": "$489,123.33", "nl-NL": "489.123,33", "de-DE": "489.123,33"} {
		r := httptest.NewRequest("GET", "http://localhost/app/ledger", nil)
		r.Header.Set("Accept-Language", locale)
		w := httptest.NewRecorder()
		a.h.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: status %d, missing equity %s", locale, w.Code, want)
		}
	}
}
