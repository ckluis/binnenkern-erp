package erp_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// workspace opens the example company as people see it, in PostgreSQL when a database is given.
func workspace(t *testing.T) *suite {
	t.Helper()
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: copied(t, "app/seed.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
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
		{Login: "purchasing", User: 3, Role: "buyer", Secret: "buyer"},
		{Login: "operations", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "foreman", User: 4, Role: "production", Secret: "make"},
	}
	return open(t, o)
}

// read decodes an answer.
func (a *suite) read(path string, into any) {
	a.t.Helper()
	if e := json.Unmarshal([]byte(a.get(path)), into); e != nil {
		a.t.Fatal(path, e)
	}
}
func (a *suite) record(path string) map[string]any {
	a.t.Helper()
	var x map[string]any
	a.read(path, &x)
	return x
}
func (a *suite) all(route string) []map[string]any {
	a.t.Helper()
	var x []map[string]any
	a.read("/api/"+route, &x)
	return x
}
func made(t *testing.T, out, key string) int {
	t.Helper()
	var x map[string]any
	if e := json.Unmarshal([]byte(out), &x); e != nil {
		t.Fatal(e, out)
	}
	n, _ := x[key].(float64)
	return int(n)
}
func equal(t *testing.T, what string, got any, want float64) {
	t.Helper()
	if n, ok := got.(float64); !ok || math.Abs(n-want) > 0.004 {
		t.Fatalf("%s is %v, not %v", what, got, want)
	}
}

// held is the balance of an account in the journal.
func (a *suite) held(account int) float64 {
	a.t.Helper()
	sum := 0.0
	for _, j := range a.all("postings") {
		x := a.record(fmt.Sprintf("/api/postings/%v", j["jrn_id"]))
		for _, l := range x["posting_lines"].([]any) {
			if l := l.(map[string]any); int(l["jln_lac_fk"].(float64)) == account {
				sum += l["jln_debit"].(float64) - l["jln_credit"].(float64)
			}
		}
	}
	return math.Round(sum*100) / 100
}

