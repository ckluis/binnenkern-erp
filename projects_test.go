package erp_test

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// A project runs from a won deal or an order to its invoice. Hours, purchases
// and finished tasks are billed once, and the money stays with those who may
// see it.
func TestProjects(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), HoldSchedules: true, DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "controller", User: 4, Role: "finance", Secret: "finance"},
		{Login: "seller", User: 1, Role: "sales", Secret: "sales", Purposes: []string{"sales"}},
		{Login: "lead", User: 2, Role: "project_manager", Secret: "lead"},
		{Login: "team", User: 3, Role: "team", Secret: "team"},
		{Login: "purchasing", User: 2, Role: "buyer", Secret: "buyer"},
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
	}
	day := func(days int) string { return clock().UTC().AddDate(0, 0, days).Format(time.DateOnly) }
	a := open(t, o)

	// From a won deal, once.
	a.token = "sales"
	has(t, a.get("/opportunities/110"), "Start project")
	a.perform("start_deal_project", "opportunities", "110", `,"prj_name":"Rollout","prj_prd_fk":3,"prj_end":"`+day(40)+`"`, 200)
	named := func(name string) string {
		for _, x := range a.rows("projects") {
			if x["prj_name"] == name {
				return fmt.Sprint(x["prj_id"])
			}
		}
		t.Fatal("no project ", name)
		return ""
	}
	deal := named("Rollout")
	a.token = "admin"
	page := a.get("/api/projects/" + deal)
	has(t, page, `"prj_status":"Planned"`, `"prj_opp_fk":110`, `"prj_hourly":true`)
	lacks(t, a.get("/opportunities/110"), "Start project")
	has(t, a.get("/opportunities/110"), "Rollout")

	// The project manager sets the terms and the plan.
	a.token = "lead"
	a.do("PATCH", "/api/projects/"+deal, `{"prj_version":1,"prj_rate":150,"prj_budget":1000,"prj_budget_hours":20,"prj_rebill":true,"prj_markup":20,"prj_rhythm":"Every month"}`, 200)
	a.do("PATCH", "/api/projects/"+deal, `{"prj_version":2,"prj_status":"Completed"}`, 422)
	task := func(name, more string) string {
		return idIn(t, a.do("POST", "/api/tasks", `{"tsk_name":"`+name+`","tsk_prj_fk":`+deal+`,"tsk_usr_owner_fk":3`+more+`}`, 200))
	}
	first := task("Prepare", `,"tsk_start":"`+day(0)+`","tsk_dueDate":"`+day(1)+`"`)
	second := task("Install", `,"tsk_start":"`+day(5)+`","tsk_dueDate":"`+day(6)+`","tsk_tsk_after_fk":`+first+`,"tsk_amount":500`)
	a.do("POST", "/api/tasks", `{"tsk_name":"Elsewhere","tsk_prj_fk":1,"tsk_dueDate":"`+day(9)+`","tsk_tsk_after_fk":`+first+`}`, 422)
	a.do("PATCH", "/api/tasks/"+first, `{"tsk_version":1,"tsk_dueDate":"`+day(12)+`"}`, 200)
	if x := a.rows("tasks"); true {
		for _, row := range x {
			if fmt.Sprint(row["tsk_id"]) == second && row["tsk_start"].(string) <= day(12) {
				t.Fatal("the next task did not move along")
			}
		}
	}
	a.perform("activate_project", "projects", deal, "", 200)

	// The team sees the work and writes hours, and no money.
	a.token = "team"
	page = a.get("/projects/" + deal)
	has(t, page, "Prepare", "Timeline", "Board")
	lacks(t, page, "Expected margin", "Invoiced", "$", "Draft invoice")
	lacks(t, a.get("/api/projects/"+deal), "prj_spent", "prj_rate", "prj_margin")
	lacks(t, a.get("/api/time"), "tim_price", "tim_cost", `"tim_usr_fk":4`)
	lacks(t, a.get("/api/products"), "prd_cost", "prd_price")
	lacks(t, a.get("/tasks"), "Reconfirm close date")
	a.do("GET", "/api/invoices", "", 404)
	a.perform("log_time", "tasks", first, `,"tim_date":"`+day(0)+`","tim_hours":2.5,"tim_note":"Cables"`, 200)
	monday := clock().UTC()
	for monday.Weekday() != time.Monday {
		monday = monday.AddDate(0, 0, -1)
	}
	start := monday.AddDate(0, 0, -7).Format(time.DateOnly)
	key := deal + "-" + second + "-0-0"
	// The hours of that week were handed in, so the manager opens them again.
	has(t, a.perform("log_time", "tasks", first, `,"tim_date":"`+start+`","tim_hours":1`, 422), "handed in")
	crew := a.token
	a.token = "admin"
	for _, x := range a.rows("timesheets") {
		if x["tms_usr_fk"] == 3.0 && x["tms_status"] == "Handed in" {
			a.perform("return_hours", "timesheets", fmt.Sprint(x["tms_id"]), `,"tms_answer":"Add the install"`, 200)
		}
	}
	a.token = crew
	has(t, a.get("/timesheet?start="+start+"&add="+key), "Install", "Rollout")
	row := deal + "-" + second + "-3-0"
	week := url.Values{"start": {start}, "row": {row}, "cell." + row + ".0": {"7:30"}, "was." + row + ".0": {""}, "cell." + row + ".1": {"1,5"}, "was." + row + ".1": {""}}
	a.form("/api/week/time", "application/x-www-form-urlencoded", strings.NewReader(week.Encode()), 200)
	has(t, a.get("/timesheet?start="+start), "7.5", "1.5", `data-adds="all">`)
	a.form("/api/week/time", "application/x-www-form-urlencoded", strings.NewReader(week.Encode()), 409)
	a.do("POST", "/api/time", `{"tim_usr_fk":4,"tim_prj_fk":`+deal+`,"tim_hours":1}`, 403)
	a.do("POST", "/api/time", `{"tim_prj_fk":5,"tim_hours":1}`, 422)

	// A purchase for the project becomes a cost with a markup.
	a.token = "finance"
	lacks(t, a.get("/export/tasks"), "Reconfirm close date")
	bill := idIn(t, a.do("POST", "/api/bills", `{"bil_name":"Lift hire","bil_sup_fk":1,"bil_prj_fk":`+deal+`,"bil_due":"`+day(20)+`","bill_lines":[{"bll_name":"Lift","bll_quantity":1,"bll_price":100,"bll_lac_fk":6000}]}`, 200))
	has(t, a.get("/api/projects/"+deal), `"prj_purchased":0`)
	a.perform("post_bill", "bills", bill, "", 200)
	page = a.get("/api/projects/" + deal)
	// 11.5 hours at 95 cost 1092.50 and bring 1725.
	has(t, page, `"prj_hours":11.5`, `"prj_labor":1092.5`, `"prj_purchased":100`, `"prj_spent":1192.5`, `"prj_over":192.5`, `"prj_ready":120`, `"prj_waiting":1725`, `"prj_margin":652.5`)
	has(t, a.get("/projects/"+deal+"?tab=money"), "Hours that wait for approval")
	a.approved("admin")
	has(t, a.get("/api/projects/"+deal), `"prj_ready":1845`, `"prj_waiting":0`, `"prj_margin":652.5`)
	a.token = "admin"
	has(t, a.get("/inbox?source=projects_over"), "Rollout")

	// Somebody who leads a project keeps its first plan. Who cannot change it
	// does not.
	a.token = "lead"
	has(t, a.get("/projects/"+deal+"?tab=plan&path=critical"), "Keep these dates", `class="plan chain"`, `data-tie="Blocks"`)
	a.do("POST", "/api/timelines/tasks", `{"of":`+deal+`,"do":"keep"}`, 200)
	has(t, a.get("/projects/"+deal+"?tab=plan"), "As in the first plan", `class="firstplan"`, "Remove the first plan")
	a.do("POST", "/api/timelines/tasks", `{"of":`+deal+`,"do":"forget"}`, 200)
	has(t, a.get("/projects/"+deal), "Kept the dates as the first plan", "Removed the first plan")

	// Only finished work with an amount joins the hours and the purchase.
	a.token = "lead"
	has(t, a.get("/projects/"+deal), "Draft invoice", "over budget")
	for _, x := range []string{"?tab=plan", "?tab=board", "?tab=time", "?tab=money", "?tab=edit"} {
		has(t, a.get("/projects/"+deal+x), "Rollout")
	}
	a.perform("complete_task", "tasks", second, "", 200)
	bills := func(until string, status int) string {
		return a.perform("bill_project", "projects", deal, `,"inv_until":"`+until+`"`, status)
	}
	bills(day(0), 200)
	a.token = "finance"
	var inv string
	for _, x := range a.rows("invoices") {
		if fmt.Sprint(x["inv_prj_fk"]) == deal {
			inv = fmt.Sprint(x["inv_id"])
			if x["inv_amount"] != 2345.0 || x["inv_status"] != "Draft" {
				t.Fatal(x)
			}
		}
	}
	has(t, a.get("/api/projects/"+deal), `"prj_ready":0`, `"prj_drafted":2345`)
	bills(day(0), 409)
	page = a.get("/invoices/" + inv)
	has(t, page, "Hours on this invoice", "Cables", "Lift", "Install", "Rollout")
	has(t, a.get("/app/print/invoices/"+inv+"?format=html"), "PDF")
	entry := ""
	for _, x := range a.rows("time") {
		if fmt.Sprint(x["tim_inv_fk"]) == inv {
			entry = fmt.Sprint(x["tim_id"])
		}
	}
	a.token = "lead"
	has(t, a.get("/time/"+entry), "On a draft")
	a.do("PATCH", "/api/time/"+entry, fmt.Sprintf(`{"tim_version":%v,"tim_hours":9}`, a.entry("time", entry)["tim_version"]), 422)

	// Cancelling the draft gives everything back. A posted invoice keeps it.
	a.token = "finance"
	a.perform("cancel_invoice", "invoices", inv, "", 200)
	has(t, a.get("/api/projects/"+deal), `"prj_ready":2345`, `"prj_drafted":0`)
	// Hours after the chosen day wait for the next invoice.
	bills(day(-60), 200)
	has(t, a.get("/api/projects/"+deal), `"prj_drafted":620`, `"prj_ready":1725`)
	bills(day(0), 200)
	bills(day(0), 409)
	for _, x := range a.rows("invoices") {
		if fmt.Sprint(x["inv_prj_fk"]) == deal && x["inv_status"] == "Draft" {
			a.perform("post_invoice", "invoices", fmt.Sprint(x["inv_id"]), "", 200)
			inv = fmt.Sprint(x["inv_id"])
		}
	}
	has(t, a.get("/api/projects/"+deal), `"prj_ready":0`, `"prj_billed":2345`, `"prj_drafted":0`)

	// A project from an order leaves the billing to the order.
	a.token = "sales"
	made := a.do("POST", "/api/orders", `{"sor_name":"Fit-out","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":3,"sol_quantity":4,"sol_price":200}]}`, 200)
	order := regexp.MustCompile(`"sor_id":([0-9]+)`).FindStringSubmatch(made)[1]
	a.perform("start_order_project", "orders", order, `,"prj_name":"Fit-out","prj_prd_fk":3,"prj_end":"`+day(30)+`"`, 200)
	from := named("Fit-out")
	page = a.get("/api/projects/" + from)
	has(t, page, `"prj_sor_fk":`+order, `"prj_hourly":false`, `"prj_price":800`)
	lacks(t, page, "prj_spent", "prj_margin")
	has(t, a.get("/api/orders/"+order), `"sor_prj_fk":`+from)
	lacks(t, a.get("/projects/"+from), "Expected margin", "What it costs")
	a.token = "admin"
	a.perform("book_order", "orders", order, "", 200)
	a.perform("release_order", "orders", order, "", 200)
	a.perform("deliver_order", "orders", order, `,"dlv_date":"`+day(0)+`"`, 200)
	has(t, a.get("/api/projects/"+from), `"prj_ready":0`)
	lacks(t, a.get("/api/projects/"+from), `"prj_billed":0`)

	// Closed projects take no hours, and can go on again.
	a.token = "lead"
	a.perform("complete_project", "projects", deal, "", 200)
	a.token = "team"
	a.perform("log_time", "tasks", first, `,"tim_date":"`+day(0)+`","tim_hours":1`, 422)
	a.token = "lead"
	a.perform("reopen_project", "projects", deal, "", 200)
	a.perform("hold_project", "projects", deal, "", 200)
	for _, x := range []string{"/projects?mode=plan", "/projects?scope=on_hold", "/tasks?mode=board", "/tasks?mode=plan&zoom=days", "/time?scope=invoiced", "/create?resource=time", "/create?resource=projects", "/home", "/schedules"} {
		a.get(x)
	}
}

