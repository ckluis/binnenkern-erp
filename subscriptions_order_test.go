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

// tenancy is a company with subscriptions and a clock that the test moves.
type tenancy struct {
	*suite
	ahead *atomic.Int64
}

func newTenancy(t *testing.T) *tenancy {
	t.Helper()
	l := &tenancy{ahead: &atomic.Int64{}}
	o := bk.Options{Now: func() time.Time { return clock().Add(time.Duration(l.ahead.Load())) }, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Mailer: &bk.Mailer{Folder: t.TempDir(), From: "office@fieldwork.example"}}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{{Login: "controller", User: 4, Role: "finance", Secret: "finance"}, {Login: "admin", User: 1, Role: "admin", Secret: "admin"}}
	l.suite = open(t, o)
	l.token = "finance"
	l.at("2027-01-01")
	return l
}

func (l *tenancy) at(day string) {
	l.t.Helper()
	d, e := time.Parse(time.DateOnly, day)
	if e != nil {
		l.t.Fatal(e)
	}
	l.ahead.Store(int64(d.Add(9 * time.Hour).Sub(clock())))
}

// starts makes a subscription and tells its number and those of its lines.
func (l *tenancy) starts(head string, lines ...string) (string, []string) {
	l.t.Helper()
	id := numberIn(l.t, "rin_id", l.do("POST", "/api/recurring_invoices", `{"rin_name":"S","rin_acc_fk":2,`+head+`,"recurring_invoice_lines":[`+strings.Join(lines, ",")+`]}`, 200))
	var out []string
	for _, x := range l.rows("recurring_invoice_lines") {
		if fmt.Sprint(x["rnl_rin_fk"]) == id {
			out = append(out, fmt.Sprint(x["rnl_id"]))
		}
	}
	return id, out
}

func (l *tenancy) act(name, id, more string, status int) string {
	l.t.Helper()
	return l.perform(name, "recurring_invoices", id, more, status)
}

func (l *tenancy) edit(id, body string, status int) string {
	l.t.Helper()
	return l.do("PATCH", "/api/recurring_invoices/"+id, fmt.Sprintf(`{"rin_version":%v,%s}`, l.entry("recurring_invoices", id)["rin_version"], body), status)
}

func (l *tenancy) quantity(id, line string, to int, day string, status int) string {
	l.t.Helper()
	return l.act("change_quantity", id, fmt.Sprintf(`,"rch_rnl_fk":%s,"rch_to":%d,"rch_from":"%s"`, line, to, day), status)
}

func (l *tenancy) use(line, day string, n, status int) string {
	l.t.Helper()
	return l.do("POST", "/api/subscription_usage", fmt.Sprintf(`{"usg_rnl_fk":%s,"usg_date":"%s","usg_quantity":%d}`, line, day, n), status)
}

// bill makes the next invoice, or the one that another action makes, and tells
// its number and what is on it.
func (l *tenancy) bill(id string, action ...string) (string, string) {
	l.t.Helper()
	was, do := l.last("invoices", "inv"), "make_invoice"
	if len(action) > 0 {
		do = action[0]
	}
	l.act(do, id, "", 200)
	now := l.last("invoices", "inv")
	if now == was {
		return "", ""
	}
	var out []string
	for _, x := range l.rows("invoice_lines") {
		if int(x["ivl_inv_fk"].(float64)) == now {
			out = append(out, fmt.Sprintf("%v %v..%v %v x %v", x["ivl_name"], x["ivl_from"], x["ivl_through"], x["ivl_quantity"], x["ivl_price"]))
		}
	}
	return fmt.Sprint(now), strings.Join(out, "; ")
}

func (l *tenancy) undo(invoice string) {
	l.t.Helper()
	l.perform("cancel_invoice", "invoices", invoice, "", 200)
}

func (l *tenancy) tells(what string, got any, want string) {
	l.t.Helper()
	if fmt.Sprint(got) != want {
		l.t.Errorf("%s:\n got %v\nwant %s", what, got, want)
	}
}

func (l *tenancy) of(id, field string) any {
	l.t.Helper()
	return l.entry("recurring_invoices", id)[field]
}

const (
	monthly = `"rin_every":"Month","rin_start":"2027-01-01","rin_next":"2027-01-01"`
	later   = `"rin_every":"Month","rin_when":"Afterwards","rin_start":"2027-01-01","rin_next":"2027-02-01"`
	seats   = `{"rnl_name":"Seats","rnl_quantity":10,"rnl_price":31}`
	calls   = `{"rnl_name":"Calls","rnl_kind":"Use","rnl_included":100,"rnl_price":1}`
)

