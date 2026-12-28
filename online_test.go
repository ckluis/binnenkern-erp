package erp_test

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"

	"github.com/ckluis/binnenkern-erp/tests/standin"
)

// desk is a workspace where a customer pays invoices on the page of a stand-in
// for Stripe.
type desk struct {
	*suite
	stripe *standin.Stripe
	admin  *browser
	ann    *customer
	// after is how far the clock is ahead. The workspace reads it all the time.
	after atomic.Int64
}

func openDesk(t *testing.T) *desk {
	t.Helper()
	d := &desk{stripe: standin.New()}
	now := func() time.Time { return clock().Add(time.Duration(d.after.Load())) }
	d.stripe.Now = now
	server := httptest.NewServer(d.stripe)
	t.Cleanup(server.Close)
	o := bk.Options{Now: now, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB"), PaymentAddresses: map[string]string{"stripe": server.URL},
		Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "finance", User: 3, Role: "finance", Secret: "finance"}, {Login: "projects", User: 2, Role: "project_manager", Secret: "projects"}, {Login: "stock", User: 3, Role: "fulfillment", Secret: "stock"}, {Login: "sales", User: 2, Role: "sales", Secret: "sales", Purposes: []string{"sales"}}}}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	d.suite = open(t, o)
	d.token = "admin"
	d.admin = &browser{t: t, h: d.h, cookies: map[string]string{}, bearer: "admin"}
	d.connect("do", "key", "mode", "test", "key", standin.Key)
	d.connect("do", "settings", "into", "1", "party", "1")
	d.ann = d.invited(1, "ann@customer.example")
	return d
}

// invited gives somebody of a customer a way in.
func (d *desk) invited(account int, email string) *customer {
	d.t.Helper()
	contact := d.add("contacts", fmt.Sprintf(`{"con_name":"Ann Test","con_email":%q,"con_acc_fk":%d,"con_usr_owner_fk":2}`, email, account))
	staff := &browser{t: d.t, h: d.h, cookies: map[string]string{}, bearer: "admin"}
	link := portalWays.FindStringSubmatch(staff.do("POST", "/outsiders", 200, "person", fmt.Sprint(contact), "do", "invite"))
	c := &customer{t: d.t, h: d.h, cookies: map[string]string{}}
	c.do("POST", "/portal/join", 200, "key", link[1], "password", "seven quiet harbour lamps")
	c.do("POST", "/portal/login", 303, "login", email, "password", "seven quiet harbour lamps")
	return c
}
func (d *desk) connect(form ...string) {
	d.t.Helper()
	b := &browser{t: d.t, h: strippedApp{d.h}, cookies: map[string]string{}, bearer: "admin"}
	b.do("POST", "/api/payments/connection", 303, form...)
}

// pays has Ann pay an amount of an invoice, and gives the payment at Stripe.
func (d *desk) pays(invoice, amount string) string {
	d.t.Helper()
	d.ann.do("POST", "/portal/invoices/"+invoice+"/pay", 303, "amount", amount)
	pi := d.stripe.Pay(d.stripe.Last(), "card")
	d.connect("do", "ask")
	return pi
}
func (d *desk) num(path, key string) float64 {
	d.t.Helper()
	n, _ := d.record("/api/" + path)[key].(float64)
	return n
}
func (d *desk) near(what string, got, want float64) {
	d.t.Helper()
	if math.Abs(got-want) > .005 {
		d.t.Errorf("%s is %.2f, wanted %.2f", what, got, want)
	}
}

// agrees checks that nothing waits and that every list adds up to the books.
func (d *desk) agrees() {
	d.t.Helper()
	for _, x := range d.all("online_moves") {
		if x["omv_status"] == "To book" {
			d.t.Errorf("%v of %v waits: %v", x["omv_kind"], x["omv_amount"], x["omv_reason"])
		}
	}
	d.balancesAgree()
	d.receivablesHold()
	d.booksAgree()
	for _, route := range []string{"online_payments", "online_moves", "payments", "credits", "invoices"} {
		d.get("/" + route)
		for _, x := range d.all(route) {
			for k, v := range x {
				if strings.HasSuffix(k, "_id") && len(k) == 6 {
					d.get(fmt.Sprintf("/%s/%v", route, v))
				}
			}
		}
	}
	for token, route := range map[string]string{"projects": "invoices", "stock": "credits"} {
		d.token = token
		d.get("/" + route + "/1")
		d.do("GET", "/api/online_payments", "", 404)
	}
	d.token = "admin"
}

