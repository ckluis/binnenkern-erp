package erp_test

import (
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
}

func openDesk(t *testing.T) *desk {
	t.Helper()
	d := &desk{stripe: standin.New()}
	d.stripe.Now = clock
	server := httptest.NewServer(d.stripe)
	t.Cleanup(server.Close)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB"), PaymentAddresses: map[string]string{"stripe": server.URL},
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
type strippedApp struct{ http.Handler }

func (s strippedApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.URL.Path = strings.TrimPrefix(r.URL.Path, "/app")
	r.RequestURI = r.URL.Path
	r.Header.Set("Accept", "text/html")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	s.Handler.ServeHTTP(w, r)
}