// A date without anything to bill moves on, and a subscription ends after its last day.
func TestSubscriptionDatesMoveOn(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	id, n := l.starts(monthly, calls)
	_, got := l.bill(id)
	l.tells("nothing on the first day", got, "")
	l.tells("next date", l.of(id, "rin_next"), "2027-02-01")
	l.use(n[0], "2027-01-10", 160, 200)
	l.at("2027-02-01")
	_, got = l.bill(id)
	l.tells("use of January", got, "Calls 2027-01-01..2027-01-31 60 x 1")

	id, _ = l.starts(strings.Replace(later, "2027-02-01", "2027-01-01", 1), seats)
	_, got = l.bill(id)
	l.tells("afterwards on the first day", got, "")
	_, got = l.bill(id)
	l.tells("afterwards", got, "Seats 2027-01-01..2027-01-31 10 x 31")

	id, _ = l.starts(monthly, seats)
	l.at("2027-01-05")
	l.bill(id)
	l.act("let_end", id, `,"rin_until":"2027-01-20"`, 200)
	l.act("close_subscription", id, "", 409)
	l.at("2027-01-21")
	l.act("close_subscription", id, "", 200)
	l.tells("status", l.of(id, "rin_status"), "Ended")
	l.tells("a month", l.of(id, "rin_monthly"), "0")
}

// Every change counts from its day, and nothing is billed twice.
func TestSubscriptionQuantities(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	id, n := l.starts(monthly, seats)
	l.bill(id)
	l.quantity(id, n[0], 5, "2027-06-10", 200)
	var got string
	for _, want := range []string{"Seats 2027-02-01..2027-02-28 10 x 31", "Seats 2027-03-01..2027-03-31 10 x 31", "Seats 2027-04-01..2027-04-30 10 x 31", "Seats 2027-05-01..2027-05-31 10 x 31", "Seats 2027-06-01..2027-06-30 10 x 31", "Seats 2027-07-01..2027-07-31 5 x 31"} {
		_, got = l.bill(id)
		l.tells("less from June on", got, want)
	}

	l.at("2027-01-20")
	id, n = l.starts(monthly, seats)
	l.bill(id)
	l.quantity(id, n[0], 5, "2027-01-10", 200)
	l.quantity(id, n[0], 10, "2027-01-20", 200)
	_, got = l.bill(id)
	l.tells("less and more again", got, "Seats 2027-02-01..2027-02-28 10 x 31")

	id, n = l.starts(monthly, seats)
	l.bill(id)
	l.quantity(id, n[0], 100, "2027-01-10", 200)
	l.quantity(id, n[0], 11, "2027-01-10", 200)
	_, got = l.bill(id)
	l.tells("a mistake put right", got, "Seats 2027-01-10..2027-01-31 1 x 22; Seats 2027-02-01..2027-02-28 11 x 31")

	id, n = l.starts(monthly, seats)
	l.bill(id)
	l.quantity(id, n[0], 5, "2027-01-10", 200)
	l.quantity(id, n[0], 12, "2027-01-20", 200)
	_, got = l.bill(id)
	l.tells("less and then more than before", got, "Seats 2027-01-20..2027-01-31 2 x 12; Seats 2027-02-01..2027-02-28 12 x 31")

	id, n = l.starts(later, seats)
	l.quantity(id, n[0], 0, "2027-01-10", 200)
	l.quantity(id, n[0], 10, "2027-01-20", 200)
	_, got = l.bill(id)
	l.tells("the same afterwards", got, "Seats 2027-01-01..2027-01-31 10 x 31")

	id, n = l.starts(monthly, seats)
	has(t, l.quantity(id, n[0], 11, "2026-01-01", 422), "begins on")

	// A price for a part of a period is not rounded away.
	id, n = l.starts(monthly, `{"rnl_name":"Sensors","rnl_quantity":1000,"rnl_price":0.1}`)
	l.bill(id)
	l.quantity(id, n[0], 6000, "2027-01-31", 200)
	l.tells("a small price", l.of(id, "rin_open"), "616.13")
}

// Whatever comes back from an invoice is planned as the subscription is now.
func TestSubscriptionInvoicesTakenBack(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	id, n := l.starts(monthly, seats)
	l.bill(id)
	february, _ := l.bill(id)
	l.act("let_end", id, `,"rin_until":"2027-02-10"`, 200)
	l.undo(february)
	_, got := l.bill(id)
	l.tells("up to the last day", got, "Seats 2027-02-01..2027-02-10 10 x 11.07")

	id, n = l.starts(monthly, seats)
	january, _ := l.bill(id)
	l.undo(january)
	l.edit(id, `"recurring_invoice_lines":[{"rnl_id":`+n[0]+`,"rnl_name":"Places","rnl_quantity":12,"rnl_price":20}]`, 200)
	_, got = l.bill(id)
	l.tells("with what was put right", got, "Places 2027-01-01..2027-01-31 12 x 20; Places 2027-02-01..2027-02-28 12 x 20")

	// The quantity of each day is the one that counted then.
	id, n = l.starts(monthly, seats)
	january, _ = l.bill(id)
	l.quantity(id, n[0], 15, "2027-01-22", 200)
	february, _ = l.bill(id)
	l.undo(january)
	l.undo(february)
	_, got = l.bill(id)
	l.tells("two at once", got, "Seats 2027-01-01..2027-01-31 10 x 31; Seats 2027-01-22..2027-01-31 5 x 10; Seats 2027-02-01..2027-02-28 15 x 31; Seats 2027-03-01..2027-03-31 15 x 31")
}

