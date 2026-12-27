package erp_test

import (
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

const mailSecret = "only the mail server and the test know"

// letter hands over an email like a mail server does.
func (a *suite) letter(from, subject, key, answers, text string, status int) string {
	a.t.Helper()
	return a.letterTo(from, "office@fieldwork.example", subject, key, answers, text, status)
}

func (a *suite) letterTo(from, to, subject, key, answers, text string, status int) string {
	a.t.Helper()
	raw := "From: " + from + "\r\nTo: " + to + "\r\nSubject: " + subject + "\r\nMessage-ID: <" + key + "@test.example>\r\n"
	if answers != "" {
		raw += "In-Reply-To: <" + answers + ">\r\n"
	}
	raw += "\r\n" + text + "\r\n"
	r := httptest.NewRequest("POST", "http://localhost/api/mail/incoming", strings.NewReader(raw))
	stamp, signature := bk.Sign(mailSecret, []byte(raw), time.Now())
	if status == 401 {
		signature = strings.Repeat("0", 64)
	}
	r.Header.Set("X-BK-Time", stamp)
	r.Header.Set("X-BK-Signature", signature)
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	if w.Code != status {
		a.t.Fatalf("an email from %s returned %d, wanted %d: %s", from, w.Code, status, w.Body.String())
	}
	return w.Body.String()
}

// ownID is idIn for a record that comes with its lines.
func ownID(t *testing.T, prefix, text string) string {
	t.Helper()
	_, rest, ok := strings.Cut(text, `"`+prefix+`_id":`)
	if !ok {
		t.Fatal(text)
	}
	return rest[:strings.IndexAny(rest, ",}")]
}

// An issue runs from an email to its solution and its invoice, and its clocks
// follow the agreement of the customer.
func TestSupport(t *testing.T) {
	apart(t)
	now := clock().UTC()
	o := bk.Options{Now: clock, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), HoldSchedules: true, DatabaseURL: os.Getenv("BK_COMMERCE_DB"),
		Mailer: &bk.Mailer{Folder: t.TempDir(), From: "office@fieldwork.example", Incoming: mailSecret}}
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
		{Login: "helper", User: 3, Role: "support", Secret: "support", Purposes: []string{"sales"}},
		{Login: "second", User: 2, Role: "support", Secret: "second", Purposes: []string{"sales"}},
		{Login: "controller", User: 4, Role: "finance", Secret: "finance"},
		{Login: "seller", User: 1, Role: "sales", Secret: "sales", Purposes: []string{"sales"}},
		{Login: "team", User: 3, Role: "team", Secret: "team"},
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
	}
	day := func(days int) string { return now.AddDate(0, 0, days).Format(time.DateOnly) }
	a := open(t, o)
	named := func(name string) map[string]any {
		t.Helper()
		for _, x := range a.rows("issues") {
			if x["iss_name"] == name {
				return x
			}
		}
		t.Fatal("no issue ", name)
		return nil
	}
	issue := func(id string) map[string]any { return a.one("/api/issues/" + id) }
	want := func(id string, pairs ...any) {
		t.Helper()
		x := issue(id)
		for i := 0; i < len(pairs); i += 2 {
			if fmt.Sprint(x[pairs[i].(string)]) != fmt.Sprint(pairs[i+1]) {
				t.Fatalf("%s of issue %s is %v, wanted %v", pairs[i], id, x[pairs[i].(string)], pairs[i+1])
			}
		}
	}

	// An email opens an issue for the customer the address belongs to.
	a.token = "support"
	a.letter("Theo Kim <theo.kim@orbitlabs.example>", "The alarm is silent", "one", "", "It beeped until Monday.\n\nTheo", 401)
	a.letter("Theo Kim <theo.kim@orbitlabs.example>", "The alarm is silent", "one", "", "It beeped until Monday.\n\nTheo", 200)
	a.letter("Theo Kim <theo.kim@orbitlabs.example>", "The alarm is silent", "one", "", "It beeped until Monday.\n\nTheo", 200)
	id := fmt.Sprint(named("The alarm is silent")["iss_id"])
	if n := strings.Count(a.get("/api/issues"), "The alarm is silent"); n != 1 {
		t.Fatalf("the same email opened %d issues", n)
	}
	// Premium counts day and night, so the hours need no opening hours here.
	want(id, "iss_acc_fk", 4, "iss_svl_fk", 2, "iss_source", "Email", "iss_status", "Open", "iss_answer_hours", 4, "iss_solve_hours", 24, "iss_answer_state", "Running", "iss_usr_fk", nil)
	if !a.inbox().has("issues_unassigned/" + id) {
		t.Fatal("nobody hears of the new issue")
	}
	has(t, a.get("/issues/"+id), "It beeped until Monday.", "Take it", "Nobody has taken it")

	// A sender nobody knows gets an issue too, on the standard level.
	a.letter("New Person <new@elsewhere.example>", "Do you repair scales?", "two", "", "We have four.", 200)
	stranger := fmt.Sprint(named("Do you repair scales?")["iss_id"])
	want(stranger, "iss_acc_fk", nil, "iss_svl_fk", 1)
	has(t, a.get("/issues/"+stranger), "We do not know this address")

	// Higher priority shortens the time, also after the start.
	a.perform("take_issue", "issues", id, "", 200)
	want(id, "iss_usr_fk", 3)
	a.perform("take_issue", "issues", id, "", 409)
	a.do("PATCH", "/api/issues/"+id, fmt.Sprintf(`{"iss_version":%v,"iss_priority":"Urgent"}`, issue(id)["iss_version"]), 200)
	want(id, "iss_answer_hours", 0.5, "iss_solve_hours", 4)
	a.token = "second"
	a.perform("assign_issue", "issues", id, `,"iss_usr_fk":2`, 200)
	a.token = "support"
	a.perform("assign_issue", "issues", id, `,"iss_usr_fk":3`, 200)

	// An answer stops the first clock and rests the second one.
	has(t, a.get("/issues/"+id), "theo.kim@orbitlabs.example", "Ask for more details", "Wait for their answer")
	a.email(200, "about", "issues/"+id, "to", "theo.kim@orbitlabs.example", "subject", "Re: The alarm is silent [ISS-"+id+"]", "body", "Is the light green?", "then", "answer_issue", "do", "send")
	want(id, "iss_status", "Waiting", "iss_answer_state", "Met", "iss_solve_state", "Paused", "iss_solve_due", nil)
	has(t, a.get("/issues?scope=waiting"), "The alarm is silent")

	// What the customer writes back lands in the same issue.
	a.letter("Theo Kim <theo.kim@orbitlabs.example>", "Re: The alarm is silent [ISS-"+id+"]", "three", "", "It is orange.\n\nOn Monday Sam wrote:\n> Is the light green?", 200)
	want(id, "iss_status", "Open", "iss_solve_state", "Running", "iss_answer_state", "Met")
	page := a.get("/issues/" + id)
	has(t, page, "It is orange.")
	has(t, a.get("/inbox"), "The alarm is silent")

	// Someone else cannot write into the issue with its number alone.
	a.letter("Stranger <x@elsewhere.example>", "Re: The alarm is silent [ISS-"+id+"]", "four", "", "Let me in.", 200)
	lacks(t, a.get("/issues/"+id), "Let me in.")

	// Tasks and hours belong to the issue.
	a.do("POST", "/api/tasks", `{"tsk_name":"Bring a new buzzer","tsk_about":"issues/`+id+`","tsk_usr_owner_fk":3,"tsk_dueDate":"`+day(1)+`"}`, 200)
	a.do("POST", "/api/tasks", `{"tsk_name":"Nowhere","tsk_about":"issues/99999","tsk_usr_owner_fk":3,"tsk_dueDate":"`+day(1)+`"}`, 422)
	has(t, a.get("/issues/"+id), "Bring a new buzzer")
	a.do("PATCH", "/api/issues/"+id, fmt.Sprintf(`{"iss_version":%v,"iss_billable":true}`, issue(id)["iss_version"]), 200)
	a.perform("log_issue_time", "issues", id, `,"tim_date":"`+day(0)+`","tim_hours":1.5,"tim_prd_fk":3,"tim_note":"Looked at the buzzer"`, 200)
	week := now
	for week.Weekday() != time.Monday {
		week = week.AddDate(0, 0, -1)
	}
	start := week.Format(time.DateOnly)
	row := "0-0-3-" + id
	column := fmt.Sprint((int(now.Weekday()) + 6) % 7)
	has(t, a.get("/timesheet?start="+start), "The alarm is silent")
	a.form("/api/week/time", "application/x-www-form-urlencoded", strings.NewReader(url.Values{"start": {start}, "row": {row}, "cell." + row + "." + column: {"2"}, "was." + row + "." + column: {"1.5"}}.Encode()), 200)
	want(id, "iss_hours", 2)
	a.do("POST", "/api/time", `{"tim_hours":1}`, 422)

	// Solving stops the clock. The customer can still come back.
	a.perform("solve_issue", "issues", id, "", 422)
	a.perform("solve_issue", "issues", id, `,"iss_solution":"New buzzer"`, 200)
	want(id, "iss_status", "Solved", "iss_solve_state", "Met", "iss_solved", day(0))
	a.letter("Theo Kim <theo.kim@orbitlabs.example>", "Re: The alarm is silent [ISS-"+id+"]", "five", "", "Silent again.", 200)
	want(id, "iss_status", "Open", "iss_solve_state", "Running")

	// One issue can cover another.
	double := idIn(t, a.do("POST", "/api/issues", `{"iss_name":"Alarm again","iss_acc_fk":4,"iss_eqp_fk":2}`, 200))
	want(double, "iss_prd_fk", 7, "iss_svl_fk", 2, "iss_source", "Phone")
	a.perform("merge_issue", "issues", double, `,"iss_iss_duplicate_fk":`+double, 422)
	a.perform("merge_issue", "issues", double, `,"iss_iss_duplicate_fk":`+id, 200)
	want(double, "iss_status", "Closed")
	a.perform("solve_issue", "issues", id, `,"iss_solution":"New cable"`, 200)
	has(t, a.get("/issues/"+double), "covers it")
	a.do("POST", "/api/issues", `{"iss_name":"Wrong owner","iss_acc_fk":5,"iss_eqp_fk":2}`, 422)

	// Finance bills the hours once and cannot read the customer's words.
	a.token = "finance"
	lacks(t, a.get("/issues/"+id), "Draft invoice")
	has(t, a.get("/issues/"+id), "waits for approval of the timesheet")
	a.approved("admin")
	page = a.get("/issues/" + id)
	has(t, page, "Draft invoice")
	lacks(t, page, "It is orange.", "theo.kim@", "Take it")
	a.perform("bill_issue", "issues", id, `,"inv_until":"`+day(0)+`"`, 200)
	has(t, a.get("/invoices?scope=draft"), "The alarm is silent")
	a.perform("bill_issue", "issues", id, `,"inv_until":"`+day(0)+`"`, 409)
	found, worth := false, 400.0
	if day(0) >= "2027-01-01" {
		// From then on Sam has a price of their own, 125 for an hour.
		worth = 250
	}
	for _, x := range a.rows("invoices") {
		if x["inv_name"] == "The alarm is silent" {
			found = x["inv_net"] == worth || x["inv_amount"] == worth
		}
	}
	if !found {
		t.Fatalf("two hours do not cost %v", worth)
	}
	a.do("POST", "/api/actions/solve_issue", `{"id":1,"version":1,"iss_solution":"x"}`, 403)

	// Sales opens issues and leaves the levels alone.
	a.token = "sales"
	has(t, a.get("/accounts/4"), "Issues")
	a.do("POST", "/api/issues", `{"iss_name":"They called me","iss_acc_fk":1}`, 200)
	a.do("POST", "/api/service_levels", `{"svl_name":"Gold"}`, 403)
	a.token = "team"
	a.do("GET", "/api/issues", "", 404)

	// Support sets up hours, levels and equipment.
	a.token = "support"
	hours := ownID(t, "cal", a.do("POST", "/api/calendars", `{"cal_name":"Weekend","calendar_days":[{"cdy_day":"Saturday","cdy_from":"10:00","cdy_to":"14:00"}],"calendar_closings":[{"ccl_date":"2030-01-05"}]}`, 200))
	level := ownID(t, "svl", a.do("POST", "/api/service_levels", `{"svl_name":"Weekend","svl_cal_fk":`+hours+`,"service_targets":[{"svt_priority":"Normal","svt_answer":2}]}`, 200))
	a.do("POST", "/api/calendars", `{"cal_name":"Backwards","calendar_days":[{"cdy_day":"Saturday","cdy_from":"14:00","cdy_to":"10:00"}]}`, 422)
	sold := idIn(t, a.do("POST", "/api/equipment", `{"eqp_name":"Docks","eqp_acc_fk":2,"eqp_prd_fk":9,"eqp_sold":"`+day(-10)+`","eqp_svl_fk":`+level+`,"eqp_covered":"`+day(20)+`"}`, 200))
	made := idIn(t, a.do("POST", "/api/issues", `{"iss_name":"Dock is loose","iss_acc_fk":2,"iss_eqp_fk":`+sold+`}`, 200))
	want(made, "iss_svl_fk", level, "iss_answer_hours", 2, "iss_solve_hours", nil, "iss_solve_due", nil)
	at, e := time.Parse(time.RFC3339, fmt.Sprint(issue(made)["iss_answer_due"]))
	if e != nil || !at.After(now) || at.Sub(now) > 9*24*time.Hour {
		t.Fatal("the weekend hours do not count: ", at, e)
	}
	if !a.inbox().has("agreements_ending/" + sold) {
		t.Fatal("the agreement ends unseen")
	}
	a.perform("end_agreement", "equipment", sold, "", 200)
	a.perform("retire_equipment", "equipment", sold, "", 200)
	a.perform("restore_equipment", "equipment", sold, "", 200)
	a.perform("open_maintenance", "equipment", "1", "", 200)
	if x := named("Maintenance of Temperature sensors"); x["iss_type"] != "Maintenance" || x["iss_source"] != "Planned" {
		t.Fatal(x)
	}
	// What was delivered with a warranty is on the list by itself.
	a.token = "admin"
	a.perform("deliver_order", "orders", "6", `,"dlv_date":"`+day(0)+`"`, 200)
	a.token = "support"
	kept := 0
	for _, x := range a.rows("equipment") {
		if x["eqp_sold"] == day(0) && x["eqp_dlv_fk"] != nil && x["eqp_until"] != nil && x["eqp_until"].(string) > day(300) {
			kept++
		}
	}
	if kept == 0 {
		t.Fatal("the delivery left no equipment")
	}
	has(t, a.get("/service"), "Response times")
	for _, p := range []string{"/issues?mode=board", "/issues", "/equipment/" + sold, "/calendars/" + hours, "/service_levels/" + level, "/home", "/create?resource=issues&iss_acc_fk=4", "/create?resource=calendars"} {
		lacks(t, a.get(p), "no value")
	}
	// The forms leave the level and the date to the usual ones.
	a.do("POST", "/actions/issues", "iss_name=From+the+form&iss_acc_fk=4&iss_svl_fk=&iss_priority=Normal&iss_type=Question&iss_source=Phone", 303)
	if x := named("From the form"); fmt.Sprint(x["iss_svl_fk"]) != "2" {
		t.Fatal(x)
	}
}

