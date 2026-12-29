package erp_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// What an action sets off behind the scenes: a document that is taken back
// leaves nothing in the books, the stock or somebody's list.
func TestUndoneDocuments(t *testing.T) {
	apart(t)
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app"})
	number := func(route, id, key string) float64 { return a.entry(route, id)[key].(float64) }

	// first finds a record that has these values.
	first := func(route string, want map[string]any) map[string]any {
		t.Helper()
	next:
		for _, x := range a.rows(route) {
			for key, value := range want {
				if fmt.Sprint(x[key]) != fmt.Sprint(value) {
					continue next
				}
			}
			return x
		}
		t.Fatal("nothing suits in ", route)
		return nil
	}

	a.perform("post_bill", "bills", "6", "", 200)

	// Voided invoices and bills leave the ledger with their revenue and tax.
	for _, x := range []struct {
		action, route, prefix string
		account               float64
		want                  map[string]any
	}{
		{"void_invoice", "invoices", "inv", 1100, map[string]any{"inv_status": "Open", "inv_paid": 0, "inv_credited": 0, "inv_used": 0}},
		{"void_bill", "bills", "bil", 2000, map[string]any{"bil_status": "Open", "bil_paid": 0, "bil_credited": 0, "bil_used": 0, "bil_spread": 0, "bil_pur_fk": nil}},
	} {
		id := fmt.Sprint(first(x.route, x.want)[x.prefix+"_id"])
		amount, before := number(x.route, id, x.prefix+"_amount"), a.account(x.account)
		entries := len(a.rows("postings"))
		a.perform(x.action, x.route, id, "", 200)
		change := before - a.account(x.account)
		if x.account == 2000 {
			change = -change
		}
		if amount == 0 || change-amount > .001 || amount-change > .001 {
			t.Errorf("%s %s of %.2f changed account %v by %.2f", x.action, id, amount, x.account, change)
		}
		a.is("new entries", len(a.rows("postings")), entries+1)
		a.statementsAgree()
	}
	a.receivablesAgree()

	// Work that goes back or is cancelled gives up what was reserved for it.
	held := func(work string) (sum float64) {
		for _, x := range a.rows("work_materials") {
			if fmt.Sprint(x["wom_wor_fk"]) == work {
				sum += x["wom_reserved"].(float64)
			}
		}
		return sum
	}
	for i, action := range []string{"unrelease_work", "cancel_work"} {
		id := fmt.Sprint(first("works", map[string]any{"wor_status": "Released", "wor_issued": 0, "wor_hours": 0, "wor_running": 0})["wor_id"])
		if held(id) == 0 && a.one("/api/works/" + id)["wor_whs_sup_fk"] != nil {
			a.perform("send_materials", "works", id, `,"trf_date":"`+clock().UTC().Format(time.DateOnly)+`"`, 200)
		} else if held(id) == 0 {
			a.perform("reserve_work", "works", id, "", 200)
		}
		if held(id) == 0 {
			t.Fatal("nothing is reserved for work ", id)
		}
		a.perform(action, "works", id, "", 200)
		if left := held(id); left != 0 {
			t.Errorf("%v is still reserved after %s", left, action)
		}
		a.is("state", a.entry("works", id)["wor_status"], []string{"Planned", "Cancelled"}[i])
		a.workAgrees()
	}

	// A dropped lead asks for no more calls.
	a.perform("drop_lead", "leads", "4", `,"led_reason":"No budget"`, 200)
	if x := a.entry("leads", "4"); x["led_next"] != nil || x["led_closed"] == nil {
		t.Errorf("a dropped lead has a next step on %v and was closed on %v", x["led_next"], x["led_closed"])
	}

	// An agreement that posts its own invoices does so when somebody is early.
	a.perform("make_invoice", "recurring_invoices", "1", "", 200)
	a.perform("make_invoice", "recurring_invoices", "3", "", 200)
	made := map[string]string{}
	for _, x := range a.rows("invoices") {
		made[fmt.Sprint(x["inv_rin_fk"])] = fmt.Sprint(x["inv_status"])
	}
	if made["1"] != "Open" || made["3"] != "Draft" {
		t.Errorf("the automatic invoice is %s and the other one %s", made["1"], made["3"])
	}
	a.statementsAgree()
}

