package erp_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

const quietWords = "seven quiet harbour lamps"

// browser keeps the cookies of one person.
type browser struct {
	t       *testing.T
	h       http.Handler
	cookies map[string]string
	bearer  string
}

func (b *browser) do(method, path string, status int, form ...string) string {
	b.t.Helper()
	v := url.Values{}
	for i := 0; i+1 < len(form); i += 2 {
		v.Add(form[i], form[i+1])
	}
	r := httptest.NewRequest(method, "http://localhost/app"+path, strings.NewReader(v.Encode()))
	r.Header.Set("Accept", "text/html")
	if method == "POST" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if b.bearer != "" {
		r.Header.Set("Authorization", "Bearer "+b.bearer)
	}
	for k, s := range b.cookies {
		r.AddCookie(&http.Cookie{Name: k, Value: s})
	}
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		b.cookies[c.Name] = c.Value
		if c.MaxAge < 0 {
			delete(b.cookies, c.Name)
		}
	}
	if w.Code != status {
		b.t.Fatalf("%s %s: %d, wanted %d: %.500s", method, path, w.Code, status, w.Body.String())
	}
	return w.Body.String()
}

// The first administrator closes the workspace. Every role then signs in with
// a password, finds the way to its own sign-in and out, and nothing else.
func TestPeoplePage(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	inDatabase(&o)
	a, e := bk.Open(o)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	h := a.Handler()
	visit := func() *browser { return &browser{t: t, h: h, cookies: map[string]string{}} }
	link := regexp.MustCompile(`/app(/join\?key=[A-Za-z0-9_-]+)`)
	person := regexp.MustCompile(`name="person" value="(\d+)"`)
	// join sets a password with the link on a page.
	join := func(page string) {
		t.Helper()
		m := link.FindStringSubmatch(page)
		if m == nil {
			t.Fatal("no link on the page")
		}
		has(t, visit().do("GET", m[1], 200), "Welcome", "signin.css")
		visit().do("POST", "/join", 200, "key", strings.TrimPrefix(m[1], "/join?key="), "password", quietWords)
	}
	signIn := func(login string) *browser {
		t.Helper()
		b := visit()
		b.do("POST", "/login", 303, "login", login, "password", quietWords)
		return b
	}

	alex := visit()
	has(t, alex.do("GET", "/access", 200), "Everybody on this computer is an administrator now", "workspace-nav", "/access")
	without(t, alex.do("GET", "/", 200), "Sign out")
	join(alex.do("POST", "/access", 200, "do", "invite", "user", "1", "login", "alex@example.com", "role", "admin"))
	visit().do("GET", "/leads", 303)
	alex = signIn("alex@example.com")
	has(t, alex.do("GET", "/", 200), "Sign out", "Your sign-in", "People &amp; sign-in")

	page := alex.do("POST", "/access", 200, "do", "invite", "name", "Rosa Lind", "login", "rosa@example.com", "role", "sales")
	has(t, page, "Rosa Lind is invited as Sales.")
	join(page)
	rosa := signIn("rosa@example.com")
	id := regexp.MustCompile(`/access\?person=(\d+)">[\s\S]{0,200}Rosa Lind`).FindStringSubmatch(alex.do("GET", "/access", 200))
	if id == nil {
		t.Fatal("Rosa is not in the list")
	}
	var app struct {
		Policies map[string]any
		Accounts struct {
			Roles map[string]struct{ Label, Note string }
		}
	}
	raw, _ := os.ReadFile("app/app.json")
	if e = json.Unmarshal(raw, &app); e != nil {
		t.Fatal(e)
	}
	roles := []string{}
	for role := range app.Policies {
		roles = append(roles, role)
	}
	slices.Sort(roles)
	overview := alex.do("GET", "/access?tab=roles", 200)
	for _, role := range roles {
		words := app.Accounts.Roles[role]
		if words.Label == "" || words.Note == "" {
			t.Fatal(role, " is not explained")
		}
		has(t, overview, words.Label)
		has(t, alex.do("POST", "/access", 200, "do", "role", "person", id[1], "role", role), "now has the role "+words.Label)
		rosa.do("GET", "/my_access", 303)
		rosa = signIn("rosa@example.com")
		// Roles without screens of their own have the general workspace.
		start := "/me"
		if role == "rep" || role == "manager" || role == "success" || role == "executive" || role == "assistant" {
			start = "/work"
		}
		home := rosa.do("GET", start, 200)
		has(t, home, "Sign out", "/my_access")
		without(t, home, "People &amp; sign-in", `href="/app/access"`)
		has(t, rosa.do("GET", "/my_access", 200), "rosa@example.com, "+words.Label, "Change your password")
		rosa.do("GET", "/access", 403)
		rosa.do("POST", "/access", 403, "do", "role", "person", id[1], "role", "admin")
	}

	// A program works with a key until it is ended.
	page = alex.do("POST", "/access?tab=keys", 200, "do", "key", "login", "webshop", "role", "sales", "user", "1", "days", "30")
	key := regexp.MustCompile(`bkk_[A-Za-z0-9_-]+`).FindString(page)
	shop := visit()
	shop.bearer = key
	shop.do("GET", "/quotes", 200)
	shop.do("GET", "/access", 403)
	end := person.FindStringSubmatch(page[strings.Index(page, "ac-sure"):])
	alex.do("POST", "/access?tab=keys", 200, "do", "end", "person", end[1])
	shop.do("GET", "/quotes", 401)

	has(t, alex.do("POST", "/access", 200, "do", "stop", "person", id[1]), "Rosa Lind can no longer come in")
	rosa.do("GET", "/me", 303)
	visit().do("POST", "/login", 422, "login", "rosa@example.com", "password", quietWords)
	alex.do("POST", "/login", 303, "do", "leave")
	alex.do("GET", "/access", 303)
}

