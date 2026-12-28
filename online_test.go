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
		Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "finance", User: 3, Role: "finance", Secret: "finance"}, {Login: "sales", User: 2, Role: "sales", Secret: "sales", Purposes: []string{"sales"}}}}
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
	contact := d.add("contacts", `{"con_name":"Ann Test","con_email":"ann@customer.example","con_acc_fk":1,"con_usr_owner_fk":2}`)
	staff := &browser{t: t, h: d.h, cookies: map[string]string{}, bearer: "sales"}
	link := portalWays.FindStringSubmatch(staff.do("POST", "/outsiders", 200, "person", fmt.Sprint(contact), "do", "invite"))
	d.ann = &customer{t: t, h: d.h, cookies: map[string]string{}}
	d.ann.do("POST", "/portal/join", 200, "key", link[1], "password", "seven quiet harbour lamps")
	d.ann.do("POST", "/portal/login", 303, "login", "ann@customer.example", "password", "seven quiet harbour lamps")
	return d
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

// strippedApp lets the browser of the tests call an address outside /app.
type strippedApp struct{ http.Handler }

func (s strippedApp) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	r.URL.Path = strings.TrimPrefix(r.URL.Path, "/app")
	r.RequestURI = r.URL.Path
	r.Header.Set("Accept", "text/html")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	s.Handler.ServeHTTP(w, r)
}
