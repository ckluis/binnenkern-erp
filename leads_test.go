package erp_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

func (a *suite) one(path string) map[string]any {
	a.t.Helper()
	var x map[string]any
	if e := json.Unmarshal([]byte(a.get(path)), &x); e != nil {
		a.t.Fatal(e)
	}
	return x
}

func (a *suite) run(name, route string, id int, more string, status int) string {
	a.t.Helper()
	prefix := map[string]string{"leads": "led", "opportunities": "opp", "accounts": "acc", "contacts": "con", "quotas": "qta", "campaigns": "cpg", "campaign_members": "cpm", "offline_sales": "ofs", "gift_cards": "gfc", "loyalty_cards": "lyc", "sale_returns": "trt", "sales": "tsl"}[route]
	return a.do("POST", "/api/actions/"+name, fmt.Sprintf(`{"id":%d,"version":%s%s}`, id, a.version(route, id, prefix), more), status)
}

func (a *suite) talk(status int, pairs ...string) string {
	a.t.Helper()
	form := url.Values{}
	for i := 0; i < len(pairs); i += 2 {
		form.Add(pairs[i], pairs[i+1])
	}
	r := httptest.NewRequest("POST", "http://localhost/api/discussions", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Accept", "application/json")
	r.Header.Set("Authorization", "Bearer "+a.token)
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	if w.Code != status {
		a.t.Fatalf("%v: %d %s", pairs, w.Code, w.Body.String())
	}
	return w.Body.String()
}

func selling(t *testing.T, more ...bk.Identity) *suite {
	t.Helper()
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "seller", User: 1, Role: "sales", Secret: "sales", Purposes: []string{"sales"}},
		{Login: "ops", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "admin", User: 3, Role: "admin", Secret: "admin"},
	}
	o.Identities = append(o.Identities, more...)
	return open(t, o)
}

// A lead becomes one deal, with an account and a contact that exist only once.
func TestLeads(t *testing.T) {
	apart(t)
	a := selling(t)
	a.token = "sales"
	accounts, contacts := len(a.list("accounts")), len(a.list("contacts"))
	has(t, a.get("/leads"), "Kestrel Freight", "New lead", "Dropped")
	has(t, a.get("/leads/2"), "You may know them already", "Harbor Foods")

	// Contact, qualify and convert.
	a.run("contact_lead", "leads", 1, `,"led_next":"2027-01-04"`, 200)
	lead := a.one("/api/leads/1")
	if lead["led_status"] != "Contacted" || lead["led_contacted"] == nil || lead["led_next"] != "2027-01-04" {
		t.Fatalf("contacted lead %v", lead)
	}
	a.run("qualify_lead", "leads", 1, "", 200)
	a.run("convert_lead", "leads", 1, `,"opp_name":"Fleet system","opp_amount":48000,"opp_closeDate":"2027-02-01"`, 200)
	if n, m := len(a.list("accounts")), len(a.list("contacts")); n != accounts+1 || m != contacts+1 {
		t.Fatalf("%d accounts and %d contacts, had %d and %d", n, m, accounts, contacts)
	}
	var deal map[string]any
	for _, x := range a.list("opportunities") {
		if x["opp_led_fk"] == 1.0 {
			deal = x
		}
	}
	if deal == nil || deal["opp_source"] != "Website" || deal["opp_stage"] != "qualification" || deal["opp_con_fk"] == nil {
		t.Fatalf("deal %v", deal)
	}
	account := a.one(fmt.Sprintf("/api/accounts/%v", deal["opp_acc_fk"]))
	if account["acc_name"] != "Kestrel Freight" || account["acc_city"] != "Denver" {
		t.Fatalf("account %v", account)
	}
	has(t, a.get("/leads/1"), "Became the deal", "Fleet system")
	has(t, a.get(fmt.Sprintf("/opportunities/%v", deal["opp_id"])), "LED-1")
	lead = a.one("/api/leads/1")
	if lead["led_closed"] == nil || lead["led_next"] != nil {
		t.Fatalf("converted lead %v", lead)
	}
	a.run("convert_lead", "leads", 1, `,"opp_name":"Again","opp_amount":1,"opp_closeDate":"2027-02-01"`, 409)

	// An account that exists is used again, and gets the new person.
	a.run("convert_lead", "leads", 2, `,"opp_name":"Shelf labels","opp_acc_fk":2,"opp_amount":9500,"opp_closeDate":"2027-02-01"`, 200)
	if n, m := len(a.list("accounts")), len(a.list("contacts")); n != accounts+1 || m != contacts+2 {
		t.Fatalf("%d accounts and %d contacts after the second lead", n, m)
	}

	// Dropping needs a reason, and can be undone.
	a.run("drop_lead", "leads", 4, "", 422)
	a.run("drop_lead", "leads", 4, `,"led_reason":"No budget"`, 200)
	has(t, a.get("/leads/4"), "No budget", "Reopen")
	a.run("reopen_lead", "leads", 4, `,"led_next":"2027-01-08"`, 200)
	if lead = a.one("/api/leads/4"); lead["led_status"] != "Contacted" || lead["led_reason"] != nil || lead["led_closed"] != nil {
		t.Fatalf("reopened lead %v", lead)
	}
	a.token = "ops"
	a.do("GET", "/api/leads/1", "", 404)
	a.do("GET", "/leads", "", 404)
}

