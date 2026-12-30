package erp_test

import (
	"fmt"
	"html"
	"os"
	"regexp"
	"strings"
	"testing"
)

// receiveChecked buys goods, receives them with these numbers and returns the
// receipt, its line and the inspection.
func (a *suite) receiveChecked(prd, units int, numbers string) (receipt string, line any, inspection string) {
	a.t.Helper()
	a.token = "check"
	a.perform("check_product", "products", fmt.Sprint(prd), `,"prd_cpl_receipt_fk":1,"prd_cpl_work_fk":null,"prd_cpl_delivery_fk":null`, 200)
	a.token = "admin"
	p := ownID(a.t, "pur", a.do("POST", "/api/purchases", fmt.Sprintf(`{"pur_name":"G","pur_sup_fk":6,"purchase_lines":[{"pul_prd_fk":%d,"pul_quantity":%d,"pul_price":41}]}`, prd, units), 200))
	a.token = "buyer"
	a.perform("approve_purchase", "purchases", p, "", 200)
	a.token = "admin"
	l := a.one("/api/purchases/" + p)["purchase_lines"].([]any)[0].(map[string]any)["pul_id"]
	a.perform("receive_purchase", "purchases", p, fmt.Sprintf(`,"rcp_date":"2026-12-23","receipt_lines":[{"rcl_pul_fk":%v,"rcl_quantity":%d,"rcl_numbers":%q}]`, l, units, numbers), 200)
	receipt = a.newest("receipts", "rcp_id")
	line = a.one("/api/receipts/" + receipt)["receipt_lines"].([]any)[0].(map[string]any)["rcl_id"]
	return receipt, line, a.newest("inspections", "ins_id")
}
func (a *suite) partGoesBack(receipt string, line any, units int, numbers string) {
	a.t.Helper()
	more := ""
	if numbers != "" {
		more = fmt.Sprintf(`,"rtl_numbers":%q`, numbers)
	}
	a.perform("return_receipt", "receipts", receipt, fmt.Sprintf(`,"ret_date":"2026-12-23","ret_reason":"x","return_lines":[{"rtl_rcl_fk":%v,"rtl_quantity":%d,"rtl_returned":%d%s}]`, line, units, units, more), 200)
}

// ZZ-1 is rejected. The good ZZ-2 goes back. ZZ-1 must stay rejected.
func TestHeldRejectedSerialStaysRejected(t *testing.T) {
	a := openQuality(t)
	r, l, id := a.receiveChecked(7, 3, "ZZ-1, ZZ-2, ZZ-3")
	a.perform("reject_inspection", "inspections", id, `,"prb_quantity":1,"prb_numbers":"ZZ-1","prb_severity":"Major","prb_name":"x"`, 200)
	a.partGoesBack(r, l, 1, "ZZ-2")
	if x := a.lot("ZZ-1"); x["lot_status"] != "Rejected" {
		t.Errorf("the rejected ZZ-1 is %v", x["lot_status"])
		o := ownID(t, "sor", a.do("POST", "/api/orders", `{"sor_name":"s","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":7,"sol_quantity":1,"sol_price":90}]}`, 200))
		a.perform("book_order", "orders", o, "", 200)
		a.perform("release_order", "orders", o, "", 200)
		s := a.one("/api/orders/" + o)["order_lines"].([]any)[0].(map[string]any)["sol_id"]
		a.perform("deliver_order", "orders", o, fmt.Sprintf(`,"dlv_date":"2026-12-23","dlv_carrier":"UPS","dlv_tracking":"1","delivery_lines":[{"dll_sol_fk":%v,"dll_quantity":1,"dll_numbers":"ZZ-1"}]`, s), 200)
		t.Error("and a customer received it")
	}
}

// Taking a return back leaves everything as it was before the return.
func TestHeldUndoReturnOfPart(t *testing.T) {
	a := openQuality(t)
	r, l, id := a.receiveChecked(6, 15, "TS-2609 x 15")
	a.perform("reject_inspection", "inspections", id, `,"prb_quantity":4,"prb_severity":"Major","prb_name":"x"`, 200)
	status, free := a.lot("TS-2609")["lot_status"], a.one("/api/products/6")["prd_free"]
	a.partGoesBack(r, l, 4, "")
	a.perform("undo_return", "returns", a.newest("returns", "ret_id"), "", 200)
	if s, f := a.lot("TS-2609")["lot_status"], a.one("/api/products/6")["prd_free"]; s != status || f != free {
		t.Errorf("%v with %v free, was %v with %v free", s, f, status, free)
	}
}

