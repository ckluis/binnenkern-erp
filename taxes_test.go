package erp_test

import (
	"fmt"
	"testing"
)

// taxOf adds up what one tax code has on an account: the amount and the tax,
// debit less credit.
func (a *suite) taxOf(code, account int, declared bool) (net, tax float64) {
	a.t.Helper()
	for _, l := range a.list("posting_lines") {
		if l["jln_txc_fk"] == float64(code) && l["jln_lac_fk"] == float64(account) && l["jln_declared"] == declared {
			net += l["jln_net"].(float64)
			tax += l["jln_change"].(float64)
		}
	}
	return net, tax
}

// One line can have several taxes. Each has its own amount in the ledger and on
// the return, to the cent, and credits take the same part back.
func TestCombinedTax(t *testing.T) {
	apart(t)
	a := easy(t)
	a.token = "finance"
	is := func(code, account int, net, tax float64) {
		t.Helper()
		if n, x := a.taxOf(code, account, false); !near(n, net) || !near(x, tax) {
			t.Fatalf("code %d on %d has %.2f with %.2f of tax, wanted %.2f with %.2f", code, account, n, x, net, tax)
		}
	}
	state := a.add("tax_codes", `{"txc_name":"State tax","txc_rate":6.25}`)
	city := a.add("tax_codes", `{"txc_name":"City tax","txc_rate":1}`)
	transit := a.add("tax_codes", `{"txc_name":"Transit tax","txc_rate":1}`)
	parts := fmt.Sprintf(`"tax_parts":[{"txp_txc_part_fk":%d},{"txp_txc_part_fk":%d},{"txp_txc_part_fk":%d}]`, state, city, transit)
	town := a.add("tax_codes", `{"txc_name":"Town",`+parts+`}`)
	a.holds("tax_codes", town, map[string]any{"txc_rate": 8.25})
	// A part has a rate of its own, and no parts.
	a.do("POST", "/api/tax_codes", fmt.Sprintf(`{"txc_name":"Deep","tax_parts":[{"txp_txc_part_fk":%d}]}`, town), 422)
	a.do("POST", "/api/tax_codes", `{"txc_name":"Nothing","tax_parts":[{"txp_txc_part_fk":1}]}`, 422)
	has(t, a.get(fmt.Sprintf("/tax_codes/%d", town)), "8.25%: State tax + City tax + Transit tax", "Made up of")

	inv := a.add("invoices", fmt.Sprintf(`{"inv_name":"Training","inv_acc_fk":1,"invoice_lines":[{"ivl_name":"Day","ivl_quantity":2,"ivl_price":61.21,"ivl_lac_fk":4000,"ivl_txc_fk":%d},{"ivl_name":"Book","ivl_quantity":1,"ivl_price":100,"ivl_lac_fk":4000,"ivl_txc_fk":%d}]}`, town, state))
	a.does("post_invoice", "invoices", inv, "", 200)
	a.holds("invoices", inv, map[string]any{"inv_tax": 16.35})
	is(town, 2200, 0, 0)
	is(state, 2200, 222.42, -13.9)
	is(city, 2200, 122.42, -1.23)
	is(transit, 2200, 122.42, -1.22)
	a.taxAgrees()
	a.balancesAgree()

	a.does("credit_invoice", "invoices", inv, fmt.Sprintf(`"crd_date":"2026-12-21","crd_reason":"One day less","credit_lines":[{"crl_ivl_fk":%d,"crl_quantity":1,"crl_returned":0}]`, a.last("invoice_lines", "ivl")-1), 200)
	is(state, 2200, 222.42-61.21, -13.9+3.83)
	is(city, 2200, 61.21, -1.23+.61)
	is(transit, 2200, 61.21, -1.22+.61)
	a.balancesAgree()
	a.does("undo_credit", "credits", a.last("credits", "crd"), "", 200)
	is(state, 2200, 222.42, -13.9)
	is(city, 2200, 122.42, -1.23)
	is(transit, 2200, 122.42, -1.22)
	a.balancesAgree()
	a.taxAgrees()

	// A purchase divides what is claimed back in the same way.
	a.token = "admin"
	supplier := a.add("suppliers", `{"sup_name":"Print shop","sup_category":"Services","sup_city":"Austin","sup_reclaim":true}`)
	a.token = "finance"
	bill := a.add("bills", fmt.Sprintf(`{"bil_name":"Flyers","bil_sup_fk":%d,"bil_date":"2026-12-20","bill_lines":[{"bll_name":"Flyers","bll_quantity":1,"bll_price":100,"bll_lac_fk":6200,"bll_txc_fk":%d}]}`, supplier, town))
	a.does("post_bill", "bills", bill, "", 200)
	is(state, 1300, 100, 6.25)
	is(city, 1300, 100, 1)
	is(transit, 1300, 100, 1)
	a.does("void_bill", "bills", bill, "", 200)
	is(state, 1300, 0, 0)
	a.balancesAgree()
	a.payablesAgree()
	a.taxAgrees()

	ret := a.add("tax_returns", `{"txr_name":"December","txr_until":"2026-12-31"}`)
	has(t, a.get(fmt.Sprintf("/tax_returns/%d", ret)), "State tax", "City tax", "Transit tax")
	without(t, a.get(fmt.Sprintf("/tax_returns/%d", ret)), "Purchases where you declare the tax", "Town")
}

