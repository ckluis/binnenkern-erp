package erp_test

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// A rule that refuses a record holds for a visitor with a web form and for the
// steps of an automation, and both say so. It never holds up an email to a
// campaign, or somebody who wants no more of them.
func TestSaveRulesOnFormsAndEvents(t *testing.T) {
	apart(t)
	var ahead atomic.Int64
	var mu sync.Mutex
	var heard []string
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		heard = append(heard, string(raw))
	}))
	t.Cleanup(shop.Close)
	out := t.TempDir()
	o := bk.Options{Now: func() time.Time { return clock().Add(time.Duration(ahead.Load())) }, Dir: "app", FileDirectory: t.TempDir(), DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Address: "https://erp.example",
		InsideServices: []string{strings.TrimPrefix(shop.URL, "http://")}, Mailer: &bk.Mailer{Folder: out, From: "office@fieldwork.example"}}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{{Login: "admin", User: 3, Role: "admin", Secret: "admin"}, {Login: "sales", User: 5, Role: "sales", Purposes: []string{"sales"}, Secret: "sales"}}
	a := open(t, o)
	a.token = "admin"
	rule := func(say, rule string) {
		t.Helper()
		a.do("POST", "/api/save-rules", fmt.Sprintf(`{"op":"save","say":%q,"outside":"Tell us your phone number so that we can call you","rule":%s}`, say, rule), 200)
	}

	// The visitor reads what customers may read, and keeps the answers.
	form := a.added("web_forms", `{"wfm_name":"Call me","form_questions":[{"wfq_label":"Your name","wfq_kind":"Short text","wfq_into":"Contact person"},{"wfq_label":"Your phone","wfq_kind":"Phone","wfq_optional":true}]}`, "wfm_id")
	a.does("open_web_form", "web_forms", form, "", 200)
	path := fmt.Sprintf("/portal/form/own-%d", form)
	const inside, outside = "A lead from a web form needs a phone number", "Tell us your phone number so that we can call you"
	rule(inside, `{"of":"leads","if":[{"field":"led_phone","op":"missing"}]}`)
	visitor := &customer{t: t, h: a.h, cookies: map[string]string{}}
	leads := len(a.rows("leads"))
	page := visitor.do("GET", path, 200)
	send := func(phone string, status int) string {
		t.Helper()
		names := regexp.MustCompile(`name="(q[0-9]+)"`).FindAllStringSubmatch(page, -1)
		ahead.Add(int64(10 * time.Second))
		return visitor.do("POST", path, status, "form", portalKey.FindStringSubmatch(page)[1], names[0][1], "Mia Visser", names[1][1], phone)
	}
	page = send("", 422)
	has(t, page, outside, `value="Mia Visser"`)
	without(t, page, inside)
	if n := len(a.rows("leads")); n != leads {
		t.Fatal("a refused lead was saved")
	}
	send("+31 20 555 0100", 303)
	if n := len(a.rows("leads")); n != leads+1 {
		t.Fatal("the lead was not saved after all")
	}

	// A step that a rule refuses takes the whole run back, with the event before
	// it, and the page says why.
	const late = "An important task needs a note"
	rule(late, `{"of":"tasks","if":[{"field":"tsk_priority","op":"eq","values":["High"]},{"field":"tsk_note","op":"missing"}]}`)
	a.do("POST", "/api/automations", fmt.Sprintf(`{"op":"service-save","name":"The shop","address":%q}`, shop.URL), 200)
	a.do("POST", "/api/automations", `{"op":"save","name":"Tell the shop","rule":{"of":"tasks","when":{"kind":"created"},"then":[{"do":"event","service":1,"event":{"fields":["tsk_name"]}},{"do":"set","values":{"tsk_priority":"High"}}]}}`, 200)
	// An automation works without the limits of a role, so only an administrator
	// makes, tries, changes or switches one, and it keeps its maker.
	a.token = "sales"
	const theirs = `"name":"Mine","rule":{"of":"tasks","when":{"kind":"created"},"then":[{"do":"set","values":{"tsk_priority":"Low"}}]}`
	for _, in := range []string{`{"op":"save",` + theirs + `}`, `{"op":"save","id":1,` + theirs + `}`, `{"op":"try",` + theirs + `}`, `{"op":"off","id":1}`, `{"op":"on","id":1}`, `{"op":"delete","id":1}`} {
		a.do("POST", "/api/automations", in, 403)
	}
	a.token = "admin"
	if x := a.row("automations", 1); x["aut_usr_fk"] != float64(3) {
		t.Fatal("the automation is not of who saved it", x)
	}
	runs := func(want ...string) {
		t.Helper()
		for i := 0; ; i++ {
			page := a.get("/app/automations?tab=runs")
			if strings.Contains(page, want[0]) || i == 200 {
				has(t, page, want...)
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	task := a.added("tasks", `{"tsk_name":"Nobody does it"}`, "tsk_id")
	runs(late, "Failed")
	if x := a.row("tasks", task); x["tsk_priority"] == "High" {
		t.Fatal("the automation went past the rule")
	}
	a.added("tasks", `{"tsk_name":"Somebody does it","tsk_note":"Anna"}`, "tsk_id")
	for range 200 {
		mu.Lock()
		n := len(heard)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	mu.Lock()
	if len(heard) != 1 || !strings.Contains(heard[0], "Somebody does it") {
		t.Fatal("wanted one event, of the run that worked", heard)
	}
	mu.Unlock()

	// Emails to a campaign go out, and stopping them works, whatever rules say.
	campaign := a.added("campaigns", `{"cpg_name":"Winter"}`, "cpg_id")
	lead := a.added("leads", `{"led_company":"One Ltd","led_person":"Ada","led_phone":"+31 20 555 0101","led_email":"ada@one.example"}`, "led_id")
	a.does("invite_lead", "leads", lead, fmt.Sprintf(`"cpm_cpg_fk":%d`, campaign), 200)
	email := a.added("campaign_emails", fmt.Sprintf(`{"cem_cpg_fk":%d,"cem_subject":"Hello there","cem_body":"Hello"}`, campaign), "cem_id")
	other := a.added("campaigns", `{"cpg_name":"Spring"}`, "cpg_id")
	second := a.added("leads", `{"led_company":"Two Ltd","led_person":"Ben","led_phone":"+31 20 555 0102","led_email":"ben@two.example"}`, "led_id")
	a.does("invite_lead", "leads", second, fmt.Sprintf(`"cpm_cpg_fk":%d`, other), 200)
	a.does("start_campaign", "campaigns", other, "", 200)
	broken := a.added("campaign_emails", fmt.Sprintf(`{"cem_cpg_fk":%d,"cem_subject":"Hi {{led_nothing}}","cem_body":"Hello"}`, other), "cem_id")
	a.does("start_campaign", "campaigns", campaign, "", 200)
	a.does("start_campaign_email", "campaign_emails", email, "", 200)
	a.does("start_campaign_email", "campaign_emails", broken, "", 200)
	rule("Leads always get our emails", `{"of":"leads","if":[{"field":"led_no_mail","op":"eq","values":["true"]}]}`)
	rule("Nothing stops", `{"of":"campaign_emails","if":[{"field":"cem_status","op":"eq","values":["Stopped"]}]}`)
	waitFor(t, out, "Hello there")
	files, _ := os.ReadDir(out)
	raw, _ := os.ReadFile(filepath.Join(out, files[0].Name()))
	stop := regexp.MustCompile(`/portal/stop/[0-9]+-[0-9a-f]{40}`).FindString(strings.ReplaceAll(strings.ReplaceAll(string(raw), "=\r\n", ""), "\r\n ", ""))
	visitor.do("POST", stop, 200, "List-Unsubscribe", "One-Click")
	if x := a.row("leads", lead); x["led_no_mail"] != true {
		t.Fatal("a rule kept somebody from stopping the emails")
	}
	for i := 0; a.row("campaign_emails", broken)["cem_status"] != "Stopped"; i++ {
		if i == 400 {
			t.Fatal("a rule kept a faulty email from stopping")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
