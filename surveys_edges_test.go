package erp_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// surveying opens the app with surveys that are started on 1 February 2027.
func surveying(t *testing.T) (*suite, func(string)) {
	t.Helper()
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
	o.Identities = []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "support", User: 2, Role: "support", Secret: "support"}, {Login: "sales", User: 1, Role: "sales", Secret: "sales", Purposes: []string{"sales"}}}
	a := open(t, o)
	at := func(day string) {
		d, _ := time.Parse(time.DateOnly, day)
		ahead.Store(int64(d.Add(9 * time.Hour).Sub(clock())))
	}
	at("2027-02-01")
	a.token = "admin"
	a.post("/api/schedules", 200, "name", "ask_issues", "do", "resume")
	a.post("/api/schedules", 200, "name", "ask_deliveries", "do", "resume")
	return a, at
}
func (a *suite) runsNow(name string) {
	a.t.Helper()
	a.post("/api/schedules", 200, "name", name, "do", "run")
}
func (a *suite) solvedFor(name string, account int, contact string) int {
	a.t.Helper()
	id := a.add("issues", fmt.Sprintf(`{"iss_name":%q,"iss_acc_fk":%d,"iss_con_fk":%s,"iss_source":"Email","iss_usr_fk":2}`, name, account, contact))
	a.does("solve_issue", "issues", id, `"iss_solution":"New cable"`, 200)
	return id
}
func (a *suite) whoWasAsked() (out []string) {
	for _, x := range a.rows("surveys") {
		out = append(out, fmt.Sprintf("%v: %v for %v con %v", x["svy_asked"], x["svy_name"], x["svy_acc_fk"], x["svy_con_fk"]))
	}
	return
}

// Two issues are solved on one day. The customer hears about one, and three
// months later nobody asks about the other.
func TestNoLateSurvey(t *testing.T) {
	a, at := surveying(t)
	a.solvedFor("First", 4, "204")
	a.solvedFor("Second", 4, "204")
	at("2027-02-03")
	a.runsNow("ask_issues")
	n := len(a.rows("surveys"))
	for _, day := range []string{"2027-02-04", "2027-03-04", "2027-05-04", "2027-05-05", "2027-05-06"} {
		at(day)
		a.runsNow("ask_issues")
	}
	if len(a.rows("surveys")) != n {
		t.Error("asked about an issue of three months ago:", strings.Join(a.whoWasAsked(), " | "))
	}
}

// Somebody who works elsewhere now gets no question about the old customer.
func TestPersonMoved(t *testing.T) {
	a, at := surveying(t)
	id := a.solvedFor("Dark screen", 4, "204")
	a.solvedFor("Of somebody else", 7, "null")
	out := a.tried("POST", "/api/moves/contacts", fmt.Sprintf(`{"id":204,"to":5,"version":%s,"along":[]}`, a.version("contacts", 204, "con")))
	t.Log(out)
	at("2027-02-03")
	n := len(a.rows("surveys"))
	a.runsNow("ask_issues")
	at("2027-02-04")
	a.runsNow("ask_issues") // and the next day
	t.Log(id, len(a.rows("surveys"))-n, a.whoWasAsked())
	asked := false
	for _, x := range a.rows("surveys") {
		asked = asked || x["svy_iss_fk"] == float64(id)
	}
	if !asked {
		page := a.get("/schedules")
		i := strings.Index(page, "different accounts")
		t.Error("customer 4 is not asked, and the schedule fails each day:", page[max(0, i-60):max(0, i)+18])
	}
}

// Who said no more gets none, also not by hand, by the other schedule, or when
// the customer became part of another one and came back.
func TestNoMore(t *testing.T) {
	a, at := surveying(t)
	first := a.solvedFor("First", 4, "204")
	at("2027-02-03")
	a.runsNow("ask_issues")
	s := a.last("surveys", "svy")
	n := len(a.rows("surveys"))
	out := a.tried("POST", "/api/actions/ask_issue", fmt.Sprintf(`{"id":%d,"version":%s}`, first, a.version("issues", first, "iss")))
	t.Log("by hand the same day:", out[:min(200, len(out))])
	if len(a.rows("surveys")) != n {
		t.Error("a second survey about the same issue on the same day")
	}
	a.does("stop_surveys", "surveys", s, "", 200)
	n = len(a.rows("surveys"))
	a.tried("POST", "/api/actions/ask_issue", fmt.Sprintf(`{"id":%d,"version":%s}`, first, a.version("issues", first, "iss")))
	if len(a.rows("surveys")) != n {
		t.Error("a survey by hand after they said no more")
	}
}

