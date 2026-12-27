package erp_test

import (
	"fmt"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// pair opens a workspace with two companies that know each other.
func pair(t *testing.T) (a, b *suite, customer, supplier int) { return pairIn(t, "USD", "") }

// pairIn does the same with books in another currency in the second one.
func pairIn(t *testing.T, books, rate string) (a, b *suite, customer, supplier int) {
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
		{Login: "boss", User: 3, Role: "admin", Secret: "boss"},
		{Login: "seller", User: 2, Role: "sales", Secret: "sales", Companies: []string{"first"}},
		{Login: "buyer", User: 5, Role: "buyer", Secret: "buyer", Companies: []string{"harbor"}},
		{Login: "store", User: 5, Role: "fulfillment", Secret: "store", Companies: []string{"harbor"}},
		{Login: "books", User: 4, Role: "finance", Secret: "books", Companies: []string{"first", "harbor"}},
	}
	a = open(t, o)
	a.token = "admin"
	a.do("POST", "/api/companies", `{"name":"Harbor Tools Inc.","word":"harbor","currency":"`+books+`"`+rate+`}`, 200)
	b = a.within("harbor")
	b.token = "boss"
	customer = a.add("accounts", `{"acc_name":"Harbor Tools Inc.","acc_company":"harbor","acc_usr_owner_fk":1,"acc_address":"3 Pier Road","acc_currency":"`+books+`"}`)
	supplier = a.add("suppliers", `{"sup_name":"Fieldwork Supply Co.","sup_company":"first","sup_category":"Own company","sup_currency":"`+books+`"}`)
	b.add("banks", `{"bnk_name":"Checking","bnk_lac_fk":1000,"bnk_opening":0,"bnk_start":"2026-12-01"}`)
	return
}

// A sale to another company is its purchase, and the money follows.
func TestDealings(t *testing.T) {
	apart(t)
	a, b, customer, supplier := pair(t)
	order := a.add("orders", fmt.Sprintf(`{"sor_name":"Tablets","sor_acc_fk":%d,"order_lines":[{"sol_prd_fk":8,"sol_quantity":4,"sol_price":99.99,"sol_discount":15}]}`, customer))
	a.does("book_order", "orders", order, "", 200)
	pur := b.last("purchases", "pur")
	b.holds("purchases", pur, map[string]any{"pur_status": "Requested", "pur_sup_fk": supplier, "pur_company": "first", "pur_amount": a.one(fmt.Sprintf("/api/orders/%d", order))["sor_amount"]})
	a.holds("orders", order, map[string]any{"sor_answer": "Asked"})
	a.does("release_order", "orders", order, "", 409)
	b.does("approve_purchase", "purchases", pur, "", 200)
	a.holds("orders", order, map[string]any{"sor_answer": "Agreed"})
	a.does("release_order", "orders", order, "", 200)
	b.does("receive_purchase", "purchases", pur, `"rcp_date":"2026-12-05","receipt_lines":[]`, 409)

	line := a.last("order_lines", "sol")
	a.does("deliver_order", "orders", order, fmt.Sprintf(`"dlv_date":"2026-12-04","delivery_lines":[{"dll_sol_fk":%d,"dll_quantity":3}]`, line), 200)
	inv := a.last("invoices", "inv")
	rcp := b.last("receipts", "rcp")
	b.holds("receipts", rcp, map[string]any{"rcp_status": "On the way", "rcp_amount": 0, "rcp_coming": a.one(fmt.Sprintf("/api/invoices/%d", inv))["inv_amount"], "rcp_invoice": fmt.Sprintf("INV-%d", inv)})
	b.does("cancel_purchase", "purchases", pur, "", 409)
	b.does("receive_sent", "receipts", rcp, `"rcp_date":"2026-12-06"`, 200)
	bil := b.last("bills", "bil")
	b.holds("receipts", rcp, map[string]any{"rcp_status": "Received", "rcp_coming": 0})
	b.holds("bills", bil, map[string]any{"bil_status": "Open", "bil_amount": a.one(fmt.Sprintf("/api/invoices/%d", inv))["inv_amount"], "bil_reference": fmt.Sprintf("INV-%d", inv)})
	b.holds("products", 8, map[string]any{"prd_onhand": 3})
	a.holds("invoices", inv, map[string]any{"inv_matched": true})

	b.does("settle_bill", "bills", bil, `"pay_amount":100,"pay_date":"2026-12-07","pay_reference":"HT-1"`, 200)
	a.holds("invoices", inv, map[string]any{"inv_paid": 100})
	a.does("collect_account", "accounts", customer, fmt.Sprintf(`"pay_amount":50,"pay_date":"2026-12-08","pay_reference":"FS-1","payment_lines":[{"pml_inv_paid_fk":%d,"pml_amount":50}]`, inv), 200)
	b.holds("bills", bil, map[string]any{"bil_paid": 150})
}