// A supplier abroad charges no tax. We declare it, and claim it back when we may.
func TestDeclaredTax(t *testing.T) {
	apart(t)
	a := easy(t)
	code := a.add("tax_codes", `{"txc_name":"From abroad 21%","txc_due":21}`)
	is := func(claimed, taken float64) {
		t.Helper()
		net, tax := a.taxOf(code, 2200, true)
		back, reclaimed := a.taxOf(code, 1300, false)
		if !near(net, claimed) || !near(tax, -claimed*.21) || !near(back, taken) || !near(reclaimed, taken*.21) {
			t.Fatalf("declared %.2f with %.2f and claimed back %.2f with %.2f, wanted %.2f and %.2f", net, tax, back, reclaimed, claimed, taken)
		}
		a.taxAgrees()
		a.payablesAgree()
		a.balancesAgree()
	}
	supplier := a.add("suppliers", fmt.Sprintf(`{"sup_name":"Werk Nord","sup_category":"Parts","sup_city":"Kiel","sup_reclaim":true,"sup_txc_own_fk":%d}`, code))

	// The code comes from the supplier, and the bill is what the supplier asks.
	a.token = "finance"
	advice := a.account(6100)
	bill := a.add("bills", fmt.Sprintf(`{"bil_name":"Advice","bil_sup_fk":%d,"bil_date":"2026-12-20","bill_lines":[{"bll_name":"Advice","bll_quantity":1,"bll_price":100,"bll_lac_fk":6100}]}`, supplier))
	a.holds("bills", bill, map[string]any{"bil_amount": 100, "bil_tax": 0, "bil_due_tax": 21})
	has(t, a.get(fmt.Sprintf("/bills/%d", bill)), "Tax you declare", "$21.00")
	a.does("post_bill", "bills", bill, "", 200)
	a.moved(6100, advice, 100)
	is(100, 100)
	a.does("void_bill", "bills", bill, "", 200)
	a.moved(6100, advice, 0)
	is(0, 0)

	// Goods: received, partly sent back, and billed for more than was agreed.
	stock := a.account(1200)
	a.token = "buyer"
	pur := a.add("purchases", fmt.Sprintf(`{"pur_name":"Racks","pur_sup_fk":%d,"purchase_lines":[{"pul_prd_fk":8,"pul_quantity":4,"pul_price":50}]}`, supplier))
	a.token = "admin"
	a.does("approve_purchase", "purchases", pur, "", 200)
	a.does("receive_purchase", "purchases", pur, `"rcp_date":"2026-12-21"`, 200)
	a.moved(1200, stock, 200)
	is(200, 200)
	a.does("return_receipt", "receipts", a.last("receipts", "rcp"), fmt.Sprintf(`"ret_date":"2026-12-21","ret_reason":"Broken","return_lines":[{"rtl_rcl_fk":%d,"rtl_quantity":1,"rtl_returned":1}]`, a.last("receipt_lines", "rcl")), 200)
	is(150, 150)
	a.does("undo_return", "returns", a.last("returns", "ret"), "", 200)
	is(200, 200)
	a.moved(1200, stock, 200)
	a.does("return_receipt", "receipts", a.last("receipts", "rcp"), fmt.Sprintf(`"ret_date":"2026-12-21","ret_reason":"Broken","return_lines":[{"rtl_rcl_fk":%d,"rtl_quantity":1,"rtl_returned":1}]`, a.last("receipt_lines", "rcl")), 200)
	is(150, 150)
	last := a.last("bills", "bil")
	a.does("enter_bill", "bills", last, `"bil_reference":"WN-1","bil_told":220,"bil_told_tax":0`, 200)
	is(170, 170)
	a.does("enter_bill", "bills", last, `"bil_reference":"WN-1","bil_told":190,"bil_told_tax":0`, 200)
	is(140, 140)

	// Without the right to claim it back, the tax is a cost.
	other := a.add("suppliers", fmt.Sprintf(`{"sup_name":"Atelier Sud","sup_category":"Services","sup_city":"Nice","sup_txc_own_fk":%d}`, code))
	advice = a.account(6100)
	bill = a.add("bills", fmt.Sprintf(`{"bil_name":"Design","bil_sup_fk":%d,"bil_date":"2026-12-20","bill_lines":[{"bll_name":"Design","bll_quantity":1,"bll_price":100,"bll_lac_fk":6100}]}`, other))
	a.does("post_bill", "bills", bill, "", 200)
	a.moved(6100, advice, 121)
	is(240, 140)

	// A customer who declares the tax pays none, and the invoice says why.
	free := a.add("tax_codes", `{"txc_name":"Sold abroad","txc_note":"Reverse charge: the customer declares the tax."}`)
	inv := a.add("invoices", fmt.Sprintf(`{"inv_name":"Training","inv_acc_fk":1,"inv_issued":"2026-12-19","invoice_lines":[{"ivl_name":"Day","ivl_quantity":1,"ivl_price":500,"ivl_lac_fk":4000,"ivl_txc_fk":%d}]}`, free))
	a.does("post_invoice", "invoices", inv, "", 200)
	has(t, a.get(fmt.Sprintf("/print/invoices/%d", inv)), "Reverse charge: the customer declares the tax.")

	ret := a.add("tax_returns", `{"txr_name":"December","txr_until":"2026-12-20"}`)
	page := fmt.Sprintf("/tax_returns/%d", ret)
	has(t, a.get(page), "Purchases where you declare the tax", "From abroad 21%", "21%", "declared by you", "Sold abroad")
	has(t, a.get("/print"+page), "Purchases where you declare the tax")
	a.does("file_return", "tax_returns", ret, `"txr_filed":"2026-12-21"`, 200)
	is(240, 140)
	has(t, a.get(page), "Purchases where you declare the tax")
	a.does("reopen_return", "tax_returns", ret, "", 200)
	is(240, 140)
	has(t, a.get(page), "Purchases where you declare the tax")
}
