package erp_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// trade opens the app with its own examples for everyone who sells, buys and approves.
func trade(t *testing.T) (*suite, func(string)) {
	t.Helper()
	apart(t)
	dir := demo(t)
	if seed, e := os.ReadFile("app/seed.json"); e != nil || os.WriteFile(filepath.Join(dir, "seed.json"), seed, 0o600) != nil {
		t.Fatal(e)
	}
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: dir, DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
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
		{Login: "riley", User: 1, Role: "sales", Secret: "sales", Purposes: []string{"sales"}},
		{Login: "maya", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "sam", User: 3, Role: "buyer", Secret: "buyer"},
		{Login: "noah", User: 4, Role: "finance", Secret: "finance"},
	}
	a := open(t, o)
	return a, func(token string) { a.token = token }
}

// row reads one record.
func (a *suite) row(route string, id int) map[string]any {
	a.t.Helper()
	var x map[string]any
	if e := json.Unmarshal([]byte(a.get(fmt.Sprintf("/api/%s/%d", route, id))), &x); e != nil {
		a.t.Fatal(e)
	}
	return x
}

// does starts an action on the newest version of a record.
func (a *suite) does(name, route string, id int, more string, status int) string {
	a.t.Helper()
	version := 0.0
	for k, v := range a.row(route, id) {
		if strings.HasSuffix(k, "_version") {
			version = v.(float64)
		}
	}
	if more != "" {
		more = "," + more
	}
	return a.do("POST", "/api/actions/"+name, fmt.Sprintf(`{"id":%d,"version":%.0f%s}`, id, version, more), status)
}

// holds compares some values of a record.
func (a *suite) holds(route string, id int, want map[string]any) {
	a.t.Helper()
	x := a.row(route, id)
	for k, v := range want {
		if n, ok := v.(int); ok {
			v = float64(n)
		}
		if x[k] != v {
			a.t.Fatalf("%s of %s %d is %v, wanted %v", k, route, id, x[k], v)
		}
	}
}

func (a *suite) add(route, body string) int {
	a.t.Helper()
	var x map[string]any
	if e := json.Unmarshal([]byte(a.do("POST", "/api/"+route, body, 200)), &x); e != nil {
		a.t.Fatal(e)
	}
	for k, v := range x {
		if strings.HasSuffix(k, "_id") && len(k) == 6 {
			return int(v.(float64))
		}
	}
	a.t.Fatal("no id")
	return 0
}

