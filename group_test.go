package erp_test

import (
	"fmt"
	"testing"
)

// Money between companies is written once and booked on both sides. Together
// they owe each other nothing, and a part can belong to others.
func TestMoneyBetweenCompanies(t *testing.T) {
	apart(t)
	a, b, customer, _ := pair(t)
	send := func(from *suite, party int, kind string, amount float64) int {
		t.Helper()
		id := from.add("company_money", fmt.Sprintf(`{"cmt_name":"For the shop","cmt_kind":%q,"cmt_acc_fk":%d,"cmt_amount":%v}`, kind, party, amount))
		from.does("pay_to_company", "company_money", id, fmt.Sprintf(`"pay_date":"2026-12-10","pay_reference":"OUT-%d"`, id), 200)
		return id
	}
	// ledger is the balance of an account in one company, in its own books.
	ledger := func(s *suite, account int) float64 {
		sum := 0.0
		for _, x := range s.rows("posting_lines") {
			if fmt.Sprint(x["jln_lac_fk"]) == fmt.Sprint(account) {
				sum += x["jln_debit"].(float64) - x["jln_credit"].(float64)
			}
		}
		return sum
	}
	is := func(s *suite, account int, want float64) {
		t.Helper()
		if got := ledger(s, account); got != want {
			t.Errorf("account %d: %v instead of %v", account, got, want)
		}
	}
	// Somebody who is no company of ours cannot get money this way.
	a.do("POST", "/api/company_money", `{"cmt_name":"No","cmt_acc_fk":1,"cmt_amount":5}`, 422)

	loan := send(a, customer, "Loan", 5000)
	a.holds("company_money", loan, map[string]any{"cmt_status": "Booked", "cmt_way": "Paid", "cmt_company": "harbor", "cmt_date": "2026-12-10"})
	is(a, 1160, 5000)
	// What is booked stays as it is.
	a.do("PATCH", fmt.Sprintf("/api/company_money/%d", loan), `{"cmt_version":`+a.version("company_money", loan, "cmt")+`,"cmt_amount":7}`, 422)
	page := a.get("/companies?view=balance&period=2026-12")
	has(t, page, "Lent to our companies")
	// The other side has a draft, and can only say that the money came in.
	there := b.last("company_money", "cmt")
	b.holds("company_money", there, map[string]any{"cmt_status": "Draft", "cmt_way": "Received", "cmt_kind": "Loan", "cmt_company": "first", "cmt_amount": 5000})
	is(b, 2060, 0)
	b.does("pay_to_company", "company_money", there, `"pay_date":"2026-12-11","pay_reference":"HT-2"`, 409)
	b.does("receive_from_company", "company_money", there, `"pay_amount":5000,"pay_date":"2026-12-11","pay_reference":"HT-3"`, 200)
	b.holds("company_money", there, map[string]any{"cmt_status": "Booked", "cmt_date": "2026-12-11"})
	is(b, 2060, -5000)
	b.does("drop_company_money", "company_money", there, "", 409)
	// What came in is not sent back.
	if n := len(a.rows("company_money")); n != 1 {
		t.Errorf("%d in the first company", n)
	}
	// A part comes back, and capital follows.
	first := int(b.row("company_money", there)["cmt_acc_fk"].(float64))
	send(b, first, "Repayment", 1000)
	a.does("receive_from_company", "company_money", a.last("company_money", "cmt"), `"pay_amount":1000,"pay_date":"2026-12-12","pay_reference":"HT-4"`, 200)
	send(a, customer, "Capital", 2000)
	b.does("receive_from_company", "company_money", b.last("company_money", "cmt"), `"pay_amount":2000,"pay_date":"2026-12-12","pay_reference":"HT-5"`, 200)
	is(a, 1160, 4000)
	is(b, 2060, -4000)
	is(a, 1170, 2000)
	is(b, 3010, -2000)
	for _, account := range []string{"1160", "1170", "2060", "3010"} {
		if x := a.cells("balance", "2026", account); x[3] != 0 {
			t.Errorf("account %s together: %v", account, x)
		}
	}
	// A draft that nobody books stays open on the other side, and can be dropped.
	send(b, first, "Capital back", 300)
	if x := a.cells("balance", "2026", "1170"); x[3] != 300 {
		t.Errorf("what only one of them has: %v", x)
	}
	dropped := a.last("company_money", "cmt")
	a.does("drop_company_money", "company_money", dropped, "", 200)
	a.holds("company_money", dropped, map[string]any{"cmt_status": "Dropped"})
	// A fifth of the other company belongs to somebody else.
	a.add("stakes", `{"stk_name":"Sold a part","stk_company":"harbor","stk_share":80,"stk_from":"2026-12-01"}`)
	page = a.get("/companies?view=balance&period=2026-12")
	has(t, page, "Loans and capital between them", "Both agree", "Only one of them has booked it", "Of the equity, for other owners", "20% of Harbor")
	has(t, a.get("/companies?period=2026-12"), "Of the result, for other owners", "Of the result, for the group")
	has(t, a.get("/company_money"), "New loan or capital", "For the shop")
	has(t, a.get(fmt.Sprintf("/company_money/%d", loan)), "Loan to Harbor", "Payment", "Journal")
	has(t, a.get("/stakes"), "Owners of companies", "Harbor", "80%")
	has(t, a.get("/create?resource=stakes"), `<option value="harbor"`)
	a.do("POST", "/api/stakes", `{"stk_name":"Too much","stk_company":"harbor","stk_share":120}`, 422)

	// These entries belong to a document, and are no payments of a customer.
	a.does("reverse_entry", "postings", a.last("postings", "jrn"), "", 409)
}

