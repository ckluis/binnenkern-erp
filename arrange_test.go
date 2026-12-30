package erp_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"html"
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

var (
	arrangePart  = regexp.MustCompile(`<div class="arrpart" data-arrange-part="([^"]*)"`)
	arrangeSpots = regexp.MustCompile(`data-column="([a-z]+)"|<div class="arrpart" data-arrange-part="([^"]*)"|(<section class="arrbar")`)
	pageTags     = regexp.MustCompile(`(?s)<script.*?</script>|<template.*?</template>|<[^>]*>`)
)

// as opens a page for a role, whatever comes of it.
func (a *suite) as(role, path string) *httptest.ResponseRecorder {
	a.t.Helper()
	r := httptest.NewRequest("GET", "http://localhost"+path, nil)
	r.Header.Set("Authorization", "Bearer "+role)
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	return w
}

// placed sends an arrangement or a part of it.
func (a *suite) placed(path string, form url.Values, want int) string {
	a.t.Helper()
	r := httptest.NewRequest("POST", "http://localhost"+path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Accept", "application/json")
	r.Header.Set("Authorization", "Bearer "+a.token)
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	if w.Code != want {
		a.t.Fatalf("%s %v returned %d: %s", path, form, w.Code, w.Body.String())
	}
	return w.Body.String()
}

// wordsOf are the words of a page in alphabetical order, so that two pages with
// the same parts in another order are the same.
func wordsOf(page string) string {
	list := strings.Fields(html.UnescapeString(pageTags.ReplaceAllString(page, " ")))
	slices.Sort(list)
	return strings.Join(list, " ")
}

type placedPart struct {
	Part string          `json:"part"`
	Off  bool            `json:"off,omitempty"`
	Card json.RawMessage `json:"card,omitempty"`
}

// spots reads the columns with their parts from a page in arranging mode.
func spots(page string) map[string][]placedPart {
	out, column := map[string][]placedPart{}, ""
	for _, m := range arrangeSpots.FindAllStringSubmatch(page, -1) {
		switch {
		case m[1] != "":
			column = m[1]
			out[column] = []placedPart{}
		case m[2] != "" && column != "":
			out[column] = append(out[column], placedPart{Part: html.UnescapeString(m[2])})
		}
	}
	return out
}
func versionOf(page string) string {
	return regexp.MustCompile(`(?s)data-arrange-save.*?name="version" value="(\d+)"`).FindStringSubmatch(page)[1]
}

// arrangedText is an arrangement as the page sends it.
func arrangedText(columns map[string][]placedPart) string {
	b, _ := json.Marshal(map[string]any{"columns": columns})
	return string(b)
}

// Every page of a record can be arranged. The parts in another order hold every
// word that they had before, for each role.
func TestEveryPageArranges(t *testing.T) {
	apart(t)
	// The clock stands still, or a page that counts minutes changes on the way.
	still := clock()
	o := bk.Options{Now: func() time.Time { return still }, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	roles := []string{"admin", "sales", "finance", "support", "people"}
	for i, role := range roles {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: i%5 + 1, Role: role, Secret: role})
	}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
		// The pages are the same as with files. What counts here is keeping them.
		roles = roles[:1]
	}
	a := open(t, o)
	pages, _ := filepath.Glob("app/pages/*/[[]id].html")
	var seen, moved atomic.Int64
	handler := a.h
	// Each role is another person with pages of their own, and each page is kept
	// by itself, so they go side by side. One after another took 20 minutes.
	t.Run("roles", func(t *testing.T) {
		for _, role := range roles {
			for part := range 3 {
				t.Run(fmt.Sprint(role, " ", part+1), func(t *testing.T) {
					t.Parallel()
					a := &suite{t, handler, role}
					for i, file := range pages {
						route := filepath.Base(filepath.Dir(file))
						if i%3 != part || strings.HasPrefix(route, "_") || o.DatabaseURL != "" && i%6 != 0 {
							continue
						}
						w := a.as(role, "/api/"+route)
						if w.Code != 200 {
							continue
						}
						list := records(t, a, route)
						for _, x := range list[:min(len(list), 1)] {
							id := 0
							for k, v := range x {
								if len(k) == 6 && strings.HasSuffix(k, "_id") {
									id = int(v.(float64))
								}
							}
							path := fmt.Sprintf("/%s/%d", route, id)
							w := a.as(role, path)
							usual := w.Body.String()
							has, link := strings.Contains(usual, " data-parts") && strings.Contains(usual, " data-part="), strings.Contains(usual, `aria-label="Arrange this page"`)
							if w.Code != 200 || !has && !link {
								continue
							}
							if seen.Add(1); has != link {
								t.Errorf("%s: %s has parts %v and a way to arrange them %v", role, path, has, link)
							}
							page := a.get(path + "?arrange=yes")
							if !strings.Contains(page, `class="arrbar"`) {
								t.Errorf("%s: %s has parts and cannot be arranged", role, path)
								continue
							}
							columns := spots(page)
							all := 0
							for name := range columns {
								all += len(columns[name])
								slices.Reverse(columns[name])
							}
							if all == 0 {
								t.Errorf("%s: %s has no parts", role, path)
								continue
							}
							form := url.Values{"page": {path}, "version": {versionOf(page)}, "placed": {arrangedText(columns)}}
							a.placed("/own-pages", form, 200)
							next := a.get(path)
							if wordsOf(next) != wordsOf(usual) {
								t.Errorf("%s: %s lost or gained words:\n%s\n%s", role, path, wordsOf(usual), wordsOf(next))
							}
							if all > 2 && next == usual {
								t.Errorf("%s: %s did not change", role, path)
							}
							moved.Add(1)
							form = url.Values{"page": {path}, "version": {versionOf(a.get(path + "?arrange=yes"))}, "reset": {"yes"}}
							a.placed("/own-pages", form, 200)
							if got := a.get(path); wordsOf(got) != wordsOf(usual) || strings.Contains(got, "data-arranged") {
								t.Errorf("%s: %s did not come back", role, path)
							}
						}
					}
				})
			}
		}
	})
	t.Log(seen.Load(), "pages,", moved.Load(), "arranged")
	if n := moved.Load(); n < 40 && (o.DatabaseURL == "" || n < 8) {
		t.Error("too few pages with parts:", n)
	}
}

