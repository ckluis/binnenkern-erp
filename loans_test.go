package erp_test

import (
	"fmt"
	"strings"
	"testing"
)

// borrowed writes a loan and records its money on the bank.
func (a *suite) borrowed(more string) int {
	a.t.Helper()
	id := a.add("loans", `{"lon_name":"Van","lon_party":"City Bank",`+more+`}`)
	a.does("start_loan", "loans", id, fmt.Sprintf(`"lon_start":%q,"lon_bnk_fk":1`, a.row("loans", id)["lon_start"]), 200)
	return id
}

// due is the next payment of a loan.
func (a *suite) due(loan int) (int, map[string]any) {
	a.t.Helper()
	for _, x := range a.rows("loan_parts") {
		if x["lnp_first"] == true && x["lnp_lon_fk"] == float64(loan) {
			return int(x["lnp_id"].(float64)), x
		}
	}
	a.t.Fatal("no payment is next")
	return 0, nil
}

// A loan from the bank is paid back with interest. What is open on it is what
// the books say, also after something extra and after a payment that failed.
func TestLoans(t *testing.T) {
	apart(t)
	a := easy(t)
	a.token = "finance"
	bank := int(a.row("banks", 1)["bnk_lac_fk"].(float64))
	cash := a.held(bank)
	agree := func(loan int) {
		t.Helper()
		if open := a.row("loans", loan)["lon_left"].(float64); cents(a.held(2600)+open) != 0 {
			t.Fatalf("the books have %v and the loan %v", a.held(2600), open)
		}
	}
	id := a.add("loans", `{"lon_name":"Van","lon_party":"City Bank","lon_amount":12000,"lon_rate":6,"lon_months":12,"lon_start":"2026-11-15"}`)
	a.holds("loans", id, map[string]any{"lon_status": "Draft", "lon_pays": 1032.8, "lon_end": "2027-11-15", "lon_to_come": 393.58})
	a.does("book_loan_part", "loan_parts", 1, "", 409)
	a.does("start_loan", "loans", id, fmt.Sprintf(`"lon_start":%q,"lon_bnk_fk":1`, a.row("loans", id)["lon_start"]), 200)
	if got := cents(a.held(bank) - cash); got != 12000 {
		t.Fatalf("%v came in", got)
	}
	agree(id)
	a.does("drop_loan", "loans", id, "", 409)
	x := a.row("loans", id)
	a.do("PATCH", fmt.Sprintf("/api/loans/%d", id), fmt.Sprintf(`{"lon_version":%v,"lon_amount":9000}`, x["lon_version"]), 422)
	part, _ := a.due(id)
	a.does("book_loan_part", "loan_parts", part, "", 200)
	agree(id)
	if a.held(6950) != 60 || cents(a.held(bank)-cash) != 10967.2 {
		t.Fatal(a.held(6950), a.held(bank)-cash)
	}
	// It did not happen after all.
	a.does("undo_loan_part", "loan_parts", part, "", 200)
	agree(id)
	if a.held(6950) != 0 || cents(a.held(bank)-cash) != 12000 {
		t.Fatal(a.held(6950), a.held(bank)-cash)
	}
	// The bank took a little more.
	part, _ = a.due(id)
	a.does("book_loan_part", "loan_parts", part, `"lnp_amount":973,"lnp_interest":61.5`, 200)
	agree(id)
	a.does("repay_loan", "loans", id, `"lon_extra":2000,"lon_extra_on":"2026-12-20"`, 200)
	agree(id)
	a.holds("loans", id, map[string]any{"lon_left": 9027, "lon_extra": nil, "lon_through": "2026-12-20", "lon_next": "2027-01-15"})
	a.does("repay_loan", "loans", id, `"lon_extra":9028,"lon_extra_on":"2026-12-21"`, 422)
	// The next payments are expected, and the money of a loan is no income.
	has(t, a.get("/cash"), "Payments of loans")
	flow := a.get("/cash_flow?period=2026")
	has(t, flow, "Cash at the end agrees with the balance sheet", "Loans")
	has(t, a.get(fmt.Sprintf("/loans/%d", id)), "City Bank", "Pay back extra", "Take back", "Journal")
	has(t, a.get("/loans"), "New loan", "City Bank")
	a.does("end_loan", "loans", id, `"lon_extra_on":"2026-12-22"`, 200)
	agree(id)
	a.holds("loans", id, map[string]any{"lon_status": "Paid back", "lon_left": 0, "lon_to_come": nil})
	// Taking back the last one opens the loan again.
	last := 0
	for _, x := range a.rows("loan_parts") {
		if x["lnp_status"] == "Booked" && x["lnp_lon_fk"] == float64(id) && x["lnp_date"] == "2026-12-22" {
			last = int(x["lnp_id"].(float64))
		}
	}
	a.does("undo_loan_part", "loan_parts", last, "", 200)
	a.holds("loans", id, map[string]any{"lon_status": "Running", "lon_left": 9027})
	agree(id)
	// Others have nothing to do with it.
	a.token = "sales"
	a.do("GET", "/api/loans", "", 404)
	a.do("GET", "/loans", "", 404)
}