// An invoice is paid in two parts. The money, the fee and the invoice agree.
func TestOnlinePayments(t *testing.T) {
	apart(t)
	d := openDesk(t)
	due, bank, fees := d.num("invoices/4", "inv_balance"), d.held(1000), d.held(6400)
	page := d.ann.do("GET", "/portal/invoices/4", 200)
	has(t, page, "/portal/invoices/4/pay")
	d.pays("4", "100")
	d.near("the rest", d.num("invoices/4", "inv_balance"), due-100)
	d.near("the fee", d.held(6400)-fees, 1.75)
	d.near("the bank", d.held(1000)-bank, 98.25)
	d.agrees()
	d.connect("do", "ask")
	if n := len(d.all("online_moves")); n != 1 {
		t.Errorf("%d movements for one payment", n)
	}
	d.pays("4", fmt.Sprintf("%.2f", due-100))
	if s := d.record("/api/invoices/4")["inv_status"]; s != "Paid" {
		t.Errorf("the invoice is %v", s)
	}
	d.agrees()
	if strings.Contains(d.ann.do("GET", "/portal/invoices/4", 200), "/portal/invoices/4/pay") {
		t.Error("a paid invoice can be paid again")
	}
}

// Money that somebody sends back at Stripe makes the invoice due again. So does
// a dispute, until it is won.
func TestOnlineMoneyBack(t *testing.T) {
	apart(t)
	d := openDesk(t)
	due, bank := d.num("invoices/4", "inv_balance"), d.held(1000)
	pi := d.pays("4", fmt.Sprintf("%.2f", due))
	d.stripe.Refund(pi, 5000)
	d.connect("do", "ask")
	d.near("due after the refund", d.num("invoices/4", "inv_balance"), 50)
	if s := d.record("/api/invoices/4")["inv_status"]; s != "Open" {
		t.Errorf("the invoice is %v", s)
	}
	d.agrees()
	d.near("the bank", d.held(1000)-bank, due-50-math.Floor(due*1.5+25)/100)

	other := d.num("invoices/8", "inv_balance")
	pi = d.pays("8", fmt.Sprintf("%.2f", other))
	d.stripe.Dispute(pi)
	d.connect("do", "ask")
	d.near("due after the dispute", d.num("invoices/8", "inv_balance"), other)
	d.agrees()
	d.stripe.Win(pi)
	d.connect("do", "ask")
	d.near("due after winning", d.num("invoices/8", "inv_balance"), 0)
	d.agrees()
}

// A payment and a refund that are new in the same look are both booked, so that
// nobody is asked for the money again.
func TestOnlinePaymentAndRefundAtOnce(t *testing.T) {
	apart(t)
	d := openDesk(t)
	due := d.num("invoices/8", "inv_balance")
	d.ann.do("POST", "/portal/invoices/8/pay", 303, "amount", fmt.Sprintf("%.2f", due))
	d.stripe.Refund(d.stripe.Pay(d.stripe.Last(), "card"), 2000)
	d.connect("do", "ask")
	d.near("due after both", d.num("invoices/8", "inv_balance"), 20)
	d.agrees()
	d.ann.do("POST", "/portal/invoices/8/pay", 422, "amount", fmt.Sprintf("%.2f", due))
}

