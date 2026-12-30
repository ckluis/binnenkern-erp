package erp_test

import (
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// teamwork opens the ERP with people inside and outside the teams. The clock
// stands on Wednesday 23 December 2026 until a test moves it.
func teamwork(t *testing.T) (*suite, *atomic.Pointer[time.Time]) {
	t.Helper()
	// The background jobs read the clock while a test moves it.
	start, at := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC), new(atomic.Pointer[time.Time])
	at.Store(&start)
	o := bk.Options{HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Now: func() time.Time { return *at.Load() }}
	if o.InitDatabase = o.DatabaseURL != ""; o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	for _, x := range []bk.Identity{{Role: "admin", User: 1}, {Role: "project_manager", User: 2}, {Role: "support", User: 3}, {Role: "team", User: 4}, {Role: "rep", User: 5}, {Role: "fulfillment", User: 5}} {
		x.Login, x.Secret = x.Role, x.Role
		o.Identities = append(o.Identities, x)
	}
	a := open(t, o)
	a.token = "admin"
	return a, at
}

// change edits a record at the version it has now.
func (a *suite) change(route string, id int, prefix, values string, status int) string {
	a.t.Helper()
	return a.do("PATCH", fmt.Sprintf("/api/%s/%d", route, id), fmt.Sprintf(`{"%s_version":%v,%s}`, prefix, a.row(route, id)[prefix+"_version"], values), status)
}

// Support reports a mistake to the team that can repair it, and keeps reading
// the task when somebody else does the work.
func TestTriage(t *testing.T) {
	apart(t)
	a, _ := teamwork(t)
	a.token = "support"
	id := a.add("tasks", `{"tsk_name":"Alarm repeats at night","tsk_tem_fk":1,"tsk_about":"issues/1"}`)
	a.holds("tasks", id, map[string]any{"tsk_stage": "Triage", "tsk_usr_owner_fk": nil, "tsk_usr_asked_fk": 3, "tsk_done": false})
	page := a.get("/app/teams/1?tab=triage")
	has(t, page, "You are not in this team", "Alarm repeats at night")
	without(t, page, "App closes when the phone turns", `data-hotkey="v"`)
	has(t, a.does("accept_work", "tasks", id, "", 403), "Only members of the team decide")
	a.change("tasks", id, "tsk", `"tsk_stage":"To do"`, 403)
	a.do("POST", "/api/teams", `{"tem_name":"Mine"}`, 403)

	a.token = "team"
	page = a.get("/app/teams/1?tab=triage")
	has(t, page, "Alarm repeats at night", "App closes when the phone turns", "Accept", "Not now", "Decline")
	a.token = "project_manager"
	has(t, a.get("/app/inbox"), "New work for the team", "Alarm repeats at night")
	a.token = "team"
	a.does("accept_work", "tasks", id, "", 200)
	a.holds("tasks", id, map[string]any{"tsk_stage": "To do", "tsk_tst_fk": 3})
	a.does("accept_work", "tasks", id, "", 409)
	a.change("tasks", id, "tsk", `"tsk_usr_owner_fk":4,"tsk_tst_fk":4`, 200)
	a.holds("tasks", id, map[string]any{"tsk_stage": "In progress", "tsk_begun": "2026-12-23"})
	without(t, a.get("/app/teams/1?tab=triage"), "Alarm repeats at night")

	a.token = "support"
	a.holds("tasks", id, map[string]any{"tsk_usr_owner_fk": 4})
	has(t, a.get("/app/issues/1"), "Alarm repeats at night", "In progress")
	has(t, a.get(fmt.Sprintf("/app/tasks/%d", id)), "Alarm repeats at night", "Asked by")
	// The other work of that team stays with the team.
	a.do("GET", "/api/tasks/274", "", 404)

	a.token = "team"
	a.does("later_work", "tasks", 275, "", 200)
	a.holds("tasks", 275, map[string]any{"tsk_stage": "Backlog", "tsk_done": false})
	a.does("decline_work", "tasks", 276, "", 200)
	a.holds("tasks", 276, map[string]any{"tsk_stage": "Cancelled", "tsk_done": true, "tsk_ended": "2026-12-23"})
	a.does("reopen_task", "tasks", 276, "", 200)
	a.holds("tasks", 276, map[string]any{"tsk_stage": "To do", "tsk_done": false, "tsk_ended": nil})

	// Whoever is in the team plans at once.
	own := a.add("tasks", `{"tsk_name":"Own idea","tsk_tem_fk":1}`)
	a.holds("tasks", own, map[string]any{"tsk_stage": "To do", "tsk_usr_owner_fk": 4})
}