func TestLandedCost(t *testing.T) {
	apart(t)
	a := workspace(t)
	a.token = "finance"
	stock, waiting := a.held(1200), a.held(1270)
	equal(t, "freight to spread", waiting, 900)
	average := a.record("/api/products/8")["prd_average"].(float64)
	has(t, a.get("/bills/7"), "is not part of the value of any goods yet", "Finish LCO-1")
	has(t, a.get("/landed_costs/1"), "Add to the goods", "5 of 15", "Nothing is booked yet")

	// Fifteen came in and five are left, so a third is stock and the rest cost.
	x := a.record("/api/landed_costs/1")
	equal(t, "stock part", x["lco_stock"], 300)
	equal(t, "cost part", x["lco_gone"], 600)

	// The buyer prepares it and finance books it.
	a.token = "buyer"
	a.do("POST", "/api/actions/post_landed", `{"id":1,"version":1}`, 403)
	a.do("POST", "/api/actions/add_freight", `{"id":4,"version":1,"lco_name":"Guess","lco_by":"Quantity","lco_amount":850}`, 200)
	// Bills are for finance, also as a choice.
	a.do("POST", "/api/actions/add_freight", `{"id":4,"version":2,"lco_name":"Twice","lco_by":"Quantity","lco_bil_fk":7}`, 403)
	a.token = "finance"
	a.do("PATCH", "/api/landed_costs/2", `{"lco_version":1,"lco_bil_fk":7,"lco_amount":900}`, 200)
	second := a.record("/api/landed_costs/2")
	equal(t, "amount of the bill", second["lco_amount"], 900)
	a.token = "ops"
	a.do("GET", "/api/landed_costs/1", "", 404)

	a.token = "finance"
	a.do("POST", "/api/actions/post_landed", `{"id":1,"version":1}`, 200)
	equal(t, "stock in the journal", a.held(1200), stock+300)
	equal(t, "freight still to spread", a.held(1270), 0)
	equal(t, "average cost", a.record("/api/products/8")["prd_average"], average+60)
	equal(t, "rest of the bill", a.record("/api/bills/7")["bil_unshared"], 0)
	without(t, a.get("/bills/7"), "is not part of the value")
	has(t, a.get("/receipts/4"), "LCO-1", "$60.00 each")

	// From the bill itself, for the part that no draft has yet.
	late := made(t, a.do("POST", "/api/bills", `{"bil_name":"Customs","bil_sup_fk":4,"bil_date":"2026-12-22","bil_reference":"CU-1","bill_lines":[{"bll_name":"Duty","bll_quantity":1,"bll_price":75,"bll_lac_fk":1270}]}`, 200), "bil_id")
	a.does("post_bill", "bills", late, "", 200)
	has(t, a.get("/api/inbox"), fmt.Sprintf("freight_to_spread/%d", late))
	a.does("freight_bill", "bills", late, `"lco_rcp_fk":4,"lco_amount":75,"lco_by":"Value"`, 200)
	without(t, a.get("/api/inbox"), fmt.Sprintf("freight_to_spread/%d", late))
	third := a.record("/api/landed_costs/3")
	equal(t, "duty of the bill", third["lco_shared"], 75)
	equal(t, "extra for one", third["landed_cost_lines"].([]any)[0].(map[string]any)["lcl_extra"], 5)
	a.does("freight_bill", "bills", 1, `"lco_rcp_fk":4,"lco_amount":75,"lco_by":"Value"`, 409)

	// A bill gives its freight away once, and stays while goods carry it.
	has(t, a.do("POST", "/api/actions/post_landed", fmt.Sprintf(`{"id":2,"version":%v}`, second["lco_version"]), 422), "More freight and duty would be on the goods than this bill has")
	a.do("POST", "/api/actions/void_bill", fmt.Sprintf(`{"id":7,"version":%v}`, a.record("/api/bills/7")["bil_version"]), 422)
	a.do("PATCH", "/api/landed_costs/1", `{"lco_version":2,"lco_amount":1}`, 422)
	a.do("POST", "/api/actions/cancel_landed", `{"id":1,"version":2}`, 409)
	a.do("POST", "/api/actions/cancel_landed", fmt.Sprintf(`{"id":2,"version":%v}`, second["lco_version"]), 200)

	// What was posted does not follow the stock any more.
	a.token = "admin"
	a.perform("count_stock", "products", "8", `,"cnt_whs_fk":1,"cnt_quantity":3,"cnt_price":0,"cnt_date":"2026-12-22","cnt_reason":"Broken"`, 200)
	equal(t, "left", a.record("/api/products/8")["prd_onhand"], 3)
	equal(t, "posted stock part", a.record("/api/landed_costs/1")["lco_stock"], 300)
}

func TestFreightToTheCent(t *testing.T) {
	apart(t)
	a := workspace(t)
	a.token = "admin"
	// Three products of which one has no weight.
	var goods []string
	for i, n := range []int{3, 3, 1} {
		out := a.do("POST", "/api/products", fmt.Sprintf(`{"prd_name":"Part %d","prd_code":"FR-%d","prd_stocked":true,"prd_price":20,"prd_cost":%d,"prd_weight":%d}`, i, i, 7+i, []int{2, 1, 0}[i]), 200)
		goods = append(goods, fmt.Sprintf(`{"pul_prd_fk":%d,"pul_quantity":%d,"pul_price":%d}`, made(t, out, "prd_id"), n, 7+i))
	}
	pur := made(t, a.do("POST", "/api/purchases", `{"pur_name":"Parts","pur_sup_fk":6,"purchase_lines":[`+strings.Join(goods, ",")+`]}`, 200), "pur_id")
	a.token = "finance"
	a.do("POST", "/api/actions/approve_purchase", fmt.Sprintf(`{"id":%d,"version":1}`, pur), 200)
	a.token = "admin"
	a.do("POST", "/api/actions/receive_purchase", fmt.Sprintf(`{"id":%d,"version":%v,"rcp_date":"2026-12-22"}`, pur, a.record(fmt.Sprintf("/api/purchases/%d", pur))["pur_version"]), 200)
	rcp := 0
	for _, x := range a.all("receipts") {
		if fmt.Sprint(x["rcp_pur_fk"]) == fmt.Sprint(pur) {
			rcp = int(x["rcp_id"].(float64))
		}
	}
	shares := func(by string) (map[string]any, []float64) {
		a.do("POST", "/api/actions/add_freight", fmt.Sprintf(`{"id":%d,"version":%v,"lco_name":"By %s","lco_amount":100,"lco_by":"%s"}`, rcp, a.record(fmt.Sprintf("/api/receipts/%d", rcp))["rcp_version"], by, by), 200)
		list := a.all("landed_costs")
		last := 0
		for _, x := range list {
			last = max(last, int(x["lco_id"].(float64)))
		}
		x := a.record(fmt.Sprintf("/api/landed_costs/%d", last))
		var out []float64
		sum := 0.0
		for _, l := range x["landed_cost_lines"].([]any) {
			n := l.(map[string]any)["lcl_share"].(float64)
			out, sum = append(out, n), sum+n
		}
		equal(t, "sum by "+by, sum, 100)
		return x, out
	}
	// 3, 3 and 1 of 7 units, 21, 24 and 9 of $54, 6, 3 and 0 kg.
	for by, want := range map[string][]float64{"Quantity": {42.86, 42.86, 14.28}, "Value": {38.89, 44.44, 16.67}, "Weight": {66.67, 33.33, 0}} {
		x, got := shares(by)
		for i := range want {
			if math.Abs(got[i]-want[i]) > 0.011 {
				t.Fatalf("by %s gives %v, not %v", by, got, want)
			}
		}
		equal(t, "not spread", x["lco_rest"], 0)
		equal(t, "cost of goods that are gone", x["lco_gone"], 0)
	}
	// Without a bill the amount has to be given.
	a.do("POST", "/api/actions/add_freight", fmt.Sprintf(`{"id":%d,"version":%v,"lco_name":"None","lco_by":"Value"}`, rcp, a.record(fmt.Sprintf("/api/receipts/%d", rcp))["rcp_version"]), 422)
}

