package erp_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// within is the same workspace seen from another company.
func (a *suite) within(word string) *suite {
	h := a.h
	return &suite{a.t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.URL.Path = "/" + word + strings.TrimPrefix(r.URL.Path, "/app")
		h.ServeHTTP(w, r)
	}), a.token}
}

// Two companies share customers and products, and nothing else.
func TestCompanies(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
		{Login: "controller", User: 4, Role: "finance", Secret: "finance"},
		{Login: "group", User: 4, Role: "finance", Secret: "group", Companies: []string{"first", "harbor"}},
		{Login: "seller", User: 2, Role: "sales", Secret: "sales", Companies: []string{"harbor"}},
	}
	a := open(t, o)
	a.token = "admin"

	// One company alone looks as before.
	without(t, a.get("/app/home"), "popovertarget=\"offices\"", "All companies", "Set up")
	has(t, a.get("/app/company"), "Do you have another company?")
	was := a.figures("trial_balance")

	a.do("POST", "/api/companies", `{"name":"Harbor Tools Inc.","word":"harbor"}`, 200)
	b := a.within("harbor")
	has(t, a.get("/app/home"), "popovertarget=\"offices\"", "Harbor Tools Inc.", `href="/harbor/"`)
	has(t, b.get("/app/home"), "Set up Harbor Tools Inc.")
	has(t, b.get("/app/company"), "Enter the opening balances", "Add the bank account")
	without(t, b.get("/app/inbox"), "Ridgeline", "Meridian")

	// Every page opens with nothing in it.
	pages, e := os.ReadDir("app/pages")
	if e != nil {
		t.Fatal(e)
	}
	for _, page := range pages {
		name := strings.TrimSuffix(page.Name(), ".html")
		for _, path := range []string{"/app/" + name, "/app/" + name + "/1"} {
			r := httptest.NewRequest("GET", "http://localhost"+path, nil)
			r.Header.Set("Authorization", "Bearer admin")
			w := httptest.NewRecorder()
			b.h.ServeHTTP(w, r)
			if w.Code >= 500 {
				t.Errorf("%s: %d %.300s", path, w.Code, w.Body.String())
			}
			if at := strings.Index(w.Body.String(), `="/app/`); at >= 0 && !strings.Contains(w.Body.String()[at:at+20], `="/app/"`) {
				t.Errorf("%s leads to the first company: %.80s", path, w.Body.String()[at:])
			}
		}
	}

	// So do the pages of the framework, for a definition of this size.
	for _, path := range []string{"studio", "platform", "observe", "privacy", "help", "guide"} {
		b.do("GET", "/"+path, "", 200)
	}

	// It starts with a bank account, opening balances and goods.
	b.do("PATCH", "/api/company/1", fmt.Sprintf(`{"cpy_version":%v,"cpy_address":"3 Pier Road","cpy_taxid":"99-0000001"}`, b.list("company")[0]["cpy_version"]), 200)
	bank := b.add("banks", `{"bnk_name":"Checking","bnk_lac_fk":1000,"bnk_opening":5000,"bnk_start":"2026-12-01"}`)
	b.add("postings", `{"jrn_name":"Opening balances","jrn_date":"2026-12-01","posting_lines":[{"jln_lac_fk":1000,"jln_debit":5000},{"jln_lac_fk":3000,"jln_credit":5000}]}`)
	without(t, b.get("/app/company"), "Enter the opening balances")
	b.perform("count_stock", "products", "8", `,"cnt_whs_fk":1,"cnt_quantity":10,"cnt_price":40,"cnt_date":"2026-12-02","cnt_reason":"Count"`, 200)
	before := a.list("products")[7]["prd_onhand"]

	// An order goes all the way to the money.
	order := b.add("orders", `{"sor_name":"Tablets","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":8,"sol_quantity":4,"sol_price":100}]}`)
	if order != 1 {
		t.Fatal("the first order has number", order)
	}
	b.does("book_order", "orders", order, "", 200)
	b.does("release_order", "orders", order, "", 200)
	line := b.last("order_lines", "sol")
	b.does("deliver_order", "orders", order, fmt.Sprintf(`"dlv_date":"2026-12-03","delivery_lines":[{"dll_sol_fk":%d,"dll_quantity":4}]`, line), 200)
	inv := b.last("invoices", "inv")
	if inv != 1 {
		t.Fatal("the first invoice has number", inv)
	}
	paper := b.get("/app/print/invoices/1")
	has(t, paper, "Harbor Tools Inc.", "3 Pier Road")
	without(t, paper, "Fieldwork Supply")
	due := b.one("/api/invoices/1")["inv_balance"].(float64)
	b.does("collect_invoice", "invoices", inv, fmt.Sprintf(`"pay_amount":%v,"pay_date":"2026-12-04","pay_reference":"H-1","pay_bnk_fk":%d`, due, bank), 200)
	b.holds("invoices", inv, map[string]any{"inv_status": "Paid"})
	b.holds("products", 8, map[string]any{"prd_onhand": 6})
	b.currenciesAgree()

	// Nothing of it is in the first company.
	if now := a.figures("trial_balance"); now != was {
		t.Error("the books of the first company changed")
	}
	if now := a.list("products")[7]["prd_onhand"]; now != before {
		t.Errorf("the first company has %v tablets, it had %v", now, before)
	}

	// Each closes its own months.
	b.add("periods", `{"per_name":"December 1 to 10","per_end":"2026-12-10"}`)
	entry := `{"jrn_name":"Rent","jrn_date":"2026-12-05","posting_lines":[{"jln_lac_fk":6000,"jln_debit":100},{"jln_lac_fk":1000,"jln_credit":100}]}`
	b.do("POST", "/api/postings", entry, 422)
	a.do("POST", "/api/postings", entry, 200)

	// Figures of both, for whoever works in both.
	a.token = "group"
	page := a.get("/app/companies?period=2026-12")
	has(t, page, "Fieldwork Supply Co.", "Harbor Tools Inc.", "Together", "$400.00", "Net income")
	has(t, a.get("/app/companies?view=balance&period=2026-12"), "Earnings to date", "Total assets", "Harbor Tools Inc.")
	a.token = "finance"
	page = a.get("/app/companies?period=2026-12")
	without(t, page, "Harbor Tools", "Together")
	a.do("GET", "/harbor/invoices", "", 403)
	a.token = "sales"
	a.do("GET", "/app/orders", "", 403)
	has(t, a.get("/harbor/orders"), "Tablets")
	a.do("GET", "/harbor/companies", "", 404)
}

// figures is a report as text, without the number of the revision.
func (a *suite) figures(name string) string {
	a.t.Helper()
	text := a.get("/api/reports/" + name + "?period=2026-11")
	at := strings.Index(text, `"collections"`)
	if at < 0 {
		a.t.Fatal(text)
	}
	return text[at : at+strings.Index(text[at:], `"metric`)]
}