// Somebody of the warehouse who joins a team works in it like everybody else,
// and sees nothing of the money behind the work.
func TestEveryRoleInItsTeam(t *testing.T) {
	apart(t)
	a, _ := teamwork(t)
	for _, role := range []string{"fulfillment", "support"} {
		user := map[string]int{"fulfillment": 5, "support": 3}[role]
		a.token = role
		team := 1 // the warehouse is in it
		if user == 3 {
			team = 2
		}
		page := a.get(fmt.Sprintf("/app/teams/%d", team))
		has(t, page, fmt.Sprintf(`href="/app/teams/%d"`, team))
		without(t, page, "You are not in this team")
		mine := a.add("tasks", fmt.Sprintf(`{"tsk_name":"Planned at once","tsk_tem_fk":%d}`, team))
		a.holds("tasks", mine, map[string]any{"tsk_stage": "To do", "tsk_usr_owner_fk": user})
		has(t, a.get(fmt.Sprintf("/app/tasks/%d", mine)), "Planned at once")
	}
	a.token = "fulfillment"
	has(t, a.get("/app/teams/1?tab=triage"), "App closes when the phone turns", `data-hotkey="v"`)
	a.does("accept_work", "tasks", 276, "", 200)
	a.holds("tasks", 276, map[string]any{"tsk_stage": "To do"})
	a.do("GET", "/api/teams/3", "", 404)
}

// Steps belong to one team, labels and people change for many tasks at once,
// and what a task waits for shows until it is done.
func TestTeamTasks(t *testing.T) {
	apart(t)
	a, _ := teamwork(t)
	a.token = "project_manager"
	a.change("tasks", 264, "tsk", `"tsk_tst_fk":12`, 422)
	out := a.do("POST", "/api/tasks/each", fmt.Sprintf(`{"rows":[{"id":264,"version":%v},{"id":265,"version":%v}],"values":{"tsk_labels":{"add":[4]}}}`, a.row("tasks", 264)["tsk_version"], a.row("tasks", 265)["tsk_version"]), 200)
	has(t, out, `"failed":[]`)
	has(t, a.get("/app/tasks?where=tsk_labels:eq:4"), "TSK-264", "TSK-265")

	tie := func(id, other int, kind, more string, status int) string {
		return a.do("POST", "/api/relations/tasks", fmt.Sprintf(`{"id":%d,"other":"%d","kind":%q%s}`, id, other, kind, more), status)
	}
	tie(264, 265, "Blocked by", "", 200)
	a.holds("tasks", 264, map[string]any{"tsk_blocked": true})
	has(t, a.get("/app/tasks/265"), "Blocks", "TSK-264")
	tie(265, 264, "Blocked by", "", 422)
	a.does("complete_task", "tasks", 265, "", 200)
	a.holds("tasks", 264, map[string]any{"tsk_blocked": false})
	a.does("reopen_task", "tasks", 265, "", 200)
	a.holds("tasks", 264, map[string]any{"tsk_blocked": true})
	tie(264, 265, "Blocked by", `,"remove":true`, 200)
	a.holds("tasks", 264, map[string]any{"tsk_blocked": false})

	// The last sub-task finishes the task above it, as the team wants.
	for _, id := range []int{258, 259} {
		a.holds("tasks", 256, map[string]any{"tsk_done": false})
		a.does("complete_task", "tasks", id, "", 200)
	}
	a.holds("tasks", 256, map[string]any{"tsk_done": true, "tsk_stage": "Done"})
	a.change("tasks", 256, "tsk", `"tsk_tsk_above_fk":258`, 422)

	// Every page of the team opens, and shows its own words for the steps.
	for _, tab := range []string{"", "?tab=board", "?tab=backlog", "?tab=cycles", "?tab=projects", "?tab=setup", "?by=person", "?by=priority", "?by=label"} {
		without(t, a.get("/app/teams/1"+tab), "no value")
	}
	has(t, a.get("/app/teams/1?tab=board"), "Ready to release", `data-put="tsk_tst_fk=6"`)
	has(t, a.get("/app/teams/1?by=label"), `data-put="tsk_labels=1"`, "No label")
	has(t, a.get("/app/tasks?group=tsk_labels"), "Without labels", `data-put="tsk_labels=1"`)
	has(t, a.get("/app/roadmap"), "Warehouses that run themselves", "Cold room monitoring", "Without initiative")
}

