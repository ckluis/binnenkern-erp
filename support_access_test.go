package erp_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// supportHouse is a workspace with a desk for whoever runs the service.
type supportHouse struct {
	*testing.T
	h   http.Handler
	a   *bk.Engine
	url string
	// cookie is what a browser of support carries.
	cookie string
}

func openSupport(t *testing.T, change func(*bk.Options), hosts ...string) *supportHouse {
	t.Helper()
	if len(hosts) == 0 {
		hosts = []string{"desk.test", "north.test"}
	}
	at := os.Getenv("BK_COMMERCE_DB")
	if at == "" {
		t.Skip("set BK_COMMERCE_DB")
	}
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), DatabaseURL: at, InitDatabase: true, Tenant: "north"}
	o.Identities = []bk.Identity{
		{Login: "alex", User: 1, Role: "admin", Secret: "alex"},
		{Login: "noah", User: 4, Role: "finance", Secret: "noah"},
	}
	x, e := prepared(t, o)
	if e != nil {
		t.Fatal(e)
	}
	x.Close()
	o.InitDatabase = false
	if change != nil {
		change(&o)
	}
	inDatabase(&o)
	a, e := bk.Open(o)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(a.Close)
	fleet, e := bk.Fleet(map[string]*bk.Engine{hosts[1]: a})
	if e != nil {
		t.Fatal(e)
	}
	desk, e := bk.OperatorFleet(fleet, map[string]string{hosts[1]: "north"}, bk.OperatorDirectory{Host: hosts[0], Users: []bk.Operator{
		{Login: "helen", Role: "support", Secret: strings.Repeat("helen", 5), Tenants: []string{"north"}},
		{Login: "hugo", Role: "support", Secret: strings.Repeat("hugoo", 5), Tenants: []string{"north"}},
		{Login: "olga", Role: "operations", Secret: strings.Repeat("olga", 6), Tenants: []string{"north"}},
	}})
	if e != nil {
		t.Fatal(e)
	}
	return &supportHouse{T: t, h: desk, a: a, url: at}
}

func (s *supportHouse) ask(r *http.Request, code int) *httptest.ResponseRecorder {
	s.Helper()
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	if code > 0 && w.Code != code {
		s.Fatalf("%s %s: %d, not %d: %.300s", r.Method, r.URL, w.Code, code, w.Body.String())
	}
	return w
}

func (s *supportHouse) desk(login string, code int, pairs ...string) string {
	s.Helper()
	form := url.Values{"tenant": {"north"}}
	for i := 0; i+1 < len(pairs); i += 2 {
		form.Set(pairs[i], pairs[i+1])
	}
	r := httptest.NewRequest("POST", "http://desk.test/visits", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "http://desk.test")
	r.SetBasicAuth(login, map[string]string{"helen": strings.Repeat("helen", 5), "hugo": strings.Repeat("hugoo", 5), "olga": strings.Repeat("olga", 6)}[login])
	return s.ask(r, code).Body.String()
}

