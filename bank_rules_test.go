package erp_test

import (
	"fmt"
	"testing"
)

// A known kind of bank line goes the same way each time: proposed or booked by
// a rule, or proposed because an earlier one like it was booked there.
func TestBankRules(t *testing.T) {
	apart(t)
	a := easy(t)
	a.token = "finance"
	has(t, a.get("/banks/1"), "By your rule", "service fee is in the text", `name="bkl_lac_booked_fk" value="6400"`)
	has(t, a.get("/bank_rules/1"), "MONTHLY SERVICE FEE", "ACCOUNT FEE")
	without(t, a.get("/banks/1"), "Book them")
	statement := func(rows string, status int) string {
		return a.do("POST", "/import/bank_lines", fmt.Sprintf(`{"name":"new.csv","text":"Date,Description,Amount\n%s\n","fixed":{"bkl_bnk_fk":1}}`, rows), status)
	}

	// The rule proposes. A fee above its limit waits for a person.
	has(t, statement(`2026-12-18,SERVICE FEE EXTRA CARD 7781,-15\n2026-12-18,SERVICE FEE AUDIT,-250`, 200), `"followed":0`)
	has(t, a.get("/banks/1"), "Your rules know where 2 lines go.", "Book them")
	fees := a.account(6400)
	line := a.last("bank_lines", "bkl")
	out := a.do("POST", "/api/suggestions/bank/follow", fmt.Sprintf(`{"rows":[{"id":4,"version":1},{"id":%d,"version":1},{"id":%d,"version":1}]}`, line-1, line), 200)
	has(t, out, `"done":[{"id":4`, "No rule decides on this one.")
	if got := a.account(6400) - fees; got != 57.5 {
		t.Fatal("bank fees went up by", got)
	}
	a.bankAgrees()

	// With Book without asking it happens in the import, except in a closed
	// month, and except when the books may have it already.
	a.do("PATCH", "/api/bank_rules/1", `{"bru_version":1,"bru_alone":true}`, 200)
	has(t, statement(`2026-12-19,Service fee december,-12\n2026-10-15,Service fee september,-12`, 200), `"followed":1`)
	line = a.last("bank_lines", "bkl")
	has(t, a.get(fmt.Sprint("/api/bank_lines/", line-1)), `"bkl_status":"Matched"`, `"bkl_lac_booked_fk":6400`, `"bkl_booked":"2026-12-19"`)
	has(t, a.get(fmt.Sprint("/api/bank_lines/", line)), `"bkl_status":"Open"`)
	a.bankAgrees()
	a.balancesAgree()

	// Without a rule the last booking is the example.
	has(t, statement(`2026-12-20,COPPER TELCO 88120,-60`, 200), `"followed":0`)
	line = a.last("bank_lines", "bkl")
	without(t, a.get(fmt.Sprint("/api/suggestions/bank/", line)), "Booked before")
	a.do("POST", "/api/actions/book_line", fmt.Sprintf(`{"id":%d,"version":1,"bkl_lac_booked_fk":6300,"bkl_booked":"2026-12-20"}`, line), 200)
	statement(`2026-12-21,COPPER TELCO 91277,-61.5`, 200)
	line = a.last("bank_lines", "bkl")
	has(t, a.get(fmt.Sprint("/api/suggestions/bank/", line)), "Booked before", `"bkl_lac_booked_fk":6300`, `"sure":false`)
	page := a.get(fmt.Sprintf("/banks/1?line=%d&do=book_line&bkl_lac_booked_fk=6300", line))
	has(t, page, `value="6300" selected`, "Make a rule", "bru_text=COPPER%20TELCO&amp;")
	a.add("bank_rules", `{"bru_name":"Phones","bru_text":"copper telco","bru_lac_fk":6300}`)
	has(t, a.get(fmt.Sprint("/api/suggestions/bank/", line)), "By your rule", `"sure":true`)

	a.token = "buyer"
	a.do("GET", "/bank_rules", "", 404)
	a.do("GET", "/api/bank_rules", "", 404)
	a.do("POST", "/api/suggestions/bank/follow", fmt.Sprintf(`{"rows":[{"id":%d,"version":1}]}`, line), 403)
}
