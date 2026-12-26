package erp_test

import (
	"fmt"
	"math"
	"os"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// ledgers gives the balance of every ledger account that has one.
func (a *suite) ledgers() map[float64]float64 {
	a.t.Helper()
	out := map[float64]float64{}
	for _, x := range a.rows("posting_lines") {
		out[x["jln_lac_fk"].(float64)] += x["jln_debit"].(float64) - x["jln_credit"].(float64)
	}
	return out
}

func (a *suite) sameBooks(what string, was map[float64]float64) {
	a.t.Helper()
	now := a.ledgers()
	for _, of := range []map[float64]float64{was, now} {
		for k := range of {
			if math.Abs(was[k]-now[k]) > .001 {
				a.t.Fatalf("%s: account %v was %.2f and is %.2f", what, k, was[k], now[k])
			}
		}
	}
}

// What was a mistake can be taken back, and nothing is left of it in the
// books, the stock, or what people owe.
func TestTakenBack(t *testing.T) {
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
	number := func(route, id, key string) float64 { t.Helper(); return a.entry(route, id)[key].(float64) }
	// A credit with goods, on an invoice that is still open.
	books, worth := a.ledgers(), a.stockAgrees()
	a.perform("credit_invoice", "invoices", "4", `,"crd_date":"2026-12-21","crd_reason":"Arrived broken","credit_lines":[{"crl_ivl_fk":9,"crl_quantity":4,"crl_returned":3}]`, 200)
	a.perform("undo_credit", "credits", "3", "", 200)
	a.sameBooks("a credit taken back", books)
	a.is("stock", a.stockAgrees(), worth)
	a.is("credited", number("invoices", "4", "inv_credited"), 0.0)
	a.is("state", a.entry("credits", "3")["crd_status"], "Taken back")
	has(t, a.get("/credits/3"), "Taken back")
	has(t, a.get("/deliveries/4"), "Rugged tablet")
	has(t, a.perform("undo_credit", "credits", "3", "", 409), "used on first")
	agree()

	// All of it, which closed the invoice. It opens again, and what is
	// credited after that adds up to the cent.
	a.perform("credit_invoice", "invoices", "4", `,"crd_date":"2026-12-21","crd_reason":"Arrived broken","credit_lines":[{"crl_ivl_fk":9,"crl_quantity":3,"crl_returned":0}]`, 200)
	a.perform("credit_invoice", "invoices", "4", `,"crd_date":"2026-12-21","crd_reason":"All of it"`, 200)
	a.is("state", a.entry("invoices", "4")["inv_status"], "Credited")
	a.perform("undo_credit", "credits", "4", "", 200)
	a.is("state", a.entry("invoices", "4")["inv_status"], "Open")
	agree()
	a.perform("credit_invoice", "invoices", "4", `,"crd_date":"2026-12-21","crd_reason":"All of it"`, 200)
	a.is("due", number("invoices", "4", "inv_balance"), 0.0)
	a.is("state", a.entry("invoices", "4")["inv_status"], "Credited")
	agree()

	// The use of a credit. The credit stays while it is used.
	books = a.ledgers()
	a.perform("use_credit", "credits", "2", `,"cru_inv_paid_fk":1,"cru_date":"2026-12-21"`, 200)
	a.perform("undo_credit", "credits", "2", "", 409)
	has(t, a.get("/credits/2"), "/api/actions/undo_credit_use")
	a.perform("undo_credit_use", "credit_uses", "1", "", 200)
	a.sameBooks("a use taken back", books)
	a.is("left", number("credits", "2", "crd_balance"), 922.45)
	a.is("used", number("invoices", "1", "inv_used"), 0.0)
	a.perform("undo_credit_use", "credit_uses", "1", "", 409)
	agree()
	a.perform("use_credit", "credits", "2", `,"cru_inv_paid_fk":1,"cru_date":"2026-12-21"`, 200)
	a.is("used", number("invoices", "1", "inv_used"), 922.45)
	a.perform("undo_credit_use", "credit_uses", "2", "", 200)
	a.perform("undo_credit", "credits", "2", "", 200)
	a.is("left", number("credits", "2", "crd_balance"), 0.0)
	agree()

	// A refund left the bank, so that credit stays.
	a.perform("credit_invoice", "invoices", "3", `,"crd_date":"2026-12-21","crd_reason":"Too much"`, 200)
	id := "7"
	a.perform("refund_credit", "credits", id, `,"pay_amount":100,"pay_date":"2026-12-21","pay_reference":"BACK"`, 200)
	has(t, a.perform("undo_credit", "credits", id, "", 409), "refunded stays")
	agree()

	// The same at the side of the suppliers.
	books = a.ledgers()
	a.perform("use_return", "returns", "1", `,"rtu_bil_paid_fk":4,"rtu_date":"2026-12-21"`, 200)
	a.perform("undo_return", "returns", "1", "", 409)
	has(t, a.get("/returns/1"), "/api/actions/undo_return_use")
	a.perform("undo_return_use", "return_uses", "1", "", 200)
	a.sameBooks("a use on a bill taken back", books)
	a.is("left", number("returns", "1", "ret_balance"), 180.0)
	agree()
	worth = a.stockAgrees()
	for _, x := range a.rows("receipts") {
		bill := false
		for _, y := range a.rows("bills") {
			bill = bill || y["bil_rcp_fk"] == x["rcp_id"] && y["bil_status"] == "Open"
		}
		if !bill {
			continue
		}
		receipt := id2(x["rcp_id"])
		before := len(a.rows("returns"))
		a.perform("return_receipt", "receipts", receipt, `,"ret_date":"2026-12-21","ret_reason":"Wrong colour"`, 200)
		a.is("returns", len(a.rows("returns")), before+1)
		back := id2(float64(before + 1))
		t.Log("receipt", receipt, a.entry("bills", id2(a.entry("returns", back)["ret_bil_fk"]))["bil_status"])
		agree()
		a.perform("undo_return", "returns", back, "", 200)
		a.is("bill", a.entry("bills", id2(a.entry("returns", back)["ret_bil_fk"]))["bil_status"], "Open")
		a.sameBooks("a return taken back", books)
		a.is("stock", a.stockAgrees(), worth)
		agree()
	}

	// A filed return opens again until something is paid.
	books = a.ledgers()
	free := 0
	for _, x := range a.rows("posting_lines") {
		if x["jln_txr_filed_fk"] == nil {
			free++
		}
	}
	tax := ""
	for _, x := range a.rows("tax_returns") {
		t.Log(x)
		if x["txr_status"] == "Draft" && x["txr_until"].(string) < "2026-12-21" {
			tax = id2(x["txr_id"])
		}
	}
	if tax == "" {
		a.do("POST", "/api/tax_returns", `{"txr_name":"November","txr_until":"2026-12-20"}`, 200)
		tax = id2(float64(len(a.rows("tax_returns"))))
	}
	a.perform("file_return", "tax_returns", tax, `,"txr_filed":"2026-12-21"`, 200)
	owed := number("tax_returns", tax, "txr_net")
	if owed == 0 {
		t.Fatal("nothing to file")
	}
	a.perform("reopen_return", "tax_returns", tax, "", 200)
	a.sameBooks("a filed return opened again", books)
	a.is("state", a.entry("tax_returns", tax)["txr_status"], "Draft")
	agree()
	a.perform("file_return", "tax_returns", tax, `,"txr_filed":"2026-12-21"`, 200)
	a.is("the same again", number("tax_returns", tax, "txr_net"), owed)
	kind := "remit_return"
	if owed < 0 {
		kind = "collect_return"
	}
	a.perform(kind, "tax_returns", tax, `,"pay_amount":1,"pay_date":"2026-12-21","pay_reference":"TAX"`, 200)
	has(t, a.perform("reopen_return", "tax_returns", tax, "", 409), "stays filed")
	agree()
}

func id2(v any) string { return fmt.Sprint(v) }

// Credits taken back in another order than they came leave no cent behind.
func TestTakenBackCents(t *testing.T) {
	apart(t)
	a := easy(t)
	code := a.add("tax_codes", `{"txc_name":"Odd 8.25%","txc_rate":8.25}`)
	for _, price := range []string{"33.35", "0.07", "12.47"} {
		inv := a.add("invoices", fmt.Sprintf(`{"inv_name":"Trays","inv_acc_fk":1,"invoice_lines":[{"ivl_name":"Tray","ivl_quantity":7,"ivl_price":%s,"ivl_discount":3.3,"ivl_lac_fk":4000,"ivl_txc_fk":%d}]}`, price, code))
		a.does("post_invoice", "invoices", inv, "", 200)
		amount := a.row("invoices", inv)["inv_amount"]
		line := a.last("invoice_lines", "ivl")
		credit := func(n int) int {
			a.does("credit_invoice", "invoices", inv, fmt.Sprintf(`"crd_date":"2026-12-21","crd_reason":"Less","credit_lines":[{"crl_ivl_fk":%d,"crl_quantity":%d,"crl_returned":0}]`, line, n), 200)
			a.receivablesHold()
			return a.last("credits", "crd")
		}
		undo := func(id int) { a.does("undo_credit", "credits", id, "", 200); a.receivablesHold() }
		first := credit(1)
		second := credit(2)
		third := credit(1)
		undo(first)
		credit(4)
		a.holds("invoices", inv, map[string]any{"inv_balance": 0, "inv_status": "Credited"})
		undo(third)
		undo(second)
		credit(3)
		a.holds("invoices", inv, map[string]any{"inv_balance": 0, "inv_status": "Credited"})
		for _, x := range a.rows("credits") {
			if x["crd_inv_fk"] == float64(inv) && x["crd_status"] == "Posted" {
				undo(int(x["crd_id"].(float64)))
			}
		}
		a.holds("invoices", inv, map[string]any{"inv_balance": amount, "inv_status": "Open"})
		a.balancesAgree()
		a.taxAgrees()
	}
}

// One delivery can leave from two warehouses. Goods that came back to both
// leave each of them again, and nothing happens when one has too few.
func TestTakenBackTwoWarehouses(t *testing.T) {
	a, as := trade(t)
	as("admin")
	order := a.released("Two depots", fmt.Sprintf(`{"sol_prd_fk":%d,"sol_quantity":20,"sol_price":150}`, dock))
	first := int(a.firstLine("orders", order, "order_lines")["sol_id"].(float64))
	a.does("split_order", "orders", order, fmt.Sprintf(`"spl_whs_fk":%d,"split_lines":[{"sll_sol_fk":%d,"sll_quantity":8}]`, reno, first), 200)
	a.does("deliver_order", "orders", order, `"dlv_date":"2026-12-23"`, 200)
	here, there := a.bin(dock, mainHouse), a.bin(dock, reno)
	invoice := a.last("invoices", "inv")
	a.does("credit_invoice", "invoices", invoice, `"crd_date":"2026-12-24","crd_reason":"All back"`, 200)
	credit := a.last("credits", "crd")
	if a.bin(dock, mainHouse) != here+12 || a.bin(dock, reno) != there+8 {
		t.Fatal(a.bin(dock, mainHouse), a.bin(dock, reno))
	}
	a.does("undo_credit", "credits", credit, "", 200)
	if a.bin(dock, mainHouse) != here || a.bin(dock, reno) != there {
		t.Fatal(a.bin(dock, mainHouse), a.bin(dock, reno))
	}
	a.placesAgreeAs(as, "admin")

	// The goods left Reno in the meantime, and the main warehouse has plenty.
	a.does("credit_invoice", "invoices", invoice, `"crd_date":"2026-12-24","crd_reason":"All back"`, 200)
	credit = a.last("credits", "crd")
	move := a.add("transfers", fmt.Sprintf(`{"trf_name":"To main","trf_whs_from_fk":%d,"trf_whs_to_fk":%d,"transfer_lines":[{"tfl_prd_fk":%d,"tfl_quantity":%v}]}`, reno, mainHouse, dock, a.bin(dock, reno)-3))
	as("ops")
	a.does("send_transfer", "transfers", move, `"trf_date":"2026-12-24"`, 200)
	as("admin")
	a.does("undo_credit", "credits", credit, "", 422)
	a.holds("credits", credit, map[string]any{"crd_status": "Posted"})
	if a.bin(dock, reno) != 3 || a.bin(dock, mainHouse) != here+12 {
		t.Fatal(a.bin(dock, mainHouse), a.bin(dock, reno))
	}
	a.placesAgreeAs(as, "admin")
}
