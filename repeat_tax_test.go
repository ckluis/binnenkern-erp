package erp_test

import (
	"fmt"
	"testing"
)

// The tax of a customer or supplier changes. What is billed from then on has the
// new one, also when it is repeated or comes from a subscription, and a tax that
// somebody chose for a subscription stays.
func TestTaxChangedSince(t *testing.T) {
	a, as := trade(t)
	as("admin")
	const taxed, exempt = 2, 3
	patch := func(route string, id int, prefix, what string) {
		t.Helper()
		a.do("PATCH", fmt.Sprintf("/api/%s/%d", route, id), fmt.Sprintf(`{"%s_version":%s,%s}`, prefix, a.version(route, id, prefix), what), 200)
	}
	line := func(route, prefix, lines, field string) any {
		return a.row(route, a.last(route, prefix))[lines].([]any)[0].(map[string]any)[field]
	}
	wants := func(what string, got any, want int) {
		t.Helper()
		if got != float64(want) {
			t.Errorf("%s has tax code %v, not %d", what, got, want)
		}
	}

	c := a.add("accounts", fmt.Sprintf(`{"acc_name":"Alpha","acc_usr_owner_fk":1,"acc_txc_own_fk":%d}`, exempt))
	inv := a.add("invoices", fmt.Sprintf(`{"inv_name":"W","inv_acc_fk":%d,"invoice_lines":[{"ivl_prd_fk":3,"ivl_name":"W","ivl_quantity":1,"ivl_price":300}]}`, c))
	a.does("post_invoice", "invoices", inv, "", 200)
	start := func() int {
		a.does("recur_invoice", "invoices", inv, `"rin_every":"Month","rin_next":"2026-12-23","rin_auto":false`, 200)
		return a.last("recurring_invoices", "rin")
	}
	running, ended, chosen := start(), start(), start()
	a.does("end_invoices", "recurring_invoices", ended, "", 200)
	patch("recurring_invoices", chosen, "rin", `"rin_txc_fk":1`)
	wants("a subscription with a tax of its own", line("recurring_invoices", "rin", "recurring_invoice_lines", "rnl_txc_fk"), 1)
	patch("accounts", c, "acc", fmt.Sprintf(`"acc_txc_own_fk":%d`, taxed))

	a.holds("recurring_invoices", running, map[string]any{"rin_txc_fk": taxed})
	a.holds("recurring_invoices", ended, map[string]any{"rin_txc_fk": exempt})
	a.holds("recurring_invoices", chosen, map[string]any{"rin_txc_fk": 1})
	a.does("make_invoice", "recurring_invoices", running, "", 200)
	wants("the invoice of a running subscription", line("invoices", "inv", "invoice_lines", "ivl_txc_fk"), taxed)
	a.does("make_invoice", "recurring_invoices", chosen, "", 200)
	wants("the invoice of a subscription with its own tax", line("invoices", "inv", "invoice_lines", "ivl_txc_fk"), 1)
	a.does("repeat_invoice", "invoices", inv, "", 200)
	wants("the repeated invoice", line("invoices", "inv", "invoice_lines", "ivl_txc_fk"), taxed)
	has(t, a.get(fmt.Sprintf("/activity?resource=invoices&id=%d", a.last("invoices", "inv"))), `"label":"Tax"`, "Exempt", "8.25% sales tax")
	start()
	wants("a subscription from an old invoice", line("recurring_invoices", "rin", "recurring_invoice_lines", "rnl_txc_fk"), taxed)
	a.holds("invoices", inv, map[string]any{"inv_txc_fk": exempt, "inv_tax": 0})

	// Nothing says what the tax of a line without a product is, for a customer
	// without one. What somebody entered stays.
	d := a.add("accounts", `{"acc_name":"Beta","acc_usr_owner_fk":1}`)
	own := a.add("invoices", fmt.Sprintf(`{"inv_name":"W","inv_acc_fk":%d,"invoice_lines":[{"ivl_name":"W","ivl_quantity":1,"ivl_price":300,"ivl_txc_fk":%d}]}`, d, taxed))
	a.does("post_invoice", "invoices", own, "", 200)
	a.does("repeat_invoice", "invoices", own, "", 200)
	wants("a line with only its own tax", line("invoices", "inv", "invoice_lines", "ivl_txc_fk"), taxed)

	s := a.add("suppliers", fmt.Sprintf(`{"sup_name":"Sigma","sup_category":"Services","sup_txc_own_fk":%d}`, exempt))
	b := a.add("bills", fmt.Sprintf(`{"bil_name":"W","bil_sup_fk":%d,"bil_reference":"S-1","bill_lines":[{"bll_name":"W","bll_quantity":1,"bll_price":300,"bll_lac_fk":6000}]}`, s))
	a.does("post_bill", "bills", b, "", 200)
	a.does("recur_bill", "bills", b, `"rbl_every":"Month","rbl_next":"2026-12-23","rbl_auto":false`, 200)
	bills := a.last("recurring_bills", "rbl")
	patch("suppliers", s, "sup", fmt.Sprintf(`"sup_txc_own_fk":%d`, taxed))
	a.does("repeat_bill", "bills", b, "", 200)
	wants("the repeated bill", line("bills", "bil", "bill_lines", "bll_txc_fk"), taxed)
	a.does("make_bill", "recurring_bills", bills, "", 200)
	wants("the bill of a running agreement", line("bills", "bil", "bill_lines", "bll_txc_fk"), taxed)
}

