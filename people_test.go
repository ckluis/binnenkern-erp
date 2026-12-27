package erp_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// peopleAgree checks that the books hold what is owed to employees: claims
// that wait for payment, advances they still have and wages to pay.
func (a *suite) peopleAgree() {
	a.t.Helper()
	ledger := map[float64]float64{}
	for _, x := range a.rows("posting_lines") {
		ledger[x["jln_lac_fk"].(float64)] += x["jln_change"].(float64)
	}
	claims, advances, wages := 0.0, 0.0, 0.0
	for _, x := range a.rows("expense_claims") {
		if x["exc_status"] == "Booked" {
			claims += x["exc_due"].(float64)
		}
	}
	for _, x := range a.rows("advances") {
		if x["adv_status"] == "Paid" {
			advances += x["adv_left"].(float64)
		}
	}
	for _, x := range a.rows("pay_runs") {
		if x["pyr_status"] == "Approved" {
			wages += x["pyr_net"].(float64)
		}
	}
	for account, want := range map[float64]float64{1450: advances, 2500: -claims, 2510: -wages} {
		if math.Abs(ledger[account]-want) > .005 {
			a.t.Fatalf("account %v has %.2f, the records say %.2f", account, ledger[account], want)
		}
	}
	a.statementsAgree()
}

func openPeople(t *testing.T) *suite {
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), Mailer: &bk.Mailer{Folder: t.TempDir(), From: "office@fieldwork.example"}, DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
		{Login: "priya", User: 5, Role: "people", Secret: "people"},
		{Login: "maya", User: 2, Role: "project_manager", Secret: "maya"},
		{Login: "sam", User: 3, Role: "team", Secret: "sam"},
		{Login: "noah", User: 4, Role: "finance", Secret: "noah"},
		{Login: "alex", User: 1, Role: "sales", Secret: "alex"},
	}
	return open(t, o)
}

func (a *suite) is(what string, got, want any) {
	a.t.Helper()
	if fmt.Sprint(got) != fmt.Sprint(want) {
		a.t.Fatalf("%s: %v, want %v", what, got, want)
	}
}

func (a *suite) made(route, prefix, body string) string {
	a.t.Helper()
	return ownID(a.t, prefix, a.do("POST", "/api/"+route, body, 200))
}

// Somebody joins, gets a login and leave, holds an asset and leaves again.
func TestEmployees(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "people"
	id := a.made("employees", "emp", `{"emp_name":"Ada Novak","emp_job":"Planner","emp_dep_fk":2,"emp_emp_manager_fk":2,"emp_start":"2026-12-01"}`)
	a.is("state", a.entry("employees", id)["emp_status"], "Joining")
	found := 0
	for _, x := range a.rows("personal") {
		if fmt.Sprint(x["prs_emp_fk"]) == id {
			found++
		}
	}
	a.is("personal files", found, 1)
	a.do("POST", "/api/employees", `{"emp_name":"In a circle","emp_start":"2026-12-01","emp_status":"Active"}`, 422)

	a.perform("start_checklist", "employees", id, `,"clr_chl_fk":1,"clr_date":"2026-12-01"`, 200)
	tasks, managers := []string{}, 0
	for _, x := range a.rows("employee_tasks") {
		if fmt.Sprint(x["etk_emp_fk"]) == id {
			tasks = append(tasks, fmt.Sprint(x["etk_id"]))
			if x["etk_usr_fk"] == 2.0 {
				managers++
			}
		}
	}
	if len(tasks) != 6 || managers == 0 {
		t.Fatalf("%d tasks, %d for the manager", len(tasks), managers)
	}
	a.is("open tasks", a.entry("employees", id)["emp_open"], 6)
	a.perform("finish_task", "employee_tasks", tasks[0], "", 200)
	a.perform("skip_task", "employee_tasks", tasks[1], "", 200)
	a.is("open tasks", a.entry("employees", id)["emp_open"], 4)
	a.perform("finish_task", "employee_tasks", tasks[0], "", 409)
	a.perform("start_employee", "employees", id, "", 200)

	// Nobody leaves with a laptop, and nobody is gone before the last day.
	a.perform("give_notice", "employees", "3", `,"emp_end":"2026-12-20","emp_reason":"New job"`, 200)
	a.perform("close_employment", "employees", "3", "", 409)
	has(t, a.get("/employees/3"), "Still holds", "Last day Dec 20, 2026")
	a.perform("keep_employee", "employees", "3", "", 200)
	a.perform("give_notice", "employees", id, `,"emp_end":"2027-06-30"`, 200)
	a.perform("close_employment", "employees", id, "", 409)
	a.perform("keep_employee", "employees", id, "", 200)
	a.perform("give_notice", "employees", id, `,"emp_end":"2026-12-20"`, 200)
	a.perform("close_employment", "employees", id, "", 200)
	a.is("state", a.entry("employees", id)["emp_status"], "Left")
	a.perform("give_notice", "employees", id, `,"emp_end":"2026-12-20"`, 409)

	// Everyone changes their own details, and only those.
	a.token = "sam"
	own := a.rows("personal")
	if len(own) != 1 || own[0]["prs_emp_fk"] != 3.0 {
		t.Fatal(own)
	}
	a.perform("update_personal", "personal", fmt.Sprint(own[0]["prs_id"]), `,"prs_phone":"+1 215 555 0999"`, 200)
	a.do("POST", "/api/actions/update_personal", `{"id":2,"version":1,"prs_phone":"+1 215 555 0111"}`, 404)
	a.do("PATCH", "/api/personal/3", `{"prs_version":2,"prs_bank":"Elsewhere"}`, 403)
}

