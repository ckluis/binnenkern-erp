package erp_test

import (
	"fmt"
	"testing"
)

// A code from the quotation to the order, with its limits and who may use it.
func TestCoupons(t *testing.T) {
	a, as := trade(t)
	as("admin")
	deal := a.add("promotions", `{"prm_name":"Welcome","prm_off":100,"prm_amount":500,"prm_coded":true}`)
	code := a.add("coupons", fmt.Sprintf(`{"cpn_code":"welcome","cpn_prm_fk":%d,"cpn_each":1,"cpn_most":2}`, deal))
	a.do("POST", "/api/coupons", fmt.Sprintf(`{"cpn_code":"Welcome","cpn_prm_fk":%d}`, deal), 422)
	a.do("POST", "/api/coupons", `{"cpn_code":"OTHER","cpn_prm_fk":1}`, 422) // counts for everybody
	has(t, a.get(fmt.Sprintf("/promotions/%d", deal)), "$100.00 off", "Only with a code", "WELCOME", "Running")
	has(t, a.get("/coupons"), "WELCOME")

	as("sales")
	order := func(account, status int) string {
		t.Helper()
		return a.do("POST", "/api/orders", fmt.Sprintf(`{"sor_name":"Coupon","sor_acc_fk":%d,"sor_cpn_fk":%d,"order_lines":[{"sol_prd_fk":10,"sol_quantity":1},{"sol_prd_fk":7,"sol_quantity":1}]}`, account, code), status)
	}
	// 1,600 and 890 are 100 less together.
	quote := a.add("quotes", fmt.Sprintf(`{"quo_name":"Coupon","quo_acc_fk":3,"quo_cpn_fk":%d,"quote_lines":[{"qul_prd_fk":10,"qul_quantity":1},{"qul_prd_fk":7,"qul_quantity":1}]}`, code))
	a.holds("quotes", quote, map[string]any{"quo_subtotal": 2390, "quo_coupon": "WELCOME"})
	a.does("send_quote", "quotes", quote, "", 200)
	order(3, 200)
	has(t, order(3, 422), "used the code WELCOME already")
	order(8, 200)
	first := a.last("orders", "sor")
	has(t, order(5, 422), "as often as it can be")
	// What the quotation promised still counts.
	a.does("accept_quote", "quotes", quote, "", 200)
	last := a.last("orders", "sor")
	a.holds("orders", last, map[string]any{"sor_subtotal": 2390, "sor_cpn_fk": code, "sor_coupon": "WELCOME"})
	as("admin")
	a.holds("coupons", code, map[string]any{"cpn_used": 3})
	has(t, a.get(fmt.Sprintf("/coupons/%d", code)), "3 of 2", "Used up", fmt.Sprintf("SOR-%d", last))
	has(t, a.get(fmt.Sprintf("/orders/%d", last)), "WELCOME", "Coupon code")
	small := a.add("orders", fmt.Sprintf(`{"sor_name":"Small","sor_acc_fk":3,"sor_cpn_fk":%d,"order_lines":[{"sol_prd_fk":13,"sol_quantity":1}]}`, a.add("coupons", fmt.Sprintf(`{"cpn_code":"SECOND","cpn_prm_fk":%d}`, deal))))
	has(t, a.get(fmt.Sprintf("/orders/%d", small)), "gives no discount on these lines")
	// A cancelled order gives its use back, and cannot come back without one.
	a.does("cancel_order", "orders", first, "", 200)
	a.holds("coupons", code, map[string]any{"cpn_used": 2})

	// Others who see orders do not see the code.
	as("ops")
	a.do("GET", "/api/coupons", "", 404)
	without(t, a.get(fmt.Sprintf("/api/orders/%d", last)), "sor_cpn_fk")
}
