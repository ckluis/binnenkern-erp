package erp_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	if x := a.row("campaign_emails", empty); x["cem_status"] != "Stopped" || x["cem_problem"] != "The subject is empty for this person." {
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
