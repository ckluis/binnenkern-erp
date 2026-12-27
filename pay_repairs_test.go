package erp_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

func (a *suite) changeRule(id, set string) {
	a.t.Helper()
	a.do("PATCH", "/api/pay_components/"+id, fmt.Sprintf(`{"pac_version":%v,%s}`, a.entry("pay_components", id)["pac_version"], set), 200)
}

// januaryPaid pays January 2027 and returns the run and the payslip of Sam.
func januaryPaid(t *testing.T) (*suite, string, string) {
	apart(t)
	a := openPeople(t)
	run := a.monthPaid("January 2027", "2027-01-01", "2027-01-31", "W-1")
	return a, run, fmt.Sprint(a.slipOf(run, "3")["psl_id"])
}

// paidTooMuch corrects a payslip to half a month and returns what is owed.
func (a *suite) paidTooMuch(slip string) string {
	a.t.Helper()
	x := a.correction(slip, "")
	a.amend(fmt.Sprint(x["psl_id"]), `"psl_share":0.5`, 200)
	a.perform("approve_run", "pay_runs", fmt.Sprint(x["psl_pyr_fk"]), "", 200)
	return fmt.Sprint(a.latestOf("advances", "adv_id", map[string]any{"adv_emp_fk": 3})["adv_id"])
}

func (a *suite) runOf(name, from, until string) string {
	a.t.Helper()
	r := a.made("pay_runs", "pyr", `{"pyr_name":"`+name+`","pyr_from":"`+from+`","pyr_until":"`+until+`","pyr_date":"`+until+`"}`)
	a.perform("prepare_run", "pay_runs", r, "", 200)
	return r
}

func (a *suite) yearOf() string {
	a.t.Helper()
	year := a.made("pay_years", "pye", `{"pye_name":"2027","pye_from":"2027-01-01","pye_until":"2027-12-31"}`)
	a.perform("prepare_year", "pay_years", year, "", 200)
	return year
}

func (a *suite) statementOf(who int) map[string]any {
	a.t.Helper()
	return a.latestOf("pay_statements", "pst_id", map[string]any{"pst_emp_fk": who})
}

// What people change in a rule afterwards says nothing about a month that was
// paid, and nothing about the year it is in.
func TestCorrectedPayKeepsOldRules(t *testing.T) {
	flat := func(a *suite) {
		a.changeRule("6", `"pac_rule":"max(taxable - 1500, 0) * 0.2"`)
		a.changeRule("7", `"pac_rule":"gross * 0.05"`)
	}
	for name, change := range map[string]func(*suite){
		"stopped":   func(a *suite) { a.changeRule("8", `"pac_active":false`) },
		"not taxed": func(a *suite) { a.changeRule("1", `"pac_taxed":false`) },
		"kind":      func(a *suite) { flat(a); a.changeRule("5", `"pac_kind":"Employer cost"`) },
		"renamed":   func(a *suite) { flat(a); a.changeRule("5", `"pac_code":"pension_old"`) },
	} {
		t.Run(name, func(t *testing.T) {
			if os.Getenv("BK_COMMERCE_DB") != "" && name != "kind" {
				t.Skip("one database for one of them")
			}
			a, _, id := januaryPaid(t)
			old := a.entry("payslips", id)
			change(a)
			x := a.correction(id, "")
			a.is("nothing changed", x["psl_due"], 0)
			a.is("cost", x["psl_more_employer"], 0)
			a.yearOf()
			mine := a.statementOf(3)
			a.is("net of the year", mine["pst_net"], old["psl_net"])
			a.is("cost of the year", mine["pst_employer"], old["psl_employer"])
			taxed := 0.0
			for _, l := range a.rows("payslip_lines") {
				if fmt.Sprint(l["pyl_psl_fk"]) == id && l["pyl_kind"] == "Earning" && l["pyl_taxed"] == true {
					taxed += l["pyl_amount"].(float64)
				}
			}
			a.is("taxed in the year", mine["pst_taxed"], cents(taxed))
			// A payslip of today follows the rules of today.
			feb := a.runOf("February 2027", "2027-02-01", "2027-02-28")
			rules := map[any]map[string]any{}
			for _, r := range a.rows("pay_components") {
				rules[r["pac_id"]] = r
			}
			for _, l := range a.rows("payslip_lines") {
				r := rules[l["pyl_pac_fk"]]
				if fmt.Sprint(l["pyl_pyr_fk"]) == feb && (l["pyl_kind"] != r["pac_kind"] || l["pyl_code"] != r["pac_code"] || l["pyl_taxed"] != r["pac_taxed"]) {
					t.Fatal("not the rule of today", l, r)
				}
			}
		})
	}
}

