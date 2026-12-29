package erp_test

import (
	"fmt"
	"testing"
)

// The inspection names the numbers it holds, and what is rejected and scrapped
// later are those and no others.
func TestInspectNumbers(t *testing.T) {
	a := openQuality(t)
	a.token = "check"
	inspect := func(product, more string, status int) string {
		t.Helper()
		a.perform("inspect_stock", "products", product, more, status)
		return a.newest("inspections", "ins_id")
	}
	agree := func() {
		t.Helper()
		a.token = "admin"
		a.numbersAgree()
		a.token = "check"
	}
	lot := func(name, status string, stock float64) {
		t.Helper()
		if x := a.lot(name); x["lot_status"] != status || x["lot_onhand"] != stock {
			t.Fatalf("%s is %v with %v, not %s with %v", name, x["lot_status"], x["lot_onhand"], status, stock)
		}
	}
	first, second := a.lot("TS-2601")["lot_onhand"].(float64), a.lot("TS-2609")["lot_onhand"].(float64)
	// Which batch it is has to be said, and it has to be there.
	for _, wrong := range []string{``, `,"ins_numbers":"TS-0000 x 5"`, `,"ins_numbers":"TS-2609 x 4"`, `,"ins_numbers":"TS-2609 x 5000"`, `,"ins_numbers":"GW-20410 x 5"`} {
		inspect("6", `,"ins_whs_fk":3,"ins_quantity":5`+wrong, 422)
	}
	id := inspect("6", `,"ins_whs_fk":3,"ins_quantity":5,"ins_numbers":"ts-2609"`, 200)
	if x := a.one("/api/inspections/" + id); x["ins_numbers"] != "TS-2609 x 5" {
		t.Fatal(x["ins_numbers"])
	}
	lot("TS-2609", "In inspection", second)
	lot("TS-2601", "Available", first)
	inspect("6", `,"ins_whs_fk":3,"ins_quantity":5,"ins_numbers":"TS-2609 x 5"`, 422) // it is on hold already
	reject := func(id string, units int, numbers string, status int) {
		t.Helper()
		more := fmt.Sprintf(`,"prb_quantity":%d,"prb_severity":"Major","prb_name":"Cracked"`, units)
		if numbers != "" {
			more += fmt.Sprintf(`,"prb_numbers":%q`, numbers)
		}
		a.perform("reject_inspection", "inspections", id, more, status)
	}
	reject(id, 5, "TS-2601 x 5", 422)
	reject(id, 5, "", 200)
	lot("TS-2609", "Rejected", second)
	a.perform("scrap_rejected", "inspections", id, `,"ind_scrapped":5,"ind_reason":"Cracked"`, 200)
	lot("TS-2609", "Available", second-5)
	lot("TS-2601", "Available", first)
	agree()
	a.perform("undo_scrap", "inspection_decisions", a.newest("inspection_decisions", "ind_id"), ``, 200)
	lot("TS-2609", "Rejected", second)
	lot("TS-2601", "Available", first)
	agree()
	a.perform("use_rejected", "inspections", id, `,"ind_used":5,"ind_reason":"Good enough"`, 200)
	lot("TS-2609", "Available", second)

	// Of two batches one fails. Without a word the scrap takes from that one.
	id = inspect("6", `,"ins_whs_fk":3,"ins_quantity":6,"ins_numbers":"TS-2601 x 3, TS-2609 x 3"`, 200)
	reject(id, 2, "", 422)
	reject(id, 2, "TS-2609 x 2", 200)
	a.perform("scrap_rejected", "inspections", id, `,"ind_scrapped":2,"ind_reason":"Cracked"`, 200)
	lot("TS-2609", "Available", second-2)
	lot("TS-2601", "Available", first)
	agree()

	// Serial numbers.
	id = inspect("7", `,"ins_quantity":2,"ins_numbers":"GW-20410, GW-20411"`, 200)
	lot("GW-20410", "In inspection", 1)
	reject(id, 1, "", 422)
	reject(id, 1, "GW-99999", 422)
	reject(id, 2, "GW-20410, GW-20411", 200)
	lot("GW-20410", "Rejected", 1)
	a.perform("use_rejected", "inspections", id, `,"ind_used":2,"ind_reason":"Only a scratch"`, 200)
	lot("GW-20410", "Available", 1)
	lot("GW-20411", "Available", 1)
	id = inspect("7", `,"ins_quantity":1,"ins_numbers":"GW-20410"`, 200)
	a.perform("accept_inspection", "inspections", id, ``, 200)
	lot("GW-20410", "Available", 1)

	// Nobody takes units off hold by changing the inspection or the problem.
	id = inspect("8", `,"ins_quantity":3`, 200)
	at := a.one("/api/inspections/" + id)
	for _, change := range []string{`"ins_quantity":1`, `"ins_moment":"Delivery"`, `"ins_prd_fk":6`, `"ins_whs_fk":3`} {
		a.do("PATCH", "/api/inspections/"+id, fmt.Sprintf(`{"ins_version":%v,%s}`, at["ins_version"], change), 422)
	}
	a.do("PATCH", "/api/inspections/"+id, fmt.Sprintf(`{"ins_version":%v,"ins_note":"Look at the lid"}`, at["ins_version"]), 200)
	reject(id, 3, "", 200)
	a.token = "support"
	problem := "/api/problems/" + a.newest("problems", "prb_id")
	a.do("PATCH", problem, fmt.Sprintf(`{"prb_version":%v,"prb_quantity":0}`, a.one(problem)["prb_version"]), 422)
	a.do("PATCH", problem, fmt.Sprintf(`{"prb_version":%v,"prb_why":"The box was too thin"}`, a.one(problem)["prb_version"]), 200)
}