func TestPriceLists(t *testing.T) {
	a, as := trade(t)
	as("admin")
	line := func(account, product int, quantity, more string) map[string]any {
		t.Helper()
		id := a.add("orders", fmt.Sprintf(`{"sor_name":"Prices","sor_acc_fk":%d%s,"order_lines":[{"sol_prd_fk":%d,"sol_quantity":%s}]}`, account, more, product, quantity))
		return a.row("orders", id)["order_lines"].([]any)[0].(map[string]any)
	}
	costs := func(x map[string]any, price, discount float64) {
		t.Helper()
		if x["sol_price"] != price || x["sol_discount"] != discount {
			t.Fatalf("the price is %v less %v%%, wanted %v less %v%%", x["sol_price"], x["sol_discount"], price, discount)
		}
	}
	// Clay Studio is a dealer. The highest quantity that a line reaches counts.
	costs(line(8, 6, "49", ""), 128, 0)
	costs(line(8, 6, "50", ""), 119, 0)
	costs(line(8, 6, "250", ""), 109, 0)
	// A product without a price of its own gets the one of its group, then the
	// one for everything.
	costs(line(8, 1, "9", ""), 1850, 5)
	costs(line(8, 1, "10", ""), 1690, 0)
	costs(line(8, 8, "1", ""), 1120, 12)
	// The own list of a customer comes before the list of the group, and has no
	// price for sensors.
	costs(line(1, 8, "1", ""), 985, 0)
	costs(line(1, 6, "300", ""), 149.5, 0)
	// Nobody gets a list by accident, and a document can name another one.
	costs(line(3, 6, "300", ""), 149.5, 0)
	costs(line(3, 6, "300", `,"sor_prl_fk":1`), 109, 0)
	// Dates count from the day of the document.
	costs(line(1, 8, "1", `,"sor_booked":"2026-05-31"`), 1120, 0)
	costs(line(1, 8, "1", `,"sor_booked":"2027-12-31"`), 985, 0)
	costs(line(1, 8, "1", `,"sor_booked":"2028-01-01"`), 1120, 0)
	// What a person types stays.
	id := a.add("orders", `{"sor_name":"Typed","sor_acc_fk":8,"order_lines":[{"sol_prd_fk":6,"sol_quantity":60,"sol_price":100,"sol_discount":2}]}`)
	costs(a.row("orders", id)["order_lines"].([]any)[0].(map[string]any), 100, 2)

	// Quotations and invoices use the same prices.
	id = a.add("quotes", `{"quo_name":"Prices","quo_acc_fk":8,"quote_lines":[{"qul_prd_fk":6,"qul_quantity":60}]}`)
	has(t, a.get(fmt.Sprintf("/api/quotes/%d", id)), `"qul_price":119`, `"quo_prl_fk":1`)
	id = a.add("invoices", `{"inv_name":"Prices","inv_acc_fk":1,"invoice_lines":[{"ivl_prd_fk":3,"ivl_quantity":2}]}`)
	has(t, a.get(fmt.Sprintf("/api/invoices/%d", id)), `"ivl_price":180`, `"inv_prl_fk":2`)

	// A price needs an amount or a discount, once for each quantity and day.
	has(t, a.do("POST", "/api/prices", `{"prc_prl_fk":1,"prc_prd_fk":7,"prc_from":"2026-01-01"}`, 422), "price or discount")
	a.do("POST", "/api/prices", `{"prc_prl_fk":1,"prc_prd_fk":6,"prc_least":50,"prc_price":1,"prc_from":"2026-01-01"}`, 422)
	// A new price counts from its own day on.
	a.add("prices", `{"prc_prl_fk":1,"prc_prd_fk":6,"prc_least":50,"prc_price":111,"prc_from":"2027-01-01"}`)
	costs(line(8, 6, "50", `,"sor_booked":"2026-12-31"`), 119, 0)
	costs(line(8, 6, "50", `,"sor_booked":"2027-01-01"`), 111, 0)
	// A customer that joins a group gets its list, and loses it on leaving.
	x := a.row("accounts", 3)
	a.do("PATCH", "/api/accounts/3", fmt.Sprintf(`{"acc_version":%v,"acc_cgr_fk":1}`, x["acc_version"]), 200)
	costs(line(3, 6, "10", ""), 128, 0)
	a.do("PATCH", "/api/accounts/3", fmt.Sprintf(`{"acc_version":%v,"acc_cgr_fk":null}`, a.row("accounts", 3)["acc_version"]), 200)
	costs(line(3, 6, "10", ""), 149.5, 0)
	// A list that nobody uses any more is not chosen for new documents.
	a.do("PATCH", "/api/price_lists/1", `{"prl_version":1,"prl_active":false}`, 200)
	a.do("POST", "/api/orders", `{"sor_name":"Old list","sor_acc_fk":3,"sor_prl_fk":1,"order_lines":[{"sol_prd_fk":6,"sol_quantity":1}]}`, 422)

	// Only some people see and change prices.
	as("ops")
	a.do("POST", "/api/prices", `{"prc_prl_fk":2,"prc_prd_fk":7,"prc_price":1}`, 403)
	as("finance")
	has(t, a.get("/price_lists/2"), "Northwind agreement", "$985.00", "From quantity")
}

