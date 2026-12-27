package erp_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

func (a *suite) post(path string, status int, pairs ...string) string {
	a.t.Helper()
	form := url.Values{}
	for i := 0; i < len(pairs); i += 2 {
		form.Add(pairs[i], pairs[i+1])
	}
	return a.form(path, "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), status)
}

var newID = regexp.MustCompile(`"[a-z]{3}_id":([0-9]+)`)

func idIn(t *testing.T, text string) string {
	t.Helper()
	m := newID.FindStringSubmatch(text)
	if m == nil {
		t.Fatal(text)
	}
	return m[1]
}

// rows reads a resource through the API.
// numberIn reads one number of an answer that holds several records.
func numberIn(t *testing.T, field, text string) string {
	t.Helper()
	m := regexp.MustCompile(`"` + field + `":(\d+)`).FindStringSubmatch(text)
	if m == nil {
		t.Fatal("no ", field, " in ", text)
	}
	return m[1]
}

func (a *suite) rows(route string) []map[string]any {
	a.t.Helper()
	var out []map[string]any
	if e := json.Unmarshal([]byte(a.get("/api/"+route)), &out); e != nil {
		a.t.Fatal(e)
	}
	return out
}
func (a *suite) perform(name, route, id, more string, status int) string {
	a.t.Helper()
	var x map[string]any
	json.Unmarshal([]byte(a.get("/api/"+route+"/"+id)), &x)
	for k, v := range x {
		if strings.HasSuffix(k, "_version") {
			return a.do("POST", "/api/actions/"+name, fmt.Sprintf(`{"id":%s,"version":%v%s}`, id, v, more), status)
		}
	}
	a.t.Fatal("no version in ", route)
	return ""
}

// Agreements make their documents on the right days, also those from before the
// server was started, and post them when they may.
func TestRecurring(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), Mailer: &bk.Mailer{Folder: t.TempDir(), From: "office@fieldwork.example"}, HoldSchedules: true, DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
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
		{Login: "controller", User: 4, Role: "finance", Secret: "finance"},
		{Login: "seller", User: 1, Role: "sales", Secret: "sales", Purposes: []string{"sales"}},
		{Login: "purchasing", User: 2, Role: "buyer", Secret: "buyer"},
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
	}
	day := func(months, days int) string { return clock().UTC().AddDate(0, months, days).Format(time.DateOnly) }
	engine, e := bk.Open(o)
	if e != nil {
		t.Fatal(e)
	}
	a := &suite{t, engine.Handler(), "finance"}

	// A bill every week since two weeks ago, posted without a review, and an
	// invoice that waits as a draft.
	bill := idIn(t, a.do("POST", "/api/recurring_bills", `{"rbl_name":"Coffee","rbl_sup_fk":1,"rbl_every":"Week","rbl_next":"`+day(0, -14)+`","rbl_auto":true,"recurring_bill_lines":[{"rbn_name":"Beans","rbn_quantity":3,"rbn_price":20,"rbn_lac_fk":6000}]}`, 200))
	invoice := numberIn(t, "rin_id", a.do("POST", "/api/recurring_invoices", `{"rin_name":"Advice","rin_acc_fk":2,"rin_every":"Week","rin_next":"`+day(0, 0)+`","rin_until":"`+day(0, 6)+`","recurring_invoice_lines":[{"rnl_name":"Hours","rnl_quantity":2,"rnl_price":100,"rnl_txc_fk":2}]}`, 200))
	// This one cannot be booked, because its month is closed.
	shut := idIn(t, a.do("POST", "/api/recurring_bills", `{"rbl_name":"Old rent","rbl_sup_fk":1,"rbl_every":"Year","rbl_next":"2026-10-20","rbl_auto":true,"recurring_bill_lines":[{"rbn_name":"Rent","rbn_quantity":1,"rbn_price":20,"rbn_lac_fk":6000}]}`, 200))
	bills, invoices, entries := len(a.rows("bills")), len(a.rows("invoices")), len(a.rows("postings"))
	has(t, a.get("/schedules"), "Off on this server")
	engine.Close()

	o.HoldSchedules = false
	if engine, e = bk.Open(o); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { engine.Close() })
	a = &suite{t, engine.Handler(), "finance"}
	for i := 0; i < 80 && !strings.Contains(a.get("/api/recurring_bills/"+bill), `"rbl_next":"`+day(0, 7)+`"`); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	for i := 0; i < 50 && !strings.Contains(a.get("/api/recurring_invoices/"+invoice), `"rin_next":"`+day(0, 7)+`"`); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	has(t, a.get("/api/recurring_bills/"+bill), `"rbl_next":"`+day(0, 7)+`"`, `"rbl_made":180`)
	// Its last day is still to come, so the subscription goes on until then.
	has(t, a.get("/api/recurring_invoices/"+invoice), `"rin_status":"Active"`, `"rin_made":0`, `"rin_next":"`+day(0, 7)+`"`, `"rin_open":0`)
	made := []string{}
	for _, x := range a.rows("bills") {
		if fmt.Sprint(x["bil_rbl_fk"]) == bill {
			made = append(made, fmt.Sprint(x["bil_date"], " ", x["bil_status"], " ", x["bil_amount"]))
		}
	}
	if want := []string{day(0, -14) + " Open 60", day(0, -7) + " Open 60", day(0, 0) + " Open 60"}; strings.Join(made, ",") != strings.Join(want, ",") {
		t.Fatal(made)
	}
	if n, m := len(a.rows("bills"))-bills, len(a.rows("invoices"))-invoices; n < 3 || m < 1 {
		t.Fatal(n, m)
	}
	if n := len(a.rows("postings")) - entries; n < 3 {
		t.Fatal(n)
	}
	has(t, a.get("/api/recurring_bills/"+shut), `"rbl_next":"2026-10-20"`)
	has(t, a.get("/api/schedules"), "Old rent: ", "closed")
	has(t, a.get("/inbox"), "Recurring bills: 1 not done")
	has(t, a.get("/schedules"), "3 done", "Recurring bills", "Pause")
	has(t, a.get("/recurring_bills/"+bill), "Next dates", "Every week")

	// The draft goes out once somebody posts it.
	draft := ""
	for _, x := range a.rows("invoices") {
		if fmt.Sprint(x["inv_rin_fk"]) == invoice {
			if x["inv_status"] != "Draft" || x["inv_issued"] != day(0, 0) {
				t.Fatal(x)
			}
			draft = fmt.Sprint(x["inv_id"])
		}
	}
	has(t, a.get("/inbox?source=invoices_to_post"), "Advice")
	a.email(403, "about", "invoices/"+draft, "to", "a@b.example", "subject", "x", "body", "y", "do", "send")
	has(t, a.perform("post_invoice", "invoices", draft, "", 200), `"inv_status":"Open"`, `"inv_amount":216.5`, `"inv_balance":216.5`)
	has(t, a.get("/api/recurring_invoices/"+invoice), `"rin_made":216.5`)
	a.perform("resume_invoices", "recurring_invoices", invoice, `,"rin_next":"`+day(0, 9)+`"`, 409)

	// Making one early moves the date on. A pause stops the agreement.
	has(t, a.perform("make_bill", "recurring_bills", bill, "", 200), `"rbl_next":"`+day(0, 14)+`"`)
	has(t, a.perform("pause_bills", "recurring_bills", bill, "", 200), "Paused")
	a.perform("make_bill", "recurring_bills", bill, "", 409)
	has(t, a.perform("resume_bills", "recurring_bills", bill, `,"rbl_next":"`+day(0, 3)+`"`, 200), "Active")
	has(t, a.perform("end_bills", "recurring_bills", bill, "", 200), "Ended")

	// An existing bill becomes an agreement.
	a.perform("recur_bill", "bills", "1", `,"rbl_every":"Month","rbl_next":"`+day(1, 0)+`","rbl_auto":false`, 409)
	has(t, a.perform("recur_bill", "bills", "6", `,"rbl_every":"Quarter","rbl_next":"`+day(1, 0)+`","rbl_auto":false`, 200), `"bil_id":6`)

	// Every month has its last day.
	last := numberIn(t, "rin_id", a.do("POST", "/api/recurring_invoices", `{"rin_name":"Month end","rin_acc_fk":2,"rin_every":"Month","rin_next":"2031-01-31","recurring_invoice_lines":[{"rnl_name":"Hours","rnl_price":10}]}`, 200))
	has(t, a.get("/recurring_invoices/"+last), "Jan 31, 2031", "Feb 28, 2031", "Mar 31, 2031", "Apr 30, 2031")

	// Other roles neither see nor change any of this.
	for _, token := range []string{"sales", "buyer"} {
		b := &suite{t, a.h, token}
		b.do("GET", "/schedules", "", 404)
		b.do("GET", "/recurring_bills", "", 404)
		// Sales see what their customers pay for, and only finance changes it.
		status := 404
		if token == "sales" {
			status = 200
		}
		b.do("GET", "/api/recurring_invoices", "", status)
		b.do("POST", "/api/actions/let_end", `{"id":2,"version":1,"rin_until":"2030-01-01"}`, 403)
		b.post("/api/schedules", 403, "name", "recurring_bills", "do", "pause")
		b.do("POST", "/api/actions/post_invoice", `{"id":1,"version":1}`, 403)
	}
	has(t, a.post("/api/schedules", 200, "name", "recurring_bills", "do", "pause"), `"on":false`)
	has(t, a.get("/schedules"), "Start again", "Paused")
}