// Use is billed once, for days that are over, however late it is reported.
func TestSubscriptionUse(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	id, n := l.starts(monthly, seats, calls)
	l.bill(id)
	l.at("2027-01-15")
	l.use(n[1], "2027-01-15", 50, 200)
	_, got := l.bill(id)
	l.tells("an early invoice", got, "Seats 2027-02-01..2027-02-28 10 x 31")
	l.at("2027-03-01")
	l.use(n[1], "2027-01-25", 70, 200)
	l.use(n[1], "2027-02-25", 60, 200)
	_, got = l.bill(id)
	l.tells("each month has its own free ones", got, "Calls 2027-01-01..2027-01-31 20 x 1; Seats 2027-03-01..2027-03-31 10 x 31")
	has(t, l.use(n[1], "2027-01-25", -5, 422), "Credit that document")

	l.act("let_end", id, `,"rin_until":"2027-03-15"`, 200)
	l.at("2027-04-01")
	_, got = l.bill(id)
	l.tells("nothing left", got, "")
	l.tells("ended", l.of(id, "rin_status"), "Ended")
	l.use(n[1], "2027-03-14", 500, 200)
	has(t, l.get("/recurring_invoices/"+id), "Still to bill", "Bill what is left")
	_, got = l.bill(id, "bill_left")
	l.tells("reported after the end", got, "Calls 2027-03-14..2027-03-14 400 x 1")

	id, n = l.starts(monthly, calls)
	l.use(n[0], "2027-01-10", 5, 200)
	has(t, l.edit(id, `"recurring_invoice_lines":[{"rnl_id":`+n[0]+`,"rnl_name":"Calls","rnl_kind":"Quantity","rnl_price":1}]`, 422), "not billed yet")
	// Another customer never sees it.
	has(t, l.edit(id, `"rin_acc_fk":3`, 422), "under way")
	id, _ = l.starts(monthly, seats)
	l.edit(id, `"rin_acc_fk":3`, 200)
}

// Days before a pause are billed, and those of the pause are not.
func TestSubscriptionPauses(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	id, _ := l.starts(later, seats)
	l.at("2027-01-20")
	l.act("pause_invoices", id, "", 200)
	l.at("2027-03-01")
	l.act("resume_invoices", id, `,"rin_next":"2027-03-01"`, 200)
	_, got := l.bill(id)
	l.tells("afterwards", got, "Seats 2027-01-01..2027-01-19 10 x 19")
	l.at("2027-04-01")
	_, got = l.bill(id)
	l.tells("after the pause", got, "Seats 2027-03-01..2027-03-31 10 x 31")

	l.at("2027-01-01")
	id, _ = l.starts(monthly, `{"rnl_name":"Seats","rnl_quantity":10,"rnl_price":28}`)
	l.bill(id)
	l.at("2027-02-10")
	l.act("pause_invoices", id, "", 200)
	l.at("2027-03-01")
	l.act("resume_invoices", id, `,"rin_next":"2027-03-01"`, 200)
	_, got = l.bill(id)
	l.tells("in advance", got, "Seats 2027-02-01..2027-02-09 10 x 9; Seats 2027-03-01..2027-03-31 10 x 28")
	l.tells("nothing is open", l.of(id, "rin_open"), "280")
	l.act("end_invoices", id, "", 200)
	l.tells("nothing is open at the end", l.of(id, "rin_open"), "0")

	// Whoever leaves during a pause has left.
	id, _ = l.starts(monthly, seats)
	l.act("pause_invoices", id, "", 200)
	l.at("2027-03-02")
	l.act("end_invoices", id, `,"rin_reason":"Price"`, 200)
	var kinds []string
	for _, x := range l.rows("recurring_steps") {
		if fmt.Sprint(x["rst_rin_fk"]) == id {
			kinds = append(kinds, fmt.Sprint(x["rst_kind"]))
		}
	}
	l.tells("steps", strings.Join(kinds, " "), "New Paused Ended")
}

