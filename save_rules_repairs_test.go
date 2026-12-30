package erp_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// refusing opens the demo for people who meet the rules of an administrator.
func refusing(t *testing.T) (*suite, func(say, rule string, status int) string) {
	t.Helper()
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL == "" {
		o.File = filepath.Join(t.TempDir(), "state.json")
	} else {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
		{Login: "sales", User: 2, Role: "sales", Purposes: []string{"sales"}, Secret: "sales"},
		{Login: "finance", User: 4, Role: "finance", Secret: "finance"},
		{Login: "warehouse", User: 3, Role: "fulfillment", Secret: "fulfillment"},
	}
	a := open(t, o)
	a.token = "admin"
	return a, func(say, rule string, status int) string {
		t.Helper()
		was := a.token
		a.token = "admin"
		defer func() { a.token = was }()
		return a.do("POST", "/api/save-rules", fmt.Sprintf(`{"op":"save","say":%q,"rule":%s}`, say, rule), status)
	}
}

// What the application works out itself is no reason to refuse the work of
// somebody who did not touch the record.
func TestSaveRulesLetWorkGoOn(t *testing.T) {
	a, rule := refusing(t)

	// A deal takes its next step from its first open task.
	const next = "Write the next step before the deal goes on"
	deal := a.add("opportunities", `{"opp_name":"Lamps","opp_acc_fk":1,"opp_amount":120,"opp_stage":"discovery"}`)
	task := a.add("tasks", fmt.Sprintf(`{"tsk_name":"Call them","tsk_opp_fk":%d,"tsk_dueDate":"2027-01-10"}`, deal))
	a.change("opportunities", deal, "opp", `"opp_stage":"proposal"`, 200)
	rule(next, `{"of":"opportunities","if":[{"field":"opp_stage","op":"eq","values":["proposal","negotiation"]},{"field":"opp_nextStep","op":"missing"}]}`, 200)
	a.token = "sales"
	a.does("complete_task", "tasks", task, "", 200)
	a.holds("opportunities", deal, map[string]any{"opp_nextStep": nil})
	// The page counts the deal, and it goes no further without a next step.
	a.token = "admin"
	has(t, a.get("/app/save_rules?id=1"), fmt.Sprintf(`href="/app/opportunities/%d"`, deal))
	has(t, a.change("opportunities", deal, "opp", `"opp_stage":"negotiation"`, 422), next)

	// A payment lowers what a customer owes, and never waits for a rule.
	rule("Fill in the renewal date", `{"of":"accounts","any":true,"if":[{"field":"acc_owed","op":"gt","values":["-1"]}]}`, 200)
	a.token = "finance"
	a.does("collect_account", "accounts", 1, `"pay_amount":50,"pay_date":"2026-12-16","pay_reference":"RULE-1"`, 200)

	// Nobody reads a sentence about a list that they cannot open.
	const secret = "Invoices above ten need a second look"
	rule(secret, `{"of":"invoices","if":[{"field":"inv_amount","op":"gt","values":["10"]}]}`, 200)
	a.token = "admin"
	order := a.add("orders", `{"sor_name":"Tablets","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":8,"sol_quantity":1,"sol_price":100}]}`)
	a.does("book_order", "orders", order, "", 200)
	a.does("release_order", "orders", order, "", 200)
	a.token = "fulfillment"
	a.do("GET", "/api/invoices", "", 404)
	said := a.does("deliver_order", "orders", order, `"dlv_date":"2026-12-23"`, 422)
	has(t, said, "A rule of an administrator does not allow this. Ask them about rule 3")
	without(t, said, secret, "INV-")
}

// A rule that names a record that is gone says so where an administrator looks.
func TestSaveRulesThatStopped(t *testing.T) {
	a, rule := refusing(t)
	one, two := a.add("accounts", `{"acc_name":"Zeta One"}`), a.add("accounts", `{"acc_name":"Zeta Two"}`)
	rule("Not for them", fmt.Sprintf(`{"of":"orders","if":[{"field":"sor_acc_fk","op":"eq","values":["%d"]}]}`, two), 200)
	without(t, a.get("/app/inbox"), "Rules that no longer work")
	a.do("POST", "/api/merges/accounts", fmt.Sprintf(`{"keep":%d,"other":%d,"keep_version":%s,"other_version":%s}`, one, two, a.version("accounts", one, "acc"), a.version("accounts", two, "acc")), 200)
	has(t, a.get("/app/inbox"), "Rules that no longer work", "Not for them", `/app/save_rules?id=1`)
	a.token = "sales"
	without(t, a.get("/app/inbox"), "Rules that no longer work")

	// A field that a company made for personal data keeps what it says to itself.
	a.token = "admin"
	a.do("POST", "/api/own-fields", `{"op":"add","resource":"leads","kind":"text","label":"Private","personal":true}`, 200)
	rule("Tell us", `{"of":"leads","if":[{"field":"led_x_private","op":"eq","values":["Kim Personal"]}]}`, 200)
	kept := a.get("/api/save-rules")
	has(t, kept, "Private is empty")
	without(t, kept, "Kim Personal")
}

