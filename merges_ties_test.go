package erp_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func (a *suite) joinTwo(route, prefix string, keep, other int) {
	a.t.Helper()
	a.do("POST", "/api/merges/"+route, fmt.Sprintf(`{"keep":%d,"other":%d,"keep_version":%s,"other_version":%s}`, keep, other, a.version(route, keep, prefix), a.version(route, other, prefix)), 200)
}
func (a *suite) partTwo(route, prefix string, keep, other, status int) string {
	a.t.Helper()
	return a.do("POST", "/api/merges/"+route, fmt.Sprintf(`{"undo":%d,"keep_version":%s}`, other, a.version(route, keep, prefix)), status)
}

// Two people of customer B become one, then B becomes part of A. The people
// are taken apart first, and then the customers. Both people are of B.
func TestPeopleApartThenCustomersApart(t *testing.T) {
	peopleApart(t, false)
}

// The same, when the second person has a deal.
func TestPeopleApartThenCustomersApartWithDeal(t *testing.T) {
	peopleApart(t, true)
}
func peopleApart(t *testing.T, withDeal bool) {
	a, as := trade(t)
	as("admin")
	A := a.add("accounts", `{"acc_name":"Alpha","acc_usr_owner_fk":1}`)
	B := a.add("accounts", `{"acc_name":"Beta","acc_usr_owner_fk":1}`)
	p := a.add("contacts", fmt.Sprintf(`{"con_name":"Paul One","con_acc_fk":%d,"con_usr_owner_fk":1}`, B))
	q := a.add("contacts", fmt.Sprintf(`{"con_name":"Quin Two","con_acc_fk":%d,"con_usr_owner_fk":1}`, B))
	if withDeal {
		a.add("opportunities", fmt.Sprintf(`{"opp_name":"D","opp_acc_fk":%d,"opp_con_fk":%d,"opp_amount":5,"opp_usr_owner_fk":1}`, B, q))
	}
	a.joinTwo("contacts", "con", p, q)
	a.joinTwo("accounts", "acc", A, B)
	a.partTwo("contacts", "con", p, q, 200)
	t.Log(a.get(fmt.Sprintf("/api/merges/accounts?undo=%d", B)))
	a.partTwo("accounts", "acc", A, B, 200)
	if x := a.row("contacts", p); x["con_acc_fk"] != float64(B) {
		t.Error("the first person is of", x["con_acc_fk"])
	}
	if x := a.row("contacts", q); x["con_acc_fk"] != float64(B) {
		t.Errorf("the second person of B (%d) is now of %v", B, x["con_acc_fk"])
	}
}

// crossedLinks lists the links between records of different customers.
func (a *suite) crossedLinks() map[string]bool {
	a.t.Helper()
	raw, e := os.ReadFile("app/registry.json")
	if e != nil {
		a.t.Fatal(e)
	}
	var list []struct {
		Route, Table string
		Fields       []struct{ Name string }
	}
	if json.Unmarshal(raw, &list) != nil {
		var in struct {
			Resources []struct {
				Route, Table string
				Fields       []struct{ Name string }
			}
		}
		if e := json.Unmarshal(raw, &in); e != nil {
			a.t.Fatal(e)
		}
		list = in.Resources
	}
	owner, rows, by := map[string]any{}, map[string][]map[string]any{}, map[string]string{}
	for _, r := range list {
		by[r.Table[len(r.Table)-3:]] = r.Route
	}
	for _, r := range list {
		own := false
		for _, f := range r.Fields {
			own = own || f.Name[3:] == "_acc_fk"
		}
		if !own {
			continue
		}
		p := r.Table[len(r.Table)-3:]
		rows[r.Route] = a.list(r.Route)
		for _, x := range rows[r.Route] {
			if v := x[p+"_acc_fk"]; v != nil {
				owner[fmt.Sprint(r.Route, "/", x[p+"_id"])] = v
			}
		}
	}
	out := map[string]bool{}
	for route, list := range rows {
		for _, x := range list {
			var mine any
			for k, v := range x {
				if len(k) == 10 && strings.HasSuffix(k, "_acc_fk") {
					mine = v
				}
			}
			for k, v := range x {
				parts := strings.Split(k, "_")
				if v == nil || mine == nil || len(parts) < 3 || parts[len(parts)-1] != "fk" {
					continue
				}
				to := fmt.Sprint(by[parts[1]], "/", v)
				if o := owner[to]; o != nil && o != mine {
					out[fmt.Sprintf("%s/%v of %v has %s=%s of %v", route, x[prefixOf(x)+"_id"], mine, k, to, o)] = true
				}
			}
		}
	}
	return out
}
func prefixOf(x map[string]any) string {
	for k := range x {
		if strings.HasSuffix(k, "_version") {
			return k[:3]
		}
	}
	return ""
}