// A line of its own days is billed for them, and each day has the price of then.
func TestSubscriptionLinesAndPrices(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	id, n := l.starts(monthly, seats)
	l.bill(id)
	l.at("2027-01-15")
	l.edit(id, `"recurring_invoice_lines":[{"rnl_id":`+n[0]+`,"rnl_name":"Seats","rnl_quantity":10,"rnl_price":31},{"rnl_name":"Desk","rnl_price":31,"rnl_from":"2027-01-10"},{"rnl_name":"Van","rnl_price":31,"rnl_from":"2027-01-10","rnl_until":"2027-01-14"}]`, 200)
	_, got := l.bill(id)
	l.tells("lines from a day", got, "Desk 2027-01-10..2027-02-28 1 x 53; Van 2027-01-10..2027-01-14 1 x 5; Seats 2027-02-01..2027-02-28 10 x 31")
	l.tells("a month", l.of(id, "rin_monthly"), "341")

	id, _ = l.starts(monthly+`,"rin_rise":100,"rin_rises":"2027-03-01"`, seats)
	l.bill(id)
	l.edit(id, `"rin_next":"2027-05-01"`, 200)
	_, got = l.bill(id)
	l.tells("the price of each period", got, "Seats 2027-02-01..2027-02-28 10 x 31; Seats 2027-03-01..2027-05-31 10 x 186")

	id, _ = l.starts(`"rin_every":"Quarter","rin_start":"2025-01-01","rin_next":"2025-01-01","rin_rise":10,"rin_rises":"2025-04-01"`, `{"rnl_name":"Rent","rnl_price":100}`)
	l.act("raise_prices", id, "", 200)
	has(t, l.act("raise_prices", id, "", 422), "not billed yet")
	_, got = l.bill(id)
	l.tells("before the first rise", got, "Rent 2025-01-01..2025-03-31 1 x 100")
	l.act("raise_prices", id, "", 200)
}

// An older invoice that is taken back, with later ones made since, is planned
// again as the subscription is now.
func TestSubscriptionOlderInvoiceTakenBack(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	desk := `{"rnl_name":"Desk","rnl_price":100}`
	three := func(lines ...string) (string, []string, string) {
		id, n := l.starts(monthly, lines...)
		l.bill(id)
		february, _ := l.bill(id)
		l.bill(id)
		return id, n, february
	}

	// A last day that is taken back gives back all days.
	for _, day := range []string{"2027-02-10", "2027-01-20"} {
		id, _, february := three(seats)
		l.act("let_end", id, `,"rin_until":"`+day+`"`, 200)
		l.undo(february)
		l.act("keep_on", id, "", 200)
		_, got := l.bill(id)
		l.tells("kept after "+day, got, "Seats 2027-02-01..2027-02-28 10 x 31; Seats 2027-04-01..2027-04-30 10 x 31")
	}

	// An invoice that was sent is voided. The others stay as they are.
	id, _, february := three(seats)
	for _, x := range l.rows("invoices") {
		if fmt.Sprint(x["inv_rin_fk"]) == id {
			l.perform("post_invoice", "invoices", fmt.Sprint(x["inv_id"]), "", 200)
		}
	}
	was := fmt.Sprint(l.entry("invoices", fmt.Sprint(l.last("invoices", "inv"))))
	l.perform("void_invoice", "invoices", february, "", 200)
	l.tells("the invoice of March", l.entry("invoices", fmt.Sprint(l.last("invoices", "inv"))), was)
	_, got := l.bill(id)
	l.tells("after a voided invoice", got, "Seats 2027-02-01..2027-02-28 10 x 31; Seats 2027-04-01..2027-04-30 10 x 31")

	// A small price is right for a part of a month too.
	id, _, february = three(`{"rnl_name":"Sensors","rnl_quantity":1000,"rnl_price":0.1}`)
	l.act("let_end", id, `,"rin_until":"2027-02-10"`, 200)
	l.undo(february)
	l.tells("a small price", l.of(id, "rin_open"), "35.71")

	// The last day of a line counts, and the price that was put right.
	id, n, february := three(seats, desk)
	l.edit(id, `"recurring_invoice_lines":[{"rnl_id":`+n[0]+`,"rnl_name":"Seats","rnl_quantity":10,"rnl_price":20},{"rnl_id":`+n[1]+`,"rnl_name":"Desk","rnl_price":100,"rnl_until":"2027-01-20"}]`, 200)
	l.undo(february)
	_, got = l.bill(id)
	l.tells("a line that stopped", got, "Seats 2027-02-01..2027-02-28 10 x 20; Seats 2027-04-01..2027-04-30 10 x 20")

	// A line that is on an invoice cannot be removed.
	id, n, _ = three(seats, desk)
	has(t, l.edit(id, `"recurring_invoice_lines":[{"rnl_id":`+n[0]+`,"rnl_name":"Seats","rnl_quantity":10,"rnl_price":31}]`, 422), "Give it a last day")
	id, n = l.starts(monthly, seats, desk)
	january, _ := l.bill(id)
	l.undo(january)
	l.edit(id, `"recurring_invoice_lines":[{"rnl_id":`+n[0]+`,"rnl_name":"Seats","rnl_quantity":10,"rnl_price":31}]`, 200)
	_, got = l.bill(id)
	l.tells("a line that was a mistake", got, "Seats 2027-01-01..2027-01-31 10 x 31; Seats 2027-02-01..2027-02-28 10 x 31")

	// A change that is on a later invoice is not billed again.
	id, n = l.starts(monthly, seats)
	january, _ = l.bill(id)
	l.quantity(id, n[0], 15, "2027-01-22", 200)
	l.bill(id)
	l.undo(january)
	_, got = l.bill(id)
	l.tells("more of it on a later invoice", got, "Seats 2027-01-01..2027-01-31 10 x 31; Seats 2027-03-01..2027-03-31 15 x 31")

	// Two rises later the price of that time is still the one on the invoice.
	id, _ = l.starts(`"rin_every":"Year","rin_start":"2024-01-01","rin_next":"2024-01-01","rin_rise":10,"rin_rises":"2025-01-01"`, `{"rnl_name":"Rent","rnl_price":100}`)
	first, _ := l.bill(id)
	l.act("raise_prices", id, "", 200)
	l.bill(id)
	l.act("raise_prices", id, "", 200)
	l.undo(first)
	_, got = l.bill(id)
	l.tells("a price of long ago", got, "Rent 2024-01-01..2024-12-31 1 x 100; Rent 2026-01-01..2026-12-31 1 x 121")
}

