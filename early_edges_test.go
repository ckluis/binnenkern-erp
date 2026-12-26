package erp_test

import (
	"fmt"
	"os"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// What happens around a discount for paying early: late money, money that is
// left, several invoices at once, credits, and what the figures say.
func TestDiscountAtTheEdges(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: demo(t), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	o.InitDatabase = o.DatabaseURL != ""
	a := open(t, o)
	agree := func(what string) {
		t.Helper()
		t.Log(what)
		a.receivablesHold()
		a.payablesAgree()
		has(t, a.get("/ledger"), "In balance")
	}
	terms := a.made("terms", "ter", `{"ter_name":"2% in 10 days","ter_early":2,"ter_early_days":10,"term_lines":[{"tel_share":100,"tel_days":30}]}`)
	high := a.made("tax_codes", "txc", `{"txc_name":"High","txc_rate":21}`)
	low := a.made("tax_codes", "txc", `{"txc_name":"Low","txc_rate":9}`)
	customer := func(more string) string {
		return a.made("accounts", "acc", `{"acc_name":"Edge","acc_usr_owner_fk":1`+more+`}`)
	}
	line := func(quantity int, price float64, tax string) string {
		return fmt.Sprintf(`{"ivl_name":"Tray","ivl_quantity":%d,"ivl_price":%.2f,"ivl_txc_fk":%s}`, quantity, price, tax)
	}
	invoice := func(acc, day, lines string) string {
		t.Helper()
		id := a.made("invoices", "inv", fmt.Sprintf(`{"inv_name":"Trays","inv_acc_fk":%s,"inv_issued":%q,"inv_ter_fk":%s,"invoice_lines":[%s]}`, acc, day, terms, lines))
		a.perform("post_invoice", "invoices", id, "", 200)
		return id
	}
	pay := func(id string, amount float64, day string) {
		t.Helper()
		a.perform("collect_invoice", "invoices", id, fmt.Sprintf(`,"pay_amount":%.2f,"pay_date":%q,"pay_reference":"E-%s-%.2f"`, amount, day, id, amount), 200)
	}
	bill := func(day string, price float64) string {
		t.Helper()
		id := a.made("bills", "bil", fmt.Sprintf(`{"bil_name":"Rent","bil_sup_fk":3,"bil_date":%q,"bil_ter_fk":%s,"bill_lines":[{"bll_name":"Rent","bll_quantity":1,"bll_price":%.2f,"bll_txc_fk":%s}]}`, day, terms, price, high))
		a.perform("post_bill", "bills", id, "", 200)
		return id
	}

	// Most of it came late, so an amount in time does not earn the discount.
	acc := customer("")
	id := invoice(acc, "2026-12-01", line(10, 100, high))
	pay(id, 1100, "2026-12-22")
	pay(id, 85.8, "2026-12-11")
	a.sums("invoices", id, "inv_status", "Open", "inv_balance", 24.2, "inv_discounted", 0.0, "inv_late", 1100.0)
	// Somebody can still accept it.
	a.perform("give_discount", "invoices", id, `,"dsc_date":"2026-12-22"`, 200)
	a.sums("invoices", id, "inv_status", "Paid", "inv_balance", 0.0)
	agree("late")

	// A little more than the lower amount: the discount is what is left.
	id = invoice(acc, "2026-12-15", line(10, 100, high)+","+line(3, 33.33, low))
	short := a.entry("invoices", id)["inv_less"].(float64) + 5.55
	pay(id, short, "2026-12-20")
	a.sums("invoices", id, "inv_status", "Paid", "inv_balance", 0.0, "inv_balance_home", 0.0)
	agree("a little more")
	a.perform("credit_invoice", "invoices", id, `,"crd_date":"2026-12-21","crd_reason":"All of it"`, 200)
	a.is("money back", fmt.Sprintf("%.2f", a.entry("credits", id2(a.most("credits", "crd_id")))["crd_amount"]), fmt.Sprintf("%.2f", short))
	agree("a little more, back")
	owed := bill("2026-12-15", 1000)
	a.perform("settle_bill", "bills", owed, `,"pay_amount":1200,"pay_date":"2026-12-20","pay_reference":"B-1"`, 200)
	a.sums("bills", owed, "bil_status", "Paid", "bil_balance", 0.0, "bil_discounted", 10.0)
	agree("bill, a little more")

	// Everything that was paid comes back, also when the tax ends on half a cent.
	for _, price := range []float64{12.84, 0.55, 16.55, 2.5} {
		id = invoice(acc, "2026-12-15", line(6, price, high))
		less := a.entry("invoices", id)["inv_less"].(float64)
		pay(id, less, "2026-12-20")
		a.perform("credit_invoice", "invoices", id, `,"crd_date":"2026-12-20","crd_reason":"All"`, 200)
		a.is("back", a.entry("credits", id2(a.most("credits", "crd_id")))["crd_amount"], less)
	}
	agree("half cents")

	// In another currency every invoice can be credited, in one go or in parts.
	a.do("POST", "/api/rates", `{"rte_currency":"CHF","rte_from":"2026-12-01","rte_worth":1.13579}`, 200)
	abroad := customer(`,"acc_currency":"CHF"`)
	for i, price := range []float64{33.33, 0.07, 987.65, 12.84, 1.01, 45.67, 0.99, 7.77} {
		id = invoice(abroad, "2026-12-15", line(3, price, high)+","+line(2, 1.01, low))
		pay(id, a.entry("invoices", id)["inv_less"].(float64), "2026-12-20")
		if i%2 == 0 {
			one := id2(a.most("invoice_lines", "ivl_id") - 1)
			a.perform("credit_invoice", "invoices", id, `,"crd_date":"2026-12-20","crd_reason":"One","credit_lines":[{"crl_ivl_fk":`+one+`,"crl_quantity":1,"crl_returned":0}]`, 200)
		}
		a.perform("credit_invoice", "invoices", id, `,"crd_date":"2026-12-21","crd_reason":"The rest"`, 200)
	}
	agree("abroad")

	// One payment for several invoices gives each its lower amount.
	acc = customer("")
	old, one, two := invoice(acc, "2026-12-01", line(1, 100, low)), invoice(acc, "2026-12-15", line(10, 100, high)), invoice(acc, "2026-12-15", line(5, 100, high))
	// The form starts with what is due on the day of the test, line by line.
	form := a.get("/aging/" + acc)
	has(t, form, `data-day="pay_date"`, `data-until="2026-12-25" data-early="1185.80" step="0.01" value="1185.80"`, `data-early="592.90" step="0.01" value="592.90"`, `value="109.00"`, `value="1887.70"`)
	a.perform("collect_account", "accounts", acc, `,"pay_amount":1887.70,"pay_date":"2026-12-20","pay_reference":"ALL"`, 200)
	for _, x := range []string{old, one, two} {
		a.sums("invoices", x, "inv_status", "Paid", "inv_balance", 0.0)
	}
	a.sums("invoices", old, "inv_discounted", 0.0)
	a.sums("invoices", one, "inv_discounted", 24.2)
	a.sums("invoices", two, "inv_discounted", 12.1)
	// The bank line with the lower amount of the newer invoice goes to that one.
	old, one = invoice(acc, "2026-12-14", line(10, 100, high)), invoice(acc, "2026-12-15", line(5, 100, high))
	bank := a.made("banks", "bnk", `{"bnk_name":"Checking","bnk_lac_fk":1000,"bnk_opening":0,"bnk_start":"2026-12-01"}`)
	at := a.made("bank_lines", "bkl", `{"bkl_bnk_fk":`+bank+`,"bkl_date":"2026-12-20","bkl_amount":592.9,"bkl_text":"Edge","bkl_reference":"INV"}`)
	a.perform("receive_line", "bank_lines", at, `,"pay_acc_fk":`+acc+`,"pay_date":"2026-12-20","pay_reference":"BL-1"`, 200)
	a.sums("invoices", old, "inv_status", "Open", "inv_paid", 0.0)
	a.sums("invoices", one, "inv_status", "Paid", "inv_discounted", 12.1)
	pay(old, 1185.8, "2026-12-20")
	supplier := a.made("suppliers", "sup", `{"sup_name":"Edge rent","sup_category":"Rent"}`)
	var bills []string
	for _, price := range []float64{100, 200} {
		b := a.made("bills", "bil", fmt.Sprintf(`{"bil_name":"Rent","bil_sup_fk":%s,"bil_date":"2026-12-15","bil_ter_fk":%s,"bill_lines":[{"bll_name":"Rent","bll_quantity":1,"bll_price":%.2f,"bll_txc_fk":%s}]}`, supplier, terms, price, high))
		a.perform("post_bill", "bills", b, "", 200)
		bills = append(bills, b)
	}
	a.perform("settle_supplier", "suppliers", supplier, `,"pay_amount":355.74,"pay_date":"2026-12-20","pay_reference":"BOTH"`, 200)
	for _, b := range bills {
		a.sums("bills", b, "bil_status", "Paid", "bil_balance", 0.0)
	}
	agree("several")

	// A deposit and a credit that are used in time earn it too.
	acc = customer("")
	a.perform("collect_account", "accounts", acc, `,"pay_amount":1500,"pay_date":"2026-12-10","pay_reference":"DEP"`, 200)
	deposit := id2(a.most("payments", "pay_id"))
	id = invoice(acc, "2026-12-15", line(10, 100, high))
	a.perform("use_deposit", "payments", deposit, `,"dpu_inv_paid_fk":`+id+`,"dpu_date":"2026-12-20"`, 200)
	a.sums("invoices", id, "inv_status", "Paid", "inv_discounted", 24.2, "inv_paid", 1185.8)
	a.sums("payments", deposit, "pay_left", 314.2)
	// After the last day the whole amount is due.
	id = invoice(acc, "2026-12-01", line(1, 100, high))
	a.perform("use_deposit", "payments", deposit, `,"dpu_inv_paid_fk":`+id+`,"dpu_date":"2026-12-20"`, 200)
	a.sums("invoices", id, "inv_status", "Paid", "inv_discounted", 0.0, "inv_paid", 121.0)
	id = invoice(acc, "2026-12-15", line(5, 100, high))
	pay(id, 605, "2026-12-16")
	a.perform("credit_invoice", "invoices", id, `,"crd_date":"2026-12-17","crd_reason":"All"`, 200)
	credit := id2(a.most("credits", "crd_id"))
	id = invoice(acc, "2026-12-15", line(2, 100, high))
	a.perform("use_credit", "credits", credit, `,"cru_inv_paid_fk":`+id+`,"cru_date":"2026-12-20"`, 200)
	a.sums("invoices", id, "inv_status", "Paid", "inv_discounted", 4.84, "inv_used", 237.16)
	// The credit is only free again once the discount is gone.
	use := id2(a.most("credit_uses", "cru_id"))
	has(t, a.perform("undo_credit_use", "credit_uses", use, "", 409), "Take that back first")
	a.perform("undo_discount", "discounts", id2(a.most("discounts", "dsc_id")), "", 200)
	a.perform("undo_credit_use", "credit_uses", use, "", 200)
	a.sums("invoices", id, "inv_status", "Open", "inv_balance", 242.0)
	a.perform("use_deposit", "payments", deposit, `,"dpu_inv_paid_fk":`+id+`,"dpu_date":"2026-12-20"`, 200)
	a.sums("invoices", id, "inv_status", "Open", "inv_balance", 48.8)
	agree("deposits and credits")

	// The sales and the spending of the month are lower by what was given.
	total := func(name string) string {
		return fmt.Sprintf("%.2f", a.figure(name))
	}
	sales, spent := a.figure("sales"), a.figure("spending")
	id = invoice(acc, "2026-12-15", line(10, 100, high))
	pay(id, 1185.8, "2026-12-20")
	a.is("sales", total("sales"), fmt.Sprintf("%.2f", sales+980))
	a.perform("undo_discount", "discounts", id2(a.most("discounts", "dsc_id")), "", 200)
	a.is("sales", total("sales"), fmt.Sprintf("%.2f", sales+1000))
	owed = bill("2026-12-15", 1000)
	whole := a.figure("spending") - spent
	a.perform("settle_bill", "bills", owed, `,"pay_amount":1185.8,"pay_date":"2026-12-20","pay_reference":"B-2"`, 200)
	a.is("spending", total("spending"), fmt.Sprintf("%.2f", spent+whole*0.98))

	// Only an action ties a bank line to part of an entry.
	entry := id2(a.most("posting_lines", "jln_id"))
	a.do("POST", "/api/bank_lines", `{"bkl_bnk_fk":`+bank+`,"bkl_date":"2026-12-20","bkl_amount":5,"bkl_text":"P","bkl_jln_part_fk":`+entry+`}`, 422)
	at = a.made("bank_lines", "bkl", `{"bkl_bnk_fk":`+bank+`,"bkl_date":"2026-12-20","bkl_amount":5,"bkl_text":"P"}`)
	a.do("PATCH", "/api/bank_lines/"+at, `{"bkl_version":1,"bkl_jln_part_fk":`+entry+`}`, 422)
	agree("in the end")

	// An account of your own can have a number that a new version books to.
	without(t, a.get("/ledger"), "The app books here too")
	a.do("PATCH", "/api/ledger/4700", `{"lac_version":1,"lac_name":"Repairs"}`, 200)
	has(t, a.get("/ledger"), "Repairs", "The app books here too: Discounts given for paying early")
}

// figure is the total of an analysis over the month of the tests.
func (a *suite) figure(name string) float64 {
	a.t.Helper()
	var f struct{ Measures []struct{ Now *float64 } }
	a.read("/api/analyses/"+name+"?period=2026-12", &f)
	if len(f.Measures) == 0 || f.Measures[0].Now == nil {
		a.t.Fatal("no figure for", name)
	}
	return *f.Measures[0].Now
}

// Companies of one group have the same discount on both sides, whoever decides.
func TestDiscountBetweenCompanies(t *testing.T) {
	apart(t)
	a, b, customer, _ := pair(t)
	terms := a.made("terms", "ter", `{"ter_name":"2% in 10 days","ter_early":2,"ter_early_days":10,"term_lines":[{"tel_share":100,"tel_days":30}]}`)
	same := func(what string, inv, bil int, status string, off float64) {
		t.Helper()
		x, y := a.row("invoices", inv), b.row("bills", bil)
		if x["inv_status"] != status || y["bil_status"] != status || x["inv_discounted"] != off || y["bil_discounted"] != off || x["inv_balance"] != y["bil_balance"] {
			t.Errorf("%s: seller %v %v %v, buyer %v %v %v", what, x["inv_status"], x["inv_discounted"], x["inv_balance"], y["bil_status"], y["bil_discounted"], y["bil_balance"])
		}
	}
	service := func(day string) (int, int) {
		inv := a.add("invoices", fmt.Sprintf(`{"inv_name":"Service","inv_acc_fk":%d,"inv_ter_fk":%s,"inv_issued":%q,"invoice_lines":[{"ivl_name":"Service","ivl_quantity":1,"ivl_price":1000}]}`, customer, terms, day))
		a.does("post_invoice", "invoices", inv, "", 200)
		bil := b.last("bills", "bil")
		b.does("post_bill", "bills", bil, "", 200)
		return inv, bil
	}
	pay := func(bil int, day string) {
		b.does("settle_bill", "bills", bil, fmt.Sprintf(`"pay_amount":980,"pay_date":%q,"pay_reference":"D-%d"`, day, bil), 200)
	}
	inv, bil := service("2026-12-02")
	pay(bil, "2026-12-10")
	same("in time", inv, bil, "Paid", 20)
	a.does("undo_discount", "discounts", a.last("discounts", "dsc"), "", 200)
	same("taken back by the seller", inv, bil, "Open", 0)
	b.does("take_discount", "bills", bil, `"dsc_date":"2026-12-20"`, 200)
	same("taken again by the buyer", inv, bil, "Paid", 20)
	b.does("undo_discount", "discounts", b.last("discounts", "dsc"), "", 200)
	same("taken back by the buyer", inv, bil, "Open", 0)
	inv, bil = service("2026-12-02")
	pay(bil, "2026-12-20")
	same("late", inv, bil, "Open", 0)
	a.does("give_discount", "invoices", inv, `"dsc_date":"2026-12-20"`, 200)
	same("given after all", inv, bil, "Paid", 20)

	// The bill for goods counts from the day they came, a few days later. The
	// buyer pays by its own last day, and the seller follows.
	order := a.add("orders", fmt.Sprintf(`{"sor_name":"Tablets","sor_acc_fk":%d,"sor_ter_fk":%s,"order_lines":[{"sol_prd_fk":8,"sol_quantity":5,"sol_price":200,"sol_txc_fk":1}]}`, customer, terms))
	a.does("book_order", "orders", order, "", 200)
	b.does("approve_purchase", "purchases", b.last("purchases", "pur"), "", 200)
	a.does("release_order", "orders", order, "", 200)
	a.does("deliver_order", "orders", order, fmt.Sprintf(`"dlv_date":"2026-12-04","delivery_lines":[{"dll_sol_fk":%d,"dll_quantity":5}]`, a.last("order_lines", "sol")), 200)
	inv = a.last("invoices", "inv")
	b.does("receive_sent", "receipts", b.last("receipts", "rcp"), `"rcp_date":"2026-12-08"`, 200)
	bil = b.last("bills", "bil")
	pay(bil, "2026-12-17")
	x, y := a.row("invoices", inv), b.row("bills", bil)
	if x["inv_discounted"] != y["bil_discounted"] || x["inv_balance"] != y["bil_balance"] {
		t.Error("goods:", x["inv_discounted"], x["inv_balance"], y["bil_discounted"], y["bil_balance"])
	}
	for _, s := range []*suite{a, b} {
		s.receivablesHold()
		s.payablesAgree()
		for _, d := range s.rows("dealings") {
			if d["dea_status"] == "Waiting" {
				t.Error("still waits:", d["dea_rule"], d["dea_why"])
			}
		}
	}
}