// The tax of a product changes as well.
func TestProductTaxChangedSince(t *testing.T) {
	a, as := trade(t)
	as("admin")
	c := a.add("accounts", `{"acc_name":"Alpha","acc_usr_owner_fk":1}`)
	inv := a.add("invoices", fmt.Sprintf(`{"inv_name":"W","inv_acc_fk":%d,"invoice_lines":[{"ivl_prd_fk":3,"ivl_name":"W","ivl_quantity":1,"ivl_price":300}]}`, c))
	a.does("post_invoice", "invoices", inv, "", 200)
	a.does("recur_invoice", "invoices", inv, `"rin_every":"Month","rin_next":"2026-12-23","rin_auto":false`, 200)
	rin := a.last("recurring_invoices", "rin")
	was := a.row("products", 3)["prd_txc_sell_fk"]
	next := 3.0
	if was == next {
		next = 2
	}
	a.do("PATCH", "/api/products/3", fmt.Sprintf(`{"prd_version":%s,"prd_txc_sell_fk":%v}`, a.version("products", 3, "prd"), next), 200)
	for _, act := range []func(){
		func() { a.does("make_invoice", "recurring_invoices", rin, "", 200) },
		func() { a.does("repeat_invoice", "invoices", inv, "", 200) },
	} {
		act()
		if x := a.row("invoices", a.last("invoices", "inv"))["invoice_lines"].([]any)[0].(map[string]any); x["ivl_txc_fk"] != next {
			t.Error("was", was, "got", x["ivl_txc_fk"], "wanted", next)
		}
	}
}

