package erp_test

import (
	"fmt"
	"os"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// pair opens a workspace with two companies that know each other.
func pair(t *testing.T) (a, b *suite, customer, supplier int) {
	o := bk.Options{HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := bk.Open(o)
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
		{Login: "store", User: 5, Role: "fulfillment", Secret: "store", Companies: []string{"harbor"}},
		{Login: "books", User: 4, Role: "finance", Secret: "books", Companies: []string{"first", "harbor"}},
	}
	a = open(t, o)
	a.token = "admin"
	a.do("POST", "/api/companies", `{"name":"Harbor Tools Inc.","word":"harbor"}`, 200)
	b = a.within("harbor")
	b.token = "boss"
	customer = a.add("accounts", `{"acc_name":"Harbor Tools Inc.","acc_company":"harbor","acc_usr_owner_fk":1,"acc_address":"3 Pier Road"}`)
	supplier = a.add("suppliers", `{"sup_name":"Fieldwork Supply Co.","sup_company":"first","sup_category":"Own company"}`)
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
	a.does("take_dealing", "dealings", 1, "", 403)
	a.token = "admin"
	b.token = "books"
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
