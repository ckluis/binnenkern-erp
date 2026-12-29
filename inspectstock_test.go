package erp_test

import (
	"fmt"
	"strings"
	"testing"
)

// Goods that are in stock already go on hold for an inspection, and come back or
// are thrown away after it.
func TestInspectStock(t *testing.T) {
	apart(t)
	a := openQuality(t)
	as := func(token string) { a.token = token }
	bin := func(name string) float64 {
		for _, x := range a.rows("bins") {
			if x["bin_id"] == 4.0 {
				return x[name].(float64)
			}
		}
		t.Fatal("no tablets")
		return 0
	}
	answer := func(id, how string, battery int) {
		t.Helper()
		x := a.one("/api/inspections/" + id)
		var lines []string
		for _, l := range x["inspection_lines"].([]any) {
			l := l.(map[string]any)
			value := fmt.Sprintf(`"inl_answer":%q`, how)
			if l["inl_kind"] == "Measure" {
				value = fmt.Sprintf(`"inl_value":%d`, battery)
			}
			lines = append(lines, fmt.Sprintf(`{"inl_id":%v,%s}`, l["inl_id"], value))
		}
		a.do("PATCH", "/api/inspections/"+id, fmt.Sprintf(`{"ins_version":%v,"inspection_lines":[%s]}`, x["ins_version"], strings.Join(lines, ",")), 200)
	}
	as("admin")
	free, stock, scrap := bin("bin_free"), a.account(1200), a.account(5400)
	if free < 3 {
		t.Fatal(free)
	}
	inspect := func(units float64, status int) {
		t.Helper()
		a.perform("inspect_stock", "products", "8", fmt.Sprintf(`,"ins_quantity":%v,"ins_cpl_fk":4`, units), status)
	}

	// Sales does not decide on this, and nobody inspects what is not there.
	as("ops")
	inspect(1, 403)
	as("check")
	inspect(0, 422)
	inspect(-1, 422)
	inspect(free+1, 422)
	inspect(free, 200)
	id := a.newest("inspections", "ins_id")
	x := a.one("/api/inspections/" + id)
	if x["ins_moment"] != "Stock" || x["ins_status"] != "Open" || x["ins_sample"] != 3.0 || x["ins_month"] != "2026-12-01" {
		t.Fatal(x)
	}
	has(t, a.get("/inspections/"+id), "Already in stock", "Look at 3 of the", "Failed the last time", "Good the last time", "Before: ", "Yes to the rest")
	as("admin")
	if bin("bin_free") != 0 || bin("bin_checking") != free {
		t.Fatal(bin("bin_free"), bin("bin_checking"))
	}
	a.numbersAgree()

	// Everything is fine, so all of it comes back. The accounts do not change.
	as("check")
	answer(id, "Pass", 80)
	a.perform("accept_inspection", "inspections", id, "", 200)
	as("admin")
	if bin("bin_free") != free || a.account(1200) != stock {
		t.Fatal(bin("bin_free"), a.account(1200), stock)
	}

	// Two of three are broken. One of them is thrown away and one is used.
	as("check")
	inspect(3, 200)
	id = a.newest("inspections", "ins_id")
	has(t, a.get("/inspections/"+id), "Look at every unit", "Failed 1 of the last 2 times", "Good the last 2 times", "Before: 80 · ")
	answer(id, "Fail", 20)
	a.perform("accept_inspection", "inspections", id, "", 409)
	a.perform("reject_inspection", "inspections", id, `,"prb_quantity":2,"prb_severity":"Major","prb_name":"Fell from the shelf"`, 200)
	a.perform("scrap_rejected", "inspections", id, `,"ind_scrapped":1,"ind_reason":"Broken"`, 200)
	a.perform("use_rejected", "inspections", id, `,"ind_used":1,"ind_reason":"Only the box"`, 200)
	has(t, a.get("/quality"), "Checks that failed most", "Screen has no cracks", "2 times")
	as("admin")
	if bin("bin_free") != free-1 || bin("bin_held") != 0 {
		t.Fatal(bin("bin_free"), bin("bin_held"))
	}
	if lost := stock - a.account(1200); lost <= 0 || a.account(5400)-scrap-lost > .001 || scrap+lost-a.account(5400) > .001 {
		t.Fatal(lost, a.account(5400)-scrap)
	}
	a.numbersAgree()
}

// A problem is worked on step by step, and tells what came before it.
func TestProblemStepByStep(t *testing.T) {
	a := openQuality(t)
	a.token = "check"
	has(t, a.get("/problems/4"), "Seen before with this product", "Boards without a signal", "The bench now cuts the power", "Not known yet.")
	x := a.one("/api/problems/4")
	a.do("PATCH", "/api/problems/4", fmt.Sprintf(`{"prb_version":%v,"prb_first":"Lids are checked by hand","prb_cause":"Material","prb_why":"The sheet is too thin"}`, x["prb_version"]), 200)
	has(t, a.get("/problems/4"), "Lids are checked by hand", "Material", "The sheet is too thin")
	has(t, a.get("/problems?mode=board"), `data-ask="take_problem reopen_problem"`, "Nobody has taken", "A lid does not close")
	// Closing suggests what is written, and a closed problem stays as it is.
	a.perform("take_problem", "problems", "4", "", 200)
	page := a.get("/problems/4")
	i := strings.Index(page, `action="/api/actions/close_problem"`)
	if i < 0 {
		t.Fatal("no form to close it")
	}
	has(t, page[i:], "The sheet is too thin")
	a.perform("close_problem", "problems", "4", `,"prb_cause":"Material","prb_why":"The sheet is too thin","prb_action":"Thicker sheet"`, 200)
	x = a.one("/api/problems/4")
	a.do("PATCH", "/api/problems/4", fmt.Sprintf(`{"prb_version":%v,"prb_why":"Something else"}`, x["prb_version"]), 422)
	if page = a.get("/problems/4"); strings.Contains(page, `data-label="Cause"`) {
		t.Fatal("a closed problem can be changed on its page")
	}
}