// Finished units go back to the workshop after an inspection too, with what
// was scrapped and what a supplier asked for them.
func TestFinishedUnitsGoBack(t *testing.T) {
	apart(t)
	a := easy(t)
	today := clock().UTC().Format(time.DateOnly)
	for product, n := range map[string]int{"13": 40, "14": 40, "15": 40, "16": 40} {
		a.do("POST", "/api/actions/count_stock", fmt.Sprintf(`{"id":%s,"version":%v,"cnt_whs_fk":1,"cnt_quantity":%d,"cnt_price":5,"cnt_date":"%s","cnt_reason":"Count"}`, product, a.one("/api/products/" + product)["prd_version"], n, today), 200)
	}
	books := func() map[float64]float64 {
		out := map[float64]float64{}
		for _, n := range []float64{1200, 1250, 2000, 2050, 5400} {
			out[n] = a.account(n)
		}
		return out
	}
	same := func(was map[float64]float64) {
		t.Helper()
		for n, v := range was {
			if got := a.account(n); !near(got, v) {
				t.Fatalf("account %v holds %v and held %v before", n, got, v)
			}
		}
		a.workAgrees()
		a.numbersAgree()
	}
	check := func(id, how string) {
		t.Helper()
		x := a.one("/api/inspections/" + id)
		lines := []string{}
		for _, l := range x["inspection_lines"].([]any) {
			l := l.(map[string]any)
			if l["inl_kind"] == "Measure" {
				at := 0.0
				for _, k := range []string{"inl_high", "inl_low"} {
					if n, ok := l[k].(float64); ok {
						at = n
					}
				}
				lines = append(lines, fmt.Sprintf(`{"inl_id":%v,"inl_value":%v}`, l["inl_id"], at))
				continue
			}
			lines = append(lines, fmt.Sprintf(`{"inl_id":%v,"inl_answer":%q}`, l["inl_id"], how))
		}
		a.do("PATCH", "/api/inspections/"+id, fmt.Sprintf(`{"ins_version":%v,"inspection_lines":[%s]}`, x["ins_version"], strings.Join(lines, ",")), 200)
	}

	a.perform("check_product", "products", "12", `,"prd_cpl_receipt_fk":null,"prd_cpl_work_fk":2,"prd_cpl_delivery_fk":null`, 200)
	a.perform("make_product", "products", "12", `,"wor_quantity":4,"wor_start":"`+today+`","wor_due":"2027-02-01"`, 200)
	work := a.newest("works", "wor_id")
	a.perform("release_work", "works", work, "", 200)
	a.perform("issue_materials", "works", work, `,"mis_date":"`+today+`"`, 200)
	a.passed(work, 4)
	before := books()
	finish := func(good, rejected int) (string, string) {
		t.Helper()
		a.perform("finish_work", "works", work, fmt.Sprintf(`,"out_date":"%s","out_good":%d,"out_rejected":%d,"out_numbers":"CB-GOBACK x %d"`, today, good, rejected, good), 200)
		return a.newest("outputs", "out_id"), a.newest("inspections", "ins_id")
	}

	// Accepted, and still not finished after all.
	out, ins := finish(4, 0)
	check(ins, "Pass")
	a.perform("accept_inspection", "inspections", ins, "", 200)
	a.perform("undo_output", "outputs", out, "", 200)
	a.says("inspections/"+ins, "ins_status", "Cancelled")
	a.says("works/"+work, "wor_status", "In progress")
	same(before)

	// One failed and was thrown away. It has to come back first.
	out, ins = finish(4, 0)
	check(ins, "Fail")
	a.perform("reject_inspection", "inspections", ins, `,"prb_quantity":2,"prb_severity":"Major","prb_name":"Dark display"`, 200)
	held := books()
	a.perform("scrap_rejected", "inspections", ins, `,"ind_scrapped":1,"ind_reason":"Burnt"`, 200)
	has(t, a.perform("undo_output", "outputs", out, `,"obk_good":3,"obk_numbers":"CB-GOBACK x 3"`, 422), "nobody decided on them yet")
	has(t, a.perform("undo_output", "outputs", out, `,"obk_good":4`, 422), "more good units than can go back")
	gone := a.newest("inspection_decisions", "ind_id")
	a.token = "operator"
	a.do("POST", "/api/actions/undo_scrap", `{"id":`+gone+`,"version":1}`, 403)
	a.token = "admin"
	has(t, a.get("/inspections/"+ins), "Not scrapped")
	a.perform("undo_scrap", "inspection_decisions", gone, "", 200)
	a.perform("undo_scrap", "inspection_decisions", gone, "", 409)
	a.says("inspections/"+ins, "ins_undecided", 2, "ins_scrapped", 0)
	same(held)
	a.perform("undo_output", "outputs", out, "", 200)
	same(before)
	// The same batch passes the next time.
	_, ins = finish(3, 1)
	a.says("inspections/"+ins, "ins_status", "Open", "ins_waiting", 3)
	if x := a.lot("CB-GOBACK"); x["lot_status"] != "In inspection" || x["lot_onhand"] != 3.0 {
		t.Fatal(x)
	}
	check(ins, "Pass")
	a.perform("accept_inspection", "inspections", ins, "", 200)
	a.says("works/"+work, "wor_status", "Finished")
	a.workAgrees()
	a.numbersAgree()

	// A supplier coats enclosures. Their bill goes with the units while it is
	// a draft, and has to be void once it is booked.
	work = "5"
	a.perform("send_materials", "works", work, `,"trf_date":"`+today+`"`, 200)
	a.perform("issue_materials", "works", work, `,"mis_date":"`+today+`"`, 200)
	before = books()
	deliver := func() (string, string) {
		t.Helper()
		a.perform("finish_work", "works", work, `,"out_date":"`+today+`","out_good":3,"out_rejected":0`, 200)
		return a.newest("outputs", "out_id"), a.newest("bills", "bil_id")
	}
	out, bill := deliver()
	a.perform("undo_output", "outputs", out, "", 200)
	a.says("bills/"+bill, "bil_status", "Cancelled")
	same(before)
	out, bill = deliver()
	a.perform("post_bill", "bills", bill, "", 200)
	has(t, a.perform("undo_output", "outputs", out, "", 409), "bill of the supplier is booked")
	has(t, a.get("/works/"+work), "Void the bill of the supplier")
	a.perform("void_bill", "bills", bill, "", 200)
	a.perform("undo_output", "outputs", out, "", 200)
	same(before)
	_, bill = deliver()
	a.says("bills/"+bill, "bil_status", "Draft", "bil_amount", 19.5)
}