// The days of a pause stay out, whatever comes back later.
func TestSubscriptionPausesStayOut(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	id, _ := l.starts(monthly, `{"rnl_name":"Seats","rnl_quantity":10,"rnl_price":28}`)
	l.bill(id)
	february, _ := l.bill(id)
	l.at("2027-02-03")
	l.act("pause_invoices", id, "", 200)
	l.at("2027-04-01")
	l.act("resume_invoices", id, `,"rin_next":"2027-04-01"`, 200)
	l.undo(february)
	_, got := l.bill(id)
	l.tells("a month with a pause", got, "Seats 2027-02-01..2027-02-02 10 x 2; Seats 2027-04-01..2027-04-30 10 x 28")

	l.at("2027-01-15")
	id, _ = l.starts(monthly, seats)
	l.bill(id)
	february, _ = l.bill(id)
	l.at("2027-01-20")
	l.act("pause_invoices", id, "", 200)
	l.at("2027-02-25")
	l.undo(february)
	l.tells("a month of the pause itself", l.of(id, "rin_open"), "0")

	// A line that joins during a pause is billed for its days before it.
	l.at("2027-01-01")
	id, n := l.starts(later, seats)
	l.at("2027-01-21")
	l.act("pause_invoices", id, "", 200)
	l.edit(id, `"recurring_invoice_lines":[{"rnl_id":`+n[0]+`,"rnl_name":"Seats","rnl_quantity":10,"rnl_price":31},{"rnl_name":"Desk","rnl_price":31,"rnl_from":"2027-01-10"}]`, 200)
	l.at("2027-02-10")
	l.act("resume_invoices", id, `,"rin_next":"2027-03-01"`, 200)
	_, got = l.bill(id)
	l.tells("a line that joins", got, "Seats 2027-01-01..2027-01-20 10 x 20; Desk 2027-01-10..2027-01-20 1 x 11")

	// One that is over during its pause can still be billed, and ends.
	l.at("2027-01-01")
	id, _ = l.starts(later, seats)
	l.at("2027-01-11")
	l.act("pause_invoices", id, "", 200)
	l.act("let_end", id, `,"rin_until":"2027-01-20"`, 200)
	l.at("2027-06-01")
	has(t, l.get("/inbox"), "Paused and over, last invoice to make")
	_, got = l.bill(id, "bill_last")
	l.tells("the last invoice", got, "Seats 2027-01-01..2027-01-10 10 x 10")
	l.act("close_subscription", id, "", 200)
}

// What is free is free once for each period, and use that nobody would bill is refused.
func TestSubscriptionFreeUse(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	id, n := l.starts(strings.Replace(monthly, `"rin_next":"2027-01-01"`, `"rin_next":"2027-04-01"`, 1), calls)
	for _, day := range []string{"2027-01-10", "2027-02-10", "2027-03-10"} {
		l.use(n[0], day, 120, 200)
	}
	l.at("2027-04-01")
	_, got := l.bill(id)
	l.tells("three months at once", got, "Calls 2027-01-01..2027-01-31 20 x 1; Calls 2027-02-01..2027-02-28 20 x 1; Calls 2027-03-01..2027-03-31 20 x 1")

	l.at("2027-01-01")
	id, n = l.starts(monthly, calls)
	l.bill(id)
	l.use(n[0], "2027-01-10", 107, 200)
	l.act("let_end", id, `,"rin_until":"2027-01-31"`, 200)
	l.at("2027-02-01")
	_, got = l.bill(id)
	l.tells("the last month", got, "Calls 2027-01-01..2027-01-31 7 x 1")
	l.tells("ended", l.of(id, "rin_status"), "Ended")
	for range 2 {
		l.use(n[0], "2027-01-20", 150, 200)
		_, got = l.bill(id, "bill_left")
		l.tells("reported late", got, "Calls 2027-01-20..2027-01-20 150 x 1")
	}
	has(t, l.use(n[0], "2027-02-01", 5, 422), "Use from after that is not billed")

	id, n = l.starts(monthly, calls)
	l.act("end_invoices", id, "", 200)
	has(t, l.use(n[0], "2027-01-18", 500, 422), "has ended")
}