// deal is the newest dealing about a record.
func (a *suite) deal(record string) map[string]any {
	a.t.Helper()
	var out map[string]any
	for _, x := range a.rows("dealings") {
		if x["dea_record"] == record && (out == nil || x["dea_id"].(float64) > out["dea_id"].(float64)) {
			out = x
		}
	}
	return out
}

// What starts as a purchase becomes an order, and each side can step back.
func TestDealingsBothWays(t *testing.T) {
	apart(t)
	a, b, customer, supplier := pair(t)
	pur := b.add("purchases", fmt.Sprintf(`{"pur_name":"Shelf stock","pur_sup_fk":%d,"pur_due":"2026-12-30","purchase_lines":[{"pul_prd_fk":8,"pul_quantity":10,"pul_price":80,"pul_discount":2.5}]}`, supplier))
	before := a.last("orders", "sor")
	b.token = "admin"
	b.does("approve_purchase", "purchases", pur, "", 200)
	order := a.last("orders", "sor")
	if order == before {
		t.Fatal("no order arrived")
	}
	a.holds("orders", order, map[string]any{"sor_status": "Booked", "sor_answer": "Agreed", "sor_acc_fk": customer, "sor_reference": fmt.Sprintf("PUR-%d", pur), "sor_subtotal": 780, "sor_due": "2026-12-30"})

	// The buyer cancels, and the seller hears why nothing can be released.
	b.does("cancel_purchase", "purchases", pur, "", 200)
	a.holds("orders", order, map[string]any{"sor_answer": "Declined"})
	has(t, a.does("release_order", "orders", order, "", 409), "not agreed")
	a.does("reopen_order", "orders", order, "", 200)
	a.does("book_order", "orders", order, "", 200)
	again := b.last("purchases", "pur")
	b.holds("purchases", again, map[string]any{"pur_status": "Requested", "pur_subtotal": 780})
	// The seller cancels, and the purchase goes with it.
	a.does("cancel_order", "orders", order, "", 200)
	b.holds("purchases", again, map[string]any{"pur_status": "Cancelled"})

	// An invoice without goods is a bill to look at, and void takes it back.
	inv := a.add("invoices", fmt.Sprintf(`{"inv_name":"Office share","inv_acc_fk":%d,"inv_issued":"2026-12-10","invoice_lines":[{"ivl_name":"Rent","ivl_quantity":1,"ivl_price":500}]}`, customer))
	a.does("post_invoice", "invoices", inv, "", 200)
	bil := b.last("bills", "bil")
	b.holds("bills", bil, map[string]any{"bil_status": "Draft", "bil_amount": 500, "bil_reference": fmt.Sprintf("INV-%d", inv), "bil_date": "2026-12-10"})
	b.does("post_bill", "bills", bil, "", 200)
	a.holds("invoices", inv, map[string]any{"inv_matched": true})
	a.does("void_invoice", "invoices", inv, "", 200)
	b.holds("bills", bil, map[string]any{"bil_status": "Void"})

	// The month is closed in the other company, so the payment waits there.
	inv = a.add("invoices", fmt.Sprintf(`{"inv_name":"Cleaning","inv_acc_fk":%d,"inv_issued":"2026-12-10","invoice_lines":[{"ivl_name":"Cleaning","ivl_quantity":1,"ivl_price":300}]}`, customer))
	a.does("post_invoice", "invoices", inv, "", 200)
	bil = b.last("bills", "bil")
	b.does("post_bill", "bills", bil, "", 200)
	b.add("periods", `{"per_name":"December 1 to 12","per_end":"2026-12-12"}`)
	a.does("collect_invoice", "invoices", inv, `"pay_amount":300,"pay_date":"2026-12-11","pay_reference":"OF-1"`, 200)
	pay := fmt.Sprintf("payments/%d", a.last("payments", "pay"))
	a.is("what the sender sees", a.deal(pay)["dea_status"], "Waiting")
	has(t, fmt.Sprint(a.deal(pay)["dea_why"]), "books are closed")
	b.holds("bills", bil, map[string]any{"bil_status": "Open"})
	deal := b.last("dealings", "dea")
	a.token = "sales"
	a.does("take_dealing", "dealings", 1, "", 409)
	a.token = "admin"
	// Only somebody who books payments decides about a payment.
	b.token = "buyer"
	has(t, b.does("take_dealing", "dealings", deal, `"dea_day":"2026-12-14"`, 403), "can do the same here")
	if strings.Contains(b.get("/app/inbox"), "From your other companies") {
		t.Error("the buyer is asked about a payment")
	}
	b.token = "books"
	has(t, b.get("/app/inbox"), "From your other companies")
	b.does("take_dealing", "dealings", deal, `"dea_day":"2026-12-14"`, 200)
	b.holds("bills", bil, map[string]any{"bil_status": "Paid"})
	b.holds("payments", b.last("payments", "pay"), map[string]any{"pay_date": "2026-12-14", "pay_reference": "OF-1"})
	a.is("in the end", a.deal(pay)["dea_status"], "Done")
}