// The product has as much free as its warehouses together.
func TestHeldFreeOfTheProduct(t *testing.T) {
	a := openQuality(t)
	a.token = "admin"
	o := ownID(t, "sor", a.do("POST", "/api/orders", `{"sor_name":"s","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":6,"sol_quantity":160,"sol_price":90}]}`, 200))
	a.perform("book_order", "orders", o, "", 200)
	a.perform("release_order", "orders", o, "", 200)
	a.perform("reserve_order", "orders", o, "", 200)
	a.perform("inspect_stock", "products", "6", `,"ins_whs_fk":1,"ins_quantity":5,"ins_numbers":"TS-2609 x 5"`, 200)
	sum, all := 0.0, []string{}
	for _, b := range a.rows("bins") {
		if b["bin_prd_fk"] == 6.0 {
			sum += b["bin_free"].(float64)
			all = append(all, fmt.Sprint(b["bin_free"]))
		}
	}
	if f := a.one("/api/products/6")["prd_free"]; f != sum {
		t.Errorf("the product has %v free, its warehouses %v (%s)", f, sum, strings.Join(all, " + "))
	}
}

// Everything that arrived goes back before it was inspected.
func TestHeldAllBackBeforeInspection(t *testing.T) {
	a := openQuality(t)
	a.token = "admin"
	free := a.one("/api/products/6")["prd_free"]
	r, l, _ := a.receiveChecked(6, 15, "TS-2609 x 15")
	a.partGoesBack(r, l, 15, "")
	if f := a.one("/api/products/6")["prd_free"]; f != free {
		t.Errorf("%v free, was %v; the batch is %v", f, free, a.lot("TS-2609")["lot_status"])
	}
}

// A batch that is being inspected or was rejected stays in its warehouse. What
// was on its way already still arrives.
func TestHeldStaysInItsWarehouse(t *testing.T) {
	a := openQuality(t)
	a.token = "admin"
	a.takes(6, 8, 5, "OT-1 x 8")
	transfer := func(units int, numbers string) string {
		t.Helper()
		if numbers != "" {
			numbers = fmt.Sprintf(`,"tfl_numbers":%q`, numbers)
		}
		return ownID(t, "trf", a.do("POST", "/api/transfers", fmt.Sprintf(`{"trf_name":"M","trf_whs_from_fk":1,"trf_whs_to_fk":3,"trf_date":"2026-12-23","transfer_lines":[{"tfl_prd_fk":6,"tfl_quantity":%d%s}]}`, units, numbers), 200))
	}
	sent := transfer(4, "TS-2609 x 4")
	a.perform("send_transfer", "transfers", sent, `,"trf_date":"2026-12-23"`, 200)
	back := transfer(3, "TS-2609 x 3")
	a.perform("send_transfer", "transfers", back, `,"trf_date":"2026-12-23"`, 200)
	a.perform("inspect_stock", "products", "6", `,"ins_whs_fk":1,"ins_quantity":5,"ins_numbers":"TS-2609 x 5"`, 200)
	id := a.newest("inspections", "ins_id")
	named, other := transfer(2, "TS-2609 x 2"), transfer(8, "")
	has(t, a.perform("move_transfer", "transfers", named, `,"trf_date":"2026-12-23"`, 422), "stays here until somebody decides")
	has(t, a.perform("send_transfer", "transfers", named, `,"trf_date":"2026-12-23"`, 422), "stays here until somebody decides")
	has(t, a.perform("send_transfer", "transfers", transfer(9, ""), `,"trf_date":"2026-12-23"`, 422), "only 8 of")
	a.perform("move_transfer", "transfers", other, `,"trf_date":"2026-12-23"`, 200)
	a.perform("receive_transfer", "transfers", sent, `,"arv_date":"2026-12-23"`, 200)
	a.perform("return_transfer", "transfers", back, `,"arv_date":"2026-12-23"`, 200)
	a.numbersAgree()
	a.perform("reject_inspection", "inspections", id, `,"prb_quantity":5,"prb_severity":"Major","prb_name":"x"`, 200)
	has(t, a.perform("move_transfer", "transfers", named, `,"trf_date":"2026-12-23"`, 422), "stays here until somebody decides")
	a.perform("scrap_rejected", "inspections", id, `,"ind_scrapped":5,"ind_reason":"r"`, 200)
	a.perform("move_transfer", "transfers", named, `,"trf_date":"2026-12-23"`, 200)
	a.numbersAgree()
}

