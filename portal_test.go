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
		x, e := prepared(t, o)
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
		for path, part := range map[string]string{"/accounts.css": ".ac-card", "/accounts.js": "data-copy"} {
			w := httptest.NewRecorder()
			a.h.ServeHTTP(w, httptest.NewRequest("GET", "http://localhost"+path, nil))
			if w.Code != 200 {
				t.Fatal(path, w.Code)
			}
			has(t, w.Body.String(), part)
		}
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
	inside := []string{"Cost", "cost of", "Margin", "in the books", "Exchange rate", "Owner", "Priority", "/api/", "/app/", `_fk"`, "_fk=", "Credit limit"}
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

// A customer orders from their own prices, sees the order at once, and people
// here book it under the same rules as every other order.
func TestCustomerOrders(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB"),
		Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "sales", User: 2, Role: "sales", Secret: "sales", Purposes: []string{"sales"}}}}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	a := open(t, o)
	a.token = "admin"
	staff := &browser{t: t, h: a.h, cookies: map[string]string{}, bearer: "sales"}
	enter := func(name string, account int) (*customer, int) {
		t.Helper()
		login := strings.ToLower(name) + "@customer.example"
		contact := a.add("contacts", fmt.Sprintf(`{"con_name":%q,"con_email":%q,"con_acc_fk":%d,"con_usr_owner_fk":2}`, name+" Test", login, account))
		link := portalWays.FindStringSubmatch(staff.do("POST", "/outsiders", 200, "person", fmt.Sprint(contact), "do", "invite"))
		c := &customer{t: t, h: a.h, cookies: map[string]string{}}
		c.do("POST", "/portal/join", 200, "key", link[1], "password", "seven quiet harbour lamps")
		c.do("POST", "/portal/login", 303, "login", login, "password", "seven quiet harbour lamps")
		return c, contact
	}
	// Northwind has an agreement, and Harbor Foods pays another price.
	ann, first := enter("Ann", 1)
	bob, second := enter("Bob", 2)
	secret := a.add("products", `{"prd_name":"Secret prototype","prd_code":"SECRET-1","prd_price":9999}`)

	page := ann.do("GET", "/portal/orders/order", 200)
	has(t, page, "Rugged tablet", "$985.00", "Temperature sensor", `name="i8"`)
	without(t, page, "Secret prototype", "Control box", "Enterprise support", "$1,120.00")
	page = bob.do("GET", "/portal/orders/order?q=tablet", 200)
	has(t, page, "Rugged tablet")
	without(t, page, "$985.00", "Temperature sensor", "Northwind")
	without(t, ann.do("GET", "/portal/orders/order?q=SECRET", 200), "Secret prototype", "9,999")

	hidden := regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"`)
	check := func(c *customer, query string) []string {
		t.Helper()
		out := []string{"do", "order"}
		page = c.do("GET", "/portal/orders/order?"+query, 200)
		for _, m := range hidden.FindAllStringSubmatch(page, -1) {
			out = append(out, m[1], m[2])
		}
		return out
	}
	// More of one thing costs less, by the same agreement.
	form := check(ann, fmt.Sprintf("go=check&i8=120&i%d=1", secret))
	has(t, page, "$940.00", "$112,800.00", "One product cannot be ordered here")
	without(t, page, "Secret")
	count := a.last("orders", "sor")
	more := append(slices.Clone(form), "reference", "PO-1", "day", "2027-01-11", "text", "Before noon", "sor_acc_fk", "2", "sol_price", "1", "sor_status", "Released", "sor_con_ordered_fk", fmt.Sprint(second), "sor_ter_fk", "2")
	ann.do("POST", "/portal/orders", 303, more...)
	order := a.last("orders", "sor")
	at := fmt.Sprintf("/portal/orders/%d", order)
	if order != count+1 || ann.to != at+"?done=order" {
		t.Fatal(order, count, ann.to)
	}
	x := a.row("orders", order)
	if x["sor_acc_fk"] != 1.0 || x["sor_con_ordered_fk"] != float64(first) || x["sor_status"] != "Draft" || x["sor_subtotal"] != 112800.0 || x["sor_reference"] != "PO-1" || x["sor_wish"] != "Before noon" || x["sor_due"] != "2027-01-11" || x["sor_name"] != "Rugged tablet" || x["sor_ter_fk"] != 1.0 {
		t.Fatal(x)
	}
	// The same page orders once.
	ann.do("POST", "/portal/orders", 303, more...)
	if a.last("orders", "sor") != order || ann.to != at+"?done=order" {
		t.Fatal("ordered twice", ann.to)
	}
	page = ann.do("GET", ann.to, 200)
	has(t, page, "Thank you for your order", "Waiting for our confirmation", "Before noon", "Withdraw the order")
	without(t, page, at+"/pdf")
	ann.do("GET", at+"/pdf", 404)
	bob.do("GET", at, 404)
	bob.do("POST", at, 404, "do", "withdraw_order", "version", "1")
	without(t, bob.do("GET", fmt.Sprintf("/portal/orders/order?from=%d", order), 200), "$940.00", "Look at your order", "Before noon")
	has(t, staff.do("GET", fmt.Sprintf("/orders/%d", order), 200), "in the portal by Ann Test", "Before noon")

	// A page that shows an old price, or asks for something else, orders nothing.
	form = check(ann, "go=check&i6=2")
	ann.do("POST", "/portal/orders", 409, append(slices.Clone(form), "i8", "1")...)
	a.do("PATCH", "/api/products/6", fmt.Sprintf(`{"prd_version":%v,"prd_price":155}`, a.row("products", 6)["prd_version"]), 200)
	has(t, ann.do("POST", "/portal/orders", 409, form...), "changed in the meantime", "$155.00")
	form = check(ann, "go=check&i6=2")
	ann.do("POST", "/portal/orders", 422, append(slices.Clone(form), "day", "2020-01-01")...)
	ann.do("POST", "/portal/orders", 422, append(slices.Clone(form), "day", "soon")...)
	for _, bad := range []string{"-1", "1e9", "NaN", "Inf", "0.00001", "many", "1,000"} {
		without(t, ann.do("GET", "/portal/orders/order?go=check&i6="+url.QueryEscape(bad), 200), "Send the order")
		ann.do("POST", "/portal/orders", 422, "do", "order", "i6", bad)
	}
	ann.do("POST", "/portal/orders", 422, "do", "order", fmt.Sprintf("i%d", secret), "1")
	without(t, ann.do("GET", "/portal/orders/order?go=check&i6u999=1", 200), "Send the order")
	box := a.add("packings", `{"pun_prd_fk":8,"pun_name":"case","pun_size":10}`)
	has(t, ann.do("GET", fmt.Sprintf("/portal/orders/order?go=check&i8u%d=1", box), 200), "case", "$9,850.00")
	has(t, ann.do("GET", fmt.Sprintf("/portal/orders/order?go=check&i6u%d=1", box), 200), "cannot be ordered here now")
	// A promotion has its name in the list, where one jacket has its usual price
	// although it is next to others, and is on the order for three of them.
	page = bob.do("GET", "/portal/orders/order?q=jacket", 200)
	has(t, page, "Three jackets for two", "$64.00")
	without(t, page, "$0.00")
	check(bob, "go=check&i21=1&i22=2")
	has(t, page, "Three jackets for two", "$128.00")
	without(t, page, "$192.00")
	a.do("PATCH", "/api/promotions/1", `{"prm_version":1,"prm_portal":false}`, 200)
	check(bob, "go=check&i21=1&i22=2")
	has(t, page, "$192.00")
	without(t, page, "Three jackets for two")
	ann.do("POST", "/portal/orders", 404, "do", "message")
	if a.last("orders", "sor") != order {
		t.Fatal("something was ordered")
	}

	// A code makes the order cheaper, and they see the price before they send it.
	a.token = "admin"
	deal := a.add("promotions", `{"prm_name":"Welcome","prm_off":30,"prm_amount":200,"prm_coded":true}`)
	code := a.add("coupons", fmt.Sprintf(`{"cpn_code":"welcome-30","cpn_prm_fk":%d,"cpn_most":1}`, deal))
	form = check(ann, "go=check&i6=2")
	has(t, page, "Do you have a code?", "$310.00")
	without(t, page, "Your code counts", "Welcome")
	with := func(do, text string) []string {
		out := append(slices.Clone(form), "code", text)
		out[1] = do
		return out
	}
	has(t, ann.do("POST", "/portal/orders", 422, with("code", "nothing")...), "We do not know this code", "$310.00", `value="nothing"`)
	has(t, ann.do("POST", "/portal/orders", 422, with("order", "nothing")...), "We do not know this code")
	has(t, ann.do("POST", "/portal/orders", 409, with("order", "Welcome-30")...), "the price with your code", "$280.00")
	page = ann.do("POST", "/portal/orders", 200, append(with("code", " welcome-30 "), "reference", "PO-9")...)
	has(t, page, "Your code counts", "$280.00", `value="PO-9"`)
	without(t, page, "$310.00")
	if a.last("orders", "sor") != order {
		t.Fatal("asking for a price ordered something")
	}
	form = []string{"do", "order"}
	for _, m := range hidden.FindAllStringSubmatch(page, -1) {
		form = append(form, m[1], m[2])
	}
	ann.do("POST", "/portal/orders", 303, with("order", "welcome-30")...)
	coded := a.last("orders", "sor")
	if x := a.row("orders", coded); x["sor_subtotal"] != 280.0 || x["sor_cpn_fk"] != float64(code) || x["sor_coupon"] != "WELCOME-30" {
		t.Fatal(x)
	}
	has(t, ann.do("GET", ann.to, 200), "Your code", "WELCOME-30", "$280.00")
	form = check(bob, "go=check&i6=2")
	has(t, bob.do("POST", "/portal/orders", 422, with("code", "welcome-30")...), "has been used as often as it can be")
	form = check(bob, "go=check&i6=1")
	a.do("PATCH", fmt.Sprintf("/api/coupons/%d", code), `{"cpn_version":`+a.version("coupons", code, "cpn")+`,"cpn_most":null}`, 200)
	has(t, bob.do("POST", "/portal/orders", 422, with("code", "welcome-30")...), "does not make your order cheaper")

	// The limit of the customer holds the order, as it does for every other one.
	a.does("set_limit", "accounts", 1, `"acc_limit":1000`, 200)
	a.does("book_order", "orders", order, "", 200)
	a.does("release_order", "orders", order, "", 409)
	page = ann.do("GET", at, 200)
	has(t, page, "Confirmed", at+"/pdf")
	without(t, page, "Withdraw the order", "limit", "hold")
	ann.do("POST", at, 422, "do", "cancel_order", "version", fmt.Sprint(a.row("orders", order)["sor_version"]))
	ann.do("POST", at, 409, "do", "withdraw_order", "version", fmt.Sprint(a.row("orders", order)["sor_version"]))
	a.does("allow_order", "orders", order, `"sor_allowed_note":"Agreed"`, 200)
	a.does("release_order", "orders", order, "", 200)

	// Order 6 has a line that customers cannot order themselves.
	form = check(ann, "from=6")
	has(t, page, "Rugged tablet", "Onboarding cannot be ordered here")
	ann.do("POST", "/portal/orders", 303, form...)
	form = check(ann, "go=check&i8=1&i9=2")
	ann.do("POST", "/portal/orders", 303, form...)
	again := a.last("orders", "sor")
	at = fmt.Sprintf("/portal/orders/%d", again)
	if x = a.row("orders", again); x["sor_name"] != "Rugged tablet and 1 more" {
		t.Fatal(x["sor_name"])
	}
	ann.do("POST", at, 303, "do", "withdraw_order", "version", "1")
	has(t, ann.do("GET", at, 200), "Cancelled", "Order again")
	// What people here draft stays inside.
	draft := a.add("orders", `{"sor_name":"Not yet","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":8,"sol_quantity":1}]}`)
	ann.do("GET", fmt.Sprintf("/portal/orders/%d", draft), 404)
	without(t, ann.do("GET", fmt.Sprintf("/portal/orders/order?from=%d", draft), 200), "Look at your order")
}

