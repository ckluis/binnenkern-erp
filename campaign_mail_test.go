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

// Somebody makes a form for a campaign, a visitor fills it in, and the people
// on the list get emails until they answer or stop them.
func TestCampaignFormsAndEmails(t *testing.T) {
	apart(t)
	var ahead atomic.Int64
	out := t.TempDir()
	o := bk.Options{Now: func() time.Time { return clock().Add(time.Duration(ahead.Load())) }, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Address: "https://erp.example",
		Mailer: &bk.Mailer{Folder: out, From: "office@fieldwork.example", Incoming: mailSecret}}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{{Login: "seller", User: 1, Role: "sales", Secret: "sales", Purposes: []string{"sales"}}, {Login: "admin", User: 3, Role: "admin", Secret: "admin"}, {Login: "ops", User: 2, Role: "fulfillment", Secret: "ops"}}
	a := open(t, o)
	a.token = "sales"

	campaign := a.added("campaigns", `{"cpg_name":"Winter visit","cpg_kind":"Email"}`, "cpg_id")
	form := a.added("web_forms", fmt.Sprintf(`{"wfm_name":"Ask for a visit","wfm_text":"We come and look.","wfm_cpg_fk":%d,"wfm_source":"Advertising","form_questions":[
		{"wfq_label":"Your name","wfq_kind":"Short text","wfq_into":"Contact person"},
		{"wfq_label":"Your email","wfq_kind":"Short text","wfq_into":"Email"},
		{"wfq_label":"How many sites?","wfq_kind":"Choice","wfq_choices":"One, Two to five, More","wfq_into":"What they need"},
		{"wfq_label":"Anything else?","wfq_kind":"Long text","wfq_into":"What they need","wfq_optional":true}]}`, campaign), "wfm_id")
	path := fmt.Sprintf("/portal/form/own-%d", form)
	visitor := &customer{t: t, h: a.h, cookies: map[string]string{}}
	visitor.do("GET", path, 404)
	a.does("open_web_form", "web_forms", form, "", 200)
	has(t, a.get(fmt.Sprintf("/web_forms/%d", form)), path)
	page := visitor.do("GET", path, 200)
	has(t, page, "Ask for a visit", "We come and look.", "Your name", "How many sites?", "Two to five")
	without(t, page, "Winter visit", "Advertising")
	names := regexp.MustCompile(`name="(q[0-9]+)"`).FindAllStringSubmatch(page, -1)
	if len(names) != 4 {
		t.Fatal(names)
	}
	send := func(status int, values ...string) string {
		t.Helper()
		in := []string{"form", portalKey.FindStringSubmatch(visitor.do("GET", path, 200))[1]}
		for i, v := range values {
			in = append(in, names[i][1], v)
		}
		ahead.Add(int64(10 * time.Second))
		return visitor.do("POST", path, status, in...)
	}
	send(-1, "Noor Visser", "no address", "One", "")
	send(-1, "Noor Visser", "noor@visser.example", "Nine", "")
	send(303, "Noor Visser", "noor@visser.example", "Two to five", "Mornings are best")
	var lead map[string]any
	for _, x := range a.rows("leads") {
		if x["led_email"] == "noor@visser.example" {
			lead = x
		}
	}
	if lead == nil || lead["led_company"] != "Noor Visser" || lead["led_source"] != "Advertising" || fmt.Sprint(lead["led_cpg_from_fk"]) != fmt.Sprint(campaign) || lead["led_need"] != "How many sites?: Two to five\nAnything else?: Mornings are best" {
		t.Fatal(lead)
	}
	// A form of a campaign that was called off still takes what visitors write.
	off := a.added("campaigns", `{"cpg_name":"Called off"}`, "cpg_id")
	other := a.added("web_forms", fmt.Sprintf(`{"wfm_name":"Old form","wfm_cpg_fk":%d,"form_questions":[{"wfq_label":"Email","wfq_kind":"Email","wfq_into":"Email"}]}`, off), "wfm_id")
	a.does("open_web_form", "web_forms", other, "", 200)
	a.do("PATCH", fmt.Sprintf("/api/campaigns/%d", off), fmt.Sprintf(`{"cpg_version":%s,"cpg_status":"Cancelled"}`, a.version("campaigns", off, "cpg")), 200)
	old := fmt.Sprintf("/portal/form/own-%d", other)
	page = visitor.do("GET", old, 200)
	ahead.Add(int64(10 * time.Second))
	visitor.do("POST", old, 303, "form", portalKey.FindStringSubmatch(page)[1], regexp.MustCompile(`name="(q[0-9]+)"`).FindStringSubmatch(page)[1], "late@visitor.example")

	a.does("close_web_form", "web_forms", form, "", 200)
	visitor.do("GET", path, 404)

	// Three people are on the list, and one address is there twice.
	person := func(name, email string) int {
		t.Helper()
		id := a.added("leads", fmt.Sprintf(`{"led_company":"%s Ltd","led_person":%q,"led_email":%q}`, name, name, email), "led_id")
		a.does("invite_lead", "leads", id, fmt.Sprintf(`"cpm_cpg_fk":%d`, campaign), 200)
		return id
	}
	person("Ada", "ada@one.example")
	person("Ben", "ben@two.example")
	person("Cas", "cas@three.example")
	person("Ada again", "ADA@one.example")
	first := a.added("campaign_emails", fmt.Sprintf(`{"cem_cpg_fk":%d,"cem_subject":"A visit in winter","cem_body":"Hello,\n\nShall we come by?\n\n{me}"}`, campaign), "cem_id")
	second := a.added("campaign_emails", fmt.Sprintf(`{"cem_cpg_fk":%d,"cem_subject":"Still time for a visit","cem_body":"Hello again","cem_days":4}`, campaign), "cem_id")
	a.does("start_campaign_email", "campaign_emails", first, "", 200)
	a.does("start_campaign_email", "campaign_emails", second, "", 200)

	letters := func(subject string) map[string]string {
		found := map[string]string{}
		files, _ := os.ReadDir(out)
		for _, f := range files {
			raw, _ := os.ReadFile(filepath.Join(out, f.Name()))
			text := strings.ReplaceAll(strings.ReplaceAll(string(raw), "=\r\n", ""), "\r\n", "\n")
			if strings.Contains(text, "\nSubject: "+subject) || strings.HasPrefix(text, "Subject: "+subject) {
				to := regexp.MustCompile(`(?m)^To: .*?([a-z]+@[a-z.]+)`).FindStringSubmatch(text)
				if to == nil {
					t.Fatal(text)
				}
				found[to[1]] = text
			}
		}
		return found
	}
	wait := func(subject string, n int) map[string]string {
		t.Helper()
		until := time.Now().Add(90 * time.Second)
		for {
			got := letters(subject)
			if len(got) >= n || time.Now().After(until) {
				if len(got) != n {
					t.Fatalf("%d people got %q, wanted %d", len(got), subject, n)
				}
				return got
			}
			time.Sleep(200 * time.Millisecond)
		}
	}
	// Nothing goes out before the campaign runs.
	time.Sleep(11 * time.Second)
	if got := letters("A visit"); len(got) > 0 {
		t.Fatal("emails went out before the campaign ran")
	}
	a.does("start_campaign", "campaigns", campaign, "", 200)
	got := wait("A visit in winter", 3)
	stops := map[string]string{}
	for to, text := range got {
		has(t, text, "Shall we come by?", "List-Unsubscribe-Post: List-Unsubscribe=One-Click")
		at := regexp.MustCompile(`List-Unsubscribe: <https://erp\.example(/portal/stop/[0-9]+-[0-9a-f]{40})>`).FindStringSubmatch(strings.ReplaceAll(text, "\n ", ""))
		if at == nil {
			t.Fatal(text)
		}
		stops[to] = at[1]
	}
	// Ben answers. Cas opens the link, which stops nothing, and then stops.
	key := regexp.MustCompile(`(?mi)^Message-ID: <([^>]+)>`).FindStringSubmatch(got["ben@two.example"])[1]
	a.token = "admin"
	a.letter("Ben <ben@two.example>", "Re: A visit in winter", "answer-one", key, "Yes please.", 200)
	a.token = "sales"
	visitor.do("GET", stops["cas@three.example"], 200)
	wants := func(email string) bool {
		for _, x := range a.rows("leads") {
			if x["led_email"] == email {
				return x["led_no_mail"] != true
			}
		}
		t.Fatal("no lead with ", email)
		return false
	}
	if !wants("cas@three.example") {
		t.Fatal("looking at the page stopped the emails")
	}
	visitor.do("POST", stops["cas@three.example"][:len(stops["cas@three.example"])-1]+"x", 404)
	visitor.do("POST", stops["cas@three.example"], 200, "List-Unsubscribe", "One-Click")
	visitor.do("POST", stops["cas@three.example"], 200, "List-Unsubscribe", "One-Click")
	if wants("cas@three.example") || !wants("ada@one.example") {
		t.Fatal("the wrong person was stopped")
	}
	has(t, a.get(fmt.Sprintf("/campaign_emails/%d", first)), "A visit in winter", "<dt>Sent</dt><dd>3", "<dt>Answered</dt><dd>1")

	// The second email waits four days, and only Ada is left.
	if got := letters("Still time"); len(got) > 0 {
		t.Fatal("the second email did not wait")
	}
	ahead.Add(int64(4 * 24 * time.Hour))
	if got := wait("Still time for a visit", 1); got["ada@one.example"] == "" {
		t.Fatal(got)
	}
	a.do("PATCH", fmt.Sprintf("/api/campaign_emails/%d", first), fmt.Sprintf(`{"cem_version":%s,"cem_body":"Other"}`, a.version("campaign_emails", first, "cem")), 422)
	a.token = "ops"
	a.do("GET", "/api/campaign_emails", "", 404)
	a.do("GET", "/api/web_forms", "", 404)
}