// A company can have made a pay rule with the number that a new version of the
// application needs for a rule of its own.
func TestOwnPayRuleHasTheNumber(t *testing.T) {
	for _, code := range []string{"canteen", "taken_back", "withheld", "to_take"} {
		t.Run(code, func(t *testing.T) { ownRule(t, code) })
	}
}

// ownRule opens a workspace of before with a rule that somebody made under the
// number, and perhaps the name, that the application uses now.
func ownRule(t *testing.T, code string) {
	apart(t)
	if os.Getenv("BK_COMMERCE_DB") != "" {
		t.Skip("changes the file of a workspace")
	}
	file := filepath.Join(t.TempDir(), "state.json")
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file,
		Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "priya", User: 5, Role: "people", Secret: "people"}, {Login: "noah", User: 4, Role: "finance", Secret: "noah"}}}
	b, e := bk.Open(o)
	if e != nil {
		t.Fatal(e)
	}
	(&suite{t, b.Handler(), "people"}).made("pay_components", "pac", `{"pac_name":"Fruit","pac_code":"fruit","pac_all":false,"pac_rule":"salary * 0"}`)
	b.Close()
	data, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	var state map[string]any
	if e = json.Unmarshal(data, &state); e != nil {
		t.Fatal(e)
	}
	found := false
	for _, x := range state["rows"].(map[string]any)["pay_components"].([]any) {
		if x := x.(map[string]any); x["id"] == 93.0 {
			found = true
			delete(x, "does")
			x["name"], x["code"], x["rule"], x["place"], x["lac_owed_fk"] = "Canteen", code, "25", 65.0, 2520.0
		}
	}
	for _, x := range state["rows"].(map[string]any)["pay_components"].([]any) {
		if x := x.(map[string]any); x["code"] == "fruit" {
			x["all"], x["rule"] = true, code+" * 2"
		}
	}
	if !found {
		t.Fatal("the rule has another number")
	}
	if data, e = json.Marshal(state); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(file, data, 0600); e != nil {
		t.Fatal(e)
	}
	for i := range 2 {
		if b, e = bk.Open(o); e != nil {
			t.Fatal(e)
		}
		if i == 0 {
			b.Close()
		}
	}
	defer b.Close()
	a := &suite{t, b.Handler(), "people"}
	n := 0
	for _, x := range a.rows("pay_components") {
		if x["pac_does"] == "Advances" {
			n++
		}
	}
	a.is("rules for advances", n, 1)
	a.is("own rule", a.entry("pay_components", "93")["pac_name"], "Canteen")
	a.changeRule("3", `"pac_note":"Once a year"`)
	run := a.monthPaid("January 2027", "2027-01-01", "2027-01-31", "W-1")
	for _, l := range a.linesOf(fmt.Sprint(a.slipOf(run, "3")["psl_id"])) {
		if want := map[any]float64{"Canteen": 25, "Fruit": 50}[l["pyl_name"]]; want != 0 {
			a.is(fmt.Sprint(l["pyl_name"]), l["pyl_amount"], want)
			n++
		}
	}
	a.is("own rules", n, 3)
	adv := a.paidTooMuch(fmt.Sprint(a.slipOf(run, "3")["psl_id"]))
	owes := a.entry("advances", adv)["adv_left"]
	feb := a.runOf("February 2027", "2027-02-01", "2027-02-28")
	a.is("taken off", a.slipOf(feb, "3")["psl_taken"], owes)
	a.perform("approve_run", "pay_runs", feb, "", 200)
	a.is("left", a.entry("advances", adv)["adv_left"], 0)
	a.token = "admin"
	a.peopleAgree()
}