// An invoice without an order is written, changed, posted, paid and voided like
// a bill.
func TestInvoiceWithoutOrder(t *testing.T) {
	apart(t)
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", Identities: []bk.Identity{{Login: "controller", User: 4, Role: "finance", Secret: "finance"}}})
	a.token = "finance"
	new := func(lines string, status int) string {
		return a.do("POST", "/api/invoices", `{"inv_name":"Training day","inv_acc_fk":4,"inv_issued":"2026-12-20","invoice_lines":[`+lines+`]}`, status)
	}
	// Goods leave the warehouse with a delivery, never with an invoice alone.
	new(`{"ivl_prd_fk":6,"ivl_quantity":1}`, 422)
	id := idIn(t, new(`{"ivl_prd_fk":10,"ivl_quantity":2},{"ivl_name":"Travel","ivl_price":80,"ivl_txc_fk":1,"ivl_lac_fk":4200}`, 200))
	text := a.get("/api/invoices/" + id)
	has(t, text, `"inv_status":"Draft"`, `"inv_ter_fk":5`, `900 Congress Avenue`)
	has(t, a.get("/invoices/"+id), "Post invoice", "Cancel invoice", "Training day")
	before := a.get("/api/reports/trial_balance")
	has(t, a.perform("post_invoice", "invoices", id, "", 200), `"inv_status":"Open"`)
	if after := a.get("/api/reports/trial_balance"); after == before {
		t.Fatal("nothing was booked")
	}
	var x map[string]any
	json.Unmarshal([]byte(a.get("/api/invoices/"+id)), &x)
	// Three instalments, from the terms of the customer.
	n := 0
	for _, y := range a.rows("invoice_parts") {
		if fmt.Sprint(y["ivp_inv_fk"]) == id {
			n++
		}
	}
	if n != 3 {
		t.Fatal(n)
	}
	a.do("PATCH", "/api/invoices/"+id, fmt.Sprintf(`{"inv_version":%v,"inv_name":"Other"}`, x["inv_version"]), 422)
	has(t, a.perform("credit_invoice", "invoices", id, `,"crd_date":"2026-12-21","crd_reason":"No travel","credit_lines":[{"crl_ivl_fk":`+a.line(id, "Travel")+`,"crl_quantity":1,"crl_returned":0}]`, 200), `"inv_credited":80`)
	a.perform("void_invoice", "invoices", id, "", 409)
	copy := a.perform("repeat_invoice", "invoices", id, "", 200)
	has(t, copy, "Training day")
	second := idIn(t, new(`{"ivl_name":"Workshop","ivl_price":300}`, 200))
	has(t, a.perform("cancel_invoice", "invoices", second, "", 200), "Cancelled")
	a.perform("post_invoice", "invoices", second, "", 409)
	third := idIn(t, new(`{"ivl_name":"Workshop","ivl_price":300}`, 200))
	a.perform("post_invoice", "invoices", third, "", 200)
	has(t, a.perform("void_invoice", "invoices", third, "", 200), `"inv_status":"Void"`)
	// Nobody opens an invoice without posting it.
	a.do("POST", "/api/invoices", `{"inv_name":"Sneaky","inv_status":"Open","inv_acc_fk":4,"invoice_lines":[{"ivl_name":"x","ivl_price":5}]}`, 422)
	has(t, a.get("/print/invoices/"+second), "Cancelled")
}
func (a *suite) line(invoice, name string) string {
	a.t.Helper()
	var x struct {
		Lines []map[string]any `json:"invoice_lines"`
	}
	json.Unmarshal([]byte(a.get("/api/invoices/"+invoice)), &x)
	for _, y := range x.Lines {
		if y["ivl_name"] == name {
			return fmt.Sprint(y["ivl_id"])
		}
	}
	a.t.Fatal("no line ", name)
	return ""
}