func TestLeave(t *testing.T) {
	apart(t)
	a := openPeople(t)
	day := func(route, id string) map[string]any { return a.entry(route, id) }
	a.token = "sam"
	// Weekends and public holidays are not taken off.
	id := a.made("leave", "lea", `{"lea_lvt_fk":1,"lea_from":"2027-03-05","lea_until":"2027-03-09","lea_late":true}`)
	x := day("leave", id)
	a.is("days", x["lea_days"], 2.5)
	a.is("employee", x["lea_emp_fk"], 3)
	a.is("state", x["lea_status"], "Asked")
	a.do("POST", "/api/leave", `{"lea_lvt_fk":1,"lea_from":"2027-03-08","lea_until":"2027-03-10"}`, 422)
	a.do("POST", "/api/leave", `{"lea_lvt_fk":1,"lea_from":"2027-01-18","lea_until":"2027-02-26"}`, 422)
	a.do("POST", "/api/leave", `{"lea_lvt_fk":1,"lea_from":"2027-03-20","lea_until":"2027-03-21"}`, 422)
	a.do("POST", "/api/leave", `{"lea_emp_fk":2,"lea_lvt_fk":1,"lea_from":"2027-03-08","lea_until":"2027-03-10"}`, 403)
	a.perform("approve_leave", "leave", id, "", 403)
	a.token = "maya"
	a.perform("approve_leave", "leave", id, "", 200)
	a.token = "noah"
	a.do("GET", "/api/leave/"+id, "", 404)
	// The calendar tells everyone who is away, not why.
	page := a.get("/away?month=2027-03")
	has(t, page, "Sam Rivera", "March 2027", `data-state="away"`)
	lacks(t, page, "Holiday,")
	own := a.made("leave", "lea", `{"lea_lvt_fk":1,"lea_from":"2027-04-12","lea_until":"2027-04-12"}`)
	a.perform("approve_leave", "leave", own, "", 403)
	a.perform("withdraw_leave", "leave", own, "", 200)
	a.token = "people"
	has(t, a.get("/leave_rights?on=2027-03-31"), "Sam Rivera", "At the end")
	has(t, a.get("/leave/"+id), "Left on the first day", "Decided")
	mine := a.made("leave", "lea", `{"lea_lvt_fk":1,"lea_from":"2027-04-12","lea_until":"2027-04-12"}`)
	a.perform("approve_leave", "leave", mine, "", 403)
	a.perform("grant_leave", "employees", "6", `,"lvr_lvt_fk":1,"lvr_from":"2028-01-01","lvr_until":"2028-12-31","lvr_days":24,"lvr_monthly":true`, 200)
}

