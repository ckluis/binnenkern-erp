package erp_test

import (
	"fmt"
	"math"
	"os"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// currenciesAgree proves the books in every currency. What an account holds in
// a currency is the sum of the open documents in it, and its value in the books
// is the sum of theirs. Every entry is in balance.
func (a *suite) currenciesAgree() {
	a.t.Helper()
	type at struct {
		account  float64
		currency string
	}
	foreign, home := map[at]float64{}, map[float64]float64{}
	entries, sum := map[any]float64{}, 0.0
	revalued := map[any]bool{}
	for _, p := range a.list("postings") {
		revalued[p["jrn_id"]] = p["jrn_rvl_fk"] != nil
	}
	code := func(v any) string {
		if text, _ := v.(string); text != "" {
			return text
		}
		return "USD"
	}
	for _, l := range a.list("posting_lines") {
		change, account := l["jln_change"].(float64), l["jln_lac_fk"].(float64)
		entries[l["jln_jrn_fk"]] += change
		sum += change
		if revalued[l["jln_jrn_fk"]] {
			continue
		}
		home[account] += change
		if n, ok := l["jln_foreign"].(float64); ok && code(l["jln_currency"]) != "USD" {
			foreign[at{account, code(l["jln_currency"])}] += n
		}
	}
	for id, n := range entries {
		if math.Abs(n) > .001 {
			a.t.Fatalf("entry %v is out of balance by %.2f", id, n)
		}
	}
	want, worth := map[at]float64{}, map[float64]float64{}
	add := func(account, sign float64, route, p, left string) {
		for _, x := range a.list(route) {
			status := x[p+"_status"]
			if status == "Void" || status == "Draft" || status == "Cancelled" {
				continue
			}
			if p == "pay" && (account == 1100) != (x["pay_acc_fk"] != nil) {
				continue
			}
			open, value := x[left].(float64), x[left+"_home"].(float64)
			if open == 0 && math.Abs(value) > .001 || code(x[p+"_currency"]) == "USD" && math.Abs(open-value) > .001 {
				a.t.Fatalf("%s %v has %.2f open, worth %.2f", route, x[p+"_id"], open, value)
			}
			if code(x[p+"_currency"]) != "USD" {
				want[at{account, code(x[p+"_currency"])}] += sign * open
			}
			worth[account] += sign * value
		}
	}
	add(1100, 1, "invoices", "inv", "inv_balance")
	add(1100, -1, "credits", "crd", "crd_balance")
	add(1100, -1, "payments", "pay", "pay_left")
	add(2000, -1, "bills", "bil", "bil_balance")
	add(2000, 1, "returns", "ret", "ret_balance")
	add(2000, 1, "payments", "pay", "pay_left")
	for _, account := range []float64{1100, 2000} {
		if math.Abs(home[account]-worth[account]) > .001 {
			a.t.Fatalf("account %.0f holds %.2f, its documents are worth %.2f", account, home[account], worth[account])
		}
	}
	for k, n := range foreign {
		if (k.account == 1100 || k.account == 2000) && math.Abs(n-want[k]) > .001 {
			a.t.Fatalf("account %v holds %.2f, its documents say %.2f", k, n, want[k])
		}
	}
	for k, n := range want {
		if math.Abs(n-foreign[k]) > .001 {
			a.t.Fatalf("documents say %.2f for %v, the account %.2f", n, k, foreign[k])
		}
	}
	days := map[at]float64{}
	for _, d := range a.list("currency_days") {
		days[at{d["cps_lac_fk"].(float64), d["cps_currency"].(string)}] += d["cps_foreign"].(float64)
	}
	for k, n := range foreign {
		if math.Abs(n-days[k]) > .001 {
			a.t.Fatalf("the days of %v add up to %.2f, the entries to %.2f", k, days[k], n)
		}
	}
	if math.Abs(sum) > .001 {
		a.t.Fatalf("the books are out of balance by %.2f", sum)
	}
}

func currencies(t *testing.T) *suite {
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
		{Login: "controller", User: 4, Role: "finance", Secret: "finance"},
		{Login: "purchasing", User: 3, Role: "buyer", Secret: "buyer"},
		{Login: "seller", User: 2, Role: "sales", Secret: "sales"},
	}
	a := open(t, o)
	a.token = "admin"
	return a
}

func (a *suite) rate(code, day string, worth float64) {
	a.t.Helper()
	a.add("rates", fmt.Sprintf(`{"rte_currency":%q,"rte_from":%q,"rte_worth":%v}`, code, day, worth))
}

