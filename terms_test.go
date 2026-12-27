package erp_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// taxCode adds a tax code and returns its number.
func (a *suite) taxCode(name, rate string) string {
	a.t.Helper()
	var out struct {
		ID json.Number `json:"txc_id"`
	}
	if e := json.Unmarshal([]byte(a.do("POST", "/api/tax_codes", `{"txc_name":"`+name+`","txc_rate":`+rate+`}`, 200)), &out); e != nil {
		a.t.Fatal(e)
	}
	return out.ID.String()
}

func (a *suite) list(route string) (out []map[string]any) {
	a.t.Helper()
	if e := json.Unmarshal([]byte(a.get("/api/"+route+"?limit=500")), &out); e != nil {
		a.t.Fatal(e)
	}
	return out
}

func near(x, y float64) bool { return math.Abs(x-y) < .001 }

// Instalments always add up to their document and to what is still due on it.
// The document is due when its first open instalment is.
func (a *suite) duesAgree() {
	a.t.Helper()
	for _, k := range []struct{ docs, doc, parts, part, link string }{
		{"invoices", "inv", "invoice_parts", "ivp", "ivp_inv_fk"},
		{"bills", "bil", "bill_parts", "blp", "blp_bil_fk"},
	} {
		parts := a.list(k.parts)
		for _, d := range a.list(k.docs) {
			amount, open, n, next, due := 0.0, 0.0, 0.0, 0.0, ""
			for _, p := range parts {
				if p[k.link] != d[k.doc+"_id"] {
					continue
				}
				n++
				left := p[k.part+"_open"].(float64)
				amount += p[k.part+"_amount"].(float64)
				open += left
				if day := p[k.part+"_due"].(string); left > 0 && (due == "" || day < due) {
					next, due = left, day
				}
				if p[k.part+"_of"].(float64) < n {
					a.t.Fatalf("%s %v has more instalments than it says", k.docs, d[k.doc+"_id"])
				}
			}
			want := 0.0
			if d[k.doc+"_status"] == "Open" {
				want = d[k.doc+"_balance"].(float64)
			}
			if n == 0 || !near(amount, d[k.doc+"_amount"].(float64)) || !near(open, want) || !near(next, d[k.doc+"_next"].(float64)) || due != "" && due != d[k.doc+"_due"] {
				a.t.Fatalf("%s %v: %v instalments of %.2f with %.2f open, next %.2f on %s, for %v", k.docs, d[k.doc+"_id"], n, amount, open, next, due, d)
			}
		}
	}
}

// The tax that is not on a filed return is exactly what the tax accounts hold,
// and what was filed and not paid is what is held as tax to pay.
func (a *suite) taxAgrees() {
	a.t.Helper()
	held, waiting := map[float64]float64{}, map[float64]float64{}
	filed := map[any]float64{}
	for _, l := range a.list("posting_lines") {
		account, change := l["jln_lac_fk"].(float64), l["jln_change"].(float64)
		held[account] += change
		if account != 2200 && account != 1300 || l["jln_settles"] == true {
			continue
		}
		if l["jln_txr_filed_fk"] == nil {
			waiting[account] += change
		} else {
			filed[l["jln_txr_filed_fk"]] -= change
		}
	}
	due := 0.0
	for _, r := range a.list("tax_returns") {
		if r["txr_status"] == "Draft" {
			continue
		}
		if !near(filed[r["txr_id"]], r["txr_net"].(float64)) {
			a.t.Fatalf("return %v says %v and its entries %.2f", r["txr_id"], r["txr_net"], filed[r["txr_id"]])
		}
		if r["txr_refund"].(float64) > 0 {
			due -= r["txr_balance"].(float64)
		} else {
			due += r["txr_balance"].(float64)
		}
	}
	if !near(held[2200], waiting[2200]) || !near(held[1300], waiting[1300]) || !near(-held[2210], due) {
		a.t.Fatalf("tax accounts hold %.2f and %.2f, not filed is %.2f and %.2f, to pay %.2f against %.2f", held[2200], held[1300], waiting[2200], waiting[1300], -held[2210], due)
	}
}