func TestTimesheets(t *testing.T) {
	apart(t)
	a := openPeople(t)
	open := func(status string) string {
		for _, x := range a.rows("timesheets") {
			if x["tms_usr_fk"] == 3.0 && x["tms_status"] == status {
				return fmt.Sprint(x["tms_id"])
			}
		}
		t.Fatalf("no timesheet %s", status)
		return ""
	}
	a.token = "sam"
	week := open("Handed in")
	from := fmt.Sprint(a.entry("timesheets", week)["tms_week"])
	refused := `{"tim_prj_fk":1,"tim_date":"` + from + `","tim_hours":1}`
	a.do("POST", "/api/time", refused, 422)
	a.perform("approve_hours", "timesheets", week, "", 403)
	a.token = "maya"
	a.perform("return_hours", "timesheets", week, `,"tms_answer":"Friday is missing"`, 200)
	a.token = "sam"
	before := a.entry("timesheets", week)["tms_hours"].(float64)
	a.do("POST", "/api/time", refused, 200)
	a.is("hours", a.entry("timesheets", week)["tms_hours"], before+1)
	has(t, a.get("/timesheet?start="+from), "Friday is missing", "Hand in")
	a.perform("hand_in_hours", "timesheets", week, "", 200)
	a.token = "maya"
	a.perform("approve_hours", "timesheets", week, "", 200)
	a.perform("remind_hours", "timesheets", week, "", 409)
	lacks(t, a.get("/api/time"), "tim_cost", "tim_rate")
	a.token = "people"
	has(t, a.get("/timesheets/"+week), "What was done", "By day")
}

// Somebody paid by the hour gets the approved weeks, each of them once.
func TestPaidHours(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "admin"
	who := a.made("users", "usr", `{"usr_name":"Ada Novak"}`)
	a.token = "people"
	id := a.made("employees", "emp", `{"emp_name":"Ada Novak","emp_status":"Joining","emp_usr_fk":`+who+`,"emp_emp_manager_fk":2,"emp_start":"2026-11-30","emp_contract":"Hourly","emp_hours":16,"emp_writes":true}`)
	a.perform("start_employee", "employees", id, "", 200)
	a.made("salaries", "sal", `{"sal_emp_fk":`+id+`,"sal_from":"2026-11-30","sal_wage":25}`)
	a.token = "admin"
	hours := func(day, n string) string {
		a.made("time", "tim", `{"tim_usr_fk":`+who+`,"tim_prj_fk":1,"tim_date":"`+day+`","tim_hours":`+n+`}`)
		for _, x := range a.rows("timesheets") {
			if fmt.Sprint(x["tms_usr_fk"]) == who && x["tms_week"] == day {
				return fmt.Sprint(x["tms_id"])
			}
		}
		t.Fatal("no timesheet for ", day)
		return ""
	}
	first, second := hours("2026-11-30", "8"), hours("2026-12-07", "6")
	a.perform("hand_in_hours", "timesheets", first, "", 200)
	a.perform("hand_in_hours", "timesheets", second, "", 200)
	a.token = "maya"
	a.perform("approve_hours", "timesheets", first, "", 200)
	a.token = "people"
	run := a.made("pay_runs", "pyr", `{"pyr_name":"December again","pyr_from":"2026-12-01","pyr_until":"2026-12-31","pyr_date":"2026-12-31"}`)
	a.perform("prepare_run", "pay_runs", run, "", 200)
	slip := func(run string) map[string]any {
		t.Helper()
		for _, x := range a.rows("payslips") {
			if fmt.Sprint(x["psl_pyr_fk"]) == run && fmt.Sprint(x["psl_emp_fk"]) == id && x["psl_skipped"] == false {
				return x
			}
		}
		t.Fatal("no payslip")
		return nil
	}
	a.is("hours that are approved", slip(run)["psl_worked"], 8)
	a.is("pay for them", slip(run)["psl_gross"], 200)
	has(t, a.get("/pay_runs/"+run), "not approved yet", "week of Dec 7")
	has(t, a.get(fmt.Sprint("/payslips/", slip(run)["psl_id"])), "8 hours at $25.00", "Hours worked")

	// A week on a payslip stays as it is. A payslip that is left out frees it.
	a.perform("return_hours", "timesheets", first, `,"tms_answer":"Too late"`, 409)
	has(t, a.get("/timesheets/"+first), "8 hours are on a payslip")
	a.token = "maya"
	a.perform("approve_hours", "timesheets", second, "", 200)
	a.token = "people"
	a.perform("redo_payslip", "payslips", fmt.Sprint(slip(run)["psl_id"]), "", 200)
	a.is("hours after making it again", slip(run)["psl_worked"], 14)
	a.is("pay after making it again", slip(run)["psl_gross"], 350)
	a.perform("skip_payslip", "payslips", fmt.Sprint(slip(run)["psl_id"]), "", 200)
	a.is("hours that wait again", a.entry("timesheets", first)["tms_paid"], 0)
	a.perform("add_payslip", "pay_runs", run, `,"psl_emp_fk":`+id, 200)
	a.is("hours on one more payslip", slip(run)["psl_worked"], 14)
	a.perform("approve_run", "pay_runs", run, "", 200)

	next := a.made("pay_runs", "pyr", `{"pyr_name":"January 2027","pyr_from":"2027-01-01","pyr_until":"2027-01-31","pyr_date":"2027-01-29"}`)
	a.perform("prepare_run", "pay_runs", next, "", 200)
	a.is("nothing is paid twice", slip(next)["psl_worked"], 0)
	a.token = "admin"
	a.peopleAgree()

	// A cancelled run gives its hours back.
	a.token = "people"
	a.perform("reopen_run", "pay_runs", run, "", 200)
	a.perform("cancel_run", "pay_runs", run, "", 200)
	a.is("hours of a cancelled run", a.entry("timesheets", second)["tms_paid"], 0)
	a.perform("return_hours", "timesheets", second, `,"tms_answer":"Which site?"`, 200)
	a.token = "sam"
	lacks(t, a.get("/api/pay_hours"), "Ada")
}

