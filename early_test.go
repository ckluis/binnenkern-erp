package erp_test

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

func (a *suite) sums(route, id string, want ...any) {
	a.t.Helper()
	x := a.entry(route, id)
	for i := 0; i < len(want); i += 2 {
		a.is(route+" "+id+" "+want[i].(string), x[want[i].(string)], want[i+1])
	}
}

// Whoever pays early pays less. The discount books itself with the payment,
// takes its tax along, and leaves the books in balance.
func TestDiscountForPayingEarly(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: demo(t), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	o.InitDatabase = o.DatabaseURL != ""
	a := open(t, o)
	agree := func() {
		t.Helper()
		a.receivablesHold()
		a.payablesAgree()
		a.stockAgrees()
		has(t, a.get("/ledger"), "In balance")
	}
	agree()
	terms := a.made("terms", "ter", `{"ter_name":"2% in 10 days","ter_early":2,"ter_early_days":10,"term_lines":[{"tel_share":100,"tel_days":30}]}`)
	a.do("POST", "/api/terms", `{"ter_name":"Too much","ter_early":60,"ter_early_days":10,"term_lines":[{"tel_share":100,"tel_days":30}]}`, 422)
	high := a.made("tax_codes", "txc", `{"txc_name":"High","txc_rate":21}`)
	low := a.made("tax_codes", "txc", `{"txc_name":"Low","txc_rate":9}`)
	taxed := strings.NewReplacer(`_rate":21`, `_txc_fk":`+high, `_rate":9`, `_txc_fk":`+low)
	invoice := func(acc int, day, lines string) string {
		t.Helper()
		id := a.made("invoices", "inv", fmt.Sprintf(`{"inv_name":"Trays","inv_acc_fk":%d,"inv_issued":%q,"inv_ter_fk":%s,"invoice_lines":[%s]}`, acc, day, terms, taxed.Replace(lines)))
		a.perform("post_invoice", "invoices", id, "", 200)
		return id
	}
	const line = `{"ivl_name":"Tray","ivl_quantity":10,"ivl_price":100,"ivl_rate":21}`

	// In time, for the lower amount. That is what the payment suggests.
	first := invoice(1, "2026-12-15", line)
	a.sums("invoices", first, "inv_early_until", "2026-12-25", "inv_early", 24.2, "inv_less", 1185.8, "inv_balance", 1210.0)
	books := a.ledgers()
	a.perform("collect_invoice", "invoices", first, `,"pay_amount":1185.8,"pay_date":"2026-12-25","pay_reference":"E-1"`, 200)
	a.sums("invoices", first, "inv_status", "Paid", "inv_balance", 0.0, "inv_discounted", 24.2, "inv_balance_home", 0.0)
	a.sums("discounts", "1", "dsc_subtotal", 20.0, "dsc_tax", 4.2, "dsc_date", "2026-12-25", "dsc_share", 2.0, "dsc_status", "Posted")
	now := a.ledgers()
	a.is("given", now[4700]-books[4700], 20.0)
	a.is("tax", fmt.Sprintf("%.2f", now[2200]-books[2200]), "4.20")
	a.is("owed", fmt.Sprintf("%.2f", now[1100]-books[1100]), "-1210.00")
	agree()
	has(t, a.get("/invoices/"+first), "DSC-1", "Discount for paying early")
	has(t, a.get("/discounts/1"), "Take back")

	// Goods that come back later are worth what was paid for them.
	a.perform("credit_invoice", "invoices", first, `,"crd_date":"2026-12-28","crd_reason":"Half of it","credit_lines":[{"crl_ivl_fk":`+id2(a.most("invoice_lines", "ivl_id"))+`,"crl_quantity":5,"crl_returned":0}]`, 200)
	credit := id2(a.most("credits", "crd_id"))
	a.sums("credits", credit, "crd_subtotal", 490.0, "crd_amount", 592.9, "crd_balance", 592.9)
	has(t, a.perform("undo_discount", "discounts", "1", "", 409), "came after this discount")
	a.perform("credit_invoice", "invoices", first, `,"crd_date":"2026-12-28","crd_reason":"The rest"`, 200)
	rest := id2(a.most("credits", "crd_id"))
	a.sums("credits", rest, "crd_subtotal", 490.0, "crd_amount", 592.9)
	agree()
	a.perform("undo_credit", "credits", rest, "", 200)
	a.perform("undo_credit", "credits", credit, "", 200)
	a.perform("undo_discount", "discounts", "1", "", 200)
	a.sums("invoices", first, "inv_status", "Open", "inv_balance", 24.2, "inv_discounted", 0.0)
	a.is("given", a.ledgers()[4700], 0.0)
	agree()
	// It can be given again, and never twice.
	a.perform("give_discount", "invoices", first, `,"dsc_date":"2026-12-29"`, 200)
	a.sums("invoices", first, "inv_status", "Paid", "inv_balance", 0.0)
	a.perform("give_discount", "invoices", first, `,"dsc_date":"2026-12-29"`, 409)

	// A day late, too little, and without terms, nothing comes off.
	late := invoice(1, "2026-12-11", line)
	a.perform("collect_invoice", "invoices", late, `,"pay_amount":1185.8,"pay_date":"2026-12-22","pay_reference":"E-2"`, 200)
	a.sums("invoices", late, "inv_status", "Open", "inv_balance", 24.2)
	short := invoice(1, "2026-12-15", line)
	a.perform("collect_invoice", "invoices", short, `,"pay_amount":1185,"pay_date":"2026-12-16","pay_reference":"E-3"`, 200)
	a.sums("invoices", short, "inv_status", "Open", "inv_balance", 25.0)
	a.perform("collect_invoice", "invoices", short, `,"pay_amount":0.8,"pay_date":"2026-12-17","pay_reference":"E-4"`, 200)
	a.sums("invoices", short, "inv_status", "Paid", "inv_balance", 0.0)
	a.is("discounts", len(a.rows("discounts")), 3)
	agree()

	// Something was credited before the payment, on odd amounts.
	odd := invoice(1, "2026-12-15", `{"ivl_name":"Bolts","ivl_quantity":7,"ivl_price":3.33,"ivl_rate":21},{"ivl_name":"Nuts","ivl_quantity":3,"ivl_price":1.11,"ivl_discount":10,"ivl_rate":9}`)
	bolts := a.most("invoice_lines", "ivl_id") - 1
	a.perform("credit_invoice", "invoices", odd, fmt.Sprintf(`,"crd_date":"2026-12-16","crd_reason":"Two","credit_lines":[{"crl_ivl_fk":%v,"crl_quantity":2,"crl_returned":0}]`, bolts), 200)
	less := a.entry("invoices", odd)["inv_less"].(float64)
	a.perform("collect_invoice", "invoices", odd, fmt.Sprintf(`,"pay_amount":%.2f,"pay_date":"2026-12-17","pay_reference":"E-5"`, less), 200)
	a.sums("invoices", odd, "inv_status", "Paid", "inv_balance", 0.0)
	a.perform("credit_invoice", "invoices", odd, fmt.Sprintf(`,"crd_date":"2026-12-18","crd_reason":"One","credit_lines":[{"crl_ivl_fk":%v,"crl_quantity":1,"crl_returned":0}]`, bolts), 200)
	a.perform("credit_invoice", "invoices", odd, `,"crd_date":"2026-12-18","crd_reason":"All"`, 200)
	back := 0.0
	for _, x := range a.rows("credits") {
		if fmt.Sprint(x["crd_inv_fk"]) == odd {
			back += x["crd_balance"].(float64)
		}
	}
	a.is("money back", fmt.Sprintf("%.2f", back), fmt.Sprintf("%.2f", less))
	agree()

	// One payment for several invoices.
	one, two := invoice(2, "2026-12-15", line), invoice(2, "2026-12-15", strings.Replace(line, "100", "50", 1))
	a.perform("collect_account", "accounts", "2", fmt.Sprintf(`,"pay_amount":1778.7,"pay_date":"2026-12-20","pay_reference":"E-6","payment_lines":[{"pml_inv_paid_fk":%s,"pml_amount":1185.8},{"pml_inv_paid_fk":%s,"pml_amount":592.9}]`, one, two), 200)
	a.sums("invoices", one, "inv_status", "Paid", "inv_discounted", 24.2)
	a.sums("invoices", two, "inv_status", "Paid", "inv_discounted", 12.1)
	agree()

	// Our own bills, with tax that we reclaim.
	a.do("PATCH", "/api/suppliers/3", fmt.Sprintf(`{"sup_version":%v,"sup_reclaim":true}`, a.entry("suppliers", "3")["sup_version"]), 200)
	bill := func(day string) string {
		t.Helper()
		id := a.made("bills", "bil", taxed.Replace(fmt.Sprintf(`{"bil_name":"Hosting","bil_sup_fk":3,"bil_date":%q,"bil_ter_fk":%s,"bill_lines":[{"bll_name":"Hosting","bll_quantity":1,"bll_price":500,"bll_rate":21}]}`, day, terms)))
		a.perform("post_bill", "bills", id, "", 200)
		return id
	}
	books = a.ledgers()
	ours := bill("2026-12-15")
	a.sums("bills", ours, "bil_early", 12.1, "bil_less", 592.9)
	a.perform("settle_bill", "bills", ours, `,"pay_amount":592.9,"pay_date":"2026-12-24","pay_reference":"B-1"`, 200)
	a.sums("bills", ours, "bil_status", "Paid", "bil_discounted", 12.1, "bil_balance", 0.0)
	now = a.ledgers()
	a.is("received", now[5500]-books[5500], -10.0)
	a.is("reclaimed", fmt.Sprintf("%.2f", now[1300]-books[1300]), "102.90")
	agree()
	taken := id2(a.most("discounts", "dsc_id"))
	a.perform("undo_discount", "discounts", taken, "", 200)
	a.sums("bills", ours, "bil_status", "Open", "bil_balance", 12.1)
	agree()
	a.perform("take_discount", "bills", ours, `,"dsc_date":"2026-12-30"`, 200)
	both := []string{bill("2026-12-15"), bill("2026-12-15")}
	a.perform("settle_supplier", "suppliers", "3", fmt.Sprintf(`,"pay_amount":1185.8,"pay_date":"2026-12-20","pay_reference":"B-2","payment_lines":[{"pml_bil_paid_fk":%s,"pml_amount":592.9},{"pml_bil_paid_fk":%s,"pml_amount":592.9}]`, both[0], both[1]), 200)
	for _, id := range both {
		a.sums("bills", id, "bil_status", "Paid", "bil_discounted", 12.1)
	}
	agree()

	// The statement and the page of the customer add up.
	has(t, a.get("/api/statements/receivable/2"), "Discount for paying early")
	has(t, a.get("/api/statements/payable/3"), "Discount for paying early")
}

