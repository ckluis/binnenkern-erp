package erp_test

import (
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

var href = regexp.MustCompile(`href="/app/([a-z_]+)([/?][^"]*)?"`)

// Every role works in the same screens. It never meets a link, a button or a
// name it has no access to, and it can create what its job needs.
func TestRoleScreens(t *testing.T) {
	o := bk.Options{HoldSchedules: true, FixedPages: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != ""}
	if o.InitDatabase {
		x, e := bk.Open(o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "operations", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "purchasing", User: 2, Role: "buyer", Secret: "buyer"},
		{Login: "lead", User: 3, Role: "buyer", Secret: "lead"},
		{Login: "controller", User: 1, Role: "finance", Secret: "finance"},
		{Login: "seller", User: 1, Role: "sales", Secret: "sales"},
		{Login: "planner", User: 2, Role: "project_manager", Secret: "plan"},
		{Login: "crew", User: 3, Role: "team", Secret: "team"},
		{Login: "helper", User: 3, Role: "support", Secret: "support", Purposes: []string{"sales"}},
		{Login: "foreman", User: 4, Role: "production", Secret: "make"},
		{Login: "bench", User: 3, Role: "operator", Secret: "shop"},
	}
	a := open(t, o)
	pages := map[string]string{
		"ops":     "home inbox email equipment orders purchases suppliers products deliveries receipts returns credits stock reservations transfers movements warehouses works search",
		"buyer":   "home inbox email email_templates purchases suppliers receipts returns products stock reorder planning movements warehouses search import",
		"sales":   "home inbox email email_templates leads opportunities accounts contacts tasks outcomes quotes orders products deliveries reservations projects issues equipment import search",
		"finance": "home inbox email email_templates quotes company orders purchases suppliers invoices credits bills products deliveries receipts returns payments postings ledger income balance periods aging reminders banks bank_lines tax_returns tax_codes terms invoice_parts bill_parts stock reservations transfers movements warehouses recurring_bills recurring_invoices schedules projects issues time works boms production workstations import search",
		"plan":    "home inbox projects time timesheet tasks schedules invoices bills issues import search",
		"team":    "home inbox projects time timesheet tasks search",
		"support": "home inbox issues equipment service accounts contacts tasks timesheet time deliveries calendars service_levels email email_templates import schedules search",
		"make":    "home inbox works boms workstations shop planning capacity production products movements stock warehouses reservations calendars schedules search",
		"shop":    "shop inbox works search",
	}
	closed := map[string]string{
		"sales":   "recurring_bills recurring_invoices schedules invoices bills payments purchases suppliers postings ledger income company forecast today aging reminders banks tax_returns invoice_parts bill_parts terms tax_codes stock reorder transfers movements warehouses time timesheet",
		"ops":     "recurring_bills recurring_invoices schedules email_templates leads outcomes quotes company invoices bills payments postings ledger income balance periods accounts opportunities contacts forecast today aging reminders banks import tax_returns invoice_parts bill_parts terms tax_codes reorder projects time timesheet tasks",
		"buyer":   "recurring_bills recurring_invoices schedules quotes company orders invoices bills payments postings ledger income balance periods credits accounts opportunities aging reminders banks bank_lines tax_returns invoice_parts bill_parts terms tax_codes transfers reservations projects time timesheet tasks",
		"finance": "leads outcomes accounts opportunities contacts forecast today reorder timesheet",
		"plan":    "email accounts opportunities contacts quotes orders products suppliers purchases payments postings ledger income company forecast today aging banks stock leads terms tax_codes",
		"team":    "email accounts opportunities contacts quotes orders invoices bills products suppliers purchases payments postings ledger income company forecast today aging banks stock leads schedules import terms tax_codes issues equipment",
		"support": "opportunities leads quotes orders products projects invoices bills purchases suppliers payments postings ledger income company forecast today aging banks stock terms tax_codes works boms shop",
		"make":    "orders purchases suppliers accounts invoices bills payments postings ledger income company forecast today aging banks reorder issues projects",
		"shop":    "home products boms planning capacity production workstations stock movements orders purchases accounts postings ledger calendars schedules",
	}
	for token, list := range pages {
		a.token = token
		may := map[string]bool{"create": true, "help": true, "work": true}
		for _, p := range strings.Fields(list) {
			may[p] = true
		}
		seen := map[string]bool{}
		queue := []string{}
		for _, p := range strings.Fields(list) {
			queue = append(queue, "/"+p)
		}
		for len(queue) > 0 {
			path := queue[0]
			queue = queue[1:]
			if seen[path] || len(seen) > 400 || strings.Contains(path, "{") {
				continue
			}
			seen[path] = true
			page := a.get(path)
			if !strings.Contains(page, "<workspace-nav>") || strings.Contains(page, "no value") {
				t.Fatalf("%s sees a plain or broken %s", token, path)
			}
			for _, m := range href.FindAllStringSubmatch(page, -1) {
				if m[1] == "export" {
					if file := a.get("/export" + strings.ReplaceAll(m[2], "&amp;", "&")); !strings.HasPrefix(file, "\ufeffNumber,") {
						t.Fatalf("%s gets a broken file from %s", token, path)
					}
					continue
				}
				if m[1] == "print" {
					if sheet := a.get("/app/print" + strings.ReplaceAll(m[2], "&amp;", "&")); !strings.HasPrefix(sheet, "%PDF-") && !strings.Contains(sheet, "Fieldwork Supply Co.") && !strings.Contains(sheet, "Nothing to print") || strings.Contains(sheet, "no value") {
						t.Fatalf("%s gets a broken print from %s", token, path)
					}
					continue
				}
				if !may[m[1]] {
					t.Fatalf("%s meets a link to %s on %s", token, m[0], path)
				}
				if m[1] != "help" && m[1] != "work" && !strings.Contains(m[2], "sort=") {
					link, _, _ := strings.Cut(m[2], "#")
					queue = append(queue, "/"+m[1]+strings.ReplaceAll(link, "&amp;", "&"))
				}
			}
		}
		if len(seen) < 25 && token != "shop" {
			t.Fatalf("%s reached only %d pages", token, len(seen))
		}
		for _, p := range strings.Fields(closed[token]) {
			r := httptest.NewRequest("GET", "http://localhost/app/"+p, nil)
			r.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			a.h.ServeHTTP(w, r)
			if strings.Contains(w.Body.String(), "<workspace-nav>") {
				t.Fatalf("%s opened %s", token, p)
			}
		}
	}

	// A buyer requests, a colleague approves, and neither sees the bill.
	a.token = "buyer"
	page := a.get("/create?resource=purchases")
	has(t, page, "Request purchase", "Professional services")
	has(t, a.do("POST", "/api/purchases", `{"pur_name":"Spare tablets","pur_sup_fk":1,"purchase_lines":[{"pul_prd_fk":8,"pul_quantity":4,"pul_price":700}]}`, 200), `"pur_id":9`, `"pur_usr_fk":2`, `"pur_amount":2800`)
	has(t, a.do("PATCH", "/api/purchases/9", `{"pur_version":1,"purchase_lines":[{"pul_prd_fk":8,"pul_quantity":5,"pul_price":700}]}`, 200), `"pur_amount":3500`)
	has(t, a.get("/purchases/9"), "A colleague must approve this", "Save changes")
	a.do("POST", "/api/actions/approve_purchase", `{"id":9,"version":2}`, 403)
	a.do("POST", "/api/orders", `{"sor_name":"Mine","sor_acc_fk":1}`, 403)
	a.do("POST", "/api/postings", `{"jrn_name":"Mine"}`, 403)
	a.do("PATCH", "/api/products/8", `{"prd_version":1,"prd_price":1}`, 403)
	a.token = "lead"
	a.do("PATCH", "/api/purchases/9", `{"pur_version":2,"pur_name":"Changed"}`, 422)
	a.do("POST", "/api/actions/approve_purchase", `{"id":9,"version":2}`, 200)

	// Fulfillment drafts and receives, without a view of the bill.
	a.token = "ops"
	has(t, a.do("POST", "/api/actions/receive_purchase/preview", `{"id":9,"version":3}`, 200), `"problem":""`)
	a.do("POST", "/api/actions/receive_purchase", `{"id":9,"version":3,"rcp_date":"2026-12-21"}`, 200)
	page = a.get("/purchases/9")
	if strings.Contains(page, "BIL-") || strings.Contains(page, "JRN-") {
		t.Fatal("fulfillment sees the bill")
	}
	has(t, a.do("POST", "/api/orders", `{"sor_name":"Counter sale","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":8,"sol_quantity":1}]}`, 200), `"sor_id":11`, `"sor_status":"Draft"`)
	a.do("POST", "/api/purchases", `{"pur_name":"Mine","pur_sup_fk":1,"purchase_lines":[{"pul_prd_fk":8,"pul_quantity":4,"pul_price":700}]}`, 403)
	a.do("PATCH", "/api/ledger/1000", `{"lac_version":1,"lac_name":"Mine"}`, 403)

	// Finance posts entries but does not write orders.
	a.token = "finance"
	has(t, a.get("/bills/7"), "Spare tablets")
	a.do("POST", "/api/postings", `{"jrn_name":"Bank fee","posting_lines":[{"jln_lac_fk":6100,"jln_debit":12},{"jln_lac_fk":1000,"jln_credit":12}]}`, 200)
	a.do("POST", "/api/orders", `{"sor_name":"Mine","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":8,"sol_quantity":1}]}`, 403)
	has(t, a.get("/ledger"), "In balance")
}
