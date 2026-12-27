package erp_test

import (
	"fmt"
	"strings"
	"testing"
)

// The dock is counted each and also comes in a case of 24.
const dock, dockCase = 9, 4

func (a *suite) onhand(product int) float64 {
	a.t.Helper()
	return a.row("products", product)["prd_onhand"].(float64)
}

func (a *suite) firstLine(route string, id int, lines string) map[string]any {
	a.t.Helper()
	return a.row(route, id)[lines].([]any)[0].(map[string]any)
}

func TestSellingInUnits(t *testing.T) {
	a, as := trade(t)
	as("admin")
	a.does("count_stock", "products", dock, `"cnt_quantity":100,"cnt_date":"2026-12-22","cnt_price":72,"cnt_reason":"Count","cnt_whs_fk":1`, 200)
	start := a.onhand(dock)

	// A case costs 24 times the price of one, and a unit of another product does
	// not fit.
	order := a.add("orders", fmt.Sprintf(`{"sor_name":"Cases","sor_acc_fk":3,"sor_booked":"2026-12-22","order_lines":[{"sol_prd_fk":%d,"sol_pun_fk":%d,"sol_quantity":3},{"sol_prd_fk":%d,"sol_quantity":5}]}`, dock, dockCase, dock))
	cases := a.firstLine("orders", order, "order_lines")
	if cases["sol_price"] != 4536.0 || cases["sol_units"] != 72.0 || cases["sol_unit"] != "Case of 24" {
		t.Fatal(cases)
	}
	a.do("POST", "/api/orders", fmt.Sprintf(`{"sor_name":"Wrong","sor_acc_fk":3,"order_lines":[{"sol_prd_fk":6,"sol_pun_fk":%d,"sol_quantity":1}]}`, dockCase), 422)

	// Reservations hold pieces, and a delivery takes whole cases first.
	a.does("book_order", "orders", order, "", 200)
	a.does("release_order", "orders", order, "", 200)
	if a.firstLine("orders", order, "order_lines")["sol_reserved"] == 0.0 {
		a.does("reserve_order", "orders", order, "", 200)
	}
	line := int(cases["sol_id"].(float64))
	a.holds("order_lines", line, map[string]any{"sol_due": 72, "sol_reserved": 72})
	has(t, a.get(fmt.Sprintf("/orders/%d", order)), "Case of 24", "Stock for this order")
	a.placesAgree()
	a.does("deliver_order", "orders", order, fmt.Sprintf(`"dlv_date":"2026-12-23","delivery_lines":[{"dll_sol_fk":%d,"dll_quantity":2}]`, line), 200)
	if n := a.onhand(dock); n != start-48 {
		t.Fatalf("%v docks are left of %v", n, start)
	}
	a.holds("order_lines", line, map[string]any{"sol_remaining": 1, "sol_due": 24, "sol_reserved": 24})
	a.placesAgree()

	// The invoice asks for cases, and a credit note takes one of them back.
	inv := a.last("invoices", "inv")
	bill := a.firstLine("invoices", inv, "invoice_lines")
	if bill["ivl_quantity"] != 2.0 || bill["ivl_price"] != 4536.0 || bill["ivl_unit"] != "Case of 24" || bill["ivl_units"] != 48.0 {
		t.Fatal(bill)
	}
	has(t, a.get(fmt.Sprintf("/print/invoices/%d", inv)), "Case of 24")
	a.does("credit_invoice", "invoices", inv, fmt.Sprintf(`"crd_date":"2026-12-23","crd_reason":"Too many","credit_lines":[{"crl_ivl_fk":%v,"crl_quantity":1,"crl_returned":1}]`, bill["ivl_id"]), 200)
	if n := a.onhand(dock); n != start-24 {
		t.Fatalf("%v docks are there after one case came back", n)
	}
	a.placesAgree()
	a.receivablesAgree()
}

