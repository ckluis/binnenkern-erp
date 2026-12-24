package erp_test

import (
	"fmt"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// What an action sets off behind the scenes: a document that is taken back
// leaves nothing in the books, the stock or somebody's list.
func TestUndoneDocuments(t *testing.T) {
	apart(t)
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app"})
	number := func(route, id, key string) float64 { return a.entry(route, id)[key].(float64) }

	// first finds a record that has these values.
	first := func(route string, want map[string]any) map[string]any {
		t.Helper()
	next:
		for _, x := range a.rows(route) {
			for key, value := range want {
				if fmt.Sprint(x[key]) != fmt.Sprint(value) {
					continue next
				}
			}
			return x
		}
		t.Fatal("nothing suits in ", route)
		return nil
	}

	a.perform("post_bill", "bills", "6", "", 200)

	// Voided invoices and bills leave the ledger with their revenue and tax.
	for _, x := range []struct {
		action, route, prefix string
		account               float64
		want                  map[string]any
	}{
		{"void_invoice", "invoices", "inv", 1100, map[string]any{"inv_status": "Open", "inv_paid": 0, "inv_credited": 0, "inv_used": 0}},
		{"void_bill", "bills", "bil", 2000, map[string]any{"bil_status": "Open", "bil_paid": 0, "bil_credited": 0, "bil_used": 0, "bil_spread": 0, "bil_pur_fk": nil}},
	} {
		id := fmt.Sprint(first(x.route, x.want)[x.prefix+"_id"])
		amount, before := number(x.route, id, x.prefix+"_amount"), a.account(x.account)
		entries := len(a.rows("postings"))
		a.perform(x.action, x.route, id, "", 200)
		change := before - a.account(x.account)
		if x.account == 2000 {
			change = -change
		}
		if amount == 0 || change-amount > .001 || amount-change > .001 {
			t.Errorf("%s %s of %.2f changed account %v by %.2f", x.action, id, amount, x.account, change)
		}
		a.is("new entries", len(a.rows("postings")), entries+1)
		a.statementsAgree()
	}
	a.receivablesAgree()

	// Work that goes back or is cancelled gives up what was reserved for it.
	held := func(work string) (sum float64) {
		for _, x := range a.rows("work_materials") {
			if fmt.Sprint(x["wom_wor_fk"]) == work {
				sum += x["wom_reserved"].(float64)
			}
		}
		return sum
	}
	for i, action := range []string{"unrelease_work", "cancel_work"} {
		id := fmt.Sprint(first("works", map[string]any{"wor_status": "Released", "wor_issued": 0, "wor_hours": 0, "wor_running": 0})["wor_id"])
		if held(id) == 0 {
			a.perform("reserve_work", "works", id, "", 200)
		}
		if held(id) == 0 {
			t.Fatal("nothing is reserved for work ", id)
		}
		a.perform(action, "works", id, "", 200)
		if left := held(id); left != 0 {
			t.Errorf("%v is still reserved after %s", left, action)
		}
		a.is("state", a.entry("works", id)["wor_status"], []string{"Planned", "Cancelled"}[i])
		a.workAgrees()
	}

	// A dropped lead asks for no more calls.
	a.perform("drop_lead", "leads", "4", `,"led_reason":"No budget"`, 200)
	if x := a.entry("leads", "4"); x["led_next"] != nil || x["led_closed"] == nil {
		t.Errorf("a dropped lead has a next step on %v and was closed on %v", x["led_next"], x["led_closed"])
	}

	// An agreement that posts its own invoices does so when somebody is early.
	a.perform("make_invoice", "recurring_invoices", "1", "", 200)
	a.perform("make_invoice", "recurring_invoices", "3", "", 200)
	made := map[string]string{}
	for _, x := range a.rows("invoices") {
		made[fmt.Sprint(x["inv_rin_fk"])] = fmt.Sprint(x["inv_status"])
	}
	if made["1"] != "Open" || made["3"] != "Draft" {
		t.Errorf("the automatic invoice is %s and the other one %s", made["1"], made["3"])
	}
	a.statementsAgree()
}
