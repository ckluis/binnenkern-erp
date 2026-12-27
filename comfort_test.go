package erp_test

import (
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// What makes daily work easy: names instead of numbers, notes where the work
// is, forms that start short, lists in groups and pages that never just stop.
func TestComfort(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, FixedPages: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != ""}
	if o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}}
	for _, role := range []string{"sales", "finance", "fulfillment", "production", "quality", "team", "project_manager", "cashier", "support"} {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: 2, Role: role, Secret: role})
	}
	a := open(t, o)
	visit := func(role, path string, code int) string {
		t.Helper()
		r := httptest.NewRequest("GET", "/app"+path, nil)
		r.Host = "localhost"
		r.Header.Set("Authorization", "Bearer "+role)
		r.Header.Set("Sec-Fetch-Mode", "navigate")
		w := httptest.NewRecorder()
		a.h.ServeHTTP(w, r)
		if w.Code != code || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			t.Fatalf("%s as %s: %d %.300s", path, role, w.Code, w.Body.String())
		}
		return w.Body.String()
	}

	// An administrator reads the name of a contact.
	text := visit("admin", "/opportunities/101", 200)
	has(t, text, "Jon Bell")
	without(t, text, "Contact #")

	// Every step that a role can take on a record stays in sight. The browser
	// puts the other buttons under More.
	steps := func(role, path string, names ...string) {
		t.Helper()
		text := visit(role, path, 200)
		for _, name := range names {
			i := strings.Index(text, ">"+name+"</button>")
			if i < 0 {
				t.Fatalf("%s as %s has no button %s", path, role, name)
			}
			tag := text[strings.LastIndex(text[:i], "<"):i]
			if !strings.Contains(tag, "data-step") && !strings.Contains(tag, `class="primary"`) {
				t.Errorf("%s as %s can hide %s: %s", path, role, name, tag)
			}
			if j := strings.Index(text, "data-more>"); j >= 0 && j < i && i < j+strings.Index(text[j:], "</div>") {
				t.Errorf("%s as %s has %s under More", path, role, name)
			}
		}
	}
	steps("production", "/works/2", "Issue materials", "Log work", "Start work", "Finish units")
	steps("production", "/works/3", "Issue materials", "Log work", "Start work")
	steps("support", "/issues/3", "Take it", "Mark as answered")
	steps("fulfillment", "/orders/6", "Deliver", "Reserve stock")

	// Everybody who works with a customer has the page of the customer. What
	// it is worth and what is unpaid stays with those who may see it.
	for _, role := range []string{"finance", "fulfillment", "production", "quality", "team", "project_manager"} {
		has(t, visit(role, "/accounts/1", 200), "Northwind")
	}
	has(t, visit("finance", "/accounts/1", 200), "Unpaid invoices")
	without(t, visit("production", "/accounts/1", 200), "Unpaid invoices")

	// Sales writes a note where they are, and colleagues read it.
	a.token = "sales"
	form := url.Values{"_action": {"note"}, "_text": {"Asked for a second visit"}, "_type": {"Call"}}
	a.form("/actions/opportunities/101", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), 200)
	has(t, visit("sales", "/opportunities/101", 200), "Asked for a second visit", `data-kind="Call"`)
	a.token = "cashier"
	a.form("/actions/accounts/1", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), 403)

	// Whoever clicks Deliver delivered it. Nobody calls that automatic.
	a.token = "fulfillment"
	a.do("POST", "/api/actions/release_order", `{"id":1,"version":`+a.version("orders", 1, "sor")+`}`, 200)
	_, text, _ = strings.Cut(visit("fulfillment", "/orders/1", 200), `id="activity"`)
	has(t, text, "Release order")
	without(t, text, "(automatic)")

	// A new deal asks for the few things that count, with its owner filled in.
	page := visit("sales", "/create?resource=opportunities", 200)
	first, more, ok := strings.Cut(page, "morefields")
	if !ok {
		t.Fatal("the form of a deal has no second part")
	}
	has(t, first, `name="opp_name"`, `name="opp_acc_fk"`, `name="opp_amount"`)
	without(t, first, `name="opp_source"`)
	has(t, more, `name="opp_source"`)

	// Deals in groups, with a sum for each, and in the order of the stages.
	page = visit("sales", "/opportunities?group=opp_stage", 200)
	last := -1
	for _, stage := range []string{"discovery", "qualification", "proposal", "negotiation"} {
		i := strings.Index(page, `data-group="`+stage+`"`)
		if i <= last {
			t.Fatalf("the group %s stands at %d", stage, i)
		}
		last = i
	}

	// Dead ends say what happened and where to go.
	has(t, visit("cashier", "/orders/1", 404), "You cannot open this page")
	has(t, visit("finance", "/accounts/9999", 404), "This record is not here", `href="/app/accounts"`)
	has(t, visit("sales", "/nothing", 404), "This page does not exist")
	has(t, visit("sales", "/products?where=x:y:z", 422), "That did not work", `href="/app/products"`)
	text = visit("production", "/orders/6", 404)
	has(t, text, "Fleet tablets", "you can read what it says", "Units to deliver")
	without(t, text, "[masked]")
}