// The weekly check only proposes reminders. A person writes and sends them.
func TestProposedReminders(t *testing.T) {
	apart(t)
	outbox := t.TempDir()
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), Mailer: &bk.Mailer{Folder: outbox, From: "office@fieldwork.example"}, Identities: []bk.Identity{
		{Login: "controller", User: 4, Role: "finance", Secret: "finance", Purposes: []string{"sales"}},
		{Login: "seller", User: 1, Role: "sales", Secret: "sales", Purposes: []string{"sales"}}}})
	a.token = "finance"
	text := a.get("/inbox?source=reminders_to_write")
	has(t, text, "Meridian")
	lacks(t, text, "Harbor Foods")
	reminders := len(a.rows("reminders"))
	has(t, a.post("/api/schedules", 200, "name", "payment_reminders", "do", "run"), `"done":[{},{},{},{}]`)
	has(t, a.get("/aging?scope=to_remind"), "Harbor Foods", "Meridian", "Arcwell")
	if len(a.rows("reminders")) != reminders {
		t.Fatal("a reminder was written without a person")
	}
	has(t, a.perform("skip_reminder", "accounts", "5", "", 200), `"acc_id":5`)
	list := ""
	for _, id := range []string{"2", "7"} {
		a.perform("remind_account", "accounts", id, `,"rmd_until":"`+clock().AddDate(0, 0, 7).Format(time.DateOnly)+`"`, 200)
	}
	for _, x := range a.rows("reminders")[reminders:] {
		if x["rmd_sent"] != nil {
			t.Fatal(x)
		}
		list += "," + fmt.Sprint(x["rmd_id"])
	}
	list = strings.TrimPrefix(list, ",")
	lacks(t, a.get("/inbox?source=reminders_to_write"), "Meridian", "Harbor Foods")
	// A customer who was reminded is left alone for two weeks.
	has(t, a.post("/api/schedules", 200, "name", "payment_reminders", "do", "run"), `"done":[{}`)
	lacks(t, a.get("/inbox?source=reminders_to_write"), "Meridian", "Harbor Foods")
	has(t, a.get("/inbox?source=reminders_to_send"), "Meridian")

	// One email for each reminder, with its letter.
	has(t, a.get("/email?about=reminders&rows="+list), "Email 2", "Send 2 emails", "accounts@meridian.example", "accounts@harborfoods.example")
	(&suite{t, a.h, "sales"}).email(403, "do", "each", "about", "reminders", "rows", list)
	reply := a.email(200, "do", "each", "about", "reminders", "rows", list)
	has(t, reply, `"failed":[]`, `/email?about=reminders`)
	for _, x := range a.rows("reminders")[reminders:] {
		if x["rmd_sent"] == nil {
			t.Fatal(x)
		}
	}
	href := strings.ReplaceAll(regexp.MustCompile(`"href":"([^"]+)"`).FindStringSubmatch(reply)[1], `\u0026`, "&")
	has(t, a.get(href), "2 on the way", "Undo all")
	if files, _ := filepath.Glob(filepath.Join(outbox, "*")); len(files) != 0 {
		t.Fatal("an email left before anyone could take it back")
	}
}

// An installation of the version before recurring documents opens with its data.
func TestUpgradeToRecurring(t *testing.T) {
	apart(t)
	data, e := os.ReadFile("testdata/before-recurring.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(file, data, 0600)
	for _, first := range []bool{true, false} {
		a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
		has(t, a.get("/api/invoices/1"), `"inv_status":"Open"`, `"inv_sor_fk":2`, `"inv_balance":56000`)
		if first {
			has(t, a.get("/reminders?scope=to_send"), "Nothing matches")
		}
		for _, page := range []string{"/home", "/schedules", "/recurring_bills", "/recurring_invoices", "/invoices/1", "/aging"} {
			a.get(page)
		}
		if !first {
			has(t, a.get("/reminders?scope=to_send"), "Meridian")
			continue
		}
		a.perform("remind_account", "accounts", "7", `,"rmd_until":"`+clock().AddDate(0, 0, 7).Format(time.DateOnly)+`"`, 200)
	}
}
func lacks(t *testing.T, s string, words ...string) {
	t.Helper()
	for _, x := range words {
		if strings.Contains(s, x) {
			at := strings.Index(s, x)
			t.Fatalf("%q is in …%s…", x, s[max(0, at-150):min(len(s), at+150)])
		}
	}
}
