package erp_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

var rep = bk.Identity{Login: "rep", User: 3, Role: "rep", Secret: "rep"}
var leader = bk.Identity{Login: "leader", User: 2, Team: []int{3}, Role: "manager", Secret: "leader"}
var board = bk.Identity{Login: "board", User: 4, Role: "executive", Secret: "board"}

func (a *suite) added(route, body, key string) int {
	a.t.Helper()
	var x map[string]any
	if e := json.Unmarshal([]byte(a.do("POST", "/api/"+route, body, 200)), &x); e != nil {
		a.t.Fatal(e)
	}
	return int(x[key].(float64))
}

// A target belongs to a person, a team, a territory or everybody, and the
// forecast sets it next to what is won and what people are sure of.
func TestTargets(t *testing.T) {
	apart(t)
	a := selling(t, rep, board, leader)
	a.token = "admin"
	type line struct {
		Title             string
		Goal, Call        *float64
		Won, Sure, Likely float64
		Expected, Best    float64
	}
	read := func(ask string) (total line, rows map[string]line) {
		t.Helper()
		var x struct {
			Total line
			Rows  []line
		}
		if e := json.Unmarshal([]byte(a.do("GET", "/api/forecasts/deals"+ask, "", 200)), &x); e != nil {
			t.Fatal(e)
		}
		rows = map[string]line{}
		for _, r := range x.Rows {
			rows[r.Title] = r
		}
		return x.Total, rows
	}
	all, people := read("?period=2026-Q4")
	if all.Goal == nil || *all.Goal != 800000 || all.Won != 56000 || all.Expected != all.Won+all.Sure || all.Best != all.Expected+all.Likely {
		t.Error(all)
	}
	if x := people["Alex Morgan"]; x.Goal == nil || *x.Goal != 420000 || x.Call == nil || *x.Call != 390000 {
		t.Error(x)
	}
	// One target for a person and a period, and a month next to a quarter.
	has(t, a.do("POST", "/api/quotas", `{"qta_name":"2026-Q4","qta_usr_fk":1,"qta_amount":1}`, 422), "another target of this person")
	a.do("POST", "/api/quotas", `{"qta_name":"2026-Q4","qta_amount":1}`, 422)
	a.do("POST", "/api/quotas", `{"qta_name":"2026-13","qta_usr_fk":1,"qta_amount":1}`, 422)
	a.added("quotas", `{"qta_name":"2026-12","qta_usr_fk":1,"qta_amount":150000}`, "qta_id")
	a.added("quotas", `{"qta_name":"2026-Q4","qta_tem_fk":1,"qta_amount":500000}`, "qta_id")
	if _, teams := read("?period=2026-Q4&by=team"); teams["Product"].Goal == nil || *teams["Product"].Goal != 500000 {
		t.Error(teams)
	}
	if _, places := read("?period=2026-Q4&by=territory"); places["East"].Goal == nil || *places["East"].Goal != 260000 {
		t.Error(places)
	}
	has(t, a.get("/forecast?period=2026-Q4"), "won of $800,000", "Alex Morgan", "Say what I expect", "Set targets")
	has(t, a.get("/forecast?period=2026-Q4&targets=1"), "Everybody", `value="800000"`, `name="qta_tty_fk"`, "Midwest and South")

	// A salesperson sees and judges their own deals, and says what they expect.
	a.token = "rep"
	page := a.get("/api/forecasts/deals?period=2026-Q4")
	has(t, page, "Studio rollout")
	if strings.Contains(page, "Alex Morgan") || strings.Contains(page, "Fleet telemetry") {
		t.Error("a rep sees the deals of others")
	}
	a.run("judge_deal", "opportunities", 104, `,"opp_forecast":"commit"`, 200)
	if own, _ := read("?period=2026-Q4"); own.Sure != 36000 || own.Goal == nil || *own.Goal != 80000 {
		t.Error(own)
	}
	// Whoever leads them sees and judges the same deal, and nobody else's.
	a.token = "leader"
	if below, rows := read("?period=2026-Q4"); below.Sure != 36000 || rows["Sam Rivera"].Sure != 36000 || rows["Alex Morgan"].Title != "" {
		t.Error(below, rows)
	}
	a.run("judge_deal", "opportunities", 104, `,"opp_forecast":"upside"`, 200)
	a.do("GET", "/api/opportunities/102", "", 404)
	a.token = "rep"
	a.run("call_forecast", "quotas", 3, `,"qta_call":70000,"qta_note":"Studio rollout is as good as signed."`, 200)
	a.do("PATCH", "/api/quotas/3", `{"qta_amount":1,"qta_version":2}`, 403)
	a.do("POST", "/api/actions/call_forecast", `{"id":1,"version":1,"qta_call":1}`, 404)
	a.do("POST", "/api/quotas", `{"qta_name":"2027-Q2","qta_usr_fk":3,"qta_amount":1}`, 403)
	a.token = "sales"
	has(t, a.get("/forecast?period=2026-Q4"), "You see your own deals", "Route optimization")
	a.token = "board"
	if everybody, _ := read("?period=2026-Q4"); everybody.Goal == nil || *everybody.Goal != 800000 {
		t.Error(everybody)
	}
	a.run("judge_deal", "opportunities", 104, `,"opp_forecast":"upside"`, 403)
	a.token = "ops"
	a.do("GET", "/api/forecasts/deals", "", 403)
}