func TestCreditLimit(t *testing.T) {
	a, as := trade(t)
	as("ops")
	// Arcwell is over its limit, so the order waits.
	a.holds("orders", 11, map[string]any{"sor_held": 1})
	has(t, a.does("release_order", "orders", 11, "", 409), "over the credit limit. Finance can allow it")
	a.does("allow_order", "orders", 11, `"sor_allowed_note":"Go"`, 403)
	has(t, a.get("/orders/11"), "This order is on hold", "$7,890.26")
	as("finance")
	a.does("allow_order", "orders", 11, "", 422)
	a.does("allow_order", "orders", 11, `"sor_allowed_note":"Paid by phone"`, 200)
	a.holds("orders", 11, map[string]any{"sor_held": 0, "sor_usr_allowed_fk": 4, "sor_allowed_note": "Paid by phone"})
	a.does("allow_order", "orders", 11, `"sor_allowed_note":"Twice"`, 409)
	// Opening the order again takes the permission back.
	as("ops")
	a.does("reopen_order", "orders", 11, "", 200)
	a.holds("orders", 11, map[string]any{"sor_held": 0, "sor_usr_allowed_fk": nil, "sor_allowed_note": nil})
	as("admin")
	a.holds("accounts", 5, map[string]any{"acc_ordered": 0, "acc_held": 0, "acc_used": 27890.26})
	as("ops")
	a.does("book_order", "orders", 11, "", 200)
	a.holds("orders", 11, map[string]any{"sor_held": 1})
	// A payment ends the hold by itself.
	as("finance")
	a.does("collect_invoice", "invoices", 3, `"pay_amount":7890.26,"pay_date":"2026-12-20","pay_reference":"Hold"`, 200)
	a.holds("orders", 11, map[string]any{"sor_held": 0, "sor_over": 0})
	as("admin")
	a.holds("accounts", 5, map[string]any{"acc_used": 40000, "acc_excess": 0})
	// So does a higher limit, and a lower one brings it back.
	as("finance")
	a.does("set_limit", "accounts", 5, `"acc_limit":39999.99`, 200)
	a.holds("orders", 11, map[string]any{"sor_held": 1})
	a.does("set_limit", "accounts", 5, `"acc_limit":null`, 200)
	a.holds("orders", 11, map[string]any{"sor_held": 0})
	a.does("set_limit", "accounts", 5, `"acc_limit":-1`, 422)
	as("ops")
	a.does("set_limit", "accounts", 5, `"acc_limit":5`, 403)
	a.does("release_order", "orders", 11, "", 200)
	// An order that is on its way is not stopped any more.
	as("finance")
	a.does("set_limit", "accounts", 5, `"acc_limit":0`, 200)
	a.holds("orders", 11, map[string]any{"sor_held": 0, "sor_status": "Released"})

	// Zero means that a customer pays first. A deposit counts for them.
	as("ops")
	id := a.add("orders", `{"sor_name":"First order","sor_acc_fk":8,"order_lines":[{"sol_prd_fk":7,"sol_quantity":1,"sol_price":100,"sol_discount":0,"sol_txc_fk":1}]}`)
	a.holds("orders", id, map[string]any{"sor_held": 0, "sor_amount": 100})
	has(t, a.get(fmt.Sprintf("/orders/%d", id)), "over the credit limit")
	a.does("book_order", "orders", id, "", 200)
	a.holds("orders", id, map[string]any{"sor_held": 1})
	as("finance")
	a.does("collect_account", "accounts", 8, `"pay_amount":100,"pay_date":"2026-12-20","pay_reference":"First"`, 200)
	a.holds("orders", id, map[string]any{"sor_held": 0})
	has(t, a.get("/aging/5"), "Credit", "too much")
}

