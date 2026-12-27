package erp_test

import (
	"encoding/csv"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

var filterName = regexp.MustCompile(`name="filter" value="([a-zA-Z_]+)"`)

// Every list carries the same daily work: filters on any field, chosen
// columns, saved views, a file, and actions on several rows.
func TestDocumentLists(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: demo(t), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	o.InitDatabase = o.DatabaseURL != ""
	if o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "alex", User: 1, Role: "admin", Secret: "admin"},
		{Login: "operations", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "purchasing", User: 3, Role: "buyer", Secret: "buyer"},
		{Login: "controller", User: 4, Role: "finance", Secret: "finance"},
	}
	a := open(t, o)
	lists := map[string]string{
		"admin":   "opportunities accounts contacts tasks orders invoices credits purchases bills suppliers products deliveries receipts returns payments postings",
		"finance": "orders invoices credits purchases bills suppliers products deliveries receipts returns payments postings",
		"ops":     "orders credits purchases suppliers products deliveries receipts returns",
		"buyer":   "purchases suppliers products receipts returns",
	}
	for token, routes := range lists {
		a.token = token
		for _, route := range strings.Fields(routes) {
			page := a.get("/" + route)
			fields := map[string]bool{}
			for _, m := range filterName.FindAllStringSubmatch(page, -1) {
				fields[m[1]] = true
			}
			if len(fields) < 3 {
				t.Fatalf("%s filters %s by %v", token, route, fields)
			}
			var names []string
			for name := range fields {
				names = append(names, name)
			}
			a.get("/" + route + "?where=" + strings.Join(names, ":present&where=") + ":present")
			a.get("/" + route + "?where=1~" + strings.Join(names, ":present&where=1~") + ":present")
			// A list with a day also shows as a calendar.
			if strings.Contains(page, "mode=calendar") {
				if out := a.get("/" + route + "?mode=calendar"); !strings.Contains(out, `class="monthgrid"`) || strings.Contains(out, "<table class=\"register\"") {
					t.Fatalf("%s has no calendar of %s", token, route)
				}
			} else if strings.Contains(" orders invoices bills tasks deliveries payments ", " "+route+" ") {
				t.Fatalf("%s is not offered a calendar of %s", token, route)
			}
			// All columns at once, on the page and in the file.
			all := strings.Join(names, ",")
			a.get("/" + route + "?cols=" + all)
			rows, e := csv.NewReader(strings.NewReader(strings.TrimPrefix(a.get("/export/"+route+"?cols="+all), "\ufeff"))).ReadAll()
			if e != nil || len(rows) == 0 || len(rows[0]) != len(names)+1 {
				t.Fatalf("%s exports %s: %v %v", token, route, e, rows)
			}
		}
		// Everybody has tasks of their own, and teams to send work to.
		routes += " tasks teams cycles"
		for _, closed := range strings.Fields(lists["admin"]) {
			if !strings.Contains(" "+routes+" customers accounts ", " "+closed+" ") {
				a.do("GET", "/export/"+closed, "", 404)
			}
		}
	}
	a.token = "finance"
	list := func(route string, where ...string) string {
		v := url.Values{"where": where}
		return a.get("/" + route + "?" + v.Encode())
	}
	has(t, list("invoices", "inv_acc_fk:has:orbit", "inv_balance:gte:1"), "1 invoices", "/invoices/1", "is any of")
	has(t, a.get("/invoices?inv_acc_fk=2"), `aria-label="Remove the filter on Customer"`)
	has(t, a.get("/invoices"), "Over $20,000 to collect", "Shared by Noah Patel")
	has(t, a.get("/export/invoices?scope=open"), "INV-1,Orbit Labs,Enterprise support,Open,", ",56000.00,56000.00")
	without := func(s string, words ...string) {
		t.Helper()
		for _, w := range words {
			if strings.Contains(s, w) {
				t.Fatalf("unexpected %q", w)
			}
		}
	}

	// Operations never sees a view on a list it cannot open.
	a.token = "ops"
	without(a.get("/orders"), "to collect", "data-when=\"approve_purchase\"")
	run := func(action, rows string, extra string, status int) string {
		return a.do("POST", "/api/actions/"+action+"/each", `{"rows":[`+rows+`]`+extra+`}`, status)
	}
	// Two new orders go from draft to delivered together, and the books agree.
	var ids []string
	for _, name := range []string{"Dock refit", "Spare tablets"} {
		out := a.do("POST", "/api/orders", `{"sor_name":"`+name+`","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":8,"sol_quantity":1}]}`, 200)
		ids = append(ids, regexp.MustCompile(`"sor_id":(\d+)`).FindStringSubmatch(out)[1])
	}
	both := func(version string) string {
		return `{"id":` + ids[0] + `,"version":` + version + `},{"id":` + ids[1] + `,"version":` + version + `}`
	}
	has(t, run("book_order", both("1"), "", 200), `"failed":[]`)
	has(t, run("release_order", both("2"), "", 200), `"failed":[]`)
	has(t, run("deliver_order", both("3")+`,{"id":1,"version":1}`, `,"dlv_date":"2026-12-21"`, 200), "Dock refit", "Spare tablets", `"failed":[{"id":1,"reason":"Not possible while status is Booked.`)
	run("approve_purchase", `{"id":1,"version":1}`, "", 403)
	a.token = "admin"
	a.stockAgrees()
	a.receivablesHold()

	// Finance collects what is due on each, with one reference.
	a.token = "finance"
	page := a.get("/invoices?scope=open&sort=-inv_id")
	var due []string
	for _, m := range regexp.MustCompile(`data-pick value="(\d+):(\d+)" data-runs="collect_invoice`).FindAllStringSubmatch(page, -1) {
		due = append(due, `{"id":`+m[1]+`,"version":`+m[2]+`}`)
	}
	if len(due) != 5 {
		t.Fatalf("%d invoices to collect", len(due))
	}
	has(t, run("collect_invoice", strings.Join(due, ","), `,"pay_date":"2026-10-15","pay_reference":"RUN-1"`, 200), `"done":[]`, "closed through")
	has(t, run("collect_invoice", strings.Join(due, ","), `,"pay_date":"2026-12-21","pay_reference":"RUN 1"`, 200), `"done":[]`, "invalid Reference")
	has(t, run("collect_invoice", strings.Join(due, ","), `,"pay_date":"2026-12-21","pay_reference":"RUN-1"`, 200), `"failed":[]`)
	has(t, a.get("/payments"), "RUN-1-INV-1", "RUN-1-INV-4")
	has(t, a.get("/invoices?scope=open"), "Nothing matches.")
	run("reverse_entry", `{"id":1,"version":1}`, "", 403)
	a.token = "admin"
	a.receivablesHold()
	a.statementsAgree()
}

// Older data gets the shared views feature without any views.
func TestUpgradeToLists(t *testing.T) {
	apart(t)
	b, e := os.ReadFile("testdata/before-lists.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/orders?where=sor_status:eq:Booked"), "Cold chain sensors")
	a.do("POST", "/api/saved_views", `{"viw_name":"Mine","viw_page":"orders","viw_query":"scope=booked","viw_usr_fk":1,"viw_shared":false,"viw_removed":false}`, 200)
	a = open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/orders"), ">Mine</a>")
	a.statementsAgree()
}