// An initiative can be part of a larger one. Progress counts everything below,
// also when a part moves, and the roadmap shows all of it.
func TestNestedInitiatives(t *testing.T) {
	apart(t)
	a, _ := teamwork(t)
	a.token = "project_manager"
	left := func(id int) float64 { return a.one(fmt.Sprintf("/api/initiatives/%d", id))["ini_left"].(float64) }
	top, bays, rooms := left(1), left(3), left(4)
	if bays == 0 || rooms == 0 || top != bays+rooms {
		t.Fatal(top, bays, rooms)
	}
	small := a.add("initiatives", `{"ini_name":"One room first","ini_ini_above_fk":5}`)
	project := a.add("projects", `{"prj_name":"First room","prj_prd_fk":3,"prj_start":"2026-12-28","prj_end":"2027-04-30"}`)
	a.change("projects", project, "prj", fmt.Sprintf(`"prj_ini_fk":%d`, small), 200)
	task := a.add("tasks", fmt.Sprintf(`{"tsk_name":"Hang the sensor","tsk_prj_fk":%d}`, project))
	a.holds("initiatives", 1, map[string]any{"ini_left": top + 1})
	a.holds("initiatives", 5, map[string]any{"ini_left": 1})
	done := a.one("/api/initiatives/1")["ini_finished"].(float64)
	a.does("complete_task", "tasks", task, "", 200)
	a.holds("initiatives", 1, map[string]any{"ini_left": top, "ini_finished": done + 1})
	a.holds("initiatives", small, map[string]any{"ini_progress": 100})

	// Nothing is part of itself, and a cancelled part no longer counts.
	a.change("initiatives", 1, "ini", fmt.Sprintf(`"ini_ini_above_fk":%d`, small), 422)
	a.change("initiatives", 1, "ini", `"ini_ini_above_fk":1`, 422)
	a.change("initiatives", 5, "ini", `"ini_status":"Cancelled"`, 200)
	a.holds("initiatives", 1, map[string]any{"ini_finished": done})
	// The page counts like the progress does, and leaves out what is below too.
	without(t, a.get("/app/initiatives/1?tab=plan"), "First room: Dec 28")
	has(t, a.get("/app/initiatives/1?tab=plan"), "Cold room monitoring: ")
	// Nor does the timeline of the roadmap.
	road := a.get("/app/roadmap")
	if i := strings.Index(road, "Warehouses that run themselves: "); i < 0 || strings.Contains(road[i:i+90], "2027-04") || strings.Contains(road[i:i+90], "Apr") {
		t.Fatal(road[max(0, i):][:200])
	}
	has(t, road, fmt.Sprintf(`data-key="%d" data-deep="3"`, small), `data-key="5" data-deep="2"`)
	a.change("initiatives", 5, "ini", `"ini_status":"Active"`, 200)

	page := a.get("/app/roadmap")
	has(t, page, "One room first", "First room", "2 below need attention", "After Cold rooms without rounds", "First room: Dec 28 to Apr 30", `class="planspan over"`, `data-key="5" data-deep="2"`)
	page = a.get("/app/roadmap?shut=4")
	without(t, page, "One room first", "First room: Dec 28")
	has(t, page, "Cold rooms without rounds", "Bays that report themselves", "Warehouse expansion: ")
	page = a.get(fmt.Sprintf("/app/initiatives/%d", small))
	has(t, page, "Warehouses that run themselves", "Cold rooms without rounds", "Alarms that reach the right person", "First room")
	page = a.get("/app/initiatives/4?tab=plan")
	has(t, page, "First room: Dec 28", "Cold room monitoring: ")
	without(t, page, "Warehouse expansion: ", "Projects of Warehouses")
	has(t, a.get(fmt.Sprintf("/app/projects/%d", project)), "Alarms that reach the right person", "One room first")

	// A part that is still open stays on the roadmap when what it is part of is
	// finished.
	a.change("initiatives", 1, "ini", `"ini_status":"Completed"`, 200)
	has(t, a.get("/app/initiatives/1"), "4 sub-initiatives are still open")
	has(t, a.get("/app/roadmap"), `data-key="1" data-deep="0"`, `data-key="4" data-deep="1"`, `data-key="3" data-deep="1"`)
	a.change("initiatives", 4, "ini", `"ini_ini_above_fk":null`, 200)
	a.holds("initiatives", 1, map[string]any{"ini_left": bays})
	a.token = "team"
	has(t, a.get("/app/roadmap"), "One room first")
	a.change("initiatives", small, "ini", `"ini_ini_above_fk":null`, 403)
}