// A credit note is paid out to the card it was paid with. Whoever sends money
// back at Stripe itself also pays out the credit note first.
func TestOnlineRefunds(t *testing.T) {
	apart(t)
	d := openDesk(t)
	line := 0
	for _, x := range d.all("invoice_lines") {
		if x["ivl_inv_fk"] == 8.0 {
			line = int(x["ivl_id"].(float64))
		}
	}
	due := d.num("invoices/8", "inv_balance")
	pi := d.pays("8", fmt.Sprintf("%.2f", due))
	d.does("credit_invoice", "invoices", 8, fmt.Sprintf(`"crd_date":"2026-12-23","crd_reason":"Less","credit_lines":[{"crl_ivl_fk":%d,"crl_quantity":1,"crl_returned":0}]`, line), 200)
	credit := d.last("credits", "crd")
	left := d.row("credits", credit)["crd_balance"].(float64)
	d.agrees()
	d.token = "finance"
	d.does("refund_online", "credits", credit, fmt.Sprintf(`"orf_amount":%.2f,"orf_opy_fk":1`, left+1), 422)
	d.does("refund_online", "credits", credit, `"orf_amount":10,"orf_opy_fk":1`, 200)
	d.does("refund_online", "credits", credit, fmt.Sprintf(`"orf_amount":%.2f,"orf_opy_fk":1`, left), 422)
	d.token = "admin"
	d.connect("do", "ask")
	d.connect("do", "ask")
	if s := d.row("online_refunds", 1)["orf_status"]; s != "Done" {
		t.Errorf("the refund is %v: %v", s, d.row("online_refunds", 1)["orf_detail"])
	}
	d.near("left on the credit note", d.row("credits", credit)["crd_balance"].(float64), left-10)
	d.near("due on the invoice", d.num("invoices/8", "inv_balance"), 0)
	d.agrees()
	// The rest of the credit note, and 15 more that nobody credited.
	d.stripe.Refund(pi, int64(math.Round((left+5)*100)))
	d.connect("do", "ask")
	d.near("left on the credit note", d.row("credits", credit)["crd_balance"].(float64), 0)
	d.near("due on the invoice", d.num("invoices/8", "inv_balance"), 15)
	d.agrees()
}

// Money for an invoice that somebody settled in the meantime is a deposit.
func TestOnlineMoneyForNothing(t *testing.T) {
	apart(t)
	d := openDesk(t)
	due := d.num("invoices/8", "inv_balance")
	d.ann.do("POST", "/portal/invoices/8/pay", 303, "amount", fmt.Sprintf("%.2f", due))
	pi := d.stripe.Pay(d.stripe.Last(), "card")
	d.does("collect_invoice", "invoices", 8, fmt.Sprintf(`"pay_amount":%.2f,"pay_date":"2026-12-23","pay_reference":"WIRE-8"`, due-100), 200)
	d.connect("do", "ask")
	d.near("the deposit", d.row("payments", d.last("payments", "pay"))["pay_left"].(float64), due-100)
	d.balancesAgree()
	d.booksAgree()
	pay := d.last("payments", "pay")
	d.stripe.Refund(pi, int64(math.Round((due-40)*100)))
	d.connect("do", "ask")
	d.near("the deposit after the refund", d.row("payments", pay)["pay_left"].(float64), 0)
	d.near("due again", d.num("invoices/8", "inv_balance"), 60)
	d.agrees()
}

