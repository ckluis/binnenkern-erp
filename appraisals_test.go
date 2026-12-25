package erp_test

import (
	"fmt"
	"testing"
)

// Both sides prepare without seeing each other, talk, and close it together.
func TestAppraisal(t *testing.T) {
	apart(t)
	a := openPeople(t)
	start := `,"apr_name":"Trial year","apr_from":"2026-01-01","apr_until":"2026-12-31","apr_prepare":"2027-01-08","apr_date":"2027-01-22"`
	a.token = "sam"
	a.unseen("employees", "start_appraisal", "3", 403, 404)
	a.token = "noah"
	a.unseen("employees", "start_appraisal", "3", 403, 404)
	a.token = "maya"
	a.unseen("employees", "start_appraisal", "2", 403, 404)
	a.perform("start_appraisal", "employees", "3", start, 200)
	x := a.latestOf("appraisals", "apr_id", map[string]any{"apr_name": "Trial year"})
	id := fmt.Sprint(x["apr_id"])
	a.is("who holds the talk", x["apr_usr_fk"], 2)
	mine := fmt.Sprint(a.latestOf("appraisal_views", "avw_id", map[string]any{"avw_apr_fk": id, "avw_usr_fk": 2})["avw_id"])
	theirs := fmt.Sprint(a.latestOf("appraisal_views", "avw_id", map[string]any{"avw_apr_fk": id, "avw_usr_fk": 3})["avw_id"])

	a.token = "sam"
	if !a.inbox().has("appraisals_to_prepare/" + theirs) {
		t.Fatal("the preparation is not in the inbox")
	}
	a.perform("write_view", "appraisal_views", theirs, `,"avw_well":"Heron rack"`, 200)
	a.unseen("appraisal_views", "finish_view", mine, 403)
	// Nobody else reads a side that is not finished, and a side that is
	// finished waits for the other.
	seen := func(token, word string, want bool) {
		t.Helper()
		a.token = token
		all := a.everywhere("/appraisals/"+id, "/appraisal_views/"+theirs, "/appraisal_views/"+mine, "/api/appraisal_views", "/appraisal_views", "/export/appraisal_views", "/search?q="+word, "/api/commands?q="+word, "/activity", "/inbox")
		if want {
			has(t, all, word+" ")
		} else {
			lacks(t, all, word+" ")
		}
	}
	seen("maya", "Heron", false)
	seen("people", "Heron", false)
	// An administrator reads everything, and the page says so.
	seen("admin", "Heron", true)
	a.token = "sam"
	a.perform("finish_view", "appraisal_views", theirs, `,"avw_well":"Heron rack"`, 200)
	a.perform("write_view", "appraisal_views", theirs, `,"avw_well":"Later"`, 409)
	seen("maya", "Heron", false)
	a.token = "maya"
	a.perform("finish_view", "appraisal_views", mine, `,"avw_well":"Otter customers","avw_better":"Hours"`, 200)
	seen("maya", "Heron", true)
	seen("sam", "Otter", true)
	seen("people", "Otter", true)

	a.token = "maya"
	goal := a.made("goals", "gol", `{"gol_name":"Lead a crew","gol_emp_fk":3,"gol_apr_fk":`+id+`,"gol_due":"2027-06-30"}`)
	a.do("POST", "/api/goals", `{"gol_name":"Wrong person","gol_emp_fk":2,"gol_apr_fk":`+id+`}`, 422)
	a.token = "sam"
	a.perform("confirm_appraisal", "appraisals", id, "", 409)
	a.token = "maya"
	a.perform("finish_talk", "appraisals", id, "", 422)
	a.perform("finish_talk", "appraisals", id, `,"apr_agreed":"Magpie training in spring","apr_result":"As agreed"`, 200)
	a.token = "maya"
	a.unseen("appraisals", "confirm_appraisal", id, 403)
	a.token = "sam"
	if !a.inbox().has("talks_to_confirm/" + id) {
		t.Fatal("the agreements are not in the inbox")
	}
	a.unseen("appraisals", "finish_talk", id, 403, 409)
	a.perform("confirm_appraisal", "appraisals", id, `,"apr_reply":"Thank you"`, 200)
	a.is("state", a.entry("appraisals", id)["apr_status"], "Finished")
	a.token = "maya"
	a.perform("reopen_talk", "appraisals", id, "", 409)
	a.token = "sam"
	a.perform("update_goal", "goals", goal, `,"gol_progress":40,"gol_note":"Two courses done"`, 200)
	a.perform("update_goal", "goals", goal, `,"gol_progress":140`, 422)
	a.perform("reach_goal", "goals", goal, "", 200)
	a.is("progress", a.entry("goals", goal)["gol_progress"], 100)
	has(t, a.get("/me"), "Trial year")
	has(t, a.get("/appraisals/"+id), "Magpie", "Thank you", "Lead a crew", "Who reads this")
}

