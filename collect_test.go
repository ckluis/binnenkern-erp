package erp_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// balancesAgree checks every customer and supplier. The running account ends
// at the open documents less the credit that is left, and the aging report
// adds up to the same documents.
func (a *suite) balancesAgree() {
	a.t.Helper()
	a.duesAgree()
	a.taxAgrees()
	list := func(route string) (out []map[string]any) {
		a.t.Helper()
		if e := json.Unmarshal([]byte(a.get("/api/"+route)), &out); e != nil {
			a.t.Fatal(e)
		}
		return out
	}
	var aging struct {
		Collections map[string]struct {
			Total float64
			Ages  []struct{ Total float64 }
		}
	}
	if e := json.Unmarshal([]byte(a.get("/api/reports/aging")), &aging); e != nil {
		a.t.Fatal(e)
	}
	deposits := list("payments")
	for _, x := range []struct{ name, collection, parties, id, docs, party, status, balance, credits, creditor, left string }{
		{"receivable", "receivable", "accounts", "acc_id", "invoices", "inv_acc_fk", "inv_status", "inv_balance", "credits", "crd_acc_fk", "crd_balance"},
		{"payable", "payable", "suppliers", "sup_id", "bills", "bil_sup_fk", "bil_status", "bil_balance", "returns", "ret_sup_fk", "ret_balance"},
	} {
		docs, credits, all := list(x.docs), list(x.credits), 0.0
		for _, party := range list(x.parties) {
			want := 0.0
			for _, d := range docs {
				if d[x.party] == party[x.id] && d[x.status] == "Open" {
					want += d[x.balance].(float64)
					all += d[x.balance+"_home"].(float64)
				}
			}
			for _, c := range credits {
				if c[x.creditor] == party[x.id] {
					want -= c[x.left].(float64)
				}
			}
			for _, p := range deposits {
				if p["pay_"+x.party[4:]] == party[x.id] {
					want -= p["pay_left"].(float64)
				}
			}
			var s struct{ Closing float64 }
			if e := json.Unmarshal([]byte(a.get(fmt.Sprintf("/api/statements/%s/%v", x.name, party[x.id]))), &s); e != nil {
				a.t.Fatal(e)
			}
			if math.Abs(s.Closing-want) > .001 {
				a.t.Fatalf("%s %v: the statement closes at %.2f, the documents at %.2f", x.parties, party[x.id], s.Closing, want)
			}
		}
		c, ages := aging.Collections[x.collection], 0.0
		for _, step := range c.Ages {
			ages += step.Total
		}
		if math.Abs(c.Total-all) > .001 || math.Abs(ages-all) > .001 {
			a.t.Fatalf("%s: open documents are %.2f, the report has %.2f and its ages %.2f", x.docs, all, c.Total, ages)
		}
	}
}

