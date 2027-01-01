package erp_test

import (
	"fmt"
	"html"
	"os"
	"regexp"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// An administrator looks through the changes of all lists. Nobody else has
// that page or a link to it.
func TestChangesPage(t *testing.T) {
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
	for _, x := range []struct{ login, role, locale string }{{"admin", "admin", "en-US"}, {"anna", "sales", "en-US"}, {"baas", "admin", "nl-NL"}} {
		o.Identities = append(o.Identities, bk.Identity{Login: x.login, User: 1, Role: x.role, Secret: x.login, Preferences: bk.Preferences{Locale: x.locale}})
	}
	a := open(t, o)
	a.token = "admin"
	a.do("PATCH", "/api/accounts/2", `{"acc_version":1,"acc_city":"Stepford"}`, 200)
	a.do("PATCH", "/api/contacts/201", `{"con_version":1,"con_phone":"+1 555 0199"}`, 200)
	has(t, a.get("/changes"), "Stepford", "value kept private", "changes?of=accounts&amp;id=2&amp;field=acc_city")
	without(t, a.get("/changes"), "555 0199")
	has(t, a.get("/changes?of=accounts&id=2&field=acc_city"), "Stepford", "All records")
	without(t, a.get("/changes?of=contacts"), "Stepford")
	has(t, a.get("/changes?words=nobody+wrote+this"), "Nothing found")
	has(t, a.get("/changes?from=soon"), "write a day")
	has(t, a.get("/accounts/2"), "/changes?of=accounts&amp;id=2")
	// The links of the page keep what somebody looks for.
	for i := 2; i < 62; i++ {
		a.do("PATCH", "/api/accounts/2", fmt.Sprintf(`{"acc_version":%d,"acc_city":"Town %d"}`, i, i), 200)
	}
	a.do("PATCH", "/api/accounts/3", `{"acc_version":1,"acc_city":"Elsewhere"}`, 200)
	page := a.get("/changes?of=accounts&id=2&field=acc_city")
	link := func(page, text string) string {
		t.Helper()
		m := regexp.MustCompile(`href="([^"]+)"[^>]*>` + text).FindStringSubmatch(page)
		if m == nil {
			t.Fatalf("no link %s", text)
		}
		return strings.TrimPrefix(html.UnescapeString(m[1]), "/app")
	}
	earlier := a.get(link(page, "Earlier changes"))
	has(t, earlier, "Stepford", "Town 2<")
	without(t, earlier, "Town 61", "Elsewhere", "Earlier changes")
	has(t, a.get(link(earlier, "Back to the latest")), "Town 61")
	file := a.get(link(page, "Export to a file"))
	has(t, file, "Town 61", "Stepford")
	without(t, file, "Elsewhere")
	a.token = "baas"
	has(t, a.get("/changes"), "Wijzigingen", "Town 61")
	a.token = "anna"
	a.do("GET", "/changes", "", 404)
	without(t, a.get("/accounts/2"), "/changes?of=")
}