func TestTermsBillsAndTax(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.InitDatabase = o.DatabaseURL != ""; o.InitDatabase {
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
		{Login: "purchasing", User: 2, Role: "buyer", Secret: "buyer"},
		{Login: "controller", User: 4, Role: "finance", Secret: "finance"},
	}
	a := open(t, o)
	as := func(token string) { a.token = token }
	act := func(name string, id int, route, prefix, more string, status int) string {
		t.Helper()
		return a.do("POST", "/api/actions/"+name, fmt.Sprintf(`{"id":%d,"version":%s%s}`, id, a.version(route, id, prefix), more), status)
	}
	agree := func() {
		t.Helper()
		token := a.token
		a.token = "admin"
		a.balancesAgree()
		a.statementsAgree()
		a.bankAgrees()
		a.token = token
	}
	as("finance")
	agree()

	// An invoice in three parts takes payments in the order they are due.
	has(t, a.get("/invoices/1"), "Three instalments", "1 of 3", "3 of 3", "$18,670.40")
	has(t, act("collect_invoice", 1, "invoices", "inv", `,"pay_amount":20000,"pay_date":"2026-12-21","pay_reference":"PART-1","pay_bnk_fk":2`, 200), `"inv_balance":36000`, `"inv_next":17329.6`, `"inv_due":"2027-02-03"`)
	has(t, a.get("/api/payments"), `"pay_bnk_fk":2`, `"pay_lac_fk":1010`)
	has(t, a.get("/print/invoices/1"), "Payment schedule", "Feb 3, 2027")
	a.do("PATCH", "/api/invoice_parts/1", `{"ivp_version":1,"ivp_open":0}`, 403)
	agree()

	// New terms change nothing about documents that have the old ones.
	a.do("POST", "/api/terms", `{"ter_name":"Wrong","term_lines":[{"tel_share":60,"tel_days":0},{"tel_share":30,"tel_days":30}]}`, 422)
	has(t, a.do("POST", "/api/terms", `{"ter_name":"End of next month","term_lines":[{"tel_share":50,"tel_days":0},{"tel_share":50,"tel_days":30,"tel_month_end":true}]}`, 200), `"ter_id":6`)

	// Rent has no purchase. A draft writes nothing until it is posted.
	reduced := a.taxCode("Reduced 5%", "5")
	entries := len(a.list("postings"))
	made := a.do("POST", "/api/bills", `{"bil_name":"Rent","bil_sup_fk":8,"bil_date":"2026-12-20","bil_ter_fk":6,"bil_reference":"R-1","bill_lines":[{"bll_name":"Office","bll_quantity":1,"bll_price":1000.01,"bll_lac_fk":6300},{"bll_name":"Cleaning","bll_quantity":2,"bll_price":50,"bll_txc_fk":`+reduced+`}]}`, 200)
	has(t, made, `"bil_id":10`, `"bil_status":"Draft"`, `"bil_amount":1105.01`, `"bil_due":"2026-12-20"`)
	a.do("POST", "/api/bills", `{"bil_name":"Rent again","bil_sup_fk":8,"bil_date":"2026-12-20","bil_reference":"R-1","bill_lines":[{"bll_name":"Office","bll_quantity":1,"bll_price":1}]}`, 422)
	if len(a.list("postings")) != entries {
		t.Fatal("a draft wrote an entry")
	}
	has(t, act("post_bill", 10, "bills", "bil", "", 200), `"bil_status":"Open"`, `"bil_balance":1105.01`)
	a.do("PATCH", "/api/bills/10", `{"bil_version":2,"bil_name":"Changed"}`, 422)
	has(t, a.get("/bills/10"), "Rent and utilities", "1 of 2", "Jan 31", "JRN-")
	agree()
	act("cancel_bill", 10, "bills", "bil", "", 409)
	has(t, act("settle_bill", 10, "bills", "bil", `,"pay_amount":600,"pay_date":"2026-12-21","pay_reference":"RENT-1"`, 200), `"bil_balance":505.01`)
	act("void_bill", 10, "bills", "bil", "", 409)
	has(t, act("repeat_bill", 10, "bills", "bil", "", 200), `"bil_id":10`)
	has(t, a.get("/bills/11"), "Draft", "Office", "Cleaning")
	act("post_bill", 11, "bills", "bil", "", 200)
	has(t, act("void_bill", 11, "bills", "bil", "", 200), `"bil_status":"Void"`)
	agree()

	// Tax a supplier charges and you claim back stays out of the cost.
	as("admin")
	a.do("PATCH", "/api/suppliers/8", `{"sup_version":`+a.version("suppliers", 8, "sup")+`,"sup_reclaim":true}`, 200)
	as("finance")
	has(t, a.do("POST", "/api/bills", `{"bil_name":"Repairs","bil_sup_fk":8,"bil_date":"2026-11-25","bill_lines":[{"bll_name":"Door","bll_quantity":1,"bll_price":200,"bll_txc_fk":`+reduced+`}]}`, 200), `"bil_reclaim":true`, `"bil_amount":210`)
	act("post_bill", 12, "bills", "bil", "", 200)
	has(t, a.get("/tax_returns/1"), "Reduced 5%", "$3,642.38")
	agree()

	// A return takes everything up to its date, and later entries wait for
	// the next one.
	before := 0
	for _, l := range a.list("posting_lines") {
		if l["jln_txr_filed_fk"] != nil {
			before++
		}
	}
	has(t, act("file_return", 1, "tax_returns", "txr", `,"txr_filed":"2026-12-21","txr_reference":"CONF-1"`, 200), `"txr_status":"Filed"`, `"txr_net":3642.38`)
	act("file_return", 1, "tax_returns", "txr", `,"txr_filed":"2026-12-21"`, 409)
	if before != 0 {
		t.Fatal("a draft return holds entries")
	}
	agree()
	has(t, a.get("/tax_returns/1"), "$3,642.38", "8.25% sales tax", "CONF-1", "Record payment")
	has(t, a.get("/print/tax_returns/1"), "Tax return", "$3,642.38")
	has(t, act("remit_return", 1, "tax_returns", "txr", `,"pay_amount":3000,"pay_date":"2026-12-21","pay_reference":"TAX-1"`, 200), `"txr_balance":642.38`)
	act("remit_return", 1, "tax_returns", "txr", `,"pay_amount":653,"pay_date":"2026-12-21","pay_reference":"TAX-2"`, 422)
	has(t, act("remit_return", 1, "tax_returns", "txr", `,"pay_amount":642.38,"pay_date":"2026-12-21","pay_reference":"TAX-2"`, 200), `"txr_status":"Settled"`)
	agree()
	has(t, a.do("POST", "/api/tax_returns", `{"txr_name":"Sales tax, December","txr_until":"2099-12-31"}`, 200), `"txr_id":2`)
	has(t, a.get("/tax_returns/2"), "After Nov 30, 2026")
	act("file_return", 2, "tax_returns", "txr", `,"txr_filed":"2026-12-21"`, 409)

	for _, token := range []string{"ops", "buyer"} {
		as(token)
		a.do("GET", "/api/tax_returns", "", 404)
		a.do("POST", "/api/bills", `{"bil_name":"Mine","bil_sup_fk":8,"bill_lines":[{"bll_name":"X","bll_quantity":1,"bll_price":1}]}`, 403)
		a.do("POST", "/api/terms", `{"ter_name":"Mine","term_lines":[{"tel_share":100,"tel_days":0}]}`, 403)
		a.do("POST", "/api/actions/post_bill", `{"id":6,"version":1}`, 403)
	}
}