// Appraisals and goals stay with the employee, the managers and personnel.
func TestAppraisalIsPrivate(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "maya"
	a.perform("start_appraisal", "employees", "3", `,"apr_name":"Pelican talk","apr_from":"2026-01-01","apr_until":"2026-12-31","apr_prepare":"2027-01-08","apr_date":"2027-01-22"`, 200)
	id := fmt.Sprint(a.latestOf("appraisals", "apr_id", map[string]any{"apr_name": "Pelican talk"})["apr_id"])
	side := fmt.Sprint(a.latestOf("appraisal_views", "avw_id", map[string]any{"avw_apr_fk": id, "avw_usr_fk": 2})["avw_id"])
	a.perform("finish_talk", "appraisals", id, `,"apr_agreed":"Pelican agreement"`, 200)
	goal := a.made("goals", "gol", `{"gol_name":"Pelican goal","gol_emp_fk":3}`)
	for _, token := range []string{"sam", "maya", "alex", "people", "admin"} {
		a.token = token
		has(t, a.get("/api/appraisals/"+id)+a.get("/api/goals/"+goal), "Pelican agreement", "Pelican goal")
	}
	a.token = "noah"
	for _, path := range []string{"/api/appraisals/" + id, "/api/appraisal_views/" + side, "/api/goals/" + goal, "/app/print/appraisals/" + id} {
		a.do("GET", path, "", 404)
	}
	lacks(t, a.everywhere("/appraisals", "/appraisals/"+id, "/api/appraisals", "/export/appraisals", "/appraisal_views", "/appraisal_views/"+side, "/api/appraisal_views", "/goals", "/goals/"+goal, "/api/goals", "/export/goals",
		"/search?q=pelican", "/api/commands?q=pelican", "/inbox", "/api/inbox", "/home", "/activity", "/me", "/employees/3", "/users/3", "/calendar?date=2027-01-22", "/api/activity/appraisals/"+id, "/api/history/appraisals/"+id), "Pelican")
	lacks(t, a.rpc("tools/call", `{"name":"search_texts","arguments":{"words":"Pelican"}}`), "Pelican agreement", "Pelican goal", "Pelican talk")
	for _, action := range []string{"finish_talk", "reopen_talk", "confirm_appraisal", "cancel_appraisal"} {
		a.unseen("appraisals", action, id, 403, 404)
	}
	for _, action := range []string{"update_goal", "reach_goal", "drop_goal"} {
		a.unseen("goals", action, goal, 403, 404)
	}
	a.do("POST", "/api/goals", `{"gol_name":"For a colleague","gol_emp_fk":3}`, 403)

	// A colleague at the same level sees their own finished talk only, and Maya
	// does not see the talk of Noah.
	for _, x := range a.rows("appraisals") {
		a.is("employee", x["apr_emp_fk"], 4)
	}
	for _, x := range a.rows("goals") {
		a.is("employee", x["gol_emp_fk"], 4)
	}
	a.token = "maya"
	a.do("GET", "/api/appraisals/1", "", 404)
	a.do("GET", "/api/appraisal_views/2", "", 404)
	a.do("GET", "/api/goals/1", "", 404)
}
