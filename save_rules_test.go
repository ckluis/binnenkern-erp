package erp_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// An administrator says what a record needs. Every way to save it keeps to that,
// and what was there before stays usable.
func TestSaveRules(t *testing.T) {
	apart(t)
	o := bk.Options{Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Now: clock, HoldSchedules: true}
	if o.InitDatabase = o.DatabaseURL != ""; o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
		{Login: "sales", User: 5, Role: "sales", Purposes: []string{"sales"}, Secret: "sales"},
	}
	a := open(t, o)

	// Only an administrator makes them, and the page is not in the menu of others.
	a.token = "sales"
	rule := func(say, rule string, status int) string {
		t.Helper()
		return a.do("POST", "/api/save-rules", fmt.Sprintf(`{"op":"save","say":%q,"rule":%s}`, say, rule), status)
	}
	rule("Mine", `{"of":"orders","if":[{"field":"sor_reference","op":"missing"}]}`, 403)
	a.do("GET", "/api/save-rules", "", 403)

	// Each example opens a form that needs nothing more.
	a.token = "admin"
	page := a.get("/app/save_rules")
	has(t, page, "Nothing is refused by a rule of yours yet", "No deal without a next step")
	examples := strings.Split(page, `href="/app/save_rules?new=1&`)[1:]
	if len(examples) != 5 {
		t.Fatal(len(examples), "examples")
	}
	for _, part := range examples {
		link, _, _ := strings.Cut(part, `"`)
		form := a.get("/app/save_rules?new=1&" + strings.ReplaceAll(link, "&amp;", "&"))
		without(t, form, "To do:")
		has(t, form, "Save and switch on")
	}

	// A large order without a reference stays as it is, and people can still
	// change the rest of it.
	const large = "A large order needs the purchase order number of the customer"
	old := a.add("orders", `{"sor_name":"Trial","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":1,"sol_quantity":100,"sol_price":200}]}`)
	rule(large, `{"of":"orders","if":[{"field":"sor_amount","op":"gt","values":["10000"]},{"field":"sor_reference","op":"missing"}]}`, 200)
	has(t, a.get("/app/save_rules"), large, "Total is more than 10000 and Customer reference is empty")
	has(t, a.get("/app/save_rules?id=1"), "break this rule already.", "Records that break it now", fmt.Sprintf(`href="/app/orders/%d"`, old))
	a.change("orders", old, "sor", `"sor_wish":"Before noon"`, 200)

	// A new one does not get in, a small one does, and it cannot grow too large.
	has(t, a.do("POST", "/api/orders", `{"sor_name":"Trial","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":1,"sol_quantity":100,"sol_price":200}]}`, 422), large)
	small := a.add("orders", `{"sor_name":"Trial","sor_acc_fk":1,"sor_reference":"PO-1","order_lines":[{"sol_prd_fk":1,"sol_quantity":100,"sol_price":200}]}`)
	has(t, a.change("orders", small, "sor", `"sor_reference":""`, 422), large)
	a.holds("orders", small, map[string]any{"sor_reference": "PO-1"})

	// A lead that nobody can reach. The rule never keeps what a field says.
	const reach = "Enter an email address or a phone number"
	rule(reach, `{"of":"leads","if":[{"field":"led_email","op":"missing"},{"field":"led_phone","op":"missing"}]}`, 200)
	a.token = "sales"
	has(t, a.do("POST", "/api/leads", `{"led_company":"Try Works"}`, 422), reach)
	a.add("leads", `{"led_company":"Try Works","led_phone":"555 0100"}`)

	// Switched off, it asks nothing. Deleted, it is gone.
	a.token = "admin"
	rule("Small amounts get no large discount", `{"of":"orders","if":[{"field":"order_lines.sol_discount","op":"gt","values":["20"]},{"field":"order_lines.sol_quantity","op":"lt","values":["5"]}]}`, 200)
	lines := func(first, second string) string {
		return `{"sor_name":"Trial","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":1,"sol_price":20,` + first + `},{"sol_prd_fk":1,"sol_price":20,` + second + `}]}`
	}
	has(t, a.do("POST", "/api/orders", lines(`"sol_quantity":1,"sol_discount":25`, `"sol_quantity":9,"sol_discount":0`), 422), "Small amounts get no large discount")
	a.add("orders", lines(`"sol_quantity":1,"sol_discount":5`, `"sol_quantity":9,"sol_discount":25`))
	has(t, a.get("/app/save_rules?id=3"), "No record breaks this rule now.", "The conditions about a line all have to be true for one and the same line.")
	a.do("POST", "/api/save-rules", `{"op":"off","id":2}`, 200)
	a.add("leads", `{"led_company":"Quiet Works"}`)
	has(t, a.get("/app/save_rules?id=2"), "breaks this rule already.")
	a.do("POST", "/api/save-rules", `{"op":"delete","id":2}`, 200)
	without(t, a.get("/app/save_rules"), reach)
}
