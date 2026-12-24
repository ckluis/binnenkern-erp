package erp_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// TestReports opens every ready report and dashboard as every role, and checks
// the figures on how long work takes against the example data.
func TestReports(t *testing.T) {
	apart(t)
	o := bk.Options{Dir: "app", File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB"), HoldSchedules: true, Now: clock}
	roles := []string{"admin", "finance", "buyer", "sales", "team", "project_manager", "support", "production", "quality", "people", "store_manager", "fulfillment", "cashier", "operator"}
	for i, role := range roles {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: i%5 + 1, Role: role, Secret: role})
	}
	if o.DatabaseURL != "" {
		first := o
		first.InitDatabase = true
		x, e := bk.Open(first)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
	}
	a := open(t, o)
	list := func() (out []map[string]any) {
		var x struct{ Reports []map[string]any }
		if e := json.Unmarshal([]byte(a.get("/api/own-reports")), &x); e != nil {
			t.Fatal(e)
		}
		return x.Reports
	}
	for _, role := range roles[:len(roles)-2] {
		a.token = role
		reports := list()
		if len(reports) < 4 {
			t.Errorf("%s has %d reports", role, len(reports))
		}
		for _, x := range reports {
			page := a.get(fmt.Sprintf("/reports?report=%v", x["report"]))
			has(t, page, "<h1>"+x["name"].(string)+"</h1>", "Save a copy")
			without(t, page, "no value", "style=")
		}
		page := a.get("/dashboards")
		has(t, page, `class="tile"`, "Make my own")
		without(t, page, "no value", "what you cannot see")
	}
	for _, role := range roles[len(roles)-2:] {
		a.token = role
		a.do("GET", "/reports", "", 404)
		a.do("GET", "/api/own-reports?on=tasks", "", 404)
	}

	a.token = "team"
	x := a.get("/api/own-reports?report=cycle_teams")
	var got struct {
		Rows []struct {
			Label  string
			Values []struct{ Text string }
		}
	}
	if e := json.Unmarshal([]byte(x), &got); e != nil {
		t.Fatal(e)
	}
	var said []string
	for _, row := range got.Rows {
		said = append(said, fmt.Sprint(row.Label, row.Values))
	}
	if text := strings.Join(said, " "); text != "Product[{4} {11} {19}] Installation[{1} {2} {5}]" {
		t.Error(text)
	}
	// What a team does not see is not in what it can ask.
	without(t, a.get("/reports?on=tasks"), "tsk_amount", "Leadership")
	a.do("GET", "/api/own-reports?on=time&sum=tim_cost:sum", "", 422)
	has(t, a.get("/reports?report=hours_project"), "Hours by project")

	// A task tells by itself when somebody asked for it.
	a.token = "admin"
	task := a.do("POST", "/api/tasks", `{"tsk_name":"Label the racks","tsk_tem_fk":2}`, 200)
	has(t, task, `"tsk_added":"`+clock().Format("2006-01-02")+`"`)
}