func (a *suite) most(route, key string) float64 {
	a.t.Helper()
	most := 0.0
	for _, x := range a.rows(route) {
		most = max(most, x[key].(float64))
	}
	return most
}

// Goods that go back to the supplier, tax that we declare ourselves, another
// currency and a bank line all count with the discount.
func TestDiscountForPayingEarlyElsewhere(t *testing.T) {
	apart(t)
	a := easy(t)
	agree := func(what string) {
		t.Helper()
		t.Log(what)
		a.receivablesHold()
		a.payablesAgree()
		a.stockAgrees()
		has(t, a.get("/ledger"), "In balance")
	}
	terms := a.made("terms", "ter", `{"ter_name":"3% in 8 days","ter_early":3,"ter_early_days":8,"term_lines":[{"tel_share":100,"tel_days":30}]}`)
	abroad := a.made("tax_codes", "txc", `{"txc_name":"From abroad 21%","txc_due":21}`)
	high := a.made("tax_codes", "txc", `{"txc_name":"High","txc_rate":21}`)

	// Goods from an order, paid early and then sent back in two parts.
	for _, code := range []string{high, abroad} {
		books := a.ledgers()
		order := a.made("purchases", "pur", fmt.Sprintf(`{"pur_name":"Tablets","pur_sup_fk":3,"pur_ter_fk":%s,"pur_reclaim":true,"purchase_lines":[{"pul_prd_fk":1,"pul_name":"Tablet","pul_quantity":7,"pul_price":13.37,"pul_txc_fk":%s}]}`, terms, code))
		was := a.token
		a.token = "finance"
		a.perform("approve_purchase", "purchases", order, "", 200)
		a.token = was
		a.perform("receive_purchase", "purchases", order, `,"rcp_date":"2026-12-20"`, 200)
		receipt, bill := id2(a.most("receipts", "rcp_id")), id2(a.most("bills", "bil_id"))
		less := a.entry("bills", bill)["bil_less"].(float64)
		a.perform("settle_bill", "bills", bill, fmt.Sprintf(`,"pay_amount":%.2f,"pay_date":"2026-12-21","pay_reference":"G-%s"`, less, bill), 200)
		a.sums("bills", bill, "bil_status", "Paid", "bil_balance", 0.0)
		agree("goods paid")
		line := id2(a.most("receipt_lines", "rcl_id"))
		a.perform("return_receipt", "receipts", receipt, fmt.Sprintf(`,"ret_date":"2026-12-21","ret_reason":"Two broke","return_lines":[{"rtl_rcl_fk":%s,"rtl_quantity":2,"rtl_returned":2}]`, line), 200)
		has(t, a.perform("undo_discount", "discounts", id2(a.most("discounts", "dsc_id")), "", 409), "came after this discount")
		a.perform("return_receipt", "receipts", receipt, `,"ret_date":"2026-12-21","ret_reason":"The rest"`, 200)
		back := 0.0
		for _, x := range a.rows("returns") {
			if id2(x["ret_bil_fk"]) == bill {
				back += x["ret_balance"].(float64)
			}
		}
		a.is("money back", fmt.Sprintf("%.2f", back), fmt.Sprintf("%.2f", less))
		agree("goods back")
		// All of it came back, so no tax is left.
		now := a.ledgers()
		for _, tax := range []float64{1300, 2200} {
			a.is("tax", fmt.Sprintf("%.2f", now[tax]-books[tax]+0), "0.00")
		}
	}

	// In another currency the amount is off at the rate of the invoice.
	a.do("POST", "/api/rates", `{"rte_currency":"CHF","rte_from":"2026-12-01","rte_worth":1.13}`, 200)
	a.do("POST", "/api/rates", `{"rte_currency":"CHF","rte_from":"2026-12-18","rte_worth":1.09}`, 200)
	customer := a.made("accounts", "acc", `{"acc_name":"Boulangerie Lune","acc_currency":"CHF","acc_usr_owner_fk":1}`)
	for _, price := range []string{"33.33", "0.07", "987.65"} {
		id := a.made("invoices", "inv", fmt.Sprintf(`{"inv_name":"Trays","inv_acc_fk":%s,"inv_issued":"2026-12-15","inv_ter_fk":%s,"invoice_lines":[{"ivl_name":"Tray","ivl_quantity":3,"ivl_price":%s,"ivl_txc_fk":%s},{"ivl_name":"Lid","ivl_quantity":2,"ivl_price":1.01,"ivl_txc_fk":%s}]}`, customer, terms, price, high, high))
		a.perform("post_invoice", "invoices", id, "", 200)
		a.perform("collect_invoice", "invoices", id, fmt.Sprintf(`,"pay_amount":%.2f,"pay_date":"2026-12-20","pay_reference":"F-%s"`, a.entry("invoices", id)["inv_less"], id), 200)
		a.sums("invoices", id, "inv_status", "Paid", "inv_balance", 0.0, "inv_balance_home", 0.0)
		agree("abroad " + price)
		a.perform("credit_invoice", "invoices", id, `,"crd_date":"2026-12-21","crd_reason":"All of it"`, 200)
		agree("abroad back " + price)
	}

	// The bank line of the lower amount finds its invoice, also some days later.
	id := a.made("invoices", "inv", fmt.Sprintf(`{"inv_name":"Racks","inv_acc_fk":7,"inv_issued":"2026-12-05","inv_ter_fk":%s,"invoice_lines":[{"ivl_name":"Rack","ivl_quantity":1,"ivl_price":777}]}`, terms))
	a.perform("post_invoice", "invoices", id, "", 200)
	bank := a.made("bank_lines", "bkl", `{"bkl_bnk_fk":1,"bkl_date":"2026-12-12","bkl_amount":753.69,"bkl_text":"INV-`+id+` WIRE","bkl_reference":"W-1"}`)
	has(t, a.get("/banks/1?line="+bank), "less the discount", "INV-"+id)
	a.perform("receive_line", "bank_lines", bank, fmt.Sprintf(`,"pay_acc_fk":7,"pay_date":"2026-12-12","pay_reference":"W-1","payment_lines":[{"pml_inv_paid_fk":%s,"pml_amount":753.69}]`, id), 200)
	a.sums("invoices", id, "inv_status", "Paid", "inv_discounted", 23.31)
	agree("bank")

	// An open one says until when the lower amount counts, on paper too.
	open := a.made("invoices", "inv", fmt.Sprintf(`{"inv_name":"Shelves","inv_acc_fk":1,"inv_issued":"2026-12-20","inv_ter_fk":%s,"invoice_lines":[{"ivl_name":"Shelf","ivl_quantity":1,"ivl_price":200}]}`, terms))
	a.perform("post_invoice", "invoices", open, "", 200)
	has(t, a.get("/invoices/"+open), "$194.00", "settles this until")
	if !regexp.MustCompile(`<input[^>]*name="pay_amount"[^>]*value="194(\.00)?"`).MatchString(a.get("/invoices/" + open)) {
		t.Fatal("the payment does not start with the lower amount")
	}
	has(t, a.get("/print/invoices/"+open), "Pay $194.00 by", "3% off")
	has(t, a.get("/terms/"+terms), "3% less within 8 days")
}
