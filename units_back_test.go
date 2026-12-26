package erp_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// Units go back in ways that touch their bill, their numbers, their inspection
// or a month that is closed.
func TestUnitsGoBackWithWhatCameWithThem(t *testing.T) {
	apart(t)
	a := easy(t)
	today := clock().UTC().Format(time.DateOnly)
	a.perform("count_stock", "products", "6", `,"cnt_whs_fk":1,"cnt_quantity":500,"cnt_price":7,"cnt_date":"`+today+`","cnt_reason":"Count"`, 200)
	codes := 0
	made := func(more, bom string) int {
		t.Helper()
		codes++
		id := a.added("products", fmt.Sprintf(`{"prd_name":"Kit","prd_code":"KIT-%d","prd_price":90,"prd_stocked":true%s}`, codes, more), "prd_id")
		a.perform("activate_bom", "boms", fmt.Sprint(a.added("boms", fmt.Sprintf(`{"bom_prd_made_fk":%d,"bom_lines":[{"bml_prd_fk":6,"bml_quantity":1}]%s}`, id, bom), "bom_id")), "", 200)
		return id
	}
	order := func(product, n int) string {
		t.Helper()
		a.perform("make_product", "products", fmt.Sprint(product), fmt.Sprintf(`,"wor_quantity":%d,"wor_start":"%s","wor_due":"2027-02-01"`, n, today), 200)
		work := a.newest("works", "wor_id")
		a.perform("release_work", "works", work, "", 200)
		return work
	}
	finish := func(work, day string, good int, more string) string {
		t.Helper()
		a.perform("finish_work", "works", work, fmt.Sprintf(`,"out_date":"%s","out_good":%d,"out_rejected":0%s`, day, good, more), 200)
		return a.newest("outputs", "out_id")
	}
	back := func(out, more string, status int) string {
		t.Helper()
		return a.perform("undo_output", "outputs", out, more, status)
	}
	issue := func(work string) {
		t.Helper()
		a.perform("issue_materials", "works", work, `,"mis_date":"`+today+`"`, 200)
	}
	agrees := func() {
		t.Helper()
		a.stockAgrees()
		a.workAgrees()
		a.numbersAgree()
	}

	// The draft bill asks for the units that are left. Once somebody cancelled or
	// voided it, or made other lines of it, a new one does.
	outside := made(`,"prd_sup_work_fk":6,"prd_fee":10`, "")
	start := func() (out, bill string) {
		t.Helper()
		work := order(outside, 4)
		issue(work)
		return finish(work, today, 4, ""), a.newest("bills", "bil_id")
	}
	edit := func(bill, lines string) {
		t.Helper()
		x := a.one("/api/bills/" + bill)
		row := x["bill_lines"].([]any)[0].(map[string]any)
		a.do("PATCH", "/api/bills/"+bill, fmt.Sprintf(`{"bil_version":%v,"bill_lines":[{"bll_id":%v,%s]}`, x["bil_version"], row["bll_id"], lines), 200)
	}
	for _, change := range []func(string){
		func(bill string) { a.perform("cancel_bill", "bills", bill, "", 200) },
		func(bill string) {
			a.perform("post_bill", "bills", bill, "", 200)
			a.perform("void_bill", "bills", bill, "", 200)
		},
		func(bill string) { edit(bill, `"bll_quantity":1,"bll_price":38}`) },
		func(bill string) {
			edit(bill, `"bll_quantity":2},{"bll_name":"Second part","bll_quantity":2,"bll_price":12}`)
		},
	} {
		before := a.account(2050)
		out, bill := start()
		change(bill)
		back(out, `,"obk_good":1`, 200)
		next := a.newest("bills", "bil_id")
		if next == bill {
			t.Fatal("no new bill")
		}
		if s := a.one("/api/bills/" + bill)["bil_status"]; s != "Cancelled" && s != "Void" {
			t.Fatal(s)
		}
		a.says("bills/"+next, "bil_status", "Draft", "bil_amount", 30)
		back(out, `,"obk_good":1`, 200)
		a.says("bills/"+next, "bil_status", "Draft", "bil_amount", 20)
		back(out, "", 200)
		a.says("bills/"+next, "bil_status", "Cancelled")
		if got := a.account(2050); !near(got, before) {
			t.Fatal(got, before)
		}
		agrees()
	}
	// Rejected units cost the supplier nothing, so the bill stays as it was.
	work := order(outside, 4)
	issue(work)
	a.perform("finish_work", "works", work, `,"out_date":"`+today+`","out_good":2,"out_rejected":2`, 200)
	out, bill := a.newest("outputs", "out_id"), a.newest("bills", "bil_id")
	edit(bill, `"bll_quantity":3}`)
	back(out, `,"obk_good":0,"obk_rejected":1`, 200)
	a.says("bills/"+bill, "bil_status", "Draft", "bil_amount", 30)

	// A leftover has numbers of its own.
	offcut := a.added("products", `{"prd_name":"Offcut","prd_code":"OFF-1","prd_price":1,"prd_stocked":true,"prd_track":"Batch"}`, "prd_id")
	work = order(made(`,"prd_track":"Batch"`, fmt.Sprintf(`,"bom_leftovers":[{"bmb_prd_fk":%d,"bmb_quantity":1,"bmb_price":1}]`, offcut)), 4)
	issue(work)
	line := a.one("/api/works/" + work)["work_leftovers"].([]any)[0].(map[string]any)["wol_id"]
	out = finish(work, today, 4, fmt.Sprintf(`,"out_numbers":"K1 x 4","output_lines":[{"oul_wol_fk":%v,"oul_quantity":4,"oul_numbers":"CUT-7 x 4"}]`, line))
	back(out, "", 200)
	agrees()

	// A batch got its right name later, and one batch came in with two parts.
	batches := made(`,"prd_track":"Batch"`, "")
	work = order(batches, 9)
	issue(work)
	first := finish(work, today, 3, `,"out_numbers":"B1 x 1, B2 x 2"`)
	second := finish(work, today, 3, `,"out_numbers":"B1 x 3"`)
	third := finish(work, today, 3, `,"out_numbers":"BTCH3 x 3"`)
	lot := a.newest("lots", "lot_id")
	a.do("PATCH", "/api/lots/"+lot, fmt.Sprintf(`{"lot_version":%v,"lot_name":"BATCH3"}`, a.one("/api/lots/" + lot)["lot_version"]), 200)
	has(t, back(first, `,"obk_good":2,"obk_numbers":"B1 x 2"`, 422), "there are only 1 of B1 here")
	back(second, "", 200)
	back(first, "", 200)
	back(third, "", 200)
	agrees()

	// A batch with units that nobody inspected yet stays on hold.
	a.perform("check_product", "products", fmt.Sprint(batches), `,"prd_cpl_work_fk":2`, 200)
	work = order(batches, 6)
	issue(work)
	first = finish(work, today, 3, `,"out_numbers":"C1 x 3"`)
	second = finish(work, today, 3, `,"out_numbers":"C1 x 3"`)
	lot = a.newest("lots", "lot_id")
	back(second, "", 200)
	a.says("lots/"+lot, "lot_onhand", 3, "lot_status", "In inspection")
	back(first, "", 200)
	a.says("lots/"+lot, "lot_onhand", 0, "lot_status", "Available")
	agrees()

	// Nothing is finished in a closed month, also when it books nothing.
	plain := made("", "")
	work = order(plain, 5)
	issue(work)
	out = finish(work, "2026-12-10", 4, "")
	bare := order(plain, 5)
	// figures are what the page of production adds up on one day.
	figures := func(day string) (good, cost float64) {
		for _, x := range a.rows("outputs") {
			if x["out_date"] == day && x["out_counts"] != 0.0 {
				good, cost = good+x["out_good"].(float64), cost+x["out_cost"].(float64)
			}
		}
		for _, x := range a.rows("output_backs") {
			if x["obk_date"] == day {
				good, cost = good-x["obk_good"].(float64), cost-x["obk_cost"].(float64)
			}
		}
		return
	}
	a.do("POST", "/api/periods", `{"per_end":"2026-12-12","per_name":"Checked"}`, 200)
	for _, units := range []string{`"out_good":0,"out_rejected":2`, `"out_good":0,"out_rejected":5`, `"out_good":0,"out_rejected":0`, `"out_good":1,"out_rejected":0`} {
		has(t, a.perform("finish_work", "works", bare, `,"out_date":"2026-12-10",`+units, 422), "closed through")
	}
	// What goes back later counts on that day, and the month keeps its figures.
	good, cost := figures("2026-12-10")
	stock, worth := figures(today)
	back(out, `,"obk_good":1`, 200)
	back(out, "", 200)
	a.says("outputs/"+out, "out_status", "Taken back", "out_undone", today)
	if g, c := figures("2026-12-10"); g != good || !near(c, cost) {
		t.Fatal("the closed month changed", g, good, c, cost)
	}
	if g, c := figures(today); g != stock-4 || c >= worth {
		t.Fatal("nothing went back today", g, stock, c, worth)
	}
	page := a.get("/production")
	has(t, page, " taken back")
	total := 0.0
	for _, x := range a.rows("outputs") {
		total += x["out_net"].(float64)
	}
	has(t, page, fmt.Sprintf("<strong>%v</strong>", total))
	if strings.Contains(page, "NaN") {
		t.Fatal("a figure is missing")
	}
	agrees()
}
