package erp_test

import (
	"fmt"
	"os"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Workload puts the hours of open tasks next to the hours each person has left
// after holidays, leave and shifts.
func TestWorkload(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	for _, x := range []struct {
		name, role string
		user       int
	}{{"admin", "admin", 1}, {"plan", "project_manager", 2}, {"crew", "team", 3}, {"desk", "support", 5}} {
		o.Identities = append(o.Identities, bk.Identity{Login: x.name, User: x.user, Role: x.role, Secret: x.name})
	}
	a := open(t, o)
	week := func(who float64, n int) map[string]any {
		t.Helper()
		for _, x := range a.one("/api/load/people")["people"].([]any) {
			if x := x.(map[string]any); x["user"] == who {
				return x["weeks"].([]any)[n].(map[string]any)
			}
		}
		t.Fatal("no plan for", who)
		return nil
	}

	// The week after Christmas has a holiday on Friday, and Alex is away.
	a.token = "plan"
	if x := week(1, 1); x["room"] != 0.0 || x["away"] != 4.0 {
		t.Fatal(x)
	}
	if x := week(2, 2); x["room"] != 40.0 || x["hours"] != 0.0 {
		t.Fatal(x)
	}
	a.do("POST", "/api/tasks", `{"tsk_name":"Write the manual","tsk_prj_fk":1,"tsk_tem_fk":2,"tsk_usr_owner_fk":2,"tsk_start":"2027-01-04","tsk_dueDate":"2027-01-08","tsk_estimate":46}`, 200)
	if x := week(2, 2); x["hours"] != 46.0 || x["over"] != 6.0 {
		t.Fatal(x)
	}
	has(t, a.get("/workload"), "Alex Morgan", "Sam Rivera", "46 of 40 h", "6 h too much", "Write the manual", "h in shifts", "without planned hours")
	without(t, a.get("/workload?team=2"), "Priya Nair")

	// Nobody has taken it, so it waits below the names.
	id := a.last("tasks", "tsk")
	a.do("PATCH", fmt.Sprint("/api/tasks/", id), `{"tsk_version":1,"tsk_usr_owner_fk":null}`, 200)
	if x := week(2, 2); x["hours"] != 0.0 {
		t.Fatal(x)
	}
	has(t, a.get("/workload?team=2"), "Nobody yet", "Write the manual")

	// Sam leads the installers. Priya sees only Priya.
	a.token = "crew"
	page := a.get("/workload")
	has(t, page, "Sam Rivera", "Maya Chen", "You see yourself, the people you manage and the teams you lead.")
	without(t, page, "Priya Nair")
	a.token = "desk"
	page = a.get("/workload")
	has(t, page, "Priya Nair")
	without(t, page, "Sam Rivera", "Maya Chen")
}