// A private team stays with its members, for every role but the administrator.
func TestPrivateTeam(t *testing.T) {
	apart(t)
	a, _ := teamwork(t)
	secret := a.add("tasks", `{"tsk_name":"Plan the new prices","tsk_tem_fk":3}`)
	path := fmt.Sprintf("/api/tasks/%d", secret)
	for role, status := range map[string]int{"project_manager": 200, "team": 404, "support": 404, "rep": 404} {
		a.token = role
		a.do("GET", path, "", status)
	}
	a.token = "team"
	a.do("GET", "/app/teams/3", "", 404)
	without(t, a.get("/app/teams")+a.get("/app/tasks")+a.get("/app/home"), "Leadership", "Plan the new prices")
	// Nor does a search for work to relate to tell that it exists.
	other := func() string {
		r := httptest.NewRequest("POST", "http://localhost/query/references", strings.NewReader("resource=tasks&relates=264&kind=Blocked+by&q=new+prices"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Authorization", "Bearer "+a.token)
		w := httptest.NewRecorder()
		a.h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		return w.Body.String()
	}
	has(t, a.get("/app/tasks/264"), `data-relates="264"`)
	without(t, other(), "Plan the new prices")
	a.token = "project_manager"
	has(t, other(), "Plan the new prices", fmt.Sprintf(`"number":"TSK-%d"`, secret))
	a.token = "team"
	a.do("POST", "/api/tasks", `{"tsk_name":"Look inside","tsk_tem_fk":3}`, 422)

	// Who joins sees it at once, and who leaves does not.
	a.token = "admin"
	line := a.add("team_members", `{"tmb_tem_fk":3,"tmb_usr_fk":4}`)
	a.token = "team"
	a.do("GET", path, "", 200)
	a.token = "admin"
	a.change("team_members", line, "tmb", `"tmb_active":false`, 200)
	a.token = "team"
	a.do("GET", path, "", 404)
}

// A cycle ends on its day. What is open moves on, and its totals stay.
func TestCycles(t *testing.T) {
	apart(t)
	a, clock := teamwork(t)
	a.token = "project_manager"
	has(t, a.get("/app/cycles/3"), "4 of 12", "9 of 30", "5 days left", "<polyline")
	a.does("end_cycle", "cycles", 3, "", 200)
	a.holds("cycles", 3, map[string]any{"cyc_closed": true, "cyc_count": 12, "cyc_done": 4, "cyc_moved": 8, "cyc_points": 30})
	a.holds("tasks", 264, map[string]any{"tsk_cyc_fk": 4})
	a.holds("tasks", 257, map[string]any{"tsk_cyc_fk": 3})
	has(t, a.get("/app/cycles/3"), "Ended", "4 of 12", "Moved to the next one")
	a.does("end_cycle", "cycles", 3, "", 409)
	// A task of another team does not fit in it.
	a.change("tasks", 285, "tsk", `"tsk_cyc_fk":4`, 422)

	// The next ones appear by themselves.
	later := time.Date(2027, 1, 12, 12, 0, 0, 0, time.UTC)
	clock.Store(&later)
	a.token = "admin"
	a.does("end_cycle", "cycles", 4, "", 200)
	if n := len(a.rows("cycles")); n < 6 {
		t.Fatalf("after two cycles only %d are planned", n)
	}
}

// Milestones and updates show how a project and its initiative stand.
func TestProjectNews(t *testing.T) {
	apart(t)
	a, _ := teamwork(t)
	a.token = "project_manager"
	a.does("reach_milestone", "milestones", 2, "", 200)
	a.holds("milestones", 2, map[string]any{"mls_reached": true})
	a.does("reopen_milestone", "milestones", 2, "", 200)
	a.does("report_project", "projects", 2, `"pup_health":"Off track","pup_text":"The gateway is late."`, 200)
	a.holds("projects", 2, map[string]any{"prj_health": "Off track", "prj_reported": "2026-12-23"})
	has(t, a.get("/app/projects/2"), "The gateway is late.", "Off track")
	has(t, a.get("/app/roadmap"), "Off track")
	a.does("report_initiative", "initiatives", 1, `"pup_health":"At risk","pup_text":"One project is late."`, 200)
	has(t, a.get("/app/initiatives/1"), "One project is late.", "At risk", "Cold rooms without rounds")
	a.token = "support"
	a.does("report_project", "projects", 2, `"pup_health":"On track","pup_text":"Fine."`, 403)
}