func TestQuoteRequests(t *testing.T) {
	a, as := trade(t)
	as("buyer")
	id := a.add("quote_requests", `{"rfq_name":"Gateways","rfq_until":"2026-12-30","request_lines":[{"rql_prd_fk":7,"rql_quantity":10},{"rql_name":"Mounting","rql_quantity":2}],"request_suppliers":[{"rqs_sup_fk":6},{"rqs_sup_fk":2}]}`)
	a.holds("quote_requests", id, map[string]any{"rfq_usr_fk": 3, "rfq_asked": 0, "rfq_status": "Draft"})
	a.does("send_request", "quote_requests", id, "", 200)
	a.holds("quote_requests", id, map[string]any{"rfq_asked": 2, "rfq_waiting": 2, "rfq_remaining": 12})
	first, second := 4, 5
	a.holds("supplier_quotes", first, map[string]any{"sqo_sup_fk": 6, "sqo_rfq_fk": id, "sqo_status": "Asked", "sqo_missing": 2})
	// The same supplier is asked once. Another one can still be added.
	a.does("ask_supplier", "quote_requests", id, `"sqo_sup_fk":6`, 422)
	a.does("ask_supplier", "quote_requests", id, `"sqo_sup_fk":1`, 200)
	third := 6
	a.holds("supplier_quotes", third, map[string]any{"sqo_sup_fk": 1, "sqo_missing": 2})
	a.does("decline_request", "supplier_quotes", third, `"sqo_reason":"Not in stock"`, 200)
	a.holds("quote_requests", id, map[string]any{"rfq_waiting": 2, "rfq_asked": 3})
	a.does("ask_again", "supplier_quotes", third, "", 200)
	a.holds("supplier_quotes", third, map[string]any{"sqo_status": "Asked", "sqo_reason": nil})
	a.does("decline_request", "supplier_quotes", third, "", 200)

	price := func(quote int, extra float64, prices ...string) {
		t.Helper()
		x := a.row("supplier_quotes", quote)
		var lines []string
		for i, line := range x["supplier_quote_lines"].([]any) {
			l := line.(map[string]any)
			lines = append(lines, fmt.Sprintf(`{"sql_id":%v,"sql_version":%v,"sql_name":%q,"sql_quantity":%v,"sql_price":%s}`, l["sql_id"], l["sql_version"], l["sql_name"], l["sql_quantity"], prices[i]))
		}
		a.do("PATCH", fmt.Sprintf("/api/supplier_quotes/%d", quote), fmt.Sprintf(`{"sqo_version":%v,"sqo_extra":%v,"sqo_valid":"2027-02-28","sqo_delivery":"2027-01-11","supplier_quote_lines":[%s]}`, x["sqo_version"], extra, strings.Join(lines, ",")), 200)
	}
	a.does("answer_request", "supplier_quotes", first, "", 409)
	price(first, 25, "400", "30")
	a.does("answer_request", "supplier_quotes", first, "", 200)
	price(second, 0, "380", "null")
	a.does("answer_request", "supplier_quotes", second, "", 200)
	a.holds("supplier_quotes", first, map[string]any{"sqo_goods": 4060, "sqo_amount": 4085, "sqo_missing": 0})
	a.holds("supplier_quotes", second, map[string]any{"sqo_amount": 3800, "sqo_missing": 1})
	a.holds("quote_requests", id, map[string]any{"rfq_waiting": 0, "rfq_answers": 2})
	has(t, a.get(fmt.Sprintf("/quote_requests/%d", id)), "Side by side", "Ridgeline Devices", "1 without a price", "$4,085.00", "The lowest price for every item comes to $3,860.00")

	// One request can be split over two suppliers. The first one also gets the
	// shipping, once.
	a.does("order_offer", "supplier_quotes", second, `"purchase_lines":[{"pul_sql_fk":12,"pul_quantity":6}]`, 200)
	order := 10
	a.holds("purchases", order, map[string]any{"pur_sup_fk": 2, "pur_sqo_fk": second, "pur_amount": 2280, "pur_usr_fk": 3, "pur_status": "Requested"})
	a.holds("quote_requests", id, map[string]any{"rfq_status": "Sent", "rfq_ordered": 6, "rfq_remaining": 6})
	a.does("order_offer", "supplier_quotes", first, `"pur_due":"2027-01-11"`, 200)
	a.holds("purchases", order+1, map[string]any{"pur_subtotal": 1685, "pur_due": "2027-01-11"})
	has(t, a.get(fmt.Sprintf("/api/purchases/%d", order+1)), `"pul_name":"Shipping and other costs"`, `"pul_quantity":4`, `"pul_quantity":2`)
	a.holds("quote_requests", id, map[string]any{"rfq_status": "Ordered", "rfq_remaining": 0})
	a.does("order_offer", "supplier_quotes", first, "", 409)
	a.does("reopen_request", "quote_requests", id, "", 409)
	// A purchase that is cancelled leaves something to order again.
	a.does("cancel_purchase", "purchases", order, "", 200)
	a.holds("quote_requests", id, map[string]any{"rfq_ordered": 6, "rfq_remaining": 6})
	a.does("reopen_request", "quote_requests", id, "", 200)
	a.does("order_offer", "supplier_quotes", first, "", 200)
	a.holds("purchases", order+2, map[string]any{"pur_subtotal": 2400})

	// Prices that are kept count for later purchases.
	a.does("keep_prices", "supplier_quotes", first, "", 200)
	a.does("keep_prices", "supplier_quotes", first, "", 409)
	later := a.add("purchases", `{"pur_name":"Later","pur_sup_fk":6,"purchase_lines":[{"pul_prd_fk":7,"pul_quantity":10},{"pul_prd_fk":7,"pul_quantity":9},{"pul_prd_fk":6,"pul_quantity":100}]}`)
	body := a.get(fmt.Sprintf("/api/purchases/%d", later))
	has(t, body, `"pul_price":400`, `"pul_price":410`, `"pul_price":56`)

	// Suppliers that are late can get more time, also after the day has passed.
	a.does("extend_request", "quote_requests", 1, `"rfq_until":"2027-02-01"`, 200)
	a.holds("quote_requests", 1, map[string]any{"rfq_until": "2027-02-01", "rfq_status": "Sent"})
	a.does("extend_request", "quote_requests", 2, `"rfq_until":"2027-02-01"`, 409)
	// A request nobody needs any more ends without an order.
	a.does("close_request", "quote_requests", 1, "", 200)
	a.holds("supplier_quotes", 3, map[string]any{"sqo_request": "Closed"})
	a.does("decline_request", "supplier_quotes", 3, "", 409)
	a.does("order_offer", "supplier_quotes", 1, "", 409)
	a.does("reopen_request", "quote_requests", 1, "", 200)
	has(t, a.get("/print/supplier_quotes/3"), "Cedar Engineering", "Temperature sensor", "150")
	as("sales")
	a.do("GET", "/api/quote_requests/1", "", 404)
}