// The tax changes while two customers are one, and a subscription moves along.
// Taken back, it may not keep the tax of the two together.
func TestTaxMovedAlongWhileMerged(t *testing.T) {
	a, as := trade(t)
	as("admin")
	add := func(name string) int {
		return a.add("accounts", fmt.Sprintf(`{"acc_name":%q,"acc_usr_owner_fk":1,"acc_txc_own_fk":3}`, name))
	}
	A, B := add("Alpha"), add("Beta")
	inv := a.add("invoices", fmt.Sprintf(`{"inv_name":"W","inv_acc_fk":%d,"invoice_lines":[{"ivl_prd_fk":3,"ivl_name":"W","ivl_quantity":1,"ivl_price":300}]}`, B))
	a.does("post_invoice", "invoices", inv, "", 200)
	a.does("recur_invoice", "invoices", inv, `"rin_every":"Month","rin_next":"2026-12-23","rin_auto":false`, 200)
	rin := a.last("recurring_invoices", "rin")
	a.joinTwo("accounts", "acc", A, B)
	a.partTwo("accounts", "acc", A, B, 200)
	a.joinTwo("accounts", "acc", A, B)
	a.do("PATCH", fmt.Sprintf("/api/accounts/%d", A), fmt.Sprintf(`{"acc_version":%s,"acc_txc_own_fk":2}`, a.version("accounts", A, "acc")), 200)
	a.holds("recurring_invoices", rin, map[string]any{"rin_txc_fk": 2})
	has(t, a.partTwo("accounts", "acc", A, B, 422), fmt.Sprintf("RIN-%d belongs to ACC-%d and has another", rin, B))
	a.do("PATCH", fmt.Sprintf("/api/recurring_invoices/%d", rin), fmt.Sprintf(`{"rin_version":%s,"rin_txc_fk":3}`, a.version("recurring_invoices", rin, "rin")), 200)
	a.partTwo("accounts", "acc", A, B, 200)
	a.holds("recurring_invoices", rin, map[string]any{"rin_acc_fk": B, "rin_txc_fk": 3})
}

// A tax that somebody chose on a document stays when it is repeated, and the
// history says that it is not the usual one.
func TestChosenTaxStays(t *testing.T) {
	a, as := trade(t)
	as("admin")
	const taxed, exempt = 2, 3
	for _, one := range []struct {
		what, customer, head, line string
		tax                        float64
	}{
		{"exempt line, taxed customer", fmt.Sprintf(`,"acc_txc_own_fk":%d`, taxed), "", fmt.Sprintf(`,"ivl_txc_fk":%d`, exempt), 0},
		{"taxed line, customer without a code", "", "", fmt.Sprintf(`,"ivl_txc_fk":%d`, taxed), 24.75},
		{"exempt head, taxed customer", fmt.Sprintf(`,"acc_txc_own_fk":%d`, taxed), fmt.Sprintf(`,"inv_txc_fk":%d`, exempt), "", 0},
	} {
		c := a.add("accounts", fmt.Sprintf(`{"acc_name":%q,"acc_usr_owner_fk":1%s}`, one.what, one.customer))
		inv := a.add("invoices", fmt.Sprintf(`{"inv_name":"W","inv_acc_fk":%d%s,"invoice_lines":[{"ivl_prd_fk":3,"ivl_name":"W","ivl_quantity":1,"ivl_price":300%s}]}`, c, one.head, one.line))
		a.does("post_invoice", "invoices", inv, "", 200)
		a.does("repeat_invoice", "invoices", inv, "", 200)
		n := a.last("invoices", "inv")
		if got := a.row("invoices", n)["inv_tax"]; got != one.tax {
			t.Error(one.what, "repeated with tax", got)
		}
		has(t, a.get(fmt.Sprintf("/activity?resource=invoices&id=%d", n)), `"label":"Tax"`)
		a.does("recur_invoice", "invoices", inv, `"rin_every":"Month","rin_next":"2026-12-21","rin_auto":true`, 200)
		a.does("make_invoice", "recurring_invoices", a.last("recurring_invoices", "rin"), "", 200)
		if got := a.row("invoices", a.last("invoices", "inv"))["inv_tax"]; got != one.tax {
			t.Error(one.what, "in a subscription has tax", got)
		}
	}
	s := a.add("suppliers", fmt.Sprintf(`{"sup_name":"Sigma","sup_category":"Services","sup_txc_own_fk":%d}`, taxed))
	b := a.add("bills", fmt.Sprintf(`{"bil_name":"W","bil_sup_fk":%d,"bil_reference":"S-1","bill_lines":[{"bll_name":"W","bll_quantity":1,"bll_price":300,"bll_lac_fk":6000,"bll_txc_fk":%d}]}`, s, exempt))
	a.does("post_bill", "bills", b, "", 200)
	a.does("repeat_bill", "bills", b, "", 200)
	a.holds("bills", a.last("bills", "bil"), map[string]any{"bil_tax": 0})
}