// Data from before projects opens, and its deal tasks and documents work on.
func TestUpgradeToProjects(t *testing.T) {
	apart(t)
	data, e := os.ReadFile("testdata/before-projects.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(file, data, 0600)
	for _, first := range []bool{true, false} {
		a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
		if first {
			has(t, a.get("/tasks"), "Call about the visit", "To do")
			for _, page := range []string{"/home", "/projects", "/timesheet", "/tasks?mode=board", "/tasks?mode=plan", "/invoices", "/bills/1", "/orders/1"} {
				a.get(page)
			}
			id := idIn(t, a.do("POST", "/api/projects", `{"prj_name":"First one","prj_acc_fk":1,"prj_prd_fk":3}`, 200))
			a.do("POST", "/api/time", `{"tim_usr_fk":1,"tim_prj_fk":`+id+`,"tim_hours":2}`, 200)
			a.perform("bill_project", "projects", id, `,"inv_until":"`+clock().UTC().Format(time.DateOnly)+`"`, 409)
			a.approved(a.token)
			a.perform("bill_project", "projects", id, `,"inv_until":"`+clock().UTC().Format(time.DateOnly)+`"`, 200)
			continue
		}
		has(t, a.get("/projects"), "First one", "Planned")
		has(t, a.get("/invoices?scope=draft"), "First one", "Site visit")
	}
}