func TestApprovalLimits(t *testing.T) {
	a, as := trade(t)
	as("admin")
	buy := func(price string) int {
		return a.add("purchases", `{"pur_name":"Limits","pur_sup_fk":7,"purchase_lines":[{"pul_name":"Racks","pul_quantity":1,"pul_price":`+price+`}]}`)
	}
	small, middle, large := buy("25000"), buy("25000.01"), buy("100000.01")
	has(t, a.get(fmt.Sprintf("/purchases/%d", small)), "Next:", "Buyer", "$25,000.00")
	page := a.get(fmt.Sprintf("/purchases/%d", middle))
	has(t, page, "Next:", "Finance", "$100,000.00")
	// The requester cannot approve, whatever the limit.
	a.does("approve_purchase", "purchases", small, "", 403)
	as("buyer")
	a.does("approve_purchase", "purchases", small, "", 200)
	has(t, a.does("approve_purchase", "purchases", middle, "", 403), "25,000")
	as("ops")
	a.does("approve_purchase", "purchases", middle, "", 403)
	as("finance")
	a.does("approve_purchase", "purchases", middle, "", 200)
	a.does("approve_purchase", "purchases", large, "", 403)
	a.do("POST", "/api/approval_limits", `{"apv_for":"Purchases","apv_usr_fk":4}`, 403)
	// A limit for a person counts instead of the one of the role.
	as("admin")
	a.add("approval_limits", `{"apv_for":"Purchases","apv_usr_fk":4}`)
	a.add("approval_limits", `{"apv_for":"Purchases","apv_usr_fk":3,"apv_most":10}`)
	other := buy("11")
	as("buyer")
	a.does("approve_purchase", "purchases", other, "", 403)
	as("finance")
	a.does("approve_purchase", "purchases", large, "", 200)
	// A manager who has no limit of their own gets the one for everybody else.
	as("admin")
	a.do("PATCH", "/api/approval_limits/6", `{"apv_version":1,"apv_most":100}`, 200)
	as("ops")
	has(t, a.does("approve_claim", "expense_claims", 1, "", 403), "You can approve up to $100.00")
	as("admin")
	a.do("PATCH", "/api/approval_limits/6", `{"apv_version":2,"apv_most":1000}`, 200)
	as("ops")
	a.does("approve_claim", "expense_claims", 1, "", 200)
}
