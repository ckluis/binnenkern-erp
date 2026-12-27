package erp_test

import (
	"fmt"
	"math"
	"testing"
)

// monthPaid makes a pay run for a month, approves it and pays it.
func (a *suite) monthPaid(name, from, until, reference string) string {
	a.t.Helper()
	a.token = "people"
	run := a.made("pay_runs", "pyr", `{"pyr_name":"`+name+`","pyr_from":"`+from+`","pyr_until":"`+until+`","pyr_date":"`+until+`"}`)
	a.perform("prepare_run", "pay_runs", run, "", 200)
	a.perform("approve_run", "pay_runs", run, "", 200)
	a.payRun(run, until, reference)
	return run
}

func (a *suite) payRun(run, day, reference string) {
	a.t.Helper()
	a.token = "noah"
	a.perform("pay_run", "pay_runs", run, `,"pay_date":"`+day+`","pay_bnk_fk":1,"pay_reference":"`+reference+`"`, 200)
	a.token = "admin"
	a.peopleAgree()
	a.bankAgrees()
	a.token = "people"
}

// amend changes fields of a payslip that is still open.
func (a *suite) amend(id, more string, status int) string {
	a.t.Helper()
	return a.do("PATCH", "/api/payslips/"+id, fmt.Sprintf(`{"psl_version":%v,%s}`, a.entry("payslips", id)["psl_version"], more), status)
}

func (a *suite) correction(id, more string) map[string]any {
	a.t.Helper()
	if more == "" {
		more = `,"psl_note":"Again"`
	}
	a.perform("correct_payslip", "payslips", id, more, 200)
	return a.latestOf("payslips", "psl_id", map[string]any{"psl_psl_fk": id, "psl_skipped": false})
}