func TestCollecting(t *testing.T) {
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
		{Login: "seller", User: 2, Role: "sales", Secret: "sales"},
		{Login: "operations", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "purchasing", User: 3, Role: "buyer", Secret: "buyer"},
	}
	a := open(t, o)
	a.token = "finance"
	today := clock().UTC().Format(time.DateOnly)
	a.balancesAgree()
	a.statementsAgree()

	// One payment covers the oldest invoice first and leaves the rest open.
	has(t, a.get("/aging/5"), "Clinic onboarding", "Clinic tablet rollout", "Record payment", "Remind", "data-spread", "data-part")
	has(t, a.do("POST", "/api/actions/collect_account/preview", `{"id":5,"version":1,"pay_amount":27890.27,"pay_date":"`+today+`","pay_reference":"ACH-1"}`, 200), `"pay_advance"`, "$0.01")
	a.do("POST", "/api/actions/collect_account", `{"id":5,"version":1,"pay_amount":100,"pay_date":"2026-10-15","pay_reference":"ACH-1"}`, 422)
	a.do("POST", "/api/actions/collect_account", `{"id":5,"version":1,"pay_amount":10000,"pay_date":"`+today+`","pay_reference":"ACH-1"}`, 200)
	has(t, a.get("/api/invoices/7"), `"inv_status":"Paid"`, `"inv_balance":0`)
	has(t, a.get("/api/invoices/3"), `"inv_status":"Open"`, `"inv_balance":17890.26`)
	has(t, a.get("/api/payments/9"), `"pay_acc_fk":5`, `"pml_amount":8000`, `"pml_amount":2000`)
	has(t, a.get("/payments/9"), "Covers", "INV-7", "INV-3")
	has(t, a.get("/invoices/3"), "ACH-1", "part of $10,000.00")
	has(t, a.get("/payments"), "Arcwell", "INV-7, INV-3")
	has(t, a.get("/api/postings/58"), `"jrn_amount":10000`, `"jrn_pay_fk":9`)
	a.balancesAgree()
	a.statementsAgree()

	// A payment that names its invoices skips the others.
	a.do("POST", "/api/actions/collect_account", `{"id":1,"version":1,"pay_amount":500,"pay_date":"`+today+`","pay_reference":"ACH-2","payment_lines":[{"pml_inv_paid_fk":4,"pml_amount":500}]}`, 200)
	has(t, a.get("/api/invoices/8"), `"inv_paid":0`)
	has(t, a.get("/api/invoices/4"), `"inv_paid":500`)

	// A payment run gives every supplier a payment of its own.
	out := a.do("POST", "/api/actions/settle_supplier/each", `{"rows":[{"id":3,"version":1},{"id":5,"version":1}],"pay_date":"`+today+`","pay_reference":"RUN-1"}`, 200)
	has(t, out, `"failed":[]`)
	has(t, a.get("/api/bills/1"), `"bil_status":"Paid"`)
	has(t, a.get("/api/bills/5"), `"bil_status":"Paid"`)
	has(t, a.get("/api/bills/3"), `"bil_status":"Paid"`)
	has(t, a.get("/suppliers/3"), "RUN-1-SUP-3")
	a.balancesAgree()
	a.statementsAgree()

	// Reminders name only what is overdue, and the wording follows the count.
	if today <= "2027-01-04" {
		// Their only open invoice is due on that day.
		a.do("POST", "/api/actions/remind_account", `{"id":4,"version":1,"rmd_until":"2099-01-01"}`, 409)
	}
	a.do("POST", "/api/actions/remind_account/each", `{"rows":[{"id":7,"version":1},{"id":2,"version":1}],"rmd_until":"2099-01-01"}`, 200)
	has(t, a.get("/api/reminders/3"), `"rmd_level":3`, `"rmd_amount":6400`, `"rmd_name":"Meridian"`)
	has(t, a.get("/api/reminders/4"), `"rmd_level":1`, `"rmd_amount":5800`)
	has(t, a.get("/app/print/reminders/3"), "Final reminder", "Despite our earlier reminders", "Jan 1, 2099")
	has(t, a.get("/app/print/reminders/4"), "Payment reminder", "may have slipped your attention")
	has(t, a.get("/reminders/3"), "Final reminder", "INV-5")
	var late struct {
		Version int `json:"inv_version"`
	}
	if e := json.Unmarshal([]byte(a.get("/api/invoices/5")), &late); e != nil {
		t.Fatal(e)
	}
	a.do("POST", "/api/actions/collect_invoice", fmt.Sprintf(`{"id":5,"version":%d,"pay_amount":6400,"pay_date":"`+today+`","pay_reference":"ACH-3"}`, late.Version), 200)
	has(t, a.get("/reminders/3"), "Settled")
	a.do("POST", "/api/reminders", `{"rmd_name":"Mine","rmd_acc_fk":1}`, 403)

	// A statement prints for one customer or for several.
	has(t, a.get("/app/print/accounts/5?period="+today[:4]), "Opening balance", "Payment ACH-1", "$17,890.26", "Still open today")
	has(t, a.get("/app/print/accounts/5?period=2026-11"), "November 2026", "$8,000.00")
	has(t, a.get("/app/print/accounts?where=acc_id:eq:1&where=acc_id:eq:4"), "Northwind", "Orbit Labs", "Unused credit CRD-2")

	// The other roles neither see nor do any of this.
	for _, token := range []string{"sales", "ops", "buyer"} {
		a.token = token
		a.do("GET", "/api/statements/receivable/1", "", 403)
		a.do("GET", "/api/reports/aging", "", 403)
		a.do("GET", "/api/reminders", "", 404)
		a.do("GET", "/app/print/accounts/1", "", 404)
		a.do("POST", "/api/actions/collect_account", `{"id":1,"version":2,"pay_amount":1,"pay_date":"`+today+`","pay_reference":"NO-1"}`, 403)
	}
	a.token = "buyer"
	without(t, a.get("/suppliers/6"), "Open bills", "Record payment")
	a.token = "admin"
	has(t, a.get("/accounts/5"), "<small>Statement</small>")
	has(t, a.get("/accounts"), ">$17,890.26</a>")
}

// Data from the version before customer accounts opens unchanged. Its payments
// name no customer, and still count on the statement.
func TestUpgradeToCollecting(t *testing.T) {
	apart(t)
	b, e := os.ReadFile("testdata/before-collecting.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/api/payments/1"), `"pay_acc_fk":null`)
	has(t, a.get("/payments"), "Orbit Labs", "INV-2")
	a.balancesAgree()
	a.statementsAgree()
	a.do("POST", "/api/actions/collect_account", `{"id":4,"version":2,"pay_amount":51000,"pay_date":"2026-12-21","pay_reference":"NEW-1"}`, 200)
	a.do("POST", "/api/actions/settle_supplier", `{"id":6,"version":2,"pay_amount":11825,"pay_date":"2026-12-21","pay_reference":"NEW-2"}`, 200)
	a = open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/api/invoices/1"), `"inv_status":"Paid"`, `"inv_paid":56000`)
	a.balancesAgree()
	a.statementsAgree()
}
