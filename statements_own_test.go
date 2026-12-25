package erp_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// The cash flow statement ends with the cash that is on the balance sheet, and
// each account has one place on it.
func TestCashFlow(t *testing.T) {
	apart(t)
	a := easy(t)
	a.token = "finance"
	row := func(period, name string) string {
		t.Helper()
		page := a.get("/cash_flow?period=" + period)
		m := regexp.MustCompile(`(?s)<td[^>]*>(?:<a[^>]*>)?` + regexp.QuoteMeta(name) + `(?:</a>)?</td>\s*<td class="num">(?:<span class="nil">)?([^<]*)<`).FindStringSubmatch(page)
		if m == nil {
			return ""
		}
		return m[1]
	}
	is := func(period string, want ...string) {
		t.Helper()
		for i := 0; i < len(want); i += 2 {
			if got := row(period, want[i]); got != want[i+1] {
				t.Fatalf("%s has %q in %s, wanted %q", want[i], got, period, want[i+1])
			}
		}
		page := a.get("/cash_flow?period=" + period)
		has(t, page, "Cash at the end agrees with the balance sheet")
	}
	for _, period := range []string{"2026-10", "2026-11", "2026-Q4", "2026", "all"} {
		is(period)
	}
	// February is empty, so what follows is all there is.
	entry := func(name string, lines ...string) {
		t.Helper()
		a.add("postings", fmt.Sprintf(`{"jrn_name":%q,"jrn_date":"2027-02-10","posting_lines":[%s]}`, name, strings.Join(lines, ",")))
	}
	dr := func(account int, n float64) string {
		return fmt.Sprintf(`{"jln_lac_fk":%d,"jln_debit":%g}`, account, n)
	}
	cr := func(account int, n float64) string {
		return fmt.Sprintf(`{"jln_lac_fk":%d,"jln_credit":%g}`, account, n)
	}
	was := row("2027-02", "Change in cash")
	if was != "–" {
		t.Fatalf("February had %s", was)
	}
	entry("Owner pays in", dr(1000, 5000), cr(3000, 5000))
	entry("Sold on account", dr(1100, 900), cr(4000, 900))
	entry("Customer pays a part", dr(1000, 400), cr(1100, 400))
	entry("Bought a machine", dr(1500, 1200), cr(1000, 1200))
	entry("Depreciation", dr(6600, 100), cr(1590, 100))
	// Sold for 700 what stood at 1,100: the loss is no cash, the price is.
	entry("Sold the machine", dr(1000, 700), dr(1590, 100), dr(4800, 400), cr(1500, 1200))
	is("2027-02", "Net income", "$400.00", "Depreciation and results on assets, which are not cash", "$500.00", "Receivables", "-$500.00", "Cash from operations", "$400.00",
		"Cash from investments", "-$500.00", "Cash from financing", "$5,000.00", "Change in cash", "$4,900.00")
	// Another place for an account.
	x := a.one("/api/ledger/1100")
	a.do("PATCH", "/api/ledger/1100", fmt.Sprintf(`{"lac_version":%v,"lac_flow":"Financing"}`, x["lac_version"]), 200)
	is("2027-02", "Cash from operations", "$900.00", "Cash from financing", "$4,500.00", "Change in cash", "$4,900.00")
	has(t, a.get("/ledger/1100?tab=edit"), "On the cash flow statement")
	a.token = "buyer"
	a.do("GET", "/cash_flow", "", 404)
}

// Finance puts the lines of a statement together, and sees what it left out.
func TestOwnStatements(t *testing.T) {
	apart(t)
	a := easy(t)
	a.token = "finance"
	page := a.get("/own_statements/1?period=2026-11")
	has(t, page, "Results with margins", "Gross margin", "November 2026", "November 2025", "Net income")
	without(t, page, "Not in this statement", "Counted more than once")
	total := regexp.MustCompile(`(?s)<td>Net income</td><td class="num">([^<]*)<`)
	mine := total.FindStringSubmatch(page)
	theirs := regexp.MustCompile(`(?s)<td>Net income</td><td class="num">([^<]*)<`).FindStringSubmatch(a.get("/income?period=2026-11"))
	if mine == nil || theirs == nil || mine[1] != theirs[1] {
		t.Fatalf("net income is %v here and %v there", mine, theirs)
	}
	page = a.get("/own_statements/2?period=2026-11")
	has(t, page, "Working capital", "Equity", "Nov 30")
	without(t, page, "Not in this statement")

	id := a.add("own_statements", `{"lay_name":"For the bank","lay_columns":"Each month","statement_lines":[{"lyl_kind":"Accounts","lyl_lac_fk":4000},{"lyl_kind":"One amount","lyl_name":"Sales again","lyl_lac_fk":4000},{"lyl_kind":"Result","lyl_name":"In all"}]}`)
	page = a.get(fmt.Sprintf("/own_statements/%d?period=2026-Q4", id))
	has(t, page, "October 2026", "November 2026", "December 2026", "Together", "Not in this statement", "Counted more than once: 4000 Product sales")
	has(t, a.get(fmt.Sprintf("/print/own_statements/%d?period=2026-11", id)), "For the bank", "Not in this statement")
	has(t, a.get(fmt.Sprintf("/own_statements/%d?tab=edit", id)), "Sales again", "Save changes")
	has(t, a.get("/create?resource=own_statements"), "New statement")
	has(t, a.get("/own_statements"), "For the bank")
	for _, period := range []string{"all", "2026", "2026-11-05..2026-12-04"} {
		for n := 1; n <= id; n++ {
			a.get(fmt.Sprintf("/own_statements/%d?period=%s", n, period))
			a.get(fmt.Sprintf("/print/own_statements/%d?period=%s", n, period))
		}
	}
	// A new account gets the number that puts it in its place.
	a.do("POST", "/api/ledger", `{"lac_id":6350,"lac_name":"Parking","lac_type":"Expense"}`, 200)
	a.do("POST", "/api/ledger", `{"lac_id":1000,"lac_name":"Other cash","lac_type":"Asset"}`, 422)
	has(t, a.get("/create?resource=ledger"), "Account number", "Next free number")
	a.add("postings", `{"jrn_name":"Parking","jrn_date":"2026-11-30","posting_lines":[{"jln_lac_fk":6350,"jln_debit":30},{"jln_lac_fk":1000,"jln_credit":30}]}`)
	page = a.get("/own_statements/1?period=2026-11")
	has(t, page, "Parking")
	without(t, page, "Not in this statement")
	a.token = "buyer"
	a.do("GET", "/own_statements/1", "", 404)
}