func TestExpenses(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "sam"
	id := a.made("expense_claims", "exc", `{"exc_name":"Visit to Camden","exc_date":"2026-12-21","expense_lines":[{"exl_date":"2026-12-21","exl_exk_fk":2,"exl_name":"To Camden and back","exl_distance":100},{"exl_date":"2026-12-21","exl_exk_fk":4,"exl_name":"Lunch","exl_amount":30}]}`)
	a.is("total", a.entry("expense_claims", id)["exc_total"], 100)
	has(t, a.do("POST", "/api/expense_claims", `{"exc_name":"Nothing","expense_lines":[{"exl_exk_fk":1,"exl_name":"Zero"}]}`, 422), "line 1: Enter an amount")
	a.perform("hand_in_claim", "expense_claims", id, "", 200)
	a.perform("approve_claim", "expense_claims", id, "", 403)
	a.token = "noah"
	a.perform("book_claim", "expense_claims", id, "", 409)
	a.token = "maya"
	a.perform("return_claim", "expense_claims", id, `,"exc_answer":"With whom?"`, 200)
	a.token = "sam"
	a.perform("hand_in_claim", "expense_claims", id, "", 200)
	a.token = "maya"
	a.perform("approve_claim", "expense_claims", id, "", 200)
	a.token = "noah"
	a.perform("book_claim", "expense_claims", id, "", 200)
	a.token = "admin"
	a.peopleAgree()

	// An advance is paid, covers a part, and the rest comes back.
	a.token = "sam"
	money := a.made("advances", "adv", `{"adv_name":"Trip","adv_amount":80,"adv_date":"2026-12-21"}`)
	a.token = "maya"
	a.perform("approve_advance", "advances", money, "", 200)
	a.token = "noah"
	paid := `,"pay_date":"2026-12-22","pay_bnk_fk":1,"pay_reference":"T-`
	a.perform("pay_advance", "advances", money, paid+`1"`, 200)
	a.perform("cover_claim", "expense_claims", id, `,"adu_adv_fk":`+money+`,"adu_amount":90,"adu_date":"2026-12-22"`, 422)
	a.perform("cover_claim", "expense_claims", id, `,"adu_adv_fk":`+money+`,"adu_amount":60,"adu_date":"2026-12-22"`, 200)
	a.token = "admin"
	a.peopleAgree()
	a.token = "noah"
	a.is("due", a.entry("expense_claims", id)["exc_due"], 40)
	a.perform("pay_claim", "expense_claims", id, paid+`2"`, 200)
	a.is("state", a.entry("expense_claims", id)["exc_status"], "Paid")
	a.perform("return_advance", "advances", money, paid+`3","pay_amount":20`, 200)
	a.is("state", a.entry("advances", money)["adv_status"], "Settled")
	a.token = "admin"
	a.peopleAgree()
	a.bankAgrees()
	has(t, a.get("/app/print/expense_claims/"+id), "Visit to Camden", "$40.00")
}