// Two of five serial numbers went back to the supplier before the inspection was
// decided. The three that are left all fail, and are named.
func TestInspectAfterPartReturned(t *testing.T) {
	a := openQuality(t)
	a.token = "check"
	a.perform("check_product", "products", "7", `,"prd_cpl_receipt_fk":1,"prd_cpl_work_fk":null,"prd_cpl_delivery_fk":null`, 200)
	a.token = "admin"
	p := ownID(t, "pur", a.do("POST", "/api/purchases", `{"pur_name":"G","pur_sup_fk":6,"purchase_lines":[{"pul_prd_fk":7,"pul_quantity":5,"pul_price":41}]}`, 200))
	a.token = "buyer"
	a.perform("approve_purchase", "purchases", p, "", 200)
	a.token = "admin"
	line := a.one("/api/purchases/" + p)["purchase_lines"].([]any)[0].(map[string]any)["pul_id"]
	a.perform("receive_purchase", "purchases", p, fmt.Sprintf(`,"rcp_date":"2026-12-23","receipt_lines":[{"rcl_pul_fk":%v,"rcl_quantity":5,"rcl_numbers":"S1, S2, S3, S4, S5"}]`, line), 200)
	id := a.newest("inspections", "ins_id")
	r := fmt.Sprint(a.one("/api/inspections/" + id)["ins_rcp_fk"])
	line = a.one("/api/receipts/" + r)["receipt_lines"].([]any)[0].(map[string]any)["rcl_id"]
	a.perform("return_receipt", "receipts", r, fmt.Sprintf(`,"ret_date":"2026-12-23","ret_reason":"x","return_lines":[{"rtl_rcl_fk":%v,"rtl_quantity":2,"rtl_returned":2,"rtl_numbers":"S1, S2"}]`, line), 200)
	a.perform("reject_inspection", "inspections", id, `,"prb_quantity":3,"prb_numbers":"S3, S4, S5","prb_severity":"Major","prb_name":"x"`, 200)
	if n := a.one("/api/inspections/" + id)["ins_undecided"]; n != 3.0 {
		t.Fatalf("three were rejected, and %v wait for a decision", n)
	}
	// One goes back as well, which is a decision too, and the others are scrapped.
	a.perform("return_receipt", "receipts", r, fmt.Sprintf(`,"ret_date":"2026-12-23","ret_reason":"x","return_lines":[{"rtl_rcl_fk":%v,"rtl_quantity":1,"rtl_returned":1,"rtl_numbers":"S3"}]`, line), 200)
	if n := a.one("/api/inspections/" + id)["ins_undecided"]; n != 2.0 {
		t.Fatalf("one of three went back, and %v wait for a decision", n)
	}
	a.perform("scrap_rejected", "inspections", id, `,"ind_scrapped":2,"ind_numbers":"S4, S5","ind_reason":"r"`, 200)
	if x := a.one("/api/inspections/" + id); x["ins_undecided"] != 0.0 || x["ins_accepted"] != 0.0 {
		t.Fatal(x["ins_undecided"], x["ins_accepted"])
	}
	a.numbersAgree()
}

// Five of 250 are inspected, rejected and scrapped. The others can be used
// again as soon as nothing is left to decide.
func TestInspectRestOfTheBatch(t *testing.T) {
	a := openQuality(t)
	a.token = "admin"
	a.perform("inspect_stock", "products", "6", `,"ins_whs_fk":3,"ins_quantity":5,"ins_numbers":"TS-2609 x 5"`, 200)
	id := a.newest("inspections", "ins_id")
	a.perform("reject_inspection", "inspections", id, `,"prb_quantity":5,"prb_severity":"Major","prb_name":"x"`, 200)
	a.perform("scrap_rejected", "inspections", id, `,"ind_scrapped":5,"ind_reason":"r"`, 200)
	o := ownID(t, "sor", a.do("POST", "/api/orders", `{"sor_name":"s","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":6,"sol_quantity":10,"sol_price":90}]}`, 200))
	a.perform("book_order", "orders", o, "", 200)
	a.perform("release_order", "orders", o, "", 200)
	a.perform("deliver_order", "orders", o, `,"dlv_date":"2026-12-23","dlv_carrier":"UPS","dlv_tracking":"1"`, 200)
}

