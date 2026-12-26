package erp_test

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Documents are not always undone in the order in which they were made. Each
// test here is one such order.

func (a *suite) thing(name, track string) int {
	return a.add("products", fmt.Sprintf(`{"prd_name":%q,"prd_code":%q,"prd_price":100,"prd_stocked":true,"prd_track":%q,"prd_warranty":24}`, name, strings.ToUpper(name), track))
}
func (a *suite) client(name string) int {
	return a.add("accounts", fmt.Sprintf(`{"acc_name":%q,"acc_usr_owner_fk":1}`, name))
}

// takes receives goods from a new supplier.
func (a *suite) takes(product, units int, price float64, numbers string) int {
	a.t.Helper()
	sup := a.add("suppliers", fmt.Sprintf(`{"sup_name":"Maker %d","sup_category":"Goods"}`, a.last("purchases", "pur")))
	pur := a.add("purchases", fmt.Sprintf(`{"pur_name":"Things","pur_sup_fk":%d,"purchase_lines":[{"pul_prd_fk":%d,"pul_quantity":%d,"pul_price":%v}]}`, sup, product, units, price))
	was := a.token
	a.token = "finance"
	a.does("approve_purchase", "purchases", pur, "", 200)
	a.token = was
	more := `"rcp_date":"2026-12-10"`
	if numbers != "" {
		more += fmt.Sprintf(`,"receipt_lines":[{"rcl_pul_fk":%d,"rcl_quantity":%d,"rcl_numbers":%q}]`, a.last("purchase_lines", "pul"), units, numbers)
	}
	a.does("receive_purchase", "purchases", pur, more, 200)
	return a.last("receipts", "rcp")
}

// sells delivers goods and gives the invoice.
func (a *suite) sells(customer, product, units int, numbers string) int {
	a.t.Helper()
	o := a.add("orders", fmt.Sprintf(`{"sor_name":"Things","sor_acc_fk":%d,"order_lines":[{"sol_prd_fk":%d,"sol_quantity":%d,"sol_price":100}]}`, customer, product, units))
	a.does("book_order", "orders", o, "", 200)
	a.does("release_order", "orders", o, "", 200)
	more := `"dlv_date":"2026-12-11"`
	if numbers != "" {
		more += fmt.Sprintf(`,"delivery_lines":[{"dll_sol_fk":%d,"dll_quantity":%d,"dll_numbers":%q}]`, a.last("order_lines", "sol"), units, numbers)
	}
	a.does("deliver_order", "orders", o, more, 200)
	return a.last("invoices", "inv")
}
func (a *suite) credits(invoice int) int {
	a.t.Helper()
	a.does("credit_invoice", "invoices", invoice, `"crd_date":"2026-12-12","crd_reason":"Sent back"`, 200)
	return a.last("credits", "crd")
}
func (a *suite) sendsBack(receipt int) int {
	a.t.Helper()
	a.does("return_receipt", "receipts", receipt, `"ret_date":"2026-12-12","ret_reason":"Broken"`, 200)
	return a.last("returns", "ret")
}
func (a *suite) onHand(number string) (n float64) {
	for _, x := range a.rows("lots") {
		if x["lot_name"] == number {
			n += x["lot_onhand"].(float64)
		}
	}
	return
}

// An invoice that was credited after another credit had paid it is open again
// when that use is taken back. Its credit note already took back the sale.
func TestUndoneUseLeavesOneCredit(t *testing.T) {
	a := easy(t)
	c := a.client("Two invoices")
	bill := func() int {
		id := a.add("invoices", fmt.Sprintf(`{"inv_name":"Work","inv_acc_fk":%d,"invoice_lines":[{"ivl_name":"Work","ivl_quantity":1,"ivl_price":100}]}`, c))
		a.does("post_invoice", "invoices", id, "", 200)
		return id
	}
	one, two := bill(), bill()
	a.does("collect_invoice", "invoices", one, `"pay_amount":100,"pay_date":"2026-12-12","pay_reference":"P-1"`, 200)
	sold := a.account(4000)
	first := a.credits(one)
	a.does("use_credit", "credits", first, fmt.Sprintf(`"cru_inv_paid_fk":%d,"cru_date":"2026-12-12"`, two), 200)
	second := a.credits(two)
	a.does("undo_credit_use", "credit_uses", a.last("credit_uses", "cru"), "", 200)
	has(t, a.does("void_invoice", "invoices", two, "", 409), "has a credit note")
	a.moved(4000, sold, 200)
	a.does("use_credit", "credits", second, fmt.Sprintf(`"cru_inv_paid_fk":%d,"cru_date":"2026-12-12"`, two), 200)
	a.is("closed", a.row("invoices", two)["inv_status"], "Paid")
	a.is("left", a.row("credits", first)["crd_balance"], 100.0)
	a.receivablesHold()
}

