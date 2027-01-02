package erp_test

import (
	"fmt"
	"math"
	"strings"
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
	b.does("receive_from_company", "company_money", there, `"pay_date":"2026-12-11","pay_reference":"HT-3"`, 200)
	b.holds("company_money", there, map[string]any{"cmt_status": "Booked", "cmt_date": "2026-12-11"})
	is(b, 2060, -5000)
	b.does("drop_company_money", "company_money", there, "", 409)
	// What came in is not sent back.
	if n := len(a.rows("company_money")); n != 1 {
		t.Errorf("%d in the first company", n)
	}
	// A part comes back, which books itself on the other side, and capital follows.
	first := int(b.row("company_money", there)["cmt_acc_fk"].(float64))
	a.does("pay_back_company", "company_money", loan, `"pay_amount":1000,"pay_date":"2026-12-12","pay_reference":"HT-4"`, 409)
	b.does("pay_back_company", "company_money", there, `"pay_amount":6000,"pay_date":"2026-12-12","pay_reference":"HT-4"`, 422)
	b.does("pay_back_company", "company_money", there, `"pay_amount":1000,"pay_date":"2026-12-12","pay_reference":"HT-4"`, 200)
	b.holds("company_money", there, map[string]any{"cmt_status": "Booked", "cmt_open": 4000})
	a.holds("company_money", loan, map[string]any{"cmt_status": "Booked", "cmt_open": 4000})
	shares := send(a, customer, "Capital", 2000)
	b.does("receive_from_company", "company_money", b.last("company_money", "cmt"), `"pay_date":"2026-12-12","pay_reference":"HT-5"`, 200)
	// What a loan moves is no daily business.
	flow := a.get("/cash_flow?period=2026-12")
	has(t, flow, "Lent to our companies", "Shares in our companies")
	if _, later, ok := strings.Cut(flow, `rowgroup">Investments`); !ok || !strings.Contains(later, "Lent to our companies") {
		t.Error("a loan is not among the investments")
	}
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
	send(b, first, "Loan", 300)
	if x := a.cells("balance", "2026", "1160"); x[3] != 300 {
		t.Errorf("what only one of them has: %v", x)
	}
	dropped := a.last("company_money", "cmt")
	a.does("drop_company_money", "company_money", dropped, "", 200)
	a.holds("company_money", dropped, map[string]any{"cmt_status": "Dropped", "cmt_open": 0})
	// The one who gave it can be the first to see the money back.
	a.does("get_back_company", "company_money", loan, `"pay_amount":4000,"pay_date":"2026-12-15","pay_reference":"HT-8"`, 200)
	a.holds("company_money", loan, map[string]any{"cmt_status": "Paid back", "cmt_open": 0})
	b.holds("company_money", there, map[string]any{"cmt_status": "Paid back", "cmt_open": 0})
	a.does("get_back_company", "company_money", shares, `"pay_amount":500,"pay_date":"2026-12-15","pay_reference":"HT-9"`, 200)
	is(a, 1160, 0)
	is(b, 1160, 300)
	is(b, 2060, 0)
	is(a, 1170, 1500)
	is(b, 3010, -1500)
	// A fifth of the other company belongs to somebody else.
	a.add("stakes", `{"stk_name":"Sold a part","stk_company":"harbor","stk_share":80,"stk_from":"2026-12-01"}`)
	page = a.get("/companies?view=balance&period=2026-12")
	has(t, page, "Loans and capital between them", "Both agree", "Only one of them has booked it", "Of the equity, for other owners", "20% of Harbor")
	has(t, a.get("/companies?period=2026-12"), "Of the result, for other owners", "Of the result, for the group")
	has(t, a.get("/company_money"), "New loan or capital", "For the shop")
	has(t, a.get(fmt.Sprintf("/company_money/%d", loan)), "Loan to Harbor", "Payment", "Journal")
	has(t, a.get("/stakes"), "Owners of companies", "Harbor", "80%")
	has(t, a.get("/create?resource=stakes"), `<option value="harbor"`)
	// From a later day on it is less, and until then it stays as it was.
	a.add("stakes", `{"stk_name":"Sells more","stk_company":"harbor","stk_share":50,"stk_from":"2027-06-01"}`)
	has(t, a.get("/companies?period=all"), "20% of Harbor")
	has(t, b.get("/companies?period=2026-12"), "20% of Harbor")
	a.do("POST", "/api/stakes", `{"stk_name":"Typed wrong","stk_company":"harbour","stk_share":80}`, 422)
	b.do("POST", "/api/stakes", `{"stk_name":"Here","stk_company":"harbor","stk_share":80}`, 422)
	without(t, b.get("/home"), `href="/stakes"`, `/stakes"`)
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
	b.does("receive_from_company", "company_money", there, `"pay_date":"2026-12-11","pay_reference":"HT-7"`, 200)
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
	b.does("receive_from_company", "company_money", b.last("company_money", "cmt"), `"pay_date":"2026-12-10","pay_reference":"HT-2"`, 200)
	for _, account := range []string{"1170", "3010"} {
		if x := a.cells("balance", "2026-12", account); x[3] != 0 {
			t.Errorf("capital in %s: %v", account, x)
		}
	}
}

