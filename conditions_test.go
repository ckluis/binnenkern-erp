package erp_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// An action works in the states it is meant for, and says no in the others,
// also when somebody presses the same button twice.
func TestActionConditions(t *testing.T) {
	apart(t)
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", Identities: []bk.Identity{{Login: "admin", User: 5, Role: "admin", Secret: "admin"}}})
	a.token = "admin"
	for _, x := range []struct{ action, route, id, more string }{
		// Nothing can be done with these any more, or not yet.
		{"close_problem", "problems", "3", `,"prb_cause":"Material","prb_action":"None"`},
		{"skip_payslip", "payslips", "1", ""},
		{"approve_purchase", "purchases", "2", ""},
		{"approve_purchase", "purchases", "3", ""},
		{"report_problem", "issues", "7", `,"prb_name":"Late","prb_severity":"Minor"`},
		{"assign_issue", "issues", "5", `,"iss_usr_fk":2`},
		{"assign_issue", "issues", "7", `,"iss_usr_fk":2`},
		{"cancel_claim", "expense_claims", "1", ""},
		{"cancel_claim", "expense_claims", "2", ""},
		{"approve_claim", "expense_claims", "2", ""},
		{"approve_claim", "expense_claims", "3", ""},
		{"decline_leave", "leave", "1", `,"lea_answer":"No"`},
		{"decline_leave", "leave", "10", `,"lea_answer":"No"`},
		{"book_order", "orders", "1", ""},
		{"book_order", "orders", "2", ""},
		{"release_order", "orders", "5", ""},
		{"release_order", "orders", "6", ""},
		{"reopen_order", "orders", "5", ""},
		{"reopen_order", "orders", "6", ""},
		// Another supplier can be asked once the first ones were, and a request
		// goes out once.
		{"ask_supplier", "quote_requests", "2", `,"sqo_sup_fk":1`},
		{"send_request", "quote_requests", "1", ""},
		{"ask_again", "supplier_quotes", "1", ""},
		{"ask_again", "supplier_quotes", "3", ""},
	} {
		a.perform(x.action, x.route, x.id, x.more, 409)
	}
	for _, x := range []struct{ action, route, id, more, field, becomes string }{
		{"cancel_claim", "expense_claims", "3", "", "exc_status", "Cancelled"},
		{"approve_claim", "expense_claims", "1", "", "exc_status", "Approved"},
		{"decline_leave", "leave", "7", `,"lea_answer":"Too busy"`, "lea_status", "Declined"},
		{"end_invoices", "recurring_invoices", "1", "", "rin_status", "Ended"},
		{"skip_payslip", "payslips", "8", "", "psl_skipped", "true"},
		{"approve_purchase", "purchases", "1", "", "pur_status", "Approved"},
		{"book_order", "orders", "5", "", "sor_status", "Booked"},
		{"block_lot", "lots", "1", `,"lot_note":"Check it"`, "lot_status", "Blocked"},
		{"reopen_period", "periods", "1", "", "per_status", "Open"},
		{"reopen_order", "orders", "1", "", "sor_status", "Draft"},
		{"close_request", "quote_requests", "1", "", "rfq_status", "Closed"},
	} {
		a.perform(x.action, x.route, x.id, x.more, 200)
		if got := fmt.Sprint(a.entry(x.route, x.id)[x.field]); got != x.becomes {
			t.Errorf("after %s %s is %s", x.action, x.field, got)
		}
		a.perform(x.action, x.route, x.id, x.more, 409)
	}
	if next := a.entry("recurring_invoices", "1")["rin_next"]; next != nil {
		t.Errorf("an ended agreement still has a next invoice on %v", next)
	}
}

// Nobody decides about their own request, whatever their role may do for others.
func TestOwnRequests(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "sam"
	money := a.made("advances", "adv", `{"adv_name":"Trip","adv_amount":80,"adv_date":"2026-12-21"}`)
	for _, x := range []struct{ action, route, id, more string }{
		{"approve_leave", "leave", "7", ""},
		{"decline_leave", "leave", "7", `,"lea_answer":"No"`},
		{"approve_hours", "timesheets", "8", ""},
		{"return_hours", "timesheets", "8", `,"tms_answer":"No"`},
		{"remind_hours", "timesheets", "11", ""},
		{"approve_claim", "expense_claims", "1", ""},
		{"return_claim", "expense_claims", "1", `,"exc_answer":"No"`},
		{"approve_advance", "advances", money, ""},
		{"decline_advance", "advances", money, `,"adv_answer":"No"`},
	} {
		a.perform(x.action, x.route, x.id, x.more, 403)
	}
	// The administrator asked for this purchase.
	a.token = "admin"
	a.perform("approve_purchase", "purchases", "1", "", 403)
}