// A serial number that was received once more has moved on.
func TestUndoneReturnOfNumberReceivedAgain(t *testing.T) {
	a := easy(t)
	p, c := a.thing("Drill", "Serial"), a.client("Driller")
	back := a.sendsBack(a.takes(p, 1, 10, "SN-1"))
	again := a.takes(p, 1, 10, "SN-1")
	has(t, a.does("undo_return", "returns", back, "", 422), "SN-1", "Undo what came later first")
	a.is("in stock", a.onHand("SN-1"), 1.0)
	inv := a.sells(c, p, 1, "SN-1")
	has(t, a.does("undo_return", "returns", back, "", 422), "SN-1")
	a.is("at the customer", a.onHand("SN-1"), 0.0)

	// The later ones can be undone, each from the last one back.
	crd := a.credits(inv)
	a.does("undo_credit", "credits", crd, "", 200)
	a.credits(inv)
	later := a.sendsBack(again)
	a.does("undo_return", "returns", later, "", 200)
	a.is("in stock", a.onHand("SN-1"), 1.0)
	a.stockAgrees()
}

// Goods that failed an inspection come back as they left, still on hold.
func TestUndoneReturnOfRejectedGoods(t *testing.T) {
	a := easy(t)
	for i, rejected := range []bool{false, true} {
		p := a.thing(fmt.Sprint("Lamp", i), "None")
		a.does("check_product", "products", p, `"prd_cpl_receipt_fk":4,"prd_cpl_work_fk":null,"prd_cpl_delivery_fk":null`, 200)
		r := a.takes(p, 5, 10, "")
		check := a.last("inspections", "ins")
		held := func(units float64) {
			t.Helper()
			for _, x := range a.rows("bins") {
				if x["bin_prd_fk"] == float64(p) {
					a.is("on hand", x["bin_onhand"], units)
					a.is("held", x["bin_held"], units)
					a.is("spare", x["bin_spare"], 0.0)
				}
			}
		}
		if rejected {
			a.does("reject_inspection", "inspections", check, `"prb_quantity":5,"prb_name":"Bent","prb_severity":"Major"`, 200)
		}
		held(5)
		back := a.sendsBack(r)
		held(0)
		a.does("undo_return", "returns", back, "", 200)
		held(5)
	}
	a.stockAgrees()
	a.payablesAgree()
}

// Goods leave at the cost they came back at, as far as that is still there.
func TestUndoneCreditAfterPriceChange(t *testing.T) {
	a := easy(t)
	c := a.client("Buyer")
	for i, x := range []struct {
		first, second float64
		sold          int
		worth         float64
	}{{10, 20, 3, 0}, {20, 10, 3, 0}, {30, 1, 5, 5.75}, {10, 20, 2, 30}} {
		p := a.thing(fmt.Sprint("Chair", i), "None")
		a.takes(p, 3, x.first, "")
		crd := a.credits(a.sells(c, p, 3, ""))
		a.takes(p, 3, x.second, "")
		a.sells(c, p, x.sold, "")
		if i == 2 {
			// Too few are left to give back all three.
			a.does("undo_credit", "credits", crd, "", 422)
			a.takes(p, 3, 2.5, "")
		}
		stock, cost := a.account(1200), a.account(5000)
		was := a.row("products", p)["prd_worth"].(float64)
		a.does("undo_credit", "credits", crd, "", 200)
		now := a.row("products", p)["prd_worth"].(float64)
		a.is(fmt.Sprint("worth ", i), fmt.Sprintf("%.2f", now), fmt.Sprintf("%.2f", x.worth))
		a.moved(1200, stock, now-was)
		a.moved(5000, cost, was-now)
		a.stockAgrees()
	}
}

