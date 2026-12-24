package erp_test

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// The Inventory account and the stock value of the products are two views of
// the same goods, so they agree after every step.
func (a *suite) stockAgrees() float64 {
	a.t.Helper()
	var products []struct {
		Worth  float64 `json:"prd_worth"`
		OnHand float64 `json:"prd_onhand"`
	}
	var lines []struct {
		Account float64 `json:"jln_lac_fk"`
		Debit   float64 `json:"jln_debit"`
		Credit  float64 `json:"jln_credit"`
	}
	if e := json.Unmarshal([]byte(a.get("/api/products")), &products); e != nil {
		a.t.Fatal(e)
	}
	if e := json.Unmarshal([]byte(a.get("/api/posting_lines")), &lines); e != nil {
		a.t.Fatal(e)
	}
	worth, ledger := 0.0, 0.0
	for _, p := range products {
		worth += p.Worth
	}
	for _, l := range lines {
		if l.Account == 1200 {
			ledger += l.Debit - l.Credit
		}
	}
	if worth == 0 || math.Abs(worth-ledger) > .001 {
		a.t.Fatalf("stock is worth %.2f and the ledger says %.2f", worth, ledger)
	}
	return worth
}

// Receivables hold what customers still owe, less the refunds they are owed.
func (a *suite) receivablesAgree() {
	a.t.Helper()
	var lines, invoices, credits []map[string]any
	for route, into := range map[string]*[]map[string]any{"posting_lines": &lines, "invoices": &invoices, "credits": &credits} {
		if e := json.Unmarshal([]byte(a.get("/api/"+route)), into); e != nil {
			a.t.Fatal(e)
		}
	}
	due := 0.0
	for _, x := range invoices {
		if x["inv_status"] != "Void" {
			due += x["inv_balance_home"].(float64)
		}
	}
	for _, x := range credits {
		due -= x["crd_balance_home"].(float64)
	}
	for _, l := range lines {
		if l["jln_lac_fk"] == 1100.0 {
			due -= l["jln_debit"].(float64) - l["jln_credit"].(float64)
		}
	}
	if math.Abs(due) > .001 {
		a.t.Fatalf("receivables differ from the open invoices by %.2f", due)
	}
}

