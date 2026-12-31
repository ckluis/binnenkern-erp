package erp_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"

	"github.com/ckluis/binnenkern-erp/tests/standin"
)

// A workspace that nobody visits also works with others: what a customer paid
// online is booked, the rates of the day arrive, an outside calendar is read and
// one company hears from the other. All of it happens once, also when several
// passes and a server come at the same time. Everybody else is a stand-in here.
func TestParkedWorkWithOthers(t *testing.T) { parkedOthers(t, false) }

// Others who say nothing cost a pass a limited time, and then they rest.
func TestParkedWorkWithSilentOthers(t *testing.T) { parkedOthers(t, true) }

func parkedOthers(t *testing.T, sayNothing bool) {
	at := os.Getenv("BK_COMMERCE_DB")
	if at == "" {
		t.Skip("set BK_COMMERCE_DB")
	}
	d := &desk{stripe: standin.New()}
	now := func() time.Time { return clock().Add(time.Duration(d.after.Load())) }
	d.stripe.Now = now
	// Each of the others can be away, or take a connection and say nothing.
	var away, silent atomic.Bool
	var asked atomic.Int64
	gone := make(chan struct{})
	other := func(h http.Handler) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			asked.Add(1)
			if silent.Load() {
				select {
				case <-gone:
				case <-r.Context().Done():
				}
				return
			}
			if away.Load() {
				http.Error(w, "Away", 503)
				return
			}
			h.ServeHTTP(w, r)
		}))
		t.Cleanup(s.Close)
		return s
	}
	stripe := other(d.stripe)
	day := clock().AddDate(0, 0, -1).Format(time.DateOnly)
	bank := other(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `<Envelope><Cube><Cube time="%s"><Cube currency="USD" rate="1.2500"/><Cube currency="GBP" rate="0.8000"/></Cube></Cube></Envelope>`, day)
	}))
	agenda := other(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "BEGIN:VCALENDAR\r\nVERSION:2.0\r\nBEGIN:VEVENT\r\nUID:one@x\r\nDTSTART:20261224T140000Z\r\nDTEND:20261224T150000Z\r\nSUMMARY:Pick up Mia\r\nEND:VEVENT\r\nEND:VCALENDAR\r\n")
	}))
	t.Cleanup(func() { close(gone) })
	inside, _ := url.Parse(agenda.URL)
	o := bk.Options{Now: now, Dir: "app", DatabaseURL: at, Tenant: "north", InitDatabase: true, FileDirectory: t.TempDir(), RatesAddress: bank.URL + "/", InsideServices: []string{inside.Host}, PaymentAddresses: map[string]string{"stripe": stripe.URL},
		Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}}}
	x, e := prepared(t, o)
	if e != nil {
		t.Fatal(e)
	}
	x.Close()
	reports, e := bk.OpenPortfolio(t.Context(), at, time.Hour)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(reports.Close)
	o.InitDatabase = false
	inDatabase(&o)
	db, e := sql.Open("pgx", at)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	count := func(text string) (n int) {
		t.Helper()
		if e := db.QueryRow(text).Scan(&n); e != nil {
			t.Fatal(text, e)
		}
		return n
	}
	run := func(text string) {
		t.Helper()
		if _, e := db.Exec(text); e != nil {
			t.Fatal(text, e)
		}
	}

	// People set everything up. The server that they use holds back its work.
	held := o
	held.HoldSchedules = true
	live, e := bk.Open(held)
	if e != nil {
		t.Fatal(e)
	}
	d.suite = &suite{t, live.Handler(), "admin"}
	d.admin = &browser{t: t, h: d.h, cookies: map[string]string{}, bearer: "admin"}
	d.connect("do", "key", "mode", "test", "key", standin.Key)
	d.connect("do", "settings", "into", "1", "party", "1")
	d.ann = d.invited(1, "ann@customer.example")
	d.ann.do("POST", "/portal/invoices/4/pay", 303, "amount", "100")
	d.stripe.Pay(d.stripe.Last(), "card")
	d.do("POST", "/api/daily-rates", `{"do":"on","currencies":["GBP"]}`, 200)
	away.Store(true)
	d.do("POST", "/api/calendar/outside", fmt.Sprintf(`{"do":"add","name":"Home","address":%q}`, agenda.URL+"/x.ics"), 200)
	d.do("POST", "/api/companies", `{"name":"Harbor Tools Inc.","word":"harbor"}`, 200)
	d.do("POST", "/api/companies", `{"name":"Quay Tools Inc.","word":"quay"}`, 200)
	// On a busy machine the first try to open a new company can run out of time.
	// The next one comes ten seconds later.
	for _, word := range []string{"harbor", "quay"} {
		for till, code := time.Now().Add(3*time.Minute), 0; code != 200; time.Sleep(time.Second) {
			r, w := httptest.NewRequest("GET", "http://localhost/"+word+"/api/suppliers", nil), httptest.NewRecorder()
			r.Header.Set("Authorization", "Bearer admin")
			d.h.ServeHTTP(w, r)
			if code = w.Code; code != 200 && time.Now().After(till) {
				t.Fatal(word, " does not open: ", code)
			}
		}
	}
	b := d.within("harbor")
	customer := d.add("accounts", `{"acc_name":"Harbor Tools Inc.","acc_company":"harbor","acc_usr_owner_fk":1,"acc_address":"3 Pier Road","acc_currency":"USD"}`)
	b.add("suppliers", `{"sup_name":"Fieldwork Supply Co.","sup_company":"first","sup_category":"Own company","sup_currency":"USD"}`)
	order := d.add("orders", fmt.Sprintf(`{"sor_name":"Tablets","sor_acc_fk":%d,"order_lines":[{"sol_prd_fk":8,"sol_quantity":4,"sol_price":99.99,"sol_discount":15}]}`, customer))
	// The other company cannot take anything in for now, so this waits.
	run("ALTER TABLE bk_fieldwork__harbor.company_dealing_dea RENAME TO dealing_away")
	d.does("book_order", "orders", order, "", 200)
	time.Sleep(1500 * time.Millisecond)
	live.Close()
	// The clock of the test is behind the one that the keys were given at.
	run("UPDATE bk_fieldwork.payment_connection SET body=jsonb_set(body,'{connection,at}',to_jsonb('" + now().UTC().Format(time.RFC3339) + "'::text))")
	run("ALTER TABLE bk_fieldwork__harbor.dealing_away RENAME TO company_dealing_dea")
	if n := count("SELECT count(*) FROM bk_fieldwork.company_dealing_dea WHERE dea_status='Sending'"); n != 1 {
		t.Fatalf("%d messages wait", n)
	}

	// The time of one recording is over. A pass knows nothing of a call that
	// goes on, so it leaves the other one alone.
	run("INSERT INTO bk_fieldwork.call_crc(crc_id,crc_version,crc_about,crc_usr_fk,crc_at,crc_picture,crc_wide,crc_until,crc_store) VALUES(9001,1,'accounts/1',1,'2026-11-01T09:00:00Z',false,false,'2026-12-01T09:00:00Z','x'),(9002,1,'accounts/1',1,'2026-12-20T09:00:00Z',false,false,'2027-02-01T09:00:00Z','y')")

	broken := false
	pass := func() time.Duration {
		start, p := time.Now(), o
		p.CheckOnly, p.Portfolio = true, reports
		x, e := bk.Open(p)
		if e != nil {
			t.Error(e)
			return 0
		}
		defer x.Close()
		if e = x.ServiceTenant(t.Context()); (e != nil) != broken {
			t.Error("something is wrong: ", broken, e)
		}
		return time.Since(start)
	}
	health := func() *bk.Health {
		t.Helper()
		var raw []byte
		if e := db.QueryRow("SELECT report FROM bk_hub.tenant_tnt WHERE tenant='north'").Scan(&raw); e != nil {
			t.Fatal(e)
		}
		var v bk.TenantReport
		if e := json.Unmarshal(raw, &v); e != nil || v.Health == nil {
			t.Fatal(e, string(raw))
		}
		return v.Health
	}
	did := func() string {
		return fmt.Sprint("moves ", count("SELECT count(*) FROM bk_fieldwork.online_move_omv WHERE omv_status='Booked'"), " of ", count("SELECT count(*) FROM bk_fieldwork.online_move_omv"),
			", rates ", count("SELECT count(*) FROM bk_fieldwork.exchange_rate_rte WHERE rte_given='"+day+"'"), ", events ", count("SELECT count(*) FROM bk_fieldwork.outside_event_oev"),
			", purchases ", count("SELECT count(*) FROM bk_fieldwork__harbor.purchase_order_pur WHERE pur_company='first'"), " of ", count("SELECT count(*) FROM bk_fieldwork__harbor.company_dealing_dea"))
	}

	if sayNothing {
		away.Store(false)
		d.after.Store(int64(2 * time.Hour))
		usual := pass()
		pass()
		was := did()
		if was != "moves 1 of 1, rates 1, events 1, purchases 1 of 1" {
			t.Fatal(was)
		}
		silent.Store(true)
		d.after.Store(int64(24 * time.Hour))
		took := pass()
		t.Log("a usual pass took", usual, "and one with others who say nothing", took)
		if took > usual+time.Minute {
			t.Fatal("too long")
		}
		d.after.Add(int64(time.Minute))
		if again := pass(); again > usual+12*time.Second {
			t.Fatal("the next pass waits for them again: ", again)
		}
		if is := did(); is != was {
			t.Fatal(is, " and not ", was)
		}
		return
	}

	// While the others are away, the companies still hear from each other. The
	// report says what does not work, once it lasts. A third company is broken,
	// and keeps nothing from the others.
	d.after.Store(int64(2 * time.Hour))
	run("ALTER TABLE bk_fieldwork__quay.registry RENAME TO registry_away")
	broken = true
	took := pass()
	broken = false
	run("ALTER TABLE bk_fieldwork__quay.registry_away RENAME TO registry")
	t.Log("a pass while the others are away took", took)
	if is := did(); is != "moves 0 of 0, rates 0, events 0, purchases 1 of 1" {
		t.Fatal(is)
	}
	if h := health(); h.CalendarsFailing != 1 || h.PaymentsSilent != 1 || !h.RatesFailing || h.DealsLate != 0 {
		t.Fatalf("%+v", h)
	}

	if n := count("SELECT sum(crc_id) FROM bk_fieldwork.call_crc"); n != 9002 {
		t.Fatal("recordings that are left: ", n)
	}

	// Several come at once when the others are back.
	away.Store(false)
	d.after.Store(int64(4 * time.Hour))
	var all sync.WaitGroup
	all.Go(func() { pass() })
	all.Go(func() { pass() })
	all.Go(func() {
		live, e := bk.Open(o)
		if e != nil {
			t.Error(e)
			return
		}
		time.Sleep(6 * time.Second)
		live.Close()
	})
	all.Wait()
	d.after.Store(int64(6 * time.Hour))
	pass()
	want := "moves 1 of 1, rates 1, events 1, purchases 1 of 1"
	if is := did(); is != want {
		t.Fatal(is)
	}
	if h := health(); h.CalendarsFailing+h.PaymentsSilent+h.DealsLate+h.MailboxesFailing != 0 || h.RatesFailing {
		t.Fatalf("%+v", h)
	}

	// Without news a pass saves nothing, and asks the others only at their pace.
	commits := func() (n int) {
		for _, in := range []string{"bk_fieldwork", "bk_fieldwork__harbor", "bk_fieldwork__quay"} {
			n += count("SELECT count(*) FROM " + in + ".commits")
		}
		return n
	}
	was := commits()
	asked.Store(0)
	quiet := pass()
	t.Log("a quiet pass took", quiet)
	if n := commits() - was; n != 0 || asked.Load() != 0 {
		t.Fatalf("a pass without news saves %d times and asks %d times", n, asked.Load())
	}
}
