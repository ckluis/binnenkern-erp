package erp_test

import (
	"fmt"
	"math"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// A company in euros sells to and buys from one in dollars. Each has the
// documents in its own books, and together they are in one currency.
func TestDealingsInEuros(t *testing.T) {
	apart(t)
	a, b, customer, _ := pairIn(t, "EUR", `,"rate":1.25`)
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > .011 {
			t.Errorf("%s: %v instead of %v", what, got, want)
		}
	}
	a.holds("rates", a.last("rates", "rte"), map[string]any{"rte_currency": "EUR", "rte_worth": 1.25})
	b.holds("products", 8, map[string]any{"prd_price": 896, "prd_cost": 636, "prd_reorder": 0})
	b.holds("ledger", 1020, map[string]any{"lac_currency": "EUR"})
	has(t, b.get("/app/products/8"), "€896.00")
	has(t, a.get("/app/company"), "Books in USD", "Books in EUR")

	cost := a.row("products", 8)["prd_average"].(float64)
	sales := a.cells("income", "2026", "4000")[0]
	order := a.add("orders", fmt.Sprintf(`{"sor_name":"Tablets","sor_acc_fk":%d,"order_lines":[{"sol_prd_fk":8,"sol_quantity":5,"sol_price":800,"sol_txc_fk":1}]}`, customer))
	a.does("book_order", "orders", order, "", 200)
	pur := b.last("purchases", "pur")
	b.holds("purchases", pur, map[string]any{"pur_amount": 4000, "pur_worth": 1})
	b.does("approve_purchase", "purchases", pur, "", 200)
	a.does("release_order", "orders", order, "", 200)
	send := func(n int, day string) {
		a.does("deliver_order", "orders", order, fmt.Sprintf(`"dlv_date":"%s","delivery_lines":[{"dll_sol_fk":%d,"dll_quantity":%d}]`, day, a.last("order_lines", "sol"), n), 200)
	}
	send(3, "2026-11-20")
	inv := a.last("invoices", "inv")
	a.holds("invoices", inv, map[string]any{"inv_amount": 2400, "inv_home": 2652, "inv_worth": 1.105})
	b.does("receive_sent", "receipts", b.last("receipts", "rcp"), `"rcp_date":"2026-11-22"`, 200)
	b.holds("bills", b.last("bills", "bil"), map[string]any{"bil_status": "Open", "bil_amount": 2400, "bil_home": 2400})
	a.holds("invoices", inv, map[string]any{"inv_matched": true, "inv_booked": "2026-11-22"})
	has(t, b.get("/app/bills/"+fmt.Sprint(b.last("bills", "bil"))), "€2,400.00")
	lacks(t, b.get("/app/balance?period=2026"), "$")
	lacks(t, b.get("/app/income?period=2026"), "$")

	near("sales so far", a.cells("income", "2026", "4000")[3], sales)
	near("between them", a.cells("income", "2026", "4000")[2], -2652)
	near("cost between them", a.cells("income", "2026-11", "5000")[2], -3*cost)
	// The buyer has the goods at 2400 euros, and the rate of the last day.
	stock := a.cells("balance", "2026-11", "1200")
	near("stock there", stock[1], 2400*1.118)
	near("stock at cost", stock[3], stock[0]+3*cost*2400*1.118/2652)
	page := a.get("/app/companies?view=balance&period=2026-11")
	has(t, page, "in USD.", "Harbor Tools Inc. keeps its books in EUR", "1.118 per EUR", "Exchange differences of other books", "exchange rates, payments and other")
	balanced := func(period string) {
		t.Helper()
		whole := a.cells("balance", period, "Liabilities and equity")
		assets := make([]float64, len(whole))
		for _, account := range a.rows("ledger") {
			if account["lac_type"] == "Asset" {
				for i, n := range a.cells("balance", period, fmt.Sprint(account["lac_id"])) {
					assets[i] += n
				}
			}
		}
		for i := range whole {
			near(fmt.Sprintf("the balance of %s in column %d", period, i+1), assets[i], whole[i])
		}
	}
	balanced("2026-11")
	balanced("2026")

	// On the way over the end of the year.
	send(2, "2026-12-10")
	has(t, a.get("/app/companies?view=balance&period=2026"), "on invoices for goods on the way")
	balanced("2026")

	// The buyer pays in euros. The seller has the gain in its own books.
	b.does("settle_bill", "bills", b.last("bills", "bil"), `"pay_amount":1000,"pay_date":"2026-12-07","pay_reference":"HT-1"`, 200)
	a.holds("invoices", inv, map[string]any{"inv_paid": 1000})
	a.holds("payments", a.last("payments", "pay"), map[string]any{"pay_amount": 1000, "pay_currency": "EUR", "pay_home": 1118, "pay_gain": 13})
	balanced("2026")

	// The other way in dollars: here the buyer has the easy books.
	back := a.add("suppliers", `{"sup_name":"Harbor Tools Inc.","sup_company":"harbor","sup_category":"Own company"}`)
	b.add("accounts", `{"acc_name":"Fieldwork Supply Co.","acc_company":"first","acc_usr_owner_fk":1,"acc_address":"1 Mill Road","acc_currency":"USD"}`)
	pur = a.add("purchases", fmt.Sprintf(`{"pur_name":"Tablet back","pur_sup_fk":%d,"purchase_lines":[{"pul_prd_fk":8,"pul_quantity":1,"pul_price":1000}]}`, back))
	a.token = "boss"
	a.does("approve_purchase", "purchases", pur, "", 200)
	one := b.last("orders", "sor")
	b.holds("orders", one, map[string]any{"sor_currency": "USD", "sor_subtotal": 1000, "sor_net_home": 800, "sor_status": "Booked"})
	balanced("2026")
}

// The first dealing makes the partner, in the currency of the document.
func TestDealingsMakeAPartnerInEuros(t *testing.T) {
	apart(t)
	a := open(t, bk.Options{HoldSchedules: true, Dir: "app", Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}}})
	a.token = "admin"
	a.do("POST", "/api/companies", `{"name":"Harbor Tools GmbH","word":"harbor","currency":"EUR"}`, 200)
	b := a.within("harbor")
	customer := a.add("accounts", `{"acc_name":"Harbor Tools GmbH","acc_company":"harbor","acc_usr_owner_fk":1,"acc_address":"3 Pier Road","acc_currency":"EUR"}`)
	order := a.add("orders", fmt.Sprintf(`{"sor_name":"Tablets","sor_acc_fk":%d,"order_lines":[{"sol_prd_fk":8,"sol_quantity":1}]}`, customer))
	a.does("book_order", "orders", order, "", 200)
	pur := b.last("purchases", "pur")
	b.holds("purchases", pur, map[string]any{"pur_status": "Requested", "pur_company": "first", "pur_worth": 1})
	b.holds("suppliers", b.last("suppliers", "sup"), map[string]any{"sup_company": "first", "sup_currency": "EUR"})
}
