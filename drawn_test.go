package erp_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// The lists without a page of their own open for the administrator and for the
// roles that have them, and stay closed for everybody else.
func TestDrawnLists(t *testing.T) {
	apart(t)
	var app struct {
		Drawn    []string
		Policies map[string]struct{ Pages []string }
	}
	b, e := os.ReadFile("app/app.json")
	if e != nil || json.Unmarshal(b, &app) != nil || len(app.Drawn) == 0 {
		t.Fatal(e)
	}
	names, e := os.ReadFile("app/components/route-name.html")
	if e != nil {
		t.Fatal(e)
	}
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}}}
	roles := slices.Sorted(maps.Keys(app.Policies))
	for i, role := range roles {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: i%5 + 1, Role: role, Secret: role})
	}
	a := open(t, o)
	records := 0
	for _, route := range app.Drawn {
		if !strings.Contains(string(names), `eq . "`+route+`"`) {
			t.Error("no plain name for", route)
		}
		if w := a.as("admin", "/"+route); w.Code != 200 || !strings.Contains(w.Body.String(), "<document-register") && !strings.Contains(w.Body.String(), `class="register`) {
			t.Errorf("%s: %d %.300s", route, w.Code, w.Body.String())
		}
		first := fmt.Sprintf("/%s/1", route)
		has := a.as("admin", first).Code == 200
		if has {
			records++
		}
		for _, role := range roles {
			may := slices.Contains(app.Policies[role].Pages, route)
			w := a.as(role, "/"+route)
			if may != (w.Code == 200) {
				t.Errorf("%s opens %s: %d", role, route, w.Code)
			}
			if w := a.as(role, first); !may && w.Code == 200 || w.Code >= 500 {
				t.Errorf("%s opens %s: %d", role, first, w.Code)
			}
		}
	}
	// People in campaigns are added by hand. The others only come from buttons,
	// so nothing offers an empty form for them.
	for _, route := range app.Drawn {
		w := a.as("admin", "/"+route+"?new=yes")
		if byHand := route == "campaign_members"; w.Code != 200 || strings.Contains(w.Body.String(), `action="/actions/`+route+`"`) != byHand {
			t.Errorf("a form for %s: %d", route, w.Code)
		}
	}
	// Somebody who helps customers starts after a task of somebody else. The form
	// keeps that, although they do not see that task.
	a.token = "admin"
	me := slices.Index(roles, "support")%5 + 1
	first := idIn(t, a.do("POST", "/api/tasks", fmt.Sprintf(`{"tsk_name":"Order the panels","tsk_prj_fk":1,"tsk_usr_owner_fk":%d}`, me%5+1), 200))
	then := idIn(t, a.do("POST", "/api/tasks", fmt.Sprintf(`{"tsk_name":"Call when they are in","tsk_prj_fk":1,"tsk_usr_owner_fk":%d,"tsk_tsk_after_fk":%v}`, me, first), 200))
	if form := a.as("support", fmt.Sprintf("/tasks/%v?tab=edit", then)).Body.String(); !strings.Contains(form, fmt.Sprintf(`<option value="%v" selected>You cannot open this`, first)) || strings.Contains(form, "Order the panels") {
		t.Error("the form loses the task before it")
	}
	// The shop adds a product with the usual account, which it does not see.
	a.token = "store_manager"
	a.do("POST", "/api/products", `{"prd_name":"Lens cloth","prd_code":"LC-1","prd_price":4,"prd_lac_fk":4000}`, 200)
	a.do("POST", "/api/products", `{"prd_name":"Lens case","prd_code":"LC-2","prd_price":4,"prd_lac_fk":4010}`, 422)
	if records == 0 {
		t.Fatal("no record was opened")
	}
}