// Each customer keeps what was booked for it before the merge, and what it owes
// adds up. Once anything is booked for the two together, they stay one, whoever
// it is for.
func TestMergeThenWork(t *testing.T) {
	a, as := trade(t)
	as("admin")
	before := a.crossedLinks()
	mk := func(acc int) int {
		o := a.add("orders", fmt.Sprintf(`{"sor_name":"Mine","sor_acc_fk":%d,"order_lines":[{"sol_name":"Clip","sol_quantity":4,"sol_price":25,"sol_lac_fk":4000}]}`, acc))
		a.does("book_order", "orders", o, "", 200)
		a.does("release_order", "orders", o, "", 200)
		return o
	}
	ship := func(o, n int) int {
		line := a.row("orders", o)["order_lines"].([]any)[0].(map[string]any)["sol_id"]
		a.does("deliver_order", "orders", o, fmt.Sprintf(`"dlv_date":"2026-12-21","delivery_lines":[{"dll_sol_fk":%v,"dll_quantity":%d}]`, line, n), 200)
		return a.last("invoices", "inv")
	}
	o1, o2 := mk(1), mk(2)
	for _, o := range []int{o1, o2} {
		inv := ship(o, 1)
		a.does("collect_invoice", "invoices", inv, fmt.Sprintf(`"pay_amount":10,"pay_date":"2026-12-22","pay_reference":"TEN-%d"`, inv), 200)
	}
	adds := func() {
		t.Helper()
		for k := range a.crossedLinks() {
			if !before[k] {
				t.Error(k)
			}
		}
		for _, id := range []int{1, 2} {
			owed := 0.0
			for _, x := range a.list("invoices") {
				if x["inv_acc_fk"] == float64(id) && x["inv_status"] == "Open" {
					owed += x["inv_balance"].(float64)
				}
			}
			if x := a.row("accounts", id); !near(x["acc_owed"].(float64), owed) {
				t.Error(id, "owes", x["acc_owed"], "and its invoices", owed)
			}
		}
		a.receivablesHold()
	}
	a.joinTwo("accounts", "acc", 1, 2)
	a.partTwo("accounts", "acc", 1, 2, 200)
	adds()
	a.joinTwo("accounts", "acc", 1, 2)
	fresh := a.add("orders", `{"sor_name":"New","sor_acc_fk":1,"order_lines":[{"sol_name":"Clip","sol_quantity":4,"sol_price":25,"sol_lac_fk":4000}]}`)
	a.does("book_order", "orders", fresh, "", 200)
	has(t, a.partTwo("accounts", "acc", 1, 2, 422), fmt.Sprintf("SOR-%d was booked since the merge", fresh))
	a.does("cancel_order", "orders", fresh, "", 200)
	a.partTwo("accounts", "acc", 1, 2, 200)
	adds()
	a.joinTwo("accounts", "acc", 1, 2)
	inv := ship(o1, 1)
	has(t, a.partTwo("accounts", "acc", 1, 2, 422), fmt.Sprintf("INV-%d was booked since the merge", inv))
}

// The credit of one customer pays an invoice of the other while they are one.
func TestCreditUsedAcrossMerge(t *testing.T) {
	a, as := trade(t)
	as("admin")
	credit := a.row("credits", 2)
	A := int(credit["crd_acc_fk"].(float64)) // has the credit
	B, invoice := 0, 0
	for _, x := range a.list("invoices") {
		if x["inv_status"] == "Open" && x["inv_acc_fk"] != credit["crd_acc_fk"] && x["inv_currency"] == credit["crd_currency"] {
			B, invoice = int(x["inv_acc_fk"].(float64)), int(x["inv_id"].(float64))
			break
		}
	}
	owed := a.row("invoices", invoice)["inv_balance"]
	a.joinTwo("accounts", "acc", A, B)
	a.does("use_credit", "credits", 2, fmt.Sprintf(`"cru_inv_paid_fk":%d,"cru_date":"2026-12-21"`, invoice), 200)
	use := a.last("credit_uses", "cru")
	has(t, a.partTwo("accounts", "acc", A, B, 422), "since the merge, and they belong to different records")
	if a.row("credit_uses", use)["cru_given"] == 0.0 {
		// Once that is undone, they can be two again.
		a.does("undo_credit_use", "credit_uses", use, "", 200)
		a.partTwo("accounts", "acc", A, B, 200)
		a.holds("invoices", invoice, map[string]any{"inv_acc_fk": B, "inv_balance": owed})
		a.holds("credits", 2, map[string]any{"crd_acc_fk": A, "crd_balance": credit["crd_balance"]})
	}
	a.receivablesHold()
}