// Nothing changes after the last day, and a rise comes after the one before.
func TestSubscriptionLateChanges(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	id, n := l.starts(strings.Replace(later, "2027-02-01", "2027-01-01", 1)+`,"rin_until":"2027-06-15"`, seats)
	has(t, l.quantity(id, n[0], 20, "2027-07-01", 422), "ends on")

	// A rise cannot come before the one that was made early.
	id, _ = l.starts(monthly+`,"rin_rise":10,"rin_rises":"2027-02-15"`, seats)
	l.act("raise_prices", id, "", 200)
	has(t, l.act("set_rise", id, `,"rin_rise":10,"rin_rises":"2027-02-01"`, 422), "new price from")
}

// More of something is billed for all days, also when a last day is taken back.
func TestSubscriptionMoreAfterAll(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	id, n := l.starts(monthly, seats)
	l.bill(id)
	l.bill(id)
	l.at("2027-01-20")
	l.quantity(id, n[0], 15, "2027-01-22", 200)
	l.act("let_end", id, `,"rin_until":"2027-02-10"`, 200)
	l.at("2027-02-05")
	l.act("bill_left", id, "", 409)
	l.edit(id, `"rin_next":"2027-02-08"`, 200)
	_, got := l.bill(id)
	l.tells("up to the last day", got, "Seats 2027-01-22..2027-02-10 5 x 20.32")
	l.tells("nothing more", l.of(id, "rin_open"), "0")
	l.act("keep_on", id, "", 200)
	_, got = l.bill(id)
	l.tells("the rest", got, "Seats 2027-02-11..2027-02-28 5 x 19.93; Seats 2027-03-01..2027-04-07 15 x 38.75")
}

// Extra seats for a while are billed for those days only, whatever came later.
func TestSubscriptionUpAndDown(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	id, n := l.starts(monthly, seats)
	l.bill(id)
	l.bill(id)
	l.quantity(id, n[0], 14, "2027-01-15", 200)
	l.quantity(id, n[0], 10, "2027-02-01", 200)
	l.tells("four for 17 days", l.of(id, "rin_open"), "378")
	l.quantity(id, n[0], 12, "2027-02-15", 200)
	_, got := l.bill(id)
	l.tells("up, down and up", got, "Seats 2027-01-15..2027-01-31 4 x 17; Seats 2027-02-15..2027-02-28 2 x 15.5; Seats 2027-03-01..2027-03-31 12 x 31")

	// Down to more than was billed.
	id, n = l.starts(monthly, seats)
	l.bill(id)
	l.quantity(id, n[0], 14, "2027-01-15", 200)
	l.quantity(id, n[0], 12, "2027-01-25", 200)
	_, got = l.bill(id)
	l.tells("some of it stays", got, "Seats 2027-01-15..2027-01-24 4 x 10; Seats 2027-01-25..2027-01-31 2 x 7; Seats 2027-02-01..2027-02-28 12 x 31")

	// With an older invoice that is cancelled.
	id, n = l.starts(monthly, seats)
	l.bill(id)
	l.quantity(id, n[0], 14, "2027-01-15", 200)
	l.quantity(id, n[0], 10, "2027-02-01", 200)
	february, _ := l.bill(id)
	l.bill(id)
	l.undo(february)
	_, got = l.bill(id)
	l.tells("an older one cancelled", got, "Seats 2027-01-15..2027-01-31 4 x 17; Seats 2027-02-01..2027-02-28 10 x 31; Seats 2027-04-01..2027-04-30 10 x 31")

	// The later month was billed for the old number before the change.
	id, n = l.starts(monthly, seats)
	l.bill(id)
	february, _ = l.bill(id)
	l.bill(id)
	l.undo(february)
	l.quantity(id, n[0], 14, "2027-02-16", 200)
	l.act("let_end", id, `,"rin_until":"2027-02-21"`, 200)
	l.at("2027-03-15")
	l.act("pause_invoices", id, "", 200)
	l.bill(id, "bill_last")
	l.act("keep_on", id, "", 200)
	l.act("resume_invoices", id, `,"rin_next":"2027-04-01"`, 200)
	_, got = l.bill(id)
	l.tells("the rest of a change", got, "Seats 2027-02-22..2027-02-28 14 x 7.75; Seats 2027-03-01..2027-03-31 4 x 31; Seats 2027-04-01..2027-04-30 14 x 31")
}

