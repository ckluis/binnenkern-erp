package erp_test

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
		x, e := prepared(t, first)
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

	// Somebody saves a report, puts it on a dashboard and shares both.
	a.do("POST", "/own-reports", "name=Urgent+work&query=on%3Dtasks%26scope%3Dopen%26by%3Dtsk_usr_owner_fk%26where%3Dtsk_priority%3Aeq%3AHigh", 303)
	has(t, a.get("/reports?report=1"), "<h1>Urgent work</h1>", "Add to dashboard", "Share this report")
	a.do("POST", "/own-boards", "name=My+week", 303)
	a.do("POST", "/own-boards/1", "add=1", 303)
	a.do("POST", "/own-boards/1", "add=cycle_time", 303)
	has(t, a.get("/dashboards?board=1&edit=yes"), "Urgent work", "Wider", "Share this dashboard")
	a.token = "support"
	has(t, a.get("/reports?report=1"), "This report is not here")
	a.token = "team"
	a.do("POST", "/own-boards/1", "shared=support", 303)
	a.token = "support"
	page := a.get("/dashboards?board=1")
	has(t, page, "My week", "Days from start to finish")
	without(t, page, "Arrange")

	// A task tells by itself when somebody asked for it.
	a.token = "admin"
	task := a.do("POST", "/api/tasks", `{"tsk_name":"Label the racks","tsk_tem_fk":2}`, 200)
	has(t, task, `"tsk_added":"`+clock().Format("2006-01-02")+`"`)
}

// TestReportsByEmail works a margin out, and sends a dashboard to two roles that
// see something else in it.
func TestReportsByEmail(t *testing.T) {
	apart(t)
	box := t.TempDir()
	o := bk.Options{Dir: "app", File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB"), HoldSchedules: true, Now: clock, Mailer: &bk.Mailer{Folder: box, From: "erp@example.com"}}
	for i, role := range []string{"admin", "finance", "sales", "support"} {
		o.Identities = append(o.Identities, bk.Identity{Login: role + "@example.com", User: i + 1, Role: role, Secret: role})
	}
	if o.DatabaseURL != "" {
		first := o
		first.InitDatabase, first.Mailer = true, nil
		x, e := prepared(t, first)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
	}
	a := open(t, o)
	const goods = `on=invoice_lines&scope=sold&where=ivl_stocked:eq:true&sum=ivl_home:sum&sum=ivl_cost:sum&sum=%3D(%5Bivl_home:sum%5D-%5Bivl_cost:sum%5D)/%5Bivl_home:sum%5D%7C%25%7CMargin`
	a.token = "finance"
	var got struct {
		Total struct{ Values []struct{ Number float64 } }
	}
	if e := json.Unmarshal([]byte(a.get("/api/own-reports?"+goods)), &got); e != nil {
		t.Fatal(e)
	}
	v := got.Total.Values
	if want := (v[0].Number - v[1].Number) / v[0].Number * 100; v[0].Number == 0 || v[2].Number-want > 1e-5 || want-v[2].Number > 1e-5 {
		t.Error(v, want)
	}
	has(t, a.get("/reports?report=margin_products"), "Margin by product", "calculated", "Send this report by email")
	has(t, a.get("/reports?on=orders&calcText=%5BNothing%5D&calcName=x"), "There is no number called Nothing here")
	a.token = "sales"
	a.do("GET", "/api/own-reports?"+goods, "", 422)

	a.token = "admin"
	a.do("POST", "/own-sends", "board=money&every=workday&at=07:00&to=role:finance&to=role:sales", 303)
	a.token = "sales"
	page := a.get("/reports")
	has(t, page, "Every working day at 07:00", "Stop for me")
	without(t, page, "Send me one now", "@example.com")
	for i, role := range []string{"finance", "sales"} {
		a.token = role
		a.do("POST", "/own-sends", "board=overview&every=month&monthday=1&at=08:00&to="+fmt.Sprint(i+2), 303)
		a.do("POST", "/own-sends/"+fmt.Sprint(i+2), "now=yes", 303)
	}
	var files []string
	for range 100 {
		if files, _ = filepath.Glob(filepath.Join(box, "*.eml")); len(files) == 2 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	letters := map[string]string{}
	for _, name := range files {
		b, e := os.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		for _, role := range []string{"finance", "sales"} {
			if strings.Contains(string(b), role+"@example.com") {
				letters[role] = string(b)
			}
		}
	}
	has(t, letters["finance"], "Overview", "Invoiced per month", "Unpaid by customer")
	has(t, letters["sales"], "Overview", "Open deals by stage")
	without(t, letters["sales"], "Invoiced per month", "Unpaid by customer")

	// A dashboard with a number of its own and a record goes out the same way.
	a.token = "finance"
	a.do("POST", "/own-boards", "name=Closing", 303)
	a.do("POST", "/own-boards/1", url.Values{"query": {"on=invoices&scope=issued&sum=inv_net_home:sum&dated=inv_issued&period=thisYear&chart=number"}, "title": {"Income so far"}}.Encode(), 303)
	a.do("POST", "/own-boards/1", "record=INV-1", 303)
	board := a.get("/dashboards?board=1&edit=yes")
	has(t, board, "Income so far", "INV-1", "Change what it counts", "As the dashboard", `name="fields" value="inv_status" checked`)
	without(t, board, "no value")
	a.do("POST", "/own-sends", "board=1&every=month&monthday=1&at=08:00&to=2", 303)
	a.do("POST", "/own-sends/4", "now=yes", 303)
	letter := ""
	for range 100 {
		if files, _ = filepath.Glob(filepath.Join(box, "*.eml")); len(files) == 3 {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	for _, name := range files {
		if b, _ := os.ReadFile(name); strings.Contains(string(b), "Closing") {
			letter = string(b)
		}
	}
	has(t, letter, "Income so far", "INV-1")
	// The page for numbers and charts asks first what to count.
	has(t, a.get("/reports?board=1&chart=number"), "What do you want to count?", "Only Closing shows it.", "on=invoices")
	build := a.get("/reports?board=1&on=invoices&chart=number")
	has(t, build, "Put it on the dashboard", "For Closing only", "board=1&amp;")
	without(t, build, "no value", "Save a copy")
}