// A customer pays in francs, and the balance at Stripe is in dollars.
func TestOnlineCurrencies(t *testing.T) {
	apart(t)
	d := openDesk(t)
	d.rate("CHF", "2026-01-01", 1.05)
	d.rate("CHF", "2026-12-20", 1.2)
	account := d.add("accounts", `{"acc_name":"Boulangerie Lune","acc_currency":"CHF","acc_usr_owner_fk":1}`)
	inv := d.add("invoices", fmt.Sprintf(`{"inv_name":"Ovens","inv_acc_fk":%d,"inv_issued":"2026-12-02","invoice_lines":[{"ivl_name":"Oven","ivl_quantity":3,"ivl_price":333.33,"ivl_lac_fk":4000}]}`, account))
	d.does("post_invoice", "invoices", inv, "", 200)
	d.connect("do", "settings", "into", "1", "party", fmt.Sprint(account))
	d.ann = d.invited(account, "lune@customer.example")
	id := fmt.Sprint(inv)
	pi := d.pays(id, "999.99")
	pay := d.row("payments", d.last("payments", "pay"))
	d.near("the value of the payment", pay["pay_home"].(float64), 1099.98)
	if s := d.row("invoices", inv)["inv_status"]; s != "Paid" {
		t.Errorf("the invoice is %v", s)
	}
	d.agrees()
	d.currenciesAgree()
	d.stripe.Refund(pi, 33333)
	d.connect("do", "ask")
	d.near("due again", d.num("invoices/"+id, "inv_balance"), 333.33)
	d.near("due again in dollars", d.num("invoices/"+id, "inv_balance_home"), 350)
	d.agrees()
	d.currenciesAgree()

	// An account in euros cannot hold a fee in dollars. The payment waits, and
	// books itself once the account is right.
	d.connect("do", "settings", "into", "3", "party", fmt.Sprint(account))
	d.pays(id, "100")
	last := d.row("online_moves", d.last("online_moves", "omv"))
	if last["omv_status"] != "To book" || last["omv_reason"] == nil {
		t.Errorf("booked on an account in euros: %v", last)
	}
	t.Log(last["omv_reason"])
	d.token = "finance"
	d.does("leave_online_move", "online_moves", d.last("online_moves", "omv"), `"omv_why":"Booked by hand"`, 200)
	d.token = "admin"
	d.currenciesAgree()
}

// strippedApp lets the browser of the tests call an address outside /app.
// A customer saves a card while paying the first invoice of a subscription. It
// pays the next ones on the day they are due. When it is refused, finance hears
// of it after the last try.
func TestOnlineSavedCards(t *testing.T) {
	apart(t)
	d := openDesk(t)
	d.connect("do", "settings", "into", "1", "party", "1", "tries", "2", "days", "2")
	plan := fmt.Sprint(int(d.add("recurring_invoices", `{"rin_name":"Care","rin_acc_fk":1,"rin_every":"Month","rin_auto":true,"rin_next":"`+clock().Format(time.DateOnly)+`","recurring_invoice_lines":[{"rnl_name":"Care","rnl_price":100}]}`)))
	bill := func() string {
		d.perform("make_invoice", "recurring_invoices", plan, "", 200)
		list := d.all("invoices")
		x := list[len(list)-1]
		if x["inv_status"] != "Open" {
			t.Fatalf("the invoice is %v", x["inv_status"])
		}
		return fmt.Sprint(x["inv_id"])
	}
	first := bill()
	page := d.ann.do("GET", "/portal/invoices/"+first, 200)
	has(t, page, "Save this card")
	for language, words := range map[string]string{"nl-NL": "Bewaar deze kaart", "ar-AE": "احفظ هذه البطاقة"} {
		// Customers agree to words in their own language.
		r := httptest.NewRequest("GET", "http://localhost/portal/invoices/"+first, nil)
		r.Header.Set("Accept-Language", language)
		for k, s := range d.ann.cookies {
			r.AddCookie(&http.Cookie{Name: k, Value: s})
		}
		w := httptest.NewRecorder()
		d.h.ServeHTTP(w, r)
		has(t, w.Body.String(), words)
	}
	d.ann.do("POST", "/portal/invoices/"+first+"/pay", 303, "amount", fmt.Sprintf("%.2f", d.num("invoices/"+first, "inv_balance")), "save", "yes")
	d.stripe.Pay(d.stripe.Last(), "card")
	d.connect("do", "ask")
	d.near("the first invoice", d.num("invoices/"+first, "inv_balance"), 0)
	if x := d.record("/api/saved_cards/1"); x["sca_status"] != "In use" || x["sca_name"] != "Visa ···· 4242" {
		t.Fatalf("the card is %v", x)
	}
	has(t, d.ann.do("GET", "/portal/recurring_invoices/"+plan, 200), "Visa ···· 4242 pays each invoice")
	has(t, d.get("/recurring_invoices/"+plan), "Pays each invoice on the day it is due")

	second := bill()
	d.connect("do", "ask")
	if d.num("invoices/"+second, "inv_balance") == 0 {
		t.Fatal("paid before it was due")
	}
	d.after.Add(int64(70 * 24 * time.Hour))
	d.connect("do", "ask")
	d.near("the second invoice", d.num("invoices/"+second, "inv_balance"), 0)
	d.agrees()

	third := bill()
	d.after.Add(int64(70 * 24 * time.Hour))
	d.stripe.Declines = "insufficient_funds"
	d.connect("do", "ask")
	inbox := d.get("/inbox")
	if strings.Contains(inbox, "Saved cards that were refused") {
		t.Error("finance hears of the first try already")
	}
	d.after.Add(int64(49 * time.Hour))
	d.connect("do", "ask")
	has(t, d.get("/inbox"), "Saved cards that were refused")
	d.after.Add(int64(49 * time.Hour))
	d.connect("do", "ask")
	tried := 0
	for _, x := range d.all("online_payments") {
		if x["opy_status"] == "Refused" {
			tried++
		}
	}
	if tried != 2 || d.num("invoices/"+third, "inv_balance") == 0 {
		t.Errorf("tried %d times", tried)
	}
	d.agrees()

	// Finance stops the card, and it goes at the provider too.
	d.token = "finance"
	d.perform("stop_saved_card", "saved_cards", "1", "", 200)
	d.token = "admin"
	d.after.Add(int64(time.Hour))
	d.connect("do", "ask")
	if s := d.record("/api/saved_cards/1")["sca_status"]; s != "Removed" {
		t.Errorf("the card is %v", s)
	}
	if strings.Contains(d.get("/recurring_invoices/"+plan), "Pays each invoice on the day it is due") {
		t.Error("the page still names the card")
	}
}

