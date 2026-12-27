package erp_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// workAgrees checks that work in progress in the ledger is what the open work
// orders have cost so far, and that stock is right in every place.
func (a *suite) workAgrees() {
	a.t.Helper()
	open := 0.0
	for _, x := range a.rows("works") {
		n := x["wor_wip"].(float64)
		if n != 0 && x["wor_status"] == "Finished" {
			a.t.Fatalf("finished work order %v still holds %v", x["wor_id"], n)
		}
		open += n
	}
	if got := a.account(1250); math.Abs(got-open) > .001 {
		a.t.Fatalf("work in progress is %.2f and the ledger says %.2f", open, got)
	}
	kept, lines := 0.0, 0.0
	for _, x := range a.rows("work_materials") {
		kept += x["wom_reserved"].(float64)
		if x["wom_reserved"].(float64) > x["wom_remaining"].(float64) {
			a.t.Fatalf("material %v reserves more than it needs", x["wom_id"])
		}
	}
	for _, x := range a.rows("bins") {
		lines += x["bin_reserved"].(float64)
	}
	for _, x := range a.rows("order_lines") {
		lines -= x["sol_reserved"].(float64)
	}
	if math.Abs(kept-lines) > .001 {
		a.t.Fatalf("work orders hold %v and the warehouses %v", kept, lines)
	}
	a.stockAgrees()
}

