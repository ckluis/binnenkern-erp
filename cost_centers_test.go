package erp_test

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

// belonging adds up what the journal entries of a document say, by account and
// cost center, as "5000/3 120".
func (a *suite) belonging(link string, id any) string {
	a.t.Helper()
	sums, order := map[string]float64{}, []string{}
	for _, j := range a.all("postings") {
		if fmt.Sprint(j[link]) != fmt.Sprint(id) {
			continue
		}
		for _, l := range a.record(fmt.Sprintf("/api/postings/%v", j["jrn_id"]))["posting_lines"].([]any) {
			l := l.(map[string]any)
			key := fmt.Sprintf("%v/%v", l["jln_lac_fk"], l["jln_cct_fk"])
			if _, ok := sums[key]; !ok {
				order = append(order, key)
			}
			sums[key] += l["jln_debit"].(float64) - l["jln_credit"].(float64)
		}
	}
	var out []string
	for _, k := range order {
		if sums[k] != 0 {
			out = append(out, fmt.Sprintf("%s %.2f", strings.ReplaceAll(k, "<nil>", "-"), sums[k]))
		}
	}
	return strings.Join(out, ", ")
}

// Whatever is booked as income or cost gets the cost center of its document.
// What is owed and what the bank has belongs to nobody.
func TestCostCenters(t *testing.T) {
	a := workspace(t)
	a.token = "admin"
	says := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Errorf("%s: %s, not %s", what, got, want)
		}
	}
	perform := func(name, route string, id int, more string) string {
		t.Helper()
		return a.perform(name, route, fmt.Sprint(id), more, 200)
	}

	// An order takes it from its project, and the invoice, the cost of what
	// left and a credit note take it from the order.
	order := made(t, a.do("POST", "/api/orders", `{"sor_name":"Fit-out","sor_acc_fk":1,"sor_prj_fk":3,"order_lines":[{"sol_prd_fk":1,"sol_quantity":2,"sol_price":100},{"sol_prd_fk":3,"sol_quantity":1,"sol_price":50}]}`, 200), "sor_id")
	equal(t, "center of the order", a.record(fmt.Sprint("/api/orders/", order))["sor_cct_fk"], 3)
	perform("book_order", "orders", order, "")
	perform("release_order", "orders", order, "")
	perform("deliver_order", "orders", order, `,"dlv_date":"2026-12-21"`)
	var invoice int
	for _, x := range a.all("invoices") {
		if fmt.Sprint(x["inv_sor_fk"]) == fmt.Sprint(order) {
			invoice = int(x["inv_id"].(float64))
			equal(t, "center of the invoice", x["inv_cct_fk"], 3)
		}
	}
	says("invoice", a.belonging("jrn_inv_fk", invoice), "1100/- 266.50, 4000/3 -200.00, 4200/3 -50.00, 2200/- -16.50, 5000/3 2240.00, 1200/- -2240.00")
	a.do("POST", "/api/actions/credit_invoice", fmt.Sprintf(`{"id":%d,"version":%v,"crd_date":"2026-12-22","crd_reason":"Too many","credit_lines":[{"crl_ivl_fk":%v,"crl_quantity":1,"crl_returned":0}]}`, invoice, a.record(fmt.Sprint("/api/invoices/", invoice))["inv_version"], a.record(fmt.Sprint("/api/invoices/", invoice))["invoice_lines"].([]any)[1].(map[string]any)["ivl_id"]), 200)
	says("credit", a.belonging("jrn_crd_fk", len(a.all("credits"))), "4200/3 50.00, 1100/- -50.00")

	// A line of a bill can belong somewhere else, and one that says nothing
	// follows the bill, also when that changes later.
	bill := made(t, a.do("POST", "/api/bills", `{"bil_name":"Advice","bil_sup_fk":4,"bil_dep_fk":3,"bil_date":"2026-12-22","bil_reference":"ADV-9","bill_lines":[{"bll_name":"Advice","bll_quantity":1,"bll_price":100,"bll_lac_fk":6100},{"bll_name":"Travel","bll_quantity":1,"bll_price":40,"bll_lac_fk":6000,"bll_cct_fk":4}]}`, 200), "bil_id")
	equal(t, "center of the bill", a.record(fmt.Sprint("/api/bills/", bill))["bil_cct_fk"], 5)
	a.do("PATCH", fmt.Sprint("/api/bills/", bill), `{"bil_version":1,"bil_cct_fk":3}`, 200)
	has(t, a.get("/budgets/6"), "$100.00 more is asked for")
	a.do("POST", "/api/actions/post_bill", fmt.Sprintf(`{"id":%d,"version":2}`, bill), 200)
	says("bill", a.belonging("jrn_bil_fk", bill), "6100/3 100.00, 6000/4 40.00, 2000/- -140.00")
	has(t, a.get("/budgets/6"), "$8,034.75")

	// A bank line that goes straight to a cost.
	line := 0
	for _, x := range a.all("bank_lines") {
		if x["bkl_status"] == "Open" && x["bkl_amount"].(float64) < 0 {
			line = int(x["bkl_id"].(float64))
		}
	}
	a.perform("book_line", "bank_lines", fmt.Sprint(line), `,"bkl_lac_booked_fk":6400,"bkl_cct_fk":6,"bkl_booked":"2026-12-20"`, 200)
	says("bank line", a.belonging("jrn_bkl_fk", line), "1020/- -13.98, 6400/6 13.98")

	// Wages stay together until a department says where its own go.
	dep := a.record("/api/departments/3")
	a.do("PATCH", "/api/departments/3", fmt.Sprintf(`{"dep_version":%v,"dep_cct_pay_fk":5}`, dep["dep_version"]), 200)
	perform("approve_run", "pay_runs", 2, "")
	run := made(t, a.do("POST", "/api/pay_runs", `{"pyr_name":"January","pyr_from":"2027-01-01","pyr_until":"2027-01-31","pyr_date":"2027-01-31"}`, 200), "pyr_id")
	perform("prepare_run", "pay_runs", run, "")
	perform("approve_run", "pay_runs", run, "")
	without(t, a.belonging("jrn_pyr_fk", 2), "/5")
	has(t, a.belonging("jrn_pyr_fk", run), "6800/- 38000.00", "6800/5 4300.00", "6810/5 538.00")

	// The till, the workstation and the department of whoever pays know it too.
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":200}`, 200)
	a.do("POST", "/api/sales", `{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":3,"tsn_quantity":1}],"sale_payments":[{"tsp_tnd_fk":1,"tsp_amount":1000}]}`, 200)
	perform("pay_sale", "sales", 1, `,"tsl_shf_fk":1`)
	says("till", a.belonging("jrn_tsl_fk", 1), "1030/- 200.00, 4200/1 -200.00")
	step := 0
	for _, x := range a.all("work_operations") {
		if fmt.Sprint(x["wop_wor_fk"]) == "3" && step == 0 {
			step = int(x["wop_id"].(float64))
		}
	}
	perform("log_work", "works", 3, fmt.Sprintf(`,"wtm_wop_fk":%d,"wtm_date":"2026-12-21","wtm_hours":1,"wtm_good":1,"wtm_rejected":0,"wtm_final":false`, step))
	says("work", a.belonging("jrn_wor_fk", 3), "1250/- 95.00, 5200/5 -95.00")
	claim := made(t, a.do("POST", "/api/expense_claims", `{"exc_name":"Taxi","exc_emp_fk":4,"expense_lines":[{"exl_exk_fk":1,"exl_name":"Taxi","exl_date":"2026-12-21","exl_amount":30},{"exl_exk_fk":1,"exl_name":"Taxi to the depot","exl_date":"2026-12-21","exl_amount":20,"exl_prj_fk":3}]}`, 200), "exc_id")
	perform("hand_in_claim", "expense_claims", claim, "")
	perform("approve_claim", "expense_claims", claim, "")
	perform("book_claim", "expense_claims", claim, "")
	says("expenses", a.belonging("jrn_exc_fk", claim), "6820/6 30.00, 6820/3 20.00, 2500/- -50.00")
	perform("spread_bill", "bills", bill, `,"dfr_amount":100,"dfr_lac_fk":6100,"dfr_start":"2026-12-22","dfr_months":2`)
	says("spread", a.belonging("jrn_dfr_fk", len(a.all("deferrals"))), "1400/- 100.00, 6100/3 -100.00")

	// The line that is spread can belong somewhere else than its bill.
	a.do("POST", "/api/actions/spread_bill", fmt.Sprintf(`{"id":%d,"version":%v,"dfr_amount":40,"dfr_lac_fk":6000,"dfr_cct_fk":4,"dfr_start":"2026-12-22","dfr_months":2}`, bill, a.record(fmt.Sprint("/api/bills/", bill))["bil_version"]), 200)
	says("spread line", a.belonging("jrn_dfr_fk", len(a.all("deferrals"))), "1400/- 40.00, 6000/4 -40.00")
	project := made(t, a.do("POST", "/api/invoices", `{"inv_name":"Care","inv_acc_fk":1,"inv_prj_fk":3,"invoice_lines":[{"ivl_name":"Care","ivl_quantity":1,"ivl_price":120,"ivl_lac_fk":4100}]}`, 200), "inv_id")
	perform("post_invoice", "invoices", project, "")
	perform("spread_invoice", "invoices", project, `,"dfr_amount":120,"dfr_lac_fk":4100,"dfr_start":"2026-12-22","dfr_months":2`)
	equal(t, "project of spread income", a.record(fmt.Sprint("/api/deferrals/", len(a.all("deferrals"))))["dfr_prj_fk"], 3)

	// A line without one is never added to a line that has one.
	a.do("PATCH", "/api/departments/1", fmt.Sprintf(`{"dep_version":%v,"dep_cct_pay_fk":6}`, a.record("/api/departments/1")["dep_version"]), 200)
	run = made(t, a.do("POST", "/api/pay_runs", `{"pyr_name":"February","pyr_from":"2027-02-01","pyr_until":"2027-02-28","pyr_date":"2027-02-28"}`, 200), "pyr_id")
	perform("prepare_run", "pay_runs", run, "")
	perform("approve_run", "pay_runs", run, "")
	own := 0.0
	for _, p := range a.all("payslips") {
		if fmt.Sprint(p["psl_pyr_fk"]) == fmt.Sprint(run) && fmt.Sprint(p["psl_cct_fk"]) == "6" {
			own += p["psl_gross"].(float64)
		}
	}
	equal(t, "wages of the department", own, 9800)
	has(t, a.belonging("jrn_pyr_fk", run), fmt.Sprintf("6800/6 %.2f", own), "6800/- 25300.00", "6800/5 4300.00")
	mixed := made(t, a.do("POST", "/api/bills", `{"bil_name":"Mixed","bil_sup_fk":4,"bil_date":"2026-12-22","bil_reference":"MIX-1","bill_lines":[{"bll_name":"One","bll_quantity":1,"bll_price":10,"bll_lac_fk":6000,"bll_cct_fk":4},{"bll_name":"Two","bll_quantity":1,"bll_price":20,"bll_lac_fk":6000}]}`, 200), "bil_id")
	perform("post_bill", "bills", mixed, "")
	says("mixed bill", a.belonging("jrn_bil_fk", mixed), "6000/4 10.00, 6000/- 20.00, 2000/- -30.00")

	// A center that nobody uses any more still takes back what it got, and
	// nobody can choose it.
	a.do("PATCH", "/api/centers/4", fmt.Sprintf(`{"cct_version":%v,"cct_active":false}`, a.record("/api/centers/4")["cct_version"]), 200)
	perform("void_bill", "bills", mixed, "")
	says("voided", a.belonging("jrn_bil_fk", mixed), "")
	has(t, a.do("POST", "/api/postings", `{"jrn_name":"Late","jrn_date":"2026-12-22","posting_lines":[{"jln_lac_fk":6000,"jln_debit":5,"jln_cct_fk":4},{"jln_lac_fk":6000,"jln_credit":5,"jln_cct_fk":1}]}`, 422), "cannot be used")

	// An asset that moves takes back what it cost where that was booked, and a
	// repair stays where its parts went.
	use := made(t, a.do("POST", "/api/bills", `{"bil_name":"Van","bil_sup_fk":4,"bil_cct_fk":3,"bil_date":"2026-11-01","bil_reference":"VAN-1","bill_lines":[{"bll_name":"Van","bll_asc_fk":4,"bll_quantity":1,"bll_price":3600}]}`, 200), "bil_id")
	perform("post_bill", "bills", use, "")
	asset := len(a.all("assets"))
	equal(t, "center of the asset", a.record(fmt.Sprint("/api/assets/", asset))["ast_cct_fk"], 3)
	perform("start_asset", "assets", asset, `,"asm_date":"2026-11-01"`)
	next := func() {
		for _, p := range a.all("asset_parts") {
			if fmt.Sprint(p["asp_ast_fk"]) == fmt.Sprint(asset) && p["asp_first"] == true {
				perform("book_depreciation", "asset_parts", int(p["asp_id"].(float64)), "")
				return
			}
		}
		t.Fatal("nothing to book")
	}
	next()
	moveTo := func(center int) {
		a.do("PATCH", fmt.Sprint("/api/assets/", asset), fmt.Sprintf(`{"ast_version":%v,"ast_cct_fk":%d}`, a.record(fmt.Sprint("/api/assets/", asset))["ast_version"], center), 200)
	}
	job := made(t, a.do("POST", "/api/asset_jobs", fmt.Sprintf(`{"job_name":"Brakes","job_kind":"Repair","job_ast_fk":%d,"job_date":"2026-12-20"}`, asset), 200), "job_id")
	equal(t, "center of the job", a.record(fmt.Sprint("/api/asset_jobs/", job))["job_cct_fk"], 3)
	moveTo(1)
	next()
	has(t, a.belonging("jrn_ast_fk", asset), "/3 100.00", "/1 100.00")
	perform("revalue_asset", "assets", asset, `,"asv_date":"2026-12-31","asv_value":3000,"asv_reason":"Dented"`)
	has(t, a.belonging("jrn_ast_fk", asset), "/1 500.00")
	moveTo(6)
	perform("reopen_asset", "assets", asset, "")
	without(t, a.belonging("jrn_ast_fk", asset), "/3", "/1", "/6")
	// The same once more, with a value that went up.
	perform("start_asset", "assets", asset, `,"asm_date":"2026-11-01"`)
	next()
	perform("revalue_asset", "assets", asset, `,"asv_date":"2026-12-31","asv_value":3550,"asv_reason":"Repaired"`)
	moveTo(3)
	perform("reopen_asset", "assets", asset, "")
	without(t, a.belonging("jrn_ast_fk", asset), "/3", "/1", "/6")

	// An order from before a center was closed still gets its invoice.
	late := made(t, a.do("POST", "/api/orders", `{"sor_name":"Late","sor_acc_fk":1,"sor_cct_fk":5,"order_lines":[{"sol_prd_fk":1,"sol_quantity":1,"sol_price":100}]}`, 200), "sor_id")
	perform("book_order", "orders", late, "")
	perform("release_order", "orders", late, "")
	a.do("PATCH", "/api/centers/5", fmt.Sprintf(`{"cct_version":%v,"cct_active":false}`, a.record("/api/centers/5")["cct_version"]), 200)
	perform("deliver_order", "orders", late, `,"dlv_date":"2026-12-21"`)
	for _, x := range a.all("invoices") {
		if fmt.Sprint(x["inv_sor_fk"]) == fmt.Sprint(late) {
			equal(t, "center of a late invoice", x["inv_cct_fk"], 5)
			has(t, a.do("POST", "/api/actions/spread_invoice", fmt.Sprintf(`{"id":%v,"version":%v,"dfr_amount":50,"dfr_lac_fk":4000,"dfr_cct_fk":5,"dfr_start":"2026-12-22","dfr_months":2}`, x["inv_id"], x["inv_version"]), 422), "cannot be used as cost center")
		}
	}
	a.do("PATCH", "/api/centers/5", fmt.Sprintf(`{"cct_version":%v,"cct_active":true}`, a.record("/api/centers/5")["cct_version"]), 200)

	// An entry of one's own says it on the line, and turning it back does too.
	entry := made(t, a.do("POST", "/api/postings", `{"jrn_name":"To the workshop","jrn_date":"2026-12-22","posting_lines":[{"jln_lac_fk":6000,"jln_debit":50,"jln_cct_fk":5},{"jln_lac_fk":6000,"jln_credit":50,"jln_cct_fk":1}]}`, 200), "jrn_id")
	perform("reverse_entry", "postings", entry, "")
	says("turned back", a.belonging("jrn_jrn_fk", entry), "6000/5 -50.00, 6000/1 50.00")

	// What is below a center counts for it, and everything together is what
	// the books say.
	got := a.get("/api/analyses/results?by=center&period=2026-12&compare=none&format=csv")
	has(t, got, "Services,59003.92,61163.92,2240.00,58923.92,-80.00,", "Services / Field service,3003.92,", "Office,56.02,0.00,0.00,0.00,-56.02,", "Workshop,-2266.60,100.00,1025.00,-925.00,1341.60,")
	booked, shown := 0.0, 0.0
	for _, j := range a.all("postings") {
		if !strings.HasPrefix(fmt.Sprint(j["jrn_date"]), "2026-12") {
			continue
		}
		for _, l := range a.record(fmt.Sprintf("/api/postings/%v", j["jrn_id"]))["posting_lines"].([]any) {
			if l := l.(map[string]any); l["jln_lac_fk"].(float64) >= 4000 {
				booked += l["jln_credit"].(float64) - l["jln_debit"].(float64)
			}
		}
	}
	for _, row := range strings.Split(got, "\r\n")[1:] {
		if name, rest, ok := strings.Cut(row, ","); ok && !strings.Contains(name, " / ") {
			var n float64
			fmt.Sscan(strings.Split(rest, ",")[0], &n)
			shown += n
		}
	}
	equal(t, "everything together", math.Round(shown*100)/100, booked)
	a.token = "finance"
	has(t, a.get("/results?period=2026-12"), `data-depth="1"`, "Without a cost center")
	a.token = "sales"
	a.do("GET", "/api/analyses/results", "", 403)
	a.do("GET", "/results", "", 404)
	a.do("POST", "/api/centers", `{"cct_name":"Mine"}`, 403)
	// Who cannot read cost centers does not see them, and keeps them.
	a.token = "make"
	without(t, a.do("PATCH", "/api/workstations/1", fmt.Sprintf(`{"wks_version":%v,"wks_note":"By the door"}`, a.record("/api/workstations/1")["wks_version"]), 200)+a.get("/create?resource=workstations"), "wks_cct_fk")
	a.token = "admin"
	equal(t, "center of the workstation", a.record("/api/workstations/1")["wks_cct_fk"], 5)
	a.do("PATCH", "/api/centers/2", `{"cct_version":1,"cct_cct_above_fk":3}`, 422)
}