// A month that was paid is worked out again. Only the difference is paid.
func TestCorrectedPay(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "people"
	raise := a.made("salaries", "sal", `{"sal_emp_fk":3,"sal_from":"2027-01-01","sal_amount":6000}`)
	run := a.monthPaid("January 2027", "2027-01-01", "2027-01-31", "W-1")
	old := a.slipOf(run, "3")
	id := fmt.Sprint(old["psl_id"])
	has(t, a.get("/payslips/"+id), "Correct")

	// The rules change afterwards, and a raise turns out to be wrong.
	rule := ""
	for _, x := range a.rows("pay_components") {
		if x["pac_kind"] == "Deduction" && x["pac_rule"] != nil && x["pac_all"] == true && x["pac_id"] != 93.0 && rule == "" {
			rule = fmt.Sprint(x["pac_id"])
		}
	}
	a.do("PATCH", "/api/pay_components/"+rule, fmt.Sprintf(`{"pac_version":%v,"pac_rule":"gross * 0.5"}`, a.entry("pay_components", rule)["pac_version"]), 200)
	a.do("PATCH", "/api/salaries/"+raise, fmt.Sprintf(`{"sal_version":%v,"sal_amount":6400}`, a.entry("salaries", raise)["sal_version"]), 200)

	new := a.correction(id, `,"psl_note":"The raise was 900"`)
	next := fmt.Sprint(new["psl_id"])
	a.is("new salary", new["psl_salary"], 6400)
	a.is("gross before", new["psl_before_gross"], old["psl_gross"])
	a.is("more gross", new["psl_more_gross"], 400)
	if due := new["psl_due"].(float64); due <= 0 || due >= 400 {
		t.Fatal("the rules of January hold back the same part:", due)
	}
	a.is("corrected", a.entry("payslips", id)["psl_corrected"], 1)
	a.perform("correct_payslip", "payslips", id, `,"psl_note":"Twice"`, 409)
	a.perform("redo_payslip", "payslips", next, "", 409)
	second := fmt.Sprint(new["psl_pyr_fk"])
	x := a.entry("pay_runs", second)
	a.is("kind", x["pyr_kind"], "Correction")
	a.is("name", x["pyr_name"], "Correction of January 2027")
	a.is("to pay", x["pyr_net"], new["psl_pays"])
	a.perform("prepare_run", "pay_runs", second, "", 409)
	a.perform("add_payslip", "pay_runs", second, `,"psl_emp_fk":2`, 409)
	has(t, a.get("/payslips/"+next), "January 2027", "Difference")
	has(t, a.get("/pay_runs/"+second), "Correction")

	// Somebody else joins the same correction, and got too much.
	other := a.slipOf(run, "2")
	was := fmt.Sprint(other["psl_id"])
	less := a.correction(was, `,"psl_note":"Left halfway","psl_pyr_fk":`+second)
	a.is("the same run", fmt.Sprint(less["psl_pyr_fk"]), second)
	a.is("nothing changed yet", less["psl_due"], 0)
	a.amend(fmt.Sprint(less["psl_id"]), `"psl_share":0.5`, 200)
	less = a.entry("payslips", fmt.Sprint(less["psl_id"]))
	owes := less["psl_owes"].(float64)
	if owes < 1000 || less["psl_pays"] != 0.0 {
		t.Fatal("half a month too much:", less)
	}
	a.is("too much", a.entry("pay_runs", second)["pyr_owed"], owes)
	// A line of the old payslip stays, or its amount would never be taken back.
	lines := ""
	for _, l := range a.rows("payslip_lines") {
		if fmt.Sprint(l["pyl_psl_fk"]) == fmt.Sprint(less["psl_id"]) && lines == "" {
			lines = fmt.Sprintf(`"payslip_lines":[{"pyl_id":%v,"pyl_pac_fk":%v}]`, l["pyl_id"], l["pyl_pac_fk"])
		}
	}
	has(t, a.amend(fmt.Sprint(less["psl_id"]), lines, 422), "Enter 0 to take it off")

	a.perform("approve_run", "pay_runs", second, "", 200)
	a.token = "admin"
	a.peopleAgree()
	a.token = "people"
	a.perform("reopen_run", "pay_runs", second, "", 409)
	debt := a.latestOf("advances", "adv_id", map[string]any{"adv_emp_fk": 2})
	a.is("advance", debt["adv_left"], owes)
	a.is("taken off the pay", debt["adv_from_pay"], true)
	a.payRun(second, "2027-02-10", "W-2")

	// Whoever manages Maya or shares the books does not read about her pay.
	owed := fmt.Sprint(debt["adv_id"])
	a.token = "sam"
	a.do("GET", "/api/advances/"+owed, "", 404)
	a.do("GET", "/api/payslips/"+next, "", 200)
	a.token = "maya"
	a.do("GET", "/api/advances/"+owed, "", 200)
	a.token = "alex"
	a.do("GET", "/api/advances/"+owed, "", 404)
	a.token = "noah"
	lacks(t, a.get("/api/postings"), "Maya Chen", "Sam Rivera")

	// The next payslips take it off, no more than is agreed.
	a.token = "people"
	a.perform("keep_from_pay", "advances", owed, "", 200)
	a.perform("take_from_pay", "advances", owed, `,"adv_monthly":1000`, 200)
	feb := a.monthPaid("February 2027", "2027-02-01", "2027-02-28", "W-3")
	pay := a.slipOf(feb, "2")
	a.is("taken off", pay["psl_taken"], 1000)
	a.is("left", a.entry("advances", owed)["adv_left"], cents(owes-1000))
	has(t, a.get("/payslips/"+fmt.Sprint(pay["psl_id"])), "Advances taken off")

	// A correction of that month leaves the advance as it is.
	id = fmt.Sprint(pay["psl_id"])
	new = a.correction(id, "")
	a.is("no difference", new["psl_due"], 0)
	a.amend(fmt.Sprint(new["psl_id"]), `"psl_share":0`, 200)
	new = a.entry("payslips", fmt.Sprint(new["psl_id"]))
	a.is("everything came too much", new["psl_owes"], cents(pay["psl_net"].(float64)+1000))
	third := fmt.Sprint(new["psl_pyr_fk"])
	a.perform("approve_run", "pay_runs", third, "", 200)
	a.is("nothing to pay", a.entry("pay_runs", third)["pyr_status"], "Paid")
	a.is("still left", a.entry("advances", owed)["adv_left"], cents(owes-1000))
	a.token = "admin"
	a.peopleAgree()

	// A correction that is left out opens the payslip again.
	a.token = "people"
	id = fmt.Sprint(a.slipOf(feb, "3")["psl_id"])
	new = a.correction(id, "")
	a.perform("skip_payslip", "payslips", fmt.Sprint(new["psl_id"]), "", 200)
	a.is("open again", a.entry("payslips", id)["psl_corrected"], 0)
	new = a.correction(id, "")
	a.perform("cancel_run", "pay_runs", fmt.Sprint(new["psl_pyr_fk"]), "", 200)
	a.is("open again", a.entry("payslips", id)["psl_corrected"], 0)
}