func TestBuyingInUnits(t *testing.T) {
	a, as := trade(t)
	as("admin")
	a.do("PATCH", fmt.Sprintf("/api/products/%d", dock), fmt.Sprintf(`{"prd_version":%v,"prd_sup_fk":6}`, a.row("products", dock)["prd_version"]), 200)
	start := a.onhand(dock)
	// A price for a case counts only for cases. The price of one counts for all.
	a.add("supplier_prices", fmt.Sprintf(`{"spr_sup_fk":6,"spr_prd_fk":%d,"spr_price":70,"spr_from":"2026-01-01"}`, dock))
	buy := func(unit, quantity string) map[string]any {
		t.Helper()
		id := a.add("purchases", fmt.Sprintf(`{"pur_name":"Docks","pur_sup_fk":6,"purchase_lines":[{"pul_prd_fk":%d,"pul_pun_fk":%s,"pul_quantity":%s}]}`, dock, unit, quantity))
		return a.firstLine("purchases", id, "purchase_lines")
	}
	if x := buy("4", "2"); x["pul_price"] != 1680.0 {
		t.Fatal(x["pul_price"])
	}
	a.add("supplier_prices", fmt.Sprintf(`{"spr_sup_fk":6,"spr_prd_fk":%d,"spr_pun_fk":%d,"spr_price":1500,"spr_from":"2026-01-01"}`, dock, dockCase))
	if x := buy("null", "48"); x["pul_price"] != 70.0 {
		t.Fatal(x["pul_price"])
	}
	x := buy("4", "2")
	if x["pul_price"] != 1500.0 || x["pul_units"] != 48.0 {
		t.Fatal(x)
	}
	pur := int(x["pul_pur_fk"].(float64))
	as("buyer")
	a.does("approve_purchase", "purchases", pur, "", 200)
	as("admin")
	coming := a.row("products", dock)["prd_coming"].(float64)
	a.does("receive_purchase", "purchases", pur, fmt.Sprintf(`"rcp_date":"2026-12-22","rcp_reference":"C-1","receipt_lines":[{"rcl_pul_fk":%v,"rcl_quantity":2}]`, x["pul_id"]), 200)
	p := a.row("products", dock)
	if p["prd_onhand"] != start+48 || p["prd_coming"] != coming-48 {
		t.Fatal(p["prd_onhand"], p["prd_coming"])
	}
	a.placesAgree()
	rcp := a.last("receipts", "rcp")
	got := a.firstLine("receipts", rcp, "receipt_lines")
	if got["rcl_amount"] != 3000.0 || got["rcl_units"] != 48.0 {
		t.Fatal(got)
	}
	// One case goes back at the price of a case.
	a.does("return_receipt", "receipts", rcp, fmt.Sprintf(`"ret_date":"2026-12-23","ret_reason":"Damaged","return_lines":[{"rtl_rcl_fk":%v,"rtl_quantity":1,"rtl_returned":1}]`, got["rcl_id"]), 200)
	if n := a.onhand(dock); n != start+24 {
		t.Fatal(n)
	}
	a.holds("returns", a.last("returns", "ret"), map[string]any{"ret_subtotal": 1500})
	a.placesAgree()
	a.payablesAgree()

	// Restocking asks for whole cases when the product is bought in them.
	a.do("PATCH", fmt.Sprintf("/api/products/%d", dock), fmt.Sprintf(`{"prd_version":%v,"prd_pun_buy_fk":%d,"prd_sup_fk":6,"prd_reorder":500,"prd_lot":0}`, a.row("products", dock)["prd_version"], dockCase), 200)
	p = a.row("products", dock)
	if n, packs := p["prd_suggest"].(float64), p["prd_packs"].(float64); n <= 0 || packs*24 < n || (packs-1)*24 >= n {
		t.Fatalf("%v pieces need %v cases", n, packs)
	}
	a.does("order_stock", "suppliers", 6, "", 200)
	found := false
	for _, l := range a.row("purchases", a.last("purchases", "pur"))["purchase_lines"].([]any) {
		l := l.(map[string]any)
		found = found || l["pul_pun_fk"] == float64(dockCase) && l["pul_quantity"] == p["prd_packs"]
	}
	if !found {
		t.Fatal("nothing was bought in cases")
	}
}

func TestMovingAndMakingInUnits(t *testing.T) {
	a, as := trade(t)
	as("admin")
	a.does("count_stock", "products", dock, `"cnt_quantity":100,"cnt_date":"2026-12-22","cnt_price":72,"cnt_reason":"Count","cnt_whs_fk":1`, 200)
	here, there := a.bin(dock, 1), a.bin(dock, 3)
	trf := a.add("transfers", fmt.Sprintf(`{"trf_name":"One case","trf_whs_from_fk":1,"trf_whs_to_fk":3,"trf_date":"2026-12-22","transfer_lines":[{"tfl_prd_fk":%d,"tfl_pun_fk":%d,"tfl_quantity":1}]}`, dock, dockCase))
	a.does("move_transfer", "transfers", trf, `"trf_date":"2026-12-22"`, 200)
	if a.bin(dock, 1) != here-24 || a.bin(dock, 3) != there+24 {
		t.Fatal(a.bin(dock, 1), a.bin(dock, 3))
	}
	// Half a reel of cable in each product is 50 metres.
	bom := a.add("boms", `{"bom_name":"Long kit","bom_prd_made_fk":14,"bom_lines":[{"bml_prd_fk":17,"bml_pun_fk":3,"bml_quantity":0.5}]}`)
	a.does("activate_bom", "boms", bom, "", 200)
	wor := a.add("works", fmt.Sprintf(`{"wor_name":"Kits","wor_prd_made_fk":14,"wor_bom_fk":%d,"wor_quantity":2}`, bom))
	needs := 0.0
	for _, m := range a.list("work_materials") {
		if m["wom_wor_fk"] == float64(wor) {
			needs += m["wom_needed"].(float64)
		}
	}
	if needs != 100 {
		t.Fatalf("two products need %v metres", needs)
	}
	a.placesAgree()
}

