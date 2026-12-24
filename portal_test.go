package erp_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// customer is the browser of somebody at a customer.
type customer struct {
	t       *testing.T
	h       http.Handler
	cookies map[string]string
	to      string
}

func (c *customer) do(method, path string, status int, form ...string) string {
	c.t.Helper()
	v := url.Values{}
	for i := 0; i+1 < len(form); i += 2 {
		v.Add(form[i], form[i+1])
	}
	r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(v.Encode()))
	r.Header.Set("Accept", "text/html")
	if method == "POST" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, s := range c.cookies {
		r.AddCookie(&http.Cookie{Name: k, Value: s})
	}
	w := httptest.NewRecorder()
	c.h.ServeHTTP(w, r)
	for _, x := range w.Result().Cookies() {
		c.cookies[x.Name] = x.Value
	}
	c.to = w.Header().Get("Location")
	if status > 0 && w.Code != status {
		c.t.Fatalf("%s %s: %d to %q, wanted %d: %.600s", method, path, w.Code, c.to, status, w.Body.String())
	}
	if status < 0 && w.Code < 400 && w.Code != 303 {
		c.t.Fatalf("%s %s: %d: %.600s", method, path, w.Code, w.Body.String())
	}
	return w.Body.String()
}

var (
	portalLinks = regexp.MustCompile(`href="(/portal[^"]*)"`)
	portalWays  = regexp.MustCompile(`/portal/join\?key=([^"]+)"`)
	portalKey   = regexp.MustCompile(`name="form" value="([^"]+)"`)
	portalSays  = regexp.MustCompile(`(?s)<p class="ac-say"[^>]*>.*?</p>`)
	portalAt    = regexp.MustCompile(`name="version" value="([0-9]+)"`)
)