func TestPayroll(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "people"
	// A rule is checked when it is written, before it reaches a payslip.
	a.do("POST", "/api/pay_components", `{"pac_name":"Wrong","pac_code":"wrong","pac_kind":"Deduction","pac_rule":"salary *"}`, 422)
	a.do("POST", "/api/pay_components", `{"pac_name":"Round","pac_code":"round","pac_kind":"Deduction","pac_rule":"round * 2"}`, 422)
	a.do("POST", "/api/pay_components", `{"pac_name":"Unknown","pac_code":"unknown","pac_kind":"Deduction","pac_rule":"height * 2"}`, 422)
	has(t, a.get("/pay_components?salary=6000&hours=40&share=1"), "$4,860.00", "no built-in tax tables")
	a.made("salaries", "sal", `{"sal_emp_fk":3,"sal_from":"2027-01-01","sal_amount":6000}`)
	has(t, a.get("/create?resource=pay_runs"), `value="`+clock().Format("2006-01")+`-01"`)
	run := a.made("pay_runs", "pyr", `{"pyr_name":"January 2027","pyr_from":"2027-01-01","pyr_until":"2027-01-31","pyr_date":"2027-01-29"}`)
	a.perform("approve_run", "pay_runs", run, "", 409)
	a.perform("prepare_run", "pay_runs", run, "", 200)
	slip := map[string]any{}
	n := 0
	for _, x := range a.rows("payslips") {
		if fmt.Sprint(x["psl_pyr_fk"]) == run {
			n++
			if x["psl_emp_fk"] == 3.0 {
				slip = x
			}
		}
	}
	id := fmt.Sprint(slip["psl_id"])
	a.is("raise counts from January", slip["psl_salary"], 6000)
	if slip["psl_gross"].(float64)-slip["psl_off"].(float64) != slip["psl_net"].(float64) || n < 7 {
		t.Fatal(n, slip)
	}
	// Half a month, and the rules follow.
	a.do("PATCH", "/api/payslips/"+id, fmt.Sprintf(`{"psl_version":%v,"psl_share":0.5}`, slip["psl_version"]), 200)
	if got := a.entry("payslips", id)["psl_gross"].(float64); got >= slip["psl_gross"].(float64) {
		t.Fatalf("half a month still pays %v", got)
	}
	a.perform("skip_payslip", "payslips", id, "", 200)
	a.is("people paid", a.entry("pay_runs", run)["pyr_slips"], n-1)

	// Before it is approved nobody else sees a payslip, and then only their own.
	a.token = "maya"
	for _, x := range a.rows("payslips") {
		if x["psl_emp_fk"] != 2.0 || x["psl_status"] == "Draft" {
			t.Fatalf("maya sees %v", x)
		}
	}
	a.do("GET", "/api/pay_runs", "", 404)
	a.token = "noah"
	a.perform("pay_run", "pay_runs", run, `,"pay_date":"2027-01-29","pay_bnk_fk":1,"pay_reference":"W-1"`, 409)
	a.token = "people"
	a.perform("approve_run", "pay_runs", run, "", 200)
	a.do("PATCH", "/api/payslips/"+id, `{"psl_version":3,"psl_share":1}`, 409)
	a.token = "admin"
	a.peopleAgree()
	a.token = "people"
	a.perform("reopen_run", "pay_runs", run, "", 200)
	a.token = "admin"
	a.peopleAgree()
	a.token = "people"
	a.perform("approve_run", "pay_runs", run, "", 200)
	a.token = "noah"
	a.perform("pay_run", "pay_runs", run, `,"pay_date":"2027-01-29","pay_bnk_fk":1,"pay_reference":"W-1"`, 200)
	for _, x := range a.rows("payslips") {
		if x["psl_emp_fk"] != 4.0 {
			t.Fatalf("finance sees the payslip %v", x["psl_name"])
		}
	}
	a.do("GET", "/api/salaries/2", "", 404)
	has(t, a.get("/pay_runs/"+run), "Personnel sees the single payslips")
	lacks(t, a.get("/api/postings"), "Luis", "Elena")
	a.token = "admin"
	a.peopleAgree()
	a.bankAgrees()
}