// Customers read what was written for them, on the page where they are.
func TestSaveRulesInThePortal(t *testing.T) {
	a, rule := refusing(t)
	staff := &browser{t: t, h: a.h, cookies: map[string]string{}, bearer: "sales"}
	contact := a.add("contacts", `{"con_name":"Ann Test","con_email":"ann@customer.example","con_acc_fk":1,"con_usr_owner_fk":2}`)
	link := portalWays.FindStringSubmatch(staff.do("POST", "/outsiders", 200, "person", fmt.Sprint(contact), "do", "invite"))
	ann := &customer{t: t, h: a.h, cookies: map[string]string{}}
	ann.do("POST", "/portal/join", 200, "key", link[1], "password", "seven quiet harbour lamps")
	ann.do("POST", "/portal/login", 303, "login", "ann@customer.example", "password", "seven quiet harbour lamps")
	quote := a.add("quotes", `{"quo_name":"Lamps","quo_acc_fk":1,"quo_ter_fk":1,"quo_until":"2027-01-20","quote_lines":[{"qul_name":"Lamp","qul_quantity":3,"qul_price":40}]}`)
	a.does("send_quote", "quotes", quote, "", 200)
	accept := func() string {
		t.Helper()
		at := fmt.Sprintf("/portal/quotes/%d", quote)
		return ann.do("POST", at, 422, "do", "accept_quote", "version", portalAt.FindStringSubmatch(ann.do("GET", at, 200))[1])
	}
	rule("Colleagues only", `{"of":"orders","if":[{"field":"sor_reference","op":"missing"}]}`, 200)
	page := accept()
	has(t, page, "This cannot be saved like this. Contact us and we will help you")
	without(t, page, "Colleagues only")
	a.do("POST", "/api/save-rules", `{"op":"save","id":1,"say":"Colleagues only","outside":"Fill in your order number or call us","rule":{"of":"orders","if":[{"field":"sor_reference","op":"missing"}]}}`, 200)
	page = accept()
	has(t, page, "Fill in your order number or call us")
	without(t, page, "Colleagues only")
}

// Two companies share their customers, and the first one keeps the rules about
// them. What one sends the other always arrives.
func TestSaveRulesBetweenCompanies(t *testing.T) {
	a, rule := refusing(t)
	a.do("POST", "/api/companies", `{"name":"Harbor Tools Inc.","word":"harbor"}`, 200)
	b := a.within("harbor")
	b.token = "admin"
	const limit = "Ask finance about the credit limit"
	rule(limit, `{"of":"accounts","if":[{"field":"acc_name","op":"contains","values":["Quayside"]}]}`, 200)
	has(t, a.do("POST", "/api/accounts", `{"acc_name":"Quayside"}`, 422), limit)
	has(t, b.do("POST", "/api/accounts", `{"acc_name":"Quayside"}`, 422), limit)
	if strings.Contains(fmt.Sprint(b.list("accounts")), "Quayside") {
		t.Fatal("the second company saved it anyway")
	}
	b.do("POST", "/api/save-rules", `{"op":"save","say":"Mine","rule":{"of":"accounts","if":[{"field":"acc_name","op":"missing"}]}}`, 422)
	has(t, b.get("/app/save_rules?new=1"), "are made in the first company")
	without(t, a.get("/app/save_rules?new=1"), "are made in the first company")
}

// A document of the other company comes in, also when it breaks a rule here:
// nobody there can fill in what this company wants to know.
func TestSaveRulesAndDealings(t *testing.T) {
	apart(t)
	a, b, customer, _ := pair(t)
	b.do("POST", "/api/save-rules", `{"op":"save","say":"Not without a day","rule":{"of":"purchases","if":[{"field":"pur_due","op":"missing"}]}}`, 200)
	order := a.add("orders", fmt.Sprintf(`{"sor_name":"Tablets","sor_acc_fk":%d,"order_lines":[{"sol_prd_fk":8,"sol_quantity":4,"sol_price":100}]}`, customer))
	a.does("book_order", "orders", order, "", 200)
	b.holds("purchases", b.last("purchases", "pur"), map[string]any{"pur_status": "Requested", "pur_company": "first", "pur_due": nil})
	has(t, b.get("/app/save_rules"), "1 record breaks it")
}

// A number that somebody fills in with an action is theirs, although nobody
// writes it directly. What the application says about another record is not.
func TestSaveRulesKnowWhoFilledItIn(t *testing.T) {
	a, rule := refusing(t)
	const limit = "Ask the board for a limit like that"
	rule(limit, `{"of":"accounts","if":[{"field":"acc_limit","op":"gt","values":["100000"]}]}`, 200)
	one := a.add("accounts", `{"acc_name":"Zeta One"}`)
	a.does("set_limit", "accounts", one, `"acc_limit":50`, 200)
	has(t, a.does("set_limit", "accounts", one, `"acc_limit":5000000`, 422), limit)
	a.holds("accounts", one, map[string]any{"acc_limit": 50})

	// Finishing a task makes another one free to start, and that one lacks an
	// estimate. Whoever finished the first cannot help that.
	first := a.add("tasks", `{"tsk_name":"First","tsk_estimate":1}`)
	second := a.add("tasks", `{"tsk_name":"Second"}`)
	a.do("POST", "/api/relations/tasks", fmt.Sprintf(`{"id":%d,"other":"%d","kind":"Blocked by"}`, second, first), 200)
	a.holds("tasks", second, map[string]any{"tsk_blocked": true})
	rule("Estimate it first", `{"of":"tasks","if":[{"field":"tsk_blocked","op":"not","values":["true"]},{"field":"tsk_estimate","op":"missing"}]}`, 200)
	a.does("complete_task", "tasks", first, "", 200)
	a.holds("tasks", second, map[string]any{"tsk_blocked": false})
}
