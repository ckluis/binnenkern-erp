package erp_test

import (
	"fmt"
	"testing"
	"time"
)

// Steps in an order that nobody plans: only the leftovers go back, a plan
// becomes smaller than the cost, a month is closed in between, and the same
// product goes back twice. The books hold after each of them.
func TestUnusualOrdersOfWork(t *testing.T) {
	apart(t)
	a := easy(t)
	today := clock().UTC().Format(time.DateOnly)
	count := func(product int, n, price float64) {
		t.Helper()
		a.perform("count_stock", "products", fmt.Sprint(product), fmt.Sprintf(`,"cnt_whs_fk":1,"cnt_quantity":%v,"cnt_price":%v,"cnt_date":"%s","cnt_reason":"Count"`, n, price, today), 200)
	}
	codes := 0
	made := func(more, bom string) int {
		t.Helper()
		codes++
		id := a.added("products", fmt.Sprintf(`{"prd_name":"Kit","prd_code":"KIT-%d","prd_price":90,"prd_stocked":true%s}`, codes, more), "prd_id")
		a.perform("activate_bom", "boms", fmt.Sprint(a.added("boms", fmt.Sprintf(`{"bom_prd_made_fk":%d,"bom_lines":[{"bml_prd_fk":6,"bml_quantity":1}]%s}`, id, bom), "bom_id")), "", 200)
		return id
	}
	order := func(product int, n any) string {
		t.Helper()
		a.perform("make_product", "products", fmt.Sprint(product), fmt.Sprintf(`,"wor_quantity":%v,"wor_start":"%s","wor_due":"2027-02-01"`, n, today), 200)
		work := a.newest("works", "wor_id")
		a.perform("release_work", "works", work, "", 200)
		return work
	}
	issue := func(work string) {
		t.Helper()
		a.perform("issue_materials", "works", work, `,"mis_date":"`+today+`"`, 200)
	}
	finish := func(work, day string, good any, more string) string {
		t.Helper()
		a.perform("finish_work", "works", work, fmt.Sprintf(`,"out_date":"%s","out_good":%v,"out_rejected":0%s`, day, good, more), 200)
		return a.newest("outputs", "out_id")
	}
	back := func(out, more string, status int) string {
		t.Helper()
		return a.perform("undo_output", "outputs", out, more, status)
	}
	agrees := func() {
		t.Helper()
		a.stockAgrees()
		a.workAgrees()
		a.numbersAgree()
		for _, x := range a.rows("works") {
			if x["wor_status"] == "Finished" && x["wor_wip"] != 0.0 {
				t.Fatalf("order %v is finished and holds %v", x["wor_id"], x["wor_wip"])
			}
		}
		for _, x := range a.rows("products") {
			if x["prd_onhand"] == 0.0 && x["prd_worth"] != 0.0 {
				t.Fatalf("product %v is out of stock and worth %v", x["prd_id"], x["prd_worth"])
			}
		}
	}
	count(6, 500, 7)
	offcut := a.added("products", `{"prd_name":"Offcut","prd_code":"OFF-1","prd_price":1,"prd_stocked":true}`, "prd_id")
	leftovers := func(prices ...float64) string {
		text := `,"bom_leftovers":[`
		for i, p := range prices {
			if i > 0 {
				text += ","
			}
			text += fmt.Sprintf(`{"bmb_prd_fk":%d,"bmb_quantity":1,"bmb_price":%.2f}`, offcut, p)
		}
		return text + "]"
	}

	// Only the leftovers go back. The order holds their cost again, so it goes on
	// until that is written off.
	work := order(made("", leftovers(1)), 10)
	issue(work)
	out := finish(work, today, 10, "")
	back(out, `,"obk_good":0,"obk_rejected":0`, 200)
	a.says("works/"+work, "wor_status", "In progress", "wor_wip", 10)
	agrees()
	scrap := a.account(5400)
	finish(work, today, 0, `,"output_lines":[]`)
	a.says("works/"+work, "wor_status", "Finished", "wor_wip", 0)
	if got := a.account(5400) - scrap; !near(got, 10) {
		t.Fatal("written off", got)
	}
	agrees()

	// Nothing is left to make, and the cost that is still there leaves with it.
	work = order(made("", ""), 10)
	issue(work)
	finish(work, today, 6, "")
	a.perform("replan_work", "works", work, `,"wor_quantity":6,"wor_start":"`+today+`","wor_due":"2027-02-01"`, 200)
	a.perform("close_work", "works", work, "", 200)
	a.says("works/"+work, "wor_status", "Finished", "wor_wip", 0)
	agrees()

	// The same leftover is in the list twice, and the stock is worth something
	// else by then.
	work = order(made("", leftovers(1, 2)), 10)
	issue(work)
	out = finish(work, today, 10, "")
	count(offcut, 21, 50)
	count(offcut, 20, 0)
	back(out, "", 200)
	a.says(fmt.Sprintf("products/%d", offcut), "prd_onhand", 0, "prd_worth", 0)
	agrees()

	// The leftovers are worth more than what the order put in. They go back with
	// their units, and not without.
	work = order(made(`,"prd_sup_work_fk":6,"prd_fee":30`, leftovers(a.one("/api/products/6")["prd_average"].(float64)+20)), 4)
	issue(work)
	out = finish(work, today, 4, "")
	line := fmt.Sprint(a.one("/api/outputs/" + out)["output_lines"].([]any)[0].(map[string]any)["oul_id"])
	has(t, back(out, `,"obk_good":4,"output_back_lines":[{"obl_oul_fk":`+line+`,"obl_quantity":0}]`, 422), "Take their leftovers back too")
	back(out, "", 200)
	agrees()

	// A cent of rounding stops nothing.
	for _, x := range [][3]float64{{1.35, 1.5, .7}, {1.35, 1.5, .3}, {.01, 1.5, 1}} {
		work = order(made(fmt.Sprintf(`,"prd_sup_work_fk":6,"prd_fee":%v`, x[0]), fmt.Sprintf(`,"bom_overhead_unit":%v`, x[0])), 3)
		out = finish(work, today, x[1], "")
		back(out, fmt.Sprintf(`,"obk_good":%v`, x[2]), 200)
		agrees()
		back(out, "", 200)
		a.says("works/"+work, "wor_wip", 0)
		agrees()
	}

	// The buyer wrote the number of the supplier on the bill and a better price.
	// Both stay when a part goes back.
	work = order(made(`,"prd_sup_work_fk":6,"prd_fee":10`, ""), 4)
	issue(work)
	out = finish(work, today, 4, "")
	bill := a.newest("bills", "bil_id")
	x := a.one("/api/bills/" + bill)
	row := x["bill_lines"].([]any)[0].(map[string]any)
	a.do("PATCH", "/api/bills/"+bill, fmt.Sprintf(`{"bil_version":%v,"bil_reference":"INV-77","bill_lines":[{"bll_id":%v,"bll_price":8},{"bll_name":"Transport","bll_quantity":1,"bll_price":5}]}`, x["bil_version"], row["bll_id"]), 200)
	back(out, `,"obk_good":1`, 200)
	a.says("bills/"+bill, "bil_status", "Draft", "bil_reference", "INV-77", "bil_amount", 3*8+5)
	back(out, "", 200)
	a.says("bills/"+bill, "bil_status", "Cancelled")
	agrees()

	// Units of the same order, one part with an inspection that is still open. A
	// number of the other part does not count, and all of them can go back.
	kit := made(`,"prd_track":"Serial"`, "")
	work = order(kit, 6)
	issue(work)
	first := finish(work, today, 3, `,"out_numbers":"A1, A2, A3"`)
	a.perform("check_product", "products", fmt.Sprint(kit), `,"prd_cpl_work_fk":2`, 200)
	second := finish(work, today, 3, `,"out_numbers":"B1, B2, B3"`)
	has(t, back(second, `,"obk_good":2,"obk_numbers":"A1, A2"`, 422), "A1 of Kit is not here")
	back(second, `,"obk_good":1,"obk_numbers":"B2"`, 200)
	back(second, "", 200)
	a.says("outputs/"+second, "out_status", "Taken back")
	a.says("outputs/"+first, "out_net", 3)
	agrees()

	// Hours can be corrected while the order runs, whenever they were logged, and
	// not after that.
	bench := a.added("workstations", `{"wks_name":"Bench","wks_rate":60}`, "wks_id")
	work = order(made("", fmt.Sprintf(`,"bom_operations":[{"bmo_name":"Pack","bmo_wks_fk":%d,"bmo_minutes":10}]`, bench)), 10)
	step := fmt.Sprint(a.one("/api/works/" + work)["work_operations"].([]any)[0].(map[string]any)["wop_id"])
	hours := func(n int, status int) {
		t.Helper()
		a.perform("correct_work", "work_times", a.newest("work_times", "wtm_id"), fmt.Sprintf(`,"wtm_hours":%d,"wtm_good":10,"wtm_rejected":0,"wtm_final":false`, n), status)
	}
	a.perform("log_work", "works", work, `,"wtm_wop_fk":`+step+`,"wtm_date":"`+today+`","wtm_hours":1,"wtm_good":10,"wtm_rejected":0,"wtm_final":false`, 200)
	issue(work)
	hours(2, 200)
	out = finish(work, today, 10, "")
	hours(3, 409)
	agrees()
	back(out, "", 200)
	hours(3, 200)
	agrees()

	// The month of the units is closed by the time they go back. That is booked
	// today, also for the last of them.
	work = order(made("", ""), 4)
	issue(work)
	out = finish(work, "2026-12-10", 4, "")
	late := order(made("", fmt.Sprintf(`,"bom_operations":[{"bmo_name":"Pack","bmo_wks_fk":%d,"bmo_minutes":10}]`, bench)), 4)
	step = fmt.Sprint(a.one("/api/works/" + late)["work_operations"].([]any)[0].(map[string]any)["wop_id"])
	a.perform("log_work", "works", late, `,"wtm_wop_fk":`+step+`,"wtm_date":"2026-12-10","wtm_hours":1,"wtm_good":4,"wtm_rejected":0,"wtm_final":true`, 200)
	a.do("POST", "/api/periods", `{"per_end":"2026-12-12","per_name":"Checked"}`, 200)
	back(out, `,"obk_good":1`, 200)
	back(out, "", 200)
	a.says("outputs/"+out, "out_status", "Taken back", "out_undone", today)
	// Hours of that month do not stop their order from being finished.
	issue(late)
	finish(late, today, 4, "")
	agrees()
}