// The same with money that was paid ahead.
func TestDepositUsedAcrossMerge(t *testing.T) {
	a, as := trade(t)
	as("admin")
	const A, B = 1, 4
	invoice := 0
	for _, x := range a.list("invoices") {
		if x["inv_status"] == "Open" && x["inv_acc_fk"] == float64(B) {
			invoice = int(x["inv_id"].(float64))
		}
	}
	a.does("collect_account", "accounts", A, `"pay_amount":100000,"pay_date":"2026-12-21","pay_reference":"AHEAD"`, 200)
	deposit := a.last("payments", "pay")
	a.joinTwo("accounts", "acc", A, B)
	a.does("use_deposit", "payments", deposit, fmt.Sprintf(`"dpu_inv_paid_fk":%d,"dpu_date":"2026-12-21"`, invoice), 200)
	has(t, a.partTwo("accounts", "acc", A, B, 422), "since the merge, and they belong to different records")
}

// Hours of a project of one customer on the open invoice of the other, a
// quotation of one under the deal of the other, a duplicate of the other's
// issue, and a task: whatever refuses or crosses.
func TestOldRecordsTiedAcrossMerge(t *testing.T) {
	a, as := trade(t)
	as("admin")
	const A, B = 1, 4
	i1 := a.add("issues", fmt.Sprintf(`{"iss_name":"One","iss_acc_fk":%d,"iss_source":"Email","iss_usr_fk":2}`, A))
	i2 := a.add("issues", fmt.Sprintf(`{"iss_name":"Two","iss_acc_fk":%d,"iss_source":"Email","iss_usr_fk":2}`, B))
	d1 := a.add("opportunities", fmt.Sprintf(`{"opp_name":"D1","opp_acc_fk":%d,"opp_amount":5,"opp_usr_owner_fk":1}`, A))
	d2 := a.add("opportunities", fmt.Sprintf(`{"opp_name":"D2","opp_acc_fk":%d,"opp_amount":5,"opp_usr_owner_fk":1}`, B))
	q2 := a.add("quotes", fmt.Sprintf(`{"quo_name":"Q2","quo_acc_fk":%d,"quo_opp_fk":%d,"quote_lines":[{"qul_prd_fk":7,"qul_quantity":1}]}`, B, d2))
	before := a.crossedLinks()
	a.joinTwo("accounts", "acc", A, B)
	a.does("move_quote", "quotes", q2, fmt.Sprintf(`"quo_opp_fk":%d`, d1), 200)
	t.Log(a.tried("GET", fmt.Sprintf("/api/merges/accounts?undo=%d", B), ""))
	a.does("move_quote", "quotes", q2, fmt.Sprintf(`"quo_opp_fk":%d`, d2), 200)
	t.Log(a.tried("POST", "/api/actions/merge_issue", fmt.Sprintf(`{"id":%d,"version":%s,"iss_iss_duplicate_fk":%d}`, i2, a.version("issues", i2, "iss"), i1)))
	t.Log(a.tried("POST", "/api/merges/accounts", fmt.Sprintf(`{"undo":%d,"keep_version":%s}`, B, a.version("accounts", A, "acc"))))
	for k := range a.crossedLinks() {
		if !before[k] {
			t.Error(k)
		}
	}
}

