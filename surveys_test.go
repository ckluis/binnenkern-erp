package erp_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync/atomic"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// Customers hear from the application after a delivery and after a solved
// issue, once somebody starts that, and not more than once in 90 days.
func TestSatisfactionSurveys(t *testing.T) {
	apart(t)
	var ahead atomic.Int64
	o := bk.Options{Now: func() time.Time { return clock().Add(time.Duration(ahead.Load())) }, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Address: "https://erp.example", Mailer: &bk.Mailer{Folder: t.TempDir(), From: "office@fieldwork.example"}, Accounts: true}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "support", User: 2, Role: "support", Secret: "support"}, {Login: "finance", User: 4, Role: "finance", Secret: "finance"}, {Login: "assistant", User: 3, Role: "assistant", Secret: "assistant"}}
	a := open(t, o)
	at := func(day string) {
		d, e := time.Parse(time.DateOnly, day)
		if e != nil {
			t.Fatal(e)
		}
		ahead.Store(int64(d.Add(9 * time.Hour).Sub(clock())))
	}
	run := func(name string) string { return a.post("/api/schedules", 200, "name", name, "do", "run") }
	surveys := func() int { return len(a.rows("surveys")) }
	at("2027-02-01")
	a.token = "finance"
	a.post("/api/schedules", 403, "name", "ask_issues", "do", "resume")
	a.token = "support"
	has(t, a.get("/schedules"), "Survey after a solved issue", ">Start</button>")
	before := surveys()
	a.post("/api/schedules", 200, "name", "ask_issues", "do", "resume")
	a.post("/api/schedules", 200, "name", "ask_deliveries", "do", "resume")

	issue := func(name string, account, contact int, source string) int {
		t.Helper()
		id := a.add("issues", fmt.Sprintf(`{"iss_name":%q,"iss_acc_fk":%d,"iss_con_fk":%d,"iss_source":%q,"iss_usr_fk":2}`, name, account, contact, source))
		a.does("solve_issue", "issues", id, `"iss_solution":"New cable"`, 200)
		return id
	}
	first := issue("Screen stays dark", 4, 204, "Email")
	issue("Second screen", 4, 204, "Phone")
	at("2027-02-02")
	run("ask_issues")
	if surveys() != before {
		t.Fatal("too early")
	}
	at("2027-02-03")
	run("ask_issues")
	run("ask_issues")
	if n := surveys(); n != before+1 {
		t.Fatal("asked", n-before)
	}
	id := a.last("surveys", "svy")
	a.holds("surveys", id, map[string]any{"svy_iss_fk": float64(first)})
	a.holds("surveys", id, map[string]any{"svy_con_fk": float64(204)})
	page := a.get(fmt.Sprintf("/surveys/%d", id))
	has(t, page, "Screen stays dark", "No answer yet", "Theo Kim")
	without(t, page, "/portal/answer/")

	// The one who was asked opens the link and is not happy.
	a.token = "admin"
	link := regexp.MustCompile(`https://erp\.example(/portal/answer/survey/[0-9]+-[0-9a-f]{40})`).FindStringSubmatch(a.get(fmt.Sprintf("/email?about=surveys/%d", id)))
	if link == nil {
		t.Fatal("no link")
	}
	c := &customer{t: t, h: a.h, cookies: map[string]string{}}
	form := c.do("GET", link[1], 200)
	has(t, form, "How did we do?", "Screen stays dark", `value="Very satisfied"`, "No more surveys")
	without(t, form, "New cable")
	version := portalAt.FindStringSubmatch(form)[1]
	c.do("POST", link[1], 422, "version", version, "svy_text", "Nothing chosen")
	c.do("POST", link[1], 303, "version", version, "svy_score", "Dissatisfied", "svy_text", "It took three weeks.")
	a.token = "support"
	if !a.inbox().has(fmt.Sprintf("surveys_unhappy/%d", id)) {
		t.Fatal("nobody hears it")
	}
	has(t, a.get("/satisfaction"), "It took three weeks.", "0%")
	has(t, a.get(fmt.Sprintf("/issues/%d", first)), "Dissatisfied")
	a.does("follow_up_survey", "surveys", id, `"svy_note":"Called Theo, sent a new screen"`, 200)
	if a.inbox().has(fmt.Sprintf("surveys_unhappy/%d", id)) {
		t.Fatal("it stays")
	}
	a.does("ask_issue", "issues", first, "", 403)

	// They want no more of it, also not after the 90 days.
	version = portalAt.FindStringSubmatch(c.do("GET", link[1], 200))[1]
	c.do("POST", link[1], 303, "version", version, "do", "stop_surveys")
	c.do("POST", link[1], -1, "version", version, "svy_score", "Satisfied")
	at("2027-06-01")
	issue("Again", 4, 204, "Email")
	at("2027-06-04")
	run("ask_issues")
	if surveys() != before+1 {
		t.Fatal("asked although they said no")
	}
	a.does("allow_surveys", "surveys", id, "", 200)
	at("2027-06-05")
	run("ask_issues")
	if surveys() != before+2 {
		t.Fatal("not asked after they may again")
	}

	// A delivery of three days ago.
	a.token = "admin"
	at("2027-06-10")
	a.does("deliver_order", "orders", 6, `"dlv_date":"2027-06-10"`, 200)
	at("2027-06-13")
	run("ask_deliveries")
	id = a.last("surveys", "svy")
	a.holds("surveys", id, map[string]any{"svy_dlv_fk": float64(a.last("deliveries", "dlv"))})
	a.token = "assistant"
	a.do("GET", fmt.Sprintf("/api/surveys/%d", id), "", 404)
}