// Goods were reserved, and then their batch was put on hold. The pick list asks
// for what can be used, and a delivery of everything is refused.
func TestHeldIsNotPicked(t *testing.T) {
	a := openQuality(t)
	a.token = "admin"
	a.takes(6, 8, 5, "OT-1 x 8")
	order := func(units int) string {
		t.Helper()
		o := ownID(t, "sor", a.do("POST", "/api/orders", fmt.Sprintf(`{"sor_name":"s","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":6,"sol_quantity":%d,"sol_price":90},{"sol_prd_fk":6,"sol_quantity":5,"sol_price":90}]}`, units), 200))
		a.perform("book_order", "orders", o, "", 200)
		a.perform("release_order", "orders", o, "", 200)
		return o
	}
	o := order(20)
	a.perform("reserve_order", "orders", o, "", 200)
	a.perform("inspect_stock", "products", "6", `,"ins_whs_fk":1,"ins_quantity":5,"ins_numbers":"TS-2609 x 5"`, 200)
	id, usable := a.newest("inspections", "ins_id"), 0.0
	for _, b := range a.rows("bins") {
		if b["bin_prd_fk"] == 6.0 && b["bin_whs_fk"] == 1.0 {
			usable = b["bin_usable"].(float64)
		}
	}
	if usable != 8 {
		t.Fatal("usable", usable)
	}
	a.perform("pick_order", "orders", o, "", 200)
	pick := a.newest("picks", "pck_id")
	x := a.one("/api/picks/" + pick)
	if x["pck_asked"] != usable || len(x["pick_lines"].([]any)) != 1 {
		t.Fatal("the list asks for", x["pck_asked"], x["pick_lines"])
	}
	a.perform("cancel_pick", "picks", pick, "", 200)
	line := a.one("/api/orders/" + o)["order_lines"].([]any)[0].(map[string]any)["sol_id"]
	const how = `,"dlv_date":"2026-12-23","dlv_carrier":"UPS","dlv_tracking":"1"`
	has(t, a.perform("deliver_order", "orders", o, how, 422), "are on hold or expired")
	a.perform("deliver_order", "orders", o, how+fmt.Sprintf(`,"delivery_lines":[{"dll_sol_fk":%v,"dll_quantity":8}]`, line), 200)
	a.numbersAgree()
	has(t, a.perform("pick_order", "orders", o, "", 422), "free to use where it leaves from")
	a.perform("accept_inspection", "inspections", id, "", 200)
	a.perform("pick_order", "orders", o, "", 200)
	if n := a.one("/api/picks/" + a.newest("picks", "pck_id"))["pck_asked"]; n != 17.0 {
		t.Fatal("after the inspection the list asks for", n)
	}
}

// pickedInReno orders sensors from Reno, picks them all and finishes the list.
func (a *suite) pickedInReno(units int, numbers string) (order, pick string) {
	a.t.Helper()
	order = ownID(a.t, "sor", a.do("POST", "/api/orders", fmt.Sprintf(`{"sor_name":"s","sor_acc_fk":1,"sor_whs_fk":3,"order_lines":[{"sol_prd_fk":6,"sol_quantity":%d,"sol_price":90}]}`, units), 200))
	for _, x := range []string{"book_order", "release_order", "pick_order"} {
		a.perform(x, "orders", order, "", 200)
	}
	pick = a.newest("picks", "pck_id")
	p := a.one("/api/picks/" + pick)
	if numbers != "" {
		numbers = fmt.Sprintf(`,"pkl_numbers":%q`, numbers)
	}
	a.do("PATCH", "/api/picks/"+pick, fmt.Sprintf(`{"pck_version":%v,"pick_lines":[{"pkl_id":%v,"pkl_picked":%d%s}]}`, p["pck_version"], p["pick_lines"].([]any)[0].(map[string]any)["pkl_id"], units, numbers), 200)
	a.perform("finish_pick", "picks", pick, "", 200)
	return order, pick
}
func (a *suite) inspectInReno() {
	a.t.Helper()
	a.perform("inspect_stock", "products", "6", `,"ins_whs_fk":3,"ins_quantity":5,"ins_numbers":"TS-2609 x 5"`, 200)
}

const handOver = `,"dlv_date":"2026-12-23","dlv_carrier":"UPS","dlv_tracking":"1"`

// 120 are in the box. Then 40 of them are put on hold. The delivery may not
// say that 100 left and close the pick list.
func TestHeldPickedAndThenHeld(t *testing.T) {
	a := openQuality(t)
	a.token = "admin"
	order, pick := a.pickedInReno(120, "")
	a.inspectInReno()
	a.perform("deliver_order", "orders", order, handOver, 422)
	if x := a.one("/api/picks/" + pick)["pck_status"]; x != "Picked" {
		t.Error("the pick list is", x)
	}
}