// B becomes part of A, and then two people of B become one. The customers are
// taken apart first, and then the people. Both people are of B.
func TestCustomersApartThenPeopleApart(t *testing.T) {
	for _, withDeal := range []bool{false, true} {
		t.Run(fmt.Sprint("deal ", withDeal), func(t *testing.T) {
			a, as := trade(t)
			as("admin")
			A := a.add("accounts", `{"acc_name":"Alpha","acc_usr_owner_fk":1}`)
			B := a.add("accounts", `{"acc_name":"Beta","acc_usr_owner_fk":1}`)
			p := a.add("contacts", fmt.Sprintf(`{"con_name":"Paul One","con_acc_fk":%d,"con_usr_owner_fk":1}`, B))
			q := a.add("contacts", fmt.Sprintf(`{"con_name":"Quin Two","con_acc_fk":%d,"con_usr_owner_fk":1}`, B))
			if withDeal {
				a.add("opportunities", fmt.Sprintf(`{"opp_name":"D","opp_acc_fk":%d,"opp_con_fk":%d,"opp_amount":5,"opp_usr_owner_fk":1}`, B, q))
			}
			a.joinTwo("accounts", "acc", A, B)
			a.joinTwo("contacts", "con", p, q)
			a.partTwo("accounts", "acc", A, B, 200)
			a.partTwo("contacts", "con", p, q, 200)
			if x := a.row("contacts", q); x["con_acc_fk"] != float64(B) {
				t.Errorf("the second person of B (%d) is now of %v", B, x["con_acc_fk"])
			}
		})
	}
}

// One reminder went to the merged customer, about overdue invoices of both. It
// was sent, and stays with the one that stayed.
func TestReminderStaysAfterUndo(t *testing.T) {
	a, as := trade(t)
	as("admin")
	late := map[any]bool{}
	for _, x := range a.list("invoice_parts") {
		if x["ivp_open"].(float64) > 0 && x["ivp_due"].(string) < "2026-12-23" {
			late[x["ivp_acc_fk"]] = true
		}
	}
	t.Log("late", late)
	var two []int
	for id := range 9 {
		if late[float64(id)] && a.row("accounts", id)["acc_currency"] == "USD" {
			two = append(two, id)
		}
	}
	if len(two) < 2 {
		t.Skip(two)
	}
	a.joinTwo("accounts", "acc", two[0], two[1])
	a.does("remind_account", "accounts", two[0], `"rmd_until":"2027-01-10"`, 200)
	id := a.last("reminders", "rmd")
	a.partTwo("accounts", "acc", two[0], two[1], 200)
	a.holds("reminders", id, map[string]any{"rmd_acc_fk": two[0]})
}

// A payment of both cannot be cancelled, so it keeps them together.
func TestPaymentHoldsUndo(t *testing.T) {
	a, as := trade(t)
	as("admin")
	a.joinTwo("accounts", "acc", 1, 4)
	open := 0.0
	for _, x := range a.list("invoices") {
		if x["inv_acc_fk"] == 1.0 && x["inv_status"] == "Open" {
			open += x["inv_balance"].(float64)
		}
	}
	a.does("collect_account", "accounts", 1, fmt.Sprintf(`"pay_amount":%.2f,"pay_date":"2026-12-21","pay_reference":"BOTH"`, open), 200)
	id := a.last("payments", "pay")
	has(t, a.partTwo("accounts", "acc", 1, 4, 422), "belongs to both", fmt.Sprintf("PAY-%d", id))
}

// tried sends a request and gives whatever comes back.
func (a *suite) tried(method, path, body string) string {
	r := httptest.NewRequest(method, "http://localhost"+path, bytes.NewBufferString(body))
	r.Header.Set("Accept", "application/json")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+a.token)
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	return fmt.Sprint(w.Code, " ", w.Body.String())
}

// Hours for an issue of 4 were written before the merge, and billed after it.
func TestHoursBilledAfter(t *testing.T) {
	for _, when := range []string{"before", "after"} {
		t.Run("hours "+when+" the merge", func(t *testing.T) {
			a, as := trade(t)
			as("admin")
			i := a.add("issues", `{"iss_name":"I4","iss_acc_fk":4,"iss_source":"Email","iss_usr_fk":2,"iss_billable":true}`)
			log := func() {
				a.does("log_issue_time", "issues", i, `"tim_date":"2026-12-20","tim_hours":2,"tim_prd_fk":3`, 200)
				a.approved("admin")
				as("admin")
			}
			if when == "before" {
				log()
			}
			a.joinTwo("accounts", "acc", 1, 4)
			if when == "after" {
				log()
			}
			a.does("solve_issue", "issues", i, `"iss_solution":"X"`, 200)
			a.does("bill_issue", "issues", i, `"inv_until":"2026-12-23"`, 200)
			h, inv := a.last("time", "tim"), a.last("invoices", "inv")
			if a.row("time", h)["tim_inv_fk"] != float64(inv) {
				t.Fatal(a.row("time", h))
			}
			out := a.apartNow(1, 4)
			x, y := a.row("issues", i), a.row("invoices", inv)
			if out[:3] == "200" && x["iss_acc_fk"] != y["inv_acc_fk"] {
				t.Errorf("the hours are for an issue of %v, and their invoice of %v is for %v", x["iss_acc_fk"], y["inv_amount"], y["inv_acc_fk"])
			}
		})
	}
}

