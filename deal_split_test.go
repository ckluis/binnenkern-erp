package erp_test

import (
	"fmt"
	"testing"
)

// A deal becomes two, and together they are worth what the one was.
func TestSplitDeal(t *testing.T) {
	a, as := trade(t)
	as("admin")
	deal := a.add("opportunities", `{"opp_name":"Two halls","opp_acc_fk":3,"opp_usr_owner_fk":2,"opp_amount":1000.10,"opp_closeDate":"2026-12-15","opp_stage":"negotiation","opp_forecast":"commit","opp_source":"Event"}`)
	quote := func(name string) int {
		return a.add("quotes", fmt.Sprintf(`{"quo_name":%q,"quo_acc_fk":3,"quo_opp_fk":%d,"quote_lines":[{"qul_prd_fk":7,"qul_quantity":1}]}`, name, deal))
	}
	one, two := quote("Hall one"), quote("Hall two")
	split := func(more string, status int) string {
		t.Helper()
		return a.does("split_deal", "opportunities", deal, more, status)
	}
	as("sales")
	has(t, split(`"opp_name":"Hall two","opp_amount":1000.11,"opp_closeDate":"2027-03-01","opp_usr_owner_fk":1`, 422), "Value that stays cannot go below zero")
	split(`"opp_name":"Hall two","opp_amount":400.05,"opp_closeDate":"2027-03-01","opp_usr_owner_fk":1,"opp_quo_along_fk":1`, 422) // another deal's
	split(fmt.Sprintf(`"opp_name":"Hall two","opp_amount":400.05,"opp_closeDate":"2027-03-01","opp_usr_owner_fk":1,"opp_quo_along_fk":%d`, two), 200)
	part := a.last("opportunities", "opp")
	as("admin")
	a.holds("opportunities", deal, map[string]any{"opp_amount": 600.05, "opp_closeDate": "2026-12-15", "opp_opp_fk": nil})
	a.holds("opportunities", part, map[string]any{"opp_amount": 400.05, "opp_name": "Hall two", "opp_acc_fk": 3, "opp_stage": "negotiation", "opp_forecast": "commit", "opp_source": "Event", "opp_opp_fk": deal, "opp_usr_owner_fk": 1, "opp_closeDate": "2027-03-01"})
	a.holds("quotes", one, map[string]any{"quo_opp_fk": deal})
	a.holds("quotes", two, map[string]any{"quo_opp_fk": part})
	has(t, a.get(fmt.Sprintf("/opportunities/%d", part)), "Split from", "Two halls")
	has(t, a.get(fmt.Sprintf("/opportunities/%d", deal)), "Split off", "Hall two")
	// The only quotation left does not go along unless somebody says so.
	has(t, a.get(fmt.Sprintf("/opportunities/%d", deal)), fmt.Sprintf(`<option value="%d" >Hall one`, one))
	// The new deal may grow later, also past what the whole was worth.
	v := a.one(fmt.Sprintf("/api/opportunities/%d", part))["opp_version"]
	a.do("PATCH", fmt.Sprintf("/api/opportunities/%d", part), fmt.Sprintf(`{"opp_amount":5000,"opp_version":%v}`, v), 200)
	a.holds("opportunities", deal, map[string]any{"opp_amount": 600.05})
	// It can be split again, and a quotation can move back.
	a.does("split_deal", "opportunities", part, `"opp_name":"Hall three","opp_amount":1000,"opp_closeDate":"2027-06-01","opp_usr_owner_fk":1`, 200)
	a.holds("opportunities", part, map[string]any{"opp_amount": 4000})
	a.does("move_quote", "quotes", two, `"quo_opp_fk":1`, 403) // of another customer
	a.does("move_quote", "quotes", two, fmt.Sprintf(`"quo_opp_fk":%d`, deal), 200)
	a.holds("quotes", two, map[string]any{"quo_opp_fk": deal})
	// A deal that is decided cannot be split.
	a.does("lose_deal", "opportunities", deal, `"opp_lossReason":"Price"`, 200)
	split(`"opp_name":"More","opp_amount":1,"opp_closeDate":"2027-03-01","opp_usr_owner_fk":1`, 409)
}