// A product is made from its bill of materials, and every cost arrives in the
// stock and in the ledger.
func TestManufacturing(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "foreman", User: 4, Role: "production", Secret: "make"},
		{Login: "bench", User: 3, Role: "operator", Secret: "shop"},
		{Login: "other", User: 2, Role: "operator", Secret: "other"},
		{Login: "buyer", User: 2, Role: "buyer", Secret: "buyer"},
		{Login: "ops", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "controller", User: 1, Role: "finance", Secret: "finance"},
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
	}
	a := open(t, o)
	as := func(who string) { a.token = who }
	today := clock().UTC().Format(time.DateOnly)
	is := func(path string, pairs ...any) {
		t.Helper()
		before := a.token
		a.token = "admin"
		x := a.one("/api/" + path)
		a.token = before
		for i := 0; i < len(pairs); i += 2 {
			if fmt.Sprint(x[pairs[i].(string)]) != fmt.Sprint(pairs[i+1]) {
				t.Fatalf("%s of %s is %v, wanted %v", pairs[i], path, x[pairs[i].(string)], pairs[i+1])
			}
		}
	}
	agrees := func() {
		t.Helper()
		before := a.token
		a.token = "admin"
		a.workAgrees()
		a.token = before
	}
	line := func(route, link, name, want string, id int) string {
		t.Helper()
		for _, x := range a.rows(route) {
			if x[link] == float64(id) && fmt.Sprint(x[name]) == want {
				return fmt.Sprint(x[route2id[route]])
			}
		}
		t.Fatalf("no %s in %s of %d", want, route, id)
		return ""
	}
	agrees()

	// The kit contains a box that is made here too, so its parts are two levels down.
	as("make")
	tree := a.one("/api/structures/materials?id=1&quantity=10")
	if tree["levels"] != 2.0 || len(tree["rows"].([]any)) != 9 {
		t.Fatal(tree)
	}
	has(t, a.get("/boms/1?quantity=10"), "Everything that goes in", "Sheet steel 2 mm", "New version")
	has(t, a.get("/boms/3"), "Used in", "Cold room monitoring kit")

	// A new version is a draft until somebody activates it.
	a.perform("revise_bom", "boms", "3", "", 200)
	is("boms/6", "bom_number", 3, "bom_status", "Draft")
	is("products/12", "prd_bom_usual_fk", 3)
	a.do("POST", "/api/boms", `{"bom_name":"Loop","bom_prd_made_fk":14,"bom_lines":[{"bml_prd_fk":14,"bml_quantity":1}]}`, 422)
	has(t, a.do("POST", "/api/boms", `{"bom_name":"Loop","bom_prd_made_fk":14,"bom_lines":[{"bml_prd_fk":11,"bml_quantity":1}]}`, 422), "cannot be a part here")
	a.perform("activate_bom", "boms", "6", "", 200)
	is("boms/3", "bom_status", "Retired")
	is("products/12", "prd_bom_usual_fk", 6)
	a.do("PATCH", "/api/boms/6", fmt.Sprintf(`{"bom_version":%v,"bom_quantity":2}`, a.one("/api/boms/6")["bom_version"]), 422)
	// Retiring the only one stops it, and it can come back.
	a.perform("retire_bom", "boms", "6", "", 200)
	is("products/12", "prd_bom_usual_fk", nil, "prd_made", false)
	a.perform("activate_bom", "boms", "6", "", 200)
	is("products/12", "prd_bom_usual_fk", 6, "prd_made", true)

	// Plan ten control boxes. The order copies the version of today.
	a.perform("make_product", "products", "12", `,"wor_quantity":10,"wor_start":"`+today+`","wor_due":"2027-02-01"`, 200)
	is("works/6", "wor_status", "Planned", "wor_bom_fk", 6, "wor_quantity", 10)
	work := a.one("/api/works/6")
	if len(work["work_materials"].([]any)) != 4 || len(work["work_operations"].([]any)) != 2 {
		t.Fatal(work)
	}
	a.perform("issue_materials", "works", "6", `,"mis_date":"`+today+`"`, 409)
	a.perform("replan_work", "works", "6", `,"wor_quantity":4,"wor_start":"`+today+`","wor_due":"2027-02-01"`, 200)
	is("works/6", "wor_missing", 23)
	if !a.inbox().has("works_to_release/6") {
		t.Fatal("nobody is asked to release the work")
	}
	a.perform("release_work", "works", "6", "", 200)

	// Reserved materials are kept from everybody else, and used first.
	a.perform("reserve_work", "works", "6", "", 200)
	is("works/6", "wor_reserved", 23, "wor_unreserved", 0)
	agrees()
	a.perform("unreserve_work", "works", "6", "", 200)
	is("works/6", "wor_reserved", 0)
	a.perform("reserve_work", "works", "6", "", 200)
	psu := line("work_materials", "wom_wor_fk", "wom_prd_fk", "15", 6)
	a.perform("issue_materials", "works", "6", `,"mis_date":"`+today+`","material_issue_lines":[{"mil_wom_fk":`+psu+`,"mil_quantity":1}]`, 200)
	is("works/6", "wor_status", "In progress", "wor_missing", 22, "wor_reserved", 22, "wor_material", 24.5)
	agrees()
	a.perform("issue_materials", "works", "6", `,"mis_date":"`+today+`"`, 200)
	is("works/6", "wor_missing", 0, "wor_reserved", 0)
	agrees()
	a.perform("return_materials", "works", "6", `,"mis_date":"`+today+`","material_issue_lines":[{"mil_wom_fk":`+psu+`,"mil_returned":9}]`, 422)
	a.perform("return_materials", "works", "6", `,"mis_date":"`+today+`","material_issue_lines":[{"mil_wom_fk":`+psu+`,"mil_returned":1}]`, 200)
	is("works/6", "wor_missing", 1)
	agrees()
	a.perform("issue_materials", "works", "6", `,"mis_date":"`+today+`"`, 200)
	material := a.one("/api/works/6")["wor_material"].(float64)

	// People at the workshop see no costs and only their own clock.
	as("shop")
	page := a.get("/shop") + a.get("/works/6") + a.get("/api/works/6")
	for _, x := range []string{"Real cost", "Cost per unit", `"wor_spent"`, `"wom_cost"`, `"wop_rate"`, "$"} {
		if strings.Contains(page, x) {
			t.Fatalf("the workshop sees %s", x)
		}
	}
	first, second := line("work_operations", "wop_wor_fk", "wop_name", "Assemble", 6), line("work_operations", "wop_wor_fk", "wop_name", "Test", 6)
	a.perform("start_work", "works", "6", `,"wtm_wop_fk":3`, 422)
	a.perform("start_work", "works", "6", `,"wtm_wop_fk":`+first, 200)
	clock := ""
	for _, x := range a.rows("work_times") {
		if x["wtm_status"] == "Running" && x["wtm_wor_fk"] == 6.0 {
			clock = fmt.Sprint(x["wtm_id"])
		}
	}
	if !a.inbox().has("work_running/" + clock) {
		t.Fatal("a running clock is forgotten")
	}
	has(t, a.get("/shop"), "You are working on", "Stop work")
	as("other")
	a.do("GET", "/api/work_times/"+clock, "", 404)
	a.do("POST", "/api/actions/stop_work", `{"id":`+clock+`,"version":1,"wtm_good":1,"wtm_rejected":0,"wtm_final":true}`, 404)
	as("make")
	has(t, a.perform("finish_work", "works", "6", `,"out_date":"`+today+`","out_good":4,"out_rejected":0`, 422), "Log or stop the work on them first")
	has(t, a.perform("finish_work", "works", "6", `,"out_date":"`+today+`","out_good":0,"out_rejected":0`, 422), "how many units are good or rejected")
	as("shop")
	a.perform("stop_work", "work_times", clock, `,"wtm_good":4,"wtm_rejected":0,"wtm_final":true,"wtm_hours":2`, 200)
	is("works/6", "wor_hours", 2, "wor_work", 96, "wor_running", 0)
	agrees()
	a.perform("log_work", "works", "6", `,"wtm_wop_fk":`+second+`,"wtm_date":"`+today+`","wtm_hours":0.5,"wtm_good":3,"wtm_rejected":1,"wtm_final":true`, 200)
	is("works/6", "wor_steps", 0, "wor_ready", 3, "wor_lost", 1)
	if !a.inbox().has("works_to_finish/6") {
		t.Fatal("nobody puts the units into stock")
	}

	// A part goes into stock at its share of the cost, the last unit takes the rest.
	as("admin")
	spent := a.one("/api/works/6")["wor_spent"].(float64)
	if spent <= material+96 {
		t.Fatal("the test station costs nothing")
	}
	held, scrap := a.account(1200), a.account(5400)
	as("shop")
	a.perform("finish_work", "works", "6", `,"out_date":"`+today+`","out_good":2,"out_rejected":0`, 200)
	is("works/6", "wor_status", "In progress", "wor_finished", 2, "wor_remaining", 2)
	agrees()
	a.perform("finish_work", "works", "6", `,"out_date":"`+today+`","out_good":1,"out_rejected":1`, 200)
	is("works/6", "wor_status", "Finished", "wor_finished", 3, "wor_rejected", 1, "wor_wip", 0, "wor_ended", today)
	agrees()
	as("admin")
	if got := a.account(1200) - held + a.account(5400) - scrap; math.Abs(got-spent) > .001 {
		t.Fatalf("%.2f of %.2f arrived", got, spent)
	}
	a.statementsAgree()

	// Giving up the rest of an order writes off what is in the workshop.
	as("make")
	a.perform("close_work", "works", "3", "", 409)
	a.perform("issue_materials", "works", "3", `,"mis_date":"`+today+`"`, 200)
	a.passed("3", 102)
	has(t, a.perform("finish_work", "works", "3", `,"out_date":"`+today+`","out_good":2,"out_rejected":0`, 422), "worth more than these units cost")
	a.perform("finish_work", "works", "3", `,"out_date":"`+today+`","out_good":100,"out_rejected":0,"output_lines":[]`, 200)
	a.perform("close_work", "works", "3", "", 200)
	is("works/3", "wor_status", "Finished", "wor_finished", 100, "wor_dropped", 100, "wor_wip", 0)
	agrees()

	// Taking a kit apart gives the parts back, and the lost work is an expense.
	as("admin")
	lost := a.account(5300)
	as("make")
	board := line("bom_lines", "bml_bom_fk", "bml_prd_fk", "6", 1)
	a.perform("take_apart", "products", "11", `,"tka_whs_fk":1,"tka_quantity":1,"tka_date":"`+today+`","disassembly_lines":[{"tkl_bml_fk":`+board+`,"tkl_lost":1}]`, 200)
	is("products/11", "prd_onhand", 1)
	agrees()
	as("admin")
	if a.account(5300) <= lost {
		t.Fatal("nothing was lost")
	}

	// An order for more than there is asks for work, once.
	as("admin")
	order := ownID(t, "sor", a.do("POST", "/api/orders", `{"sor_name":"Six kits","sor_acc_fk":1,"sor_due":"2027-03-01","order_lines":[{"sol_prd_fk":11,"sol_quantity":6}]}`, 200))
	a.perform("book_order", "orders", order, "", 200)
	as("ops")
	if !a.inbox().has("orders_to_make/" + order) {
		t.Fatal("nobody plans the work for an order")
	}
	a.perform("make_order", "orders", order, "", 200)
	a.perform("make_order", "orders", order, "", 409)
	is("works/7", "wor_sor_fk", order, "wor_prd_made_fk", 11, "wor_due", "2027-03-01")
	if strings.Contains(a.get("/works/7")+a.get("/api/works/7"), "wor_planned\"") {
		t.Fatal("fulfillment sees what work costs")
	}
	a.do("POST", "/api/actions/release_work", `{"id":7,"version":1}`, 403)

	// Planning works through every level, and a buyer turns it into a purchase.
	as("make")
	plan := a.get("/api/supply/materials")
	has(t, plan, `"kind":"buy"`, `"number":"WOR-`)
	as("buyer")
	has(t, a.get("/planning"), "Ridgeline Devices", "Request purchase", "Sensor gateway")
	before := a.one("/api/products/7")["prd_coming"]
	a.perform("buy_planned", "suppliers", "6", `,"purchase_lines":[{"pul_prd_fk":7,"pul_quantity":16,"pul_price":410}]`, 200)
	is("products/7", "prd_coming", before.(float64)+16)
	has(t, a.get("/purchases/10"), "Sensor gateway", "Requested")

	// The other screens show the same orders.
	as("make")
	has(t, a.get("/works?mode=board"), "In progress", "Planned")
	has(t, a.get("/works?mode=plan"), "Cold room monitoring kit")
	has(t, a.get("/capacity"), "Assembly bench", "When each order is done")
	has(t, a.get("/production"), "Cost against plan", "Control box")
	has(t, a.get("/home"), "To release", "Workshop, next 7 days")
	has(t, a.get("/print/works/7"), "Work order", "WOR-7", "Taken")
	as("shop")
	has(t, a.get("/print/works/7"), "WOR-7")

	// Finance sees the cost and the entries, and leaves the plans alone.
	as("finance")
	has(t, a.get("/works/6"), "Real cost", "JRN-")
	a.do("POST", "/api/actions/set_cost", `{"id":12,"version":1,"prd_cost":1}`, 403)
}