// An older task, which names no customer, is tied to the other one as well.
func TestOldTaskTied(t *testing.T) {
	a, as := trade(t)
	as("admin")
	p := a.add("projects", `{"prj_name":"P1","prj_acc_fk":1,"prj_usr_owner_fk":1,"prj_prd_fk":3}`)
	d := a.add("opportunities", `{"opp_name":"D4","opp_acc_fk":4,"opp_amount":5,"opp_usr_owner_fk":1}`)
	mk := func() int {
		return a.add("tasks", fmt.Sprintf(`{"tsk_name":"T","tsk_opp_fk":%d,"tsk_usr_owner_fk":1}`, d))
	}
	tie := func(task int) {
		a.do("PATCH", fmt.Sprintf("/api/tasks/%d", task), fmt.Sprintf(`{"tsk_version":%s,"tsk_prj_fk":%d}`, a.version("tasks", task, "tsk"), p), 200)
	}
	old := mk()
	a.joinTwo("accounts", "acc", 1, 4)
	tie(old)
	if out := a.apartNow(1, 4); out[:3] == "200" {
		t.Error("an older task is about a deal of 4 and a project of 1, and nothing was said")
		a.joinTwo("accounts", "acc", 1, 4)
	}
	tie(mk())
}

func (a *suite) apartNow(keep, other int) string {
	return a.tried("POST", "/api/merges/accounts", fmt.Sprintf(`{"undo":%d,"keep_version":%s}`, other, a.version("accounts", keep, "acc")))
}

// Whatever was booked after the merge keeps two customers together: a copy of an invoice, money paid ahead, or a bill for
// hours on an issue that got its customer in between.
func TestBookedSinceMerge(t *testing.T) {
	for _, what := range []string{"copy", "subscription", "paid ahead", "issue", "asset"} {
		t.Run(what, func(t *testing.T) {
			a, as := trade(t)
			as("admin")
			src := a.add("invoices", `{"inv_name":"Service for four","inv_acc_fk":4,"invoice_lines":[{"ivl_name":"Workshop","ivl_quantity":1,"ivl_price":300}]}`)
			a.does("post_invoice", "invoices", src, "", 200)
			issue := a.add("issues", `{"iss_name":"From an email","iss_source":"Email","iss_usr_fk":2,"iss_billable":true}`)
			a.joinTwo("accounts", "acc", 1, 4)
			want := ""
			switch what {
			case "copy":
				a.does("repeat_invoice", "invoices", src, "", 200)
				made := a.last("invoices", "inv")
				a.does("post_invoice", "invoices", made, "", 200)
				want = fmt.Sprintf("INV-%d", made)
			case "subscription":
				a.does("recur_invoice", "invoices", src, `"rin_every":"Month","rin_next":"2026-12-23","rin_auto":true`, 200)
				want = fmt.Sprintf("RIN-%d", a.last("recurring_invoices", "rin"))
			case "asset":
				a.does("sell_asset", "assets", 3, `"dsp_date":"2026-12-15","dsp_acc_fk":1,"dsp_price":30000,"dsp_txc_fk":1`, 200)
				want = fmt.Sprintf("DSP-%d", a.last("disposals", "dsp"))
			case "paid ahead":
				a.does("collect_account", "accounts", 1, `"pay_amount":500,"pay_date":"2026-12-21","pay_reference":"FOUR","payment_lines":[]`, 200)
				want = fmt.Sprintf("PAY-%d", a.last("payments", "pay"))
			case "issue":
				a.do("PATCH", fmt.Sprintf("/api/issues/%d", issue), fmt.Sprintf(`{"iss_version":%s,"iss_acc_fk":1}`, a.version("issues", issue, "iss")), 200)
				has(t, a.get("/api/merges/accounts?undo=4"), fmt.Sprintf(`"key":"issues/%d"`, issue)) // it can be chosen
				a.does("log_issue_time", "issues", issue, `"tim_date":"2026-12-20","tim_hours":2,"tim_prd_fk":3`, 200)
				a.approved("admin")
				as("admin")
				a.does("solve_issue", "issues", issue, `"iss_solution":"X"`, 200)
				a.does("bill_issue", "issues", issue, `"inv_until":"2026-12-23"`, 200)
				made := a.last("invoices", "inv")
				if a.row("invoices", made)["inv_status"] == "Draft" {
					a.does("post_invoice", "invoices", made, "", 200)
				}
				want = fmt.Sprintf("INV-%d", made)
			}
			has(t, a.partTwo("accounts", "acc", 1, 4, 422), want+" was booked since the merge")
			if what == "subscription" {
				rin := a.last("recurring_invoices", "rin")
				a.does("end_invoices", "recurring_invoices", rin, "", 200)
				has(t, a.partTwo("accounts", "acc", 1, 4, 422), want+" was booked since the merge") // its last use can still be billed
			}
		})
	}
}