// A loan stands at the rate of its day. When it comes back at another one, the
// difference is a result, and nothing is left on the loan.
func TestLoanBetweenCompaniesPaidBack(t *testing.T) {
	apart(t)
	a, b, customer, _ := pairIn(t, "EUR", `,"rate":1.25`)
	// The first company is a customer there already, in its own currency.
	b.add("accounts", `{"acc_name":"Fieldwork Supply Co.","acc_company":"first","acc_usr_owner_fk":1,"acc_currency":"USD"}`)
	id := a.add("company_money", fmt.Sprintf(`{"cmt_name":"For the shop","cmt_kind":"Loan","cmt_acc_fk":%d,"cmt_amount":1000}`, customer))
	a.does("pay_to_company", "company_money", id, `"pay_date":"2026-12-10","pay_reference":"HT-1"`, 200)
	lent := a.row("payments", a.last("payments", "pay"))
	a.holds("payments", a.last("payments", "pay"), map[string]any{"pay_gain": 0, "pay_up": 0, "pay_down": 0})
	there := b.last("company_money", "cmt")
	b.holds("company_money", there, map[string]any{"cmt_currency": "EUR", "cmt_amount": 1000})
	b.does("receive_from_company", "company_money", there, `"pay_date":"2026-12-10","pay_reference":"HT-2"`, 200)
	a.add("rates", `{"rte_currency":"EUR","rte_from":"2026-12-16","rte_worth":1.5}`)
	b.does("pay_back_company", "company_money", there, `"pay_amount":400,"pay_date":"2026-12-16","pay_reference":"HT-3"`, 200)
	worth := lent["pay_home"].(float64)
	a.holds("company_money", id, map[string]any{"cmt_open": 600, "cmt_open_home": math.Round(worth*60) / 100})
	a.holds("payments", a.last("payments", "pay"), map[string]any{"pay_home": 600, "pay_gain": 600 - math.Round(worth*40)/100})
	b.does("pay_back_company", "company_money", there, `"pay_amount":600,"pay_date":"2026-12-16","pay_reference":"HT-4"`, 200)
	a.holds("company_money", id, map[string]any{"cmt_status": "Paid back", "cmt_open": 0, "cmt_open_home": 0})
	sum := 0.0
	for _, x := range a.rows("posting_lines") {
		if fmt.Sprint(x["jln_lac_fk"]) == "1160" {
			sum += x["jln_debit"].(float64) - x["jln_credit"].(float64)
		}
	}
	if math.Abs(sum) > 0.004 {
		t.Errorf("%v stays on the loan", sum)
	}
	for _, account := range []string{"1160", "2060"} {
		if x := a.cells("balance", "2026-12", account); len(x) > 0 && x[3] != 0 {
			t.Errorf("account %s together: %v", account, x)
		}
	}
}

// A part can come back before the other side booked the loan. It waits there,
// and is taken in once the loan is booked.
func TestLoanBetweenCompaniesPaidBackEarly(t *testing.T) {
	apart(t)
	a, b, customer, _ := pairIn(t, "EUR", `,"rate":1.25`)
	id := a.add("company_money", fmt.Sprintf(`{"cmt_name":"For the shop","cmt_kind":"Loan","cmt_acc_fk":%d,"cmt_amount":1000}`, customer))
	// What the bank took off counts, not the rate of the day.
	a.does("pay_to_company", "company_money", id, `"pay_date":"2026-12-10","pay_reference":"HT-1","pay_got":1260`, 200)
	a.holds("payments", a.last("payments", "pay"), map[string]any{"pay_home": 1260, "pay_gain": 0})
	a.holds("company_money", id, map[string]any{"cmt_open": 1000, "cmt_open_home": 1260})
	there := b.last("company_money", "cmt")
	a.does("get_back_company", "company_money", id, `"pay_amount":400,"pay_date":"2026-12-12","pay_reference":"HT-2"`, 200)
	b.holds("company_money", there, map[string]any{"cmt_status": "Draft", "cmt_open": 0})
	b.does("receive_from_company", "company_money", there, `"pay_amount":990,"pay_date":"2026-12-10","pay_reference":"HT-1"`, 422)
	b.does("receive_from_company", "company_money", there, `"pay_date":"2026-12-10","pay_reference":"HT-1"`, 200)
	b.does("take_dealing", "dealings", b.last("dealings", "dea"), "", 200)
	b.holds("company_money", there, map[string]any{"cmt_status": "Booked", "cmt_open": 600})
	a.holds("company_money", id, map[string]any{"cmt_status": "Booked", "cmt_open": 600})
}