// Only the machine that this credit note took out of service is used again.
func TestUndoneCreditOfEquipment(t *testing.T) {
	a := easy(t)
	p, c := a.thing("Pump", "Serial"), a.client("Waterworks")
	a.takes(p, 2, 10, "SN-1, SN-2")
	state := func(want ...string) {
		t.Helper()
		var got []string
		for _, x := range a.rows("equipment") {
			if x["eqp_prd_fk"] == float64(p) {
				got = append(got, fmt.Sprint(x["eqp_status"]))
			}
		}
		a.is("equipment", fmt.Sprint(got), fmt.Sprint(want))
	}
	first := a.credits(a.sells(c, p, 1, "SN-1"))
	second := a.credits(a.sells(c, p, 1, "SN-1"))
	state("Retired", "Retired")
	a.does("undo_credit", "credits", first, "", 200)
	state("In use", "Retired")
	a.does("undo_credit", "credits", second, "", 422)
	a.credits(int(a.row("credits", first)["crd_inv_fk"].(float64)))
	a.does("undo_credit", "credits", second, "", 200)
	state("Retired", "In use")

	// Taken out of service by hand, it stays out.
	inv := a.sells(c, p, 1, "SN-2")
	a.does("retire_equipment", "equipment", a.last("equipment", "eqp"), "", 200)
	a.does("undo_credit", "credits", a.credits(inv), "", 200)
	state("Retired", "In use", "Retired")
}

// The entry of a used credit goes back with the use, and not on its own.
func TestUndoneUseAndItsEntry(t *testing.T) {
	apart(t)
	a := currencies(t)
	a.rate("EUR", "2026-12-01", 1.1)
	a.rate("EUR", "2026-12-10", 1.2)
	c := a.add("accounts", `{"acc_name":"Euro","acc_usr_owner_fk":1,"acc_currency":"EUR"}`)
	bill := func(day string) int {
		id := a.add("invoices", fmt.Sprintf(`{"inv_name":"Work","inv_acc_fk":%d,"inv_issued":%q,"invoice_lines":[{"ivl_name":"Work","ivl_quantity":1,"ivl_price":100}]}`, c, day))
		a.does("post_invoice", "invoices", id, "", 200)
		return id
	}
	one, two := bill("2026-12-02"), bill("2026-12-11")
	a.does("collect_invoice", "invoices", one, `"pay_amount":100,"pay_date":"2026-12-02","pay_reference":"P-1"`, 200)
	a.does("use_credit", "credits", a.credits(one), fmt.Sprintf(`"cru_inv_paid_fk":%d,"cru_date":"2026-12-12"`, two), 200)
	entry := a.last("postings", "jrn")
	a.is("entry", a.row("postings", entry)["jrn_cru_fk"], float64(a.last("credit_uses", "cru")))
	has(t, a.does("reverse_entry", "postings", entry, "", 409), "belongs to a document")
	a.does("undo_credit_use", "credit_uses", a.last("credit_uses", "cru"), "", 200)
	a.currenciesAgree()
}

// What undoes a document never comes before the document.
func TestUndoneCreditOfNextMonth(t *testing.T) {
	a := easy(t)
	p, c := a.thing("Desk", "None"), a.client("Planner")
	receipt := a.takes(p, 2, 10, "")
	inv := a.sells(c, p, 1, "")
	months := func() string {
		out := ""
		for _, m := range []string{"2026-12", "2027-01"} {
			x := a.statement("income", m)
			out += fmt.Sprintf("%.2f %.2f, ", x["Income"], x["Expense"])
		}
		return out
	}
	was := months()
	a.does("credit_invoice", "invoices", inv, `"crd_date":"2027-01-20","crd_reason":"Agreed for January"`, 200)
	a.does("undo_credit", "credits", a.last("credits", "crd"), "", 200)
	a.is("months", months(), was)
	a.is("entry", a.row("postings", a.last("postings", "jrn"))["jrn_date"], "2027-01-20")
	a.is("goods", a.row("movements", a.last("movements", "mov"))["mov_date"], "2027-01-20")
	a.does("return_receipt", "receipts", receipt, fmt.Sprintf(`"ret_date":"2027-01-10","ret_reason":"Broken","return_lines":[{"rtl_rcl_fk":%d,"rtl_quantity":1,"rtl_returned":1}]`, a.last("receipt_lines", "rcl")), 200)
	a.does("undo_return", "returns", a.last("returns", "ret"), "", 200)
	a.is("entry", a.row("postings", a.last("postings", "jrn"))["jrn_date"], "2027-01-10")
	a.stockAgrees()
}

