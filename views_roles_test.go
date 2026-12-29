package erp_test

import (
	"encoding/csv"
	"encoding/json"
	"html"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

var toView = regexp.MustCompile(`href="(/[^"]*[?&](?:amp;)?scope=[^"]*)"`)

// Each view of a list has the same records for every role that has the view,
// apart from records that a role does not see at all. A view whose rule uses a
// hidden field is not there for that role: no tab, no link, and no records.
func TestViewsHaveTheRightRecordsForEachRole(t *testing.T) {
	apart(t)
	var app struct {
		Policies     map[string]json.RawMessage
		Views        map[string]map[string][]struct{ Field string }
		Presentation map[string]json.RawMessage
	}
	b, e := os.ReadFile("app/app.json")
	if e != nil || json.Unmarshal(b, &app) != nil {
		t.Fatal(e)
	}
	rights, e := os.ReadFile("app/rights.txt")
	if e != nil {
		t.Fatal(e)
	}
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}}}
	roles := slices.Sorted(maps.Keys(app.Policies))
	if o.DatabaseURL != "" {
		// Every list stays in the database, however short.
		o.KeepRows = -1
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	for i, role := range roles {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: i%5 + 1, Role: role, Secret: role})
	}
	a := open(t, o)
	numbers := func(t *testing.T, role, route, scope string) (map[string]bool, int) {
		path := "/export/" + route
		if scope != "" {
			path += "?scope=" + scope
		}
		w := a.as(role, path)
		if w.Code != 200 {
			return nil, w.Code
		}
		rows, e := csv.NewReader(strings.NewReader(strings.TrimPrefix(w.Body.String(), "\ufeff"))).ReadAll()
		if e != nil {
			t.Fatal(path, e)
		}
		out := map[string]bool{}
		for _, x := range rows[1:] {
			out[x[0]] = true
		}
		return out, 200
	}
	type view struct{ route, scope string }
	right := map[view]map[string]bool{}
	for _, route := range slices.Sorted(maps.Keys(app.Presentation)) {
		for _, scope := range slices.Sorted(maps.Keys(app.Views[route])) {
			if x, code := numbers(t, "admin", route, scope); code == 200 {
				right[view{route, scope}] = x
			} else if code != 404 {
				// The lines of documents have no list of their own.
				t.Error("no view", scope, "in", route, code)
			}
		}
	}
	var compared, without, links atomic.Int64
	// Nothing is changed here, so the roles go side by side.
	t.Run("roles", func(t *testing.T) {
		for _, role := range roles {
			t.Run(role, func(t *testing.T) {
				t.Parallel()
				for _, route := range slices.Sorted(maps.Keys(app.Presentation)) {
					sees, code := numbers(t, role, route, "")
					if code != 200 {
						continue
					}
					for _, scope := range slices.Sorted(maps.Keys(app.Views[route])) {
						x, ok := right[view{route, scope}]
						if !ok {
							continue
						}
						hidden := slices.ContainsFunc(app.Views[route][scope], func(rule struct{ Field string }) bool {
							return strings.Contains(string(rights), "\nrole "+role+" never sees "+rule.Field+"\n")
						})
						got, code := numbers(t, role, route, scope)
						if hidden {
							if without.Add(1); code != 422 {
								t.Errorf("%s has %s in %s, with %d records", role, scope, route, len(got))
							}
							continue
						}
						want := maps.Clone(x)
						maps.DeleteFunc(want, func(n string, _ bool) bool { return !sees[n] })
						if compared.Add(1); code != 200 || !maps.Equal(got, want) {
							t.Errorf("%s, %s in %s: %d with %d records, and not %d", role, scope, route, code, len(got), len(want))
						}
					}
				}
				// The links are the same with a database, and take most of the time.
				if o.DatabaseURL != "" {
					return
				}
				// No list page of this role leads to a view that it has not got.
				pages, _ := filepath.Glob("app/pages/*.html")
				more, _ := filepath.Glob("app/pages/*/index.html")
				tried := map[string]bool{}
				for _, file := range slices.Concat(pages, more) {
					page := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(file, "app/pages/"), "/index.html"), ".html")
					w := a.as(role, "/"+page)
					if w.Code != 200 {
						continue
					}
					for _, m := range toView.FindAllStringSubmatch(w.Body.String(), -1) {
						u, e := url.Parse(html.UnescapeString(m[1]))
						if e != nil {
							t.Fatal(m[1], e)
						}
						to := u.Path + "?scope=" + url.QueryEscape(u.Query().Get("scope"))
						if u.Query().Get("scope") == "" || tried[to] {
							continue
						}
						tried[to] = true
						links.Add(1)
						if w := a.as(role, to); w.Code == 422 {
							t.Errorf("%s: /%s leads to %s, which this role has not got", role, page, to)
						}
					}
				}
			})
		}
	})
	t.Log(compared.Load(), "views compared,", without.Load(), "left out,", links.Load(), "links followed")
	if compared.Load() < 6000 || without.Load() < 300 || links.Load() < 2000 && o.DatabaseURL == "" {
		t.Error("too few")
	}
}
