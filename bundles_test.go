package erp_test

import (
	"fmt"
	"strings"
	"testing"
)

// A bundle goes from the quotation to the order, the delivery and the invoice,
// with one price on paper and a line for each product in the books.
func TestBundles(t *testing.T) {
	a, as := trade(t)
	as("admin")
	lines := func(route, field string, id int) []map[string]any {
		t.Helper()
		var out []map[string]any
		for _, x := range a.row(route, id)[field].([]any) {
			out = append(out, x.(map[string]any))
		}
		return out
	}
	const tablet = "Tablet for a vehicle"

	// The tablet and the dock are 1,309 by themselves and 1,199 together.
	quote := a.add("quotes", `{"quo_name":"Vans","quo_acc_fk":3,"quote_lines":[{"qul_bnd_fk":1,"qul_quantity":2},{"qul_prd_fk":3,"qul_quantity":1}]}`)
	got := lines("quotes", "quote_lines", quote)
	if len(got) != 3 || got[0]["qul_prd_fk"] != 8.0 || got[0]["qul_quantity"] != 2.0 || got[0]["qul_bundle"] != tablet || got[2]["qul_bundle"] != nil {
		t.Fatal("the quotation has", got)
	}
	a.holds("quotes", quote, map[string]any{"quo_subtotal": 2598})
	has(t, a.get(fmt.Sprintf("/quotes/%d", quote)), tablet, "Add a bundle", `name="quote_lines[0][qul_bnd_fk]" value="1"`)
	paper := func(path string) {
		t.Helper()
		page := a.get(path)
		has(t, page, `<tr class="set"><td>`+tablet+`</td><td class="num">2</td><td class="num">$1,199.00</td>`, `<td class="num">$2,398.00</td>`, `<tr class="part"><td>Rugged tablet`)
		if strings.Contains(page, "$1,120.00") {
			t.Error(path, "shows the price of a part")
		}
	}
	paper(fmt.Sprintf("/print/quotes/%d", quote))

	// Somebody can take it out of use, and the quotation keeps it.
	a.does("send_quote", "quotes", quote, "", 200)
	a.do("PATCH", "/api/bundles/1", `{"bnd_version":1,"bnd_active":false}`, 200)
	has(t, a.do("POST", "/api/quotes", `{"quo_name":"Late","quo_acc_fk":3,"quote_lines":[{"qul_bnd_fk":1}]}`, 422), "not in use")
	a.does("accept_quote", "quotes", quote, "", 200)
	order := a.last("orders", "sor")
	a.holds("orders", order, map[string]any{"sor_subtotal": 2598})
	paper(fmt.Sprintf("/print/orders/%d", order))
	a.does("book_order", "orders", order, "", 200)
	a.holds("bundles", 1, map[string]any{"bnd_sold": 2398})
	has(t, a.get("/bundles/1"), tablet, "Not in use", "$1,309.00", "$110.00", "$2,398.00")
	a.does("release_order", "orders", order, "", 200)
	a.does("deliver_order", "orders", order, `"dlv_date":"2026-12-21"`, 200)
	paper(fmt.Sprintf("/print/invoices/%d", a.last("invoices", "inv")))
	// The packing slip counts products.
	slip := a.get(fmt.Sprintf("/print/deliveries/%d", a.last("deliveries", "dlv")))
	has(t, slip, "Rugged tablet", "Vehicle dock")
	if strings.Contains(slip, `class="set"`) {
		t.Error("a packing slip lists a bundle")
	}

	// Documents keep what the bundle was when it came there.
	change := func(id int, more string, status int) string {
		t.Helper()
		return a.do("PATCH", fmt.Sprintf("/api/bundles/%d", id), fmt.Sprintf(`{"bnd_version":%v,%s`, a.row("bundles", id)["bnd_version"], more), status)
	}
	draft := a.add("orders", `{"sor_name":"Kept","sor_acc_fk":3,"order_lines":[{"sol_bnd_fk":2}]}`)
	change(1, `"bnd_name":"Something else","bnd_price":9,"bundle_lines":[{"bnl_prd_fk":8,"bnl_quantity":2},{"bnl_prd_fk":9,"bnl_quantity":2}]}`, 200)
	paper(fmt.Sprintf("/print/orders/%d", order))
	paper(fmt.Sprintf("/print/invoices/%d", a.last("invoices", "inv")))
	change(2, `"bnd_percent":50}`, 200)
	l := lines("orders", "order_lines", draft)
	a.do("PATCH", fmt.Sprintf("/api/orders/%d", draft), fmt.Sprintf(`{"sor_version":%v,"order_lines":[{"sol_id":%v},{"sol_id":%v},{"sol_id":%v},{"sol_prd_fk":3}]}`, a.row("orders", draft)["sor_version"], l[0]["sol_id"], l[1]["sol_id"], l[2]["sol_id"]), 200)
	a.holds("orders", draft, map[string]any{"sor_subtotal": 2137.5 + 200})
	change(2, `"bnd_percent":10}`, 200)
	has(t, change(2, `"bnd_price":0}`, 422), "0.01")

	// An extra part and what is left over have a price of their own on paper.
	change(1, `"bnd_active":true,"bnd_name":"Tablet for a vehicle","bnd_price":1199,"bundle_lines":[{"bnl_prd_fk":8},{"bnl_prd_fk":9},{"bnl_prd_fk":3,"bnl_optional":true}]}`, 200)
	extra := a.get(fmt.Sprintf("/print/quotes/%d", a.add("quotes", `{"quo_name":"Extra","quo_acc_fk":3,"quote_lines":[{"qul_bnd_fk":1},{"qul_bnd_fk":1,"qul_prd_fk":3,"qul_quantity":2}]}`)))
	has(t, extra, `<td class="num">1</td><td class="num">$1,199.00</td>`, `<td class="num">$400.00</td>`)
	over := a.get(fmt.Sprintf("/print/quotes/%d", a.add("quotes", `{"quo_name":"Over","quo_acc_fk":3,"quote_lines":[{"qul_bnd_fk":1,"qul_prd_fk":8,"qul_quantity":3},{"qul_bnd_fk":1,"qul_prd_fk":9,"qul_quantity":2}]}`)))
	has(t, over, `<tr class="set"><td>`+tablet+`</td><td class="num">2</td><td class="num"></td>`, "$1,120.00")

	// A line whose product somebody took out again is no second bundle.
	got = lines("quotes", "quote_lines", quote)
	form := "quo_name=Form&quo_acc_fk=3&quote_lines=&quote_lines%5B0%5D%5Bqul_bnd_fk%5D=1&quote_lines%5B0%5D%5Bqul_prd_fk%5D=8&quote_lines%5B0%5D%5Bqul_quantity%5D=1&quote_lines%5B1%5D%5Bqul_bnd_fk%5D=1&quote_lines%5B1%5D%5Bqul_prd_fk%5D=&quote_lines%5B1%5D%5Bqul_quantity%5D="
	a.do("POST", "/actions/quotes", form, 303)
	if got = lines("quotes", "quote_lines", a.last("quotes", "quo")); len(got) != 1 {
		t.Error("the form made", got)
	}

	// A bundle with a box in it and a percentage, and an extra part at that rate.
	id := a.add("orders", `{"sor_name":"Cold","sor_acc_fk":3,"order_lines":[{"sol_bnd_fk":2},{"sol_bnd_fk":2,"sol_prd_fk":3,"sol_quantity":4}]}`)
	got = lines("orders", "order_lines", id)
	if len(got) != 4 || got[1]["sol_unit"] != "Box of 10" || got[1]["sol_amount"] != 1278.0 || got[3]["sol_amount"] != 720.0 {
		t.Fatal("the order has", got)
	}
	// The bracket that is free with a gateway does not count inside a bundle.
	if got[2]["sol_amount"] != 58.5 || got[2]["sol_promotion"] != nil {
		t.Error("the brackets cost", got[2]["sol_amount"])
	}

	// Sales use bundles and do not write them. Whoever fills one in sees its parts.
	as("sales")
	has(t, a.get("/bundles"), tablet)
	has(t, a.get("/bundles/1?take=1"), `data-fill="8"`, `data-each="1"`, "data-with")
	change(2, `"bnd_percent":50}`, 403)
	as("finance")
	has(t, a.do("POST", "/api/bundles", `{"bnd_name":"Nothing","bundle_lines":[{"bnl_prd_fk":8,"bnl_optional":true}]}`, 422), "always comes with it")
	a.add("bundles", `{"bnd_name":"Two docks","bnd_price":300,"bundle_lines":[{"bnl_prd_fk":9,"bnl_quantity":2}]}`)
}