func TestSpendingLimits(t *testing.T) {
	apart(t)
	a := workspace(t)
	a.token = "finance"
	buy := func(department, account, price int, due string) int {
		return made(t, a.do("POST", "/api/purchases", fmt.Sprintf(`{"pur_name":"Advice","pur_sup_fk":4,"pur_dep_fk":%d,"pur_due":"%s","purchase_lines":[{"pul_name":"Hours","pul_quantity":1,"pul_price":%d,"pul_lac_fk":%d}]}`, department, due, price, account), 200), "pur_id")
	}
	approve := func(id, status int) string {
		return a.do("POST", "/api/actions/approve_purchase", fmt.Sprintf(`{"id":%d,"version":1}`, id), status)
	}
	// $720 is left for legal advice this year, and that budget refuses more.
	a.token = "admin"
	over, fits, later, other := buy(4, 6100, 800, "2026-12-30"), buy(4, 6100, 700, "2026-12-30"), buy(4, 6100, 5000, "2027-02-01"), buy(1, 6100, 5000, "2026-12-30")
	warned := buy(2, 6000, 900, "2026-12-30")
	has(t, a.get(fmt.Sprintf("/purchases/%d", over)), "This goes over a budget", "$80.00 over", "Nobody can approve this")
	has(t, a.get(fmt.Sprintf("/purchases/%d", fits)), "Within the budget", "$20.00 left")
	without(t, a.get(fmt.Sprintf("/purchases/%d", other)), "budgetbox")
	a.token = "finance"
	has(t, approve(over, 422), "$80.00 over the budget for Professional services, Finance")
	has(t, a.get(fmt.Sprintf("/api/purchases/%d", over)), `"pur_status":"Requested"`)
	approve(fits, 200)
	approve(later, 200)
	approve(other, 200)

	// Another budget only warns.
	page := a.get(fmt.Sprintf("/purchases/%d", warned))
	has(t, page, "This goes over a budget")
	without(t, page, "Nobody can approve this")
	approve(warned, 200)

	// A bill counts the same way, and so does the note of who may see it.
	bill := made(t, a.do("POST", "/api/bills", `{"bil_name":"Opinion","bil_sup_fk":4,"bil_dep_fk":4,"bil_date":"2026-12-22","bil_reference":"OP-1","bill_lines":[{"bll_name":"Opinion","bll_quantity":1,"bll_price":100,"bll_lac_fk":6100}]}`, 200), "bil_id")
	has(t, a.get(fmt.Sprintf("/bills/%d", bill)), "This goes over a budget", "Nobody can post this")
	a.do("POST", "/api/actions/post_bill", fmt.Sprintf(`{"id":%d,"version":1}`, bill), 422)
	// Raising the budget lets it through, and the journal has the department.
	x := a.record("/api/budgets/2")
	line := x["budget_lines"].([]any)[0].(map[string]any)
	a.do("PATCH", "/api/budgets/2", fmt.Sprintf(`{"bdg_version":%v,"budget_lines":[{"bdl_id":%v,"bdl_amount":6700}]}`, x["bdg_version"], line["bdl_id"]), 200)
	a.do("POST", "/api/actions/post_bill", fmt.Sprintf(`{"id":%d,"version":1}`, bill), 200)
	found := false
	for _, j := range a.all("postings") {
		if fmt.Sprint(j["jrn_bil_fk"]) != fmt.Sprint(bill) {
			continue
		}
		for _, l := range a.record(fmt.Sprintf("/api/postings/%v", j["jrn_id"]))["posting_lines"].([]any) {
			l := l.(map[string]any)
			if fmt.Sprint(l["jln_lac_fk"]) == "6100" {
				found = fmt.Sprint(l["jln_dep_fk"]) == "4"
			} else if l["jln_dep_fk"] != nil {
				t.Fatal("a payable has a department")
			}
		}
	}
	if !found {
		t.Fatal("the cost has no department")
	}
	has(t, a.get("/budgets/2"), "$6,700.00", "$6,580.00")
	has(t, a.get("/budgets"), "Legal advice", "Refuses what goes over", "Operations, first half of 2027")

	// A copy is a draft with the same lines that does not count yet.
	a.do("POST", "/api/actions/copy_budget", fmt.Sprintf(`{"id":2,"version":%v,"bdg_name":"Legal advice, 2027","bdg_from":"2027-01-01","bdg_until":"2027-12-31"}`, a.record("/api/budgets/2")["bdg_version"]), 200)
	again := a.record("/api/budgets/7")
	equal(t, "copied amount", again["bdg_amount"], 6700)
	if again["bdg_status"] != "Draft" || again["bdg_stop"] != true {
		t.Fatal(again)
	}
	a.token = "admin"
	big := buy(4, 6100, 9000, "2027-03-01")
	without(t, a.get(fmt.Sprintf("/purchases/%d", big)), "budgetbox")
	a.do("POST", "/api/actions/start_budget", fmt.Sprintf(`{"id":7,"version":%v}`, again["bdg_version"]), 200)
	has(t, a.get(fmt.Sprintf("/purchases/%d", big)), "Nobody can approve this")

	// Finance closes and opens it again.
	a.token = "finance"
	a.do("POST", "/api/actions/close_budget", fmt.Sprintf(`{"id":7,"version":%v}`, a.record("/api/budgets/7")["bdg_version"]), 200)
	without(t, a.get(fmt.Sprintf("/purchases/%d", big)), "budgetbox")
	a.do("POST", "/api/actions/reopen_budget", fmt.Sprintf(`{"id":7,"version":%v}`, a.record("/api/budgets/7")["bdg_version"]), 200)
	has(t, a.get(fmt.Sprintf("/purchases/%d", big)), "budgetbox")

	// The buyer sees budgets and leaves them as they are.
	a.token = "buyer"
	a.get("/budgets/2")
	a.do("PATCH", "/api/budgets/2", `{"bdg_version":1,"bdg_stop":false}`, 403)
	a.token = "sales"
	a.do("GET", "/budgets", "", 404)
	a.do("GET", "/api/budgets", "", 404)
}