var route2id = map[string]string{"work_materials": "wom_id", "work_operations": "wop_id", "bom_lines": "bml_id"}

// Data from before manufacturing opens, and its products can be made.
func TestUpgradeToManufacturing(t *testing.T) {
	apart(t)
	data, e := os.ReadFile("testdata/before-manufacturing.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(file, data, 0600)
	today := clock().UTC().Format(time.DateOnly)
	for _, first := range []bool{true, false} {
		a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
		if first {
			has(t, a.get("/orders"), "Old order")
			for _, p := range []string{"/home", "/works", "/works?mode=board", "/works?mode=plan", "/boms", "/workstations", "/shop", "/planning", "/capacity", "/production", "/products/8", "/orders/6", "/purchases/1", "/reservations", "/stock", "/reorder", "/inbox"} {
				a.get(p)
			}
			a.workAgrees()
			bench := ownID(t, "wks", a.do("POST", "/api/workstations", `{"wks_name":"Bench","wks_rate":40}`, 200))
			bom := ownID(t, "bom", a.do("POST", "/api/boms", `{"bom_name":"Tablet with scale","bom_prd_made_fk":8,"bom_lines":[{"bml_prd_fk":6,"bml_quantity":2}],"bom_operations":[{"bmo_name":"Fit","bmo_wks_fk":`+bench+`,"bmo_minutes":30}]}`, 200))
			a.perform("activate_bom", "boms", bom, "", 200)
			a.perform("make_product", "products", "8", `,"wor_quantity":2,"wor_start":"`+today+`","wor_due":"2027-02-01"`, 200)
			a.perform("release_work", "works", "1", "", 200)
			a.perform("issue_materials", "works", "1", `,"mis_date":"`+today+`"`, 200)
			a.perform("log_work", "works", "1", `,"wtm_wop_fk":1,"wtm_date":"`+today+`","wtm_hours":1,"wtm_good":2,"wtm_rejected":0,"wtm_final":true`, 200)
			a.perform("finish_work", "works", "1", `,"out_date":"`+today+`","out_good":2,"out_rejected":0`, 200)
			a.workAgrees()
			continue
		}
		has(t, a.get("/works/1"), "Finished", "$143.00")
		a.workAgrees()
		a.statementsAgree()
	}
}

// passed logs that units went through every operation, without hours, so that
// they can be finished at the cost of their materials.
func (a *suite) passed(work string, units int) {
	a.t.Helper()
	token := a.token
	a.token = "admin"
	defer func() { a.token = token }()
	for _, x := range a.rows("work_operations") {
		if fmt.Sprint(x["wop_wor_fk"]) == work {
			a.perform("log_work", "works", work, fmt.Sprintf(`,"wtm_wop_fk":%v,"wtm_date":"%s","wtm_hours":0,"wtm_good":%d,"wtm_rejected":0,"wtm_final":false`, x["wop_id"], clock().UTC().Format(time.DateOnly), units), 200)
		}
	}
}