// The directory of a company adds somebody, a group there decides the role, and
// whoever leaves is out.
func TestDirectoryKeepsPeople(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	inDatabase(&o)
	a, e := bk.Open(o)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	h := a.Handler()
	visit := func() *browser { return &browser{t: t, h: h, cookies: map[string]string{}} }
	join := func(page string) {
		t.Helper()
		m := regexp.MustCompile(`/join\?key=([A-Za-z0-9_-]+)`).FindStringSubmatch(page)
		if m == nil {
			t.Fatal("no link on the page")
		}
		visit().do("POST", "/join", 200, "key", m[1], "password", quietWords)
	}
	alex := visit()
	join(alex.do("POST", "/access", 200, "do", "invite", "user", "1", "login", "alex@example.com", "role", "admin"))
	alex.do("POST", "/login", 303, "login", "alex@example.com", "password", quietWords)
	page := alex.do("POST", "/access/directory", 200, "do", "start", "role", "sales", "old", quietWords)
	key := regexp.MustCompile(`value="(bks_[A-Za-z0-9_-]+)"`).FindStringSubmatch(page)
	if key == nil {
		t.Fatal("no key on the page")
	}
	directory := func(method, path, body string, status int) map[string]any {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost/app/scim/v2/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+key[1])
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		out := map[string]any{}
		json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code != status {
			t.Fatalf("%s %s: %d, wanted %d: %s", method, path, w.Code, status, w.Body)
		}
		return out
	}
	id := directory("POST", "Users", `{"userName":"rosa@example.com","externalId":"r1","displayName":"Rosa Lind","active":true}`, 201)["id"].(string)
	has(t, alex.do("GET", "/access", 200), "Rosa Lind", "Not signed in yet")
	join(alex.do("POST", "/access", 200, "do", "link", "person", id))
	rosa := visit()
	rosa.do("POST", "/login", 303, "login", "rosa@example.com", "password", quietWords)
	rosa.do("GET", "/leads", 200)
	rosa.do("GET", "/postings", 404)

	group := directory("POST", "Groups", `{"displayName":"Finance team","members":[{"value":"`+id+`"}]}`, 201)["id"].(string)
	has(t, alex.do("GET", "/access?tab=directory", 200), "Finance team", "Decides nothing")
	alex.do("POST", "/access/directory", 303, "do", "save", "role", "sales", "role_"+group, "finance", "old", quietWords)
	rosa.do("GET", "/postings", 303)
	rosa.do("POST", "/login", 303, "login", "rosa@example.com", "password", quietWords)
	rosa.do("GET", "/postings", 200)

	directory("PATCH", "Users/"+id, `{"Operations":[{"op":"replace","path":"active","value":false}]}`, 200)
	rosa.do("GET", "/postings", 303)
	rosa.do("POST", "/login", 422, "login", "rosa@example.com", "password", quietWords)
	directory("DELETE", "Users/1", "", 403)
}
