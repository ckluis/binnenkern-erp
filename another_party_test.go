package erp_test

import (
	"fmt"
	"strings"
	"testing"
)

type document struct{ route, prefix, link, lines string }

var partyDocuments = []document{
	{"quotes", "quo", "quo_acc_fk", `"quote_lines":[{"qul_prd_fk":3,"qul_name":"W","qul_quantity":1,"qul_price":300}]`},
	{"orders", "sor", "sor_acc_fk", `"order_lines":[{"sol_prd_fk":3,"sol_name":"W","sol_quantity":1,"sol_price":300}]`},
	{"invoices", "inv", "inv_acc_fk", `"invoice_lines":[{"ivl_prd_fk":3,"ivl_name":"W","ivl_quantity":1,"ivl_price":300}]`},
	{"recurring_invoices", "rin", "rin_acc_fk", `"rin_every":"Month","rin_next":"2027-01-21","recurring_invoice_lines":[{"rnl_prd_fk":3,"rnl_name":"W","rnl_quantity":1,"rnl_price":300}]`},
	{"purchases", "pur", "pur_sup_fk", `"purchase_lines":[{"pul_prd_fk":3,"pul_name":"W","pul_quantity":1,"pul_price":300}]`},
	{"bills", "bil", "bil_sup_fk", `"bil_reference":"Q-%","bill_lines":[{"bll_name":"W","bll_quantity":1,"bll_price":300,"bll_lac_fk":6000}]`},
	{"recurring_bills", "rbl", "rbl_sup_fk", `"rbl_every":"Month","rbl_next":"2027-01-21","recurring_bill_lines":[{"rbn_name":"W","rbn_quantity":1,"rbn_price":300,"rbn_lac_fk":6000}]`},
}

func (d document) of(party int, more string) string {
	return fmt.Sprintf(`{"%s_name":"W","%s":%d%s,%s}`, d.prefix, d.link, party, more, strings.ReplaceAll(d.lines, "%", fmt.Sprint(party, len(more))))
}

// parties gives two customers and two suppliers. The first of each has a tax,
// terms and an address of its own, and the second has nothing.
func (a *suite) parties() func(d document) (int, int) {
	a.do("PATCH", "/api/products/3", fmt.Sprintf(`{"prd_version":%s,"prd_txc_sell_fk":2,"prd_txc_buy_fk":2}`, a.version("products", 3, "prd")), 200)
	c := a.add("accounts", `{"acc_name":"First","acc_usr_owner_fk":1,"acc_txc_own_fk":3,"acc_ter_usual_fk":2,"acc_prl_own_fk":2,"acc_address":"Street 1"}`)
	d := a.add("accounts", `{"acc_name":"Second","acc_usr_owner_fk":1}`)
	s := a.add("suppliers", `{"sup_name":"First","sup_category":"Services","sup_txc_own_fk":3,"sup_ter_usual_fk":2,"sup_address":"Street 2"}`)
	u := a.add("suppliers", `{"sup_name":"Second","sup_category":"Services"}`)
	return func(x document) (int, int) {
		if strings.HasSuffix(x.link, "_sup_fk") {
			return s, u
		}
		return c, d
	}
}

func (a *suite) give(d document, id int, what string) {
	a.t.Helper()
	a.do("PATCH", fmt.Sprintf("/api/%s/%d", d.route, id), fmt.Sprintf(`{"%s_version":%s,%s}`, d.prefix, a.version(d.route, id, d.prefix), what), 200)
}

// A document that is given to another customer or supplier gets what it would
// have had from the start.
func TestAnotherPartyGivesNothing(t *testing.T) {
	a, as := trade(t)
	as("admin")
	both := a.parties()
	for _, d := range partyDocuments {
		first, second := both(d)
		moved, changed, direct := a.add(d.route, d.of(first, "")), a.add(d.route, d.of(first, " ")), a.add(d.route, d.of(second, ""))
		a.give(d, moved, fmt.Sprintf(`"%s":%d`, d.link, second))
		// The form sends the fields that it emptied.
		a.give(d, changed, fmt.Sprintf(`"%s":%d,"%s_txc_fk":null`, d.link, second, d.prefix))
		want := a.row(d.route, direct)
		for _, id := range []int{moved, changed} {
			got := a.row(d.route, id)
			for _, name := range []string{"txc_fk", "ter_fk", "prl_fk", "address", "tax"} {
				if k := d.prefix + "_" + name; got[k] != want[k] {
					t.Errorf("%s of %s is %v after another party, and %v from the start", k, d.route, got[k], want[k])
				}
			}
		}
	}
}

// What a person entered stays with another customer that gives nothing.
func TestAnotherPartyKeepsTyped(t *testing.T) {
	a, as := trade(t)
	as("admin")
	both := a.parties()
	for _, d := range partyDocuments {
		first, second := both(d)
		id := a.add(d.route, d.of(first, fmt.Sprintf(`,"%s_txc_fk":2,"%s_ter_fk":3`, d.prefix, d.prefix)))
		a.give(d, id, fmt.Sprintf(`"%s":%d`, d.link, second))
		a.holds(d.route, id, map[string]any{d.prefix + "_txc_fk": 2, d.prefix + "_ter_fk": 3})
		// What the caller sends along counts, also when the first one had it.
		id = a.add(d.route, d.of(first, "  "))
		a.give(d, id, fmt.Sprintf(`"%s":%d,"%s_txc_fk":3`, d.link, second, d.prefix))
		a.holds(d.route, id, map[string]any{d.prefix + "_txc_fk": 3})
	}
}

// The first customer got another tax after the draft copied the old one.
func TestAnotherPartyAfterChange(t *testing.T) {
	a, as := trade(t)
	as("admin")
	first, second := a.parties()(partyDocuments[2])
	d := partyDocuments[2]
	id := a.add(d.route, d.of(first, ""))
	a.do("PATCH", fmt.Sprintf("/api/accounts/%d", first), fmt.Sprintf(`{"acc_version":%s,"acc_txc_own_fk":1}`, a.version("accounts", first, "acc")), 200)
	a.give(d, id, fmt.Sprintf(`"inv_acc_fk":%d`, second))
	a.holds(d.route, id, map[string]any{"inv_txc_fk": nil, "inv_tax": 24.75})
}
