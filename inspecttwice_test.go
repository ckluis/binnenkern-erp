package erp_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// The same batch arrives twice and both receipts are inspected. It can be used
// again only when neither has anything left to decide.
func TestInspectBatchTwice(t *testing.T) {
	a := openQuality(t)
	a.token = "check"
	a.perform("check_product", "products", "6", `,"prd_cpl_receipt_fk":1,"prd_cpl_work_fk":null,"prd_cpl_delivery_fk":null`, 200)
	arrives := func(units int) string {
		t.Helper()
		a.token = "admin"
		p := ownID(t, "pur", a.do("POST", "/api/purchases", fmt.Sprintf(`{"pur_name":"G","pur_sup_fk":6,"purchase_lines":[{"pul_prd_fk":6,"pul_quantity":%d,"pul_price":41}]}`, units), 200))
		a.token = "buyer"
		a.perform("approve_purchase", "purchases", p, "", 200)
		a.token = "admin"
		line := a.one("/api/purchases/" + p)["purchase_lines"].([]any)[0].(map[string]any)["pul_id"]
		a.perform("receive_purchase", "purchases", p, fmt.Sprintf(`,"rcp_date":"2026-12-23","receipt_lines":[{"rcl_pul_fk":%v,"rcl_quantity":%d,"rcl_numbers":"TS-2609 x %d"}]`, line, units, units), 200)
		return a.newest("inspections", "ins_id")
	}
	is := func(when, status string) {
		t.Helper()
		a.token = "admin"
		if x := a.lot("TS-2609")["lot_status"]; (x != "Available") != (status == "held") {
			t.Errorf("%s: %v, not %s", when, x, status)
		}
		a.numbersAgree()
	}
	reject := func(id string, units int) {
		t.Helper()
		a.perform("reject_inspection", "inspections", id, fmt.Sprintf(`,"prb_quantity":%d,"prb_severity":"Major","prb_name":"x"`, units), 200)
	}
	accept := func(id string) { t.Helper(); a.passes(id) }
	one, two := arrives(15), arrives(4)
	if one == two {
		t.Fatal("one inspection for two receipts")
	}
	accept(one)
	is("one accepted, one open", "held")
	accept(two)
	is("both accepted", "Available")

	one, two = arrives(15), arrives(4)
	reject(one, 15)
	is("one rejected, one open", "held")
	accept(two)
	is("one rejected, one accepted", "held")
	a.perform("scrap_rejected", "inspections", one, `,"ind_scrapped":15,"ind_reason":"r"`, 200)
	is("the rejected ones are gone", "Available")

	one, two = arrives(15), arrives(4)
	reject(one, 15)
	a.perform("scrap_rejected", "inspections", one, `,"ind_scrapped":15,"ind_reason":"r"`, 200)
	is("the rejected ones are gone, one open", "held")
	reject(two, 4)
	a.perform("use_rejected", "inspections", two, `,"ind_used":4,"ind_reason":"r"`, 200)
	is("everything decided", "Available")

	// The rejected ones go back to the supplier while the others wait.
	one, two = arrives(15), arrives(4)
	reject(one, 15)
	r := fmt.Sprint(a.one("/api/inspections/" + one)["ins_rcp_fk"])
	line := a.one("/api/receipts/" + r)["receipt_lines"].([]any)[0].(map[string]any)["rcl_id"]
	a.perform("return_receipt", "receipts", r, fmt.Sprintf(`,"ret_date":"2026-12-23","ret_reason":"x","return_lines":[{"rtl_rcl_fk":%v,"rtl_quantity":15,"rtl_returned":15}]`, line), 200)
	is("the rejected ones went back, one open", "held")
	accept(two)
	is("the other one is accepted", "Available")

	// Two of fifteen are rejected, and the four pass first.
	one, two = arrives(15), arrives(4)
	reject(one, 2)
	accept(two)
	is("two are still to decide, as if nothing else had come", "Available")
	a.perform("use_rejected", "inspections", one, `,"ind_used":2,"ind_reason":"r"`, 200)
	is("they can be used after all", "Available")

	// All of the first are rejected and gone, and a part of the second.
	one, two = arrives(15), arrives(4)
	reject(one, 15)
	a.perform("scrap_rejected", "inspections", one, `,"ind_scrapped":15,"ind_reason":"r"`, 200)
	is("the second is open", "held")
	reject(two, 2)
	is("two of the second are good", "Available")
	a.perform("scrap_rejected", "inspections", two, `,"ind_scrapped":2,"ind_reason":"r"`, 200)
	is("nothing is left to decide", "Available")

	// What went back before the decision comes again, and waits again.
	one, two = arrives(15), arrives(4)
	r = fmt.Sprint(a.one("/api/inspections/" + one)["ins_rcp_fk"])
	line = a.one("/api/receipts/" + r)["receipt_lines"].([]any)[0].(map[string]any)["rcl_id"]
	a.perform("return_receipt", "receipts", r, fmt.Sprintf(`,"ret_date":"2026-12-23","ret_reason":"x","return_lines":[{"rtl_rcl_fk":%v,"rtl_quantity":15,"rtl_returned":15}]`, line), 200)
	is("one went back, one open", "held")
	accept(two)
	is("the other one passed", "Available")
	a.perform("undo_return", "returns", a.newest("returns", "ret_id"), "", 200)
	is("the return is taken back", "held")
	accept(one)
	is("everything passed", "Available")
}