// An advance is settled when nothing is left of it, and open when a pay run
// gives a part back.
func TestAdvanceFollowsThePayRun(t *testing.T) {
	a, _, id := januaryPaid(t)
	adv := a.paidTooMuch(id)
	a.token = "noah"
	for _, path := range []string{"/api/advances", "/export/advances", "/search?q=Sam", "/ledger"} {
		lacks(t, a.get(path), "Paid too much, ")
	}
	a.token = "people"
	a.perform("keep_from_pay", "advances", adv, "", 200)
	a.perform("take_from_pay", "advances", adv, `,"adv_monthly":1000`, 200)
	feb := a.runOf("February 2027", "2027-02-01", "2027-02-28")
	a.is("share of a draft", a.latestOf("payslip_advances", "psh_id", map[string]any{"psh_adv_fk": adv})["psh_amount"], 1000)
	a.perform("approve_run", "pay_runs", feb, "", 200)
	a.token = "noah"
	a.perform("return_advance", "advances", adv, fmt.Sprintf(`,"pay_amount":%v,"pay_date":"2027-02-05","pay_reference":"W-88","pay_bnk_fk":1`, a.entry("advances", adv)["adv_left"]), 200)
	a.is("all came back", a.entry("advances", adv)["adv_status"], "Settled")
	a.token = "people"
	a.perform("reopen_run", "pay_runs", feb, "", 200)
	a.is("left again", a.entry("advances", adv)["adv_left"], 1000)
	a.is("open again", a.entry("advances", adv)["adv_status"], "Paid")
	a.perform("skip_payslip", "payslips", fmt.Sprint(a.slipOf(feb, "3")["psl_id"]), "", 200)
	a.perform("approve_run", "pay_runs", feb, "", 200)
	a.is("still open", a.entry("advances", adv)["adv_status"], "Paid")
	a.token = "admin"
	a.peopleAgree()
}

// A run in which the advance takes all the pay is paid as soon as it is
// approved, and settles the advance then.
func TestAdvanceTakesAllThePay(t *testing.T) {
	a, _, id := januaryPaid(t)
	net := a.entry("payslips", id)["psl_net"]
	adv := a.made("advances", "adv", fmt.Sprintf(`{"adv_name":"Move","adv_emp_fk":3,"adv_amount":%v}`, net))
	a.token = "admin"
	a.perform("approve_advance", "advances", adv, "", 200)
	a.token = "noah"
	a.perform("pay_advance", "advances", adv, `,"pay_date":"2027-02-01","pay_reference":"W-77","pay_bnk_fk":1`, 200)
	a.token = "people"
	a.perform("take_from_pay", "advances", adv, "", 200)
	feb := a.runOf("February 2027", "2027-02-01", "2027-02-28")
	for _, p := range a.rows("payslips") {
		if fmt.Sprint(p["psl_pyr_fk"]) == feb && p["psl_emp_fk"] != 3.0 {
			a.perform("skip_payslip", "payslips", fmt.Sprint(p["psl_id"]), "", 200)
		}
	}
	a.perform("approve_run", "pay_runs", feb, "", 200)
	a.is("run", a.entry("pay_runs", feb)["pyr_status"], "Paid")
	a.is("left", a.entry("advances", adv)["adv_left"], 0)
	a.is("advance", a.entry("advances", adv)["adv_status"], "Settled")
	a.token = "admin"
	a.peopleAgree()
}

// A correction can end below zero, belongs in a correction run and keeps the
// year of the payslip it corrects.
func TestCorrectionStaysACorrection(t *testing.T) {
	a, _, id := januaryPaid(t)
	canteen := a.made("pay_components", "pac", `{"pac_name":"Canteen","pac_code":"canteen","pac_kind":"Deduction","pac_all":false}`)
	x := a.correction(id, "")
	next, lines := fmt.Sprint(x["psl_id"]), ""
	run := fmt.Sprint(x["psl_pyr_fk"])

	// Nobody sees a draft, also not as their last pay.
	a.token = "sam"
	s := a.get("/me")
	i := strings.Index(s, "Last pay")
	has(t, s[i:i+110], "January 2027")
	a.token = "people"

	has(t, a.do("POST", "/api/payslips", `{"psl_name":"Again","psl_pyr_fk":`+run+`,"psl_emp_fk":3}`, 422), "only has corrections")
	month := a.runOf("January 2028", "2028-01-01", "2028-01-31")
	has(t, a.amend(next, `"psl_pyr_fk":`+month, 422), "only has corrections")
	b := a.correction(fmt.Sprint(a.slipOf(fmt.Sprint(a.entry("payslips", id)["psl_pyr_fk"]), "2")["psl_id"]), "")
	a.do("PATCH", "/api/pay_runs/"+fmt.Sprint(b["psl_pyr_fk"]), fmt.Sprintf(`{"pyr_version":%v,"pyr_date":"2028-02-01"}`, a.entry("pay_runs", fmt.Sprint(b["psl_pyr_fk"]))["pyr_version"]), 200)
	a.amend(next, fmt.Sprintf(`"psl_pyr_fk":%v`, b["psl_pyr_fk"]), 200)
	a.is("year", a.entry("payslips", next)["psl_day"], "2027-01-31")

	for _, l := range a.rows("payslip_lines") {
		if fmt.Sprint(l["pyl_psl_fk"]) == next {
			lines += fmt.Sprintf(`{"pyl_id":%v,"pyl_pac_fk":%v},`, l["pyl_id"], l["pyl_pac_fk"])
		}
	}
	a.amend(next, `"psl_share":0,"payslip_lines":[`+lines+`{"pyl_pac_fk":`+canteen+`,"pyl_entered":300}]`, 200)
	below := a.entry("payslips", next)["psl_net"]
	if below.(float64) >= 0 {
		t.Fatal("not below zero", below)
	}
	a.perform("approve_run", "pay_runs", fmt.Sprint(b["psl_pyr_fk"]), "", 200)
	third := a.correction(next, "")
	a.is("before", third["psl_before_net"], below)
	a.is("nothing changed", third["psl_due"], 0)
	a.token = "admin"
	a.peopleAgree()
}