func TestInventory(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: demo(t), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	o.InitDatabase = o.DatabaseURL != ""
	a := open(t, o)
	a.stockAgrees()
	a.receivablesAgree()
	has(t, a.get("/orders/6"), "Partly delivered", "20 of 45", "DLV-4", `name="delivery_lines[0][dll_quantity]"`, `max="25"`)
	has(t, a.get("/products/8"), "5 once all is done", "Tablet restock", "Count stock")
	has(t, a.get("/products"), "Average cost")

	// Five tablets are in stock and 25 are still owed.
	deliver := func(version, lines string, status int) string {
		return a.do("POST", "/api/actions/deliver_order", `{"id":6,"version":`+version+`,"dlv_date":"2026-12-20"`+lines+`}`, status)
	}
	has(t, deliver("1", `,"delivery_lines":[{"dll_sol_fk":15,"dll_quantity":25}]`, 422), "cannot go below zero")
	has(t, deliver("1", `,"delivery_lines":[{"dll_sol_fk":17,"dll_quantity":13}]`, 422), "Onboarding: To deliver cannot go below zero")
	has(t, deliver("1", `,"delivery_lines":[{"dll_sol_fk":15,"dll_quantity":5},{"dll_sol_fk":17,"dll_quantity":2.5}]`, 200), `"sor_remaining":54.5`, `"sor_status":"Released"`)
	// 5 x 1120 less 8% is 5152, plus 425.04 tax and 500 of untaxed work.
	has(t, a.get("/api/invoices/5"), `"inv_amount":6077.04`, `"inv_dlv_fk":5`, `"inv_issued":"2026-12-20"`)
	has(t, a.get("/api/deliveries/5"), `"dlv_cost":3945`)
	has(t, a.get("/api/products/8"), `"prd_onhand":0`, `"prd_worth":0`)
	a.stockAgrees()
	deliver("1", `,"delivery_lines":[{"dll_sol_fk":17,"dll_quantity":1}]`, 409)

	// Goods arrive in parts at a new cost. Freight is an expense, not stock.
	receive := func(version, lines string, status int) string {
		return a.do("POST", "/api/actions/receive_purchase", `{"id":6,"version":`+version+`,"rcp_date":"2026-12-20"`+lines+`}`, status)
	}
	a.do("POST", "/api/actions/cancel_purchase", `{"id":6,"version":1}`, 409)
	has(t, receive("1", `,"receipt_lines":[{"rcl_pul_fk":11,"rcl_quantity":26}]`, 422), "To receive cannot go below zero")
	has(t, receive("1", `,"receipt_lines":[{"rcl_pul_fk":11,"rcl_quantity":20},{"rcl_pul_fk":12,"rcl_quantity":1}]`, 200), `"pur_status":"Approved"`, `"pur_remaining":5`)
	has(t, a.get("/api/receipts/5"), `"rcp_amount":16160`, `"rcp_stock":15900`)
	has(t, a.get("/api/bills/5"), `"bil_amount":16160`)
	has(t, a.get("/api/products/8"), `"prd_average":795`, `"prd_onhand":20`)
	a.stockAgrees()
	has(t, receive("2", "", 200), `"pur_status":"Received"`)
	has(t, deliver("2", "", 200), `"sor_remaining":0`, `"sor_status":"Delivered"`)
	has(t, a.get("/api/products/8"), `"prd_onhand":5`, `"prd_worth":3975`)
	has(t, a.get("/orders/6"), "45 of 45", "DLV-6")
	a.stockAgrees()

	// A count finds goods or writes them off. An equal count changes nothing.
	count := func(version, quantity, price string) string {
		return a.do("POST", "/api/actions/count_stock", `{"id":7,"version":`+version+`,"cnt_quantity":`+quantity+`,"cnt_price":`+price+`,"cnt_date":"2026-12-20","cnt_reason":"Year-end count"}`, 200)
	}
	has(t, count("1", "24", "410"), `"prd_onhand":24`, `"prd_worth":9840`)
	has(t, a.get("/postings/21"), "Stock adjustments", "$820.00", "Inventory")
	has(t, count("2", "30", "500"), `"prd_onhand":30`, `"prd_worth":12840`, `"prd_average":428`)
	before := len(a.get("/api/postings"))
	has(t, count("3", "30", "428"), `"prd_onhand":30`)
	if len(a.get("/api/postings")) != before {
		t.Fatal("an equal count was posted")
	}
	a.do("POST", "/api/actions/count_stock", `{"id":3,"version":1,"cnt_quantity":1,"cnt_price":1,"cnt_date":"2026-12-20","cnt_reason":"A service"}`, 409)
	has(t, a.get("/products/7"), "Year-end count")
	a.stockAgrees()

	// Closing keeps what was delivered and drops the rest.
	a.do("POST", "/api/actions/release_order", `{"id":1,"version":1}`, 200)
	a.do("POST", "/api/actions/deliver_order", `{"id":1,"version":2,"dlv_date":"2026-12-20","delivery_lines":[{"dll_sol_fk":1,"dll_quantity":10}]}`, 200)
	has(t, a.get("/products/1"), "30 to deliver")
	has(t, a.do("POST", "/api/actions/close_order", `{"id":1,"version":3}`, 200), `"sor_status":"Closed"`)
	has(t, a.get("/products/1"), "No open orders")
	a.do("POST", "/api/actions/deliver_order", `{"id":1,"version":4,"dlv_date":"2026-12-20"}`, 409)

	// Documents and movements are only written by the actions.
	a.do("POST", "/api/movements", `{"mov_name":"Gift","mov_prd_fk":1,"mov_date":"2026-12-20","mov_in":5}`, 422)
	a.do("PATCH", "/api/deliveries/1", `{"dlv_version":1,"dlv_date":"2026-12-20"}`, 422)
	a.do("PATCH", "/api/products/1", `{"prd_version":3,"prd_onhand":900}`, 422)
	has(t, a.get("/api/reports/stock"), "Vehicle dock")
	has(t, a.get("/ledger"), "In balance")
}

func TestInventoryRoles(t *testing.T) {
	apart(t)
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: demo(t), Identities: []bk.Identity{
		{Login: "operations", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "controller", User: 1, Role: "finance", Secret: "finance"},
		{Login: "purchasing", User: 2, Role: "buyer", Secret: "buyer"},
	}})
	a.token = "ops"
	has(t, a.get("/orders/6"), `name="delivery_lines[0][dll_quantity]"`, `value="25"`)
	has(t, a.get("/products"), "Below reorder level")
	has(t, a.get("/products/8"), "Reorder", "Count stock")
	has(t, a.rpc("tools/call", `{"name":"act_deliver_order","arguments":{"id":6,"version":1,"dlv_date":"2026-12-21","delivery_lines":[{"dll_sol_fk":16,"dll_quantity":3}]}}`), `"sor_delivered":43`)
	a.token = "finance"
	has(t, a.get("/deliveries/5"), "Vehicle dock")
	a.do("POST", "/api/actions/count_stock", `{"id":7,"version":1,"cnt_quantity":1,"cnt_price":1,"cnt_date":"2026-12-20","cnt_reason":"Count"}`, 403)
	if strings.Contains(a.rpc("tools/list", "{}"), "act_deliver_order") {
		t.Fatal("finance can deliver")
	}
	a.token = "buyer"
	has(t, a.do("POST", "/api/actions/close_purchase", `{"id":6,"version":1}`, 200), `"pur_status":"Closed"`)
}
