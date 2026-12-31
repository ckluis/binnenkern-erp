package erp_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Every add-on in the catalogue fits the ERP. An administrator sees what one
// brings, adds all of them, and takes them away again.
func TestAddons(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, FixedPages: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != ""}
	if o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "keeper", User: 2, Role: "fulfillment", Secret: "fulfillment"}}
	a := open(t, o)
	a.token = "admin"
	files, _ := filepath.Glob("app/addons/*.json")
	if len(files) < 3 {
		t.Fatal(files)
	}
	has(t, a.get("/add_ons"), "Vehicles", "Agreements", "Visitors", "Bring in a file")
	if x := a.get("/add_ons"); strings.Contains(x, "is left out") {
		t.Fatal(x)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		has(t, a.get("/add_ons?addon="+name), "What it brings", "New list", "Add this")
		if x := a.do("POST", "/api/add-ons", fmt.Sprintf(`{"op":"install","addon":%q}`, name), 200); strings.Contains(x, `"norole"`) {
			t.Fatal("a role that the ERP does not have", x)
		}
		has(t, a.get("/add_ons?addon="+name), "In use", "Take away")
	}
	for _, page := range []string{"/x_vehicles", "/x_vehicles?mode=board", "/x_vehicles?mode=calendar", "/x_vehicle_costs", "/x_agreements", "/x_visitors", "/own_lists", "/create?resource=x_agreements"} {
		a.get(page)
	}
	has(t, a.get("/add_ons"), "Make one of your own", `name="make" value="x_vehicles"`)
	has(t, a.get("/api/add-ons?name=Fleet&make=x_vehicles&make=x_vehicle_costs"), `"addon": "fleet"`, `"on": "vehicle_costs"`)
	a.token = "fulfillment"
	has(t, a.get("/x_vehicles"), "What we drive.")
	a.do("GET", "/add_ons", "", 404)
	a.do("GET", "/x_agreements", "", 404)
	a.token = "admin"
	for _, file := range files {
		a.do("POST", "/api/add-ons", fmt.Sprintf(`{"op":"remove","addon":%q}`, strings.TrimSuffix(filepath.Base(file), ".json")), 200)
	}
	a.do("GET", "/x_vehicles", "", 404)
	has(t, a.get("/add_ons?addon=vehicles"), "Taken away", "Add it again")
}