// Two of ten were counted by mistake. They go back with their share of the
// cost, and what stays keeps its own.
func TestPartOfTheUnitsGoesBack(t *testing.T) {
	apart(t)
	a := easy(t)
	today := clock().UTC().Format(time.DateOnly)
	for _, product := range []string{"6", "7"} {
		a.do("POST", "/api/actions/count_stock", fmt.Sprintf(`{"id":%s,"version":%v,"cnt_whs_fk":1,"cnt_quantity":100,"cnt_price":7,"cnt_date":"%s","cnt_reason":"Count"}`, product, a.one("/api/products/" + product)["prd_version"], today), 200)
	}
	ledgers := func() map[float64]float64 {
		out := map[float64]float64{}
		for _, n := range []float64{1200, 1250, 2050, 5200, 5250, 5400} {
			out[n] = a.account(n)
		}
		return out
	}
	moved := func(was map[float64]float64, want map[float64]float64) {
		t.Helper()
		for n, v := range was {
			if got := a.account(n) - v; !near(got, want[n]) {
				t.Fatalf("account %v changed by %.2f, not %.2f", n, got, want[n])
			}
		}
		a.workAgrees()
		a.numbersAgree()
	}

	// A bench for 40 an hour and 20 of overhead. Materials cost 10% more to
	// handle, and each unit takes 1.50 for packing.
	bench := a.added("workstations", `{"wks_name":"Packing bench","wks_rate":40,"wks_overhead":20}`, "wks_id")
	made := a.added("products", `{"prd_name":"Kit","prd_code":"KIT-1","prd_price":90,"prd_stocked":true}`, "prd_id")
	bom := a.added("boms", fmt.Sprintf(`{"bom_prd_made_fk":%d,"bom_overhead_share":10,"bom_overhead_unit":1.5,"bom_lines":[{"bml_prd_fk":6,"bml_quantity":2}],"bom_operations":[{"bmo_name":"Pack","bmo_wks_fk":%d,"bmo_minutes":30}],"bom_leftovers":[{"bmb_prd_fk":7,"bmb_quantity":1,"bmb_price":1}]}`, made, bench), "bom_id")
	a.perform("activate_bom", "boms", fmt.Sprint(bom), "", 200)
	average := a.one("/api/products/6")["prd_average"].(float64)
	each := 2*average*1.1 + 30 + 1.5
	tree := a.one(fmt.Sprintf("/api/structures/materials?id=%d&quantity=1", bom))
	price := a.one("/api/products/6")["prd_estimate"].(float64)
	if got := tree["each"].(float64); !near(got, 2*price*1.1+30+1.5) || !near(tree["overhead"].(float64), 2*price*.1+10+1.5) {
		t.Fatal(tree)
	}
	a.perform("make_product", "products", fmt.Sprint(made), `,"wor_quantity":10,"wor_start":"`+today+`","wor_due":"2027-02-01"`, 200)
	work := a.newest("works", "wor_id")
	a.says("works/"+work, "wor_overhead_share", 10, "wor_overhead_unit", 1.5)
	a.perform("release_work", "works", work, "", 200)
	start := ledgers()
	a.perform("issue_materials", "works", work, `,"mis_date":"`+today+`"`, 200)
	moved(start, map[float64]float64{1200: -20 * average, 1250: 22 * average, 5250: -2 * average})
	step := ""
	for _, x := range a.rows("work_operations") {
		if fmt.Sprint(x["wop_wor_fk"]) == work {
			step = fmt.Sprint(x["wop_id"])
		}
	}
	// Six hours were written down and five were worked.
	a.perform("log_work", "works", work, `,"wtm_wop_fk":`+step+`,"wtm_date":"`+today+`","wtm_hours":6,"wtm_good":10,"wtm_rejected":0,"wtm_final":true`, 200)
	moved(start, map[float64]float64{1200: -20 * average, 1250: 22*average + 360, 5200: -240, 5250: -2*average - 120})
	a.perform("correct_work", "work_times", a.newest("work_times", "wtm_id"), `,"wtm_hours":5,"wtm_good":10,"wtm_rejected":0,"wtm_final":true`, 200)
	moved(start, map[float64]float64{1200: -20 * average, 1250: 22*average + 300, 5200: -200, 5250: -2*average - 100})
	before := ledgers()
	left := a.onhand(7)
	line := fmt.Sprint(a.one("/api/works/" + work)["work_leftovers"].([]any)[0].(map[string]any)["wol_id"])
	a.perform("finish_work", "works", work, `,"out_date":"`+today+`","out_good":8,"out_rejected":2,"output_lines":[{"oul_wol_fk":`+line+`,"oul_quantity":10}]`, 200)
	a.says("works/"+work, "wor_status", "Finished", "wor_finished", 8, "wor_rejected", 2)
	out := a.newest("outputs", "out_id")
	full := a.one("/api/outputs/" + out)
	if got := full["out_cost"].(float64); !near(got, 8*each-10) {
		t.Fatalf("eight units cost %v and should cost %v", got, 8*each-10)
	}

	// Three good ones and one that did not fail after all go back.
	finished := ledgers()
	has(t, a.perform("undo_output", "outputs", out, `,"obk_good":9`, 422), "more good units than can go back")
	has(t, a.perform("undo_output", "outputs", out, `,"obk_good":0,"obk_rejected":3`, 422), "Fewer units than that were rejected")
	oul := fmt.Sprint(full["output_lines"].([]any)[0].(map[string]any)["oul_id"])
	none := `,"output_back_lines":[{"obl_oul_fk":` + oul + `,"obl_quantity":0}]`
	has(t, a.perform("undo_output", "outputs", out, `,"obk_good":0,"obk_rejected":0`+none, 422), "Enter how many units go back")
	some := `,"obk_good":3,"obk_rejected":1,"obk_note":"Counted twice","output_back_lines":[{"obl_oul_fk":` + oul + `,"obl_quantity":4`
	has(t, a.perform("undo_output", "outputs", out, some+`}]`, 422), "say which serial numbers")
	numbers := fmt.Sprint(full["output_lines"].([]any)[0].(map[string]any)["oul_numbers"])
	four := strings.Join(strings.Split(numbers, ", ")[:4], ", ")
	a.perform("undo_output", "outputs", out, some+`,"obl_numbers":"`+four+`"}]`, 200)
	a.says("outputs/"+out, "out_status", "Posted", "out_good", 8, "out_net", 5, "out_net_rejected", 1, "out_net_leftover", 6)
	a.says("works/"+work, "wor_status", "In progress", "wor_finished", 5, "wor_rejected", 1, "wor_remaining", 4)
	a.is("in stock", a.onhand(made), 5.0)
	a.is("leftovers", a.onhand(7), left+6)
	back := a.one("/api/output_backs/" + a.newest("output_backs", "obk_id"))
	cost := back["obk_cost"].(float64)
	if !near(cost, (8*each-10)*3/8) {
		t.Fatal(back)
	}
	moved(finished, map[float64]float64{1200: -cost - 4, 1250: back["obk_share"].(float64), 5250: 4.5, 5400: -back["obk_scrap"].(float64)})
	has(t, a.get("/works/"+work), "3 taken back", "Counted twice")

	// The rest goes back as well, and nothing is left of it anywhere.
	a.perform("undo_output", "outputs", out, "", 200)
	a.says("outputs/"+out, "out_status", "Taken back", "out_net", 0, "out_net_cost", 0)
	a.is("in stock", a.onhand(made), 0.0)
	moved(before, map[float64]float64{})
	has(t, a.perform("undo_output", "outputs", out, "", 409), "taken back already")

	// The order is finished once more, in two goes, at the same cost.
	a.perform("finish_work", "works", work, `,"out_date":"`+today+`","out_good":4,"out_rejected":0,"output_lines":[{"oul_wol_fk":`+line+`,"oul_quantity":0}]`, 200)
	a.perform("finish_work", "works", work, `,"out_date":"`+today+`","out_good":6,"out_rejected":0,"output_lines":[{"oul_wol_fk":`+line+`,"oul_quantity":0}]`, 200)
	x := a.one("/api/works/" + work)
	if got := x["wor_value"].(float64); !near(got, 10*each) || x["wor_wip"] != 0.0 {
		t.Fatalf("ten units cost %v and should cost %v", got, 10*each)
	}

	// Materials that come back take their overhead along.
	a.perform("make_product", "products", fmt.Sprint(made), `,"wor_quantity":2,"wor_start":"`+today+`","wor_due":"2027-02-01"`, 200)
	work = a.newest("works", "wor_id")
	a.perform("release_work", "works", work, "", 200)
	start = ledgers()
	a.perform("issue_materials", "works", work, `,"mis_date":"`+today+`"`, 200)
	wom := fmt.Sprint(a.one("/api/works/" + work)["work_materials"].([]any)[0].(map[string]any)["wom_id"])
	a.perform("return_materials", "works", work, `,"mis_date":"`+today+`","material_issue_lines":[{"mil_wom_fk":`+wom+`,"mil_returned":4}]`, 200)
	moved(start, map[float64]float64{})
	a.statementsAgree()

	// The workshop sees what went back and never what it is worth.
	a.token = "operator"
	lacks(t, a.do("GET", "/api/output_backs", "", 200), "obk_cost", "obk_share")
	lacks(t, a.do("GET", "/api/workstations", "", 200), "wks_overhead")
}

