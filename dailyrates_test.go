package erp_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// TestDailyRates lets the exchange rates arrive from a stand-in for the central
// bank. Nothing here ever reaches the real one.
func TestDailyRates(t *testing.T) {
	apart(t)
	day := clock().AddDate(0, 0, -1).Format(time.DateOnly)
	bank := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `<Envelope><subject>Reference rates</subject><Sender><name>European Central Bank</name></Sender><Cube><Cube time="%s"><Cube currency="USD" rate="1.2500"/><Cube currency="GBP" rate="0.8000"/></Cube></Cube></Envelope>`, day)
	}))
	t.Cleanup(bank.Close)
	o := bk.Options{Now: clock, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), RatesAddress: bank.URL + "/"}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "controller", User: 4, Role: "finance", Secret: "finance"}, {Login: "seller", User: 2, Role: "sales", Secret: "sales"}}
	a := open(t, o)
	has := func(token, path string, texts ...string) {
		t.Helper()
		a.token = token
		page := a.do("GET", path, "", 200)
		for _, text := range texts {
			if !strings.Contains(page, text) {
				t.Fatalf("%s sees no %q on %s", token, text, path)
			}
		}
	}
	has("finance", "/rates", "Rates of the European Central Bank", "Turn on", `value="GBP"`, "not published")
	a.token = "sales"
	a.do("POST", "/api/daily-rates", `{"do":"on","currencies":["GBP"]}`, 403)
	a.token = "finance"
	today := clock().Format(time.DateOnly)
	a.add("rates", fmt.Sprintf(`{"rte_currency":"EUR","rte_from":%q,"rte_worth":1.31}`, today))
	a.do("POST", "/api/daily-rates", `{"do":"on","currencies":["GBP","EUR"]}`, 200)
	for end := time.Now().Add(20 * time.Second); !strings.Contains(a.do("GET", "/api/daily-rates", "", 200), day); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("no rates arrived")
		}
	}
	has("finance", "/rates", "The last ones are of", "ECB: 1 EUR = 1.25 USD = 0.8 GBP", "Turn off")
	list := a.do("GET", "/api/rates", "", 200)
	if !strings.Contains(list, `"rte_worth":1.5625`) || !strings.Contains(list, `"rte_worth":1.31`) || strings.Count(list, "1 EUR = ") != 1 {
		t.Fatal(list)
	}
	// An invoice of today takes the rate that arrived.
	a.token = "admin"
	customer := a.add("accounts", `{"acc_name":"Thames Kitchens","acc_currency":"GBP","acc_usr_owner_fk":1}`)
	a.do("POST", "/api/invoices", fmt.Sprintf(`{"inv_name":"Ovens","inv_acc_fk":%d,"inv_issued":%q,"invoice_lines":[{"ivl_name":"Oven","ivl_quantity":1,"ivl_price":100}]}`, customer, today), 200)
	a.holds("invoices", a.last("invoices", "inv"), map[string]any{"inv_currency": "GBP", "inv_worth": 1.5625, "inv_home": 156.25})
}

// TestDailyRatesClosed closes a month before the rates of its last days arrive.
func TestDailyRatesClosed(t *testing.T) {
	apart(t)
	var mu sync.Mutex
	now, days := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC), []string{"2026-12-09=1.25"}
	bank := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprint(w, `<Envelope><Cube>`)
		for _, x := range days {
			day, rate, _ := strings.Cut(x, "=")
			fmt.Fprintf(w, `<Cube time="%s"><Cube currency="USD" rate="%s"/><Cube currency="CHF" rate="1"/></Cube>`, day, rate)
		}
		fmt.Fprint(w, `</Cube></Envelope>`)
	}))
	t.Cleanup(bank.Close)
	o := bk.Options{Now: func() time.Time { mu.Lock(); defer mu.Unlock(); return now }, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), RatesAddress: bank.URL + "/"}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "controller", User: 4, Role: "finance", Secret: "finance"}}
	a := open(t, o)
	until := func(path, text string) string {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if page := a.do("GET", path, "", 200); strings.Contains(page, text) {
				return page
			} else if time.Now().After(end) {
				t.Fatalf("no %q on %s", text, path)
			}
		}
	}
	a.token = "finance"
	a.do("POST", "/api/daily-rates", `{"do":"on","currencies":["CHF"]}`, 200)
	until("/api/daily-rates", `"day":"2026-12-09"`)
	mu.Lock()
	now, days = now.AddDate(0, 0, 7), []string{"2026-12-16=1.5", "2026-12-15=1.4", "2026-12-14=1.3", "2026-12-09=1.25"}
	mu.Unlock()
	a.add("periods", `{"per_end":"2026-12-15"}`)
	a.do("POST", "/api/daily-rates", `{"do":"read"}`, 200)
	page := until("/rates", "One rate was left out")
	if !strings.Contains(page, "rte_currency=CHF&rte_from=2026-12-15&rte_worth=1.3") {
		t.Fatal(page)
	}
	list := a.do("GET", "/api/rates", "", 200)
	if strings.Contains(list, `"rte_given":"2026-12-14"`) || !strings.Contains(list, `"rte_worth":1.4`) || !strings.Contains(list, `"rte_worth":1.5`) {
		t.Fatal(list)
	}
	a.add("rates", `{"rte_currency":"CHF","rte_from":"2026-12-15","rte_worth":1.3}`)
	if strings.Contains(a.do("GET", "/rates", "", 200), "left out") {
		t.Fatal("it is there, and still offered")
	}
}
