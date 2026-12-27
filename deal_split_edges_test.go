package erp_test

import (
	"fmt"
	"testing"
)

func (a *suite) dealOf(more string) int {
	a.t.Helper()
	return a.add("opportunities", `{"opp_name":"Big","opp_acc_fk":3,"opp_usr_owner_fk":1,"opp_closeDate":"2026-12-30","opp_stage":"negotiation"`+more+`}`)
}
func (a *suite) splitAt(id int, amount string) string {
	a.t.Helper()
	return a.tried("POST", "/api/actions/split_deal", fmt.Sprintf(`{"id":%d,"version":%s,"opp_name":"Part","opp_amount":%s,"opp_closeDate":"2027-03-01","opp_usr_owner_fk":1}`, id, a.version("opportunities", id, "opp"), amount))
}

// Whatever the values, the two are worth what the one was.
func TestSplitValues(t *testing.T) {
	a, as := trade(t)
	as("admin")
	for _, c := range [][2]string{{"1000", "0"}, {"1000", "1000"}, {"1000", "-5"}, {"0", "0"}, {"0.5", "0.4"}, {"0.5", "0.8"}, {"0.3", "0.1"}, {"1", "0.01"}, {"1000000000.01", "0.02"}, {"100.10", "33.37"}, {"0.01", "0.01"}} {
		var whole float64
		fmt.Sscan(c[0], &whole)
		id := a.dealOf(`,"opp_amount":` + c[0])
		out := a.splitAt(id, c[1])
		if out[:3] != "200" {
			t.Log(c, "refused:", out[:min(len(out), 120)])
			if x := a.row("opportunities", id)["opp_amount"]; x != whole {
				t.Error(c, x)
			}
			continue
		}
		one, two := a.row("opportunities", id)["opp_amount"].(float64), a.row("opportunities", a.last("opportunities", "opp"))["opp_amount"].(float64)
		if d := one + two - whole; d > .0001 || d < -.0001 {
			t.Errorf("a deal of %v split at %v becomes %v and %v", c[0], c[1], one, two)
		} else {
			t.Log(c, one, two)
		}
	}
}

// A sent quotation can go along with a split, as the list of the form offers.
func TestSentQuoteGoesAlong(t *testing.T) {
	a, as := trade(t)
	as("admin")
	one := a.dealOf(`,"opp_amount":1000`)
	q := a.add("quotes", fmt.Sprintf(`{"quo_name":"Q","quo_acc_fk":3,"quo_opp_fk":%d,"quote_lines":[{"qul_prd_fk":7,"qul_quantity":1}]}`, one))
	a.does("send_quote", "quotes", q, "", 200)
	has(t, a.get(fmt.Sprintf("/opportunities/%d", one)), fmt.Sprintf(`<option value="%d"`, q))
	out := a.tried("POST", "/api/actions/split_deal", fmt.Sprintf(`{"id":%d,"version":%s,"opp_name":"Part","opp_amount":400,"opp_closeDate":"2026-12-30","opp_usr_owner_fk":1,"opp_quo_along_fk":%d}`, one, a.version("opportunities", one, "opp"), q))
	if out[:3] != "200" {
		t.Error("split with a sent quotation:", out)
	}
	two := a.dealOf(`,"opp_amount":1000`)
	a.does("move_quote", "quotes", q, fmt.Sprintf(`"quo_opp_fk":%d`, two), 200) // the other action can
}
