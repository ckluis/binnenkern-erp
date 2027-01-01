package erp_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Every record that automations follow shows the buttons that they put on it.
// An order looks at its customer, and a quotation waits before somebody follows
// it up.
func TestAutomationsWaitAndButtons(t *testing.T) {
	apart(t)
	o := bk.Options{Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Now: clock}
	if o.InitDatabase = o.DatabaseURL != ""; o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	for _, x := range []bk.Identity{{Role: "admin", User: 1}, {Role: "support", User: 3}, {Role: "sales", User: 5}} {
		x.Login, x.Secret = x.Role, x.Role
		o.Identities = append(o.Identities, x)
	}
	a := open(t, o)
	a.token = "admin"
	var app struct {
		Automations struct{ Resources []string }
	}
	raw, e := os.ReadFile("app/app.json")
	if e == nil {
		e = json.Unmarshal(raw, &app)
	}
	if e != nil {
		t.Fatal(e)
	}
	rules := 0
	automate := func(name, rule string) int {
		t.Helper()
		a.automate(name, rule, 200)
		rules++
		return rules
	}
	const step = `"then":[{"do":"write","text":"Somebody asked for a look"}]`
	last := ""
	for _, route := range app.Automations.Resources {
		if route == "contacts" || route == "opportunities" {
			last = fmt.Sprint(a.add(route, map[string]string{"contacts": `{"con_name":"Robin Vale","con_acc_fk":4}`, "opportunities": `{"opp_name":"New boiler","opp_acc_fk":4,"opp_amount":1000}`}[route]))
		} else {
			last = "1"
			if route == "tasks" {
				last = fmt.Sprint(a.all("tasks")[0]["tsk_id"])
			}
		}
		id := automate("Look at "+route, `{"of":"`+route+`","when":{"kind":"button","label":"Ask for a look","roles":["admin"]},`+step+`}`)
		page := a.get("/app/" + route + "/" + last)
		has(t, page, "Ask for a look", fmt.Sprintf(`name="record" value="%s/%s"`, route, last))
		a.do("POST", "/api/automations/press", fmt.Sprintf(`{"id":%d,"record":"%s/%s"}`, id, route, last), 200)
	}
	a.ran()
	has(t, a.get("/app/automations?tab=runs"), "Wrote a message", "Started by Alex Morgan")
	without(t, a.get("/app/automations?tab=runs&status=Failed"), "Run again")

	// Only the roles that its maker chose get a button.
	own := automate("Second look", `{"of":"issues","when":{"kind":"button","label":"Second look","roles":["support"]},"if":[{"field":"iss_acc_fk.acc_name","op":"present"}],`+step+`}`)
	a.token = "support"
	has(t, a.get("/app/issues/1"), "Second look")
	without(t, a.get("/app/issues/1"), "Ask for a look")
	a.do("POST", "/api/automations/press", fmt.Sprintf(`{"id":%d,"record":"issues/1"}`, own), 200)
	a.do("POST", "/api/automations/press", `{"id":1,"record":"tasks/`+last+`"}`, 422)
	a.token = "sales"
	a.do("POST", "/api/automations/press", fmt.Sprintf(`{"id":%d,"record":"issues/1"}`, own), 422)
	a.do("GET", "/api/automations", "", 403)
	a.ran()

	// What a customer is decides what happens to an order.
	a.token = "admin"
	form := a.get(`/app/automations?new=1&_rule=` + strings.ReplaceAll(`{"of":"orders","when":{"kind":"created"},"if":[{"field":"sor_acc_fk.","op":""}],"then":[{"do":"wait","days":1},{"do":"set"}]}`, `"`, "%22"))
	has(t, form, "Look at a linked record", "Its field", `value="acc_limit"`, "Wait before the next step", "How long")
	automate("Mind the name", `{"of":"orders","when":{"kind":"created"},"if":[{"field":"sor_acc_fk.acc_name","op":"contains","values":["nobody at all"]}],`+step+`}`)
	has(t, a.get("/app/automations"), "Name contains nobody at all")

	// The follow-up waits, says until when, and goes on when somebody wants it.
	wait := automate("Follow up", `{"of":"quotes","when":{"kind":"button","label":"Follow up","roles":["admin"]},"if":[{"field":"quo_status","op":"eq","values":["Accepted"]}],"then":[{"do":"write","text":"This gets a call in five days"},{"do":"wait","days":5},{"do":"create","create":"tasks","values":{"tsk_name":"Ask about the quotation","tsk_dueDate":"$today"}}]}`)
	a.do("POST", "/api/automations/press", fmt.Sprintf(`{"id":%d,"record":"quotes/1"}`, wait), 200)
	a.ran()
	page := a.get(fmt.Sprintf("/app/automations?id=%d", wait))
	has(t, page, "Paused", "Wrote a message", "Goes on", "add to tasks with", "Go on now", "Stop this run", "Runs that wait now: 1")
	has(t, a.get("/app/automations"), "1 paused")
	has(t, a.get("/app/quotes/1"), "disabled>Follow up")
	before := len(a.all("tasks"))
	run := 0
	for _, x := range a.ran() {
		if x["aur_status"] == "Paused" {
			run = int(x["aur_id"].(float64))
		}
	}
	a.do("POST", "/api/automations", fmt.Sprintf(`{"op":"now","id":%d}`, run), 200)
	a.ran()
	if n := len(a.all("tasks")); n != before+1 {
		t.Fatal(before, n)
	}
	without(t, a.get(fmt.Sprintf("/app/automations?id=%d", wait)), "Go on now", "Runs that wait now")
}