// Nobody can ask about a payment any more. Finance hears of it, and ends it.
func TestOnlinePaymentWithoutAnEnd(t *testing.T) {
	apart(t)
	d := openDesk(t)
	due := d.num("invoices/8", "inv_balance")
	d.ann.do("POST", "/portal/invoices/8/pay", 303, "amount", fmt.Sprintf("%.2f", due))
	d.stripe.Pay(d.stripe.Last(), "slow")
	d.connect("do", "ask")
	d.token = "finance"
	if x := d.row("online_payments", 1); x["opy_status"] != "Under way" {
		t.Fatalf("the payment is %v", x["opy_status"])
	}
	d.does("end_online_payment", "online_payments", 1, "", 409)
	d.stripe.Forget()
	d.after.Add(int64(7 * time.Hour))
	d.connect("do", "ask")
	d.ann.do("POST", "/portal/invoices/8/pay", 422, "amount", "10")
	if s := d.get("/inbox"); !strings.Contains(s, "Online payments without an end") {
		t.Error("nobody hears of it")
	}
	if s := d.get("/online_payments/1"); !strings.Contains(s, "Nothing was paid") {
		t.Error("the page has no way to end it")
	}
	d.does("end_online_payment", "online_payments", 1, "", 200)
	d.ann.do("POST", "/portal/invoices/8/pay", 303, "amount", "10")
	d.near("due", d.num("invoices/8", "inv_balance"), due)
	d.token = "admin"
}

