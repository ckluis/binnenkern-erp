package erp_test

import (
	"fmt"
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