// Customers and leads find their territory by where they are, at once and
// also when the places change. A choice by hand goes first.
func TestTerritories(t *testing.T) {
	apart(t)
	a := selling(t, rep)
	a.token = "admin"
	where := func(id int, want any) {
		t.Helper()
		if x := a.one(fmt.Sprintf("/api/accounts/%d", id)); x["acc_tty_fk"] != want {
			t.Errorf("account %d is in territory %v, not %v", id, x["acc_tty_fk"], want)
		}
	}
	where(3, 1.0)
	where(9, 4.0)
	id := a.added("territories", `{"tty_name":"New York City food","tty_usr_fk":5,"territory_rules":[{"ttr_city":"New York","ttr_industry":"Food"}]}`, "tty_id")
	where(3, 1.0)
	one := a.added("accounts", `{"acc_name":"Corner Bakery","acc_city":"New York","acc_region":"New York","acc_country":"United States","acc_industry":"Food","acc_usr_owner_fk":1}`, "acc_id")
	where(one, float64(id))
	// Two territories cannot claim the same place.
	a.do("POST", "/api/territories", `{"tty_name":"Again","territory_rules":[{"ttr_city":"New York","ttr_industry":"Food"}]}`, 422)
	// Whoever looks after it becomes the owner.
	a.token = "sales"
	a.run("place_account", "accounts", one, "", 200)
	a.token = "admin"
	if x := a.one(fmt.Sprintf("/api/accounts/%d", one)); x["acc_usr_owner_fk"] != 5.0 {
		t.Error(x["acc_usr_owner_fk"])
	}
	// The place moves, and so does the customer.
	a.do("PATCH", fmt.Sprintf("/api/territories/%d", id), fmt.Sprintf(`{"tty_version":%s,"territory_rules":[]}`, a.version("territories", id, "tty")), 200)
	where(one, 1.0)
	a.do("PATCH", fmt.Sprintf("/api/accounts/%d", one), fmt.Sprintf(`{"acc_version":%s,"acc_tty_own_fk":4}`, a.version("accounts", one, "acc")), 200)
	where(one, 4.0)
	has(t, a.get(fmt.Sprintf("/accounts/%d", one)), "Chosen by hand", "/territories/4")
	has(t, a.get("/territories/4"), "Corner Bakery", "Put here by hand")
	has(t, a.get("/territories/1"), "Massachusetts", "Any")
	has(t, a.get("/territories/1?tab=edit"), `list="known-region"`, `id="known-region"`, `<option value="Texas">`)
	// A lead keeps its place when it becomes a customer.
	a.token = "sales"
	lead := a.added("leads", `{"led_company":"Dock Nine","led_person":"Ana","led_city":"Seattle","led_region":"Washington","led_country":"United States","led_source":"Website"}`, "led_id")
	if x := a.one(fmt.Sprintf("/api/leads/%d", lead)); x["led_tty_fk"] != 3.0 {
		t.Error(x["led_tty_fk"])
	}
	a.run("place_lead", "leads", lead, "", 200)
	a.run("convert_lead", "leads", lead, `,"opp_name":"Dock sensors","opp_amount":9000,"opp_closeDate":"2027-02-01"`, 200)
	has(t, a.get("/territories/3"), "Dock Nine")
	// Only an administrator divides the customers.
	a.do("POST", "/api/territories", `{"tty_name":"Mine"}`, 403)
	a.token = "ops"
	a.do("GET", "/api/territories", "", 404)
}