// An issue that got its customer since the merge goes to the one it is for.
func TestOlderIssueGoesAlong(t *testing.T) {
	a, as := trade(t)
	as("admin")
	issue := a.add("issues", `{"iss_name":"From an email","iss_source":"Email","iss_usr_fk":2}`)
	a.joinTwo("accounts", "acc", 1, 4)
	a.do("PATCH", fmt.Sprintf("/api/issues/%d", issue), fmt.Sprintf(`{"iss_version":%s,"iss_acc_fk":1}`, a.version("issues", issue, "iss")), 200)
	a.do("POST", "/api/merges/accounts", fmt.Sprintf(`{"undo":4,"keep_version":%s,"along":["issues/%d"]}`, a.version("accounts", 1, "acc"), issue), 200)
	a.holds("issues", issue, map[string]any{"iss_acc_fk": 4})
}

// A use of a credit across, at another exchange rate, taken back.
func TestCreditUseTakenBackCurrency(t *testing.T) {
	a, as := trade(t)
	as("admin")
	a.rate("CHF", "2026-01-01", 1.1)
	a.rate("CHF", "2026-12-05", 1.2)
	acc := func(n string) int {
		return a.add("accounts", fmt.Sprintf(`{"acc_name":%q,"acc_currency":"CHF","acc_usr_owner_fk":1}`, n))
	}
	A, B := acc("Alpha"), acc("Beta")
	bill := func(c int, day string) int {
		i := a.add("invoices", fmt.Sprintf(`{"inv_name":"W","inv_acc_fk":%d,"inv_issued":%q,"invoice_lines":[{"ivl_name":"W","ivl_quantity":1,"ivl_price":100,"ivl_lac_fk":4000}]}`, c, day))
		a.does("post_invoice", "invoices", i, "", 200)
		return i
	}
	i1, i2 := bill(A, "2026-12-02"), bill(B, "2026-12-10")
	due := a.row("invoices", i1)["inv_balance"].(float64)
	a.does("collect_invoice", "invoices", i1, fmt.Sprintf(`"pay_amount":%.2f,"pay_date":"2026-12-11","pay_reference":"ACH-77"`, due), 200)
	var line any
	for _, x := range a.list("invoice_lines") {
		if x["ivl_inv_fk"] == float64(i1) {
			line = x["ivl_id"]
		}
	}
	if line == nil {
		line = a.row("invoices", i1)["invoice_lines"].([]any)[0].(map[string]any)["ivl_id"]
	}
	a.does("credit_invoice", "invoices", i1, fmt.Sprintf(`"crd_date":"2026-12-12","crd_reason":"R","credit_lines":[{"crl_ivl_fk":%v,"crl_quantity":1,"crl_returned":0}]`, line), 200)
	c := a.last("credits", "crd")
	a.joinTwo("accounts", "acc", A, B)
	a.does("use_credit", "credits", c, fmt.Sprintf(`"cru_inv_paid_fk":%d,"cru_date":"2026-12-21"`, i2), 200)
	a.does("undo_credit_use", "credit_uses", a.last("credit_uses", "cru"), "", 200)
	out := a.apartNow(A, B)
	if out[:3] != "200" {
		t.Error("the use was taken back, and the undo is still refused")
	}
	a.receivablesHold()
}