// Pay and personal data stay out of every way to read them.
func TestPrivatePay(t *testing.T) {
	apart(t)
	a := openPeople(t)
	for _, token := range []string{"maya", "sam", "noah", "alex"} {
		a.token = token
		me := map[string]float64{"maya": 2, "sam": 3, "noah": 4, "alex": 1}[token]
		for route, field := range map[string]string{"personal": "prs_emp_fk", "salaries": "sal_emp_fk", "payslips": "psl_emp_fk"} {
			for _, x := range a.rows(route) {
				if x[field] != me {
					t.Fatalf("%s sees %s of %v", token, route, x[field])
				}
			}
		}
		lacks(t, a.get("/api/employees"), "emp_birth", "emp_hours", "emp_reason", "emp_contract", "emp_status")
		has(t, a.get("/me"), "Payslips", "Personal file")
		for _, path := range []string{"/employees/8", "/search?q=Elena", "/search?q=Marco", "/home", "/inbox"} {
			lacks(t, a.get(path), "$2,900", "Station Road", "Marco Rossi", "Moves to another city")
		}
		a.do("GET", "/api/pay_components", "", 404)
		a.do("GET", "/app/print/payslips/8", "", 404)
		slips := map[any]bool{}
		for _, x := range a.rows("payslips") {
			slips[x["psl_id"]] = true
		}
		for _, x := range a.rows("payslip_lines") {
			if !slips[x["pyl_psl_fk"]] {
				t.Fatalf("%s sees a line of another payslip: %v", token, x)
			}
		}
	}
	a.token = "sam"
	lacks(t, a.get("/export/salaries"), "Maya", "Elena", "Luis")
	a.token = "people"
	lacks(t, a.do("GET", "/projects", "", 404), "$")
	lacks(t, a.get("/api/projects"), "prj_spent", "prj_margin")
	if !strings.Contains(a.get("/employees/8"), "Station Road") {
		t.Fatal("personnel must see the file")
	}
}

func TestUpgradeToPeople(t *testing.T) {
	apart(t)
	data, e := os.ReadFile("testdata/before-people.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(file, data, 0600)
	for _, first := range []bool{true, false} {
		a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
		if !first {
			if x := a.rows("employees"); len(x) != 1 || x[0]["emp_status"] != "Active" {
				t.Fatal(x)
			}
			a.peopleAgree()
			continue
		}
		for _, p := range []string{"/me", "/employees", "/departments", "/away", "/leave", "/leave_rights", "/leave_types", "/timesheets", "/time", "/timesheet", "/person_rates", "/expense_claims", "/expense_categories", "/advances", "/pay_runs", "/pay_components", "/salaries", "/payslips", "/checklists", "/home", "/inbox", "/projects/1", "/assets/1", "/ledger", "/payments", "/help"} {
			a.get(p)
		}
		a.peopleAgree()
		a.assetsAgree()
		// The new accounts and the first pay rule are there from the start.
		if x := a.entry("pay_components", "1"); x["pac_code"] != "base" {
			t.Fatal(x)
		}
		a.made("employees", "emp", `{"emp_name":"Alex Morgan","emp_usr_fk":1,"emp_start":"2020-01-01"}`)
		a.perform("start_employee", "employees", "1", "", 200)
		a.made("salaries", "sal", `{"sal_emp_fk":1,"sal_from":"2026-01-01","sal_amount":5000}`)
		run := a.made("pay_runs", "pyr", `{"pyr_name":"December 2026","pyr_from":"2026-12-01","pyr_until":"2026-12-31","pyr_date":"2026-12-22"}`)
		a.perform("prepare_run", "pay_runs", run, "", 200)
		a.perform("approve_run", "pay_runs", run, "", 200)
		a.is("net", a.entry("pay_runs", run)["pyr_net"], 5000)
		a.peopleAgree()
	}
}