// A tax return that was opened again keeps its own entries.
func TestReopenedReturnComesFirst(t *testing.T) {
	a := easy(t)
	c := a.client("Taxed")
	code := a.add("tax_codes", `{"txc_name":"Ten","txc_rate":10}`)
	for _, x := range []string{"2026-11-10", "2026-12-10"} {
		inv := a.add("invoices", fmt.Sprintf(`{"inv_name":"Work","inv_acc_fk":%d,"inv_issued":%q,"invoice_lines":[{"ivl_name":"Work","ivl_quantity":1,"ivl_price":1000,"ivl_txc_fk":%d}]}`, c, x, code))
		a.does("post_invoice", "invoices", inv, "", 200)
	}
	november := a.last("tax_returns", "txr")
	a.does("file_return", "tax_returns", november, `"txr_filed":"2026-12-05"`, 200)
	december := a.add("tax_returns", `{"txr_name":"Early December","txr_until":"2026-12-15"}`)
	a.does("file_return", "tax_returns", december, `"txr_filed":"2026-12-16"`, 200)
	one, two := a.row("tax_returns", november)["txr_net"], a.row("tax_returns", december)["txr_net"]
	a.does("reopen_return", "tax_returns", november, "", 200)
	a.does("reopen_return", "tax_returns", december, "", 200)
	has(t, a.does("file_return", "tax_returns", december, `"txr_filed":"2026-12-22"`, 409), fmt.Sprintf("TXR-%d comes first", november))
	has(t, a.get(fmt.Sprintf("/tax_returns/%d", november)), "This return was opened again")
	a.does("file_return", "tax_returns", november, `"txr_filed":"2026-12-22"`, 200)
	a.does("file_return", "tax_returns", december, `"txr_filed":"2026-12-22"`, 200)
	a.is("November", a.row("tax_returns", november)["txr_net"], one)
	a.is("December", a.row("tax_returns", december)["txr_net"], two)
	a.taxAgrees()
	a.balancesAgree()
}

// The figures of a month that is closed stay what they were.
func TestUndoneCreditOfClosedMonth(t *testing.T) {
	a := easy(t)
	inv := a.add("invoices", fmt.Sprintf(`{"inv_name":"Work","inv_acc_fk":%d,"inv_issued":"2026-11-10","invoice_lines":[{"ivl_name":"Work","ivl_quantity":1,"ivl_price":1000}]}`, a.client("Closed")))
	a.does("post_invoice", "invoices", inv, "", 200)
	sales := func(month string) string { return a.get("/api/analyses/sales?period=" + month + "&format=csv") }
	before := sales("2026-12")
	a.does("credit_invoice", "invoices", inv, `"crd_date":"2026-11-20","crd_reason":"Agreed"`, 200)
	a.do(http.MethodPost, "/api/periods", `{"per_name":"To November","per_end":"2026-11-30"}`, 200)
	november, spent := sales("2026-11"), a.get("/api/analyses/spending?period=2026-11&format=csv")
	a.does("undo_credit", "credits", a.last("credits", "crd"), "", 200)
	a.is("November", sales("2026-11"), november)
	a.is("spending", a.get("/api/analyses/spending?period=2026-11&format=csv"), spent)
	if now := sales("2026-12"); now == before || !strings.Contains(now, "Closed") {
		t.Fatalf("December does not show it:\n%.600s", now)
	}
}

// A count that was put right is no reason to refuse a number that comes back.
func TestUndoneAfterCorrectedCount(t *testing.T) {
	a := easy(t)
	c := a.client("Counted")
	count := func(p, n int, numbers string) {
		t.Helper()
		a.does("count_stock", "products", p, fmt.Sprintf(`"cnt_whs_fk":1,"cnt_quantity":%d,"cnt_numbers":%q,"cnt_price":10,"cnt_date":"2026-12-12","cnt_reason":"Count"`, n, numbers), 200)
	}
	p := a.thing("Scale", "Serial")
	a.takes(p, 2, 10, "SC-1, SC-2")
	inv := a.sells(c, p, 1, "SC-1")
	count(p, 2, "SC-1, SC-2")
	a.does("credit_invoice", "invoices", inv, `"crd_date":"2026-12-12","crd_reason":"Sent back"`, 422)
	count(p, 1, "SC-2")
	a.does("undo_credit", "credits", a.credits(inv), "", 200)
	a.is("sold", a.onHand("SC-1"), 0.0)

	p = a.thing("Meter", "Serial")
	r := a.takes(p, 1, 10, "ME-1")
	a.takes(p, 1, 10, "ME-2")
	back := a.sendsBack(r)
	count(p, 2, "ME-1, ME-2")
	count(p, 1, "ME-2")
	a.does("undo_return", "returns", back, "", 200)
	a.is("back", a.onHand("ME-1"), 1.0)
	a.stockAgrees()
	a.numbersAgree()
}