// A deal is never lost without a reason, on any way to get there.
func TestLostDeals(t *testing.T) {
	apart(t)
	a := selling(t)
	a.token = "sales"
	body := `{"opp_version":` + a.version("opportunities", 100, "opp") + `,"opp_stage":"closedLost"}`
	has(t, a.do("PATCH", "/api/opportunities/100", body, 422), "Reason lost")
	a.run("lose_deal", "opportunities", 100, "", 422)
	a.run("lose_deal", "opportunities", 100, `,"opp_lossReason":"Price","opp_lostTo":"Acme"`, 200)
	deal := a.one("/api/opportunities/100")
	if deal["opp_stage"] != "closedLost" || deal["opp_lostAt"] == nil {
		t.Fatalf("lost deal %v", deal)
	}
	has(t, a.get("/opportunities/100"), "Lost because", "Price", "Acme", "Reopen")
	has(t, a.get("/outcomes"), "Price · 1", "Acme · 1", "Where leads come from")
	a.run("reopen_deal", "opportunities", 100, `,"opp_closeDate":"2027-03-01"`, 200)
	deal = a.one("/api/opportunities/100")
	if deal["opp_stage"] != "qualification" || deal["opp_lossReason"] != nil || deal["opp_lostTo"] != nil || deal["opp_lostAt"] != nil {
		t.Fatalf("reopened deal %v", deal)
	}
	without(t, a.get("/outcomes"), "Price · 1")
}

// People talk on any record they can read, and hear about it in the inbox.
func TestTalk(t *testing.T) {
	apart(t)
	a := selling(t)
	a.token = "sales"
	if !a.inbox().has("discussions/orders/1") {
		t.Fatal("the mention in the sample data is not waiting")
	}
	for _, path := range []string{"/orders/1", "/leads/1", "/opportunities/100", "/accounts/1", "/contacts/201", "/tasks/301", "/products/1", "/quotes/1"} {
		has(t, a.get(path), "Write to your colleagues")
	}
	a.talk(200, "about", "orders/1", "text", "@Maya Chen see LED-1 for the route")
	a.talk(200, "about", "leads/1", "text", "@Maya Chen a secret about the lead")
	a.token = "ops"
	box := a.do("GET", "/api/inbox", "", 200)
	has(t, box, "mentioned you: @Maya Chen see LED-1")
	without(t, box, "a secret", "Kestrel")
	page := a.get("/orders/1")
	has(t, page, "see LED-1")
	without(t, page, "/leads/1", "Kestrel")
	a.do("GET", "/api/discussions?about=leads/1", "", 404)
	a.talk(404, "about", "leads/1", "text", "Hello")
	a.token = "sales"
	has(t, a.get("/leads/1"), "Mentioned in", "SOR-1")
}

// Older data has no leads and may have lost deals without a reason.
func TestUpgradeToLeads(t *testing.T) {
	apart(t)
	b, e := os.ReadFile("testdata/before-leads.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/opportunities/102"), "No reason recorded")
	has(t, a.get("/outcomes"), "never recorded")
	has(t, a.get("/orders/1"), "Nobody has written here yet")
	// A lost deal without a reason can still be edited and reopened.
	a.do("PATCH", "/api/opportunities/102", `{"opp_version":`+a.version("opportunities", 102, "opp")+`,"opp_name":"Fleet telemetry 2"}`, 200)
	a.run("reopen_deal", "opportunities", 102, `,"opp_closeDate":"2027-03-01"`, 200)
	a.do("POST", "/api/leads", `{"led_company":"New Co","led_source":"Website","led_usr_owner_fk":1}`, 200)
	a = open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/leads"), "New Co")
	a.statementsAgree()
	a.placesAgree()
}
