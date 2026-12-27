package erp_test

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// An arrangement of an administrator shows on the page of a record as well.
func TestLaidOutRecords(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "seller", User: 1, Role: "sales", Secret: "sales"}}}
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
	var forms struct {
		Resources []struct{ Route string }
	}
	if e := json.Unmarshal([]byte(a.get("/api/layouts")), &forms); e != nil {
		t.Fatal(e)
	}
	term := regexp.MustCompile(`(?s)<dt[^>]*>([^<]*</dt>.*?)</dd>`)
	// The figures at the top stay, whatever the order below.
	figures := regexp.MustCompile(`(?s)<dl class="figures.*?</dl>|<tfoot.*?</tfoot>`)
	most := 2
	if o.DatabaseURL != "" {
		// The pages are the same there, and take longer.
		most = 1
	}
	for _, x := range forms.Resources {
		if most == 1 && !slices.Contains([]string{"accounts", "orders", "issues"}, x.Route) {
			continue
		}
		var form struct {
			Parts []struct {
				Fields []struct {
					Field string
				}
			}
		}
		if e := json.Unmarshal([]byte(a.get("/api/layouts?resource="+x.Route)), &form); e != nil {
			t.Fatal(e)
		}
		var names []string
		for _, part := range form.Parts {
			for _, f := range part.Fields {
				names = append(names, f.Field)
			}
		}
		slices.Reverse(names)
		half, _ := json.Marshal(names[:len(names)/2])
		rest, _ := json.Marshal(names[len(names)/2:])
		before := map[any]string{}
		list := records(t, a, x.Route)
		list = list[:min(len(list), most)]
		id := func(row map[string]any) any {
			for k, v := range row {
				if strings.HasSuffix(k, "_id") && strings.Count(k, "_") == 1 {
					return v
				}
			}
			t.Fatal("no id")
			return nil
		}
		for _, row := range list {
			before[id(row)] = a.get(fmt.Sprintf("/app/%s/%v", x.Route, id(row)))
			lacks(t, before[id(row)], "Our first part")
		}
		a.do("POST", "/api/layouts", fmt.Sprintf(`{"op":"save","resource":%q,"layout":{"parts":[{"name":"Our first part","fields":%s},{"name":"Our second part","fields":%s}]}}`, x.Route, half, rest), 200)
		for _, row := range list {
			page := a.get(fmt.Sprintf("/app/%s/%v", x.Route, id(row)))
			// A heading without anything below it stays away.
			if strings.Count(page, "Our first part")+strings.Count(page, "Our second part") == 0 {
				t.Errorf("%s/%v does not follow the arrangement: %q", x.Route, id(row), term.FindAllString(page, -1))
			}
			twice := map[string]int{}
			for _, m := range term.FindAllStringSubmatch(figures.ReplaceAllString(page, ""), -1) {
				twice[m[1]]++
			}
			for name, n := range twice {
				if n > max(1, strings.Count(before[id(row)], ">"+name)) {
					t.Errorf("%s/%v shows %s %d times", x.Route, id(row), name, n)
				}
			}
		}
		if x.Route == "accounts" {
			a.token = "sales"
			has(t, a.get("/app/accounts/1"), "Our first part")
			a.token = "admin"
		}
		a.do("POST", "/api/layouts", fmt.Sprintf(`{"op":"reset","resource":%q}`, x.Route), 200)
		for _, row := range list[:min(len(list), 1)] {
			if page := a.get(fmt.Sprintf("/app/%s/%v", x.Route, id(row))); strings.Contains(page, "Our first part") {
				t.Errorf("%s/%v still follows the arrangement", x.Route, id(row))
			}
		}
	}
}