// Goods come back, the credit follows after somebody looked, and the money too.
func TestDealingsReturns(t *testing.T) {
	apart(t)
	a, b, customer, _ := pair(t)
	sell := func(n int) (inv, rcp int) {
		order := a.add("orders", fmt.Sprintf(`{"sor_name":"Tablets","sor_acc_fk":%d,"order_lines":[{"sol_prd_fk":8,"sol_quantity":%d,"sol_price":100}]}`, customer, n))
		a.does("book_order", "orders", order, "", 200)
		b.does("approve_purchase", "purchases", b.last("purchases", "pur"), "", 200)
		a.does("release_order", "orders", order, "", 200)
		a.does("deliver_order", "orders", order, fmt.Sprintf(`"dlv_date":"2026-12-04","delivery_lines":[{"dll_sol_fk":%d,"dll_quantity":%d}]`, a.last("order_lines", "sol"), n), 200)
		return a.last("invoices", "inv"), b.last("receipts", "rcp")
	}
	inv, rcp := sell(5)

	// Paid before the goods are there. It follows as soon as there is a bill.
	a.does("collect_invoice", "invoices", inv, `"pay_amount":200,"pay_date":"2026-12-05","pay_reference":"EARLY-1"`, 200)
	b.is("payments before the goods", b.last("payments", "pay"), 0)
	b.does("receive_sent", "receipts", rcp, `"rcp_date":"2026-12-06"`, 200)
	bil := b.last("bills", "bil")
	b.holds("bills", bil, map[string]any{"bil_paid": 200})

	b.does("return_receipt", "receipts", rcp, fmt.Sprintf(`"ret_date":"2026-12-07","ret_reason":"Broken","return_lines":[{"rtl_rcl_fk":%d,"rtl_quantity":2,"rtl_returned":2}]`, b.last("receipt_lines", "rcl")), 200)
	stock := a.row("products", 8)["prd_onhand"].(float64)
	a.holds("invoices", inv, map[string]any{"inv_credited": 0})
	has(t, a.get("/app/inbox"), "From your other companies")
	a.does("take_dealing", "dealings", a.last("dealings", "dea"), "", 200)
	a.holds("invoices", inv, map[string]any{"inv_credited": b.row("returns", b.last("returns", "ret"))["ret_amount"]})
	a.holds("products", 8, map[string]any{"prd_onhand": stock + 2})
	b.is("credited", b.deal(fmt.Sprintf("returns/%d", b.last("returns", "ret")))["dea_status"], "Done")

	// The return was a mistake, and the credit goes with it.
	b.does("undo_return", "returns", b.last("returns", "ret"), "", 200)
	a.holds("credits", a.last("credits", "crd"), map[string]any{"crd_status": "Taken back"})
	a.holds("invoices", inv, map[string]any{"inv_credited": 0})
	a.holds("products", 8, map[string]any{"prd_onhand": stock})
	b.holds("bills", bil, map[string]any{"bil_credited": 0})
	b.does("return_receipt", "receipts", rcp, fmt.Sprintf(`"ret_date":"2026-12-07","ret_reason":"Broken","return_lines":[{"rtl_rcl_fk":%d,"rtl_quantity":2,"rtl_returned":2}]`, b.last("receipt_lines", "rcl")), 200)
	a.does("take_dealing", "dealings", a.last("dealings", "dea"), "", 200)
	a.holds("products", 8, map[string]any{"prd_onhand": stock + 2})

	// The seller credits by itself, and the buyer says no.
	a.does("credit_invoice", "invoices", inv, fmt.Sprintf(`"crd_date":"2026-12-08","crd_reason":"Late","credit_lines":[{"crl_ivl_fk":%d,"crl_quantity":1,"crl_returned":0}]`, a.last("invoice_lines", "ivl")), 200)
	b.does("decline_dealing", "dealings", b.last("dealings", "dea"), `"dea_why":"We keep the price"`, 200)
	a.is("declined", a.deal(fmt.Sprintf("credits/%d", a.last("credits", "crd")))["dea_why"], "We keep the price")

	// Goods that never left the dock are taken back with the invoice.
	inv, rcp = sell(1)
	b.holds("receipts", rcp, map[string]any{"rcp_status": "On the way"})
	a.does("void_invoice", "invoices", inv, "", 200)
	b.holds("receipts", rcp, map[string]any{"rcp_status": "Cancelled", "rcp_coming": 0})
	b.holds("purchases", b.last("purchases", "pur"), map[string]any{"pur_waiting": 0})
}