// While a batch is held, sales cannot promise its other units, and stock that
// was counted as on hold once is not counted twice.
func TestInspectHoldsTheBatch(t *testing.T) {
	a := openQuality(t)
	a.token = "admin"
	place := func(whs float64) (free, held float64) {
		t.Helper()
		for _, x := range a.rows("bins") {
			if x["bin_prd_fk"] == 6.0 && x["bin_whs_fk"] == whs {
				return x["bin_free"].(float64), x["bin_held"].(float64)
			}
		}
		t.Fatal("no such place")
		return
	}
	is := func(whs, free, held float64) {
		t.Helper()
		if f, h := place(whs); f != free || h != held {
			t.Fatalf("warehouse %v has %v free and %v on hold, not %v and %v", whs, f, h, free, held)
		}
	}
	main, before := place(1)
	reno, none := place(3)
	if before != 0 || none != 0 {
		t.Fatal(before, none)
	}
	at := func(whs float64) float64 {
		t.Helper()
		for _, x := range a.rows("bins") {
			if x["bin_prd_fk"] == 6.0 && x["bin_whs_fk"] == whs {
				for _, p := range a.rows("lot_places") {
					if p["lpl_bin_fk"] == x["bin_id"] && p["lpl_lot_fk"] == a.lot("TS-2609")["lot_id"] {
						return p["lpl_onhand"].(float64)
					}
				}
			}
		}
		return 0
	}
	batch, there := at(3), at(1)
	a.perform("inspect_stock", "products", "6", `,"ins_whs_fk":3,"ins_quantity":5,"ins_numbers":"TS-2609 x 5"`, 200)
	id := a.newest("inspections", "ins_id")
	is(3, reno-batch, batch)
	is(1, main-there, there)
	a.perform("reject_inspection", "inspections", id, `,"prb_quantity":5,"prb_severity":"Major","prb_name":"x"`, 200)
	is(3, reno-batch, batch)
	a.perform("scrap_rejected", "inspections", id, `,"ind_scrapped":5,"ind_reason":"r"`, 200)
	is(3, reno-5, 0)
	is(1, main, 0)
}

// More of a batch arrives, is rejected and goes back. What was there before can
// be used again, until the return is taken back.
func TestInspectReturnFreesTheBatch(t *testing.T) {
	a := openQuality(t)
	a.token = "check"
	a.perform("check_product", "products", "6", `,"prd_cpl_receipt_fk":1,"prd_cpl_work_fk":null,"prd_cpl_delivery_fk":null`, 200)
	a.token = "admin"
	before := a.lot("TS-2609")["lot_onhand"].(float64)
	is := func(status string, stock float64) {
		t.Helper()
		if x := a.lot("TS-2609"); x["lot_status"] != status || x["lot_onhand"] != stock {
			t.Fatalf("%v with %v, not %s with %v", x["lot_status"], x["lot_onhand"], status, stock)
		}
	}
	p := ownID(t, "pur", a.do("POST", "/api/purchases", `{"pur_name":"G","pur_sup_fk":6,"purchase_lines":[{"pul_prd_fk":6,"pul_quantity":15,"pul_price":41}]}`, 200))
	a.token = "buyer"
	a.perform("approve_purchase", "purchases", p, "", 200)
	a.token = "admin"
	line := a.one("/api/purchases/" + p)["purchase_lines"].([]any)[0].(map[string]any)["pul_id"]
	a.perform("receive_purchase", "purchases", p, fmt.Sprintf(`,"rcp_date":"2026-12-23","receipt_lines":[{"rcl_pul_fk":%v,"rcl_quantity":15,"rcl_numbers":"TS-2609 x 15"}]`, line), 200)
	is("In inspection", before+15)
	id := a.newest("inspections", "ins_id")
	a.perform("reject_inspection", "inspections", id, `,"prb_quantity":15,"prb_severity":"Major","prb_name":"x"`, 200)
	is("Rejected", before+15)
	r := fmt.Sprint(a.one("/api/inspections/" + id)["ins_rcp_fk"])
	line = a.one("/api/receipts/" + r)["receipt_lines"].([]any)[0].(map[string]any)["rcl_id"]
	back := func(units int) {
		t.Helper()
		a.perform("return_receipt", "receipts", r, fmt.Sprintf(`,"ret_date":"2026-12-23","ret_reason":"x","return_lines":[{"rtl_rcl_fk":%v,"rtl_quantity":%d,"rtl_returned":%d}]`, line, units, units), 200)
	}
	back(5)
	is("Rejected", before+10)
	back(10)
	is("Available", before)
	a.numbersAgree()
	a.perform("undo_return", "returns", a.newest("returns", "ret_id"), "", 200)
	is("Rejected", before+10)
	a.numbersAgree()
	a.perform("scrap_rejected", "inspections", id, `,"ind_scrapped":10,"ind_reason":"r"`, 200)
	is("Available", before)
	a.numbersAgree()
}
