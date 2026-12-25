package erp_test

import (
	"fmt"
	"testing"
)

// Three jackets for two, from the quotation to the bill, with what somebody
// types, a customer group, dates and an amount.
func TestPromotions(t *testing.T) {
	a, as := trade(t)
	as("admin")
	lines := func(route, field string, id int) []map[string]any {
		var out []map[string]any
		for _, x := range a.row(route, id)[field].([]any) {
			out = append(out, x.(map[string]any))
		}
		return out
	}
	order := func(account int, more, goods string) []map[string]any {
		t.Helper()
		return lines("orders", "order_lines", a.add("orders", fmt.Sprintf(`{"sor_name":"Promotion","sor_acc_fk":%d%s,"order_lines":[%s]}`, account, more, goods)))
	}
	wants := func(x map[string]any, amount float64, promotion any) {
		t.Helper()
		if x["sol_amount"] != amount || x["sol_promotion"] != promotion {
			t.Fatalf("the line costs %v with %v, wanted %v with %v", x["sol_amount"], x["sol_promotion"], amount, promotion)
		}
	}
	const jackets, bracket = "Three jackets for two", "Bracket with every gateway"

	// Sizes count together. A bracket is free with a gateway, and only one.
	x := order(3, "", `{"sol_prd_fk":21,"sol_quantity":2},{"sol_prd_fk":24,"sol_quantity":1},{"sol_prd_fk":7,"sol_quantity":1},{"sol_prd_fk":13,"sol_quantity":2}`)
	if sum := x[0]["sol_amount"].(float64) + x[1]["sol_amount"].(float64); sum != 128 {
		t.Fatal("three jackets cost", sum)
	}
	wants(x[2], 890, nil)
	wants(x[3], 6.5, bracket)
	// Two are not enough, another day is too early, and what somebody enters stays.
	wants(order(3, "", `{"sol_prd_fk":21,"sol_quantity":2}`)[0], 128, nil)
	wants(order(3, `,"sor_booked":"2026-11-30"`, `{"sol_prd_fk":21,"sol_quantity":3}`)[0], 192, nil)
	wants(order(3, "", `{"sol_prd_fk":21,"sol_quantity":3,"sol_discount":0}`)[0], 192, nil)
	wants(order(3, "", `{"sol_prd_fk":21,"sol_quantity":3}`)[0], 128, jackets)

	// A promotion for dealers from an amount. Everybody else pays the usual price.
	a.do("POST", "/api/promotions", `{"prm_name":"Nothing to buy","prm_get":1,"prm_percent":100}`, 422)
	a.add("promotions", `{"prm_name":"Dealer days","prm_prd_fk":10,"prm_percent":25,"prm_amount":3000,"prm_cgr_fk":1,"prm_portal":false,"prm_till":false}`)
	wants(order(8, "", `{"sol_prd_fk":10,"sol_quantity":2}`)[0], 2400, "Dealer days")
	wants(order(3, "", `{"sol_prd_fk":10,"sol_quantity":2}`)[0], 3200, nil)
	if x := order(8, "", `{"sol_prd_fk":10,"sol_quantity":1}`)[0]; x["sol_promotion"] != nil {
		t.Fatal("the amount was not reached", x)
	}

	// What a quotation promised stays after the promotion has ended.
	quote := a.add("quotes", `{"quo_name":"Crew","quo_acc_fk":3,"quote_lines":[{"qul_prd_fk":22,"qul_quantity":3}]}`)
	has(t, a.get(fmt.Sprintf("/api/quotes/%d", quote)), `"qul_promotion":"`+jackets+`"`, `"qul_amount":128`)
	a.does("send_quote", "quotes", quote, "", 200)
	a.do("PATCH", "/api/promotions/1", `{"prm_version":1,"prm_active":false}`, 200)
	a.does("accept_quote", "quotes", quote, "", 200)
	id := a.last("orders", "sor")
	wants(lines("orders", "order_lines", id)[0], 128, jackets)
	has(t, a.get(fmt.Sprintf("/orders/%d", id)), jackets)
	has(t, a.get(fmt.Sprintf("/print/orders/%d", id)), jackets)

	// It counts once the order is booked.
	a.holds("promotions", 1, map[string]any{"prm_sold": 0, "prm_saved": 0})
	a.does("book_order", "orders", id, "", 200)
	a.holds("promotions", 1, map[string]any{"prm_sold": 128, "prm_saved": 64})
	has(t, a.get("/promotions/1"), "Buy 2, get 1 free", "Hi-vis jacket", "Not in use")

	// Sales see promotions but do not write them.
	as("sales")
	has(t, a.get("/promotions"), jackets)
	a.do("PATCH", "/api/promotions/1", `{"prm_version":2,"prm_active":true}`, 403)
}

// The till takes promotions above the discount a cashier may give, and gives
// back what somebody paid.
func TestPromotionsAtTheTill(t *testing.T) {
	apart(t)
	a := shop(t)
	a.token = "maya"
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":200}`, 200)
	has(t, a.do("POST", "/api/sales?then=pay_sale", `{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":22,"tsn_quantity":2},{"tsn_prd_fk":24,"tsn_quantity":1}],"sale_payments":[{"tsp_tnd_fk":1,"tsp_amount":200}]}`, 200), "Paid", "Three jackets for two")
	// One of two yellow jackets is free. The orange one has the 10% of the shop,
	// which are more than nothing.
	a.amounts("/api/sales/1", map[string]float64{"tsl_subtotal": 121.6, "tsl_saved": 70.4})
	has(t, a.get("/print/sales/1"), "Three jackets for two")
	// Without a promotion the limit of the till still counts.
	has(t, a.do("POST", "/api/sales?then=pay_sale", `{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":13,"tsn_quantity":1,"tsn_percent":100}],"sale_payments":[{"tsp_tnd_fk":1,"tsp_amount":10}]}`, 422), "such a high discount")
	a.do("GET", "/promotions", "", 404)
	a.token = "priya"
	a.do("PATCH", "/api/promotions/1", `{"prm_version":`+a.version("promotions", 1, "prm")+`,"prm_till":false}`, 200)
	a.token = "maya"
	has(t, a.do("POST", "/api/sales", `{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":22,"tsn_quantity":3}]}`, 200), `"tsl_subtotal":172.8`)
}