// Money that is lent to somebody comes back with interest, and a loan from
// before the start books nothing until its next payment.
func TestLoansToOthers(t *testing.T) {
	apart(t)
	a := easy(t)
	a.token = "finance"
	id := a.borrowed(`"lon_way":"Lent","lon_amount":3000,"lon_rate":4,"lon_months":3,"lon_method":"Same part","lon_start":"2026-11-30"`)
	if a.held(1600) != 3000 {
		t.Fatal(a.held(1600))
	}
	part, x := a.due(id)
	if x["lnp_date"] != "2026-12-30" || x["lnp_total"] != 1010.0 {
		t.Fatal(x)
	}
	a.does("book_loan_part", "loan_parts", part, "", 200)
	if a.held(1600) != 2000 || a.held(4900) != -10 {
		t.Fatal(a.held(1600), a.held(4900))
	}
	old := a.add("loans", `{"lon_name":"Shop","lon_party":"City Bank","lon_amount":50000,"lon_rate":3,"lon_months":120,"lon_method":"At the end"}`)
	a.does("take_over_loan", "loans", old, `"lon_amount":42000,"lon_start":"2026-12-01","lon_months":50,"lon_bnk_fk":1`, 200)
	if a.held(2600) != 0 {
		t.Fatal(a.held(2600))
	}
	a.holds("loans", old, map[string]any{"lon_status": "Running", "lon_left": 42000, "lon_next": "2027-01-01", "lon_pays": 105, "lon_end": "2031-02-01"})
}

// A loan that books itself needs nobody, and another one waits in the inbox.
func TestLoansBookThemselves(t *testing.T) {
	apart(t)
	a := easy(t)
	a.token = "finance"
	own := a.borrowed(`"lon_amount":1200,"lon_rate":12,"lon_months":12,"lon_start":"2026-11-20"`)
	asks := a.borrowed(`"lon_amount":600,"lon_rate":0,"lon_months":6,"lon_start":"2026-11-20","lon_auto":false`)
	run := func(steps ...string) {
		t.Helper()
		a.token = "admin"
		for _, do := range steps {
			a.form("/api/schedules", "application/x-www-form-urlencoded", strings.NewReader("name=loan_payments&do="+do), 200)
		}
		a.token = "finance"
	}
	run("pause", "resume", "run")
	a.holds("loans", own, map[string]any{"lon_through": "2026-12-20", "lon_next": "2027-01-20", "lon_left": 1105.38, "lon_interest": 12})
	a.holds("loans", asks, map[string]any{"lon_through": nil, "lon_next": "2026-12-20", "lon_pays": 100})
	waiting := a.get("/inbox")
	has(t, waiting, "Payments of loans to book", "$100.00")
	lacks(t, waiting, "$106.62")
	// The bank could not take it. It waits until somebody books it again, and
	// the payments after it book themselves as before.
	booked := 0
	for _, x := range a.rows("loan_parts") {
		if x["lnp_status"] == "Booked" {
			booked = int(x["lnp_id"].(float64))
		}
	}
	a.does("undo_loan_part", "loan_parts", booked, "", 200)
	run("run")
	a.holds("loans", own, map[string]any{"lon_through": nil, "lon_left": 1200, "lon_waits": true})
	has(t, a.get("/inbox"), "$106.62")
	part, _ := a.due(own)
	a.does("book_loan_part", "loan_parts", part, "", 200)
	a.holds("loans", own, map[string]any{"lon_through": "2026-12-20", "lon_waits": false})
}