// The stock can be worth something else by the time finished units go back. It
// never loses more than it holds, and keeps no value once it is empty.
func TestUnitsGoBackAfterTheirCostChanged(t *testing.T) {
	apart(t)
	a := easy(t)
	today := clock().UTC().Format(time.DateOnly)
	count := func(product, n, price int) {
		t.Helper()
		a.perform("count_stock", "products", fmt.Sprint(product), fmt.Sprintf(`,"cnt_whs_fk":1,"cnt_quantity":%d,"cnt_price":%d,"cnt_date":"%s","cnt_reason":"Count"`, n, price, today), 200)
	}
	count(6, 100, 7)
	for i, x := range []struct {
		name                          string
		more, price, left, back, stay int
	}{
		{"the same stock", 0, 0, 10, 10, 0},
		{"others came in for more", 10, 500, 20, 4, 16},
		{"most of a cheaper stock is gone", 90, 1, 12, 10, 2},
		{"the last ones are worth less", 90, 1, 10, 10, 0},
		{"the last ones are worth more", 10, 500, 10, 10, 0},
	} {
		made := a.added("products", fmt.Sprintf(`{"prd_name":"Kit","prd_code":"KIT-%d","prd_price":90,"prd_stocked":true}`, 10+i), "prd_id")
		bom := a.added("boms", fmt.Sprintf(`{"bom_prd_made_fk":%d,"bom_overhead_unit":40,"bom_lines":[{"bml_prd_fk":6,"bml_quantity":1}]}`, made), "bom_id")
		a.perform("activate_bom", "boms", fmt.Sprint(bom), "", 200)
		a.perform("make_product", "products", fmt.Sprint(made), `,"wor_quantity":10,"wor_start":"`+today+`","wor_due":"2027-02-01"`, 200)
		work := a.newest("works", "wor_id")
		a.perform("release_work", "works", work, "", 200)
		a.perform("issue_materials", "works", work, `,"mis_date":"`+today+`"`, 200)
		wip := a.one("/api/works/" + work)["wor_wip"].(float64)
		a.perform("finish_work", "works", work, `,"out_date":"`+today+`","out_good":10,"out_rejected":0`, 200)
		out := a.newest("outputs", "out_id")
		cost := a.one("/api/outputs/" + out)["out_cost"].(float64)
		if x.more > 0 {
			count(made, 10+x.more, x.price)
		}
		if x.left < 10+x.more {
			count(made, x.left, 0)
		}
		worth := a.one(fmt.Sprintf("/api/products/%d", made))["prd_worth"].(float64)
		inventory, adjusted := a.account(1200), a.account(5100)
		a.perform("undo_output", "outputs", out, fmt.Sprintf(`,"obk_good":%d`, x.back), 200)
		share := cost * float64(x.back) / 10
		used := share
		if x.stay == 0 {
			used = worth
		} else if share > worth {
			used = worth * float64(x.back) / float64(x.left)
		}
		p := a.one(fmt.Sprintf("/api/products/%d", made))
		if p["prd_onhand"] != float64(x.stay) || !near(p["prd_worth"].(float64), worth-used) || !near(a.account(1200)-inventory, -used) || !near(a.account(5100)-adjusted, used-share) {
			t.Errorf("%s: %v units worth %v are left of %v, stock adjustments changed by %v", x.name, p["prd_onhand"], p["prd_worth"], worth, a.account(5100)-adjusted)
		}
		if got := a.one("/api/works/" + work)["wor_wip"].(float64); !near(got, wip*float64(x.back)/10) {
			t.Errorf("%s: the order carries %v again, not %v", x.name, got, wip*float64(x.back)/10)
		}
		a.stockAgrees()
		a.workAgrees()
		a.statementsAgree()
	}
}