// Everyone gets one page with the pay of a year, and nobody sees another one.
func TestYearlyStatements(t *testing.T) {
	apart(t)
	a := openPeople(t)
	jan := a.monthPaid("January 2027", "2027-01-01", "2027-01-31", "W-1")
	a.monthPaid("February 2027", "2027-02-01", "2027-02-28", "W-2")
	year := a.made("pay_years", "pye", `{"pye_name":"2027","pye_from":"2027-01-01","pye_until":"2027-12-31"}`)
	a.perform("publish_year", "pay_years", year, "", 409)
	a.perform("prepare_year", "pay_years", year, "", 200)
	own := func(who string) map[string]any {
		return a.latestOf("pay_statements", "pst_id", map[string]any{"pst_pye_fk": year, "pst_emp_fk": who})
	}
	sum := func(field, who string) (n float64) {
		for _, x := range a.rows("payslips") {
			if fmt.Sprint(x["psl_emp_fk"]) == who && x["psl_status"] == "Paid" && fmt.Sprint(x["psl_day"]) >= "2027" && x["psl_skipped"] == false {
				n += x[field].(float64)
			}
		}
		return cents(n)
	}
	mine := own("3")
	a.is("gross", mine["pst_gross"], sum("psl_more_gross", "3"))
	a.is("net", mine["pst_net"], sum("psl_due", "3"))
	a.is("employer", mine["pst_employer"], sum("psl_more_employer", "3"))
	id := fmt.Sprint(mine["pst_id"])
	for _, who := range []string{"maya", "sam", "noah", "alex"} {
		a.token = who
		a.do("GET", "/api/pay_statements/"+id, "", 404)
	}
	a.token = "people"
	a.perform("publish_year", "pay_years", year, "", 200)
	has(t, a.get("/pay_years/"+year), "Sam Rivera", "Paid out")
	for who, status := range map[string]int{"maya": 404, "sam": 200, "noah": 404, "alex": 404} {
		a.token = who
		a.do("GET", "/api/pay_statements/"+id, "", status)
		a.do("GET", "/api/pay_years", "", 404)
	}
	a.token = "sam"
	has(t, a.get("/pay_statements/"+id), "Payslips it adds up", "January 2027")
	has(t, a.get("/print/pay_statements/"+id), "Yearly statement of pay", "Sam Rivera", "not a form of a tax office")
	has(t, a.get("/me"), "/pay_statements/"+id)

	// A correction in a later year counts in the year it corrects.
	a.token = "people"
	fix := a.correction(fmt.Sprint(a.slipOf(jan, "3")["psl_id"]), "")
	a.amend(fmt.Sprint(fix["psl_id"]), `"psl_share":0.5`, 200)
	a.do("PATCH", "/api/pay_runs/"+fmt.Sprint(fix["psl_pyr_fk"]), fmt.Sprintf(`{"pyr_version":%v,"pyr_date":"2028-01-20"}`, a.entry("pay_runs", fmt.Sprint(fix["psl_pyr_fk"]))["pyr_version"]), 200)
	a.perform("approve_run", "pay_runs", fmt.Sprint(fix["psl_pyr_fk"]), "", 200)
	has(t, a.get("/pay_statements/"+id), "Make it again to bring it up to date")
	a.perform("redo_statement", "pay_statements", id, "", 200)
	again := own("3")
	if again["pst_net"].(float64) >= mine["pst_net"].(float64) {
		t.Fatal("the correction does not count", again)
	}
	a.is("net", again["pst_net"], sum("psl_due", "3"))
	lacks(t, a.get("/pay_statements/"+fmt.Sprint(again["pst_id"])), "bring it up to date")
	a.is("people", a.entry("pay_years", year)["pye_count"], len(a.rows("pay_statements"))-1)
	a.token = "sam"
	a.do("GET", "/api/pay_statements/"+id, "", 404)
	a.do("GET", "/api/pay_statements/"+fmt.Sprint(again["pst_id"]), "", 200)
}

func cents(n float64) float64 { return math.Round(n*100) / 100 }