// A better or worse answer after somebody followed it up.
func TestAnswerChanges(t *testing.T) {
	a, at := surveying(t)
	a.solvedFor("First", 4, "204")
	at("2027-02-03")
	a.runsNow("ask_issues")
	id := a.last("surveys", "svy")
	link := regexp.MustCompile(`https://erp\.example(/portal/answer/survey/[0-9]+-[0-9a-f]{40})`).FindStringSubmatch(a.get(fmt.Sprintf("/email?about=surveys/%d", id)))
	c := &customer{t: t, h: a.h, cookies: map[string]string{}}
	send := func(score string) {
		version := portalAt.FindStringSubmatch(c.do("GET", link[1], 200))[1]
		c.do("POST", link[1], 303, "version", version, "svy_score", score, "svy_text", score)
	}
	send("Neutral")
	at("2027-02-10")
	send("Very dissatisfied")
	x := a.row("surveys", id)
	t.Log(x["svy_answered"], x["svy_status"], x["svy_score"])
	a.token = "support"
	if !a.inbox().has(fmt.Sprintf("surveys_unhappy/%d", id)) {
		t.Error("nobody hears it")
	}
	a.does("follow_up_survey", "surveys", id, `"svy_note":"Called"`, 200)
	send("Dissatisfied")
	a.does("stop_surveys", "surveys", id, "", 200)
	without(t, c.do("GET", link[1], 0), "Very satisfied")
}

// The link in the email works after the customer became part of another one,
// and after they are two again.
func TestSurveyLinkAfterMerge(t *testing.T) {
	a, at := surveying(t)
	a.solvedFor("First", 4, "204")
	at("2027-02-03")
	a.runsNow("ask_issues")
	id := a.last("surveys", "svy")
	link := regexp.MustCompile(`https://erp\.example(/portal/answer/survey/[0-9]+-[0-9a-f]{40})`).FindStringSubmatch(a.get(fmt.Sprintf("/email?about=surveys/%d", id)))
	c := &customer{t: t, h: a.h, cookies: map[string]string{}}
	c.do("GET", link[1], 200)
	a.joinTwo("accounts", "acc", 1, 4)
	has(t, c.do("GET", link[1], 200), "Very satisfied")
	// One survey in 90 days, for both together.
	a.solvedFor("Of the first", 1, "null")
	at("2027-02-05")
	n := len(a.rows("surveys"))
	a.runsNow("ask_issues")
	if len(a.rows("surveys")) != n {
		t.Error("asked again after the merge")
	}
	version := portalAt.FindStringSubmatch(c.do("GET", link[1], 200))[1]
	c.do("POST", link[1], 303, "version", version, "do", "stop_surveys")
	a.partTwo("accounts", "acc", 1, 4, 200)
	if x := a.row("surveys", id); x["svy_acc_fk"] != 4.0 || x["svy_never"] != true {
		t.Error(x)
	}
	without(t, c.do("GET", strings.Replace(link[1], "survey/", "survey/", 1), 0), "Very satisfied")
	c.do("GET", link[1][:len(link[1])-1]+"z", 404)
}

// A survey from while the two were one goes back with its issue. The customer
// has the link in the mail.
func TestSurveyLinkAfterUndo(t *testing.T) {
	a, at := surveying(t)
	issue := a.solvedFor("Of four", 4, "204")
	a.joinTwo("accounts", "acc", 1, 4)
	at("2027-02-03")
	a.runsNow("ask_issues")
	id := a.last("surveys", "svy")
	if a.row("surveys", id)["svy_iss_fk"] != float64(issue) {
		t.Fatal(a.whoWasAsked())
	}
	link := regexp.MustCompile(`https://erp\.example(/portal/answer/survey/[0-9]+-[0-9a-f]{40})`).FindStringSubmatch(a.get(fmt.Sprintf("/email?about=surveys/%d", id)))
	c := &customer{t: t, h: a.h, cookies: map[string]string{}}
	c.do("GET", link[1], 200)
	a.partTwo("accounts", "acc", 1, 4, 200)
	if page := c.do("GET", link[1], 0); !strings.Contains(page, "Very satisfied") {
		t.Error("the link in the mail is dead after the undo")
	}
}