// More units give more discount, and a draft says what is missing.
func TestPromotionSteps(t *testing.T) {
	a, as := trade(t)
	as("admin")
	order := func(metres int) int {
		t.Helper()
		return a.add("orders", fmt.Sprintf(`{"sor_name":"Cable","sor_acc_fk":3,"order_lines":[{"sol_prd_fk":17,"sol_quantity":%d}]}`, metres))
	}
	for metres, want := range map[int]float64{199: 477.6, 200: 456, 500: 1080, 1000: 2040} {
		a.holds("orders", order(metres), map[string]any{"sor_subtotal": want})
	}
	has(t, a.get(fmt.Sprintf("/orders/%d", order(150))), "5% off with 50 more units")
	has(t, a.get(fmt.Sprintf("/orders/%d", order(450))), "10% off with 50 more units")
	if page := a.get(fmt.Sprintf("/orders/%d", order(1000))); strings.Contains(page, "more units") {
		t.Error("there is no step after the last one")
	}
	has(t, a.get("/promotions/4"), "5% off from 200 units, 10% from 500, 15% from 1000")
	has(t, a.get("/promotions/4?tab=edit"), `name="promotion_steps[0][pms_buy]"`, `name="promotion_steps[1][pms_percent]"`)
	has(t, a.do("PATCH", "/api/promotions/4", `{"prm_version":1,"promotion_steps":[{"pms_buy":500}]}`, 422), "needs a percentage")
	a.do("PATCH", "/api/promotions/4", `{"prm_version":1,"promotion_steps":[{"pms_buy":500,"pms_percent":50}]}`, 200)
	a.holds("orders", order(1000), map[string]any{"sor_subtotal": 1200})
}