// A customer became part of another one with another tax. Its old invoice is
// repeated with the tax of the two together.
func TestTaxOfMergedCustomer(t *testing.T) {
	a, as := trade(t)
	as("admin")
	add := func(name string, code int) int {
		return a.add("accounts", fmt.Sprintf(`{"acc_name":%q,"acc_usr_owner_fk":1,"acc_txc_own_fk":%d}`, name, code))
	}
	A, B := add("Alpha", 2), add("Beta", 3)
	inv := a.add("invoices", fmt.Sprintf(`{"inv_name":"W","inv_acc_fk":%d,"invoice_lines":[{"ivl_prd_fk":3,"ivl_name":"W","ivl_quantity":1,"ivl_price":300}]}`, B))
	a.does("post_invoice", "invoices", inv, "", 200)
	a.joinTwo("accounts", "acc", A, B)
	a.does("repeat_invoice", "invoices", inv, "", 200)
	a.holds("invoices", a.last("invoices", "inv"), map[string]any{"inv_tax": 24.75})
	a.does("recur_invoice", "invoices", inv, `"rin_every":"Month","rin_next":"2026-12-21","rin_auto":true`, 200)
	a.does("make_invoice", "recurring_invoices", a.last("recurring_invoices", "rin"), "", 200)
	a.holds("invoices", a.last("invoices", "inv"), map[string]any{"inv_tax": 24.75})
}

// Somebody chooses a tax for one invoice that the customer had long before.
func TestChosenFormerTaxStays(t *testing.T) {
	a, as := trade(t)
	as("admin")
	c := a.add("accounts", `{"acc_name":"Alpha","acc_usr_owner_fk":1,"acc_txc_own_fk":3}`)
	a.do("PATCH", fmt.Sprintf("/api/accounts/%d", c), fmt.Sprintf(`{"acc_version":%s,"acc_txc_own_fk":2}`, a.version("accounts", c, "acc")), 200)
	inv := a.add("invoices", fmt.Sprintf(`{"inv_name":"W","inv_acc_fk":%d,"inv_txc_fk":3,"invoice_lines":[{"ivl_prd_fk":3,"ivl_name":"W","ivl_quantity":1,"ivl_price":300}]}`, c))
	a.does("post_invoice", "invoices", inv, "", 200)
	a.does("repeat_invoice", "invoices", inv, "", 200)
	a.holds("invoices", a.last("invoices", "inv"), map[string]any{"inv_tax": 0})
}

