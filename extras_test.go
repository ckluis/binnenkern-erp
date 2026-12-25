package erp_test

import (
	"fmt"
	"testing"
)

// slipOf is the payslip of a person that counts in a pay run.
func (a *suite) slipOf(run, person string) map[string]any {
	a.t.Helper()
	return a.latestOf("payslips", "psl_id", map[string]any{"psl_pyr_fk": run, "psl_emp_fk": person, "psl_skipped": false})
}

// The extra hours of a week as text, in the order of the rules.
func (a *suite) extraOf(week string) string {
	a.t.Helper()
	out := ""
	for _, x := range a.rows("extra_hours") {
		if fmt.Sprint(x["xth_tms_fk"]) == week {
			out += fmt.Sprintf("%v %v%% %v+%v;", x["xth_name"], x["xth_percent"], x["xth_hours"], x["xth_whole"])
		}
	}
	return out
}

// Somebody with a monthly salary works at night and longer than usual.
func TestExtraPay(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "people"
	a.do("POST", "/api/extra_rules", `{"xtr_name":"Long day","xtr_kind":"Long day","xtr_percent":50}`, 422)
	a.do("POST", "/api/extra_rules", `{"xtr_name":"Late","xtr_from":"20:00","xtr_percent":10}`, 422)
	long := a.made("extra_rules", "xtr", `{"xtr_name":"Long day","xtr_kind":"Long day","xtr_above":8,"xtr_percent":50,"xtr_whole":true,"xtr_since":"2026-12-01","xtr_place":35}`)
	a.change("employees", 3, "emp", `"emp_clocks":true,"emp_extra":true`, 200)
	week := fmt.Sprint(a.latestOf("timesheets", "tms_id", map[string]any{"tms_usr_fk": 3, "tms_week": "2026-12-21"})["tms_id"])
	a.token = "sam"
	a.perform("add_clocking", "timesheets", week, `,"clk_date":"2026-12-21","clk_from":"20:00","clk_to":"06:00","clk_reason":"Night work at the station"`, 200)
	has(t, a.get("/timesheets/"+week), "Extra pay", "Night (example)", "25%", "Long day", "It is fixed when the week is approved")
	a.is("nothing is fixed yet", a.extraOf(week), "")
	a.perform("hand_in_hours", "timesheets", week, "", 200)
	a.token = "maya"
	has(t, a.get("/timesheets/"+week), "Night (example)", "2 hours that a monthly salary does not cover")
	a.perform("approve_hours", "timesheets", week, "", 200)

	const want = "Night (example) 25% 6+0;Long day 50% 2+2;"
	a.token = "people"
	a.is("extra hours", a.extraOf(week), want)
	a.is("in normal hours", a.entry("timesheets", week)["tms_extra"], 2.5)
	a.is("overtime to pay", a.entry("timesheets", week)["tms_over"], 2)
	a.do("POST", "/api/extra_hours", `{"xth_tms_fk":`+week+`,"xth_xtr_fk":1,"xth_percent":500,"xth_hours":40}`, 403)
	lacks(t, a.get("/timesheets/"+week), "It is fixed when")

	// It goes to the payslip in money: 5500 a month is 31.73 an hour.
	old := a.slipOf("2", "3")
	a.is("before", old["psl_extra"], 0)
	a.perform("redo_payslip", "payslips", fmt.Sprint(old["psl_id"]), "", 200)
	slip := a.slipOf("2", "3")
	id := fmt.Sprint(slip["psl_id"])
	a.is("the hours of the salary are not paid again", slip["psl_worked"], 0)
	a.is("gross", slip["psl_gross"], 5500+90+79.33+63.46)
	has(t, a.get("/payslips/"+id), "Approved weeks", "Night (example)", "25% extra", "Extra pay", "$79.33", "$63.46", "In the salary", "Overtime that the salary does not cover")
	has(t, a.get("/print/payslips/"+id), "Hours that pay more", "Night (example)", "6 h")
	has(t, a.get("/pay_runs/2"), "With extra pay")

	// A week on a payslip stays. A new percentage leaves it alone, and counts
	// once the week is approved again.
	has(t, a.get("/timesheets/"+week), "The extra pay is on a payslip")
	a.perform("return_hours", "timesheets", week, `,"tms_answer":"Too late"`, 409)
	a.change("extra_rules", 1, "xtr", `"xtr_percent":40`, 200)
	a.is("after the rule changed", a.extraOf(week), want)
	a.perform("skip_payslip", "payslips", id, "", 200)
	a.perform("return_hours", "timesheets", week, `,"tms_answer":"Which station?"`, 200)
	a.is("a week that came back", a.extraOf(week), "")
	a.is("nothing to pay", a.entry("timesheets", week)["tms_payable"], 0)
	a.do("PATCH", "/api/extra_rules/"+long, `{"xtr_version":1,"xtr_active":false}`, 200)
	a.token = "sam"
	a.perform("hand_in_hours", "timesheets", week, "", 200)
	a.token = "maya"
	a.perform("approve_hours", "timesheets", week, "", 200)
	a.token = "people"
	a.is("approved again", a.extraOf(week), "Night (example) 40% 8+0;")
	a.perform("add_payslip", "pay_runs", "2", `,"psl_emp_fk":3`, 200)
	a.is("on the next payslip", a.slipOf("2", "3")["psl_extra"], 3.2)
	a.perform("approve_run", "pay_runs", "2", "", 200)
	next := a.made("pay_runs", "pyr", `{"pyr_name":"January 2027","pyr_from":"2027-01-01","pyr_until":"2027-01-31","pyr_date":"2027-01-29"}`)
	a.perform("prepare_run", "pay_runs", next, "", 200)
	a.is("nothing is paid twice", a.slipOf(next, "3")["psl_extra"], 0)
	a.token = "admin"
	a.peopleAgree()
}

