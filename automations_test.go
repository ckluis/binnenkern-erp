package erp_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// ran waits until every automation has done its work, and returns the runs.
func (a *suite) ran() []map[string]any {
	a.t.Helper()
	was := a.token
	a.token = "admin"
	defer func() { a.token = was }()
	for range 200 {
		var runs []map[string]any
		if e := json.Unmarshal([]byte(a.get("/api/automation_runs")), &runs); e != nil {
			a.t.Fatal(e)
		}
		if !strings.Contains(fmt.Sprint(runs), "Waiting") {
			return runs
		}
		time.Sleep(50 * time.Millisecond)
	}
	a.t.Fatal("an automation still waits")
	return nil
}

func (a *suite) automate(name, rule string, status int) string {
	a.t.Helper()
	return a.do("POST", "/api/automations", fmt.Sprintf(`{"op":"save","name":%q,"rule":%s}`, name, rule), status)
}

// An administrator lets urgent work skip triage, shares the rest between two
// people, and sees what went wrong.
func TestAutomations(t *testing.T) {
	apart(t)
	o := bk.Options{Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Now: clock}
	if o.InitDatabase = o.DatabaseURL != ""; o.InitDatabase {
		x, e := bk.Open(o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	for _, x := range []bk.Identity{{Role: "admin", User: 1}, {Role: "project_manager", User: 2}, {Role: "support", User: 3}, {Role: "team", User: 4}, {Role: "sales", User: 5}} {
		x.Login, x.Secret = x.Role, x.Role
		o.Identities = append(o.Identities, x)
	}
	a := open(t, o)

	// Nobody else makes them, sees them or reads what they did.
	for _, role := range []string{"project_manager", "support", "team", "sales"} {
		a.token = role
		a.automate("Mine", `{"of":"tasks","when":{"kind":"created"},"then":[{"do":"run","action":"complete_task"}]}`, 403)
		a.do("GET", "/api/automations", "", 403)
		a.do("GET", "/api/automations?find=accounts&q=no", "", 403)
		a.do("GET", "/api/automation_runs", "", 404)
		without(t, a.get("/app/me"), `href="/app/automations"`)
		without(t, a.get("/app/teams/1?tab=triage"), "Sort new work by a rule")
	}
	a.token = "admin"
	has(t, a.get("/app/me"), `href="/app/automations"`)
	has(t, a.get("/app/teams/1?tab=triage"), "Sort new work by a rule")

	// Each example opens a form that says in words what it does.
	page := a.get("/app/automations")
	has(t, page, "Nothing runs by itself yet", "Urgent work skips triage")
	for _, part := range strings.Split(page, `href="/app/automations?new=1&amp;`)[1:] {
		link, _, _ := strings.Cut(part, `"`)
		form := a.get("/app/automations?new=1&" + strings.ReplaceAll(link, "&amp;", "&"))
		has(t, form, "data-rule-words", "<p>")
		if strings.Contains(form, "To do:") && !strings.Contains(form, "To do: choose who") {
			_, why, _ := strings.Cut(form, "To do:")
			t.Fatalf("an example does not work: %.120s", why)
		}
	}

	a.automate("Urgent skips triage", `{"of":"tasks","when":{"kind":"fits"},"if":[{"field":"tsk_stage","op":"eq","values":["Triage"]},{"field":"tsk_priority","op":"eq","values":["High"]}],"then":[{"do":"run","action":"accept_work"},{"do":"set","values":{"tsk_dueDate":"tomorrow"}},{"do":"write","text":"@Maya Chen {Name} cannot wait."}]}`, 200)
	a.automate("Share triage", `{"of":"tasks","when":{"kind":"fits"},"if":[{"field":"tsk_stage","op":"eq","values":["Triage"]},{"field":"tsk_priority","op":"not","values":["High"]}],"then":[{"do":"turns","field":"tsk_usr_owner_fk","people":[2,4]}]}`, 200)
	a.automate("Words", `{"of":"tasks","when":{"kind":"created"},"if":[{"field":"tsk_name","op":"contains","values":["flood, leak"]}],"then":[{"do":"set","values":{"tsk_priority":"High"}}]}`, 200)
	a.automate("Wrong", `{"of":"tasks","when":{"kind":"changed","field":"tsk_priority","to":["Low"]},"then":[{"do":"set","values":{"tsk_note":"Half"}},{"do":"set","values":{"tsk_start":"2027-05-01","tsk_dueDate":"2027-04-01"}}]}`, 200)
	a.token = "support"
	flood := a.add("tasks", `{"tsk_name":"Leak in the boiler room","tsk_tem_fk":1}`)
	first := a.add("tasks", `{"tsk_name":"Another colour","tsk_tem_fk":1}`)
	second := a.add("tasks", `{"tsk_name":"Larger letters","tsk_tem_fk":1}`)
	a.ran()
	a.token = "admin"
	// It took the first turn before its name made it urgent.
	a.holds("tasks", flood, map[string]any{"tsk_priority": "High", "tsk_usr_owner_fk": 2, "tsk_stage": "To do", "tsk_dueDate": "2026-12-24"})
	a.holds("tasks", first, map[string]any{"tsk_stage": "Triage", "tsk_usr_owner_fk": 4})
	a.holds("tasks", second, map[string]any{"tsk_stage": "Triage", "tsk_usr_owner_fk": 2})
	has(t, a.get(fmt.Sprintf("/app/tasks/%d", flood)), "Urgent skips triage", "Automation of Alex Morgan", "Leak in the boiler room cannot wait.", "Words (automation)")
	a.token = "project_manager"
	has(t, a.get("/app/inbox"), "Urgent skips triage mentioned you")

	// What fails changes nothing, and waits in the inbox of an administrator.
	a.token = "admin"
	a.change("tasks", second, "tsk", `"tsk_priority":"Low"`, 200)
	a.ran()
	a.holds("tasks", second, map[string]any{"tsk_priority": "Low", "tsk_note": nil})
	has(t, a.get("/app/inbox"), "Automations with a problem", "Wrong: 1 not done")
	has(t, a.get("/app/automations?tab=runs&status=Failed"), "Start is after due", "Larger letters", "Run again")
	for _, x := range a.ran() {
		if x["aur_status"] == "Failed" {
			a.do("POST", "/api/automations", fmt.Sprintf(`{"op":"leave","id":%v}`, x["aur_id"]), 200)
		}
	}
	without(t, a.get("/app/inbox"), "Automations with a problem")
}