// While two customers are one, a document copies the tax of either. Taken back,
// none may be left with the tax of the other one.
func TestTaxCopiedWhileMerged(t *testing.T) {
	a, as := trade(t)
	as("admin")
	exempt, taxed := 0, 0
	for _, x := range a.list("tax_codes") {
		if x["txc_name"] == "Exempt" {
			exempt = int(x["txc_id"].(float64))
		} else if v, _ := x["txc_rate"].(float64); v > 0 && taxed == 0 {
			taxed = int(x["txc_id"].(float64))
		}
	}
	draft := func(acc int) int {
		return a.add("invoices", fmt.Sprintf(`{"inv_name":"Work","inv_acc_fk":%d,"invoice_lines":[{"ivl_name":"W","ivl_quantity":1,"ivl_price":300}]}`, acc))
	}
	change := func(id int, what string) {
		t.Helper()
		a.do("PATCH", fmt.Sprintf("/api/invoices/%d", id), fmt.Sprintf(`{"inv_version":%s,%s}`, a.version("invoices", id, "inv"), what), 200)
	}

	// The one that stays had no tax and no address of its own.
	A := a.add("accounts", `{"acc_name":"Alpha","acc_usr_owner_fk":1}`)
	B := a.add("accounts", fmt.Sprintf(`{"acc_name":"Beta","acc_usr_owner_fk":1,"acc_txc_own_fk":%d,"acc_address":"Beta street 2"}`, taxed))
	a.joinTwo("accounts", "acc", A, B)
	n := draft(A)
	a.holds("invoices", n, map[string]any{"inv_txc_fk": taxed, "inv_address": "Beta street 2"})
	has(t, a.partTwo("accounts", "acc", A, B, 422), fmt.Sprintf("INV-%d belongs to ACC-%d and has another", n, A))
	change(n, `"inv_txc_fk":null`)
	a.partTwo("accounts", "acc", A, B, 200)
	if x := a.row("invoices", n); x["inv_address"] != nil {
		t.Error("the invoice of the one that stayed has the address of the other", x["inv_address"])
	}

	// Somebody picks the customer of an older draft of the other one again.
	C := a.add("accounts", fmt.Sprintf(`{"acc_name":"Gamma","acc_usr_owner_fk":1,"acc_txc_own_fk":%d}`, exempt))
	D := a.add("accounts", fmt.Sprintf(`{"acc_name":"Delta","acc_usr_owner_fk":1,"acc_txc_own_fk":%d}`, taxed))
	n = draft(D)
	a.joinTwo("accounts", "acc", C, D)
	change(n, `"inv_acc_fk":2`)
	change(n, fmt.Sprintf(`"inv_acc_fk":%d`, C))
	has(t, a.partTwo("accounts", "acc", C, D, 422), fmt.Sprintf("INV-%d belongs to ACC-%d and has another", n, D))
	a.does("post_invoice", "invoices", n, "", 200)
	has(t, a.partTwo("accounts", "acc", C, D, 422), fmt.Sprintf("INV-%d was booked since the merge", n))

	// The tax of the two together changed after a draft had copied it.
	E := a.add("accounts", fmt.Sprintf(`{"acc_name":"Epsilon","acc_usr_owner_fk":1,"acc_txc_own_fk":%d}`, exempt))
	F := a.add("accounts", fmt.Sprintf(`{"acc_name":"Zeta","acc_usr_owner_fk":1,"acc_txc_own_fk":%d}`, taxed))
	project := a.add("projects", fmt.Sprintf(`{"prj_name":"For Zeta","prj_acc_fk":%d,"prj_usr_owner_fk":1,"prj_prd_fk":3}`, F))
	a.joinTwo("accounts", "acc", E, F)
	n = a.add("invoices", fmt.Sprintf(`{"inv_name":"Work","inv_acc_fk":%d,"inv_prj_fk":%d,"invoice_lines":[{"ivl_name":"W","ivl_quantity":1,"ivl_price":300}]}`, E, project))
	a.do("PATCH", fmt.Sprintf("/api/accounts/%d", E), fmt.Sprintf(`{"acc_version":%s,"acc_txc_own_fk":%d}`, a.version("accounts", E, "acc"), taxed), 200)
	has(t, a.partTwo("accounts", "acc", E, F, 422), fmt.Sprintf("INV-%d belongs to ACC-%d and has another", n, F))
	change(n, fmt.Sprintf(`"inv_txc_fk":%d`, taxed))
	a.partTwo("accounts", "acc", E, F, 200)
	a.holds("invoices", n, map[string]any{"inv_acc_fk": F, "inv_txc_fk": taxed})
}