// Every period has its free use once, also at the end, and End now is final.
func TestSubscriptionUseAtTheEnd(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	id, n := l.starts(monthly, seats, calls)
	l.bill(id)
	l.act("let_end", id, `,"rin_until":"2027-03-31"`, 200)
	l.use(n[1], "2027-01-10", 500, 200)
	l.at("2027-01-20")
	l.act("end_invoices", id, "", 200)
	l.tells("nothing after End now", l.of(id, "rin_open"), "0")
	has(t, l.use(n[1], "2027-01-12", 500, 422), "has ended")
	has(t, l.use(n[1], "2027-02-18", 500, 422), "has ended")

	// What was free and on no invoice counts for use that comes later.
	l.at("2027-01-01")
	id, n = l.starts(monthly, seats, calls)
	l.bill(id)
	l.act("let_end", id, `,"rin_until":"2027-01-31"`, 200)
	l.use(n[1], "2027-01-10", 80, 200)
	l.at("2027-02-01")
	l.bill(id)
	l.tells("ended", l.of(id, "rin_status"), "Ended")
	l.use(n[1], "2027-01-12", 50, 200)
	l.tells("130 used, 100 free", l.of(id, "rin_open"), "30")

	// Three months within the free part stay free after the end.
	l.at("2027-01-01")
	id, n = l.starts(strings.Replace(later, `"rin_next":"2027-02-01"`, `"rin_next":"2027-04-01"`, 1), calls)
	for _, d := range []string{"2027-01-05", "2027-02-05", "2027-03-05"} {
		l.use(n[0], d, 70, 200)
	}
	l.at("2027-03-20")
	l.act("pause_invoices", id, "", 200)
	l.act("let_end", id, `,"rin_until":"2027-03-25"`, 200)
	l.at("2027-03-26")
	l.act("close_subscription", id, "", 200)
	l.tells("three times 70", l.of(id, "rin_open"), "0")
	l.use(n[0], "2027-02-10", 50, 200)
	l.tells("120 in February", l.of(id, "rin_open"), "20")

	// The last invoice was made early, while there was use of days to come.
	l.at("2027-01-06")
	id, n = l.starts(later+`,"rin_until":"2027-01-29"`, seats, calls)
	l.use(n[1], "2027-01-01", 210, 200)
	_, got := l.bill(id)
	l.tells("made early", got, "Seats 2027-01-01..2027-01-29 10 x 29")
	l.tells("the use stays", l.of(id, "rin_open"), "110")

	// One month on two invoices.
	l.at("2027-01-22")
	id, n = l.starts(later, calls)
	l.use(n[0], "2027-01-10", 150, 200)
	has(t, l.act("let_end", id, `,"rin_until":"2027-01-09"`, 422), "has use on Jan 10, 2027")
	l.act("let_end", id, `,"rin_until":"2027-01-21"`, 200)
	l.act("pause_invoices", id, "", 200)
	_, got = l.bill(id, "bill_last")
	l.tells("up to the last day", got, "Calls 2027-01-01..2027-01-21 50 x 1")
	l.act("keep_on", id, "", 200)
	l.act("resume_invoices", id, `,"rin_next":"2027-02-01"`, 200)
	l.at("2027-01-25")
	l.use(n[0], "2027-01-25", 150, 200)
	l.at("2027-02-01")
	_, got = l.bill(id)
	l.tells("the rest of the month", got, "Calls 2027-01-22..2027-01-31 150 x 1")
}

// What was planned stays so after an unrelated save or another date.
func TestSubscriptionNothingForgotten(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	id, n := l.starts(monthly, seats)
	january, _ := l.bill(id)
	l.edit(id, `"recurring_invoice_lines":[{"rnl_id":`+n[0]+`,`+seats[1:]+`,{"rnl_name":"Desk","rnl_quantity":1,"rnl_price":100}]`, 200)
	l.undo(january)
	l.edit(id, `"rin_name":"Again"`, 200)
	_, got := l.bill(id)
	l.tells("a line that joined later", got, "Seats 2027-01-01..2027-01-31 10 x 31; Seats 2027-02-01..2027-02-28 10 x 31; Desk 2027-02-01..2027-02-28 1 x 100")

	id, _ = l.starts(`"rin_every":"Month","rin_next":"2027-01-01"`, seats)
	january, _ = l.bill(id)
	l.undo(january)
	l.edit(id, `"rin_name":"Again"`, 200)
	l.edit(id, `"rin_next":"2027-02-05"`, 200)
	_, got = l.bill(id)
	l.tells("without a first day", got, "Seats 2027-01-01..2027-03-04 10 x 66")

	// Cancelled after the end: each day has the price of its own month, and the
	// days of a pause stay out.
	l.at("2027-01-09")
	id, _ = l.starts(`"rin_every":"Month","rin_start":"2027-01-09","rin_next":"2027-02-01"`, seats)
	first, _ := l.bill(id)
	l.act("let_end", id, `,"rin_until":"2027-02-02"`, 200)
	l.at("2027-02-03")
	l.act("close_subscription", id, "", 200)
	l.undo(first)
	l.tells("23 days of January and 2 of February", l.of(id, "rin_open"), "252.1")

	l.at("2027-01-01")
	id, n = l.starts(later, seats)
	l.quantity(id, n[0], 14, "2027-01-10", 200)
	first, _ = l.bill(id)
	l.at("2027-01-15")
	l.act("pause_invoices", id, "", 200)
	l.act("end_invoices", id, "", 200)
	l.undo(first)
	l.tells("up to the pause", l.of(id, "rin_open"), "160")

	// Days from before two rises keep their price, also after they were out.
	l.at("2027-01-01")
	id, _ = l.starts(later+`,"rin_rise":10,"rin_rises":"2027-03-01"`, seats)
	l.at("2027-01-24")
	l.act("pause_invoices", id, "", 200)
	l.at("2027-01-26")
	l.act("resume_invoices", id, `,"rin_next":"2027-01-26"`, 200)
	l.edit(id, `"rin_next":"2027-02-01"`, 200)
	l.at("2027-02-01")
	first, _ = l.bill(id)
	l.at("2027-03-01")
	l.bill(id)
	l.act("raise_prices", id, "", 200)
	l.act("set_rise", id, `,"rin_rise":10,"rin_rises":"2027-04-01"`, 200)
	l.at("2027-04-01")
	l.bill(id)
	l.act("raise_prices", id, "", 200)
	l.undo(first)
	l.act("let_end", id, `,"rin_until":"2027-01-10"`, 200)
	l.tells("ten days", l.of(id, "rin_open"), "100")
	l.act("keep_on", id, "", 200)
	_, got = l.bill(id)
	l.tells("at the old price", got, "Seats 2027-01-01..2027-01-23 10 x 23; Seats 2027-01-26..2027-01-31 10 x 6; Seats 2027-04-01..2027-04-30 10 x 37.51")
}

