package erp_test

import (
	"bytes"
	"crypto/ed25519"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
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

// An add-on of somebody else shows its maker and all that it does. It can only
// come from a list that the operator named.
func TestAddonsOfOthers(t *testing.T) {
	apart(t)
	dir := t.TempDir()
	write := func(version, more string) {
		t.Helper()
		file := `{"addon":"tools","name":"Tool room","version":` + version + `,"author":"Ada","about":"Who has <b>which</b> tool.","lists":[{"key":"tools","name":"Tools","roles":{"fulfillment":"write"}}],"fields":[{"key":"number","on":"tools","label":"Number on it","kind":"text"` + more + `},{"key":"by","on":"suppliers","label":"Lends tools","kind":"yesno"}]}`
		if e := os.WriteFile(filepath.Join(dir, "tools.json"), []byte(file), 0o600); e != nil {
			t.Fatal(e)
		}
		if _, e := bk.WriteMarket(dir, "Friends", ed25519.NewKeyFromSeed(bytes.Repeat([]byte{7}, 32))); e != nil {
			t.Fatal(e)
		}
	}
	write("1", `,"required":true`)
	o := bk.Options{Now: clock, HoldSchedules: true, FixedPages: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != ""}
	if o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}}
	o.Market = &bk.Market{From: filepath.Join(dir, "index.json")}
	a := open(t, o)
	a.token = "admin"
	page := a.get("/add_ons")
	has(t, page, "Made by others", "Look what there is")
	if strings.Contains(page, "Tool room") {
		t.Fatal("the list was read before anybody asked")
	}
	a.do("POST", "/api/add-ons", `{"op":"look"}`, 200)
	page = a.get("/add_ons?others=ada")
	has(t, page, "Tool room", "Says it is by Ada", "Look at it", "which&lt;/b&gt; tool")
	key := regexp.MustCompile(`name="key" value="([^"]+)"`).FindStringSubmatch(page)
	if key == nil {
		t.Fatal(page)
	}
	a.do("POST", "/api/add-ons", fmt.Sprintf(`{"op":"bring","addon":"tools","key":%q}`, html.UnescapeString(key[1])), 200)
	has(t, a.get("/add_ons?addon=tools"), "Nobody here checked who made this.", "Has to be filled in", "Take it out of the catalogue", "New field <strong>Lends tools</strong>", "Add this")
	a.do("POST", "/api/add-ons", `{"op":"install","addon":"tools"}`, 200)
	write("2", `,"description":"On the handle"`)
	a.do("POST", "/api/add-ons", `{"op":"look"}`, 200)
	has(t, a.get("/add_ons"), "New version")
	a.do("POST", "/api/add-ons", fmt.Sprintf(`{"op":"bring","addon":"tools","key":%q}`, html.UnescapeString(key[1])), 200)
	has(t, a.get("/add_ons?addon=tools"), "What version 2 changes", "Can stay empty", "On the handle")
}