// cells gives what the page about all companies says about an account: the
// first company, the second, what is between them, and all together.
func (a *suite) cells(view, period, account string) []float64 {
	a.t.Helper()
	page := a.get("/app/companies?view=" + view + "&period=" + period)
	row := regexp.MustCompile(`(?s)<tr[^>]*>\s*<td>(?:<a[^>]*>)?` + account + `(?:</a>)?</td>.*?</tr>`).FindString(page)
	if strings.HasPrefix(account, "Net") || strings.HasPrefix(account, "Lia") {
		row = regexp.MustCompile(`(?s)<td>` + account + `</td>.*?</tr>`).FindString(page)
	}
	var out []float64
	for _, m := range regexp.MustCompile(`(?s)<td class="num[^"]*">(.*?)</td>`).FindAllStringSubmatch(row, -1) {
		text := regexp.MustCompile(`<[^>]*>|[$,\s]`).ReplaceAllString(m[1], "")
		n, e := strconv.ParseFloat(strings.ReplaceAll(text, "−", "-"), 64)
		if e != nil {
			n = 0
		}
		out = append(out, n)
	}
	return out
}

// Together the companies show only what they sold to others, at what it cost.
func TestDealingsTogether(t *testing.T) {
	apart(t)
	a, b, customer, _ := pair(t)
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > .011 {
			t.Errorf("%s: %v instead of %v", what, got, want)
		}
	}
	cost := a.row("products", 8)["prd_average"].(float64)
	sales := a.cells("income", "2026", "4000")[0]
	order := a.add("orders", fmt.Sprintf(`{"sor_name":"Tablets","sor_acc_fk":%d,"order_lines":[{"sol_prd_fk":8,"sol_quantity":5,"sol_price":800,"sol_txc_fk":1}]}`, customer))
	a.does("book_order", "orders", order, "", 200)
	b.does("approve_purchase", "purchases", b.last("purchases", "pur"), "", 200)
	a.does("release_order", "orders", order, "", 200)
	send := func(n int, day string) {
		a.does("deliver_order", "orders", order, fmt.Sprintf(`"dlv_date":"%s","delivery_lines":[{"dll_sol_fk":%d,"dll_quantity":%d}]`, day, a.last("order_lines", "sol"), n), 200)
	}
	send(3, "2026-11-20")
	b.does("receive_sent", "receipts", b.last("receipts", "rcp"), `"rcp_date":"2026-11-22"`, 200)
	send(2, "2026-12-10")

	// Nothing went to anybody else yet, so nothing was sold or earned.
	near("sales so far", a.cells("income", "2026", "4000")[3], sales)
	near("between them", a.cells("income", "2026", "4000")[2], -4000)
	near("November alone", a.cells("income", "2026-11", "4000")[2], -2400)
	near("cost in November", a.cells("income", "2026-11", "5000")[2], -3*cost)
	near("cost in December", a.cells("income", "2026-12", "5000")[2], -2*cost)
	stock := a.cells("balance", "2026", "1200")
	near("stock at what it cost", stock[3], stock[0]+5*cost)
	near("receivables", a.cells("balance", "2026", "1100")[2], -4000)
	near("payables", a.cells("balance", "2026", "2000")[2], -2400)
	has(t, a.get("/app/companies?view=balance&period=2026"), "What they owe each other", "$1,600.00 on invoices for goods on the way")

	// One of them is sold to a customer.
	one := b.add("orders", `{"sor_name":"One tablet","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":8,"sol_quantity":1,"sol_price":900,"sol_txc_fk":1}]}`)
	b.does("book_order", "orders", one, "", 200)
	b.does("release_order", "orders", one, "", 200)
	b.does("deliver_order", "orders", one, fmt.Sprintf(`"dlv_date":"2026-12-12","delivery_lines":[{"dll_sol_fk":%d,"dll_quantity":1}]`, b.last("order_lines", "sol")), 200)
	near("sales to others", a.cells("income", "2026", "4000")[3], sales+900)
	income := a.cells("income", "2026", "5000")
	near("cost of the one", income[3], income[0]-5*cost+cost)
	stock = a.cells("balance", "2026", "1200")
	near("stock after", stock[3], stock[0]+4*cost)
	whole, assets := a.cells("balance", "2026", "Liabilities and equity"), 0.0
	for _, account := range a.rows("ledger") {
		if account["lac_type"] == "Asset" {
			if x := a.cells("balance", "2026", fmt.Sprint(account["lac_id"])); len(x) == 4 {
				assets += x[3]
			}
		}
	}
	near("the balance", assets, whole[3])

	// Paid here, and the month there is closed: the payment is what differs.
	b.add("periods", `{"per_name":"December","per_end":"2026-12-15"}`)
	a.does("collect_invoice", "invoices", a.last("invoices", "inv")-1, `"pay_amount":400,"pay_date":"2026-12-14","pay_reference":"OF-9"`, 200)
	has(t, a.get("/app/companies?view=balance&period=2026"), "-$400.00 on payments and other entries")
	near("what stays open", a.cells("balance", "2026", "2000")[2], -2000)

	// Who sees one company only gets no figures of the other.
	a.token = "sales"
	a.do("GET", "/app/companies", "", 404)
}