// What is taken back leaves the bank account that it was booked on, and a
// month that was closed stays as it was.
func TestLoansTakenBackLater(t *testing.T) {
	apart(t)
	a := easy(t)
	a.token = "finance"
	other := a.add("ledger", `{"lac_name":"Savings","lac_type":"Asset"}`)
	bank := a.add("banks", fmt.Sprintf(`{"bnk_name":"Savings","bnk_lac_fk":%d,"bnk_opening":0,"bnk_start":"2026-11-01"}`, other))
	id := a.borrowed(`"lon_amount":1200,"lon_rate":12,"lon_months":12,"lon_start":"2026-11-20"`)
	first := int(a.row("banks", 1)["bnk_lac_fk"].(float64))
	before := a.held(first)
	part, _ := a.due(id)
	a.does("book_loan_part", "loan_parts", part, "", 200)
	a.do("PATCH", fmt.Sprintf("/api/loans/%d", id), fmt.Sprintf(`{"lon_version":%v,"lon_bnk_fk":%d}`, a.row("loans", id)["lon_version"], bank), 200)
	a.does("repay_loan", "loans", id, `"lon_extra":100,"lon_extra_on":"2026-12-22"`, 200)
	if cents(a.held(first)-before) != -106.62 || cents(a.held(other)) != -100.73 {
		t.Fatal(a.held(first)-before, a.held(other))
	}
	for _, x := range a.rows("loan_parts") {
		if x["lnp_date"] == "2026-12-22" {
			a.does("undo_loan_part", "loan_parts", int(x["lnp_id"].(float64)), "", 200)
		}
	}
	a.does("undo_loan_part", "loan_parts", part, "", 200)
	if cents(a.held(first)-before) != 0 || cents(a.held(other)) != 0 || a.held(6950) != 0 || a.held(2600) != -1200 {
		t.Fatal(a.held(first)-before, a.held(other), a.held(6950), a.held(2600))
	}
	// Everything back on its first day is as if it never was.
	a.does("end_loan", "loans", id, `"lon_extra_on":"2026-11-20"`, 200)
	a.holds("loans", id, map[string]any{"lon_status": "Paid back", "lon_interest": 0})
	if a.held(2600) != 0 {
		t.Fatal(a.held(2600))
	}

	id = a.borrowed(`"lon_amount":600,"lon_months":6,"lon_start":"2026-11-05"`)
	part, _ = a.due(id)
	a.does("book_loan_part", "loan_parts", part, "", 200)
	a.token = "admin"
	a.add("periods", `{"per_name":"December 1 to 10","per_end":"2026-12-10"}`)
	a.token = "finance"
	a.does("undo_loan_part", "loan_parts", part, "", 200)
	entries := a.rows("postings")
	day := ""
	for _, x := range entries {
		if x["jrn_lon_fk"] == float64(id) {
			day = max(day, x["jrn_date"].(string))
		}
	}
	if day <= "2026-12-10" || a.held(2600) != -600 {
		t.Fatal(day, a.held(2600))
	}
}