// A tax chosen on an invoice of the customer that stayed is no copy because the
// one that went away had it. What the customer that stayed had itself until the
// merge is one.
func TestChosenTaxAfterMerge(t *testing.T) {
	a, as := trade(t)
	as("admin")
	add := func(name, more string) int {
		return a.add("accounts", fmt.Sprintf(`{"acc_name":%q,"acc_usr_owner_fk":1%s}`, name, more))
	}
	bill := func(c int, more string) int {
		inv := a.add("invoices", fmt.Sprintf(`{"inv_name":"W","inv_acc_fk":%d%s,"invoice_lines":[{"ivl_prd_fk":3,"ivl_name":"W","ivl_quantity":1,"ivl_price":300}]}`, c, more))
		a.does("post_invoice", "invoices", inv, "", 200)
		return inv
	}
	again := func(what string, inv int, tax float64) {
		t.Helper()
		a.does("repeat_invoice", "invoices", inv, "", 200)
		if got := a.row("invoices", a.last("invoices", "inv"))["inv_tax"]; got != tax {
			t.Error(what, "repeated with tax", got, "and not", tax)
		}
	}
	A, B, C := add("Alpha", `,"acc_txc_own_fk":2`), add("Beta", `,"acc_txc_own_fk":2`), add("Gamma", `,"acc_txc_own_fk":3`)
	before, copied := bill(A, `,"inv_txc_fk":3`), bill(C, "")
	a.joinTwo("accounts", "acc", B, C)
	a.joinTwo("accounts", "acc", A, B)
	again("chosen before the merge", before, 0)
	again("chosen after the merge", bill(A, `,"inv_txc_fk":3`), 0)
	again("copied from the first of a chain", copied, 24.75)

	// The merge itself gives the one that stays the tax of the other.
	D, E := add("Delta", `,"acc_txc_own_fk":3`), add("Epsilon", `,"acc_txc_own_fk":2`)
	own := bill(D, "")
	a.do("POST", "/api/merges/accounts", fmt.Sprintf(`{"keep":%d,"other":%d,"keep_version":%s,"other_version":%s,"take":["acc_txc_own_fk"]}`, D, E, a.version("accounts", D, "acc"), a.version("accounts", E, "acc")), 200)
	a.holds("accounts", D, map[string]any{"acc_txc_own_fk": 2})
	again("copied before the merge changed the tax", own, 24.75)
}

// Only what the customer had when the document got its customer or its tax is a
// copy, whatever happened to the customer or the document since.
func TestTaxOfThatMoment(t *testing.T) {
	a, as := trade(t)
	as("admin")
	add := func(name string, code int) int {
		return a.add("accounts", fmt.Sprintf(`{"acc_name":%q,"acc_usr_owner_fk":1,"acc_txc_own_fk":%d}`, name, code))
	}
	change := func(route, prefix string, id int, field string, v int) {
		a.do("PATCH", fmt.Sprintf("/api/%s/%d", route, id), fmt.Sprintf(`{"%s_version":%s,%q:%d}`, prefix, a.version(route, id, prefix), field, v), 200)
	}
	draft := func(c int, more string) int {
		return a.add("invoices", fmt.Sprintf(`{"inv_name":"W","inv_acc_fk":%d%s,"invoice_lines":[{"ivl_prd_fk":3,"ivl_name":"W","ivl_quantity":1,"ivl_price":300}]}`, c, more))
	}
	again := func(what string, inv int, tax float64) {
		t.Helper()
		a.does("post_invoice", "invoices", inv, "", 200)
		a.does("repeat_invoice", "invoices", inv, "", 200)
		if got := a.row("invoices", a.last("invoices", "inv"))["inv_tax"]; got != tax {
			t.Error(what, "repeated with tax", got, "and not", tax)
		}
	}
	A := add("Alpha", 3)
	chosen, copied := draft(A, `,"inv_txc_fk":2`), draft(A, "")
	change("accounts", "acc", A, "acc_txc_own_fk", 2)
	between := draft(A, "")
	change("accounts", "acc", A, "acc_txc_own_fk", 3)
	again("chosen, and the customer had it for a while later", chosen, 24.75)
	again("copied before", copied, 0)
	again("copied in between", between, 0)

	B, C, D := add("Beta", 3), add("Gamma", 2), add("Delta", 2)
	back := draft(C, "")
	a.joinTwo("accounts", "acc", B, C)
	change("invoices", "inv", back, "inv_acc_fk", D)
	change("invoices", "inv", back, "inv_acc_fk", B)
	change("accounts", "acc", B, "acc_txc_own_fk", 2)
	again("given to another customer and back after a merge", back, 24.75)

	E, F, G := add("Epsilon", 2), add("Zeta", 2), add("Eta", 3)
	moved := draft(F, "")
	a.joinTwo("accounts", "acc", E, F)
	change("invoices", "inv", moved, "inv_acc_fk", G)
	a.joinTwo("accounts", "acc", E, G)
	again("given to a customer that was merged as well", moved, 24.75)
}
