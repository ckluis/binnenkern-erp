package erp_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

func TestQuotations(t *testing.T) {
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
	o.Identities = []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
		{Login: "seller", User: 2, Role: "sales", Secret: "sales"},
		{Login: "controller", User: 4, Role: "finance", Secret: "finance"},
		{Login: "operations", User: 2, Role: "fulfillment", Secret: "ops"},
	}
	a := open(t, o)
	a.token = "sales"
	has(t, a.get("/quotes"), "To send · 1", "Waiting for an answer · 1", "Expired · 1", ">Expired</span>")
	has(t, a.get("/quotes?scope=expired"), "Studio rollout")
	has(t, a.get("/create?resource=quotes&quo_opp_fk=102&quo_acc_fk=1&quo_name=Fleet"), "New quotation", `value="Fleet"`, `<option value="102"`)

	// The address comes from the customer, the writer from the login.
	out := a.do("POST", "/api/quotes", `{"quo_name":"Fleet telemetry","quo_acc_fk":1,"quo_opp_fk":102,"quote_lines":[{"qul_prd_fk":1,"qul_quantity":10,"qul_discount":10},{"qul_name":"Survey","qul_quantity":1,"qul_price":500,"qul_lac_fk":4200}]}`, 200)
	has(t, out, `"quo_id":6`, `"quo_status":"Draft"`, `410 West Kinzie Street\nChicago`, `"quo_usr_owner_fk":2`, `"quo_subtotal":17150`, `"quo_tax":1373.63`, `"quo_amount":18523.63`)
	a.do("POST", "/api/quotes", `{"quo_name":"Empty","quo_acc_fk":1}`, 422)
	a.do("PATCH", "/api/quotes/6", `{"quo_version":1,"quo_status":"Sent"}`, 422)
	a.do("POST", "/api/actions/accept_quote", `{"id":6,"version":1}`, 409)

	// A quotation whose last day has passed cannot be sent or accepted.
	a.do("PATCH", "/api/quotes/6", `{"quo_version":1,"quo_until":"2020-01-01"}`, 200)
	has(t, a.get("/quotes/6"), "The last day has passed")
	a.do("POST", "/api/actions/send_quote", `{"id":6,"version":2}`, 409)
	a.do("PATCH", "/api/quotes/6", `{"quo_version":2,"quo_until":"2099-01-01"}`, 200)
	sent := a.do("POST", "/api/actions/send_quote", `{"id":6,"version":3}`, 200)
	has(t, sent, `"quo_status":"Sent"`)
	has(t, a.get("/api/quotes/6"), `"quo_sent":"20`)
	a.do("PATCH", "/api/quotes/6", `{"quo_version":5,"quo_name":"Changed"}`, 422)
	// The deal follows what the customer now has in hand, and never goes back.
	has(t, a.do("GET", "/api/opportunities/102", "", 200), `"opp_amount":17150`, `"opp_stage":"negotiation"`)
	a.do("POST", "/api/actions/accept_quote", `{"id":2,"version":1}`, 409)

	// Accepting drafts the order and wins the deal at the agreed amount, with
	// everything a win starts and without a second order.
	a.token = "admin"
	has(t, a.get("/opportunities/102"), "QUO-6", "New quotation")
	a.token = "sales"
	a.do("POST", "/api/actions/accept_quote", `{"id":6,"version":5}`, 200)
	order := a.get("/api/orders/7")
	has(t, order, `"sor_status":"Draft"`, `"sor_quo_fk":6`, `"sor_opp_fk":102`, `"sor_amount":18523.63`, `410 West Kinzie Street\nChicago`)
	has(t, a.get("/quotes/6"), "SOR-7")
	has(t, a.get("/orders/7"), "QUO-6")
	a.do("GET", "/api/orders/8", "", 404)
	a.token = "admin"
	has(t, a.get("/api/opportunities/102"), `"opp_stage":"closedWon"`, `"opp_amount":17150`)
	if tasks := a.get("/api/tasks"); strings.Count(tasks, "Schedule customer onboarding") == 0 {
		t.Fatal("the win did not start the handover")
	}
	// The deal has its order, so a second accepted quotation is refused whole.
	a.token = "sales"
	a.do("POST", "/api/quotes", `{"quo_name":"Second","quo_acc_fk":1,"quo_opp_fk":102,"quote_lines":[{"qul_prd_fk":1}]}`, 200)
	a.do("POST", "/api/actions/send_quote", `{"id":7,"version":1}`, 200)
	has(t, a.do("POST", "/api/actions/accept_quote", `{"id":7,"version":3}`, 422), "this won opportunity already has a sales order")
	has(t, a.get("/api/quotes/7"), `"quo_status":"Sent"`)
	a.do("POST", "/api/actions/decline_quote", `{"id":7,"version":3}`, 422)
	a.do("POST", "/api/actions/decline_quote", `{"id":7,"version":3,"quo_reason":"Too late"}`, 200)
	has(t, a.get("/quotes/7"), "Too late", "Revise")
	a.do("POST", "/api/actions/revise_quote", `{"id":7,"version":4}`, 200)

	// Without a deal, accepting only drafts the order.
	a.do("POST", "/api/quotes", `{"quo_name":"Direct","quo_acc_fk":3,"quote_lines":[{"qul_prd_fk":1}]}`, 200)
	a.do("POST", "/api/actions/send_quote", `{"id":8,"version":1}`, 200)
	a.do("POST", "/api/actions/accept_quote", `{"id":8,"version":3}`, 200)
	has(t, a.get("/api/orders/8"), `"sor_quo_fk":8`, `"sor_opp_fk":null`)

	// A deal that has only just begun moves up when its quotation leaves.
	a.do("POST", "/api/quotes", `{"quo_name":"Early","quo_acc_fk":6,"quo_opp_fk":107,"quote_lines":[{"qul_prd_fk":1,"qul_quantity":2}]}`, 200)
	a.do("POST", "/api/actions/send_quote", `{"id":9,"version":1}`, 200)
	a.token = "admin"
	early, quote := a.record("/api/opportunities/107"), a.record("/api/quotes/9")
	if early["opp_stage"] != "proposal" || fmt.Sprint(early["opp_amount"]) != fmt.Sprint(quote["quo_subtotal"]) {
		t.Fatal(early, quote)
	}

	// Finance reads quotations, and fulfillment does not see them.
	a.token = "finance"
	has(t, a.get("/quotes/6"), "Accepted")
	a.do("POST", "/api/quotes", `{"quo_name":"No","quo_acc_fk":1,"quote_lines":[{"qul_prd_fk":1}]}`, 403)
	a.do("POST", "/api/actions/revise_quote", `{"id":2,"version":1}`, 403)
	a.token = "ops"
	a.do("GET", "/api/quotes/6", "", 404)
	without(t, a.get("/orders/7"), "QUO-6", "Fleet telemetry</span><small>Deal")
	without(t, a.get("/app/print/orders/7"), "17,150.01")
}

