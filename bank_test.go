package erp_test

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// bankAgrees proves every bank account: the books plus the lines to match,
// less the entries the bank does not have, are what the bank has.
func (a *suite) bankAgrees() {
	a.t.Helper()
	list := func(route string) (out []map[string]any) {
		a.t.Helper()
		if e := json.Unmarshal([]byte(a.get("/api/"+route)), &out); e != nil {
			a.t.Fatal(e)
		}
		return out
	}
	banks, lines, entries := list("banks"), list("bank_lines?limit=500"), list("posting_lines?limit=500")
	dates := map[any]string{}
	for _, p := range list("postings?limit=500") {
		dates[p["jrn_id"]] = p["jrn_date"].(string)
	}
	parts := map[any]float64{}
	for _, l := range lines {
		if l["bkl_jln_part_fk"] != nil {
			parts[l["bkl_jln_part_fk"]] += l["bkl_amount"].(float64)
		}
	}
	for _, b := range banks {
		books, waiting, open, bank := 0.0, 0.0, 0.0, b["bnk_opening"].(float64)
		tied := map[any]float64{}
		for _, x := range entries {
			if x["jln_lac_fk"] != b["bnk_lac_fk"] {
				continue
			}
			change := x["jln_own"].(float64)
			books += change
			if x["jln_bkl_cleared_fk"] != nil {
				tied[x["jln_bkl_cleared_fk"]] += change
			} else if dates[x["jln_jrn_fk"]] > b["bnk_start"].(string) {
				waiting += change - parts[x["jln_id"]]
			}
		}
		for _, l := range lines {
			if l["bkl_bnk_fk"] != b["bnk_id"] {
				continue
			}
			amount := l["bkl_amount"].(float64)
			bank += amount
			want := 0.0
			if l["bkl_status"] == "Open" {
				open += amount
			} else {
				want = amount
			}
			if l["bkl_jln_part_fk"] != nil {
				tied[l["bkl_id"]] += amount
			}
			if math.Abs(tied[l["bkl_id"]]-want) > .001 || math.Abs(l["bkl_matched"].(float64)-want) > .001 {
				a.t.Fatalf("line %v is %v for %.2f, but its entries add up to %.2f", l["bkl_id"], l["bkl_status"], amount, tied[l["bkl_id"]])
			}
		}
		if math.Abs(books+open-waiting-bank) > .001 || math.Abs(b["bnk_balance"].(float64)-bank) > .001 {
			a.t.Fatalf("%v: books %.2f, to match %.2f, waiting %.2f, bank %.2f", b["bnk_name"], books, open, waiting, bank)
		}
	}
}

