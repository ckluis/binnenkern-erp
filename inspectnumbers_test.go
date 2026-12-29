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
	lot("TS-2609", "Rejected", second-5)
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