// An administrator arranges the page of an account for the sales team. Whoever
// has a role that does not see what is on a card gets no trace of it.
func TestPagesOfARole(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	for i, role := range []string{"admin", "sales", "support", "finance"} {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: i + 1, Role: role, Secret: role})
	}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	a := open(t, o)
	const path = "/accounts/1"
	order := func(page string, want ...string) {
		t.Helper()
		at := 0
		for _, x := range want {
			i := strings.Index(page[at:], `data-part="`+x+`"`)
			if i < 0 {
				t.Fatalf("%s: %q is not in its place", a.token, x)
			}
			at += i + 1
		}
	}
	a.token = "admin"
	card := func(text string) json.RawMessage { return json.RawMessage(text) }
	form := url.Values{"page": {path}, "role": {"*"}, "version": {"0"}, "placed": {arrangedText(map[string][]placedPart{
		"main": {{Part: "card:unpaid", Card: card(`{"kind":"list","on":"invoices","link":"inv_acc_fk"}`)}, {Part: "opportunities"}, {Part: "details"}, {Part: "contacts", Off: true}},
		"side": {{Part: "card:margin", Card: card(`{"kind":"report","report":"margin_products","name":"Quiet margin"}`)}, {Part: "card:note", Card: card(`{"kind":"text","name":"Before you call","text":"Ask for the *depot*."}`)}, {Part: "discussion"}, {Part: "files"}},
	})}}
	a.placed("/own-pages", form, 200)
	page := a.get(path)
	order(page, "opportunities", "details", "discussion", "files")
	if strings.Contains(page, `data-part="contacts"`) || !strings.Contains(page, "Before you call") {
		t.Error("the page of everybody has the wrong parts")
	}
	for _, role := range []string{"sales", "support", "finance"} {
		a.token = role
		page, usual := a.get(path), a.as(role, path+"?arrange=yes").Body.String()
		if !strings.Contains(page, "Before you call") || !strings.Contains(page, " data-arranged") {
			t.Errorf("%s does not get the page", role)
		}
		sees := a.as(role, "/api/own-reports?report=margin_products").Code == 200
		if got := strings.Contains(page, "report=margin_products"); got != sees {
			t.Errorf("%s: the report is on the page %v, and they see it %v", role, got, sees)
		}
		if !sees && (strings.Contains(usual, "margin_products") || strings.Contains(usual, "Quiet margin")) {
			t.Errorf("%s reads about a report they do not see", role)
		}
		form.Set("role", role)
		a.placed("/own-pages", form, 403)
	}
}