// The sales figures take the cost at which goods left again, as the books do.
func TestUndoneCreditCostInSales(t *testing.T) {
	a := easy(t)
	p, c := a.thing("Lamp", "None"), a.client("Cost of sales")
	was := a.ledgers()[5000]
	a.takes(p, 3, 10, "")
	crd := a.credits(a.sells(c, p, 3, ""))
	a.takes(p, 3, 20, "")
	a.sells(c, p, 3, "")
	a.does("undo_credit", "credits", crd, "", 200)
	cost := fmt.Sprintf("%.2f", a.ledgers()[5000]-was)
	a.is("ledger", cost, "90.00")
	line := regexp.MustCompile(`(?m)^Cost of sales,.*$`).FindString(a.get("/api/analyses/sales?period=2026-12&format=csv"))
	if !strings.Contains(line, ","+cost+",") {
		t.Fatal("other cost in the sales figures: ", line)
	}
}

// Entries of documents are not reversed by hand, whichever document it is.
func TestEntriesStayWithTheirDocument(t *testing.T) {
	a := easy(t)
	tried := map[string]bool{}
	for _, x := range a.rows("postings") {
		for k, v := range x {
			if strings.HasSuffix(k, "_fk") && v != nil && !tried[k] {
				tried[k] = true
				has(t, a.does("reverse_entry", "postings", int(x["jrn_id"].(float64)), "", 409), "Undo that document")
			}
		}
	}
	for _, k := range []string{"jrn_ast_fk", "jrn_dfr_fk", "jrn_pyr_fk"} {
		if !tried[k] {
			t.Error("no entry with", k)
		}
	}
}

// A return that was filed on a later day is opened again from that day on.
func TestReopenedReturnOfLaterDay(t *testing.T) {
	a := easy(t)
	r := a.last("tax_returns", "txr")
	a.does("file_return", "tax_returns", r, `"txr_filed":"2027-01-10"`, 200)
	a.does("reopen_return", "tax_returns", r, "", 200)
	a.is("day", a.row("postings", a.last("postings", "jrn"))["jrn_date"], "2027-01-10")
}

// Equipment of before the upgrade does not say which credit note it came back
// with. Taking that credit note back still puts it back in use.
func TestUndoneCreditOfBeforeUpgrade(t *testing.T) {
	apart(t)
	if os.Getenv("BK_COMMERCE_DB") != "" {
		t.Skip("changes the file of the workspace")
	}
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: demo(t), File: filepath.Join(t.TempDir(), "state.json"), Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "finance", User: 4, Role: "finance", Secret: "finance"}}}
	a := open(t, o)
	a.token = "admin"
	p, c := a.thing("Pump", "Serial"), a.client("Waterworks")
	a.takes(p, 1, 10, "SN-1")
	crd := a.credits(a.sells(c, p, 1, "SN-1"))
	eqp := a.last("equipment", "eqp")
	a.is("before", a.row("equipment", eqp)["eqp_status"], "Retired")
	b, e := os.ReadFile(o.File)
	if e != nil {
		t.Fatal(e)
	}
	b = regexp.MustCompile(`"unmarked":\s*0`).ReplaceAll(b, []byte(`"unmarked":1`))
	b = regexp.MustCompile(`"crd_fk":\s*\d+,(\s*"[a-z_]+":[^{}]*"status":\s*"Retired")`).ReplaceAll(b, []byte(`"crd_fk":null,$1`))
	o.File = filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(o.File, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a = open(t, o)
	a.token = "admin"
	a.is("unmarked", a.row("credits", crd)["crd_unmarked"], 1.0)
	a.is("link", a.row("equipment", eqp)["eqp_crd_fk"], nil)
	a.does("undo_credit", "credits", crd, "", 200)
	a.is("after", a.row("equipment", eqp)["eqp_status"], "In use")
}