func TestSellingUnitsAtTheTill(t *testing.T) {
	a := shop(t)
	a.token = "maya"
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":200}`, 200)
	a.token = "admin"
	a.does("count_stock", "products", 13, `"cnt_quantity":100,"cnt_date":"2026-12-22","cnt_price":2,"cnt_reason":"Count","cnt_whs_fk":1`, 200)
	a.token = "maya"
	page := a.get("/till")
	has(t, page, `data-packs="packings"`, `data-packed="tsn_pun_fk"`, `data-packsize="tsn_size"`)
	// The code on a bag of brackets names the bag, and the bag has its own price.
	if n := strings.Count(a.get("/scan?code=0850012341301"), "Bag of 50"); n == 0 {
		t.Fatal("the code on the bag finds nothing")
	}
	x := a.do("POST", "/api/sales?then=pay_sale", `{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":13,"tsn_pun_fk":2,"tsn_quantity":1},{"tsn_prd_fk":13,"tsn_pun_fk":0,"tsn_quantity":2}],"sale_payments":[{"tsp_tnd_fk":1,"tsp_amount":400}]}`, 200)
	has(t, x, `"tsn_price":275`, `"tsn_price":6.5`, `"tsn_units":50`)
	has(t, a.get("/sales/1"), "Bag of 50")
	has(t, a.get("/print/sales/1"), "Bag of 50")
	a.token = "admin"
	out := 0.0
	for _, m := range a.list("movements") {
		if m["mov_tsl_fk"] == 1.0 {
			out += m["mov_out"].(float64)
		}
	}
	if out != 52 {
		t.Fatalf("%v brackets left the shelf", out)
	}
	a.placesAgree()
	a.token = "maya"
	a.do("POST", "/api/actions/return_sale", `{"id":1,"version":`+a.version("sales", 1, "tsl")+`,"trt_name":"Wrong size","trt_shf_fk":1,"trt_tnd_fk":1,"sale_return_lines":[{"trl_tsn_fk":1,"trl_quantity":1,"trl_shelf":1}]}`, 200)
	a.token = "admin"
	a.placesAgree()
}

func TestUnitScreens(t *testing.T) {
	a, as := trade(t)
	as("admin")
	has(t, a.get("/products/9"), "Units", "Case of 24", "Add a box or another unit")
	has(t, a.get("/packings"), "Case of 24", "Reel of 100 m")
	has(t, a.get("/packings/1"), "Box of 10", "$1,420.00", "Temperature sensor")
	has(t, a.get("/products/9?tab=edit"), "Usually sold in", "Case of 24, 24 in one")
	without(t, a.get("/products/9?tab=edit"), "Reel of 100 m, 100 in one")
	has(t, a.get("/create?resource=packings&pun_prd_fk=9"), "pun_size")
	// A unit has a size, and one name for each product.
	a.do("POST", "/api/packings", `{"pun_prd_fk":9,"pun_name":"Nothing","pun_size":0}`, 422)
	a.do("POST", "/api/packings", `{"pun_prd_fk":9,"pun_name":"Case of 24","pun_size":12}`, 422)
	// A unit that documents use keeps its size there.
	id := a.add("quotes", `{"quo_name":"Cases","quo_acc_fk":3,"quote_lines":[{"qul_prd_fk":9,"qul_pun_fk":4,"qul_quantity":2}]}`)
	a.do("PATCH", "/api/packings/4", `{"pun_version":1,"pun_size":12}`, 200)
	if x := a.firstLine("quotes", id, "quote_lines"); x["qul_units"] != 48.0 {
		t.Fatal("an old quotation changed:", x["qul_units"])
	}
	as("ops")
	a.do("POST", "/api/packings", `{"pun_prd_fk":9,"pun_name":"Pallet","pun_size":480}`, 403)
}