// Nobody has two statements that count for one year, and somebody who was paid
// late still gets one.
func TestStatementOncePerYear(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "people"
	a.token = "people"
	jan := a.runOf("January 2027", "2027-01-01", "2027-01-31")
	a.perform("skip_payslip", "payslips", fmt.Sprint(a.slipOf(jan, "6")["psl_id"]), "", 200)
	a.perform("approve_run", "pay_runs", jan, "", 200)
	a.payRun(jan, "2027-01-31", "W-1")
	year := a.yearOf()
	gross := a.entry("pay_years", year)["pye_gross"]
	has(t, a.perform("add_statement", "pay_years", year, `,"pst_emp_fk":3`, 422), "already has a statement for this year")
	a.is("gross", a.entry("pay_years", year)["pye_gross"], gross)
	a.perform("redo_statement", "pay_statements", fmt.Sprint(a.statementOf(3)["pst_id"]), "", 200)
	a.perform("redo_statement", "pay_statements", fmt.Sprint(a.statementOf(3)["pst_id"]), "", 200)
	a.is("gross", a.entry("pay_years", year)["pye_gross"], gross)
	a.perform("publish_year", "pay_years", year, "", 200)
	a.monthPaid("Late", "2027-12-01", "2027-12-31", "W-2")
	a.perform("add_statement", "pay_years", year, `,"pst_emp_fk":6`, 200)
	late := a.statementOf(6)
	a.is("status", late["pst_status"], "Published")
	if late["pst_gross"].(float64) <= 0 {
		t.Fatal(late)
	}
}

func (a *suite) linesOf(slip string) (out []map[string]any) {
	a.t.Helper()
	for _, l := range a.rows("payslip_lines?limit=500") {
		if fmt.Sprint(l["pyl_psl_fk"]) == slip {
			out = append(out, l)
		}
	}
	return out
}

// lineForm writes the lines of a payslip as its form sends them. Change gives
// the lines of some rules another text.
func (a *suite) lineForm(slip string, change map[string]string, more ...string) string {
	a.t.Helper()
	var out []string
	for _, l := range a.linesOf(slip) {
		text := fmt.Sprintf(`"pyl_pac_fk":%v`, l["pyl_pac_fk"])
		if l["pyl_entered"] != nil {
			text += fmt.Sprintf(`,"pyl_entered":%v`, l["pyl_entered"])
		}
		if to := change[fmt.Sprint(l["pyl_pac_fk"])]; to != "" {
			text = to
		}
		out = append(out, fmt.Sprintf(`{"pyl_id":%v,%s}`, l["pyl_id"], text))
	}
	return `"payslip_lines":[` + strings.Join(append(out, more...), ",") + `]`
}

// extraPaid pays January 2027 with one more line for Alex, and returns the
// payslip.
func (a *suite) extraPaid(line string) string {
	a.t.Helper()
	run := a.runOf("January 2027", "2027-01-01", "2027-01-31")
	slip := fmt.Sprint(a.slipOf(run, "2")["psl_id"])
	a.amend(slip, a.lineForm(slip, nil, line), 200)
	a.perform("approve_run", "pay_runs", run, "", 200)
	a.payRun(run, "2027-01-31", "W-1")
	return slip
}