// Data from the version before payment terms keeps its due dates and rates.
func TestUpgradeToTerms(t *testing.T) {
	apart(t)
	b, e := os.ReadFile("testdata/before-terms.json")
	if e != nil {
		t.Fatal(e)
	}
	var old struct {
		Rows map[string][]map[string]any `json:"rows"`
	}
	if e = json.Unmarshal(b, &old); e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	for _, k := range [][2]string{{"invoices", "inv"}, {"bills", "bil"}} {
		now := a.list(k[0])
		if len(now) != len(old.Rows[k[0]]) {
			t.Fatal("documents were lost")
		}
		for i, x := range old.Rows[k[0]] {
			if x["due"] != now[i][k[1]+"_due"] || x["amount"] != now[i][k[1]+"_amount"] {
				t.Fatalf("%s changed from %v to %v", k[0], x, now[i])
			}
		}
	}
	// A rate nobody named became a tax code of its own.
	has(t, a.get("/api/tax_codes"), `"txc_rate":8.25`, `"txc_rate":5`)
	has(t, a.get("/api/orders/11"), `"sol_rate":5`, `"sor_tax":310.25`)
	a.balancesAgree()
	a.statementsAgree()
	a.bankAgrees()
	a.do("POST", "/api/tax_returns", `{"txr_name":"All","txr_until":"2026-11-30"}`, 200)
	a.do("POST", "/api/actions/file_return", `{"id":1,"version":1,"txr_filed":"2026-12-21"}`, 200)
	a = open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/api/tax_returns/1"), `"txr_net":3652.38`)
	a.balancesAgree()
}
