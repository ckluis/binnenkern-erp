package erp_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// latestOf is the newest record of a route that has these values.
func (a *suite) latestOf(route, id string, with map[string]any) map[string]any {
	a.t.Helper()
	var found map[string]any
	for _, x := range a.rows(route) {
		fits := true
		for key, value := range with {
			fits = fits && fmt.Sprint(x[key]) == fmt.Sprint(value)
		}
		if fits && (found == nil || x[id].(float64) > found[id].(float64)) {
			found = x
		}
	}
	if found == nil {
		a.t.Fatalf("no %s with %v", route, with)
	}
	return found
}

func (a *suite) unseen(route, action, id string, statuses ...int) {
	a.t.Helper()
	r := httptest.NewRequest("POST", "http://localhost/api/actions/"+action, strings.NewReader(`{"id":`+id+`,"version":1}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json")
	r.Header.Set("Authorization", "Bearer "+a.token)
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	for _, status := range statuses {
		if w.Code == status {
			return
		}
	}
	a.t.Fatalf("%s may %s %s/%s: %d %s", a.token, action, route, id, w.Code, w.Body.String())
}

// everywhere reads all places where somebody could come across a record.
func (a *suite) everywhere(paths ...string) string {
	a.t.Helper()
	var all strings.Builder
	for _, path := range paths {
		r := httptest.NewRequest("GET", "http://localhost"+path, nil)
		r.Header.Set("Accept", "application/json, text/html")
		r.Header.Set("Authorization", "Bearer "+a.token)
		w := httptest.NewRecorder()
		a.h.ServeHTTP(w, r)
		if w.Code >= http.StatusInternalServerError {
			a.t.Fatalf("%s %s: %.400s", a.token, path, a.do("GET", path, "", w.Code))
		}
		all.WriteString(w.Body.String())
	}
	return all.String()
}

// Somebody clocks in and out, corrects it, and the hours go to the manager.
func TestClock(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "sam"
	a.unseen("employees", "clock_in", "3", 409)
	has(t, a.get("/clock"), "You do not use the clock")
	a.token = "people"
	a.change("employees", 3, "emp", `"emp_clocks":true`, 200)
	a.perform("clock_in", "employees", "3", "", 403)

	a.token = "sam"
	has(t, a.get("/clock"), "You are not clocked in", "Clock in", "no place, no picture")
	a.perform("clock_in", "employees", "3", "", 200)
	a.perform("clock_in", "employees", "3", "", 422)
	x := a.latestOf("clockings", "clk_id", map[string]any{"clk_usr_fk": 3})
	id, week := fmt.Sprint(x["clk_id"]), fmt.Sprint(x["clk_tms_fk"])
	a.is("state", x["clk_status"], "Running")
	a.is("day", x["clk_date"], "2026-12-23")
	has(t, fmt.Sprint(x["clk_from"]), "12:")
	has(t, a.get("/clock"), "You are clocked in", "Clock out")
	a.is("running", a.entry("timesheets", week)["tms_running"], 1)
	a.perform("hand_in_hours", "timesheets", week, "", 409)
	a.token = "maya"
	a.perform("clock_out", "clockings", id, "", 403)
	a.token = "sam"
	a.perform("clock_out", "clockings", id, "", 200)
	a.perform("clock_out", "clockings", id, "", 409)

	// A correction needs a reason, and the manager sees that it was made.
	a.perform("correct_clocking", "clockings", id, `,"clk_date":"2026-12-23","clk_from":"08:00","clk_to":"12:00"`, 422)
	a.perform("correct_clocking", "clockings", id, `,"clk_date":"2026-12-23","clk_from":"08:00","clk_to":"12:00","clk_reason":"Started at the customer"`, 200)
	a.is("hours", a.entry("clockings", id)["clk_hours"], 4)
	a.is("source", a.entry("clockings", id)["clk_source"], "Corrected")
	more := func(from, to string, status int) {
		t.Helper()
		a.perform("add_clocking", "timesheets", week, `,"clk_date":"2026-12-23","clk_from":"`+from+`","clk_to":"`+to+`","clk_reason":"Forgot the clock"`, status)
	}
	more("11:30", "13:00", 422)
	more("12:30", "17:00", 200)
	more("18:00", "19:00", 200)
	extra := fmt.Sprint(a.latestOf("clockings", "clk_id", map[string]any{"clk_from": "18:00"})["clk_id"])
	a.perform("remove_clocking", "clockings", extra, `,"clk_reason":"Not worked"`, 200)
	a.do("PATCH", "/api/clockings/"+id, `{"clk_version":3,"clk_hours":40}`, 403)
	a.do("POST", "/api/clockings", `{"clk_usr_fk":3}`, 403)

	// Hours on projects do not count twice.
	a.do("POST", "/api/time", `{"tim_prj_fk":1,"tim_date":"2026-12-23","tim_hours":3}`, 200)
	x = a.entry("timesheets", week)
	a.is("on the clock", x["tms_clocked"], 8.5)
	a.is("hours of the week", x["tms_hours"], 8.5)
	if x["tms_written"].(float64) < 3 {
		t.Fatal(x["tms_written"])
	}
	has(t, a.get("/timesheets/"+week), "On the clock", "Forgot the clock", "The hours on the clock count")
	a.perform("hand_in_hours", "timesheets", week, "", 200)
	a.perform("remove_clocking", "clockings", id, `,"clk_reason":"No"`, 409)
	more("20:00", "21:00", 409)
	a.token = "maya"
	has(t, a.get("/timesheets/"+week), "Started at the customer", "Corrected", "Not worked")
	a.perform("approve_hours", "timesheets", week, "", 200)
	a.is("approved hours", a.entry("timesheets", week)["tms_hours"], 8.5)

	// Nothing but the time is kept.
	for key := range a.entry("clockings", id) {
		for _, word := range []string{"place", "photo", "location", "latitude", "device", "address"} {
			lacks(t, key, word)
		}
	}
	// The clock on the wall is the one of the company.
	a.token = "admin"
	a.change("company", 1, "cpy", `"cpy_zone":"America/New_York"`, 200)
	a.token = "people"
	a.perform("clock_in", "employees", "5", "", 200)
	has(t, fmt.Sprint(a.latestOf("clockings", "clk_id", map[string]any{"clk_usr_fk": 5})["clk_from"]), "07:")
	has(t, a.get("/clock"), "America/New_York")
}

// Clock times stay with the person, the managers and personnel.
func TestClockIsPrivate(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "people"
	a.change("employees", 3, "emp", `"emp_clocks":true`, 200)
	a.token = "sam"
	a.perform("clock_in", "employees", "3", "", 200)
	id := fmt.Sprint(a.latestOf("clockings", "clk_id", map[string]any{"clk_usr_fk": 3})["clk_id"])
	a.perform("clock_out", "clockings", id, "", 200)
	a.perform("correct_clocking", "clockings", id, `,"clk_date":"2026-12-23","clk_from":"08:07","clk_to":"12:00","clk_reason":"Zebra at the dentist"`, 200)
	for _, token := range []string{"sam", "maya", "alex", "people", "admin"} {
		a.token = token
		has(t, a.get("/api/clockings/"+id), "Zebra")
		has(t, a.get("/clockings/"+id), "Zebra")
	}
	// Priya reports to Alex. Neither Sam nor Maya sees those times.
	for _, token := range []string{"sam", "maya", "noah"} {
		a.token = token
		for _, x := range a.rows("clockings") {
			if token == "noah" || x["clk_usr_fk"] == 5.0 {
				t.Fatalf("%s sees %v", token, x)
			}
		}
		a.do("GET", "/api/clockings/1", "", 404)
	}
	a.token = "noah"
	a.do("GET", "/api/clockings/"+id, "", 404)
	a.unseen("clockings", "correct_clocking", id, 403, 404)
	a.unseen("clockings", "remove_clocking", id, 403, 404)
	lacks(t, a.everywhere("/clock", "/clockings", "/clockings/"+id, "/clockings?scope=today", "/api/clockings", "/export/clockings", "/app/print/clockings/"+id,
		"/search?q=zebra", "/api/commands?q=zebra", "/inbox", "/api/inbox", "/home", "/activity", "/me", "/roster", "/employees/3", "/api/activity/clockings/"+id, "/api/history/clockings/"+id), "Zebra", "08:07")
	lacks(t, a.rpc("tools/call", `{"name":"search_texts","arguments":{"words":"Zebra"}}`), "Zebra at")
}

func (a *suite) shift(body string) string {
	a.t.Helper()
	return a.made("work_shifts", "wsh", `{"wsh_tem_fk":2,`+body+`}`)
}
func (a *suite) roster(do, start, more string, status int) string {
	a.t.Helper()
	r := httptest.NewRequest("POST", "http://localhost/api/roster/work_shifts", strings.NewReader("do="+do+"&team=2&start="+start+more))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Accept", "application/json")
	r.Header.Set("Authorization", "Bearer "+a.token)
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	if w.Code != status {
		a.t.Fatalf("%s: %d %s", do, w.Code, w.Body.String())
	}
	return w.Body.String()
}

// The lead plans, the team sees it after publishing, and people swap.
func TestShifts(t *testing.T) {
	apart(t)
	a := openPeople(t)
	day := "2027-02-0"
	a.token = "sam"
	late := a.shift(`"wsh_date":"` + day + `1","wsh_sht_fk":2,"wsh_usr_fk":2`)
	x := a.entry("work_shifts", late)
	a.is("name", x["wsh_name"], "Late")
	a.is("hours", x["wsh_hours"], 8)
	early := a.shift(`"wsh_date":"` + day + `2","wsh_sht_fk":1,"wsh_usr_fk":3`)
	free := a.shift(`"wsh_date":"` + day + `3","wsh_sht_fk":3`)
	a.do("POST", "/api/work_shifts", `{"wsh_tem_fk":2,"wsh_date":"`+day+`1","wsh_sht_fk":3,"wsh_usr_fk":2}`, 422)
	has(t, a.get("/roster?team=2&start="+day+"1"), "Publish 3 drafts", "Copy the week", "Add a shift")

	// Maya is a member. She sees nothing yet, and never plans.
	a.token = "maya"
	a.do("GET", "/api/work_shifts/"+late, "", 404)
	lacks(t, a.get("/roster?team=2&start="+day+"1"), "13:30", ">Publish ", "Copy the week")
	a.do("POST", "/api/work_shifts", `{"wsh_tem_fk":2,"wsh_date":"`+day+`4","wsh_usr_fk":2}`, 403)
	a.roster("publish", day+"1", "", 403)
	a.token = "sam"
	a.roster("publish", day+"1", "", 200)
	a.token = "maya"
	has(t, a.get("/roster?team=2&start="+day+"1"), "13:30", "Open shifts")
	a.unseen("work_shifts", "cancel_shift", late, 403)
	a.token = "noah"
	a.do("GET", "/api/work_shifts/"+late, "", 404)
	a.unseen("work_shifts", "take_shift", free, 403, 404)

	a.token = "maya"
	a.perform("take_shift", "work_shifts", free, "", 200)
	a.is("person", a.entry("work_shifts", free)["wsh_usr_fk"], 2)
	a.token = "sam"
	a.perform("take_shift", "work_shifts", free, "", 409)

	// A change after publishing asks the person to look.
	a.change("work_shifts", int(a.entry("work_shifts", late)["wsh_id"].(float64)), "wsh", `"wsh_from":"14:00"`, 200)
	a.token = "maya"
	if !a.inbox().has("shifts_changed/" + late) {
		t.Fatal("the change is not in the inbox")
	}
	a.perform("confirm_shift", "work_shifts", late, "", 200)
	a.is("changed", a.entry("work_shifts", late)["wsh_changed"], false)

	page := a.get("/work_shifts/" + late)
	has(t, page, "Swap or give away", "Sam Rivera · Feb 2", ">Sam Rivera</option>")
	lacks(t, page, ">Noah Patel</option>")

	// Maya asks Sam for an exchange. Sam says yes, and leads the team as well.
	a.perform("offer_shift", "work_shifts", late, `,"sws_usr_to_fk":3,"sws_wsh_back_fk":`+early, 200)
	swap := fmt.Sprint(a.latestOf("shift_swaps", "sws_id", map[string]any{"sws_wsh_fk": late})["sws_id"])
	a.perform("accept_swap", "shift_swaps", swap, "", 422)
	a.perform("offer_shift", "work_shifts", late, `,"sws_note":"Anybody else?"`, 200)
	other := fmt.Sprint(a.latestOf("shift_swaps", "sws_id", map[string]any{"sws_wsh_fk": late})["sws_id"])
	a.token = "sam"
	if !a.inbox().has("swaps_asked/" + swap) {
		t.Fatal("the question is not in the inbox")
	}
	a.perform("take_swap", "shift_swaps", swap, "", 409)
	a.perform("accept_swap", "shift_swaps", swap, "", 200)
	a.is("nothing moved yet", a.entry("work_shifts", late)["wsh_usr_fk"], 2)
	a.token = "maya"
	a.unseen("shift_swaps", "approve_swap", swap, 403)
	a.token = "sam"
	a.perform("approve_swap", "shift_swaps", swap, "", 200)
	a.is("late", a.entry("work_shifts", late)["wsh_usr_fk"], 3)
	a.is("early", a.entry("work_shifts", early)["wsh_usr_fk"], 2)
	a.is("the other question", a.entry("shift_swaps", other)["sws_status"], "Lapsed")

	// Without the lead, a colleague takes over at once. A cancelled shift ends it.
	a.token = "admin"
	a.change("teams", 2, "tem", `"tem_swaps":false`, 200)
	a.token = "sam"
	a.perform("offer_shift", "work_shifts", late, "", 200)
	open := fmt.Sprint(a.latestOf("shift_swaps", "sws_id", map[string]any{"sws_wsh_fk": late})["sws_id"])
	a.token = "noah"
	a.unseen("shift_swaps", "take_swap", open, 403, 404)
	a.token = "maya"
	a.perform("take_swap", "shift_swaps", open, "", 200)
	a.is("taken over", a.entry("work_shifts", late)["wsh_usr_fk"], 2)
	a.perform("offer_shift", "work_shifts", late, "", 200)
	open = fmt.Sprint(a.latestOf("shift_swaps", "sws_id", map[string]any{"sws_wsh_fk": late})["sws_id"])
	a.token = "sam"
	a.perform("cancel_shift", "work_shifts", late, "", 200)
	a.is("lapsed", a.entry("shift_swaps", open)["sws_status"], "Lapsed")

	// The next weeks look the same. Somebody on leave is left out.
	a.roster("copy", day+"1", "&weeks=2", 200)
	copied := 0
	for _, x := range a.rows("work_shifts") {
		if d := fmt.Sprint(x["wsh_date"]); d >= "2027-02-08" && d <= "2027-02-21" {
			copied++
			a.is("state of a copy", x["wsh_status"], "Draft")
		}
	}
	a.is("copied shifts", copied, 4)
	a.token = "people"
	a.shift(`"wsh_date":"2027-02-05","wsh_sht_fk":1`)
}

// Every new page opens for every role, or is not there for it.
func TestPeoplePagesOpen(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "admin"
	paths := []string{"/clock", "/extra_rules", "/extra_rules?from=20:00&to=07:00&closed=1", "/roster", "/roster?team=1", "/roster?team=2&start=2026-12-28", "/roster?team=2&start=2027-01-04", "/roster?team=99&start=never", "/home", "/me", "/inbox", "/company", "/create?resource=work_shifts&wsh_tem_fk=2&wsh_date=2027-01-06", "/create?resource=goals", "/create?resource=shift_types", "/create?resource=certificates&crt_emp_fk=3", "/create?resource=training_sessions", "/create?resource=courses", "/create?resource=certificate_kinds"}
	for route, id := range map[string]string{"clockings": "clk_id", "extra_rules": "xtr_id", "pay_components": "pac_id", "payslips": "psl_id", "pay_runs": "pyr_id", "work_shifts": "wsh_id", "shift_types": "sht_id", "shift_swaps": "sws_id", "appraisals": "apr_id", "appraisal_views": "avw_id", "goals": "gol_id", "certificate_kinds": "ctk_id", "courses": "crs_id", "training_sessions": "tse_id", "training_people": "tpe_id", "certificates": "crt_id", "timesheets": "tms_id", "employees": "emp_id"} {
		paths = append(paths, "/"+route, "/"+route+"?view=calendar", "/"+route+"?view=board")
		for i, x := range a.rows(route) {
			if i > 4 && (route == "timesheets" || route == "employees" || route == "work_shifts") {
				break
			}
			paths = append(paths, fmt.Sprintf("/%s/%v", route, x[id]), fmt.Sprintf("/%s/%v?tab=edit", route, x[id]))
		}
	}
	for _, token := range []string{"admin", "people", "maya", "sam", "noah", "alex"} {
		t.Run(token, func(t *testing.T) {
			t.Parallel()
			a := &suite{t, a.h, token}
			for _, path := range paths {
				if page := a.everywhere(path); strings.Contains(page, "Something went wrong") {
					t.Errorf("%s cannot open %s", token, path)
				}
			}
		})
	}
}