// Somebody with a pay per hour gets the hour once, and the extra on top.
func TestExtraPayByTheHour(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "admin"
	who := a.made("users", "usr", `{"usr_name":"Ada Novak"}`)
	a.token = "people"
	id := a.made("employees", "emp", `{"emp_name":"Ada Novak","emp_status":"Joining","emp_usr_fk":`+who+`,"emp_emp_manager_fk":2,"emp_start":"2026-12-14","emp_contract":"Hourly","emp_hours":6,"emp_cal_fk":1,"emp_writes":true,"emp_clocks":true,"emp_extra":true}`)
	a.perform("start_employee", "employees", id, "", 200)
	a.made("salaries", "sal", `{"sal_emp_fk":`+id+`,"sal_from":"2026-12-14","sal_wage":24}`)
	a.perform("open_week", "employees", id, "", 200)
	week := fmt.Sprint(a.latestOf("timesheets", "tms_id", map[string]any{"tms_usr_fk": who})["tms_id"])
	a.is("week", a.entry("timesheets", week)["tms_week"], "2026-12-21")
	a.perform("add_clocking", "timesheets", week, `,"clk_date":"2026-12-22","clk_from":"08:00","clk_to":"16:00","clk_reason":"The clock was not there yet"`, 200)
	run := a.made("pay_runs", "pyr", `{"pyr_name":"December again","pyr_from":"2026-12-01","pyr_until":"2026-12-31","pyr_date":"2026-12-31"}`)
	a.perform("prepare_run", "pay_runs", run, "", 200)
	has(t, a.get("/pay_runs/"+run), "count for the pay and are not approved yet", "Ada Novak")
	a.perform("hand_in_hours", "timesheets", week, "", 200)
	a.token = "maya"
	a.perform("approve_hours", "timesheets", week, "", 200)
	a.token = "people"
	a.is("above the contract", a.extraOf(week), "Overtime (example) 50% 2+2;")
	a.perform("redo_payslip", "payslips", fmt.Sprint(a.slipOf(run, id)["psl_id"]), "", 200)
	slip := a.slipOf(run, id)
	a.is("hours", slip["psl_worked"], 8)
	a.is("the hour itself is in there already", slip["psl_over"], 0)
	a.is("gross", slip["psl_gross"], 8*24+2*24*.5)
}

func TestExtraPayRules(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "people"
	has(t, a.get("/extra_rules"), "no built-in rules", "Night (example)", "Every day, 22:00 to 06:00", "After the hours of the contract in a week, and the hour itself", "Priya Nair")
	page := a.get("/extra_rules?day=2026-12-26&from=20:00&to=02:00&before=38&contract=40")
	has(t, page, "Weekend (example)", "6 h at 50%", "4 h paid as well with a salary")
	lacks(t, page, "Night (example)</td>")
	has(t, a.get("/extra_rules?day=2026-12-28&from=09:00&to=12:00&closed=1"), "3 h at 100%")
	has(t, a.get("/extra_rules?day=2026-12-28&from=09:00&to=12:00"), "No extra pay for these hours")
	has(t, a.get("/extra_rules?from=09:00&to=09:00"), "Choose two different times")
	has(t, a.get("/pay_components"), "extra_hours", "unpaid_hours", `/extra_rules"`)
	for _, x := range a.rows("extra_rules") {
		has(t, fmt.Sprint(x["xtr_name"]), "(example)")
		has(t, fmt.Sprint(x["xtr_note"]), "not a law")
	}

	// The person, their manager and personnel read the hours, and nobody else.
	a.is("personnel", len(a.rows("extra_hours")), 2)
	for _, token := range []string{"sam", "maya", "noah"} {
		a.token = token
		a.is(token, len(a.rows("extra_hours")), 0)
		a.do("GET", "/api/extra_rules", "", 404)
		a.do("GET", "/extra_rules", "", 404)
		lacks(t, a.everywhere("/employees/5", "/api/employees", "/api/timesheets", "/timesheets/13", "/me", "/home", "/reports", "/api/graph"), "emp_extra", "tms_payable", "Weekend (example)")
	}
}