// A card pays the early price, and goes when its subscription ended and what is
// left of it is void.
func TestOnlineSavedCardAtTheEnd(t *testing.T) {
	apart(t)
	d := openDesk(t)
	terms := d.add("terms", `{"ter_name":"2% in 10","ter_early":2,"ter_early_days":10,"term_lines":[{"tel_share":100,"tel_days":10}]}`)
	plan := fmt.Sprint(int(d.add("recurring_invoices", fmt.Sprintf(`{"rin_name":"Care","rin_acc_fk":1,"rin_every":"Month","rin_auto":true,"rin_ter_fk":%d,"rin_next":"%s","recurring_invoice_lines":[{"rnl_name":"Care","rnl_price":100}]}`, terms, clock().Format(time.DateOnly)))))
	bill := func() string {
		d.perform("make_invoice", "recurring_invoices", plan, "", 200)
		list := d.all("invoices")
		return fmt.Sprint(list[len(list)-1]["inv_id"])
	}
	first := bill()
	d.ann.do("POST", "/portal/invoices/"+first+"/pay", 303, "amount", "98", "save", "yes")
	d.stripe.Pay(d.stripe.Last(), "card")
	d.connect("do", "ask")
	d.after.Add(int64(24 * time.Hour))
	second := bill()
	due, _ := time.Parse(time.DateOnly, d.record("/api/invoices/" + second)["inv_due"].(string))
	d.after.Store(int64(due.Add(12 * time.Hour).Sub(clock())))
	d.connect("do", "ask")
	list := d.all("online_payments")
	d.near("taken from the card", list[len(list)-1]["opy_amount"].(float64), 98)
	if s := d.record("/api/invoices/" + second)["inv_status"]; s != "Paid" {
		t.Errorf("the invoice is %v", s)
	}
	third := bill()
	d.perform("end_invoices", "recurring_invoices", plan, "", 200)
	d.connect("do", "ask")
	if s := d.record("/api/saved_cards/1")["sca_status"]; s != "In use" {
		t.Errorf("the card is %v before the last invoice", s)
	}
	// What was on a void invoice can still be billed, and the card pays that too.
	d.perform("void_invoice", "invoices", third, "", 200)
	d.connect("do", "ask")
	d.connect("do", "ask")
	if s := d.record("/api/saved_cards/1")["sca_status"]; s != "In use" {
		t.Errorf("the card is %v with something left to bill", s)
	}
	d.perform("bill_left", "recurring_invoices", plan, "", 200)
	d.after.Add(int64(100 * 24 * time.Hour))
	d.connect("do", "ask")
	if s := d.record("/api/invoices/" + fmt.Sprint(d.last("invoices", "inv")))["inv_status"]; s != "Paid" {
		t.Errorf("what was left is %v", s)
	}
	d.connect("do", "ask")
	d.connect("do", "ask")
	if s := d.record("/api/saved_cards/1")["sca_status"]; s != "Removed" {
		t.Errorf("the card is %v", s)
	}
	d.agrees()
}

// Nobody gets around the button to send money back, not even an administrator.
func TestOnlineRefundsOnlyByTheButton(t *testing.T) {
	apart(t)
	d := openDesk(t)
	d.pays("4", "100")
	other := d.add("accounts", `{"acc_name":"Other","acc_usr_owner_fk":1}`)
	inv := d.add("invoices", fmt.Sprintf(`{"inv_name":"Trays","inv_acc_fk":%d,"inv_issued":"2026-12-20","invoice_lines":[{"ivl_name":"Tray","ivl_quantity":2,"ivl_price":50}]}`, other))
	d.does("post_invoice", "invoices", inv, "", 200)
	d.does("collect_invoice", "invoices", inv, `"pay_amount":100,"pay_date":"2026-12-22","pay_reference":"W-1"`, 200)
	d.does("credit_invoice", "invoices", inv, `"crd_date":"2026-12-23","crd_reason":"All"`, 200)
	d.do("POST", "/api/online_refunds", fmt.Sprintf(`{"orf_crd_fk":%d,"orf_opy_fk":1,"orf_amount":60}`, d.last("credits", "crd")), 422)
	d.does("credit_invoice", "invoices", 4, `"crd_date":"2026-12-23","crd_reason":"All"`, 200)
	credit := d.last("credits", "crd")
	d.do("POST", "/api/online_refunds", fmt.Sprintf(`{"orf_crd_fk":%d,"orf_opy_fk":1,"orf_amount":5}`, credit), 422)
	d.does("refund_online", "credits", credit, `"orf_amount":5,"orf_opy_fk":1`, 200)
	x := d.row("online_refunds", 1)
	d.do("PATCH", "/api/online_refunds/1", fmt.Sprintf(`{"orf_version":%v,"orf_amount":77}`, x["orf_version"]), 422)
	d.connect("do", "ask")
	d.connect("do", "ask")
	if x := d.row("online_refunds", 1); x["orf_status"] != "Done" || x["orf_amount"] != 5.0 {
		t.Errorf("the refund is %v of %v", x["orf_status"], x["orf_amount"])
	}
	d.agrees()
}

type strippedApp struct{ http.Handler }

func (s strippedApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.URL.Path = strings.TrimPrefix(r.URL.Path, "/app")
	r.RequestURI = r.URL.Path
	r.Header.Set("Accept", "text/html")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	s.Handler.ServeHTTP(w, r)
}