// testdata/offers.txt says in which states of the example each action is offered.
// The answers come from the running application and not from its rules, so a
// condition that is gone, or no longer looked at, shows here. When a change is
// meant, save the list again with BK_SAVE=1.
func TestOffers(t *testing.T) {
	apart(t)
	var rules struct {
		Actions    map[string]struct{ Resource string }
		Lifecycles map[string]struct{ Resource string }
	}
	b, e := os.ReadFile("app/app.json")
	if e == nil {
		e = json.Unmarshal(b, &rules)
	}
	if e != nil {
		t.Fatal(e)
	}
	states := map[string]string{}
	for field, l := range rules.Lifecycles {
		if old := states[l.Resource]; old == "" || field < old {
			states[l.Resource] = field
		}
	}
	noon := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	a := open(t, bk.Options{HoldSchedules: true, FixedPages: true, Now: func() time.Time { return noon }, Dir: "app", Identities: []bk.Identity{{Login: "admin", User: 5, Role: "admin", Secret: "admin"}}})
	a.token = "admin"
	// The example has no till day and nothing that has ended yet.
	sale := `{"tsl_til_fk":1,"tsl_acc_fk":1,"sale_lines":[{"tsn_prd_fk":13,"tsn_quantity":1}]`
	a.perform("open_till", "tills", "1", `,"shf_float":100`, 200)
	a.do("POST", "/api/sales?then=pay_sale", sale+`,"sale_payments":[{"tsp_tnd_fk":1,"tsp_amount":500}]}`, 200)
	a.perform("return_sale", "sales", "1", `,"trt_name":"Broken","trt_shf_fk":1,"trt_tnd_fk":1,"sale_return_lines":[{"trl_tsn_fk":1,"trl_quantity":1,"trl_shelf":1}]`, 200)
	a.do("POST", "/api/sales", sale+`}`, 200)
	a.perform("drop_sale", "sales", "2", "", 200)
	a.perform("close_shift", "shifts", "1", `,"shf_counted":100,"shf_left":100,"shf_note":"Quiet"`, 200)
	a.perform("open_till", "tills", "1", `,"shf_float":100`, 200)
	a.do("POST", "/api/sales", sale+`}`, 200)
	a.perform("end_invoices", "recurring_invoices", "1", "", 200)
	a.perform("end_bills", "recurring_bills", "1", "", 200)
	records := map[string][]map[string]any{}
	var out []string
	for _, name := range slices.Sorted(maps.Keys(rules.Actions)) {
		route := rules.Actions[name].Resource
		if records[route] == nil {
			records[route] = a.rows(route)
		}
		offered, tried := map[string]int{}, map[string]int{}
		for _, x := range records[route] {
			state := "any"
			if field := states[route]; field != "" {
				state = fmt.Sprint(x[field])
			}
			if tried[state] == 5 {
				continue
			}
			tried[state]++
			var id, version any
			for key, value := range x {
				if len(key) == 6 && strings.HasSuffix(key, "_id") {
					id = value
				}
				if len(key) == 11 && strings.HasSuffix(key, "_version") {
					version = value
				}
			}
			r := httptest.NewRequest("POST", "http://localhost/api/actions/"+name+"/preview", strings.NewReader(fmt.Sprintf(`{"id":%v,"version":%v}`, id, version)))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Authorization", "Bearer admin")
			w := httptest.NewRecorder()
			a.h.ServeHTTP(w, r)
			if w.Code >= 500 || w.Code == 404 {
				t.Fatalf("%s of %s %v returned %d: %.200s", name, route, id, w.Code, w.Body)
			}
			if w.Code != 409 && w.Code != 403 {
				offered[state]++
			}
		}
		for _, state := range slices.Sorted(maps.Keys(tried)) {
			how := "refused"
			if offered[state] == tried[state] {
				how = "offered"
			} else if offered[state] > 0 {
				how = "offered to some"
			}
			out = append(out, fmt.Sprintf("%s, %s %s: %s", name, route, state, how))
		}
	}
	text := strings.Join(out, "\n") + "\n"
	if os.Getenv("BK_SAVE") == "1" {
		if e := os.WriteFile("testdata/offers.txt", []byte(text), 0644); e != nil {
			t.Fatal(e)
		}
	}
	saved, e := os.ReadFile("testdata/offers.txt")
	if e != nil {
		t.Fatal(e)
	}
	old := strings.Split(string(saved), "\n")
	for _, line := range out {
		if !slices.Contains(old, line) {
			t.Errorf("not in testdata/offers.txt: %s", line)
		}
	}
	if len(old) != len(out)+1 {
		t.Errorf("%d lines, and testdata/offers.txt has %d", len(out), len(old)-1)
	}
}