func TestBank(t *testing.T) {
	apart(t)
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
	}
	a := open(t, o)
	a.token = "finance"
	act := func(name, body string, status int) string {
		a.t.Helper()
		return a.do("POST", "/api/actions/"+name, body, status)
	}
	a.bankAgrees()
	has(t, a.get("/banks"), "Main checking", "7 to match", "Savings", "No statement yet")
	has(t, a.get("/banks/1"), "WIRE OUT PINE STREET LEGAL", "WIRE-8902", "Same reference", "Select 2 sure matches", "INV-5", "Record payment")
	has(t, a.get("/periods"), "statement of Main checking")

	// A sure suggestion needs no choice. Anything else does.
	act("match_line", `{"id":4,"version":1}`, 422)
	has(t, a.do("POST", "/api/actions/match_line/each", `{"rows":[{"id":5,"version":1},{"id":6,"version":1}]}`, 200), `"failed":[]`)
	has(t, a.get("/api/bank_lines/5"), `"bkl_status":"Matched"`, `"bkl_matched":-2700`)
	a.bankAgrees()
	has(t, a.get("/banks/1?tab=matched"), "WIRE-8902", "Pine Street Legal", "Undo match")
	has(t, a.get("/payments/4"), "On the bank")
	act("unmatch_line", `{"id":5,"version":2}`, 200)
	a.bankAgrees()
	has(t, a.get("/banks/1?tab=waiting"), "WIRE-8902", "Up to Oct 31")

	// The amounts have to add up, and an entry belongs to one line.
	var lines struct {
		Lines []struct {
			ID      float64 `json:"jln_id"`
			Account float64 `json:"jln_lac_fk"`
		} `json:"posting_lines"`
	}
	json.Unmarshal([]byte(a.get("/api/postings/11")), &lines)
	entry := 0
	for _, x := range lines.Lines {
		if x.Account == 1000 {
			entry = int(x.ID)
		}
	}
	has(t, act("match_line", fmt.Sprintf(`{"id":4,"version":1,"posting_lines":[%d]}`, entry), 422), "add up to")
	act("match_line", fmt.Sprintf(`{"id":5,"version":3,"posting_lines":[%d]}`, entry), 200)
	has(t, act("match_line", fmt.Sprintf(`{"id":4,"version":1,"posting_lines":[%d]}`, entry), 422), "taken")

	// Record what is missing. The invoice the amount equals is paid.
	has(t, a.get("/banks/1?line=7&do=receive_line&pay_acc_fk=7"), "INV-5", "Record payment &amp; match", "6400.00")
	act("receive_line", `{"id":7,"version":1,"pay_acc_fk":7,"pay_date":"2026-12-09","pay_reference":"WIRE-9014"}`, 200)
	has(t, a.get("/api/invoices/5"), `"inv_status":"Paid"`)
	act("settle_line", `{"id":7,"version":2,"pay_sup_fk":3,"pay_date":"2026-12-15","pay_reference":"X-1"}`, 409)
	act("settle_line", `{"id":9,"version":1,"pay_sup_fk":3,"pay_date":"2026-12-15","pay_reference":"ACH-20702"}`, 200)
	has(t, a.get("/api/bills/5"), `"bil_status":"Paid"`)
	a.bankAgrees()
	a.balancesAgree()

	// Book fees, take it back, and book again. Both entries stay on the line.
	act("book_line", `{"id":4,"version":1,"bkl_lac_booked_fk":6000,"bkl_booked":"2026-10-30"}`, 422)
	act("book_line", `{"id":4,"version":1,"bkl_lac_booked_fk":6000,"bkl_booked":"2026-11-30"}`, 200)
	has(t, a.get("/api/bank_lines/4"), `"bkl_matched":-42.5`)
	act("unmatch_line", `{"id":4,"version":2}`, 409)
	var last []map[string]any
	json.Unmarshal([]byte(a.get("/api/postings?limit=500")), &last)
	booked := 0
	for _, p := range last {
		if p["jrn_bkl_fk"] != nil {
			booked = int(p["jrn_id"].(float64))
		}
	}
	act("reverse_entry", fmt.Sprintf(`{"id":%d,"version":1}`, booked), 409)
	act("reverse_booking", fmt.Sprintf(`{"id":%d,"version":1}`, booked), 200)
	has(t, a.get("/api/bank_lines/4"), `"bkl_status":"Open"`, `"bkl_matched":0`, `"bkl_lac_booked_fk":null`)
	a.bankAgrees()
	version := func(route string, id int) int {
		var x map[string]any
		json.Unmarshal([]byte(a.get(fmt.Sprintf("/api/%s/%d", route, id))), &x)
		for k, v := range x {
			if len(k) == 11 && k[3:] == "_version" {
				return int(v.(float64))
			}
		}
		return 0
	}
	act("book_line", fmt.Sprintf(`{"id":4,"version":%d,"bkl_lac_booked_fk":6400,"bkl_booked":"2026-11-30"}`, version("bank_lines", 4)), 200)
	has(t, a.get("/banks/1?tab=matched"), "Bank fees", "Undo booking")

	// A transfer waits on the other account until its statement has it.
	act("book_line", `{"id":8,"version":1,"bkl_lac_booked_fk":1010,"bkl_booked":"2026-12-10"}`, 200)
	has(t, a.get("/banks/2?tab=waiting"), "TRANSFER TO SAVINGS")
	csv := `{"name":"savings.csv","text":"Date,Description,Amount\n2026-12-11,FROM CHECKING,25000\n","fixed":{"bkl_bnk_fk":2}}`
	has(t, a.do("POST", "/import/bank_lines", csv, 200), `"new":1`)
	a.do("POST", "/import/bank_lines", csv, 422)
	act("match_line", `{"id":`+a.newest("bank_lines", "bkl_id")+`,"version":1}`, 200)
	a.bankAgrees()

	// Money without an invoice is a deposit. It pays a later invoice or goes back.
	act("receive_line", `{"id":10,"version":1,"pay_acc_fk":5,"pay_date":"2026-12-16","pay_reference":"WIRE-9033","payment_lines":[{"pml_inv_paid_fk":7,"pml_amount":1000}]}`, 200)
	var pays []map[string]any
	json.Unmarshal([]byte(a.get("/api/payments?limit=500")), &pays)
	pay := 0
	for _, p := range pays {
		if p["pay_reference"] == "WIRE-9033" {
			pay = int(p["pay_id"].(float64))
		}
	}
	has(t, a.get(fmt.Sprintf("/api/payments/%d", pay)), `"pay_advance":4000`, `"pay_left":4000`)
	has(t, a.get("/invoices/3"), "left of the deposit", "WIRE-9033")
	has(t, a.get("/aging/5"), "Deposit WIRE-9033", "$4,000.00")
	a.balancesAgree()
	a.statementsAgree()
	act("use_deposit", fmt.Sprintf(`{"id":%d,"version":1,"dpu_inv_paid_fk":4,"dpu_date":"2026-12-17"}`, pay), 422)
	has(t, act("refund_deposit", fmt.Sprintf(`{"id":%d,"version":%d,"pay_amount":4000.01,"pay_date":"2026-12-17","pay_reference":"OUT-1"}`, pay, version("payments", pay)), 422), "")
	act("refund_deposit", fmt.Sprintf(`{"id":%d,"version":%d,"pay_amount":500,"pay_date":"2026-12-17","pay_reference":"OUT-1"}`, pay, version("payments", pay)), 200)
	has(t, a.get(fmt.Sprintf("/api/payments/%d", pay)), `"pay_left":3500`)
	act("use_deposit", fmt.Sprintf(`{"id":%d,"version":%d,"dpu_inv_paid_fk":7,"dpu_date":"2026-12-17"}`, pay, version("payments", pay)), 200)
	has(t, a.get("/api/invoices/7"), `"inv_paid":4500`)
	has(t, a.get("/invoices/7"), "Paid with a deposit")
	has(t, a.get(fmt.Sprintf("/payments/%d", pay)), "Paid back", "INV-7", "Still there")
	a.balancesAgree()
	a.statementsAgree()

	// The same with a supplier.
	act("settle_supplier", `{"id":1,"version":1,"pay_amount":900,"pay_date":"2026-12-17","pay_reference":"PRE-1"}`, 200)
	json.Unmarshal([]byte(a.get("/api/payments?limit=500")), &pays)
	for _, p := range pays {
		if p["pay_reference"] == "PRE-1" {
			pay = int(p["pay_id"].(float64))
		}
	}
	has(t, a.get("/suppliers/1"), "Deposits with this supplier", "PRE-1")
	has(t, a.get("/aging?side=suppliers"), "Cedar Engineering")
	act("refund_advance", fmt.Sprintf(`{"id":%d,"version":1,"pay_amount":900,"pay_date":"2026-12-18","pay_reference":"BACK-1"}`, pay), 200)
	a.balancesAgree()
	a.statementsAgree()
	a.bankAgrees()
	// Payments made this way cannot be reversed on their own in the journal.
	json.Unmarshal([]byte(a.get("/api/postings?limit=500")), &last)
	for _, p := range last {
		if p["jrn_pay_fk"] != nil {
			act("reverse_entry", fmt.Sprintf(`{"id":%v,"version":1}`, p["jrn_id"]), 409)
			break
		}
	}
	has(t, a.get("/print/banks/1?period=2026-11"), "Bank reconciliation", "$266,890.82")
	has(t, a.get("/ledger"), "In balance")

	a.do("PATCH", "/api/bank_lines/4", fmt.Sprintf(`{"bkl_version":%d,"bkl_amount":1}`, version("bank_lines", 4)), 403)
	a.token = "buyer"
	a.do("GET", "/api/banks", "", 404)
	act("match_line", `{"id":5,"version":1}`, 403)
	a.do("POST", "/import/bank_lines", csv, 404)
	has(t, a.do("POST", "/import/suppliers", `{"name":"s.csv","text":"Supplier,Category\nBay Paper,Office\nCedar Engineering,Parts\n"}`, 200), `"new":1`, `"duplicate":1`)
}

// Data from the version before bank accounts opens, and its payments can be
// matched once an account is added.
func TestBankUpgrade(t *testing.T) {
	apart(t)
	b, e := os.ReadFile("testdata/before-bank.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/banks"), "Add your bank account")
	has(t, a.get("/api/payments/6"), `"pay_advance":0`, `"pay_left":0`)
	a.balancesAgree()
	a.do("POST", "/api/banks", `{"bnk_name":"Checking","bnk_lac_fk":1000,"bnk_start":"2026-10-31","bnk_opening":250000}`, 200)
	a.do("POST", "/import/bank_lines", `{"name":"d.csv","text":"Date,Description,Reference,Amount\n2026-12-19,SERVICE FEE,,-42.50\n2026-12-20,ARCWELL,ACH-9,9000\n","fixed":{"bkl_bnk_fk":1}}`, 200)
	has(t, a.get("/banks/1"), "Select 2 sure matches")
	a.do("POST", "/api/actions/match_line/each", `{"rows":[{"id":1,"version":1},{"id":2,"version":1}]}`, 200)
	a = open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/api/bank_lines/2"), `"bkl_status":"Matched"`)
	a.bankAgrees()
	a.balancesAgree()
	a.statementsAgree()
}