// A price list that comes from the customer group is not in the history of the
// customer. The group changes after an order copied it.
func TestGroupChangedWhileMerged(t *testing.T) {
	a, as := trade(t)
	as("admin")
	list := func(name string, price float64) int {
		l := a.add("price_lists", fmt.Sprintf(`{"prl_name":%q}`, name))
		a.add("prices", fmt.Sprintf(`{"prc_prl_fk":%d,"prc_prd_fk":3,"prc_price":%v,"prc_from":"2026-01-01"}`, l, price))
		return l
	}
	group := func(name string, l int) int {
		return a.add("customer_groups", fmt.Sprintf(`{"cgr_name":%q,"cgr_prl_fk":%d}`, name, l))
	}
	cheap, dear := list("cheap", 100), list("dear", 800)
	g1, g2 := group("one", cheap), group("two", dear)
	A := a.add("accounts", fmt.Sprintf(`{"acc_name":"Alpha","acc_usr_owner_fk":1,"acc_cgr_fk":%d}`, g1))
	B := a.add("accounts", fmt.Sprintf(`{"acc_name":"Beta","acc_usr_owner_fk":1,"acc_cgr_fk":%d}`, g2))
	d := a.add("opportunities", fmt.Sprintf(`{"opp_name":"D","opp_acc_fk":%d,"opp_amount":5,"opp_usr_owner_fk":1}`, B))
	a.joinTwo("accounts", "acc", A, B)
	o := a.add("orders", fmt.Sprintf(`{"sor_name":"O","sor_acc_fk":%d,"sor_opp_fk":%d,"order_lines":[{"sol_prd_fk":3,"sol_quantity":1}]}`, A, d))
	has(t, a.apartNow(A, B), "422", "another price list")
	a.do("PATCH", fmt.Sprintf("/api/accounts/%d", A), fmt.Sprintf(`{"acc_version":%s,"acc_cgr_fk":%d}`, a.version("accounts", A, "acc"), g2), 200)
	has(t, a.apartNow(A, B), "422", fmt.Sprintf("SOR-%d belongs to ACC-%d and has another price list", o, B))
	a.do("PATCH", fmt.Sprintf("/api/orders/%d", o), fmt.Sprintf(`{"sor_version":%s,"sor_prl_fk":%d}`, a.version("orders", o, "sor"), dear), 200)
	a.partTwo("accounts", "acc", A, B, 200)
	a.holds("orders", o, map[string]any{"sor_acc_fk": B, "sor_prl_fk": dear})
}

// The tax code of the two was cleared, a draft copied nothing, and the other
// one comes back with its code.
func TestTaxClearedWhileMerged(t *testing.T) {
	a, as := trade(t)
	as("admin")
	taxed := 0
	for _, x := range a.list("tax_codes") {
		if v, _ := x["txc_rate"].(float64); v > 0 && taxed == 0 {
			taxed = int(x["txc_id"].(float64))
		}
	}
	A := a.add("accounts", `{"acc_name":"Alpha","acc_usr_owner_fk":1}`)
	B := a.add("accounts", fmt.Sprintf(`{"acc_name":"Beta","acc_usr_owner_fk":1,"acc_txc_own_fk":%d}`, taxed))
	p := a.add("projects", fmt.Sprintf(`{"prj_name":"P","prj_acc_fk":%d,"prj_usr_owner_fk":1,"prj_prd_fk":3}`, B))
	a.joinTwo("accounts", "acc", A, B)
	a.do("PATCH", fmt.Sprintf("/api/accounts/%d", A), fmt.Sprintf(`{"acc_version":%s,"acc_txc_own_fk":null}`, a.version("accounts", A, "acc")), 200)
	n := a.add("invoices", fmt.Sprintf(`{"inv_name":"W","inv_acc_fk":%d,"inv_prj_fk":%d,"invoice_lines":[{"ivl_name":"W","ivl_quantity":1,"ivl_price":300}]}`, A, p))
	has(t, a.apartNow(A, B), "422", fmt.Sprintf("INV-%d belongs to ACC-%d and has another tax", n, B))
}