// November was paid before a payslip kept the names and the taxes of its rules.
func TestOldMonthKeepsItsRules(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "people"
	a.changeRule("6", `"pac_rule":"max(taxable - 1500, 0) * 0.2"`)
	a.changeRule("7", `"pac_rule":"gross * 0.05"`)
	a.changeRule("5", `"pac_code":"pension_old"`)
	a.changeRule("1", `"pac_taxed":false`)
	x := a.correction("3", "")
	a.is("nothing changed", x["psl_due"], 0)
	a.is("cost", x["psl_more_employer"], 0)
	// A line that is new uses the names of today.
	extra := a.made("pay_components", "pac", `{"pac_name":"Extra pension","pac_code":"extra_pension","pac_kind":"Deduction","pac_all":false,"pac_rule":"pension_old * 0.5"}`)
	next, half := fmt.Sprint(x["psl_id"]), 0.0
	for _, l := range a.linesOf(next) {
		if l["pyl_pac_fk"] == 5.0 {
			half = l["pyl_amount"].(float64) / 2
		}
	}
	a.amend(next, a.lineForm(next, nil, `{"pyl_pac_fk":`+extra+`}`), 200)
	a.is("half the pension", a.entry("payslips", next)["psl_due"], cents(-half))
	if half == 0 {
		t.Fatal("no pension")
	}
	year := a.made("pay_years", "pye", `{"pye_name":"2026","pye_from":"2026-01-01","pye_until":"2026-12-31"}`)
	a.perform("prepare_year", "pay_years", year, "", 200)
	a.is("taxed", a.statementOf(3)["pst_taxed"], 5500)
}

// A bonus that should have been money for travel gets a line of its own, so
// that both accounts and the year are right.
func TestAnotherRuleOnACorrection(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "people"
	slip := a.extraPaid(`{"pyl_pac_fk":3,"pyl_entered":1000}`)
	x := a.correction(slip, "")
	next, run := fmt.Sprint(x["psl_id"]), fmt.Sprint(x["psl_pyr_fk"])
	has(t, a.amend(next, a.lineForm(next, map[string]string{"3": `"pyl_pac_fk":4,"pyl_entered":1000`}), 422), "add a line for another one")
	a.amend(next, a.lineForm(next, map[string]string{"3": `"pyl_pac_fk":3,"pyl_entered":0`}, `{"pyl_pac_fk":4,"pyl_entered":1000}`), 200)
	a.token = "admin"
	was := a.ledgers()
	a.token = "people"
	a.perform("approve_run", "pay_runs", run, "", 200)
	a.payRun(run, "2027-02-05", "W-2")
	a.token = "admin"
	now := a.ledgers()
	a.token = "people"
	a.is("travel", cents(now[6820]-was[6820]), 1000)
	a.is("bonus", cents(now[6800]-was[6800]), -1000)
	a.yearOf()
	a.is("taxed", a.statementOf(2)["pst_taxed"], 7600)
	a.is("net", a.statementOf(2)["pst_net"], a.entry("payslips", next)["psl_net"])
}

func TestOneStatementAYear(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "people"
	one := a.made("pay_components", "pac", `{"pac_name":"Canteen","pac_code":"canteen","pac_kind":"Deduction","pac_all":false}`)
	two := a.made("pay_components", "pac", `{"pac_name":"Union","pac_code":"union","pac_kind":"Deduction","pac_all":false}`)
	jan := a.runOf("January 2027", "2027-01-01", "2027-01-31")
	a.perform("skip_payslip", "payslips", fmt.Sprint(a.slipOf(jan, "6")["psl_id"]), "", 200)
	slip := fmt.Sprint(a.slipOf(jan, "2")["psl_id"])
	a.amend(slip, a.lineForm(slip, nil, `{"pyl_pac_fk":`+one+`,"pyl_entered":50}`), 200)
	a.perform("approve_run", "pay_runs", jan, "", 200)
	a.payRun(jan, "2027-01-31", "W-1")
	year := a.yearOf()
	has(t, a.do("POST", "/api/pay_years", `{"pye_name":"Half","pye_from":"2027-07-01","pye_until":"2028-06-30"}`, 422), "Another year already covers")
	n := a.entry("pay_years", year)["pye_count"]
	has(t, a.perform("add_statement", "pay_years", year, `,"pst_emp_fk":6`, 422), "no paid payslip in this time")
	a.is("statements", a.entry("pay_years", year)["pye_count"], n)

	// The same total from another rule is still another statement.
	mine := "/pay_statements/" + fmt.Sprint(a.statementOf(2)["pst_id"])
	lacks(t, a.get(mine), "Make it again to bring")
	x := a.correction(slip, "")
	next := fmt.Sprint(x["psl_id"])
	a.amend(next, a.lineForm(next, map[string]string{one: `"pyl_pac_fk":` + one + `,"pyl_entered":0`}, `{"pyl_pac_fk":`+two+`,"pyl_entered":50}`), 200)
	a.perform("approve_run", "pay_runs", fmt.Sprint(x["psl_pyr_fk"]), "", 200)
	has(t, a.get(mine), "Make it again to bring")
}
