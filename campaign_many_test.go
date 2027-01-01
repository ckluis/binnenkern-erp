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

// Everybody on a long list gets one email, and what is noted about it is still
// right after a restart halfway. A campaign email that cannot go out stops, and
// one person who cannot get it is skipped. Neither holds up the others.
func TestCampaignEmailsToMany(t *testing.T) {
	apart(t)
	out := t.TempDir()
	o := bk.Options{Now: clock, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Address: "https://erp.example",
		Mailer: &bk.Mailer{Folder: out, From: "office@fieldwork.example"}}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{{Login: "seller", User: 1, Role: "sales", Secret: "sales", Purposes: []string{"sales"}}, {Login: "boss", User: 1, Role: "admin", Secret: "boss"}}
	x, e := bk.Open(o)
	if e != nil {
		t.Fatal(e)
	}
	a := &suite{t, x.Handler(), "sales"}
	closed := false
	defer func() {
		if !closed {
			x.Close()
		}
	}()
	const list, many = 27, 28
	campaign := func(name string) int {
		id := a.added("campaigns", fmt.Sprintf(`{"cpg_name":%q}`, name), "cpg_id")
		a.does("start_campaign", "campaigns", id, "", 200)
		return id
	}
	bad, good := campaign("Bad"), campaign("Good")
	invite := func(to int, name, person string) {
		t.Helper()
		id := a.added("leads", fmt.Sprintf(`{"led_company":%q%s,"led_email":"%s@many.example"}`, name+" Ltd", person, name), "led_id")
		a.does("invite_lead", "leads", id, fmt.Sprintf(`"cpm_cpg_fk":%d`, to), 200)
	}
	invite(bad, "first", "")
	// Nobody on this list has a name, so it stops by itself.
	unnamed := campaign("Unnamed")
	for i := range 6 {
		invite(unnamed, "u"+string(rune('a'+i)), "")
	}
	invite(good, "nameless", "")
	invite(good, "NAMELESS", `,"led_person":"Same address"`)
	for i := range list {
		invite(good, "p"+string(rune('a'+i/10))+string(rune('a'+i%10)), fmt.Sprintf(`,"led_person":"Person %d"`, i))
	}
	write := func(to int, subject string) int {
		id := a.added("campaign_emails", fmt.Sprintf(`{"cem_cpg_fk":%d,"cem_subject":%q,"cem_body":"Hello"}`, to, subject), "cem_id")
		a.does("start_campaign_email", "campaign_emails", id, "", 200)
		return id
	}
	wrong, empty, right := write(bad, "Hi {{led_nothing}}"), write(unnamed, "{first name}"), write(good, "{first name}")
	letters := func() int { files, _ := os.ReadDir(out); return len(files) }
	until := time.Now().Add(2 * time.Minute)
	wait := func(n int) {
		t.Helper()
		for letters() < n {
			if time.Now().After(until) {
				t.Fatalf("%d emails went out, wanted %d", letters(), n)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	wait(5)
	x.Close()
	closed = true
	a = open(t, o)
	a.token = "sales"
	wait(many)
	time.Sleep(time.Second)
	if n := letters(); n != many {
		t.Fatal(n)
	}
	reached := 0
	for _, x := range a.rows("campaign_members") {
		if x["cpm_status"] == "Contacted" && fmt.Sprint(x["cpm_cpg_fk"]) == fmt.Sprint(good) {
			reached++
		}
	}
	if reached != many {
		t.Fatalf("%d people are noted as reached, wanted %d", reached, many)
	}
	page := a.get(fmt.Sprintf("/campaign_emails/%d", right))
	has(t, page, "The subject is empty for this person.")
	has(t, page, fmt.Sprintf("<dt>Sent</dt><dd>%d", many), "<dt>Not sent</dt><dd>1<", "Some people did not get it.", "nameless Ltd")
	if strings.Contains(page, "This cannot go out yet") || strings.Contains(page, "It stopped") {
		t.Fatal("the page tells about a fault that is not there")
	}
	if x := a.row("campaign_emails", wrong); x["cem_status"] != "Stopped" || !strings.Contains(fmt.Sprint(x["cem_problem"]), "led_nothing") {
		t.Fatal(x)
	}
	has(t, a.get(fmt.Sprintf("/campaign_emails/%d", wrong)), "It stopped.")
	// After a repair it starts again, and those who were skipped get it.
	if x := a.row("campaign_emails", empty); x["cem_status"] != "Stopped" || x["cem_problem"] != "Nobody of the first 6 people could get it." {
		t.Fatal(x)
	}
	a.do("PATCH", fmt.Sprintf("/api/campaign_emails/%d", empty), fmt.Sprintf(`{"cem_version":%s,"cem_subject":"Better"}`, a.version("campaign_emails", empty, "cem")), 200)
	a.does("start_campaign_email", "campaign_emails", empty, "", 200)
	wait(many + 6)
	page = a.get(fmt.Sprintf("/campaign_emails/%d", empty))
	has(t, page, "<dt>Sent</dt><dd>6", "<dt>Not sent</dt><dd>0<")
	a.token = "boss"
	a.do("PATCH", "/api/users/1", `{"usr_version":`+a.version("users", 1, "usr")+`,"usr_language":"nl-NL"}`, 200)
	has(t, a.get(fmt.Sprintf("/campaign_emails/%d", wrong)), "Het versturen is gestopt.", "De e-mail noemt")
	has(t, a.get(fmt.Sprintf("/campaign_emails/%d", right)), "Sommige mensen hebben hem niet gekregen.", "Het onderwerp is leeg voor deze persoon.")
}

// People without a name at the front of a list do not keep it from the others,
// and an email that cannot be saved is no secret of the log.
func TestCampaignEmailsGoOn(t *testing.T) {
	apart(t)
	var ahead atomic.Int64
	out, kept := t.TempDir(), t.TempDir()
	o := bk.Options{Now: func() time.Time { return clock().Add(time.Duration(ahead.Load())) }, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(kept, "state.json"), Address: "https://erp.example",
		Mailer: &bk.Mailer{Folder: out, From: "office@fieldwork.example"}}
	o.Identities = []bk.Identity{{Login: "seller", User: 1, Role: "sales", Secret: "sales", Purposes: []string{"sales"}}, {Login: "boss", User: 1, Role: "admin", Secret: "boss"}}
	a := open(t, o)
	a.token = "boss"
	campaign := a.added("campaigns", `{"cpg_name":"Late names"}`, "cpg_id")
	a.does("start_campaign", "campaigns", campaign, "", 200)
	for i := range 9 {
		person := ""
		if i > 6 {
			person = `,"led_person":"Zoe"`
		}
		id := a.added("leads", fmt.Sprintf(`{"led_company":"Firm %d"%s,"led_email":"l%d@many.example"}`, i, person, i), "led_id")
		a.does("invite_lead", "leads", id, fmt.Sprintf(`"cpm_cpg_fk":%d`, campaign), 200)
	}
	write := func(subject, more string) int {
		id := a.added("campaign_emails", fmt.Sprintf(`{"cem_cpg_fk":%d,"cem_subject":%q,"cem_body":"Hello"%s}`, campaign, subject, more), "cem_id")
		a.does("start_campaign_email", "campaign_emails", id, "", 200)
		return id
	}
	until := func(what string, right func() bool) {
		t.Helper()
		for range 1400 {
			if right() {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal(what)
	}
	letters := func() int { files, _ := os.ReadDir(out); return len(files) }
	first := write("{first name}", "")
	page := func(id int) string { return a.get(fmt.Sprintf("/campaign_emails/%d", id)) }
	until("nobody further down the list got it", func() bool {
		x := page(first)
		return letters() == 2 && strings.Contains(x, "<dt>Sent</dt><dd>2") && strings.Contains(x, "<dt>Not sent</dt><dd>7<")
	})
	if x := a.row("campaign_emails", first); x["cem_status"] != "Sending" {
		t.Fatal(x)
	}

	// The follow-up is due while nothing can be saved.
	next := write("Again", `,"cem_days":3`)
	if os.Getuid() == 0 {
		t.Skip("nothing keeps this user from writing")
	}
	os.Chmod(kept, 0500)
	defer os.Chmod(kept, 0700)
	ahead.Store(int64(4 * 24 * time.Hour))
	until("the page does not say that nothing is saved", func() bool { return strings.Contains(page(next), "An email could not be saved.") })
	has(t, a.get("/inbox"), "An email could not be saved. It goes on at")
	a.token = "sales"
	without(t, a.get("/inbox"), "An email could not be saved.")
	without(t, page(next), "permission denied")
	os.Chmod(kept, 0700)
	ahead.Add(int64(11 * time.Minute))
	until("it did not go on by itself", func() bool { return letters() == 4 })
	without(t, page(next), "An email could not be saved.")
}

// No more go out on one day than the application allows, for all campaign emails
// together. The rest follows the next day, and nobody gets one twice.
func TestCampaignEmailsInADay(t *testing.T) {
	apart(t)
	dir := demo(t)
	file := filepath.Join(dir, "app.json")
	text, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	less := strings.Replace(string(text), `"Daily": 1000,`, `"Daily": 3,`, 1)
	if less == string(text) {
		t.Fatal("the number for a day is not there")
	}
	if e = os.WriteFile(file, []byte(less), 0o600); e != nil {
		t.Fatal(e)
	}
	var ahead atomic.Int64
	out := t.TempDir()
	a := open(t, bk.Options{Now: func() time.Time { return clock().Add(time.Duration(ahead.Load())) }, Dir: dir, FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), Address: "https://erp.example",
		Mailer:     &bk.Mailer{Folder: out, From: "office@fieldwork.example"},
		Identities: []bk.Identity{{Login: "seller", User: 1, Role: "sales", Secret: "sales", Purposes: []string{"sales"}}}})
	a.token = "sales"
	var mailings []int
	for c := range 2 {
		campaign := a.added("campaigns", fmt.Sprintf(`{"cpg_name":"Round %d"}`, c), "cpg_id")
		a.does("start_campaign", "campaigns", campaign, "", 200)
		for i := range 4 {
			id := a.added("leads", fmt.Sprintf(`{"led_company":"Firm %d %d","led_email":"c%dl%d@many.example"}`, c, i, c, i), "led_id")
			a.does("invite_lead", "leads", id, fmt.Sprintf(`"cpm_cpg_fk":%d`, campaign), 200)
		}
		id := a.added("campaign_emails", fmt.Sprintf(`{"cem_cpg_fk":%d,"cem_subject":"Letter %d","cem_body":"Hello"}`, campaign, c), "cem_id")
		a.does("start_campaign_email", "campaign_emails", id, "", 200)
		mailings = append(mailings, id)
	}
	letters := func() int { files, _ := os.ReadDir(out); return len(files) }
	for day, want := range []int{3, 6, 8} {
		for i := 0; letters() < want; i++ {
			if i == 1400 {
				t.Fatalf("day %d: %d emails went out, wanted %d", day+1, letters(), want)
			}
			time.Sleep(25 * time.Millisecond)
		}
		// The server writes them in a round every ten seconds. On the first day one
		// more round goes by, which must not start counting again.
		if day == 0 {
			time.Sleep(11 * time.Second)
		}
		time.Sleep(time.Second)
		if n := letters(); n != want {
			t.Fatalf("day %d: %d emails went out, wanted %d", day+1, n, want)
		}
		ahead.Add(int64(24 * time.Hour))
	}
	to := map[string]int{}
	files, _ := os.ReadDir(out)
	for _, f := range files {
		letter, e := os.ReadFile(filepath.Join(out, f.Name()))
		if e != nil {
			t.Fatal(e)
		}
		to[regexp.MustCompile(`c[01]l[0-3]@many\.example`).FindString(string(letter))]++
	}
	if len(to) != 8 || to[""] != 0 {
		t.Fatal("not everybody got one: ", to)
	}
	for _, id := range mailings {
		has(t, a.get(fmt.Sprintf("/campaign_emails/%d", id)), "<dt>Sent</dt><dd>4", "<dt>Not sent</dt><dd>0<")
	}
}