// Money paid ahead, credit that is used or paid back, and documents that end.
func TestDealingsMoney(t *testing.T) {
	apart(t)
	a, b, customer, supplier := pair(t)
	bill := func(amount int) (inv, bil int) {
		inv = a.add("invoices", fmt.Sprintf(`{"inv_name":"Service","inv_acc_fk":%d,"inv_issued":"2026-12-02","invoice_lines":[{"ivl_name":"Service","ivl_quantity":1,"ivl_price":%d}]}`, customer, amount))
		a.does("post_invoice", "invoices", inv, "", 200)
		bil = b.last("bills", "bil")
		b.does("post_bill", "bills", bil, "", 200)
		return
	}
	pays := func(amount int) string {
		return fmt.Sprintf(`"pay_amount":%d,"pay_date":"2026-12-10","pay_reference":"P-%d"`, amount, amount)
	}
	inv, bil := bill(40)
	inv2, bil2 := bill(30)
	b.does("void_bill", "bills", b.last("bills", "bil"), "", 200)
	a.holds("invoices", inv2, map[string]any{"inv_matched": false})
	inv2, bil2 = bill(35)

	// The buyer pays ahead, uses a part, and the seller gives some back.
	b.does("settle_supplier", "suppliers", supplier, pays(100)+`,"payment_lines":[]`, 200)
	deposit, advance := a.last("payments", "pay"), b.last("payments", "pay")
	a.holds("payments", deposit, map[string]any{"pay_amount": 100, "pay_left": 100})
	b.does("use_advance", "payments", advance, fmt.Sprintf(`"dpu_bil_paid_fk":%d,"dpu_date":"2026-12-10"`, bil), 200)
	a.holds("invoices", inv, map[string]any{"inv_balance": 0, "inv_status": "Paid"})
	a.does("refund_deposit", "payments", deposit, pays(20), 200)
	b.holds("payments", advance, map[string]any{"pay_left": 40})
	// The seller books what came in, uses it, and the buyer gets some back.
	a.does("collect_account", "accounts", customer, pays(90)+`,"payment_lines":[]`, 200)
	deposit, advance = a.last("payments", "pay"), b.last("payments", "pay")
	b.holds("payments", advance, map[string]any{"pay_amount": 90, "pay_left": 90})
	a.does("use_deposit", "payments", deposit, fmt.Sprintf(`"dpu_inv_paid_fk":%d,"dpu_date":"2026-12-10"`, inv2), 200)
	b.holds("bills", bil2, map[string]any{"bil_status": "Paid"})
	b.does("refund_advance", "payments", advance, pays(15), 200)
	a.holds("payments", deposit, map[string]any{"pay_left": 40})

	// Goods that were paid come back, and leave a credit on both sides.
	order := func(n int) (sor, pur int) {
		sor = a.add("orders", fmt.Sprintf(`{"sor_name":"Tablets","sor_acc_fk":%d,"order_lines":[{"sol_prd_fk":8,"sol_quantity":%d,"sol_price":100}]}`, customer, n))
		a.does("book_order", "orders", sor, "", 200)
		return sor, b.last("purchases", "pur")
	}
	send := func(sor, pur, n int) (rcp int) {
		b.does("approve_purchase", "purchases", pur, "", 200)
		a.does("release_order", "orders", sor, "", 200)
		a.does("deliver_order", "orders", sor, fmt.Sprintf(`"dlv_date":"2026-12-04","delivery_lines":[{"dll_sol_fk":%d,"dll_quantity":%d}]`, a.last("order_lines", "sol"), n), 200)
		rcp = b.last("receipts", "rcp")
		b.does("receive_sent", "receipts", rcp, `"rcp_date":"2026-12-06"`, 200)
		return
	}
	sor, pur := order(3)
	rcp := send(sor, pur, 3)
	bil = b.last("bills", "bil")
	b.does("settle_bill", "bills", bil, fmt.Sprintf(`"pay_amount":%v,"pay_date":"2026-12-07","pay_reference":"ALL"`, b.row("bills", bil)["bil_amount"]), 200)
	b.does("return_receipt", "receipts", rcp, fmt.Sprintf(`"ret_date":"2026-12-08","ret_reason":"Broken","return_lines":[{"rtl_rcl_fk":%d,"rtl_quantity":2,"rtl_returned":2}]`, b.last("receipt_lines", "rcl")), 200)
	a.does("take_dealing", "dealings", a.last("dealings", "dea"), "", 200)
	crd, ret := a.last("credits", "crd"), b.last("returns", "ret")
	inv, bil = bill(50)
	inv2, bil2 = bill(45)
	a.does("use_credit", "credits", crd, fmt.Sprintf(`"cru_inv_paid_fk":%d,"cru_date":"2026-12-10"`, inv), 200)
	b.holds("bills", bil, map[string]any{"bil_status": "Paid"})
	a.does("undo_credit_use", "credit_uses", a.last("credit_uses", "cru"), "", 200)
	b.holds("bills", bil, map[string]any{"bil_status": "Open", "bil_used": 0})
	b.holds("returns", ret, map[string]any{"ret_used": 0})
	a.does("use_credit", "credits", crd, fmt.Sprintf(`"cru_inv_paid_fk":%d,"cru_date":"2026-12-10"`, inv), 200)
	b.holds("bills", bil, map[string]any{"bil_status": "Paid"})
	b.does("use_return", "returns", ret, fmt.Sprintf(`"rtu_bil_paid_fk":%d,"rtu_date":"2026-12-10"`, bil2), 200)
	a.holds("invoices", inv2, map[string]any{"inv_status": "Paid"})
	paid := b.last("payments", "pay")
	a.does("refund_credit", "credits", crd, pays(30), 200)
	b.holds("payments", b.last("payments", "pay"), map[string]any{"pay_ret_fk": ret, "pay_amount": 30})
	b.does("refund_return", "returns", ret, pays(25), 200)
	a.holds("payments", a.last("payments", "pay"), map[string]any{"pay_crd_fk": crd, "pay_amount": 25})
	b.is("payments of the buyer", b.last("payments", "pay"), paid+2)
	near := a.cells("balance", clock().Format("2006"), "2000")
	if near[2] != -near[1] && math.Abs(near[2]+near[1]) > .011 {
		t.Errorf("the buyer owes nobody else, and yet %v", near)
	}
	// Only the bill that the buyer made void still differs.
	has(t, a.get("/app/companies?view=balance&period="+clock().Format("2006")), "$30.00 on invoices for goods on the way, or that the buyer has not booked</span><a")

	// Closed on one side is closed on the other, and a draft needs no purchase.
	sor, pur = order(3)
	send(sor, pur, 1)
	a.does("close_order", "orders", sor, "", 200)
	b.holds("purchases", pur, map[string]any{"pur_status": "Closed"})
	sor, pur = order(2)
	send(sor, pur, 1)
	b.does("close_purchase", "purchases", pur, "", 200)
	a.holds("orders", sor, map[string]any{"sor_status": "Closed"})
	sor, pur = order(1)
	a.does("reopen_order", "orders", sor, "", 200)
	b.holds("purchases", pur, map[string]any{"pur_status": "Cancelled"})
	for _, x := range append(a.rows("dealings"), b.rows("dealings")...) {
		if x["dea_status"] != "Done" {
			t.Errorf("%v is %v: %v", x["dea_rule"], x["dea_status"], x["dea_why"])
		}
	}
}