// Only the good batch was picked. The other one is recalled while it is
// being inspected, which counts 5 units twice.
func TestHeldGoodPickCanLeave(t *testing.T) {
	a := openQuality(t)
	a.token = "admin"
	order, _ := a.pickedInReno(100, "TS-2601 x 100")
	a.inspectInReno()
	a.perform("recall_lot", "lots", fmt.Sprint(a.lot("TS-2609")["lot_id"]), `,"rca_name":"n","rca_reason":"r","rca_text":"t","rca_through":false`, 200)
	for _, b := range a.rows("bins") {
		if b["bin_prd_fk"] == 6.0 && b["bin_whs_fk"] == 3.0 && b["bin_usable"] != 100.0 {
			t.Error("100 good units are there, and usable says", b["bin_usable"])
		}
	}
	a.perform("deliver_order", "orders", order, handOver, 200)
}

// The form of a delivery starts with the numbers that were picked. Without
// them it would write down the batch that expires first instead.
func TestDeliveryKeepsPickedNumbers(t *testing.T) {
	a := openQuality(t)
	a.token = "admin"
	order, _ := a.pickedInReno(20, "TS-2609 x 20")
	page := a.do("GET", "/app/orders/"+order, "", 200)
	if !regexp.MustCompile(`name="delivery_lines\[0\]\[dll_numbers\]"[^>]*value="TS-2609 x 20"`).MatchString(page) {
		t.Error("the form forgot what was picked")
	}
}

// The rule about quiet buttons stood in the component three times, and only
// the last one counted.
func TestOneRuleForQuietButtons(t *testing.T) {
	text, e := os.ReadFile("app/components/document-actions.html")
	if e != nil {
		t.Fatal(e)
	}
	if n := strings.Count(string(text), "$quiet := or"); n != 1 {
		t.Errorf("there are %d rules for quiet buttons", n)
	}
}

// What a supplier used counts as it is, also when it was called back since.
// The form asks for it that way, so it does not warn about the true batch.
func TestSupplierUsedACalledBackBatch(t *testing.T) {
	a := openQuality(t)
	a.token = "admin"
	today := clock().UTC().Format("2006-01-02")
	sheet, coated := a.thing("Sheet", "Batch"), a.thing("Coated", "Batch")
	a.takes(sheet, 20, 5, "V-1")
	a.do("PATCH", fmt.Sprintf("/api/products/%d", coated), fmt.Sprintf(`{"prd_version":%v,"prd_sup_work_fk":6,"prd_fee":10}`, a.row("products", coated)["prd_version"]), 200)
	bom := a.add("boms", fmt.Sprintf(`{"bom_prd_made_fk":%d,"bom_lines":[{"bml_prd_fk":%d,"bml_quantity":2}]}`, coated, sheet))
	a.does("activate_bom", "boms", bom, "", 200)
	a.add("warehouses", `{"whs_name":"With the painter","whs_sup_fk":6}`)
	a.does("make_product", "products", coated, fmt.Sprintf(`"wor_quantity":6,"wor_start":"%s","wor_due":"2027-02-01"`, today), 200)
	work := a.last("works", "wor")
	a.does("release_work", "works", work, "", 200)
	a.does("send_materials", "works", work, fmt.Sprintf(`"trf_date":"%s"`, today), 200)
	a.recallsAll("V-1")
	page := html.UnescapeString(a.get(fmt.Sprintf("/works/%d", work)))
	box := regexp.MustCompile(`<[^>]*data-with="mov_wor_fk:` + fmt.Sprint(work) + `"[^>]*>`).FindString(page)
	place := regexp.MustCompile(`data-place="(\d+)"`).FindStringSubmatch(box)
	if place == nil {
		t.Fatalf("the form does not say which work order used it: %q", box)
	}
	ask := fmt.Sprintf("/api/numbers/numbers?item=%d&place=%s&quantity=4&way=out", sheet, place[1])
	if said := fmt.Sprint(a.do("GET", ask, "", 200)); !strings.Contains(said, "on hold") {
		t.Error("the batch is not on hold for others:", said)
	}
	if said := fmt.Sprint(a.do("GET", ask+fmt.Sprintf("&with=mov_wor_fk:%d", work), "", 200)); strings.Contains(said, "on hold") || !strings.Contains(said, "V-1 x 4") {
		t.Error("the form warns about what the supplier used:", said)
	}
}