// passes answers every check of an inspection well, and accepts it.
func (a *suite) passes(id string) {
	a.t.Helper()
	x, lines := a.one("/api/inspections/"+id), []string{}
	for _, l := range x["inspection_lines"].([]any) {
		l := l.(map[string]any)
		if l["inl_kind"] == "Measure" {
			value := l["inl_low"]
			if value == nil {
				value = l["inl_high"]
			}
			lines = append(lines, fmt.Sprintf(`{"inl_id":%v,"inl_value":%v}`, l["inl_id"], value))
		} else {
			lines = append(lines, fmt.Sprintf(`{"inl_id":%v,"inl_answer":"Pass"}`, l["inl_id"]))
		}
	}
	a.do("PATCH", "/api/inspections/"+id, fmt.Sprintf(`{"ins_version":%v,"inspection_lines":[%s]}`, x["ins_version"], strings.Join(lines, ",")), 200)
	a.perform("accept_inspection", "inspections", id, "", 200)
}

// An old inspection that names a serial number has no hold on it any more.
func TestInspectSerialTwice(t *testing.T) {
	a := openQuality(t)
	a.token = "admin"
	is := func(number, status string) {
		t.Helper()
		if x := a.lot(number)["lot_status"]; x != status {
			t.Errorf("%s is %v, not %s", number, x, status)
		}
		a.numbersAgree()
	}
	inspect := func(numbers string, units int) string {
		t.Helper()
		a.perform("inspect_stock", "products", "7", fmt.Sprintf(`,"ins_quantity":%d,"ins_numbers":%q`, units, numbers), 200)
		return a.newest("inspections", "ins_id")
	}
	old := inspect("GW-20410, GW-20411", 2)
	a.perform("reject_inspection", "inspections", old, `,"prb_quantity":2,"prb_severity":"Major","prb_name":"x"`, 200)
	a.perform("use_rejected", "inspections", old, `,"ind_used":1,"ind_reason":"r","ind_numbers":"GW-20410"`, 200)
	is("GW-20410", "Available")
	is("GW-20411", "Rejected")
	a.passes(inspect("GW-20410", 1))
	is("GW-20410", "Available")
	is("GW-20411", "Rejected")
	a.perform("scrap_rejected", "inspections", old, `,"ind_scrapped":1,"ind_reason":"r","ind_numbers":"GW-20411"`, 200)
	is("GW-20410", "Available")
}

// A batch is finished in two parts, and the first is taken back while another
// batch of the product waits.
func TestInspectOutputTwice(t *testing.T) {
	a := openQuality(t)
	a.token = "check"
	a.perform("check_product", "products", "12", `,"prd_cpl_receipt_fk":null,"prd_cpl_work_fk":1,"prd_cpl_delivery_fk":null`, 200)
	a.token = "admin"
	today := clock().UTC().Format(time.DateOnly)
	for _, product := range []string{"13", "14", "15", "16"} {
		a.do("POST", "/api/actions/count_stock", fmt.Sprintf(`{"id":%s,"version":%v,"cnt_whs_fk":1,"cnt_quantity":40,"cnt_price":5,"cnt_date":"%s","cnt_reason":"Count"}`, product, a.one("/api/products/" + product)["prd_version"], today), 200)
	}
	a.perform("make_product", "products", "12", `,"wor_quantity":4,"wor_start":"`+today+`","wor_due":"2027-02-01"`, 200)
	work := a.newest("works", "wor_id")
	a.perform("release_work", "works", work, "", 200)
	a.perform("issue_materials", "works", work, `,"mis_date":"`+today+`"`, 200)
	a.passed(work, 4)
	finish := func(units int, batch string) (out, inspection string) {
		t.Helper()
		a.perform("finish_work", "works", work, fmt.Sprintf(`,"out_date":"%s","out_good":%d,"out_rejected":0,"out_numbers":"%s x %d"`, today, units, batch, units), 200)
		return a.newest("outputs", "out_id"), a.newest("inspections", "ins_id")
	}
	is := func(batch, status string, stock float64) {
		t.Helper()
		if x := a.lot(batch); x["lot_status"] != status || x["lot_onhand"] != stock {
			t.Errorf("%s is %v with %v, not %s with %v", batch, x["lot_status"], x["lot_onhand"], status, stock)
		}
		a.numbersAgree()
	}
	first, _ := finish(2, "CB-L")
	_, second := finish(1, "CB-L")
	finish(1, "CB-M")
	a.passes(second)
	is("CB-L", "In inspection", 3)
	a.perform("undo_output", "outputs", first, "", 200)
	is("CB-L", "Available", 1)
	is("CB-M", "In inspection", 1)
}

// A serial number is taken back and finished again. The rest of its first
// output goes back too, and that does not decide about it.
func TestInspectSerialFinishedTwice(t *testing.T) {
	a := openQuality(t)
	a.token = "admin"
	part, whole := a.thing("Valve", "Batch"), a.thing("Pump", "Serial")
	a.takes(part, 20, 5, "V-1")
	a.perform("check_product", "products", fmt.Sprint(whole), `,"prd_cpl_receipt_fk":null,"prd_cpl_work_fk":1,"prd_cpl_delivery_fk":null`, 200)
	work := a.making(whole, part, 5)
	a.finishes(work, 2, "P-1, P-2")
	first := a.last("outputs", "out")
	a.does("undo_output", "outputs", first, `"obk_good":1,"obk_numbers":"P-1"`, 200)
	a.finishes(work, 1, "P-1")
	a.does("undo_output", "outputs", first, `"obk_good":1,"obk_numbers":"P-2"`, 200)
	a.is("finished again", a.state("P-1"), "In inspection")
	a.is("gone", a.lot("P-2")["lot_onhand"], 0.0)
	a.numbersAgree()
	a.passes(a.newest("inspections", "ins_id"))
	a.is("passed", a.state("P-1"), "Available")
}