// A campaign has a list of people, and counts the leads and deals it led to.
func TestCampaigns(t *testing.T) {
	apart(t)
	a := selling(t, rep, board)
	a.token = "sales"
	id := a.added("campaigns", `{"cpg_name":"Spring visit","cpg_kind":"Event","cpg_budget":1000,"cpg_spent":400}`, "cpg_id")
	a.run("start_campaign", "campaigns", id, "", 200)
	invite := fmt.Sprintf(`,"cpm_cpg_fk":%d`, id)
	a.run("invite_lead", "leads", 2, invite, 200)
	a.run("invite_contact", "contacts", 201, invite, 200)
	a.run("invite_contact", "contacts", 201, invite, 422)
	members := []int{}
	for _, x := range a.rows("campaign_members") {
		if x["cpm_cpg_fk"] == float64(id) {
			members = append(members, int(x["cpm_id"].(float64)))
		}
	}
	if len(members) != 2 {
		t.Fatal(members)
	}
	a.run("meet_member", "campaign_members", members[0], "", 200)
	lead := a.added("leads", fmt.Sprintf(`{"led_company":"Visitor Ltd","led_person":"Bo","led_source":"Event","led_cpg_from_fk":%d}`, id), "led_id")
	a.run("convert_lead", "leads", lead, `,"opp_name":"Visitor deal","opp_amount":5000,"opp_closeDate":"2027-02-01"`, 200)
	x := a.one(fmt.Sprintf("/api/campaigns/%d", id))
	for k, want := range map[string]float64{"cpg_people": 2, "cpg_reached": 1, "cpg_answers": 1, "cpg_leads": 1, "cpg_good": 1, "cpg_deals": 1, "cpg_wins": 0, "cpg_open": 5000, "cpg_won": 0, "cpg_result": -400} {
		if x[k] != want {
			t.Errorf("%s is %v, not %v", k, x[k], want)
		}
	}
	has(t, a.get(fmt.Sprintf("/campaigns/%d", id)), "Visitor deal", "Visitor Ltd", "Took part", "$400 each")
	has(t, a.do("GET", "/api/forecasts/deals?period=2027-Q1&by=campaign", "", 200), "Spring visit")
	a.run("finish_campaign", "campaigns", id, `,"cpg_spent":900`, 200)
	a.run("start_campaign", "campaigns", id, "", 409)
	if out := a.run("invite_lead", "leads", 4, invite, 422); !strings.Contains(out, "ampaign") {
		t.Error(out)
	}
	a.token = "board"
	has(t, a.do("GET", "/api/campaigns", "", 200), "Spring visit")
	a.do("POST", "/api/campaigns", `{"cpg_name":"Mine"}`, 403)
	a.token = "ops"
	a.do("GET", "/api/campaigns", "", 404)
}
