package erp_test

import (
	"fmt"
	"testing"
)

// One entry in the books can be on the bank in several lines, such as a payment
// that arrives in two amounts. It keeps what is left until the last one.
func TestEntryOverSeveralBankLines(t *testing.T) {
	a := easy(t)
	a.token = "finance"
	line := func(day, text string, amount float64) int {
		t.Helper()
		a.do("POST", "/import/bank_lines", fmt.Sprintf(`{"name":"b.csv","text":"Date,Description,Amount\n%s,%s,%v\n","fixed":{"bkl_bnk_fk":1}}`, day, text, amount), 200)
		return a.last("bank_lines", "bkl")
	}
	entry := func() int {
		n := 0
		for _, x := range a.rows("posting_lines") {
			if id := int(x["jln_id"].(float64)); x["jln_lac_fk"] == 1000.0 && id > n {
				n = id
			}
		}
		return n
	}
	left := func(id int, want float64) {
		t.Helper()
		a.is("left", a.row("posting_lines", id)["jln_left"], want)
		a.bankAgrees()
	}
	part := func(line, entry, status int) string {
		t.Helper()
		return a.does("match_part", "bank_lines", line, fmt.Sprintf(`"bkl_jln_part_fk":%d`, entry), status)
	}

	// A deposit of 500 arrives as 200 and 300.
	a.does("collect_account", "accounts", 1, `"pay_amount":500,"pay_date":"2026-12-16","pay_reference":"TWICE-1"`, 200)
	in := entry()
	first := line("2026-12-17", "NORTHWIND PART ONE", 200)
	has(t, a.get(fmt.Sprintf("/banks/1?line=%d&do=match_line", first)), "Part of this")
	part(first, in, 200)
	left(in, 300)
	has(t, a.get("/banks/1?tab=waiting"), "$300.00", "Left of $500.00")
	has(t, a.get("/banks/1?tab=matched"), "Part of $500.00", "$300.00 left")

	// It never gets more than it has, nor the other way around, and what is
	// there in part cannot also be there as a whole.
	has(t, part(line("2026-12-17", "NORTHWIND TOO MUCH", 300.01), in, 422), "more than what is left")
	has(t, part(line("2026-12-17", "NORTHWIND BACK", -5), in, 422), "more than what is left")
	a.does("match_line", "bank_lines", line("2026-12-17", "NORTHWIND WHOLE", 500), fmt.Sprintf(`"posting_lines":[%d]`, in), 422)
	left(in, 300)

	// The last part is suggested.
	second := line("2026-12-18", "NORTHWIND PART TWO TWICE-1", 300)
	has(t, a.get(fmt.Sprintf("/api/suggestions/bank/%d", second)), `"action":"match_part"`, "The rest of an entry")
	has(t, a.get(fmt.Sprintf("/banks/1?line=%d&do=match_line", second)), "Partly on the bank", "This is the rest")
	has(t, a.get("/banks/1"), "/api/actions/match_part")
	part(second, in, 200)
	left(in, 0)
	part(line("2026-12-18", "NORTHWIND AGAIN", 1), in, 422)
	pay := a.last("payments", "pay")
	has(t, a.get(fmt.Sprintf("/payments/%d", pay)), "NORTHWIND PART ONE", "NORTHWIND PART TWO")
	has(t, a.get(fmt.Sprintf("/bank_lines/%d", first)), "Part of $500.00")

	// The paper of a day in between has the rest still waiting.
	has(t, a.get("/print/banks/1?period=2026-12"), "Bank reconciliation")

	// Taking one part back leaves the other.
	a.does("unmatch_line", "bank_lines", first, "", 200)
	a.is("part", a.row("bank_lines", first)["bkl_jln_part_fk"], nil)
	left(in, 200)
	part(first, in, 200)
	left(in, 0)

	// A payment to a supplier leaves in two amounts.
	a.does("settle_supplier", "suppliers", 1, `"pay_amount":90,"pay_date":"2026-12-17","pay_reference":"TWICE-2"`, 200)
	out := entry()
	part(line("2026-12-18", "CEDAR ONE", -50), out, 200)
	left(out, -40)
	has(t, part(line("2026-12-18", "CEDAR TOO MUCH", -41), out, 422), "more than what is left")
	part(line("2026-12-18", "CEDAR TWO", -40), out, 200)
	left(out, 0)

	// An entry that is on the bank already, or on another account, has no parts.
	fee := line("2026-12-18", "FEE", -10)
	a.does("book_line", "bank_lines", fee, `"bkl_lac_booked_fk":6400,"bkl_booked":"2026-12-18"`, 200)
	booked := entry()
	part(line("2026-12-18", "HALF A FEE", -5), booked, 422)
	part(line("2026-12-18", "WRONG ACCOUNT", 5), booked+1, 422)
	a.bankAgrees()
	a.token = "sales"
	a.do("POST", "/api/actions/match_part", fmt.Sprintf(`{"id":%d,"version":1,"bkl_jln_part_fk":%d}`, first, in), 403)
}
