package erp_test

import (
	bk "github.com/ckluis/binnenkern/framework"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestCommerce(t *testing.T) {
	o := bk.Options{Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := bk.Open(o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	a := open(t, o)
	for _, r := range []string{"orders", "invoices", "purchases", "bills", "postings"} {
		has(t, a.get("/"+r), "document-register", "To collect")
		has(t, a.get("/"+r+"/1"), "document-detail")
	}
	has(t, a.get("/accounts/4"), "Enterprise support", "Open invoices")
	has(t, a.get("/opportunities/103"), "Sales order #1")
	if s := a.rpc("tools/list", "{}"); strings.Contains(s, "update_invoices") || strings.Contains(s, "create_postings") {
		t.Fatal("direct financial writes advertised")
	}
	a.do("POST", "/api/purchases", `{"pur_name":"Hosting","pur_amount":440,"pur_status":"Requested","pur_vendor":"West","pur_usr_fk":2}`, 422)
	has(t, a.do("POST", "/api/purchases", `{"pur_name":"Hosting","pur_amount":440,"pur_status":"Requested","pur_vendor":"West"}`, 200), `"pur_usr_fk":1`)
	a.do("POST", "/api/actions/approve_purchase", `{"id":4,"version":1}`, 403)
	a.do("POST", "/api/postings", `{}`, 422)
	a.do("PATCH", "/api/invoices/1", `{"inv_amount":10,"inv_version":1}`, 422)
	a.do("POST", "/api/actions/win_deal", `{"id":100,"version":1}`, 200)
	has(t, a.get("/orders/3"), "Route optimization", "Release order")
	a.do("POST", "/api/actions/deliver_order", `{"id":3,"version":1}`, 409)
	a.do("POST", "/api/actions/release_order", `{"id":3,"version":1}`, 200)
	a.do("POST", "/api/actions/deliver_order", `{"id":3,"version":2}`, 200)
	a.do("POST", "/api/actions/deliver_order", `{"id":3,"version":2}`, 409)
	has(t, a.get("/orders/3"), "Invoice #2", "Receivables")
	has(t, a.get("/invoices/2"), "Record full payment")
	has(t, a.rpc("tools/call", `{"name":"act_collect_invoice","arguments":{"id":2,"version":1,"inv_reference":"BANK-42"}}`), "Paid")
	a.do("POST", "/api/actions/collect_invoice", `{"id":1,"version":1,"inv_reference":"BANK-42"}`, 422)
	has(t, a.get("/api/invoices/1"), `"inv_status":"Open"`)
	has(t, a.get("/api/postings/4"), "Cash", "Receivables", "185000")
	a.do("GET", "/api/postings/5", "", 404)
	a.do("POST", "/api/actions/receive_purchase", `{"id":2,"version":1}`, 200)
	a.do("POST", "/api/actions/settle_bill", `{"id":2,"version":1,"bil_reference":"PAY-12"}`, 200)
	has(t, a.get("/api/postings/6"), "Payables", "Cash", "8400")
	has(t, a.get("/api/reports/working_capital"), `"Net":176600.00`, `"Net":56000.00`, `"Net":-3200.00`)
	has(t, a.get("/postings"), "Account balances", "176,600")
}

func TestCommerceRoles(t *testing.T) {
	a := open(t, bk.Options{Dir: "app", Identities: []bk.Identity{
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
	has(t, a.get("/purchases"), "Approve purchase")
	a.do("POST", "/api/actions/approve_purchase", `{"id":1,"version":1}`, 200)
	a.token = "ops"
	has(t, a.get("/orders"), "Release order")
	a.do("POST", "/api/actions/receive_purchase", `{"id":1,"version":2}`, 200)
	a.do("POST", "/api/actions/settle_bill", `{"id":2,"version":1,"bil_reference":"ABC"}`, 403)
	a.token = "finance"
	has(t, a.get("/bills"), "Warehouse site survey", "Record full payment")
	has(t, a.rpc("tools/call", `{"name":"act_settle_bill","arguments":{"id":2,"version":1,"bil_reference":"BANK-123"}}`), "Paid")
	has(t, a.get("/api/reports/working_capital"), "52800")
}

func TestScenariosAndLocales(t *testing.T) {
	a := open(t, bk.Options{Dir: "app"})
	has(t, a.get("/api/evaluations?replay=1"), "Order to cash", "Purchase to payment")
	for locale, want := range map[string]string{"en-US": "-$56,000", "nl-NL": "-56.000,00", "de-DE": "-56.000,00"} {
		r := httptest.NewRequest("GET", "http://localhost/app/postings", nil)
		r.Header.Set("Accept-Language", locale)
		w := httptest.NewRecorder()
		a.h.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: status %d, missing credit %s", locale, w.Code, want)
		}
	}
}