// A cancelled invoice brings its own days and free use back, and nothing twice.
func TestSubscriptionNothingTwice(t *testing.T) {
	apart(t)
	l := newTenancy(t)
	for _, last := range []bool{false, true} {
		id, n := l.starts(monthly, seats)
		january, _ := l.bill(id)
		l.quantity(id, n[0], 14, "2027-01-10", 200)
		_, got := l.bill(id)
		l.tells("the first increase", got, "Seats 2027-01-10..2027-01-31 4 x 22; Seats 2027-02-01..2027-02-28 14 x 31")
		if !last {
			l.undo(january)
		}
		l.quantity(id, n[0], 16, "2027-01-20", 200)
		if last {
			l.undo(january)
		}
		_, got = l.bill(id)
		l.tells("the second increase", got, "Seats 2027-01-01..2027-01-31 10 x 31; Seats 2027-01-20..2027-02-28 2 x 43; Seats 2027-03-01..2027-03-31 16 x 31")
	}

	// A new rhythm leaves the months before it as they were.
	id, n := l.starts(later, calls)
	l.use(n[0], "2027-01-10", 150, 200)
	l.at("2027-02-01")
	january, _ := l.bill(id)
	l.at("2027-02-20")
	l.use(n[0], "2027-02-10", 150, 200)
	l.edit(id, `"rin_every":"Quarter"`, 200)
	l.tells("February", l.of(id, "rin_open"), "50")
	l.edit(id, `"rin_every":"Year"`, 200)
	l.edit(id, `"rin_name":"Again"`, 200)
	l.tells("February after another change", l.of(id, "rin_open"), "50")
	l.at("2027-03-01")
	_, got := l.bill(id)
	l.tells("the month before a year", got, "Calls 2027-02-01..2027-02-28 50 x 1")
	february := fmt.Sprint(l.last("invoices", "inv"))
	l.undo(january)
	l.undo(february)
	l.tells("both months again", l.of(id, "rin_open"), "100")

	// The first of two invoices for one month.
	l.at("2027-01-22")
	id, n = l.starts(later, calls)
	l.use(n[0], "2027-01-10", 150, 200)
	l.act("let_end", id, `,"rin_until":"2027-01-21"`, 200)
	l.act("pause_invoices", id, "", 200)
	first, _ := l.bill(id, "bill_last")
	l.act("keep_on", id, "", 200)
	l.act("resume_invoices", id, `,"rin_next":"2027-02-01"`, 200)
	l.at("2027-01-25")
	l.use(n[0], "2027-01-25", 150, 200)
	l.at("2027-02-01")
	l.bill(id)
	l.undo(first)
	l.tells("50 of 150 again", l.of(id, "rin_open"), "50")

	// Two invoices after the end, both cancelled, and more use.
	l.at("2027-01-01")
	id, n = l.starts(later+`,"rin_until":"2027-01-31"`, calls)
	l.use(n[0], "2027-01-10", 70, 200)
	l.at("2027-02-01")
	l.bill(id)
	l.use(n[0], "2027-01-12", 70, 200)
	first, got = l.bill(id, "bill_left")
	l.tells("140 used", got, "Calls 2027-01-12..2027-01-12 40 x 1")
	l.undo(first)
	l.use(n[0], "2027-01-14", 70, 200)
	l.tells("210 used", l.of(id, "rin_open"), "110")
}