// A draft of a subscription that somebody gives to another customer is not paid
// with the card of the first one.
func TestOnlineCardOfAnotherCustomer(t *testing.T) {
	apart(t)
	d := openDesk(t)
	plan := fmt.Sprint(int(d.add("recurring_invoices", `{"rin_name":"Care","rin_acc_fk":1,"rin_every":"Month","rin_auto":true,"rin_next":"`+clock().Format(time.DateOnly)+`","recurring_invoice_lines":[{"rnl_name":"Care","rnl_price":100}]}`)))
	d.perform("make_invoice", "recurring_invoices", plan, "", 200)
	first := fmt.Sprint(d.last("invoices", "inv"))
	d.ann.do("POST", "/portal/invoices/"+first+"/pay", 303, "amount", fmt.Sprintf("%.2f", d.num("invoices/"+first, "inv_balance")), "save", "yes")
	d.stripe.Pay(d.stripe.Last(), "card")
	d.connect("do", "ask")
	x := d.record("/api/recurring_invoices/" + plan)
	d.do("PATCH", "/api/recurring_invoices/"+plan, fmt.Sprintf(`{"rin_version":%v,"rin_auto":false}`, x["rin_version"]), 200)
	d.perform("make_invoice", "recurring_invoices", plan, "", 200)
	second := fmt.Sprint(d.last("invoices", "inv"))
	other := d.add("accounts", `{"acc_name":"Other","acc_usr_owner_fk":1}`)
	y := d.record("/api/invoices/" + second)
	d.do("PATCH", "/api/invoices/"+second, fmt.Sprintf(`{"inv_version":%v,"inv_acc_fk":%d}`, y["inv_version"], other), 200)
	d.perform("post_invoice", "invoices", second, "", 200)
	d.perform("make_invoice", "recurring_invoices", plan, "", 200)
	third := fmt.Sprint(d.last("invoices", "inv"))
	d.perform("post_invoice", "invoices", third, "", 200)
	d.after.Add(int64(100 * 24 * time.Hour))
	d.connect("do", "ask")
	if d.num("invoices/"+second, "inv_balance") == 0 || len(d.all("online_payments")) != 2 {
		t.Errorf("the card paid for somebody else: %v", d.all("online_payments"))
	}
	d.near("its own invoice", d.num("invoices/"+third, "inv_balance"), 0)
	d.agrees()
}

