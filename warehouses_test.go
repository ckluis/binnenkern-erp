package erp_test

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

const (
	mainHouse, inTransit, reno = 1, 2, 3
	ruggedTablet, bay          = 8, 1
)

// lines lists the lines of a document.
func (a *suite) lines(route string, id int, lines string) (out []map[string]any) {
	a.t.Helper()
	for _, x := range a.row(route, id)[lines].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

// place reads the stock record of a product in a warehouse.
func (a *suite) place(product, warehouse int) map[string]any {
	a.t.Helper()
	for _, x := range a.list("bins") {
		if x["bin_prd_fk"] == float64(product) && x["bin_whs_fk"] == float64(warehouse) {
			return x
		}
	}
	a.t.Fatalf("product %d has no place in warehouse %d", product, warehouse)
	return nil
}

// level sets how much of a product a warehouse keeps.
func (a *suite) level(product, warehouse, least, lot int, from string) int {
	a.t.Helper()
	for _, x := range a.list("levels") {
		if x["lvl_prd_fk"] == float64(product) && x["lvl_whs_fk"] == float64(warehouse) {
			a.do("PATCH", fmt.Sprintf("/api/levels/%v", x["lvl_id"]), fmt.Sprintf(`{"lvl_version":%v,"lvl_reorder":%d,"lvl_lot":%d,"lvl_whs_from_fk":%s}`, x["lvl_version"], least, lot, from), 200)
			return int(x["lvl_id"].(float64))
		}
	}
	return a.add("levels", fmt.Sprintf(`{"lvl_prd_fk":%d,"lvl_whs_fk":%d,"lvl_reorder":%d,"lvl_lot":%d,"lvl_whs_from_fk":%s}`, product, warehouse, least, lot, from))
}

// preview shows what an action would make, with the amounts it suggests.
func (a *suite) preview(name, route string, id int, more string) map[string]any {
	a.t.Helper()
	var x map[string]any
	if e := json.Unmarshal([]byte(a.does(name+"/preview", route, id, more, 200)), &x); e != nil {
		a.t.Fatal(e)
	}
	return x
}

func TestLevelsPerWarehouse(t *testing.T) {
	a, as := trade(t)
	as("ops")
	before := a.row("products", dock)["prd_suggest"]
	docks := a.level(dock, reno, 35, 25, "1")
	a.holds("levels", docks, map[string]any{"lvl_have": 20, "lvl_short": 15, "lvl_suggest": 25})
	a.do("POST", "/api/levels", fmt.Sprintf(`{"lvl_prd_fk":%d,"lvl_whs_fk":3,"lvl_reorder":5}`, dock), 422)
	a.do("POST", "/api/levels", fmt.Sprintf(`{"lvl_prd_fk":%d,"lvl_whs_fk":3,"lvl_reorder":5,"lvl_whs_from_fk":3}`, gateway), 422)
	a.do("POST", "/api/levels", fmt.Sprintf(`{"lvl_prd_fk":%d,"lvl_whs_fk":2,"lvl_reorder":5}`, gateway), 422)
	a.do("POST", "/api/levels", `{"lvl_prd_fk":3,"lvl_whs_fk":3,"lvl_reorder":5}`, 422)
	// Moving goods is not buying them, so the company does not order more.
	if x := a.row("products", dock)["prd_suggest"]; x != before {
		t.Fatal(x, before)
	}
	has(t, a.get("/products/9"), "Level per warehouse", "Reno depot", "Main warehouse")
	has(t, a.get("/warehouses/3"), "Levels to keep here", "Fill it up", "Vehicle dock")
	as("buyer")
	has(t, a.get("/reorder"), "Below the level of a warehouse", "Vehicle dock")
	as("ops")
	has(t, a.get("/levels"), "Vehicle dock", "Reno depot")

	// A second product comes from the same place, and only 20 bays are free.
	a.level(bay, reno, 50, 0, "1")
	a.does("fill_warehouse", "warehouses", reno, "", 200)
	made := a.last("transfers", "trf")
	a.holds("transfers", made, map[string]any{"trf_status": "Draft", "trf_whs_from_fk": 1, "trf_whs_to_fk": reno})
	lines := a.lines("transfers", made, "transfer_lines")
	if len(lines) != 2 {
		t.Fatal(lines)
	}
	got := map[any]any{lines[0]["tfl_prd_fk"]: lines[0]["tfl_quantity"], lines[1]["tfl_prd_fk"]: lines[1]["tfl_quantity"]}
	if got[9.0] != 25.0 || got[1.0] != 20.0 {
		t.Fatal(got)
	}
	// What is on the way counts, so nothing moves twice.
	a.holds("levels", docks, map[string]any{"lvl_have": 45, "lvl_suggest": 0})
	a.does("send_transfer", "transfers", made, `"trf_date":"2026-12-21"`, 200)
	a.holds("levels", docks, map[string]any{"lvl_have": 45})
	a.does("receive_transfer", "transfers", made, `"arv_date":"2026-12-22"`, 200)
	a.holds("levels", docks, map[string]any{"lvl_have": 45})
	has(t, a.does("fill_warehouse", "warehouses", reno, "", 422), "nothing free")
	as("admin")
	a.placesAgree()
}

func TestBuyingForAWarehouse(t *testing.T) {
	a, as := trade(t)
	as("buyer")
	a.level(bay, reno, 0, 0, "null")
	// The company needs 20 tablets. Reno wants ten of its own, also 20 at a time.
	a.holds("products", ruggedTablet, map[string]any{"prd_suggest": 20})
	level := a.level(ruggedTablet, reno, 10, 20, "null")
	a.holds("levels", level, map[string]any{"lvl_have": 0, "lvl_suggest": 20})
	a.holds("products", ruggedTablet, map[string]any{"prd_filling": 20, "prd_suggest": 0})
	// A product without a supplier waits, and says so.
	a.level(dock, reno, 30, 0, "null")
	a.does("buy_warehouse", "warehouses", reno, "", 200)
	made := a.last("purchases", "pur")
	a.holds("purchases", made, map[string]any{"pur_status": "Requested", "pur_whs_fk": reno, "pur_sup_fk": 6, "pur_usr_fk": 3})
	if lines := a.lines("purchases", made, "purchase_lines"); len(lines) != 1 || lines[0]["pul_quantity"] != 20.0 || lines[0]["pul_price"] != 795.0 {
		t.Fatal(lines)
	}
	a.holds("levels", level, map[string]any{"lvl_have": 20, "lvl_suggest": 0})
	// The rest of the company is served by the same purchase.
	a.holds("products", ruggedTablet, map[string]any{"prd_projected": 25, "prd_suggest": 0})
	has(t, a.does("buy_warehouse", "warehouses", reno, "", 422), "no supplier yet")
	as("finance")
	a.does("buy_warehouse", "warehouses", reno, "", 403)
	a.do("POST", "/api/levels", fmt.Sprintf(`{"lvl_prd_fk":%d,"lvl_whs_fk":1,"lvl_reorder":5}`, bay), 403)
}

func TestPartOfATransfer(t *testing.T) {
	a, as := trade(t)
	as("ops")
	worth := a.row("products", sensor)["prd_average"].(float64)
	id := a.add("transfers", fmt.Sprintf(`{"trf_name":"Two pallets","trf_whs_from_fk":1,"trf_whs_to_fk":3,"trf_date":"2026-12-21","transfer_lines":[{"tfl_prd_fk":%d,"tfl_quantity":30},{"tfl_prd_fk":%d,"tfl_pun_fk":%d,"tfl_quantity":4}]}`, dock, sensor, sensorBox))
	a.does("send_transfer", "transfers", id, `"trf_date":"2026-12-21"`, 200)
	lines := a.lines("transfers", id, "transfer_lines")
	docks, boxes := int(lines[0]["tfl_id"].(float64)), int(lines[1]["tfl_id"].(float64))
	part := func(name string, x, y, status int, more string) string {
		return a.does(name, "transfers", id, fmt.Sprintf(`"arv_date":"2026-12-22","arrival_lines":[{"arl_tfl_fk":%d,"arl_quantity":%d},{"arl_tfl_fk":%d,"arl_quantity":%d}]%s`, docks, x, boxes, y, more), status)
	}
	start := a.bin(sensor, reno)
	part("receive_transfer", 12, 1, 200, `,"arv_note":"One pallet is late"`)
	a.holds("transfers", id, map[string]any{"trf_status": "In transit", "trf_left": 48, "trf_received": 22})
	if a.bin(dock, reno) != 32 || a.bin(sensor, reno) != start+10 || a.bin(dock, inTransit) != 18 {
		t.Fatal("the first part is not there")
	}
	a.placesAgreeAs(as, "ops")
	has(t, a.get(fmt.Sprintf("/transfers/%d", id)), "What arrived", "One pallet is late", "12 of 30", "still in transit")
	// More than what is left cannot arrive, and nothing at all is no arrival.
	has(t, part("receive_transfer", 19, 0, 422, ""), "still in transit")
	part("receive_transfer", 0, 0, 422, "")
	// Two docks go back, one box fell off, and the rest arrives.
	part("return_transfer", 2, 0, 200, "")
	part("lose_transfer", 0, 1, 200, `,"arv_note":"Fell off"`)
	arrival := a.last("arrivals", "arv")
	a.holds("arrivals", arrival, map[string]any{"arv_kind": "Lost", "arv_quantity": 10})
	if n := a.row("arrivals", arrival)["arv_cost"].(float64); !near(n, 10*worth) {
		t.Fatal(n, worth)
	}
	a.holds("transfers", id, map[string]any{"trf_status": "In transit", "trf_left": 36})
	a.does("receive_transfer", "transfers", id, `"arv_date":"2026-12-23"`, 200)
	a.holds("transfers", id, map[string]any{"trf_status": "Received", "trf_left": 0, "trf_arrived": "2026-12-23"})
	a.does("receive_transfer", "transfers", id, `"arv_date":"2026-12-23"`, 409)
	if a.bin(dock, reno) != 48 || a.bin(dock, mainHouse) != 2 || a.bin(dock, inTransit) != 0 {
		t.Fatal("the rest is not there")
	}
	a.placesAgreeAs(as, "ops")
	// Finance finds the loss in the books.
	as("finance")
	has(t, a.get("/postings"), "Two pallets")
	a.does("lose_transfer", "transfers", 2, `"arv_date":"2026-12-23"`, 403)

	// A transfer of which nothing arrives is cancelled.
	as("ops")
	next := a.add("transfers", fmt.Sprintf(`{"trf_name":"Lost truck","trf_whs_from_fk":1,"trf_whs_to_fk":3,"trf_date":"2026-12-21","transfer_lines":[{"tfl_prd_fk":%d,"tfl_quantity":2}]}`, dock))
	a.does("send_transfer", "transfers", next, `"trf_date":"2026-12-21"`, 200)
	a.does("lose_transfer", "transfers", next, `"arv_date":"2026-12-22"`, 200)
	a.holds("transfers", next, map[string]any{"trf_status": "Cancelled"})
	a.placesAgreeAs(as, "ops")
}

// placesAgreeAs checks the stock as an administrator.
func (a *suite) placesAgreeAs(as func(string), back string) {
	a.t.Helper()
	as("admin")
	a.placesAgree()
	as(back)
}

// Serial numbers that did not arrive stay in transit.
func TestPartOfATransferWithNumbers(t *testing.T) {
	a, as := trade(t)
	as("ops")
	line := int(a.lines("transfers", 2, "transfer_lines")[0]["tfl_id"].(float64))
	part := func(n int, numbers string, status int) string {
		return a.does("receive_transfer", "transfers", 2, fmt.Sprintf(`"arv_date":"2026-12-22","arrival_lines":[{"arl_tfl_fk":%d,"arl_quantity":%d%s}]`, line, n, numbers), status)
	}
	has(t, part(2, "", 422), "say which serial numbers")
	part(2, `,"arl_numbers":"GW-20425, GW-20401"`, 422)
	part(2, `,"arl_numbers":"GW-20425, GW-20428"`, 200)
	a.placesAgreeAs(as, "ops")
	part(1, `,"arl_numbers":"GW-20425"`, 422)
	// The last four need no names, because all of them arrive.
	part(4, "", 200)
	a.holds("transfers", 2, map[string]any{"trf_status": "In transit"})
	a.does("receive_transfer", "transfers", 2, `"arv_date":"2026-12-23"`, 200)
	a.holds("transfers", 2, map[string]any{"trf_status": "Received"})
	if n := a.bin(gateway, reno); n != 6 {
		t.Fatal(n)
	}
	a.placesAgreeAs(as, "ops")
	as("admin")
	a.numbersAgree()
}

func TestOrderFromTwoWarehouses(t *testing.T) {
	a, as := trade(t)
	as("admin")
	// Forty docks are ordered at a price of their own. Main has thirty of them,
	// and Reno has twenty.
	order := a.released("Two depots", fmt.Sprintf(`{"sol_prd_fk":%d,"sol_quantity":40,"sol_price":150,"sol_discount":10}`, dock), `{"sol_prd_fk":3,"sol_quantity":2}`)
	a.does("reserve_order", "orders", order, "", 200)
	total := a.row("orders", order)["sor_subtotal"]
	first := int(a.firstLine("orders", order, "order_lines")["sol_id"].(float64))
	a.holds("order_lines", first, map[string]any{"sol_reserved": 30, "sol_movable": 10, "sol_whs_fk": mainHouse})
	has(t, a.get(fmt.Sprintf("/orders/%d", order)), "20 free in Reno depot", "Split between warehouses")

	// Sales may split it, and the dialog knows what Reno can take.
	as("sales")
	seen := a.preview("split_order", "orders", order, `"spl_whs_fk":3`)
	if s := fmt.Sprint(seen["suggested"]); s != "map[split_lines[0][sll_quantity]:10]" {
		t.Fatal(s)
	}
	part := func(line, house, n, status int) string {
		return a.does("split_order", "orders", order, fmt.Sprintf(`"spl_whs_fk":%d,"split_lines":[{"sll_sol_fk":%d,"sll_quantity":%d}]`, house, line, n), status)
	}
	has(t, part(first, reno, 11, 422), "not delivered and not reserved")
	part(first, inTransit, 5, 422)
	part(first, reno, 10, 200)
	lines := a.lines("orders", order, "order_lines")
	if len(lines) != 3 || lines[0]["sol_quantity"] != 30.0 || lines[2]["sol_quantity"] != 10.0 || lines[2]["sol_whs_fk"] != 3.0 || lines[2]["sol_price"] != 150.0 || lines[2]["sol_discount"] != 10.0 {
		t.Fatal(lines)
	}
	second := int(lines[2]["sol_id"].(float64))
	a.holds("orders", order, map[string]any{"sor_subtotal": total})
	as("ops")
	a.does("reserve_order", "orders", order, "", 200)
	a.holds("order_lines", second, map[string]any{"sol_reserved": 10})
	if x := a.place(dock, reno); x["bin_reserved"] != 10.0 || x["bin_free"] != 10.0 {
		t.Fatal(x)
	}
	a.placesAgreeAs(as, "ops")

	// Each warehouse gets a pick list of its own.
	has(t, a.get(fmt.Sprintf("/orders/%d", order)), "Main warehouse, Reno depot", "Free there")
	a.does("pick_order", "orders", order, "", 200)
	if x := a.lines("orders", order, "order_lines"); x[0]["sol_pck_fk"] == nil || x[1]["sol_pck_fk"] != nil || x[2]["sol_pck_fk"] == x[0]["sol_pck_fk"] {
		t.Fatal(x)
	}
	here, there := 0, 0
	for _, x := range a.list("picks") {
		if x["pck_sor_fk"] == float64(order) {
			if x["pck_whs_fk"] == float64(mainHouse) {
				here = int(x["pck_id"].(float64))
			} else {
				there = int(x["pck_id"].(float64))
			}
		}
	}
	a.holds("picks", here, map[string]any{"pck_asked": 30, "pck_whs_fk": mainHouse})
	a.holds("picks", there, map[string]any{"pck_asked": 10, "pck_whs_fk": reno})
	has(t, a.does("move_order", "orders", order, `"sor_whs_fk":3`, 409), "Cancel it first")
	a.does("split_order", "orders", order, `"spl_whs_fk":3`, 409)

	// Reno is ready first and ships, while the main warehouse still walks.
	has(t, a.does("deliver_order", "orders", order, `"dlv_date":"2026-12-23"`, 409), "Somebody is picking")
	a.does("start_pick", "picks", here, "", 200)
	a.does("start_pick", "picks", there, "", 200)
	a.picks(there, 200, `"pkl_picked":10`)
	a.does("finish_pick", "picks", there, "", 200)
	has(t, a.does("deliver_order", "orders", order, fmt.Sprintf(`"dlv_date":"2026-12-23","delivery_lines":[{"dll_sol_fk":%d,"dll_quantity":30}]`, first), 422), "still picking this line")
	a.does("deliver_order", "orders", order, `"dlv_date":"2026-12-23"`, 200)
	delivery := a.last("deliveries", "dlv")
	left := a.lines("deliveries", delivery, "delivery_lines")
	docks := 0
	for _, x := range left {
		if x["dll_sol_fk"] == float64(second) {
			docks++
			if x["dll_quantity"] != 10.0 || x["dll_whs_fk"] != 3.0 {
				t.Fatal(x)
			}
		}
		if x["dll_sol_fk"] == float64(first) {
			t.Fatal("goods left that are still being picked", x)
		}
	}
	if docks != 1 || a.bin(dock, reno) != 10 || a.bin(dock, mainHouse) != 30 {
		t.Fatal(left)
	}
	a.holds("picks", there, map[string]any{"pck_status": "Shipped", "pck_dlv_fk": delivery})
	a.holds("picks", here, map[string]any{"pck_status": "Picking"})
	has(t, a.get(fmt.Sprintf("/deliveries/%d", delivery)), "From Reno depot")
	a.placesAgreeAs(as, "ops")

	// What comes back goes where it came from.
	as("admin")
	invoice := a.last("invoices", "inv")
	var billed int
	for _, x := range a.lines("invoices", invoice, "invoice_lines") {
		if x["ivl_name"] == "Vehicle dock" {
			billed = int(x["ivl_id"].(float64))
		}
	}
	a.does("credit_invoice", "invoices", invoice, fmt.Sprintf(`"crd_date":"2026-12-24","crd_reason":"Too many","credit_lines":[{"crl_ivl_fk":%d,"crl_quantity":3,"crl_returned":3}]`, billed), 200)
	if a.bin(dock, reno) != 13 || a.bin(dock, mainHouse) != 30 {
		t.Fatal("the return went to the wrong warehouse")
	}
	as("ops")
	a.picks(here, 200, `"pkl_picked":30`)
	a.does("finish_pick", "picks", here, "", 200)
	a.does("deliver_order", "orders", order, `"dlv_date":"2026-12-24"`, 200)
	a.holds("orders", order, map[string]any{"sor_status": "Delivered"})
	a.placesAgreeAs(as, "ops")
}

// A whole line keeps its number and only changes its warehouse, and one other
// warehouse can take the order over again.
func TestAWholeLineFromElsewhere(t *testing.T) {
	a, as := trade(t)
	as("admin")
	order := a.add("orders", fmt.Sprintf(`{"sor_name":"Boxes","sor_acc_fk":3,"sor_booked":"2026-12-22","order_lines":[{"sol_prd_fk":%d,"sol_pun_fk":%d,"sol_quantity":20},{"sol_prd_fk":%d,"sol_quantity":60},{"sol_prd_fk":%d,"sol_quantity":5,"sol_whs_own_fk":3}]}`, sensor, sensorBox, dock, dock))
	lines := a.lines("orders", order, "order_lines")
	if lines[0]["sol_whs_fk"] != 1.0 || lines[2]["sol_whs_fk"] != 3.0 {
		t.Fatal(lines)
	}
	a.do("POST", "/api/orders", fmt.Sprintf(`{"sor_name":"Wrong","sor_acc_fk":3,"order_lines":[{"sol_prd_fk":%d,"sol_quantity":1,"sol_whs_own_fk":2}]}`, dock), 422)
	a.does("book_order", "orders", order, "", 200)
	boxes := int(lines[0]["sol_id"].(float64))
	a.does("split_order", "orders", order, fmt.Sprintf(`"spl_whs_fk":3,"split_lines":[{"sll_sol_fk":%d,"sll_quantity":20}]`, boxes), 200)
	lines = a.lines("orders", order, "order_lines")
	if len(lines) != 3 || lines[0]["sol_whs_fk"] != 3.0 || lines[0]["sol_quantity"] != 20.0 {
		t.Fatal(lines)
	}
	a.does("move_order", "orders", order, `"sor_whs_fk":1`, 200)
	for _, x := range a.lines("orders", order, "order_lines") {
		if x["sol_whs_fk"] != 1.0 || x["sol_whs_own_fk"] != nil {
			t.Fatal(x)
		}
	}
	a.placesAgree()
}

// Data from the version in which an order left from one warehouse and a
// transfer arrived in one go. Order 12 left Reno in part, 13 is being picked,
// 14 is picked, and transfer 2 is on the road.
func TestUpgradeToSeveralWarehouses(t *testing.T) {
	apart(t)
	f, e := os.Open("testdata/before-places.json.gz")
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	z, e := gzip.NewReader(f)
	if e != nil {
		t.Fatal(e)
	}
	b, e := io.ReadAll(z)
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file}
	a := open(t, o)
	a.placesAgree()
	for _, p := range []string{"/orders/12", "/orders/13", "/orders/14", "/transfers/1", "/transfers/2", "/transfers/3", "/warehouses/3", "/products/9", "/reorder", "/levels", "/picks"} {
		a.get(p)
	}
	// The transfer that arrived before has nothing on the road any more.
	a.holds("transfers", 1, map[string]any{"trf_status": "Received", "trf_left": 0})
	a.holds("transfers", 2, map[string]any{"trf_status": "In transit", "trf_left": 46})
	delivery := 0
	for _, x := range a.list("deliveries") {
		if x["dlv_sor_fk"] == 12.0 {
			delivery = int(x["dlv_id"].(float64))
		}
	}
	has(t, a.get(fmt.Sprintf("/deliveries/%d", delivery)), "From Reno depot")
	if x := a.firstLine("deliveries", delivery, "delivery_lines"); x["dll_whs_fk"] != 3.0 {
		t.Fatal(x["dll_whs_fk"])
	}
	if x := a.firstLine("orders", 12, "order_lines"); x["sol_whs_fk"] != 3.0 || x["sol_remaining"] != 2.0 {
		t.Fatal(x)
	}

	// What comes back goes to Reno, and the rest leaves from there.
	invoice := a.last("invoices", "inv")
	for _, x := range a.list("invoices") {
		if x["inv_sor_fk"] == 12.0 {
			invoice = int(x["inv_id"].(float64))
		}
	}
	before := a.bin(dock, reno)
	line := a.firstLine("invoices", invoice, "invoice_lines")["ivl_id"]
	a.does("credit_invoice", "invoices", invoice, fmt.Sprintf(`"crd_date":"2026-12-23","crd_reason":"One too many","credit_lines":[{"crl_ivl_fk":%v,"crl_quantity":1,"crl_returned":1}]`, line), 200)
	if n := a.bin(dock, reno); n != before+1 {
		t.Fatal(n)
	}
	a.does("deliver_order", "orders", 12, `"dlv_date":"2026-12-23"`, 200)
	a.holds("orders", 12, map[string]any{"sor_status": "Delivered"})

	// Pick lists that were open carry on.
	busy, ready := 0, 0
	for _, x := range a.list("picks") {
		switch x["pck_sor_fk"] {
		case 13.0:
			busy = int(x["pck_id"].(float64))
		case 14.0:
			ready = int(x["pck_id"].(float64))
		}
	}
	a.does("deliver_order", "orders", 13, `"dlv_date":"2026-12-23"`, 409)
	a.does("deliver_order", "orders", 14, `"dlv_date":"2026-12-23"`, 200)
	a.holds("picks", ready, map[string]any{"pck_status": "Shipped"})
	a.does("start_pick", "picks", busy, "", 200)
	a.picks(busy, 200, `"pkl_picked":7`)
	a.does("finish_pick", "picks", busy, "", 200)
	a.does("deliver_order", "orders", 13, `"dlv_date":"2026-12-23"`, 200)
	a.holds("picks", busy, map[string]any{"pck_status": "Shipped"})
	a.holds("orders", 13, map[string]any{"sor_status": "Delivered"})

	// The transfer on the road arrives in parts.
	part := a.lines("transfers", 2, "transfer_lines")
	a.does("receive_transfer", "transfers", 2, fmt.Sprintf(`"arv_date":"2026-12-23","arrival_lines":[{"arl_tfl_fk":%v,"arl_quantity":1}]`, part[len(part)-1]["tfl_id"]), 200)
	a.does("receive_transfer", "transfers", 2, `"arv_date":"2026-12-24"`, 200)
	a.holds("transfers", 2, map[string]any{"trf_status": "Received", "trf_left": 0})
	a.placesAgree()
	a = open(t, o)
	a.placesAgree()
}