func TestUpgradeToSupport(t *testing.T) {
	apart(t)
	data, e := os.ReadFile("testdata/before-support.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(file, data, 0600)
	for _, first := range []bool{true, false} {
		a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
		if first {
			has(t, a.get("/tasks"), "Call about the racks")
			has(t, a.get("/api/time"), "Old hours")
			for _, p := range []string{"/home", "/issues", "/issues?mode=board", "/equipment", "/service", "/service_levels", "/calendars", "/timesheet", "/accounts/4", "/orders/6", "/projects/1"} {
				a.get(p)
			}
			hours := ownID(t, "cal", a.do("POST", "/api/calendars", `{"cal_name":"Shop","calendar_days":[{"cdy_day":"Monday","cdy_from":"09:00","cdy_to":"17:00"}]}`, 200))
			level := ownID(t, "svl", a.do("POST", "/api/service_levels", `{"svl_name":"Office","svl_cal_fk":`+hours+`,"service_targets":[{"svt_priority":"Normal","svt_answer":8,"svt_solve":40}]}`, 200))
			id := idIn(t, a.do("POST", "/api/issues", `{"iss_name":"First issue","iss_acc_fk":1,"iss_svl_fk":`+level+`}`, 200))
			has(t, a.get("/issues/"+id), "First answer")
			a.perform("log_issue_time", "issues", id, `,"tim_date":"`+clock().UTC().Format(time.DateOnly)+`","tim_hours":1,"tim_prd_fk":3`, 200)
			continue
		}
		has(t, a.get("/issues"), "First issue")
		has(t, a.get("/api/issues"), `"iss_hours":1`)
	}
}