// Erasing what is private about a person ends what waits for them, and takes
// the name out of what the runs say. Two accounts that become one get one task.
func TestAutomationsWaitForgetsAndMerges(t *testing.T) {
	apart(t)
	o := bk.Options{Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Now: clock, Mailer: &bk.Mailer{Folder: t.TempDir(), From: "office@fieldwork.example"}, Identities: []bk.Identity{{Login: "alex", User: 1, Role: "admin", Secret: "admin"}}}
	if o.InitDatabase = o.DatabaseURL != ""; o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	a := open(t, o)
	a.token = "admin"
	a.automate("Stay in touch", `{"of":"contacts","when":{"kind":"button","label":"Stay in touch","roles":["admin"]},"then":[{"do":"email","subject":"Hello {first name}, about {number}","text":"Hello {first name}"},{"do":"wait","days":3},{"do":"create","create":"tasks","values":{"tsk_name":"Call them again"}},{"do":"email","subject":"Again","text":"Hello {first name}"}]}`, 200)
	who := a.add("contacts", `{"con_name":"Quirina Zandstra","con_email":"quirina@example.com","con_acc_fk":2}`)
	a.do("POST", "/api/automations/press", fmt.Sprintf(`{"id":1,"record":"contacts/%d"}`, who), 200)
	// A run never says who got an email, because the run can be about something
	// else than that person, such as an issue.
	if runs := fmt.Sprint(a.ran()); !strings.Contains(runs, "Wrote an email: Hello …, about CON-") || strings.Contains(runs, "Quirina") || !strings.Contains(runs, "Paused") {
		t.Fatal(runs)
	}
	in, plan := fmt.Sprintf(`{"operation":"pseudonymize","resource":"contacts","id":%d`, who), map[string]any{}
	// The email goes out meanwhile. Whoever is in between has to look again.
	for range 20 {
		json.Unmarshal([]byte(a.do("POST", "/api/privacy/cleanup", in+"}", 200)), &plan)
		if _, code := a.answer("POST", "/api/privacy/cleanup", in+fmt.Sprintf(`,"revision":%v,"confirm":%q}`, plan["revision"], plan["confirmation"])); code == 200 {
			break
		} else if code != 409 {
			t.Fatal(code)
		}
	}
	runs := a.ran()
	if len(runs) != 1 || runs[0]["aur_status"] != "Skipped" || runs[0]["aur_detail"] != "[removed]" || runs[0]["aur_left"] != nil || runs[0]["aur_until"] != nil || strings.Contains(fmt.Sprint(runs), "Quirina") {
		t.Fatal(runs)
	}
	without(t, a.get("/app/automations?id=1"), "Quirina")
	if o.DatabaseURL != "" {
		db, e := sql.Open("pgx", o.DatabaseURL)
		if e != nil {
			t.Fatal(e)
		}
		defer db.Close()
		n := 0
		if e = db.QueryRow("SELECT count(*) FROM bk_fieldwork.record_changes WHERE body::text ILIKE '%quirina%'").Scan(&n); e != nil || n > 0 {
			t.Fatal(n, "changes still name the person", e)
		}
	}

	a.automate("Look again", `{"of":"accounts","when":{"kind":"button","label":"Look again","roles":["admin"]},"then":[{"do":"wait","hours":1},{"do":"create","create":"tasks","values":{"tsk_name":"Look at this account"}}]}`, 200)
	keep, other := a.add("accounts", `{"acc_name":"Vale and sons"}`), a.add("accounts", `{"acc_name":"Vale & sons"}`)
	for _, id := range []int{keep, other} {
		a.do("POST", "/api/automations/press", fmt.Sprintf(`{"id":2,"record":"accounts/%d"}`, id), 200)
	}
	a.ran()
	a.do("POST", "/api/merges/accounts", fmt.Sprintf(`{"keep":%d,"other":%d,"keep_version":%s,"other_version":%s}`, keep, other, a.version("accounts", keep, "acc"), a.version("accounts", other, "acc")), 200)
	for _, run := range a.ran() {
		if run["aur_status"] == "Paused" {
			a.do("POST", "/api/automations", fmt.Sprintf(`{"op":"now","id":%v}`, run["aur_id"]), 200)
			a.ran()
		}
	}
	if all := fmt.Sprint(a.ran()); strings.Contains(all, "Paused") || strings.Count(all, "took its place") != 1 {
		t.Fatal(all)
	}
	if n := strings.Count(a.get("/api/tasks"), "Look at this account"); n != 1 {
		t.Fatal(n, "tasks")
	}
}