func TestPrintedDocuments(t *testing.T) {
	apart(t)
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: demo(t), Password: "pass"})
	for path, words := range map[string][]string{
		"quotes/3":     {"<title>QUO-3 Northwind</title>", "Quotation", "Jan 15, 2027", "Route data migration", "5%", "Terms", "Accepted for Northwind", "depots stay open"},
		"quotes/2":     {`data-mark="Expired"`},
		"quotes/5":     {`data-mark="Draft"`},
		"orders/6":     {"Order confirmation", "QUO-1"},
		"deliveries/1": {"Delivery note", "Received in good order"},
		"invoices/1":   {"Bill to", "900 Congress Avenue", "74-2900377", "How to pay", "Reference <strong>INV-1</strong>", "Amount due"},
		"credits/1":    {"Credit note", "Corrects invoice", "Two tablets broke in transit", "Tax "},
		"purchases/1":  {"Purchase order", `data-mark="Not approved"`, "88 Larimer Street"},
	} {
		page := a.get("/app/print/" + path)
		has(t, page, "Fieldwork Supply Co.", "/static/print.css")
		has(t, page, words...)
		without(t, page, "no value", "&lt;nil")
	}
	// A delivery note leaves prices out, and a paid invoice asks for nothing.
	without(t, a.get("/app/print/deliveries/1"), "$", "Unit price")
	for _, id := range []string{"1", "2", "3", "4"} {
		if strings.Contains(a.get("/api/invoices/"+id), `"inv_status":"Paid"`) {
			page := a.get("/app/print/invoices/" + id)
			has(t, page, `data-mark="Paid"`)
			without(t, page, "How to pay")
		}
	}
	if page := a.get("/app/print/invoices?scope=open"); strings.Count(page, "<article") != 3 {
		t.Fatal("expected three open invoices")
	}
	// An invoice keeps the address it was issued with.
	a.do("PATCH", "/api/accounts/4", `{"acc_version":1,"acc_address":"1 New Road"}`, 200)
	has(t, a.get("/app/print/invoices/1"), "900 Congress Avenue")
	a.do("PATCH", "/api/company/1", `{"cpy_version":1,"cpy_name":"Renamed Ltd"}`, 200)
	has(t, a.get("/app/print/invoices/1"), "Renamed Ltd")
	a.do("POST", "/api/company", `{"cpy_name":"Second"}`, 422)
	has(t, a.get("/company"), `value="Renamed Ltd"`, "Routing 000000000")
}

// Data from the version before quotations opens unchanged. It prints without
// company details and with the current address of a customer.
func TestUpgradeToQuotations(t *testing.T) {
	apart(t)
	b, e := os.ReadFile("testdata/before-quotes.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/quotes"), "Nothing here yet")
	has(t, a.get("/orders/1"), "Released")
	has(t, a.get("/app/print/invoices/1"), "Your company", "Add your name and address", "Orbit Labs")
	has(t, a.get("/company"), "Create company")
	a.do("POST", "/api/company", `{"cpy_name":"Harbor Trading"}`, 200)
	a.do("PATCH", "/api/accounts/4", `{"acc_version":2,"acc_address":"5 Elm Street"}`, 200)
	has(t, a.get("/app/print/invoices/1"), "Harbor Trading", "5 Elm Street")
	a.do("POST", "/api/quotes", `{"quo_name":"First","quo_acc_fk":4,"quote_lines":[{"qul_prd_fk":1}]}`, 200)
	a.do("POST", "/api/actions/send_quote", `{"id":1,"version":1}`, 200)
	a.do("POST", "/api/actions/accept_quote", `{"id":1,"version":3}`, 200)
	a = open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/api/orders/7"), `"sor_quo_fk":1`, "5 Elm Street")
	a.statementsAgree()
}