func TestCurrencies(t *testing.T) {
	apart(t)
	a := currencies(t)
	a.currenciesAgree()
	customer := a.add("accounts", `{"acc_name":"Boulangerie Lune","acc_currency":"CHF","acc_usr_owner_fk":1}`)

	// Without a rate nothing can be billed.
	bill := func(day, lines string, status int) string {
		return a.do("POST", "/api/invoices", fmt.Sprintf(`{"inv_name":"Ovens","inv_acc_fk":%d,"inv_issued":%q,"invoice_lines":[%s]}`, customer, day, lines), status)
	}
	line := `{"ivl_name":"Oven","ivl_quantity":3,"ivl_price":333.33,"ivl_lac_fk":4000}`
	has(t, bill("2026-12-02", line, 422), "no exchange rate for CHF")
	a.rate("CHF", "2026-01-01", 1.1)
	a.rate("CHF", "2026-12-05", 1.2)
	inv := made(t, bill("2026-12-02", line, 200), "inv_id")
	a.holds("invoices", inv, map[string]any{"inv_currency": "CHF", "inv_worth": 1.1, "inv_amount": 999.99, "inv_home": 1099.99})
	a.does("post_invoice", "invoices", inv, "", 200)
	a.currenciesAgree()

	// A part arrives on the account in dollars. The bank booked 480.
	a.does("collect_invoice", "invoices", inv, `"pay_amount":400,"pay_date":"2026-12-08","pay_reference":"LUNE-1","pay_bnk_fk":1,"pay_got":478`, 200)
	pay := int(a.all("payments")[len(a.all("payments"))-1]["pay_id"].(float64))
	a.holds("payments", pay, map[string]any{"pay_currency": "CHF", "pay_worth": 1.2, "pay_home": 478, "pay_direct_home": 440, "pay_gain": 38.0})
	a.holds("invoices", inv, map[string]any{"inv_balance": 599.99, "inv_balance_home": 659.99})
	a.currenciesAgree()

	// A credit takes away value at the rate of the invoice.
	line1 := a.list("invoice_lines")
	last := line1[len(line1)-1]["ivl_id"].(float64)
	a.does("credit_invoice", "invoices", inv, fmt.Sprintf(`"crd_date":"2026-12-09","crd_reason":"One was damaged","credit_lines":[{"crl_ivl_fk":%v,"crl_quantity":1,"crl_returned":0}]`, last), 200)
	a.holds("invoices", inv, map[string]any{"inv_balance": 266.66})
	a.currenciesAgree()
	// Taken back and given again, it is the same to the cent.
	open := a.row("invoices", inv)["inv_balance_home"]
	a.does("undo_credit", "credits", a.last("credits", "crd"), "", 200)
	a.holds("invoices", inv, map[string]any{"inv_balance": 599.99, "inv_balance_home": 659.99})
	a.currenciesAgree()
	a.does("credit_invoice", "invoices", inv, fmt.Sprintf(`"crd_date":"2026-12-09","crd_reason":"One was damaged","credit_lines":[{"crl_ivl_fk":%v,"crl_quantity":1,"crl_returned":0}]`, last), 200)
	a.holds("invoices", inv, map[string]any{"inv_balance": 266.66, "inv_balance_home": open})
	a.currenciesAgree()

	// The rest and a deposit. The deposit pays the next invoice later.
	a.does("collect_account", "accounts", customer, `"pay_amount":500,"pay_date":"2026-12-10","pay_reference":"LUNE-2","pay_bnk_fk":1`, 200)
	deposit := a.last("payments", "pay")
	a.holds("payments", deposit, map[string]any{"pay_advance": 233.34, "pay_advance_home": 280.01, "pay_home": 600, "pay_left": 233.34})
	a.holds("invoices", inv, map[string]any{"inv_status": "Paid", "inv_balance_home": 0})
	a.currenciesAgree()
	a.rate("CHF", "2026-12-12", 1.25)
	next := made(t, bill("2026-12-12", `{"ivl_name":"Tray","ivl_quantity":7,"ivl_price":12.35,"ivl_lac_fk":4000,"ivl_txc_fk":2}`, 200), "inv_id")
	a.does("post_invoice", "invoices", next, "", 200)
	a.does("use_deposit", "payments", deposit, fmt.Sprintf(`"dpu_inv_paid_fk":%d,"dpu_date":"2026-12-13"`, next), 200)
	a.currenciesAgree()
	a.does("refund_deposit", "payments", deposit, `"pay_amount":100,"pay_date":"2026-12-14","pay_reference":"LUNE-3","pay_bnk_fk":1`, 200)
	a.currenciesAgree()

	// An invoice in another currency cannot take this deposit.
	has(t, a.does("use_deposit", "payments", deposit, `"dpu_inv_paid_fk":5,"dpu_date":"2026-12-14"`, 409), "no invoice to choose")

	// A supplier, from the purchase to the payment, with a return.
	supplier := a.add("suppliers", `{"sup_name":"Atelier Nord","sup_category":"Parts","sup_city":"Lille","sup_currency":"EUR","sup_reclaim":true}`)
	a.rate("EUR", "2026-01-01", 1.07)
	a.token = "buyer"
	pur := a.add("purchases", fmt.Sprintf(`{"pur_name":"Sensors","pur_sup_fk":%d,"purchase_lines":[{"pul_prd_fk":8,"pul_name":"Tablet","pul_quantity":7,"pul_price":33.33,"pul_txc_fk":2}]}`, supplier))
	a.token = "admin"
	a.does("approve_purchase", "purchases", pur, "", 200)
	a.does("receive_purchase", "purchases", pur, `"rcp_date":"2026-12-10","rcp_reference":"AN-1"`, 200)
	a.currenciesAgree()
	rcp, bil := a.last("receipts", "rcp"), a.last("bills", "bil")
	a.rate("EUR", "2026-12-11", 1.13)
	part := a.last("receipt_lines", "rcl")
	a.does("return_receipt", "receipts", rcp, fmt.Sprintf(`"ret_date":"2026-12-11","ret_reason":"Broken","return_lines":[{"rtl_rcl_fk":%d,"rtl_quantity":2,"rtl_returned":2}]`, part), 200)
	a.currenciesAgree()
	a.does("undo_return", "returns", a.last("returns", "ret"), "", 200)
	a.currenciesAgree()
	a.does("return_receipt", "receipts", rcp, fmt.Sprintf(`"ret_date":"2026-12-11","ret_reason":"Broken","return_lines":[{"rtl_rcl_fk":%d,"rtl_quantity":2,"rtl_returned":2}]`, part), 200)
	a.currenciesAgree()
	a.does("settle_bill", "bills", bil, `"pay_amount":50,"pay_date":"2026-12-12","pay_reference":"NORD-1","pay_bnk_fk":1`, 200)
	a.currenciesAgree()
	a.does("settle_supplier", "suppliers", supplier, `"pay_amount":300,"pay_date":"2026-12-13","pay_reference":"NORD-2","pay_bnk_fk":1`, 200)
	a.currenciesAgree()
	a.holds("bills", bil, map[string]any{"bil_status": "Paid", "bil_balance_home": 0})

	// An account in euros at a bank.
	held := a.add("ledger", `{"lac_name":"Euro account","lac_type":"Asset","lac_currency":"EUR"}`)
	bank := a.add("banks", fmt.Sprintf(`{"bnk_name":"Euro account","bnk_lac_fk":%d,"bnk_opening":0,"bnk_start":"2026-12-01"}`, held))
	has(t, a.does("refund_deposit", "payments", deposit, fmt.Sprintf(`"pay_amount":10,"pay_date":"2026-12-14","pay_reference":"LUNE-4","pay_bnk_fk":%d`, bank), 422), "in another currency")
	advance := a.last("payments", "pay")
	a.does("refund_advance", "payments", advance, fmt.Sprintf(`"pay_amount":20,"pay_date":"2026-12-14","pay_reference":"NORD-3","pay_bnk_fk":%d`, bank), 200)
	a.currenciesAgree()
	a.do("POST", "/api/bank_lines", fmt.Sprintf(`{"bkl_bnk_fk":%d,"bkl_date":"2026-12-15","bkl_text":"NORD-3","bkl_amount":20}`, bank), 200)
	a.do("POST", "/api/bank_lines", fmt.Sprintf(`{"bkl_bnk_fk":%d,"bkl_date":"2026-12-15","bkl_text":"Fee","bkl_amount":-3.5}`, bank), 200)
	fee := a.last("bank_lines", "bkl")
	a.does("match_line", "bank_lines", fee-1, "", 200)
	a.does("book_line", "bank_lines", fee, `"bkl_lac_booked_fk":6000,"bkl_booked":"2026-12-15"`, 200)
	a.holds("banks", bank, map[string]any{"bnk_balance": 16.5, "bnk_currency": "EUR"})
	a.currenciesAgree()
	a.bankAgrees()
	a.balancesAgree()
	a.statementsAgree()

	// Money moves between accounts in two currencies. The amount in euros has to
	// be there, with the sign of its side.
	move := func(foreign string, status int) string {
		return a.do("POST", "/api/postings", fmt.Sprintf(`{"jrn_name":"To the euro account","jrn_date":"2026-12-16","posting_lines":[{"jln_lac_fk":%d,"jln_debit":565%s},{"jln_lac_fk":1000,"jln_credit":565}]}`, held, foreign), status)
	}
	has(t, move("", 422), "also has the amount in that currency")
	has(t, move(`,"jln_foreign":-500`, 422), "below zero for a credit")
	has(t, move(`,"jln_foreign":500`, 200), `"jln_currency":"EUR"`, `"jln_own":500`)
	a.currenciesAgree()

	// A draft is voided, a paid invoice is credited, and the credit is used and
	// paid back at another rate. Yen have no cents.
	void := made(t, bill("2026-12-12", line, 200), "inv_id")
	a.does("post_invoice", "invoices", void, "", 200)
	a.does("void_invoice", "invoices", void, "", 200)
	a.currenciesAgree()
	paid := made(t, bill("2026-12-05", line, 200), "inv_id")
	a.does("post_invoice", "invoices", paid, "", 200)
	a.does("collect_invoice", "invoices", paid, `"pay_amount":999.99,"pay_date":"2026-12-12","pay_reference":"LUNE-8","pay_bnk_fk":1`, 200)
	a.does("credit_invoice", "invoices", paid, fmt.Sprintf(`"crd_date":"2026-12-13","crd_reason":"Two were damaged","credit_lines":[{"crl_ivl_fk":%d,"crl_quantity":2,"crl_returned":0}]`, a.last("invoice_lines", "ivl")), 200)
	credit := a.last("credits", "crd")
	a.holds("credits", credit, map[string]any{"crd_currency": "CHF", "crd_balance": 666.66, "crd_balance_home": 799.99})
	a.currenciesAgree()
	small := made(t, bill("2026-12-13", `{"ivl_name":"Tray","ivl_quantity":3,"ivl_price":33.35,"ivl_lac_fk":4000}`, 200), "inv_id")
	a.does("post_invoice", "invoices", small, "", 200)
	a.does("use_credit", "credits", credit, fmt.Sprintf(`"cru_inv_paid_fk":%d,"cru_date":"2026-12-14"`, small), 200)
	a.holds("invoices", small, map[string]any{"inv_status": "Paid", "inv_balance_home": 0})
	a.currenciesAgree()
	// The difference in the rate leaves the books with the use.
	a.does("undo_credit_use", "credit_uses", a.last("credit_uses", "cru"), "", 200)
	a.holds("invoices", small, map[string]any{"inv_status": "Open", "inv_balance": 100.05})
	a.holds("credits", credit, map[string]any{"crd_balance": 666.66, "crd_balance_home": 799.99})
	a.currenciesAgree()
	a.does("use_credit", "credits", credit, fmt.Sprintf(`"cru_inv_paid_fk":%d,"cru_date":"2026-12-14"`, small), 200)
	a.holds("invoices", small, map[string]any{"inv_status": "Paid", "inv_balance_home": 0})
	a.currenciesAgree()
	a.does("refund_credit", "credits", credit, `"pay_amount":566.61,"pay_date":"2026-12-15","pay_reference":"LUNE-9","pay_bnk_fk":1`, 200)
	a.holds("credits", credit, map[string]any{"crd_balance": 0, "crd_balance_home": 0})
	a.currenciesAgree()
	a.rate("JPY", "2026-01-01", 0.0064)
	tokyo := a.add("accounts", `{"acc_name":"Kissa Aoi","acc_currency":"JPY","acc_usr_owner_fk":1}`)
	yen := func(price string, status int) string {
		return a.do("POST", "/api/invoices", fmt.Sprintf(`{"inv_name":"Trays","inv_acc_fk":%d,"inv_issued":"2026-12-12","invoice_lines":[{"ivl_name":"Tray","ivl_quantity":3,"ivl_price":%s,"ivl_lac_fk":4000}]}`, tokyo, price), status)
	}
	yen("1200.5", 422)
	trays := made(t, yen("1201", 200), "inv_id")
	a.does("post_invoice", "invoices", trays, "", 200)
	a.holds("invoices", trays, map[string]any{"inv_amount": 3603, "inv_home": 23.06})
	has(t, a.get(fmt.Sprintf("/invoices/%d", trays)), "¥3,603")
	a.currenciesAgree()

	// Documents fix the currency of a customer, a supplier and an account.
	for route, id := range map[string]int{"accounts": customer, "suppliers": supplier, "ledger": held} {
		p := map[string]string{"accounts": "acc", "suppliers": "sup", "ledger": "lac"}[route]
		has(t, a.do("PATCH", fmt.Sprintf("/api/%s/%d", route, id), fmt.Sprintf(`{"%s_version":%v,"%s_currency":"GBP"}`, p, a.row(route, id)[p+"_version"], p), 422), "already")
	}

	// The end of the month. The entry is taken back on the next day.
	before := a.account(7150)
	a.does("revalue", "company", 1, `"rvl_date":"2026-12-20"`, 200)
	first := a.row("revaluations", a.last("revaluations", "rvl"))
	a.currenciesAgree()
	if a.account(7150) != before {
		t.Fatal("the entry of the next day is missing")
	}
	a.does("revalue", "company", 1, `"rvl_date":"2026-12-20"`, 200)
	again := a.row("revaluations", a.last("revaluations", "rvl"))
	if again["rvl_result"] != 0.0 || first["rvl_result"] == 0.0 {
		t.Fatalf("revalued by %v and then by %v", first["rvl_result"], again["rvl_result"])
	}
	for _, page := range []string{"/revaluations", "/revaluations/1", "/rates", "/aging", "/aging?side=suppliers", "/banks", fmt.Sprintf("/banks/%d", bank), fmt.Sprintf("/accounts/%d", customer), fmt.Sprintf("/aging/%d", customer), fmt.Sprintf("/suppliers/%d", supplier), fmt.Sprintf("/invoices/%d", inv), "/invoices", "/bills", "/payments", "/home", "/periods", fmt.Sprintf("/app/print/invoices/%d", next), fmt.Sprintf("/app/print/accounts/%d", customer)} {
		without(t, a.get(page), "no value")
	}
	has(t, a.get(fmt.Sprintf("/invoices/%d", next)), "CHF")
}