// Deleting what is known of an applicant takes them off cards and dashboards.
func TestForgottenPersonLeavesArrangedPages(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	o.File = filepath.Join(t.TempDir(), "state.json")
	o.Identities = []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	a := open(t, o)
	a.token = "admin"
	var who map[string]any
	for _, x := range records(t, a, "applicants") {
		if x["cnd_name"] == "Omar Haddad" {
			who = x
			break
		}
	}
	name := fmt.Sprint(who["cnd_name"])
	card, _ := json.Marshal(map[string]string{"kind": "text", "name": "About " + name, "text": "Ring " + name + " today"})
	list, _ := json.Marshal(map[string]string{"kind": "list", "on": "contacts", "query": url.Values{"q": {name}}.Encode()})
	a.placed("/own-pages", url.Values{"page": {"/home"}, "version": {"0"}, "placed": {arrangedText(map[string][]placedPart{"side": {{Part: "card:a", Card: card}, {Part: "card:b", Card: list}}})}}, 200)
	a.placed("/own-boards", url.Values{"name": {"For " + name}}, 200)
	a.placed("/own-boards/1", url.Values{"text": {"yes"}, "said": {"Ask " + name}}, 200)
	a.placed("/own-boards/1", url.Values{"query": {url.Values{"on": {"contacts"}, "where": {"con_name:has:" + name}}.Encode()}, "title": {"Letters to " + name}}, 200)
	if page := a.get("/home") + a.get("/dashboards?board=1"); strings.Count(page, name) < 4 {
		t.Fatal("the cards are not there")
	}
	// What was there before counts too: a card that went away, an old name, and a
	// name inside the address of a list.
	where, _ := json.Marshal(map[string]string{"kind": "list", "on": "contacts", "query": url.Values{"where": {"con_name:has:" + name}}.Encode()})
	a.placed("/own-boards", url.Values{"name": {"Only a list"}}, 200)
	a.placed("/own-boards/2", url.Values{"card": {string(where)}}, 200)
	key := regexp.MustCompile(`name="tile" value="0"><input type="hidden" name="report" value="([^"]+)"`).FindStringSubmatch(a.get("/dashboards?board=1&edit=yes"))[1]
	a.placed("/own-boards/1", url.Values{"tile": {"0"}, "report": {key}, "drop": {"yes"}}, 200)
	a.placed("/own-boards", url.Values{"name": {"Later " + name}}, 200)
	a.placed("/own-boards/3", url.Values{"name": {"Hiring"}}, 200)
	// The history keeps only the start of a long text, and a text can have an
	// address in it.
	long := strings.Repeat("Look at the list before you call. ", 20) + "Then ring " + name
	a.placed("/own-boards", url.Values{"name": {"Long texts"}}, 200)
	a.placed("/own-boards/4", url.Values{"text": {"yes"}, "said": {long}}, 200)
	key = regexp.MustCompile(`name="tile" value="0"><input type="hidden" name="report" value="([^"]+)"`).FindStringSubmatch(a.get("/dashboards?board=4&edit=yes"))[1]
	a.placed("/own-boards/4", url.Values{"tile": {"0"}, "report": {key}, "drop": {"yes"}}, 200)
	a.placed("/own-boards/4", url.Values{"text": {"yes"}, "said": {"See [them](/contacts?q=Omar+Haddad) or /contacts?q=Omar%20Haddad&where=con_name%3Ahas%3Aa%26b today"}}, 200)
	a.placed("/own-boards", url.Values{"name": {strings.Repeat("a", 65) + " " + name}}, 200)
	a.placed("/own-boards/5", url.Values{"name": {"Short"}}, 200)
	id := fmt.Sprint(int(who["cnd_id"].(float64)))
	a.perform("turn_down_applicant", "applicants", id, `,"cnd_reason":"Pay does not fit"`, 200)
	a.perform("forget_applicant", "applicants", id, "", 200)
	for _, path := range []string{"/home", "/dashboards?board=1", "/dashboards?board=4", "/api/page_layouts", "/api/dashboards"} {
		page := a.as("admin", path).Body.String()
		if strings.Contains(page, "Haddad") {
			t.Errorf("%s still has %s", path, name)
		}
	}
	if page := html.UnescapeString(a.get("/dashboards?board=4")); !strings.Contains(page, "&where=con_name%3Ahas%3Aa%26b") {
		t.Error("the rest of the address changed")
	}
	if o.DatabaseURL == "" {
		if text, e := os.ReadFile(o.File); e != nil || strings.Contains(string(text), "Haddad") {
			t.Error("the file still has the name", e)
		}
		return
	}
	db, e := sql.Open("pgx", o.DatabaseURL)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	for _, table := range []string{"record_changes", "history", "commits"} {
		var at string
		if e := db.QueryRow("SELECT quote_ident(schemaname)||'.'||quote_ident(tablename) FROM pg_tables WHERE tablename=$1", table).Scan(&at); e != nil {
			t.Fatal(table, e)
		}
		var n int
		if e := db.QueryRow("SELECT count(*) FROM " + at + " AS x WHERE x::text ILIKE '%haddad%'").Scan(&n); e != nil || n > 0 {
			t.Errorf("%s still has the name %d times: %v", table, n, e)
		}
	}
}