// decide is what an administrator does, and says what came back.
func (s *supportHouse) decide(login string, code int, in map[string]any) string {
	s.Helper()
	body, _ := json.Marshal(in)
	r := httptest.NewRequest("POST", "http://north.test/api/support-access", strings.NewReader(string(body)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "http://north.test")
	r.SetBasicAuth(login, login)
	return s.ask(r, code).Body.String()
}

func (s *supportHouse) admin(path string) string {
	s.Helper()
	r := httptest.NewRequest("GET", "http://north.test"+path, nil)
	r.Header.Set("Accept", "text/html")
	r.SetBasicAuth("alex", "alex")
	return s.ask(r, 200).Body.String()
}

var supportKey = regexp.MustCompile(`name="key" value="([^"]+)"`)

func (s *supportHouse) enter(key string, code int) string {
	s.Helper()
	r := httptest.NewRequest("POST", "http://north.test/support/enter", strings.NewReader(url.Values{"key": {key}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", "null")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := s.ask(r, code)
	for _, c := range w.Result().Cookies() {
		if strings.Contains(c.Name, "support") && c.Value != "" {
			if !c.HttpOnly {
				s.Fatal("a page can read the cookie")
			}
			return c.Name + "=" + c.Value
		}
	}
	return ""
}

// visit asks, approves and enters.
func (s *supportHouse) visit(id int, role string, personal bool) {
	s.Helper()
	s.desk("helen", 200, "do", "ask", "ticket", "case-7", "reason", "An order looks wrong", "minutes", "60")
	s.decide("alex", 200, map[string]any{"id": id, "op": "approve", "role": role, "minutes": 60, "personal": personal})
	key := supportKey.FindStringSubmatch(s.desk("helen", 200, "do", "open", "visit", fmt.Sprint(id)))
	if key == nil {
		s.Fatal("no key")
	}
	if s.cookie = s.enter(key[1], 303); s.cookie == "" {
		s.Fatal("no way in")
	}
	s.enter(key[1], 403)
}

func (s *supportHouse) see(path string, code int) string {
	s.Helper()
	r := httptest.NewRequest("GET", "http://north.test/app"+path, nil)
	r.Header.Set("Accept", "text/html")
	r.Header.Set("Cookie", s.cookie)
	return s.ask(r, code).Body.String()
}

func (s *supportHouse) count(text string) (n int) {
	s.Helper()
	db, e := sql.Open("pgx", s.url+"&search_path=bk_fieldwork")
	if e != nil {
		s.Fatal(e)
	}
	defer db.Close()
	if e = db.QueryRow(text).Scan(&n); e != nil {
		s.Fatal(e)
	}
	return n
}

// Support asks, and an administrator decides each time.
func TestSupportAsks(t *testing.T) {
	s := openSupport(t, nil)
	s.desk("olga", 404, "do", "ask")
	has(t, s.desk("helen", 200, "do", "ask", "ticket", "case-7", "reason", "x", "minutes", "60"), "Write a case reference")
	has(t, s.desk("helen", 200, "do", "ask", "ticket", "case-7", "reason", "An order looks wrong", "minutes", "481"), "Write a case reference")
	page := s.desk("helen", 200, "do", "ask", "ticket", "case-7", "reason", "An order <b>looks</b> wrong", "minutes", "60")
	has(t, page, "case-7", "asked")
	if strings.Contains(page, "<b>looks") {
		t.Fatal("the reason is part of the page")
	}
	// Nothing opens before the company says yes, and not for somebody else.
	has(t, s.desk("helen", 200, "do", "open", "visit", "1"), "not open any more")
	has(t, s.admin("/app/inbox"), "Support asks for access", "helen", "case-7")
	has(t, s.admin("/app/support_access"), "helen", "case-7", "Let them look", "looks")
	s.decide("noah", 403, map[string]any{"id": 1, "op": "approve", "role": "sales", "minutes": 60})
	for _, wrong := range []map[string]any{{"role": "admin", "minutes": 60}, {"role": "people", "minutes": 60}, {"role": "", "minutes": 60}, {"role": "sales", "minutes": 61}, {"role": "sales", "minutes": 0}, {"role": "sales", "minutes": 500}} {
		wrong["id"], wrong["op"] = 1, "approve"
		s.decide("alex", 422, wrong)
	}
	s.decide("alex", 200, map[string]any{"id": 1, "op": "approve", "role": "sales", "minutes": 20})
	s.decide("alex", 422, map[string]any{"id": 1, "op": "approve", "role": "finance", "minutes": 60})
	has(t, s.desk("hugo", 200, "do", "open", "visit", "1"), "not open any more")
	if supportKey.MatchString(s.desk("hugo", 200, "do", "look")) {
		t.Fatal("somebody else got a key")
	}
	key := supportKey.FindStringSubmatch(s.desk("helen", 200, "do", "open", "visit", "1"))
	s.enter(strings.Repeat("x", 43), 403)
	s.cookie = s.enter(key[1], 303)
	has(t, s.see("/orders", 200), "Support, only looking", "helen")
	s.enter(key[1], 403)
	// As short as the administrator said.
	if n := s.count("SELECT round(extract(epoch FROM expires-decided)/60)::int FROM support_visit WHERE id=1"); n != 20 {
		t.Fatal(n)
	}
	// Another request is another decision.
	s.desk("helen", 200, "do", "ask", "ticket", "case-8", "reason", "Another order", "minutes", "60")
	has(t, s.desk("helen", 200, "do", "open", "visit", "2"), "not open any more")
	s.decide("alex", 200, map[string]any{"id": 2, "op": "refuse"})
	s.decide("alex", 422, map[string]any{"id": 2, "op": "approve", "role": "sales", "minutes": 60})
	has(t, s.desk("helen", 200, "do", "open", "visit", "2"), "not open any more")
	// Stopping ends it at once, for a page that is open as well.
	still := func(visit string, cookie string) *http.Request {
		r := httptest.NewRequest("GET", "http://north.test/app/support/still?visit="+visit, nil)
		r.Header.Set("Cookie", cookie)
		return r
	}
	s.ask(still("1", s.cookie), 204)
	// Not a page of another visit, and not one whose key another page took away.
	s.ask(still("7", s.cookie), 403)
	s.ask(still("1", ""), 403)
	s.decide("alex", 200, map[string]any{"id": 1, "op": "stop"})
	s.ask(still("1", s.cookie), 403)
	s.see("/orders", 403)
	has(t, s.desk("helen", 200, "do", "open", "visit", "1"), "not open any more")
	has(t, s.admin("/app/support_access"), "Ended", "Refused")
	// Too many questions are refused.
	for range 3 {
		s.desk("helen", 200, "do", "ask", "ticket", "case-9", "reason", "Another order", "minutes", "60")
	}
	has(t, s.desk("helen", 200, "do", "ask", "ticket", "case-9", "reason", "Another order", "minutes", "60"), "often enough")
}

// A button that starts an automation is for the people of the company. Support
// looks at the pages of a role that has it, and cannot see or press it.
func TestSupportPressesNothing(t *testing.T) {
	s := openSupport(t, func(o *bk.Options) { o.HoldSchedules = false })
	send := func(login, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://north.test"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://north.test")
		if r.Header.Set("Cookie", s.cookie); login != "" {
			r.Header.Del("Cookie")
			r.SetBasicAuth(login, login)
		}
		return s.ask(r, 0)
	}
	if w := send("alex", "/api/automations", `{"op":"save","name":"Look again","rule":{"of":"orders","when":{"kind":"button","label":"Ask the warehouse","roles":["finance"]},"then":[{"do":"write","text":"Please look"},{"do":"wait","days":2},{"do":"write","text":"And again"}]}}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	r := httptest.NewRequest("GET", "http://north.test/app/orders/1", nil)
	r.Header.Set("Accept", "text/html")
	r.SetBasicAuth("noah", "noah")
	has(t, s.ask(r, 200).Body.String(), "Ask the warehouse", "/api/automations/press")
	for visit, personal := range []bool{false, true} {
		s.visit(visit+1, "finance", personal)
		if page := s.see("/orders/1", 200); strings.Contains(page, "Ask the warehouse") || strings.Contains(page, "/api/automations/press") {
			t.Error("support sees the button")
		}
		for _, path := range []string{"/api/automations/press", "/app/api/automations/press", "/api/automations"} {
			if w := send("", path, `{"op":"now","id":1,"record":"orders/1"}`); w.Code < 400 || w.Body.Len() > 200 {
				t.Errorf("%s: %d %.200s", path, w.Code, w.Body)
			}
		}
	}
	if n := s.count("SELECT count(*) FROM automation_run_aur"); n != 0 {
		t.Fatal("support started", n)
	}
	// The person with that role still can.
	if w := send("noah", "/api/automations/press", `{"id":1,"record":"orders/1"}`); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if n := s.count("SELECT count(*) FROM automation_run_aur"); n != 1 {
		t.Fatal("the role started", n)
	}
	// What waits for a record is not for support either.
	for i := 0; s.count("SELECT count(*) FROM automation_run_aur WHERE aur_status='Paused'") == 0; i++ {
		if i > 100 {
			t.Fatal("the run does not wait")
		}
		time.Sleep(100 * time.Millisecond)
	}
	has(t, s.ask(r, 200).Body.String(), "1 planned", "Look again")
	s.visit(3, "finance", true)
	if page := s.see("/orders/1", 200); strings.Contains(page, "planned</button>") || strings.Contains(page, "Look again") {
		t.Error("support sees what waits")
	}
}

// Whatever support asks for and however, it only gets pages.
func TestSupportOnlyLooks(t *testing.T) {
	s := openSupport(t, nil)
	s.visit(1, "finance", true)
	revision := s.count("SELECT revision FROM registry")
	for _, one := range []string{
		"GET /api/orders", "GET /api/accounts/1", "GET /api/revision", "GET /api/snapshot", "GET /api/history", "GET /api/changes", "GET /api/privacy", "GET /api/operator", "GET /api/support-access", "GET /api/fields", "GET /api/quality",
		"GET /app/api/orders", "GET /export/orders", "GET /app/export/orders", "GET /print/invoices/1", "GET /app/print/invoices/1", "GET /attachment/1", "GET /app/attachment/1", "GET /import/orders", "GET /app/import",
		"GET /mcp", "GET /live", "GET /app/live", "GET /observe", "GET /observe/logs", "GET /observe/sessions", "GET /platform/access", "GET /privacy", "GET /history", "GET /activity", "GET /studio", "GET /feedback", "GET /help", "GET /approvals", "GET /query",
		"GET /app/support_access", "GET /app/access", "GET /app/my_access", "GET /app/inbox", "GET /app/email", "GET /app/meetings", "GET /app/channels", "GET /app/conversations", "GET /app/assistant", "GET /app/documents", "GET /app/salaries", "GET /app/payslips", "GET /app/employees", "GET /app/applicants", "GET /app/expense_claims", "GET /app/automations", "GET /app/own_fields", "GET /app/dashboards", "GET /app/companies", "GET /app/call", "GET /app/recordings", "GET /login", "GET /portal", "GET /form/1", "GET /booking/1", "GET /calendar/x.ics", "GET /static/../app.json", "GET /app/..%2fapp.json",
	} {
		method, path, _ := strings.Cut(one, " ")
		r := httptest.NewRequest(method, "http://north.test"+path, nil)
		r.Header.Set("Cookie", s.cookie)
		// Another sign-in in the same browser does not help.
		r.SetBasicAuth("alex", "alex")
		if w := s.ask(r, 0); w.Code < 400 || w.Body.Len() > 200 {
			t.Errorf("%s: %d %.200s", one, w.Code, w.Body.String())
		}
	}
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE", "OPTIONS", "CONNECT", "TRACE", "PROPFIND"} {
		for _, path := range []string{"/api/orders", "/api/orders/1", "/api/batch", "/actions/orders", "/mcp", "/query", "/query/calculate", "/query/references", "/query/quick", "/api/support-access", "/api/operator", "/api/emails", "/api/attachments", "/api/saved-views", "/observe/capture", "/feedback", "/app/orders", "/app/api/orders", "/import/orders", "/support/ended", "/api/automations", "/api/language", "/login", "/access"} {
			r := httptest.NewRequest(method, "http://north.test"+path, strings.NewReader(`{"op":"approve","id":1}`))
			r.Header.Set("Cookie", s.cookie)
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", "http://north.test")
			r.SetBasicAuth("alex", "alex")
			if w := s.ask(r, 0); w.Code < 400 || w.Body.Len() > 200 {
				t.Errorf("%s %s: %d %.200s", method, path, w.Code, w.Body.String())
			}
		}
	}
	for name, value := range map[string]string{"Upgrade": "websocket", "Accept": "text/event-stream"} {
		r := httptest.NewRequest("GET", "http://north.test/app/orders", nil)
		r.Header.Set("Cookie", s.cookie)
		r.Header.Set(name, value)
		s.ask(r, 403)
	}
	// A method in a header or a form is not one.
	r := httptest.NewRequest("GET", "http://north.test/app/orders?_method=POST", nil)
	r.Header.Set("Cookie", s.cookie)
	r.Header.Set("X-HTTP-Method-Override", "DELETE")
	s.ask(r, 200)
	if now := s.count("SELECT revision FROM registry"); now != revision {
		t.Fatal("something was saved", revision, now)
	}
	// Without a note there is no page.
	db, e := sql.Open("pgx", s.url+"&search_path=bk_fieldwork")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	for _, text := range []string{"DELETE FROM support_seen", "UPDATE support_seen SET page='x'", "TRUNCATE support_seen"} {
		if _, e = db.Exec(text); e == nil {
			t.Fatal("the list of what support saw can change: ", text)
		}
	}
	if _, e = db.Exec("ALTER TABLE support_seen RENAME TO support_seen_away"); e != nil {
		t.Fatal(e)
	}
	has(t, s.see("/orders", 503), "cannot be noted")
	if _, e = db.Exec("ALTER TABLE support_seen_away RENAME TO support_seen"); e != nil {
		t.Fatal(e)
	}
	s.see("/invoices?selected=accounts/2&view=late&q=Somebody%20Private", 200)
	page := s.admin("/app/support_access?visit=1")
	has(t, page, "Invoices", "view=late", "q=Somebody Private", "/app/accounts/2")
	// The end of the time ends it.
	if _, e = db.Exec("UPDATE support_visit SET expires=clock_timestamp()"); e != nil {
		t.Fatal(e)
	}
	s.see("/orders", 403)
}

// Every page of every role opens for support, and says nothing about people.
// The second time the lists stay in PostgreSQL.
func TestSupportSeesNobody(t *testing.T)    { supportSeesNobody(t, 0) }
func TestSupportSeesNobodyFar(t *testing.T) { supportSeesNobody(t, 3) }

func supportSeesNobody(t *testing.T, keep int) {
	s := openSupport(t, func(o *bk.Options) { o.KeepRows = keep })
	var app struct {
		Policies map[string]struct{ Pages []string }
		Support  struct{ Roles []string }
	}
	raw, _ := os.ReadFile("app/app.json")
	if e := json.Unmarshal(raw, &app); e != nil {
		t.Fatal(e)
	}
	secrets := s.secrets()
	for n, role := range app.Support.Roles {
		s.count("WITH x AS (UPDATE support_visit SET asked=asked-interval '2 days' RETURNING 1) SELECT count(*) FROM x")
		s.visit(n+1, role, false)
		opened := 0
		for _, page := range app.Policies[role].Pages {
			for _, path := range []string{"/" + page, "/" + page + "/1", "/" + page + "/2"} {
				body := s.see(path, 0)
				switch {
				case strings.Contains(body, "cannot be shown to support"):
					t.Errorf("%s %s breaks", role, path)
				case strings.Contains(body, "support-bar"):
					opened++
				}
				for _, secret := range secrets {
					if strings.Contains(body, secret) || strings.Contains(body, url.QueryEscape(secret)) {
						t.Errorf("%s %s says %q", role, path, secret)
						break
					}
				}
			}
		}
		if opened < 12 {
			t.Errorf("%s opened only %d pages", role, opened)
		}
	}
}

// A guess looks the same whether it is right or wrong.
func TestSupportCannotGuess(t *testing.T)    { supportCannotGuess(t, 0) }
func TestSupportCannotGuessFar(t *testing.T) { supportCannotGuess(t, 3) }

func supportCannotGuess(t *testing.T, keep int) {
	s := openSupport(t, func(o *bk.Options) { o.KeepRows = keep })
	s.visit(1, "sales", false)
	db, e := sql.Open("pgx", s.url+"&search_path=bk_fieldwork")
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	one := func(text string) (v string) {
		t.Helper()
		if e := db.QueryRow(text).Scan(&v); e != nil {
			t.Fatal(text, e)
		}
		return v
	}
	// The same words with other letters stand for a wrong guess.
	other := func(v string) string {
		return strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z':
				return 'z' - (r-'a')%3
			case r >= 'A' && r <= 'Z':
				return 'Z'
			case r >= '1' && r <= '9':
				return '7'
			}
			return r
		}, v)
	}
	answer := func(path, guess string) string {
		t.Helper()
		body := s.see(strings.ReplaceAll(path, "GUESS", url.QueryEscape(guess)), 0)
		body = html.UnescapeString(body)
		// An address in the page writes the same guess in its own way.
		for _, form := range []string{guess, url.QueryEscape(guess), url.PathEscape(guess), strings.ReplaceAll(url.QueryEscape(guess), "+", "%20")} {
			body = strings.ReplaceAll(body, form, "GUESS")
		}
		return regexp.MustCompile(`until [^<]*UTC`).ReplaceAllString(body, "")
	}
	compared := 0
	for _, x := range []struct{ list, field, table string }{
		{"contacts", "con_name", "contact_con"}, {"contacts", "con_email", "contact_con"}, {"contacts", "con_phone", "contact_con"},
		{"leads", "led_person", "lead_led"}, {"leads", "led_email", "lead_led"}, {"accounts", "acc_name", "account_acc"}, {"suppliers", "sup_name", "supplier_sup"}, {"accounts", "acc_address", "account_acc"}, {"accounts", "acc_taxid", "account_acc"}, {"tasks", "tsk_name", "task_tsk"},
	} {
		secret := one("SELECT " + x.field + " FROM " + x.table + " WHERE length(" + x.field + ")>5 ORDER BY 1 LIMIT 1")
		wrong := other(secret)
		for _, path := range []string{"/" + x.list + "?q=GUESS", "/search?q=GUESS", "/" + x.list + "?where=" + x.field + ":is:GUESS", "/" + x.list + "?where=" + x.field + ":has:GUESS", "/" + x.list + "?where=" + x.field + ":not:GUESS", "/" + x.list + "?where=any1." + x.field + ":is:GUESS",
			"/" + x.list + "?" + x.field + "=GUESS", "/" + x.list + "?group=" + x.field + "&q=GUESS", "/opportunities?q=GUESS", "/accounts?q=GUESS", "/orders?q=GUESS", "/issues?where=iss_con_fk." + x.field + ":is:GUESS", "/opportunities?where=opp_acc_fk." + x.field + ":is:GUESS"} {
			right, no := answer(path, secret), answer(path, wrong)
			if right != no {
				at := 0
				for at < min(len(right), len(no)) && right[at] == no[at] {
					at++
				}
				t.Errorf("%s tells whether %s is right: %q and %q", path, x.field, right[max(0, at-60):min(len(right), at+60)], no[max(0, at-60):min(len(no), at+60)])
			}
			compared++
		}
		// The order of a list says nothing about the values either.
		link := regexp.MustCompile(`/app/` + x.list + `(?:/|[^"]*selected=` + x.list + `/)(\d+)`)
		order := func(sort string) string {
			var out []string
			for _, m := range link.FindAllStringSubmatch(s.see("/"+x.list+"?sort="+sort, 0), -1) {
				if len(out) == 0 || out[len(out)-1] != m[1] {
					out = append(out, m[1])
				}
			}
			return strings.Join(out, " ")
		}
		up, down := order(x.field), order("-"+x.field)
		// Whether there is a value at all shows on the page as well.
		// A title is the number of the record, and those have an order of their own.
		byNumber := func(list string) bool {
			n := strings.Fields(list)
			return slices.IsSorted(n) || slices.IsSortedFunc(n, func(x, y string) int { return strings.Compare(y, x) })
		}
		if up != down && byNumber(up) && byNumber(down) {
			continue
		}
		if empty := one("SELECT count(*) FROM " + x.table + " WHERE coalesce(" + x.field + ",'')=''"); up != down && empty == "0" {
			t.Errorf("sorting by %s gives %s and %s", x.field, up, down)
		}
	}
	if compared < 100 {
		t.Fatal("compared only", compared)
	}
	// It is the search that finds nobody, not the test.
	r := httptest.NewRequest("GET", "http://north.test/app/contacts?q="+url.QueryEscape(one("SELECT con_email FROM contact_con WHERE con_email IS NOT NULL LIMIT 1")), nil)
	r.SetBasicAuth("alex", "alex")
	if body := s.ask(r, 200).Body.String(); !strings.Contains(body, one("SELECT con_name FROM contact_con WHERE con_email IS NOT NULL LIMIT 1")) {
		t.Fatal("an administrator finds nobody either")
	}
}

// secrets are the values in the example data that support never reads.
func (s *supportHouse) secrets() (out []string) {
	s.Helper()
	db, e := sql.Open("pgx", s.url+"&search_path=bk_fieldwork")
	if e != nil {
		s.Fatal(e)
	}
	defer db.Close()
	rows, e := db.Query(`SELECT v FROM (SELECT usr_name v FROM user_usr UNION SELECT con_name FROM contact_con UNION SELECT con_email FROM contact_con UNION SELECT con_phone FROM contact_con
 UNION SELECT led_person FROM lead_led UNION SELECT led_email FROM lead_led UNION SELECT led_need FROM lead_led UNION SELECT acc_name FROM account_acc UNION SELECT sup_name FROM supplier_sup UNION SELECT acc_address FROM account_acc UNION SELECT acc_email FROM account_acc UNION SELECT acc_taxid FROM account_acc
 UNION SELECT iss_name FROM issue_iss UNION SELECT iss_text FROM issue_iss UNION SELECT tsk_name FROM task_tsk UNION SELECT tsk_note FROM task_tsk UNION SELECT emp_name FROM employee_emp UNION SELECT emp_email FROM employee_emp
 UNION SELECT bnk_number FROM bank_account_bnk UNION SELECT bkl_text FROM bank_line_bkl UNION SELECT eml_body FROM email_eml UNION SELECT msg_text FROM message_msg) x WHERE length(v)>5`)
	if e != nil {
		s.Fatal(e)
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		if e = rows.Scan(&v); e != nil {
			s.Fatal(e)
		}
		if v = strings.TrimSpace(strings.Split(v, "\n")[0]); len(v) > 6 && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// A name that support may read is never filled from a text that it may not:
// neither by an action, nor by a workflow, nor by a rule of a field.
func TestSupportNamesAreNoCopies(t *testing.T) {
	var app map[string]any
	var records []struct {
		Route  string
		Fields []map[string]any
	}
	for name, to := range map[string]any{"app/app.json": &app, "app/registry.json": &records} {
		raw, _ := os.ReadFile(name)
		if e := json.Unmarshal(raw, to); e != nil {
			t.Fatal(e)
		}
	}
	list := func(name string) (out []string) {
		values, _ := app["Support"].(map[string]any)[name].([]any)
		for _, x := range values {
			out = append(out, x.(string))
		}
		return out
	}
	shown, masked, without := list("Shown"), list("Masked"), list("Without")
	read, hidden := map[string]bool{}, map[string]bool{}
	for _, r := range records {
		for _, f := range r.Fields {
			key := f["name"].(string)
			_, short, _ := strings.Cut(key, "_")
			if f["type"] != "string" || f["enum"] != nil || strings.HasSuffix(key, "_fk") {
				continue
			}
			open := (slices.Contains(shown, r.Route+"."+short) || slices.Contains(shown, "*."+short)) && !slices.Contains(masked, r.Route+"."+short) && !slices.Contains(without, r.Route)
			read[key], hidden[key] = open, !open
		}
	}
	word, fills := regexp.MustCompile(`[a-z]{3}_[a-z_]+`), 0
	check := func(key string, from any) {
		text, _ := json.Marshal(from)
		fills++
		for _, other := range word.FindAllString(string(text), -1) {
			if hidden[other] {
				t.Errorf("%s is filled from %s, which support does not read", key, other)
			}
		}
	}
	var walk func(any)
	walk = func(x any) {
		switch x := x.(type) {
		case map[string]any:
			for key, y := range x {
				if read[key] {
					check(key, y)
				}
				walk(y)
			}
		case []any:
			for _, y := range x {
				walk(y)
			}
		}
	}
	walk(app)
	for _, r := range records {
		for _, f := range r.Fields {
			if key := f["name"].(string); read[key] {
				for name, rule := range f {
					if name != "name" && name != "description" && name != "label" {
						check(key, rule)
					}
				}
			}
		}
	}
	if fills < 100 {
		t.Fatal("looked at only", fills)
	}
}

// A customer can be a person. Support reads the number of the record instead of
// the name: in lists, on the page itself, behind links, in search and as title.
func TestSupportReadsNumbersOfCustomers(t *testing.T) {
	s := openSupport(t, func(o *bk.Options) {
		db, e := sql.Open("pgx", o.DatabaseURL+"&search_path=bk_fieldwork")
		if e != nil {
			t.Fatal(e)
		}
		defer db.Close()
		if _, e = db.Exec("UPDATE account_acc SET acc_name='Jane Private' WHERE acc_id=1"); e != nil {
			t.Fatal(e)
		}
	})
	s.visit(1, "sales", false)
	pages := []string{"/accounts", "/accounts/1", "/orders", "/orders?selected=accounts/1", "/orders?group=sor_acc_fk", "/orders?sort=sor_acc_fk", "/contacts", "/opportunities", "/quotes", "/home", "/search?q=Jane", "/search?q=ACC-1", "/accounts?q=Jane", "/orders?q=Jane"}
	for _, path := range pages {
		if body := s.see(path, 200); strings.Contains(strings.ReplaceAll(body, "q=Jane", ""), "Jane Private") {
			t.Errorf("%s says the name of a customer", path)
		}
	}
	for _, path := range []string{"/accounts", "/accounts/1", "/orders"} {
		has(t, s.see(path, 200), "ACC-1")
	}
	if title := regexp.MustCompile(`<title>[^<]*</title>`).FindString(s.see("/accounts/1", 200)); strings.Contains(title, "Jane") {
		t.Error(title)
	}
	s.decide("alex", 200, map[string]any{"id": 1, "op": "stop"})
	s.visit(2, "sales", true)
	has(t, s.see("/accounts/1", 200), "Jane Private")
	has(t, s.see("/orders", 200), "Jane Private")
}

// Everything that an address asked for is on the list of the company, however
// it is written, and nothing drops off it.
func TestSupportSeenIsWhole(t *testing.T) {
	s := openSupport(t, nil)
	s.visit(1, "finance", false)
	s.see("/accounts/2", 200)
	s.see("/trace?lot=%2B2", 0)
	s.see("/search?q=Looking+for+Jane", 0)
	has(t, s.admin("/app/support_access?visit=1"), "lot=&#43;2", "q=Looking for Jane", "/app/accounts/2")
	for range 205 {
		s.see("/teams/1", 0)
	}
	page := s.admin("/app/support_access?visit=1")
	older := regexp.MustCompile(`/support_access\?visit=1&amp;before=\d+`).FindString(page)
	if strings.Contains(page, "/app/accounts/2") || older == "" {
		t.Fatal("the test needs more pages")
	}
	has(t, s.admin("/app"+strings.ReplaceAll(older, "&amp;", "&")), "/app/accounts/2", "Looking for Jane")
	s.admin("/app/support_access?visit=1&before=99999999999")
	s.admin("/app/support_access?before=99999999999")
	s.count("WITH x AS (INSERT INTO support_visit(operator_name,ticket,reason,minutes,over) SELECT 'helen','case','Before',15,clock_timestamp() FROM generate_series(1,130) RETURNING 1) SELECT count(*) FROM x")
	has(t, s.admin("/app/support_access"), "Looking now", "Older")
	s.see("/accounts?q="+strings.Repeat("x", 5000), 0)
	if n := s.count("SELECT count(*) FROM support_seen WHERE length(beside)>4000"); n != 0 {
		t.Fatal(n)
	}
}

// In a real browser, because only there an open page can go away by itself.
// BK_SUPPORT_BROWSER=1 with a database runs it.
func TestSupportInBrowser(t *testing.T) {
	if os.Getenv("BK_SUPPORT_BROWSER") == "" {
		t.Skip("set BK_SUPPORT_BROWSER")
	}
	s := openSupport(t, nil, "localhost", "127.0.0.1")
	server := httptest.NewServer(s.h)
	defer server.Close()
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	run := exec.Command("node", "tests/support.mjs", port)
	out, e := run.CombinedOutput()
	if e != nil {
		t.Fatalf("%v: %s", e, out)
	}
	t.Logf("%s", out)
}