// Each company keeps its own books, and the amount has one currency.
func TestMoneyBetweenCompaniesInEuros(t *testing.T) {
	apart(t)
	a, b, customer, _ := pairIn(t, "EUR", `,"rate":1.25`)
	id := a.add("company_money", fmt.Sprintf(`{"cmt_name":"For the shop","cmt_kind":"Loan","cmt_acc_fk":%d,"cmt_amount":1000}`, customer))
	a.holds("company_money", id, map[string]any{"cmt_currency": "EUR"})
	a.does("pay_to_company", "company_money", id, `"pay_date":"2026-12-10","pay_reference":"HT-6"`, 200)
	there := b.last("company_money", "cmt")
	b.holds("company_money", there, map[string]any{"cmt_currency": "EUR", "cmt_amount": 1000})
	b.does("receive_from_company", "company_money", there, `"pay_amount":1000,"pay_date":"2026-12-11","pay_reference":"HT-7"`, 200)
	b.holds("payments", b.last("payments", "pay"), map[string]any{"pay_home": 1000})
	a.does("receive_from_company", "company_money", a.last("company_money", "cmt"), "", 409)
	// The rate went up after the lender booked it. At the end of the month the
	// lender counts that too, and the borrower owes the same as before.
	if x := a.cells("balance", "2026-12", "2060"); x[3] != 132 {
		t.Errorf("before the month ends: %v", x)
	}
	a.does("revalue", "company", 1, `"rvl_date":"2026-12-20"`, 200)
	if x := a.cells("balance", "2026-12-01..2026-12-20", "1160"); x[0] != 1124 {
		t.Errorf("a loan at the rate of the day: %v", x)
	}
	// Capital stays what it was worth on the day.
	id = a.add("company_money", fmt.Sprintf(`{"cmt_name":"Capital","cmt_kind":"Capital","cmt_acc_fk":%d,"cmt_amount":1000}`, customer))
	a.does("pay_to_company", "company_money", id, `"pay_date":"2026-12-10","pay_reference":"HT-2"`, 200)
	b.does("receive_from_company", "company_money", b.last("company_money", "cmt"), `"pay_amount":1000,"pay_date":"2026-12-10","pay_reference":"HT-2"`, 200)
	for _, account := range []string{"1170", "3010"} {
		if x := a.cells("balance", "2026-12", account); x[3] != 0 {
			t.Errorf("capital in %s: %v", account, x)
		}
	}
}
