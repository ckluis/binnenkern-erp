package erp_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Sales changes a deal in the list, and several deals together. Others read the
// same records without a way to change them.
func TestEditInPlace(t *testing.T) {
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
	o.Identities = []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
		{Login: "seller", User: 1, Role: "sales", Purposes: []string{"sales"}, Secret: "sales"},
		{Login: "desk", User: 3, Role: "support", Secret: "support"},
	}
	a := open(t, o)
	a.token = "sales"
	list := a.get("/opportunities")
	has(t, list, `data-name="opp_stage"`, `data-for="opportunities/100"`, `data-when="-change"`, "Past close", `aria-label="Pipeline"`)
	has(t, a.get("/opportunities/100"), `<dd data-name="opp_amount"`, "OPP-100", "Win deal", `aria-current="step"`)
	for _, page := range []string{"accounts", "contacts", "tasks"} {
		has(t, a.get("/"+page), `data-for="`+page+`/`, `data-name="`)
	}
	version := a.version("opportunities", 100, "opp")
	a.do("PATCH", "/api/opportunities/100", `{"opp_version":`+version+`,"opp_amount":191000}`, 200)
	has(t, a.get("/opportunities/100"), "$191,000", "$185,000")

	// The old version is refused by itself, the other deal still changes.
	out := a.do("POST", "/api/opportunities/each", `{"rows":[{"id":100,"version":`+version+`},{"id":101,"version":`+a.version("opportunities", 101, "opp")+`}],"values":{"opp_usr_owner_fk":3}}`, 200)
	has(t, out, "changed since the list was loaded", "OPP-101")
	has(t, a.get("/api/opportunities/101"), `"opp_usr_owner_fk":3`)
	// A lost deal needs a reason, so it goes through its action.
	a.do("POST", "/api/opportunities/each", `{"rows":[{"id":101,"version":`+a.version("opportunities", 101, "opp")+`}],"values":{"opp_stage":"closedLost"}}`, 422)

	// A deal goes back to its stage, with what followed from it.
	was := a.get("/api/opportunities/101")
	deal := changing(t, a, fmt.Sprintf(`{"rows":[{"id":101,"version":%s}],"values":{"opp_stage":"closedWon"}}`, a.version("opportunities", 101, "opp")))
	if a.get("/api/opportunities/101") == was || len(deal.Undo.Rows) != 1 {
		t.Fatal("the deal did not change, or cannot go back")
	}
	back, _ := json.Marshal(map[string]any{"undo": deal.Undo.Rows})
	changing(t, a, string(back))
	version = regexp.MustCompile(`"opp_version":\d+`).FindString(a.get("/api/opportunities/101"))
	if now := a.get("/api/opportunities/101"); strings.Replace(now, version, "", 1) != regexp.MustCompile(`"opp_version":\d+`).ReplaceAllString(was, "") {
		t.Fatal(was, now)
	}

	a.token = "support"
	for _, page := range []string{"/accounts", "/accounts/1"} {
		if text := a.get(page); strings.Contains(text, "data-edit-field") || strings.Contains(text, `data-edits="acc`) || strings.Contains(text, `popovertarget="each-change"`) {
			t.Fatal("support can change an account on", page)
		}
	}
	a.do("POST", "/api/accounts/each", `{"rows":[{"id":1,"version":1}],"values":{"acc_city":"Boston"}}`, 403)
}

// changing sends a change of deals the way a page does.
func changing(t *testing.T, a *suite, body string) (out struct {
	Undo struct{ Rows []json.RawMessage }
}) {
	t.Helper()
	r := httptest.NewRequest("POST", "http://localhost/api/opportunities/each", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+a.token)
	r.Header.Set("X-Undo", "yes")
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil || w.Code != 200 || !strings.Contains(w.Body.String(), `"failed":[]`) {
		t.Fatal(e, w.Code, w.Body)
	}
	return
}