func TestSalesFigures(t *testing.T) {
	apart(t)
	a := workspace(t)
	a.token = "finance"
	type figures struct {
		Own      bool
		Count    int
		Measures []struct {
			Name        string
			Now, Before *float64
		}
		Rows []struct {
			Title  string
			Values map[string]*float64
		}
	}
	look := func(path string) figures {
		t.Helper()
		var f figures
		a.read("/api/analyses/"+path, &f)
		return f
	}
	// The revenue accounts of the journal hold the same sales, whichever way
	// they are looked at.
	booked := 0.0
	for _, l := range a.all("ledger") {
		if l["lac_type"] == "Income" && l["lac_id"].(float64) < 7000 {
			booked -= a.held(int(l["lac_id"].(float64)))
		}
	}
	total := *look("sales?period=2026").Measures[0].Now
	equal(t, "sales", total, booked)
	for _, by := range strings.Fields("customer product kind group person") {
		f := look("sales?period=2026&by=" + by)
		sum := 0.0
		for _, x := range f.Rows {
			sum += *x.Values["net"]
			equal(t, "margin of "+x.Title, *x.Values["margin"], *x.Values["net"]-*x.Values["cost"])
		}
		equal(t, "sales by "+by, sum, total)
	}
	f := look("sales?period=2026-12")
	equal(t, "the month before", *f.Measures[0].Before, 53275.5)
	has(t, a.get("/sales_figures?period=2026-12"), "+58%", "Orbit Labs", "Next to the period before")
	has(t, a.get("/sales_figures?period=2026-12&customer=4&by=product"), "Clear all", "Orbit Labs")
	has(t, a.get("/api/analyses/sales?period=2026&format=csv"), "Customer,", "Orbit Labs")

	// Bills of the year, one by one.
	spent := 0.0
	for _, x := range a.all("bills") {
		if s := x["bil_status"]; s == "Open" || s == "Paid" || s == "Credited" {
			spent += x["bil_net_home"].(float64)
		}
	}
	got := *look("spending?period=2026").Measures[0].Now
	if got > spent || got <= 0 {
		t.Fatal("spending", got, "of", spent)
	}

	// Somebody in sales sees the customers of their own.
	a.token = "sales"
	own := look("sales?period=2026")
	if !own.Own || *own.Measures[0].Now >= total || own.Count == 0 {
		t.Fatal(own)
	}
	has(t, a.get("/sales_figures"), "You see your own customers")
	a.do("GET", "/api/analyses/spending", "", 403)
	a.do("GET", "/spending", "", 404)
	a.token = "buyer"
	a.get("/spending")
	a.do("GET", "/api/analyses/sales", "", 403)
}