func (a *suite) last(route, p string) int {
	a.t.Helper()
	top := 0.0
	for _, x := range a.list(route) {
		top = max(top, x[p+"_id"].(float64))
	}
	return int(top)
}

// Sales picks products, and each line brings the account of its product. The
// form leaves the accounts out, and an account that was chosen stays.
func TestLinesWithoutAccounts(t *testing.T) {
	apart(t)
	a := currencies(t)
	a.token = "sales"
	lacks(t, a.get("/create?resource=quotes"), ">Income account</th>", "[qul_lac_fk]")
	lacks(t, a.get("/create?resource=orders"), ">Income account</th>")
	id := a.add("quotes", `{"quo_name":"Pilot","quo_acc_fk":9,"quote_lines":[{"qul_prd_fk":5,"qul_name":"Onboarding","qul_quantity":2,"qul_price":180},{"qul_name":"Travel","qul_quantity":1,"qul_price":90}]}`)
	line := func(i int) map[string]any {
		var x struct {
			Lines []map[string]any `json:"quote_lines"`
		}
		a.read(fmt.Sprintf("/api/quotes/%d", id), &x)
		return x.Lines[i]
	}
	if line(0)["qul_lac_fk"] != 4200.0 || line(1)["qul_lac_fk"] != 4000.0 {
		t.Fatal(line(0), line(1))
	}
	a.token = "admin"
	has(t, a.get("/create?resource=quotes"), ">Income account</th>", "[qul_lac_fk]")
	a.token = "sales"
	a.do("PATCH", fmt.Sprintf("/api/quotes/%d", id), fmt.Sprintf(`{"quo_version":1,"quote_lines":[{"qul_id":%v,"qul_prd_fk":5,"qul_name":"Onboarding","qul_quantity":2,"qul_price":180},{"qul_id":%v,"qul_name":"Travel","qul_quantity":1,"qul_price":90,"qul_lac_fk":4100}]}`, line(0)["qul_id"], line(1)["qul_id"]), 200)
	a.do("PATCH", fmt.Sprintf("/api/quotes/%d", id), fmt.Sprintf(`{"quo_version":2,"quote_lines":[{"qul_id":%v,"qul_prd_fk":8,"qul_name":"Rugged tablet","qul_quantity":2,"qul_price":900},{"qul_id":%v,"qul_name":"Travel","qul_quantity":3,"qul_price":90}]}`, line(0)["qul_id"], line(1)["qul_id"]), 200)
	if line(0)["qul_lac_fk"] != 4000.0 || line(1)["qul_lac_fk"] != 4100.0 {
		t.Fatal(line(0), line(1))
	}
}