// Customers read what was published for them, and nothing else about it.
func TestCustomerHelp(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB"),
		Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}}}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	a := open(t, o)
	a.token = "admin"
	staff := &browser{t: t, h: a.h, cookies: map[string]string{}, bearer: "admin"}
	contact := a.add("contacts", `{"con_name":"Ann Test","con_email":"ann@customer.example","con_acc_fk":1,"con_usr_owner_fk":2}`)
	link := portalWays.FindStringSubmatch(staff.do("POST", "/outsiders", 200, "person", fmt.Sprint(contact), "do", "invite"))
	ann := &customer{t: t, h: a.h, cookies: map[string]string{}}
	ann.do("POST", "/portal/join", 200, "key", link[1], "password", "seven quiet harbour lamps")
	ann.do("GET", "/portal/articles", 303)
	ann.do("POST", "/portal/login", 303, "login", "ann@customer.example", "password", "seven quiet harbour lamps")

	page := ann.do("GET", "/portal/articles", 200)
	has(t, page, "A gateway loses its connection", "Devices", "Orders and delivery")
	// One is for colleagues, and one was never published.
	without(t, page, "Who may give a discount", "Plan a training", "Swap a label printer")
	for _, id := range []int{6, 7, 8, 99} {
		ann.do("GET", fmt.Sprintf("/portal/articles/%d", id), 404)
	}
	without(t, ann.do("GET", "/portal/articles?q=discount", 200), "Who may give")
	has(t, ann.do("GET", "/portal/articles?like=the+gateway+lost+its+connection", 200), "A gateway loses its connection")

	upload := func(about, name string) int {
		t.Helper()
		var b strings.Builder
		b.WriteString("--x\r\nContent-Disposition: form-data; name=\"about\"\r\n\r\n" + about + "\r\n--x\r\nContent-Disposition: form-data; name=\"file\"; filename=\"" + name + "\"\r\nContent-Type: text/plain\r\n\r\nwords of " + name + "\r\n--x--\r\n")
		r := httptest.NewRequest("POST", "http://localhost/api/attachments", strings.NewReader(b.String()))
		r.Header.Set("Authorization", "Bearer admin")
		r.Header.Set("Accept", "application/json")
		r.Header.Set("Content-Type", "multipart/form-data; boundary=x")
		w := httptest.NewRecorder()
		a.h.ServeHTTP(w, r)
		if w.Code >= 400 {
			t.Fatal(w.Code, w.Body.String())
		}
		return a.last("files", "fil")
	}
	write := func(what string) { t.Helper(); a.do("POST", "/api/texts", what, 200) }
	id := a.add("articles", `{"art_name":"Clean the lens","art_outside":true}`)
	about := fmt.Sprintf("articles/%d", id)
	shown, other := upload(about, "shown.txt"), upload(about, "other.txt")
	write(fmt.Sprintf(`{"about":%q,"steps":[{"key":"aaaaaa","text":"Ask @Priya Nair about SOR-1 or ART-1, not ART-7. **Soft** cloth <b>"},{"key":"bbbbbb","text":"SOR-2"},{"key":"cccccc","kind":"file","text":"%d"}]}`, about, shown))
	at := fmt.Sprintf("/portal/articles/%d", id)
	ann.do("GET", at, 404)
	write(fmt.Sprintf(`{"about":%q,"do":"publish"}`, about))
	write(fmt.Sprintf(`{"about":%q,"steps":[{"key":"dddddd","text":"A secret plan"}]}`, about))
	page = ann.do("GET", at, 200)
	has(t, page, "<strong>Soft</strong>", "&lt;b&gt;", "shown.txt", `<a href="/portal/articles/1">A gateway loses its connection</a>`, fmt.Sprintf("%s/file/%d", at, shown))
	without(t, page, "secret plan", "other.txt", "bk-person", "bk-card", "bk-record", "Warehouse expansion", "Who may give", "/attachment/", `href="/orders`)
	without(t, ann.do("GET", "/portal/articles?q=secret+plan", 200), "Clean the lens")
	has(t, ann.do("GET", fmt.Sprintf("%s/file/%d", at, shown), 200), "words of shown.txt")
	ann.do("GET", fmt.Sprintf("%s/file/%d", at, other), 404)
	ann.do("GET", fmt.Sprintf("/portal/articles/1/file/%d", shown), 404)
	ann.do("POST", at, 404, "do", "publish")
	a.do("PATCH", "/api/"+about, fmt.Sprintf(`{"art_version":%v,"art_outside":false}`, a.row("articles", id)["art_version"]), 200)
	ann.do("GET", at, 404)
	ann.do("GET", fmt.Sprintf("%s/file/%d", at, shown), 404)
}