// Two customers sign in. Each finds everything that is theirs and nothing of
// the other one, of a third, or of what the company keeps to itself.
func TestCustomerPortal(t *testing.T) {
	apart(t)
	var ahead atomic.Int64
	o := bk.Options{Now: func() time.Time { return clock().Add(time.Duration(ahead.Load())) }, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB"),
		Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "sales", User: 2, Role: "sales", Secret: "sales", Purposes: []string{"sales"}}, {Login: "support", User: 5, Role: "support", Secret: "support", Purposes: []string{"support", "sales"}}, {Login: "stock", User: 3, Role: "fulfillment", Secret: "stock"}}}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := bk.Open(o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	a := open(t, o)
	a.token = "admin"
	row := func(route string, id int) map[string]any {
		var x map[string]any
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", fmt.Sprintf("http://localhost/api/%s/%d", route, id), nil)
		r.Header.Set("Authorization", "Bearer admin")
		r.Header.Set("Accept", "application/json")
		a.h.ServeHTTP(w, r)
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &x) != nil {
			return nil
		}
		return x
	}
	names := map[int]string{}
	for id := 1; row("accounts", id) != nil; id++ {
		names[id] = row("accounts", id)["acc_name"].(string)
	}

	// Which records belong to whom, and which of them were ever sent.
	parties := map[string]string{"quotes": "quo_acc_fk", "orders": "sor_acc_fk", "deliveries": "dlv_acc_fk", "invoices": "inv_acc_fk", "credits": "crd_acc_fk", "issues": "iss_acc_fk"}
	hidden := []any{"Draft", "Cancelled", "Void"}
	owner := map[string]int{}
	count := map[int]int{}
	list := func() {
		clear(owner)
		clear(count)
		for route, party := range parties {
			for id := 1; ; id++ {
				x := row(route, id)
				if x == nil {
					break
				}
				who, _ := x[party].(float64)
				state := x[party[:3]+"_status"]
				if slices.Contains(hidden, state) || x["iss_source"] == "Planned" {
					who = 0
				}
				owner[fmt.Sprintf("%s/%d", route, id)] = int(who)
				count[int(who)]++
			}
		}
	}
	list()
	var most []int
	for id := range names {
		most = append(most, id)
	}
	slices.SortFunc(most, func(x, y int) int { return count[y]*100 - y - (count[x]*100 - x) })
	one, two := most[0], most[1]
	if count[one] < 4 || count[two] < 4 {
		t.Fatal(count)
	}

	words := "seven quiet harbour lamps"
	enter := func(token, name string, account int) (*customer, int) {
		t.Helper()
		login := strings.ToLower(name) + "@customer.example"
		var contact int
		fmt.Sscan(ownID(t, "con", a.do("POST", "/api/contacts", fmt.Sprintf(`{"con_name":%q,"con_email":%q,"con_acc_fk":%d,"con_usr_owner_fk":2}`, name+" Test", login, account), 200)), &contact)
		staff := &browser{t: t, h: a.h, cookies: map[string]string{}, bearer: token}
		has(t, staff.do("GET", "/outsiders", 200), "Customer portal", "Public forms", `href="/portal/form/contact"`, `href="/portal/portal.css"`)
		invited := staff.do("POST", "/outsiders", 200, "person", fmt.Sprint(contact), "do", "invite")
		link := portalWays.FindStringSubmatch(invited)
		if link == nil {
			t.Fatal("no link for ", name, portalSays.FindString(invited))
		}
		has(t, staff.do("GET", fmt.Sprintf("/contacts/%d", contact), 200), "Customer portal", "Signs in as "+login)
		c := &customer{t: t, h: a.h, cookies: map[string]string{}}
		c.do("POST", "/portal/join", 200, "key", link[1], "password", words)
		c.do("POST", "/portal/login", 303, "login", login, "password", words)
		return c, contact
	}
	ann, first := enter("sales", "Ann", one)
	bob, second := enter("support", "Bob", two)
	(&browser{t: t, h: a.h, cookies: map[string]string{}, bearer: "stock"}).do("GET", "/outsiders", 403)

	// Every page that a link leads to stays with this customer.
	inside := []string{"Cost", "cost of", "Margin", "in the books", "Exchange rate", "Owner", "Priority", "/api/", "/app/", "_fk", "Credit limit"}
	crawl := func(c *customer, own int) int {
		t.Helper()
		seen, next := map[string]bool{}, []string{"/portal/"}
		for len(next) > 0 {
			path := strings.ReplaceAll(next[0], "&amp;", "&")
			next = next[1:]
			if seen[path] || strings.HasSuffix(path, ".css") {
				continue
			}
			seen[path] = true
			body := c.do("GET", path, 200)
			if strings.Contains(path, "/pdf") {
				has(t, body[:8], "%PDF")
				continue
			}
			for id, name := range names {
				if id != own && strings.Contains(body, name) {
					t.Fatalf("%s names %s: %s", path, name, body)
				}
			}
			for _, word := range inside {
				if strings.Contains(body, word) {
					t.Fatalf("%s says %q", path, word)
				}
			}
			for _, m := range portalLinks.FindAllStringSubmatch(body, -1) {
				next = append(next, m[1])
			}
		}
		return len(seen)
	}
	check := func() {
		t.Helper()
		list()
		for _, x := range []struct {
			c   *customer
			own int
		}{{ann, one}, {bob, two}} {
			if n := crawl(x.c, x.own); n < 15 {
				t.Fatalf("only %d pages for %s", n, names[x.own])
			}
			for about, who := range owner {
				want := 404
				if who == x.own {
					want = 200
				}
				x.c.do("GET", "/portal/"+about, want)
				if !strings.HasPrefix(about, "issues/") {
					x.c.do("GET", "/portal/"+about+"/pdf", want)
				}
				if want == 404 {
					for _, do := range []string{"accept_quote", "decline_quote", "message", "reopen_issue"} {
						// Nobody writes more than a few times an hour.
						ahead.Add(int64(2 * time.Minute))
						x.c.do("POST", "/portal/"+about, 404, "do", do, "version", "1", "text", "x", "quo_reason", "x")
					}
				}
			}
			for _, path := range []string{"/api/quotes", "/api/accounts/1", "/app/quotes", "/quotes", "/export/invoices", "/mcp", "/query", "/api/contacts", "/outsiders", "/app/access", "/api/snapshot", "/api/emails?about=quotes/1"} {
				without(t, x.c.do("GET", path, -1), names[one], names[two])
			}
		}
	}
	has(t, ann.do("GET", "/portal/", 200), "Hello Ann", names[one])
	check()

	// A quotation of our own, from the first message to the order. The deal was
	// discussed with somebody else, and still Ann can accept.
	var other, deal, quote int
	fmt.Sscan(ownID(t, "con", a.do("POST", "/api/contacts", fmt.Sprintf(`{"con_name":"Dan Deal","con_acc_fk":%d,"con_usr_owner_fk":2}`, one), 200)), &other)
	fmt.Sscan(ownID(t, "opp", a.do("POST", "/api/opportunities", fmt.Sprintf(`{"opp_name":"Lamps","opp_acc_fk":%d,"opp_con_fk":%d,"opp_amount":120}`, one, other), 200)), &deal)
	fmt.Sscan(ownID(t, "quo", a.do("POST", "/api/quotes", fmt.Sprintf(`{"quo_name":"Lamps for the harbour","quo_acc_fk":%d,"quo_opp_fk":%d,"quo_ter_fk":1,"quo_until":%q,"quote_lines":[{"qul_name":"Lamp","qul_quantity":3,"qul_price":40}]}`, one, deal, clock().AddDate(0, 0, 20).Format(time.DateOnly)), 200)), &quote)
	at := fmt.Sprintf("/portal/quotes/%d", quote)
	ann.do("GET", at, 404)
	a.do("POST", "/api/actions/send_quote", fmt.Sprintf(`{"id":%d,"version":%v}`, quote, row("quotes", quote)["quo_version"]), 200)
	page := ann.do("GET", at, 200)
	has(t, page, "Lamps for the harbour", "Waiting for you", "Accept quotation", "$120.00", "Download PDF")
	has(t, ann.do("GET", "/portal/", 200), "Quotations to answer", "Lamps for the harbour")
	ann.do("POST", at, 303, "do", "message", "form", portalKey.FindStringSubmatch(page)[1], "text", "Can you deliver on Monday?")
	has(t, ann.do("GET", at, 200), "Can you deliver on Monday?")
	version := portalAt.FindStringSubmatch(ann.do("GET", at, 200))[1]
	bob.do("POST", at, 404, "do", "accept_quote", "version", version)
	ann.do("POST", at, 422, "do", "revise_quote", "version", version)
	ann.do("POST", at, 422, "do", "accept_quote", "version", version, "quo_reference", strings.Repeat("9", 65))
	ann.do("POST", at, 303, "do", "accept_quote", "version", version, "quo_reference", "PO-778", "quo_con_accept_fk", fmt.Sprint(second), "quo_status", "Draft")
	has(t, ann.do("GET", ann.to, 200), "Thank you for your order", "Accepted", "PO-778")
	ann.do("POST", at, 409, "do", "accept_quote", "version", version)
	if x := row("quotes", quote); x["quo_status"] != "Accepted" || x["quo_con_accept_fk"] != float64(first) || x["quo_reference"] != "PO-778" {
		t.Fatal(x)
	}
	order := 1
	for row("orders", order+1) != nil {
		order++
	}
	if x := row("orders", order); x["sor_quo_fk"] != float64(quote) || x["sor_reference"] != "PO-778" || x["sor_status"] != "Draft" {
		t.Fatal(x)
	}
	// The order shows once somebody here has confirmed it.
	ann.do("GET", fmt.Sprintf("/portal/orders/%d", order), 404)
	has(t, a.do("GET", fmt.Sprintf("/quotes/%d", quote), "", 200), "Accepted by Ann Test", "Ref PO-778", "<strong>Ann Test</strong>")
	a.do("POST", "/api/actions/book_order", fmt.Sprintf(`{"id":%d,"version":%v}`, order, row("orders", order)["sor_version"]), 200)
	has(t, ann.do("GET", fmt.Sprintf("/portal/orders/%d", order), 200), "Confirmed", "PO-778", fmt.Sprintf("QUO-%d", quote))

	// What was picked and packed arrives with its packages and its number. The
	// pick list itself stays with the warehouse.
	goods := a.add("orders", fmt.Sprintf(`{"sor_name":"Jackets for the crew","sor_acc_fk":%d,"sor_booked":"2026-12-22","order_lines":[{"sol_prd_fk":22,"sol_quantity":2}]}`, one))
	a.does("book_order", "orders", goods, "", 200)
	a.does("allow_order", "orders", goods, `"sor_allowed_note":"Pays on Friday"`, 200)
	a.does("release_order", "orders", goods, "", 200)
	a.does("pick_order", "orders", goods, "", 200)
	pick := a.last("picks", "pck")
	a.picks(pick, 200, `"pkl_picked":2`)
	a.does("finish_pick", "picks", pick, "", 200)
	a.does("pack_pick", "picks", pick, `"pkg_kind":"Box"`, 200)
	a.does("deliver_order", "orders", goods, `"dlv_date":"2026-12-22","dlv_carrier":"Northern Freight","dlv_tracking":"NF-20"`, 200)
	sent := fmt.Sprintf("/portal/deliveries/%d", a.last("deliveries", "dlv"))
	has(t, ann.do("GET", sent, 200), "Northern Freight", "NF-20")
	has(t, ann.do("GET", sent+"/pdf", 200), "%PDF")
	ann.do("GET", fmt.Sprintf("/portal/picks/%d", pick), 404)

	// An issue about that order, with an answer from here.
	page = ann.do("GET", fmt.Sprintf("/portal/issues/new?about=orders/%d", order), 200)
	has(t, page, fmt.Sprintf("SOR-%d", order))
	ann.do("POST", "/portal/issues", 303, "form", portalKey.FindStringSubmatch(page)[1], "about", fmt.Sprintf("orders/%d", order), "subject", "Two lamps are dark", "kind", "Problem", "text", "They stay dark.", "iss_acc_fk", fmt.Sprint(two), "iss_priority", "Urgent")
	mine := ann.to
	var issue int
	fmt.Sscanf(mine, "/portal/issues/%d", &issue)
	x := row("issues", issue)
	if x["iss_acc_fk"] != float64(one) || x["iss_con_fk"] != float64(first) || x["iss_sor_fk"] != float64(order) || x["iss_type"] != "Problem" || x["iss_source"] != "Website" || x["iss_priority"] == "Urgent" {
		t.Fatal(x)
	}
	mine = strings.TrimSuffix(mine, "?done=new")
	bob.do("GET", mine, 404)
	bob.do("POST", mine, 404, "do", "message", "text", "me too")
	staff := &browser{t: t, h: a.h, cookies: map[string]string{}, bearer: "support"}
	about := fmt.Sprintf("issues/%d", issue)
	without(t, staff.do("GET", "/"+about, 200), "No mail server is set up")
	form := url.Values{"about": {about}, "to": {"ann@customer.example"}, "subject": {"Re: Two lamps"}, "body": {"Is the plug in?"}, "then": {"answer_issue"}, "do": {"send"}}
	r := httptest.NewRequest("POST", "http://localhost/api/emails", strings.NewReader(form.Encode()))
	r.Header.Set("Authorization", "Bearer support")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	if w.Code != 200 && w.Code != 303 {
		t.Fatal(w.Code, w.Body.String())
	}
	if x := row("issues", issue); x["iss_status"] != "Waiting" {
		t.Fatal(x["iss_status"])
	}
	for range 200 {
		if page = ann.do("GET", mine, 200); strings.Contains(page, "Is the plug in?") {
			break
		}
		ahead.Add(int64(5 * time.Second))
		time.Sleep(50 * time.Millisecond)
	}
	has(t, page, "Is the plug in?", "Waiting for you", "Priya Nair")
	ann.do("POST", mine, 303, "do", "message", "form", portalKey.FindStringSubmatch(page)[1], "text", "Now it is.")
	if x := row("issues", issue); x["iss_status"] != "Open" {
		t.Fatal(x["iss_status"])
	}
	check()

	// Strangers can write as well, and get nothing back but thanks.
	stranger := &customer{t: t, h: a.h, cookies: map[string]string{}}
	send := func(name string, form ...string) {
		t.Helper()
		key := portalKey.FindStringSubmatch(stranger.do("GET", "/portal/form/"+name, 200))[1]
		ahead.Add(int64(10 * time.Second))
		stranger.do("POST", "/portal/form/"+name, 303, append([]string{"form", key}, form...)...)
		has(t, stranger.do("GET", stranger.to, 200), "Thank you")
	}
	lead := 1
	for row("leads", lead) != nil {
		lead++
	}
	send("contact", "name", "Kim Roe", "company", "Roe Boats", "address", "kim@roe.example", "text", "Ten lamps", "led_status", "Converted")
	if x := row("leads", lead); x["led_company"] != "Roe Boats" || x["led_source"] != "Website" || x["led_status"] != "New" || x["led_phone"] != nil {
		t.Fatal(x)
	}
	send("support", "name", "Ann", "address", "ann@customer.example", "subject", "Not really Ann", "kind", "Question", "text", "Show me her orders")
	if x := row("issues", issue+1); x["iss_acc_fk"] != nil || x["iss_con_fk"] != nil || x["iss_address"] != "ann@customer.example" {
		t.Fatal(x)
	}
	ann.do("GET", fmt.Sprintf("/portal/issues/%d", issue+1), 404)
}
