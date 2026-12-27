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

// The lines of a document open below its row, and change there for whoever may
// change the document.
func TestLinesInAList(t *testing.T) {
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
		{Login: "seller", User: 1, Role: "sales", Purposes: []string{"sales"}, Secret: "sales"},
		{Login: "books", User: 2, Role: "finance", Secret: "finance"},
	}
	a := open(t, o)
	a.token = "sales"
	list := a.get("/orders")
	has(t, list, `data-folds="5"`, `aria-expanded="false"`, `href="/app/orders?lines=5"`)
	without(t, list, "listlines", "data-add-row")
	// Two are open: a draft that takes changes, and one that is booked.
	list = a.get("/orders?lines=5,1")
	has(t, list, `data-lines-of="order_lines/5"`, `data-lines-of="order_lines/1"`, `data-add-row="order_lines" data-link="sol_sor_fk" data-value="5"`, `href="/app/orders?lines=1"`)
	without(t, list, `data-value="1"`)
	line := regexp.MustCompile(`data-for="order_lines/(\d+)" data-edits="sol_name sol_quantity`).FindStringSubmatch(list)
	if line == nil {
		t.Fatal("no line of the draft can change")
	}
	var id int
	fmt.Sscan(line[1], &id)
	order := func() (total float64, lines int) {
		var x struct {
			Total float64           `json:"sor_amount"`
			Lines []json.RawMessage `json:"order_lines"`
		}
		if e := json.Unmarshal([]byte(a.get("/api/orders/5")), &x); e != nil {
			t.Fatal(e)
		}
		return x.Total, len(x.Lines)
	}
	total, lines := order()
	at := fmt.Sprint("/api/order_lines/", id)
	a.do("PATCH", at, `{"sol_version":1,"sol_quantity":60}`, 200)
	a.do("PATCH", at, `{"sol_version":1,"sol_quantity":70}`, 409)
	if now, _ := order(); now >= total {
		t.Fatal("half the sensors cost as much as all:", now, total)
	}
	a.do("POST", "/api/order_lines", `{"sol_sor_fk":5,"sol_prd_fk":4,"sol_quantity":2}`, 200)
	if _, n := order(); n != lines+1 {
		t.Fatal("the line was not added")
	}
	a.do("POST", "/api/order_lines", `{"sol_sor_fk":1,"sol_prd_fk":4,"sol_quantity":2}`, 422)

	// Bookkeeping reads the lines of an order and changes those of a bill.
	a.token = "finance"
	if list = a.get("/orders?lines=5"); strings.Contains(list, "data-add-row") || strings.Contains(list, "data-drop-row") {
		t.Fatal("bookkeeping can change an order in the list")
	}
	a.do("PATCH", at, `{"sol_version":2,"sol_quantity":1}`, 403)
}