func TestExpectedCash(t *testing.T) {
	apart(t)
	a := workspace(t)
	a.token = "finance"
	type bucket struct{ In, Out, Balance float64 }
	type plan struct {
		Opening, In, Out, Closing, LaterIn, LaterOut float64
		Buckets                                      []bucket
		Sources                                      []struct {
			Name  string
			Out   bool
			Total float64
		}
	}
	look := func(more string) plan {
		t.Helper()
		var p plan
		a.read("/api/outlooks/cash?"+more, &p)
		return p
	}
	p := look("")
	today := clock().Format("2006-01-02")
	equal(t, "opening", p.Opening, a.held(1000)+a.held(1010)+a.held(1020)+a.held(1030)+a.held(1040))
	at := p.Opening
	for i, b := range p.Buckets {
		at += b.In - b.Out
		equal(t, fmt.Sprintf("balance %d", i), b.Balance, at)
	}
	equal(t, "closing", p.Closing, at)

	// Every open invoice is in it once, now or later.
	open := 0.0
	for _, x := range a.all("invoices") {
		if x["inv_status"] == "Open" {
			open += x["inv_balance_home"].(float64)
		}
	}
	far := look("by=month&count=24")
	for _, s := range far.Sources {
		if s.Name == "invoices" {
			equal(t, "open invoices", s.Total, open)
		}
	}
	// A plan of today counts, and again every month.
	a.do("POST", "/api/cash_plans", `{"csp_name":"Rent of a crane","csp_way":"Out","csp_amount":100,"csp_next":"`+today+`","csp_every":"Once"}`, 200)
	equal(t, "with a plan", look("").Out, p.Out+100)
	a.do("POST", "/api/cash_plans", `{"csp_name":"Lease","csp_way":"Out","csp_amount":10,"csp_next":"`+today+`","csp_every":"Week"}`, 200)
	equal(t, "with a weekly plan", look("").Out, p.Out+100+130)
	// Customers who pay late move money back, and nothing gets lost.
	if late := look("late=30"); late.Buckets[1].In > p.Buckets[1].In && late.In > p.In {
		t.Fatal("paying late brings money earlier")
	}
	has(t, a.get("/cash"), "Expected cash", "Customers pay on time", "Rent of a crane", "Loan repayment, workshop")
	has(t, a.get("/cash?by=month"), "Month")
	a.token = "sales"
	a.do("GET", "/cash", "", 404)
	a.do("GET", "/api/outlooks/cash", "", 403)
	a.token = "buyer"
	a.do("GET", "/api/cash_plans", "", 404)
}
