package erp_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A machine is full, so somebody puts an operation on another day and another
// workstation. The rest of the plan goes around it.
func TestWorkIsMovedByHand(t *testing.T) {
	apart(t)
	a := easy(t)
	today := clock().UTC()
	day := func(n int) string { return today.AddDate(0, 0, n).Format(time.DateOnly) }
	saw := a.added("workstations", `{"wks_name":"Saw","wks_rate":40,"wks_overhead":10}`, "wks_id")
	laser := a.added("workstations", `{"wks_name":"Laser","wks_rate":60,"wks_overhead":25}`, "wks_id")
	old := a.added("workstations", `{"wks_name":"Old press","wks_active":false}`, "wks_id")
	kit := a.added("products", `{"prd_name":"Frame","prd_code":"FRM-1","prd_price":90,"prd_stocked":true}`, "prd_id")
	bom := a.added("boms", fmt.Sprintf(`{"bom_prd_made_fk":%d,"bom_lines":[{"bml_prd_fk":6,"bml_quantity":1}],"bom_operations":[{"bmo_name":"Cut","bmo_wks_fk":%d,"bmo_minutes":60},{"bmo_name":"Fold","bmo_wks_fk":%d,"bmo_minutes":60}]}`, kit, saw, saw), "bom_id")
	a.perform("activate_bom", "boms", fmt.Sprint(bom), "", 200)
	order := func(due int) (string, []string) {
		a.perform("make_product", "products", fmt.Sprint(kit), fmt.Sprintf(`,"wor_quantity":4,"wor_start":%q,"wor_due":%q`, day(0), day(due)), 200)
		work, steps := a.newest("works", "wor_id"), []string{}
		for _, x := range a.lines("works", a.last("works", "wor"), "work_operations") {
			steps = append(steps, fmt.Sprint(x["wop_id"]))
		}
		return work, steps
	}
	type spot struct {
		ID                     int
		Station                int
		From, Until, Day, Date string
		Kept                   bool
	}
	plan := func(step string) spot {
		t.Helper()
		var out struct{ Jobs []struct{ Steps []spot } }
		a.read("/api/capacity/workshop", &out)
		for _, job := range out.Jobs {
			for _, x := range job.Steps {
				if fmt.Sprint(x.ID) == step {
					return x
				}
			}
		}
		t.Fatalf("operation %s is not in the plan", step)
		return spot{}
	}
	first, one := order(5)
	second, two := order(9)
	a.perform("release_work", "works", second, "", 200)
	if plan(two[0]).From < plan(one[1]).Until {
		t.Fatal("the order that is due first does not go first")
	}

	// The second order goes first today, and the first one waits.
	a.perform("move_work", "works", second, `,"wmv_wop_fk":`+two[0]+`,"wmv_day":"`+day(0)+`","wmv_note":"The customer waits"`, 200)
	if x := plan(two[0]); !x.Kept || x.Date != day(0) || plan(one[0]).From < x.Until {
		t.Fatal(x, plan(one[0]))
	}
	a.says("work_operations/"+two[0], "wop_day", day(0), "wop_wks_fk", saw, "wop_rate", 40, "wop_overhead", 10)
	has(t, a.get("/works/"+second), "moved by hand", "The customer waits", "Let the plan choose the day again")
	has(t, a.get("/capacity"), "by hand", `data-lane="`+day(1)+`"`, `data-also="id=`+second, "Drag an operation")

	// Folding goes to the laser, which costs more, and waits for the cutting.
	a.perform("move_work", "works", second, fmt.Sprintf(`,"wmv_wop_fk":%s,"wmv_wks_fk":%d,"wmv_day":%q`, two[1], laser, day(0)), 200)
	if x := plan(two[1]); x.Station != laser || x.From < plan(two[0]).Until {
		t.Fatal(x)
	}
	a.says("works/"+second, "wor_planned_work", 4*40+4*60, "wor_planned_overhead", 4*10+4*25)
	a.says("work_moves/"+a.newest("work_moves", "wmv_id"), "wmv_wks_before_fk", saw, "wmv_wks_fk", laser)

	// Another day alone keeps what an hour costs, also when the laser has become
	// more expensive.
	x := a.one(fmt.Sprintf("/api/workstations/%d", laser))
	a.do("PATCH", fmt.Sprintf("/api/workstations/%d", laser), fmt.Sprintf(`{"wks_version":%v,"wks_rate":99,"wks_overhead":33}`, x["wks_version"]), 200)
	a.perform("move_work", "works", second, `,"wmv_wop_fk":`+two[1]+`,"wmv_day":"`+day(1)+`"`, 200)
	a.says("work_operations/"+two[1], "wop_day", day(1), "wop_rate", 60, "wop_overhead", 25)

	// Without a day the plan chooses again.
	a.perform("move_work", "works", second, `,"wmv_wop_fk":`+two[0], 200)
	if plan(two[0]).From < plan(one[1]).Until {
		t.Fatal("the plan did not choose the day again")
	}

	// Nothing moves to a station that is not in use, from another order, or
	// while somebody works on it.
	a.perform("move_work", "works", second, fmt.Sprintf(`,"wmv_wop_fk":%s,"wmv_wks_fk":%d`, two[0], old), 422)
	a.perform("move_work", "works", second, `,"wmv_wop_fk":`+one[0], 422)
	a.perform("start_work", "works", second, `,"wtm_wop_fk":`+two[0], 200)
	a.perform("move_work", "works", second, `,"wmv_wop_fk":`+two[0], 422)

	// The workshop sees the plan and does not change it.
	a.token = "operator"
	page := a.get("/works/" + first)
	has(t, page, "stepplan")
	lacks(t, page, "move_step-")
	a.do("POST", "/api/actions/move_work", `{"id":`+first+`,"version":1,"wmv_wop_fk":`+one[0]+`}`, 403)
	if strings.Contains(a.do("GET", "/api/work_moves", "", 200), "wmv_rate") {
		t.Fatal("the workshop sees what an hour costs")
	}
}