// asks sends the form of a customer who reads in another language.
func (d *desk) asks(c *customer, language, path string, form url.Values) {
	d.t.Helper()
	r := httptest.NewRequest("POST", "http://localhost"+path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Accept-Language", language)
	for k, s := range c.cookies {
		r.AddCookie(&http.Cookie{Name: k, Value: s})
	}
	w := httptest.NewRecorder()
	d.h.ServeHTTP(w, r)
	if w.Code != 303 {
		d.t.Fatal(path, w.Code, w.Body.String())
	}
}

// What a customer took back at the bank is not taken again when finance voids
// the invoice and the next one has the same days, not even with a card that the
// customer saved in between.
func TestOnlineCardAfterAVoidInvoice(t *testing.T) {
	apart(t)
	d := openDesk(t)
	again := func() {
		d.ann.cookies = map[string]string{}
		d.ann.do("POST", "/portal/login", 303, "login", "ann@customer.example", "password", "seven quiet harbour lamps")
	}
	for _, between := range []bool{false, true} {
		plan := fmt.Sprint(int(d.add("recurring_invoices", `{"rin_name":"Care","rin_acc_fk":1,"rin_every":"Month","rin_auto":true,"rin_next":"`+clock().Add(time.Duration(d.after.Load())).Format(time.DateOnly)+`","recurring_invoice_lines":[{"rnl_name":"Care","rnl_price":100}]}`)))
		bill := func() string {
			d.perform("make_invoice", "recurring_invoices", plan, "", 200)
			return fmt.Sprint(d.last("invoices", "inv"))
		}
		pays := func(id string) {
			again()
			d.asks(d.ann, "nl-NL", "/portal/invoices/"+id+"/pay", url.Values{"amount": {fmt.Sprintf("%.2f", d.num("invoices/"+id, "inv_balance"))}, "save": {"yes"}})
			d.stripe.Pay(d.stripe.Last(), "card")
			d.connect("do", "ask")
			d.near("invoice "+id, d.num("invoices/"+id, "inv_balance"), 0)
		}
		pays(bill())
		has(t, fmt.Sprint(d.record(fmt.Sprintf("/api/saved_cards/%d", d.last("saved_cards", "sca")))["sca_words"]), "Bewaar deze kaart")
		second := bill()
		d.after.Add(int64(70 * 24 * time.Hour))
		d.connect("do", "ask")
		d.near("the second invoice", d.num("invoices/"+second, "inv_balance"), 0)
		d.stripe.Dispute(d.record(fmt.Sprintf("/api/online_payments/%d", d.last("online_payments", "opy")))["opy_intent"].(string))
		d.connect("do", "ask")
		if between {
			d.after.Add(int64(time.Hour))
			pays(bill())
		}
		d.perform("void_invoice", "invoices", second, "", 200)
		third := bill()
		due, before := d.num("invoices/"+third, "inv_balance"), len(d.all("online_payments"))
		d.near("the next invoice has the disputed month too", due, 200)
		d.after.Add(int64(100 * 24 * time.Hour))
		d.connect("do", "ask")
		d.connect("do", "ask")
		d.near("left on it", d.num("invoices/"+third, "inv_balance"), due)
		if s := d.record(fmt.Sprintf("/api/saved_cards/%d", d.last("saved_cards", "sca")))["sca_status"]; s != "Removed" || len(d.all("online_payments")) != before {
			t.Errorf("the card is %v after %d payments", s, len(d.all("online_payments"))-before)
		}
		has(t, d.get("/recurring_invoices/"+plan), "no card pays this agreement")
		// The customer can pay it, and is not asked for a card.
		again()
		if s := d.ann.do("GET", "/portal/invoices/"+third, 200); strings.Contains(s, "Save this card") || !strings.Contains(s, "Go on to pay") {
			t.Error("the page asks for a card, or takes no payment")
		}
		cards := d.last("saved_cards", "sca")
		pays(third)
		if d.last("saved_cards", "sca") != cards {
			t.Error("a card was saved all the same")
		}
		d.agrees()
	}
}

// Nobody makes an invoice void while the customer is paying it.
func TestOnlineNoVoidWhileSomebodyPays(t *testing.T) {
	apart(t)
	d := openDesk(t)
	d.ann.do("POST", "/portal/invoices/8/pay", 303, "amount", fmt.Sprintf("%.2f", d.num("invoices/8", "inv_balance")))
	has(t, d.perform("void_invoice", "invoices", "8", "", 409), "An online payment of this invoice is not over")
	d.stripe.Pay(d.stripe.Last(), "slow")
	d.connect("do", "ask")
	d.perform("void_invoice", "invoices", "8", "", 409)

	// A page that nobody uses closes, and then it can be void.
	d.ann.do("POST", "/portal/invoices/4/pay", 303, "amount", "10")
	d.perform("void_invoice", "invoices", "4", "", 409)
	d.after.Add(int64(2 * time.Hour))
	d.connect("do", "ask")
	d.connect("do", "ask")
	d.near("payments of it", d.num("invoices/4", "inv_online"), 0)

	// Money that came in and cannot be booked yet counts too.
	d.connect("do", "settings", "into", "3", "party", "1")
	d.pays("4", "10")
	if s := d.record(fmt.Sprintf("/api/online_moves/%d", d.last("online_moves", "omv")))["omv_status"]; s != "To book" {
		t.Fatalf("the money is %v", s)
	}
	d.perform("void_invoice", "invoices", "4", "", 409)
	d.perform("leave_online_move", "online_moves", fmt.Sprint(d.last("online_moves", "omv")), `,"omv_why":"Sent back by hand"`, 200)
	d.perform("void_invoice", "invoices", "4", "", 200)
}
