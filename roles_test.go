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

// A link that looks like a button, and one that lost its address.
var button = regexp.MustCompile(`<a [^>]*class="(?:outline|primary|square|plainlink)[^>]*>`)

// Every role works in the same screens. It never meets a link, a button or a
// name it has no access to, and it can create what its job needs.
func TestRoleScreens(t *testing.T) {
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
		{Login: "inspector", User: 4, Role: "quality", Secret: "check"},
		{Login: "personnel", User: 5, Role: "people", Secret: "people"},
		{Login: "counter", User: 2, Role: "cashier", Secret: "till"},
		{Login: "shopkeeper", User: 5, Role: "store_manager", Secret: "store"},
		{Login: "rep", User: 3, Role: "rep", Secret: "rep"},
		{Login: "leader", User: 1, Role: "manager", Secret: "leads"},
		{Login: "board", User: 4, Role: "executive", Secret: "board"},
	}
	a := open(t, o)
	// The shop has something to show: a sale, a return, a parked one and cash moves.
	a.token = "till"
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":200}`, 200)
	a.do("POST", "/api/sales?then=pay_sale", `{"tsl_til_fk":1,"tsl_acc_fk":1,"sale_lines":[{"tsn_prd_fk":13,"tsn_quantity":2}],"sale_payments":[{"tsp_tnd_fk":1,"tsp_amount":20}]}`, 200)
	a.do("POST", "/api/sales", `{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":15}]}`, 200)
	a.do("POST", "/api/actions/return_sale", `{"id":1,"version":`+a.version("sales", 1, "tsl")+`,"trt_name":"Wrong size","trt_shf_fk":1,"trt_tnd_fk":1,"sale_return_lines":[{"trl_tsn_fk":1,"trl_quantity":1,"trl_shelf":1}]}`, 200)
	a.do("POST", "/api/actions/drop_cash", `{"id":1,"version":`+a.version("shifts", 1, "shf")+`,"csh_out":50,"csh_name":"Lunch"}`, 200)
	shop := " sales sale_returns shifts products packings families options accounts search inbox scan email"
	pages := map[string]string{
		"till":    "till" + shop,
		"store":   "till home till_report cash_moves tills tenders product_groups stock movements transfers levels warehouses lots email_templates" + shop,
		"ops":     "home inbox email equipment orders purchases suppliers products packings families options picks packages walk deliveries receipts returns credits stock reservations transfers levels movements warehouses works search lots inspections recalls scan problems assets locations asset_jobs asset_plans asset_moves asset_counts accounts",
		"buyer":   "home inbox email email_templates purchases suppliers receipts returns products packings families options stock reorder planning movements transfers levels warehouses search import lots inspections problems quality scan works assets landed_costs budgets spending",
		"sales":   "sales_figures home inbox email email_templates leads opportunities accounts contacts outsiders tasks outcomes quotes orders products packings families options picks packages deliveries reservations projects issues equipment import search lots recalls recall_notices scan",
		"finance": "home inbox email email_templates quotes company orders purchases suppliers invoices credits bills products packings families options picks packages deliveries receipts returns payments postings ledger income balance cash_flow own_statements periods aging reminders banks bank_rules bank_lines tax_returns tax_codes terms invoice_parts bill_parts stock reservations transfers movements warehouses recurring_bills recurring_invoices schedules projects issues time works boms production workstations import search lots inspections quality recalls assets asset_categories locations asset_register disposals asset_jobs asset_plans deferrals asset_moves asset_counts scan landed_costs budgets cash cash_plans sales_figures spending results centers rates revaluations accounts",
		"plan":    "home inbox projects time timesheet tasks schedules invoices bills issues import search accounts",
		"team":    "home inbox projects time timesheet tasks search accounts",
		"support": "home inbox issues equipment service accounts contacts outsiders tasks timesheet time deliveries calendars service_levels email email_templates import schedules search lots problems recalls recall_notices scan",
		"make":    "home inbox works boms workstations shop planning capacity production products packings families options movements stock warehouses reservations calendars schedules search lots inspections check_plans problems quality scan assets locations asset_jobs asset_plans asset_moves asset_counts email accounts",
		"check":   "home inbox inspections check_plans problems quality lots recalls recall_notices scan products packings families options suppliers receipts movements works email email_templates schedules search accounts",
		"people":  "home inbox search import departments checklists leave_types leave_rights time person_rates expense_categories pay_runs pay_years salaries pay_components calendars schedules email email_templates",
		"shop":    "shop inbox works search lots inspections scan assets asset_jobs",
	}
	for _, token := range []string{"store", "ops", "sales", "finance", "make", "check"} {
		pages[token] += " customer_goods"
	}
	for _, token := range []string{"store", "ops", "buyer", "sales", "finance", "support", "make", "check", "shop"} {
		pages[token] += " trace"
	}
	for _, token := range []string{"ops", "buyer", "finance", "make"} {
		pages[token] += " subcontracting"
	}
	pages["rep"] = "home inbox leads opportunities accounts contacts tasks forecast territories campaigns search"
	pages["leads"] = pages["rep"] + " outcomes"
	pages["board"] = "home inbox leads opportunities accounts forecast outcomes territories campaigns search"
	// Everyone has a page of their own, and nobody else gets to the pay.
	for token := range pages {
		pages[token] += " me employees employee_tasks away leave timesheets expense_claims advances payslips pay_statements channels tasks teams cycles documents canvases assistant assistant_panel articles conversations mailboxes calendar meetings booking_pages openings applicants interviews clock clockings roster work_shifts shift_swaps appraisals appraisal_views goals courses training_sessions training_people certificates"
	}
	pages["people"] += " job_offers shift_types extra_rules doors certificate_kinds"
	for _, token := range []string{"plan", "team"} {
		pages[token] += " labels milestones initiatives roadmap"
	}
	for _, token := range []string{"plan", "team", "people", "support", "leads"} {
		pages[token] += " workload"
	}
	pages["finance"] += " promotions bundles coupons price_lists prices customer_groups quote_requests supplier_quotes approval_limits"
	pages["buyer"] += " supplier_prices quote_requests supplier_quotes approval_limits"
	pages["sales"] += " promotions bundles coupons price_lists customer_groups"
	pages["store"] += " promotions bundles coupons"
	pages["sales"] += " merge forecast territories campaigns web_forms campaign_emails"
	pages["support"] += " merge"
	pages["store"] += " price_lists prices import"
	for _, token := range []string{"finance", "sales"} {
		pages[token] += " recurring_invoices subscriptions plans subscription_usage recurring_charges recurring_steps"
	}
	for _, token := range []string{"sales", "support"} {
		pages[token] += " surveys satisfaction"
	}
	pages["board"] += " recurring_invoices subscriptions plans recurring_steps"
	pages["finance"] += " gift_cards loyalty_cards online_moves online_payments"
	pages["store"] += " gift_cards loyalty_cards loyalty_programs offline_sales"
	pages["finance"] += " till_report sales sale_returns shifts cash_moves tills tenders product_groups expense_categories pay_runs person_rates"
	for token := range pages {
		if token == "till" || token == "shop" {
			continue
		}
		pages[token] += " reports dashboards"
	}
	// What happened with a document has a list, without a page file of its own.
	pages["ops"] += " arrivals splits counts"
	pages["buyer"] += " arrivals material_issues work_moves outputs output_backs"
	pages["finance"] += " arrivals splits counts material_issues work_moves work_times outputs output_backs disassemblies inspection_decisions asset_changes credit_uses return_uses deposit_uses online_refunds loyalty_moves gift_moves"
	pages["sales"] += " splits campaign_members"
	pages["make"] += " material_issues work_moves work_times outputs output_backs disassemblies inspection_decisions"
	pages["shop"] += " work_moves work_times outputs output_backs"
	pages["check"] += " inspection_decisions"
	pages["store"] += " arrivals counts loyalty_moves gift_moves"
	closed := map[string]string{
		"till":    "home till_report cash_moves tills tenders product_groups stock movements transfers warehouses lots suppliers purchases orders quotes invoices credits bills payments postings ledger income balance company leads opportunities import schedules",
		"store":   "suppliers purchases orders quotes invoices credits bills payments postings ledger income balance company leads opportunities schedules",
		"people":  "leads quotes orders invoices bills purchases suppliers payments postings ledger income company banks stock works projects issues",
		"sales":   "recurring_bills schedules invoices bills payments purchases suppliers postings ledger income company today aging reminders banks tax_returns invoice_parts bill_parts terms tax_codes stock reorder transfers movements warehouses time timesheet inspections problems quality check_plans",
		"ops":     "recurring_bills recurring_invoices plans subscriptions subscription_usage schedules email_templates leads outcomes quotes company invoices bills payments postings ledger income balance periods opportunities contacts forecast today aging reminders banks import tax_returns invoice_parts bill_parts terms tax_codes reorder projects time timesheet check_plans quality recall_notices asset_categories asset_register disposals deferrals",
		"buyer":   "recurring_bills recurring_invoices plans subscriptions subscription_usage schedules quotes company orders invoices bills payments postings ledger income balance periods credits accounts opportunities aging reminders banks bank_lines tax_returns invoice_parts bill_parts terms tax_codes reservations projects time timesheet recalls recall_notices check_plans asset_categories locations asset_register disposals asset_jobs asset_plans deferrals asset_moves",
		"finance": "leads outcomes opportunities contacts forecast today reorder timesheet recall_notices check_plans",
		"plan":    "email opportunities contacts quotes orders products packings families options suppliers purchases payments postings ledger income company forecast today aging banks stock leads terms tax_codes lots inspections problems recalls quality scan",
		"team":    "email opportunities contacts quotes orders invoices bills products packings families options suppliers purchases payments postings ledger income company forecast today aging banks stock leads schedules import terms tax_codes issues equipment lots inspections problems recalls quality scan",
		"support": "opportunities leads quotes orders products packings families options projects invoices bills purchases suppliers payments postings ledger income company forecast today aging banks stock terms tax_codes works boms shop inspections check_plans quality",
		"make":    "orders purchases suppliers invoices bills payments postings ledger income company forecast today aging banks reorder issues projects asset_categories asset_register disposals deferrals",
		"check":   "orders purchases quotes invoices bills payments postings ledger income company banks stock boms planning transfers leads import",
		"shop":    "check_plans problems quality recalls recall_notices home products packings families options boms planning capacity production workstations stock movements orders purchases accounts postings ledger calendars schedules asset_categories locations asset_register disposals asset_plans deferrals asset_moves",
	}
	for token, list := range map[string]string{
		"till": "price_lists promotions bundles approval_limits", "store": "quote_requests approval_limits", "sales": "prices supplier_prices quote_requests supplier_quotes approval_limits",
		"ops": "promotions bundles coupons prices supplier_prices quote_requests approval_limits", "buyer": "promotions bundles coupons price_lists prices customer_groups", "finance": "supplier_prices surveys satisfaction", "plan": "promotions bundles price_lists supplier_quotes approval_limits",
	} {
		closed[token] += " " + list
	}

	for _, token := range []string{"till", "people", "plan", "team"} {
		closed[token] += " trace"
	}
	for _, token := range []string{"till", "store", "people", "sales", "plan", "team", "support", "check", "shop"} {
		closed[token] += " subcontracting"
	}
	for _, token := range []string{"till", "people", "buyer", "plan", "team", "support", "shop"} {
		closed[token] += " customer_goods"
	}
	for _, token := range []string{"rep", "leads", "board"} {
		closed[token] = "invoices bills orders purchases suppliers payments postings ledger income balance company stock till merge sales_figures"
	}
	for token := range pages {
		if token != "people" {
			closed[token] += " salaries pay_components extra_rules doors checklists leave_types leave_rights departments job_offers shift_types"
		}
	}
	for token := range pages {
		switch token {
		case "store":
		case "finance":
			closed[token] += " offline_sales loyalty_programs"
		default:
			closed[token] += " offline_sales loyalty_programs loyalty_cards gift_cards"
		}
	}
	// Every role follows its own links, all roles at the same time.
	engine := a.h
	t.Run("links", func(t *testing.T) {
		for token, list := range pages {
			t.Run(token, func(t *testing.T) {
				t.Parallel()
				a := &suite{t, engine, token}
				may := map[string]bool{"create": true, "help": true, "work": true}
				for _, p := range strings.Fields(list) {
					may[p] = true
				}
				seen := map[string]bool{}
				// Every choice in a report is a link to another one.
				reports := 0
				queue := []string{}
				for _, p := range strings.Fields(list) {
					queue = append(queue, "/"+p)
				}
				for len(queue) > 0 {
					path := queue[0]
					queue = queue[1:]
					if seen[path] || len(seen) > 160 || strings.Contains(path, "{") {
						continue
					}
					seen[path] = true
					page := a.get(path)
					// The till and the panel of the assistant have no menu.
					if !strings.Contains(page, "<workspace-nav>") && !strings.HasPrefix(path, "/till") && !strings.HasPrefix(path, "/assistant_panel") || strings.Contains(page, "no value") {
						t.Fatalf("%s sees a plain or broken %s", token, path)
					}
					for _, m := range button.FindAllString(page, -1) {
						if !strings.Contains(m, "href=") {
							t.Fatalf("%s meets a button that goes nowhere on %s: %s", token, path, m)
						}
					}
					for _, m := range href.FindAllStringSubmatch(page, -1) {
						if m[1] == "export" {
							if file := a.get("/export" + strings.ReplaceAll(m[2], "&amp;", "&")); !strings.HasPrefix(file, "\ufeffNumber,") {
								t.Fatalf("%s gets a broken file from %s", token, path)
							}
							continue
						}
						if m[1] == "print" {
							if sheet := a.get("/app/print" + strings.ReplaceAll(m[2], "&amp;", "&")); !strings.HasPrefix(sheet, "%PDF-") && !strings.Contains(sheet, "Fieldwork Supply Co.") && !strings.Contains(sheet, "Nothing to print") && !strings.Contains(sheet, `class="barcode"`) || strings.Contains(sheet, "no value") {
								t.Fatalf("%s gets a broken print from %s", token, path)
							}
							continue
						}
						if strings.Contains(m[2], "resource=") && strings.Contains(strings.ToLower(m[2]), "%26") {
							t.Fatalf("%s meets a link on %s that runs its parts together: %s", token, path, m[0])
						}
						if !may[m[1]] {
							t.Fatalf("%s meets a link to %s on %s", token, m[0], path)
						}
						if m[1] == "reports" {
							if reports++; reports > 200 || reports%5 > 0 {
								continue
							}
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
			})
		}
	})

	// A buyer requests, a colleague approves, and neither sees the bill.
	a.token = "buyer"
	page := a.get("/create?resource=purchases")
	has(t, page, "Request purchase", "Professional services")
	has(t, a.do("POST", "/api/purchases", `{"pur_name":"Spare tablets","pur_sup_fk":1,"purchase_lines":[{"pul_prd_fk":8,"pul_quantity":4,"pul_price":700}]}`, 200), `"pur_id":10`, `"pur_usr_fk":2`, `"pur_amount":2800`)
	has(t, a.do("PATCH", "/api/purchases/10", `{"pur_version":1,"purchase_lines":[{"pul_prd_fk":8,"pul_quantity":5,"pul_price":700}]}`, 200), `"pur_amount":3500`)
	has(t, a.get("/purchases/10"), "A colleague must approve this", "Save changes")
	a.do("POST", "/api/actions/approve_purchase", `{"id":10,"version":2}`, 403)
	a.do("POST", "/api/orders", `{"sor_name":"Mine","sor_acc_fk":1}`, 403)
	a.do("POST", "/api/postings", `{"jrn_name":"Mine"}`, 403)
	a.do("PATCH", "/api/products/8", `{"prd_version":1,"prd_price":1}`, 403)
	a.token = "lead"
	a.do("PATCH", "/api/purchases/10", `{"pur_version":2,"pur_name":"Changed"}`, 422)
	a.do("POST", "/api/actions/approve_purchase", `{"id":10,"version":2}`, 200)

	// Fulfillment drafts and receives, without a view of the bill.
	a.token = "ops"
	has(t, a.do("POST", "/api/actions/receive_purchase/preview", `{"id":10,"version":3}`, 200), `"problem":""`)
	a.do("POST", "/api/actions/receive_purchase", `{"id":10,"version":3,"rcp_date":"2026-12-21"}`, 200)
	page = a.get("/purchases/10")
	if strings.Contains(page, "BIL-") || strings.Contains(page, "JRN-") {
		t.Fatal("fulfillment sees the bill")
	}
	has(t, a.do("POST", "/api/orders", `{"sor_name":"Counter sale","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":8,"sol_quantity":1}]}`, 200), `"sor_id":12`, `"sor_status":"Draft"`)
	a.do("POST", "/api/purchases", `{"pur_name":"Mine","pur_sup_fk":1,"purchase_lines":[{"pul_prd_fk":8,"pul_quantity":4,"pul_price":700}]}`, 403)
	a.do("PATCH", "/api/ledger/1000", `{"lac_version":1,"lac_name":"Mine"}`, 403)

	// Finance posts entries but does not write orders.
	a.token = "finance"
	has(t, a.get("/bills/10"), "Spare tablets")
	a.do("POST", "/api/postings", `{"jrn_name":"Bank fee","posting_lines":[{"jln_lac_fk":6100,"jln_debit":12},{"jln_lac_fk":1000,"jln_credit":12}]}`, 200)
	a.do("POST", "/api/orders", `{"sor_name":"Mine","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":8,"sol_quantity":1}]}`, 403)
	has(t, a.get("/ledger"), "In balance")
}
