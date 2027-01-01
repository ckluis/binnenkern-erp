package erp_test

import (
	"fmt"
	"strings"
	"testing"
)

// An inspection of stock that was started by mistake can be cancelled. Its units
// and the rest of their batch come off hold, and nothing is decided or booked.
func TestInspectStockCancelled(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	free := func() (out [3]float64) {
		t.Helper()
		for _, x := range a.rows("bins") {
			if x["bin_prd_fk"] == 6.0 {
				out[0] += x["bin_free"].(float64)
				out[1] += x["bin_held"].(float64)
				out[2] += x["bin_onhand"].(float64)
			}
		}
		return
	}
	before, stock := free(), a.account(1200)
	if before[1] != 0 {
		t.Fatal(before)
	}
	a.token = "check"
	a.perform("inspect_stock", "products", "6", `,"ins_whs_fk":3,"ins_quantity":5,"ins_numbers":"TS-2609 x 5"`, 200)
	id := a.newest("inspections", "ins_id")
	a.token = "admin"
	if free()[1] == 0 || a.lot("TS-2609")["lot_status"] != "In inspection" {
		t.Fatal("nothing is on hold: ", free())
	}
	a.token = "ops"
	a.perform("cancel_inspection", "inspections", id, "", 403)
	a.token = "check"
	has(t, a.get("/inspections/"+id), "/api/actions/cancel_inspection")
	a.perform("cancel_inspection", "inspections", id, "", 200)
	page := a.get("/inspections/" + id)
	has(t, page, "Cancelled", "Nothing was decided about these units.")
	lacks(t, page, "/api/actions/cancel_inspection", "Still to decide", "/api/actions/use_rejected")
	a.token = "admin"
	if x := a.one("/api/inspections/" + id); x["ins_status"] != "Cancelled" || x["ins_done"] == nil || x["ins_undecided"] != 0.0 || x["ins_waiting"] != 0.0 {
		t.Fatal(x)
	}
	if free() != before || a.account(1200) != stock || a.lot("TS-2609")["lot_status"] != "Available" {
		t.Fatal(free(), before, a.lot("TS-2609")["lot_status"])
	}
	a.numbersAgree()
	// It is over, and what somebody decided on stays decided.
	for _, name := range []string{"cancel_inspection", "accept_inspection"} {
		a.perform(name, "inspections", id, "", 409)
	}
	a.perform("inspect_stock", "products", "6", `,"ins_whs_fk":3,"ins_quantity":5,"ins_numbers":"TS-2609 x 5"`, 200)
	id = a.newest("inspections", "ins_id")
	a.perform("inspect_stock", "products", "6", `,"ins_whs_fk":3,"ins_quantity":5,"ins_numbers":"TS-2609 x 5"`, 422)
	a.perform("accept_inspection", "inspections", id, "", 200)
	a.perform("cancel_inspection", "inspections", id, "", 409)

	// A failed check is a reason to decide, so it is no way around that. The same
	// goes for who may not start one.
	a.perform("inspect_stock", "products", "8", `,"ins_quantity":1,"ins_cpl_fk":4`, 200)
	id = a.newest("inspections", "ins_id")
	answer := func(how string, value int) {
		t.Helper()
		x, lines := a.one("/api/inspections/"+id), []string{}
		for _, l := range x["inspection_lines"].([]any) {
			l := l.(map[string]any)
			if l["inl_kind"] == "Measure" {
				lines = append(lines, fmt.Sprintf(`{"inl_id":%v,"inl_value":%d}`, l["inl_id"], value))
			} else {
				lines = append(lines, fmt.Sprintf(`{"inl_id":%v,"inl_answer":%q}`, l["inl_id"], how))
			}
		}
		a.do("PATCH", "/api/inspections/"+id, fmt.Sprintf(`{"ins_version":%v,"inspection_lines":[%s]}`, x["ins_version"], strings.Join(lines, ",")), 200)
	}
	answer("Fail", 1)
	lacks(t, a.get("/inspections/"+id), "/api/actions/cancel_inspection")
	has(t, a.perform("cancel_inspection", "inspections", id, "", 409), "without a failed check")
	answer("Pass", 80)
	a.token = "ops"
	lacks(t, a.get("/inspections/"+id), "/api/actions/cancel_inspection")
	a.perform("cancel_inspection", "inspections", id, "", 403)
	a.token = "check"
	a.perform("cancel_inspection", "inspections", id, "", 200)
}
