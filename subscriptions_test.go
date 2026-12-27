package erp_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// A subscription bills its periods, what was used above what is included, and
// what changed halfway. Its prices rise on their day, and it ends on its last
// day with everything up to that day billed.
func TestSubscriptions(t *testing.T) {
	apart(t)
	var ahead atomic.Int64
	now := func() time.Time { return clock().Add(time.Duration(ahead.Load())) }
	o := bk.Options{Now: now, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Mailer: &bk.Mailer{Folder: t.TempDir(), From: "office@fieldwork.example"}}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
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
		{Login: "boss", User: 1, Role: "executive", Secret: "boss"},
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
	}
	a := open(t, o)
	a.token = "finance"
	// Every date is counted from January 2027, when the test begins.
	ahead.Store(int64(time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC).Sub(clock())))
	at := func(day string) {
		t.Helper()
		d, e := time.Parse(time.DateOnly, day)
		if e != nil {
			t.Fatal(e)
		}
		ahead.Store(int64(d.Add(9 * time.Hour).Sub(clock())))
	}
	// bill makes the next invoice and tells what is on it.
	bill := func(id string) (string, []string) {
		t.Helper()
		before := len(a.rows("invoices"))
		a.perform("make_invoice", "recurring_invoices", id, "", 200)
		all := a.rows("invoices")
		if len(all) == before {
			return "", nil
		}
		last := 0
		for _, x := range all {
			if n := int(x["inv_id"].(float64)); n > last {
				last = n
			}
		}
		var out []string
		for _, x := range a.rows("invoice_lines") {
			if int(x["ivl_inv_fk"].(float64)) == last {
				out = append(out, fmt.Sprintf("%v %v-%v %v x %v", x["ivl_name"], x["ivl_from"], x["ivl_through"], x["ivl_quantity"], x["ivl_price"]))
			}
		}
		return fmt.Sprint(last), out
	}
	want := func(got []string, lines ...string) {
		t.Helper()
		if strings.Join(got, "\n") != strings.Join(lines, "\n") {
			t.Fatalf("on the invoice:\n%s\nwanted:\n%s", strings.Join(got, "\n"), strings.Join(lines, "\n"))
		}
	}

	made := a.do("POST", "/api/recurring_invoices", `{"rin_name":"Sensors","rin_acc_fk":2,"rin_every":"Month","rin_start":"2027-01-01","rin_next":"2027-01-01","recurring_invoice_lines":[{"rnl_name":"Seats","rnl_quantity":10,"rnl_price":31},{"rnl_name":"Calls","rnl_kind":"Use","rnl_included":100,"rnl_per":10,"rnl_price":2,"rnl_rises":false,"rnl_meter":"CALLS-2"}]}`, 200)
	id := numberIn(t, "rin_id", made)
	_, lines := bill(id)
	want(lines, "Seats 2027-01-01-2027-01-31 10 x 31")

	// Use comes from a file under the name of the meter, and never counts twice.
	csv := `{"name":"use.csv","text":"Meter,Date,Quantity,Reference\nCALLS-2,2027-01-10,90,W1\nCALLS-2,2027-01-20,60,W2\n"}`
	has(t, a.do("POST", "/import/subscription_usage", csv, 200), `"new":2`)
	a.do("POST", "/import/subscription_usage", csv, 422)
	at("2027-01-22")
	seats := fmt.Sprint(numberIn(t, "rnl_id", made))
	a.perform("change_quantity", "recurring_invoices", id, `,"rch_rnl_fk":`+seats+`,"rch_to":15,"rch_from":"2027-01-22"`, 200)
	a.perform("set_rise", "recurring_invoices", id, `,"rin_rise":10,"rin_rises":"2027-02-15"`, 200)
	at("2027-02-01")
	invoice, lines := bill(id)
	want(lines, "Calls 2027-01-01-2027-01-31 5 x 2", "Seats 2027-01-22-2027-01-31 5 x 10", "Seats 2027-02-01-2027-02-28 15 x 31")
	has(t, a.get("/recurring_invoices/"+id), "Sensors", "On the next invoice", "Prices rise")
	has(t, a.get("/invoices/"+invoice), "Sensors")

	// What is billed stays as it is. A correction goes on the next invoice.
	used := ""
	for _, x := range a.rows("subscription_usage") {
		if x["usg_reference"] == "W2" {
			used = fmt.Sprint(x["usg_id"])
			has(t, a.do("PATCH", "/api/subscription_usage/"+used, fmt.Sprintf(`{"usg_version":%v,"usg_quantity":10}`, x["usg_version"]), 422), "billed already")
		}
	}
	line := fmt.Sprint(a.entry("subscription_usage", used)["usg_rnl_fk"])
	a.do("POST", "/api/subscription_usage", `{"usg_rnl_fk":`+line+`,"usg_date":"2027-02-03","usg_quantity":130}`, 200)
	has(t, a.do("POST", "/api/subscription_usage", `{"usg_rnl_fk":`+line+`,"usg_date":"2027-01-20","usg_quantity":-10}`, 422), "Credit that document")
	a.do("POST", "/api/subscription_usage", `{"usg_rnl_fk":`+line+`,"usg_date":"2027-02-04","usg_quantity":-10}`, 200)

	// The rise counts for days from its own, so days that are billed already
	// keep their price. The next one is a year later.
	at("2027-03-01")
	a.perform("raise_prices", "recurring_invoices", id, "", 200)
	has(t, a.get("/api/recurring_invoices/"+id), `"rin_rises":"2028-02-15"`, `"rin_monthly":511.5`)
	a.perform("raise_prices", "recurring_invoices", id, "", 409)
	_, lines = bill(id)
	want(lines, "Calls 2027-02-01-2027-02-28 2 x 2", "Seats 2027-03-01-2027-03-31 15 x 34.1")

	// Halfway April is the end. The last invoice covers a part of the month.
	at("2027-04-01")
	a.perform("let_end", "recurring_invoices", id, `,"rin_until":"2027-04-15","rin_reason":"Went elsewhere"`, 200)
	a.perform("keep_on", "recurring_invoices", id, "", 200)
	a.perform("let_end", "recurring_invoices", id, `,"rin_until":"2027-04-15","rin_reason":"Went elsewhere"`, 200)
	last, lines := bill(id)
	want(lines, "Seats 2027-04-01-2027-04-15 15 x 17.05")

	// An invoice that is taken back gives its days and its use back. They are on
	// the next one, and what was used can be put right again.
	for _, wrong := range []string{invoice, last} {
		a.perform("post_invoice", "invoices", wrong, "", 200)
		has(t, a.perform("void_invoice", "invoices", wrong, "", 200), `"inv_status":"Void"`)
	}
	a.do("PATCH", "/api/subscription_usage/"+used, fmt.Sprintf(`{"usg_version":%v,"usg_quantity":80}`, a.entry("subscription_usage", used)["usg_version"]), 200)
	last, lines = bill(id)
	want(lines, "Calls 2027-01-01-2027-01-31 7 x 2", "Seats 2027-01-22-2027-01-31 5 x 10", "Seats 2027-02-01-2027-02-28 15 x 31", "Seats 2027-04-01-2027-04-15 15 x 17.05")
	// It has ended by now. When that invoice goes too, somebody bills the rest.
	a.perform("bill_left", "recurring_invoices", id, "", 409)
	a.perform("cancel_invoice", "invoices", last, "", 200)
	has(t, a.get("/recurring_invoices/"+id), "Still to bill", "Bill what is left")
	has(t, a.get("/inbox"), "Ended, not billed in full")
	rest := lines
	a.perform("bill_left", "recurring_invoices", id, "", 200)
	lines = nil
	for _, x := range a.rows("invoice_lines") {
		if int(x["ivl_inv_fk"].(float64)) == a.last("invoices", "inv") {
			lines = append(lines, fmt.Sprintf("%v %v-%v %v x %v", x["ivl_name"], x["ivl_from"], x["ivl_through"], x["ivl_quantity"], x["ivl_price"]))
		}
	}
	want(lines, rest...)
	a.perform("bill_left", "recurring_invoices", id, "", 409)
	var steps []string
	for _, x := range a.rows("recurring_steps") {
		if fmt.Sprint(x["rst_rin_fk"]) == id {
			steps = append(steps, fmt.Sprintf("%v %v %v", x["rst_day"], x["rst_kind"], x["rst_after"]))
		}
	}
	if got := strings.Join(steps, ", "); got != "2027-01-01 New 310, 2027-01-22 More 465, 2027-03-01 Price rise 511.5, 2027-04-01 Ended 0" {
		t.Fatal(got)
	}
	has(t, a.get("/subscriptions"), "Active subscriptions today", "Prices that rise next")

	// A plan gives a new customer its lines and terms.
	a.perform("subscribe", "plans", "1", `,"rin_acc_fk":3,"rin_start":"2027-04-01","rin_next":"2027-04-01"`, 200)
	copied := ""
	for _, x := range a.rows("recurring_invoices") {
		if fmt.Sprint(x["rin_acc_fk"], " ", x["rin_pln_fk"]) == "3 1" {
			copied = fmt.Sprint(x["rin_name"], ", ", x["rin_monthly"], " a month, ", x["rin_term"], " until ", x["rin_renews"], ", say so by ", x["rin_say"], ", ", x["rin_rise"], "% on ", x["rin_rises"])
		}
	}
	if copied != "Monitoring, 180 a month, Year until 2028-04-01, say so by 2028-02-01, 3% on 2028-04-01" {
		t.Fatal(copied)
	}

	// Only a rise that is near starts a letter about new prices.
	if letter := a.get("/email?about=recurring_invoices/3"); strings.Contains(letter, "New prices for") {
		t.Fatal("a letter about new prices without a rise")
	}
	// Sales and the board read, and only finance changes.
	for _, token := range []string{"sales", "boss"} {
		b := &suite{t, a.h, token}
		has(t, b.get("/recurring_invoices/1"), "Monitoring subscription")
		has(t, b.get("/subscriptions"), "Active subscriptions today")
		b.do("POST", "/api/actions/pause_invoices", `{"id":1,"version":1}`, 403)
		b.do("POST", "/api/plans", `{"pln_name":"Mine"}`, 403)
	}
}
