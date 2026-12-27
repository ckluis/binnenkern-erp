package erp_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// An administrator adds fields, and they turn up wherever people work with the
// record: its form, page, list, export and import, and on paper.
func TestOwnFields(t *testing.T) {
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
	o.Identities = []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
		{Login: "seller", User: 1, Role: "sales", Purposes: []string{"sales"}, Secret: "sales"},
		{Login: "maker", User: 3, Role: "production", Secret: "production"},
	}
	a := open(t, o)
	a.token = "admin"
	own := func(status int, body string) string {
		t.Helper()
		var x struct{ Field, Error string }
		text := a.do("POST", "/api/own-fields", body, status)
		_ = json.Unmarshal([]byte(text), &x)
		if status != 200 {
			return text
		}
		return x.Field
	}
	var list struct {
		Resources []struct{ Route, Of string }
	}
	if e := json.Unmarshal([]byte(a.get("/api/own-fields")), &list); e != nil || len(list.Resources) < 15 {
		t.Fatal(e, list)
	}
	imports := " accounts contacts leads suppliers products equipment assets employees "
	for _, x := range list.Resources {
		r := x.Route
		if x.Of != "" {
			// Lines come with their document.
			continue
		}
		name := own(200, fmt.Sprintf(`{"op":"add","resource":%q,"kind":"text","label":"House mark","group":"Our own","listed":true,"late":true}`, r))
		rows := records(t, a, r)
		if len(rows) == 0 {
			t.Fatal("the demo has no", r)
		}
		prefix, _, _ := strings.Cut(name, "_x_")
		id := int(rows[0][prefix+"_id"].(float64))
		a.do("PATCH", fmt.Sprintf("/api/%s/%d", r, id), fmt.Sprintf(`{"%s_version":%v,"%s":"Blue heron"}`, prefix, rows[0][prefix+"_version"], name), 200)
		has(t, a.get(fmt.Sprintf("/%s/%d", r, id)), "Our own", "House mark", "Blue heron")
		has(t, a.get("/"+r), `data-name="`+name+`"`)
		has(t, a.get("/create?resource="+r), "Our own", `name="`+name+`"`)
		has(t, a.get("/export/"+r+"?where="+name+":eq:Blue%20heron&cols="+name), "Blue heron")
		if strings.Contains(imports, " "+r+" ") {
			has(t, a.get("/import?resource="+r), "House mark")
		}
	}

	// Production does not see what an order costs, so not half of it either.
	part := own(200, `{"op":"add","resource":"orders","kind":"formula","label":"Deposit to ask","formula":"[Total] / 2"}`)
	has(t, a.get("/own_fields?of=orders&field="+part), "These roles do not see it", "production")
	has(t, a.get("/orders/1"), "Deposit to ask")
	a.token = "production"
	if x := a.get("/api/orders/1"); strings.Contains(x, part) || !strings.Contains(x, "sor_x_house_mark") {
		t.Fatal("the order of production", x)
	}
	a.token = "admin"

	// On paper, in the currency of the document.
	half := own(200, `{"op":"add","resource":"invoices","kind":"formula","label":"Half of it","formula":"[Total] / 2","printed":true}`)
	has(t, a.get("/print/invoices/1"), "Half of it")
	if strings.Contains(a.get("/print/invoices/1"), "House mark") {
		t.Fatal("a field is printed without being asked for")
	}
	euro := map[string]any{}
	for _, x := range records(t, a, "invoices") {
		if x["inv_currency"] == "EUR" {
			euro = x
		}
	}
	if v, _ := euro[half].(float64); v == 0 || v*2 != euro["inv_amount"].(float64) {
		t.Fatal(euro)
	}
	has(t, a.get(fmt.Sprintf("/print/invoices/%v", euro["inv_id"])), "Half of it</dt><dd>€")

	// The order takes over what the quotation says, unless more people would
	// see it there.
	for _, body := range []string{
		`{"op":"add","resource":"quotes","kind":"text","label":"Site"}`, `{"op":"add","resource":"orders","kind":"text","label":"site"}`,
		`{"op":"add","resource":"quotes","kind":"text","label":"Margin note","limited":true}`, `{"op":"add","resource":"orders","kind":"text","label":"Margin note"}`,
		`{"op":"add","resource":"quotes","kind":"text","label":"Dock"}`, `{"op":"add","resource":"orders","kind":"number","label":"Dock"}`,
	} {
		own(200, body)
	}
	quote := a.add("quotes", `{"quo_name":"Dock lights","quo_acc_fk":1,"quo_until":"2099-01-01","quo_x_site":"Pier 4","quo_x_margin_note":"Thin","quo_x_dock":"Seven","quote_lines":[{"qul_prd_fk":1,"qul_quantity":1}]}`)
	a.do("POST", "/api/actions/send_quote", fmt.Sprintf(`{"id":%d,"version":%s}`, quote, a.version("quotes", quote, "quo")), 200)
	a.do("POST", "/api/actions/accept_quote", fmt.Sprintf(`{"id":%d,"version":%s}`, quote, a.version("quotes", quote, "quo")), 200)
	for _, x := range records(t, a, "orders") {
		if x["sor_quo_fk"] == float64(quote) {
			if x["sor_x_site"] != "Pier 4" || x["sor_x_margin_note"] != nil || x["sor_x_dock"] != nil {
				t.Fatal(x)
			}
			quote = 0
		}
	}
	if quote != 0 {
		t.Fatal("the quotation made no order")
	}

	// A role reads what it may read, and only an administrator changes fields.
	secret := own(200, `{"op":"add","resource":"accounts","kind":"amount","label":"Yearly target","limited":true}`)
	choice := own(200, `{"op":"add","resource":"accounts","kind":"choice","label":"Tier","choices":["Gold","Silver"],"required":true}`)
	has(t, a.get("/own_fields?of=accounts"), "House mark", "Yearly target", "Tier", "Some roles", "Needed")
	has(t, a.get("/own_fields?of=accounts&field="+choice), `value="Gold"`, "In files and the API")
	has(t, a.get("/own_fields?of=accounts&field=new"), "What kind of field is it?", "Calculation")
	a.token = "sales"
	if page := a.get("/accounts/1"); strings.Contains(page, "Yearly target") || !strings.Contains(page, "Tier") {
		t.Fatal("the account page of sales")
	}
	if page := a.get("/create?resource=accounts"); strings.Contains(page, secret) || !strings.Contains(page, `name="`+choice+`" required`) {
		t.Fatal("the account form of sales")
	}
	if page := a.get("/home"); strings.Contains(page, "/own_fields") {
		t.Fatal("sales is offered the fields")
	}
	a.do("POST", "/api/accounts", `{"acc_name":"Tidewater"}`, 422)
	has(t, a.do("POST", "/import/accounts", `{"name":"a.csv","text":"Name,Owner,Tier\nTidewater,Alex Morgan,Gold\nOld Mill,Alex Morgan,\n"}`, 200), `"new":1`, "Fill in Tier")
	has(t, a.get("/accounts?where="+choice+":eq:Gold"), "Tidewater")
}

func records(t *testing.T, a *suite, route string) []map[string]any {
	t.Helper()
	var rows []map[string]any
	text := a.get("/api/" + route)
	if json.Unmarshal([]byte(text), &rows) == nil {
		return rows
	}
	var page struct{ Items []map[string]any }
	if e := json.Unmarshal([]byte(text), &page); e != nil {
		t.Fatal(route, e)
	}
	return page.Items
}

// The lines of documents have fields of an administrator as well. They go along
// from a quotation to its order, delivery and invoice, on paper and into files,
// and they keep to rules.
func TestOwnLines(t *testing.T) {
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
	o.Identities = []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
		{Login: "seller", User: 1, Role: "sales", Purposes: []string{"sales"}, Secret: "sales"},
	}
	a := open(t, o)
	a.token = "admin"
	own := func(body string) { t.Helper(); a.do("POST", "/api/own-fields", body, 200) }
	own(`{"op":"add","resource":"quote_lines","kind":"choice","label":"Finish","choices":["Matt","Gloss"],"printed":true,"also":["order_lines","delivery_lines","invoice_lines"]}`)
	own(`{"op":"add","resource":"quote_lines","kind":"text","label":"Engraving","needed":"when","when":[{"field":"qul_x_finish","op":"eq","values":["Gloss"]}]}`)
	own(`{"op":"add","resource":"quote_lines","kind":"text","label":"Secret note","limited":true}`)
	has(t, a.get("/own_fields?of=quote_lines&field=qul_x_engraving"), "Needed when Finish is Gloss", "data-own-rules", "Only when")
	has(t, a.get("/own_fields?of=quote_lines&field=new"), "Also on", "Order lines")

	const line = `{"quo_name":"Name plates","quo_acc_fk":1,"quo_until":"2099-01-01","quote_lines":[{"qul_prd_fk":1,"qul_quantity":2%s}]}`
	has(t, a.do("POST", "/api/quotes", fmt.Sprintf(line, `,"qul_x_finish":"Gloss"`), 422), "Fill in Engraving")
	quote := a.add("quotes", fmt.Sprintf(line, `,"qul_x_finish":"Gloss","qul_x_engraving":"Pier 4","qul_x_secret_note":"Thin"`))
	page := a.get(fmt.Sprintf("/quotes/%d", quote))
	has(t, page, "Finish", "Gloss", "Pier 4", "Secret note")
	has(t, a.get("/create?resource=quotes"), `name="quote_lines[0][qul_x_finish]"`, `data-rules="quotes"`)
	has(t, a.get(fmt.Sprintf("/print/quotes/%d", quote)), "<p>Finish: Gloss</p>")
	has(t, a.get("/export/quotes?_lines=quote_lines&q=Name%20plates"), "Finish", "Gloss", "Pier 4")
	has(t, a.get("/quotes"), "/export/quotes?_lines=quote_lines")
	a.token = "sales"
	for _, path := range []string{fmt.Sprintf("/quotes/%d", quote), "/create?resource=quotes", "/export/quotes?_lines=quote_lines", "/api/quote_lines"} {
		if text := a.get(path); strings.Contains(text, "Secret note") || strings.Contains(text, "secret_note") || !strings.Contains(text, "Gloss") {
			t.Fatal(path, "for sales")
		}
	}
	a.token = "admin"

	a.do("POST", "/api/actions/send_quote", fmt.Sprintf(`{"id":%d,"version":%s}`, quote, a.version("quotes", quote, "quo")), 200)
	a.do("POST", "/api/actions/accept_quote", fmt.Sprintf(`{"id":%d,"version":%s}`, quote, a.version("quotes", quote, "quo")), 200)
	found := 0
	for _, x := range records(t, a, "order_lines") {
		if x["sol_x_finish"] == "Gloss" {
			found = int(x["sol_sor_fk"].(float64))
		}
	}
	if found == 0 {
		t.Fatal("the order does not have it")
	}
	for _, step := range []string{"book_order", "release_order"} {
		a.do("POST", "/api/actions/"+step, fmt.Sprintf(`{"id":%d,"version":%s}`, found, a.version("orders", found, "sor")), 200)
	}
	a.do("POST", "/api/actions/deliver_order", fmt.Sprintf(`{"id":%d,"version":%s,"dlv_date":"2026-12-21"}`, found, a.version("orders", found, "sor")), 200)
	has(t, a.get("/api/delivery_lines"), `"dll_x_finish":"Gloss"`)
	has(t, a.get("/api/invoice_lines"), `"ivl_x_finish":"Gloss"`)
	has(t, a.get("/reports?on=order_lines"), "Finish")
}

// An administrator adds a list, and people work with it like with any other:
// on its pages, in search, groups, import, export, discussions and links both
// ways. The form of a record goes the way the administrator arranges it.
func TestOwnLists(t *testing.T) {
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
	o.Identities = []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
		{Login: "seller", User: 1, Role: "sales", Purposes: []string{"sales"}, Secret: "sales"},
		{Login: "keeper", User: 2, Role: "fulfillment", Secret: "fulfillment"},
		{Login: "buyer", User: 3, Role: "buyer", Secret: "buyer"},
	}
	a := open(t, o)
	a.token = "admin"
	has(t, a.get("/own_lists"), "No lists of your own yet", "/own_forms", "/own_versions")
	has(t, a.get("/own_lists?list=new"), "Who works with it", `>Assets<`, `name="roles.sales"`)
	a.do("POST", "/api/own-lists", `{"op":"add","name":"Vehicles","about":"What we drive.","icon":"plane","place":"Assets","shared":true,"roles":{"sales":"read","fulfillment":"write"}}`, 200)
	for _, body := range []string{
		`{"op":"add","resource":"x_vehicles","kind":"choice","label":"Fuel","choices":["Diesel","Power"],"listed":true}`,
		`{"op":"add","resource":"x_vehicles","kind":"link","label":"Rented to","to":"accounts","listed":true}`,
		`{"op":"add","resource":"x_vehicles","kind":"date","label":"Next check","group":"Upkeep"}`,
		`{"op":"add","resource":"accounts","kind":"link","label":"Usual van","to":"x_vehicles"}`,
	} {
		a.do("POST", "/api/own-fields", body, 200)
	}

	a.token = "fulfillment"
	has(t, a.get("/x_vehicles"), "Vehicles", "What we drive.", "New vehicle")
	has(t, a.get("/create?resource=x_vehicles"), "New vehicle", "Fuel", "Rented to", "Upkeep", "Next check")
	a.do("POST", "/import/x_vehicles", `{"name":"vans.csv","text":"Name,Fuel,Next check\nTransit,Diesel,2027-01-11\nKangoo,Power,2027-02-11\n"}`, 200)
	has(t, a.get("/x_vehicles"), "Transit", "Kangoo", "VEH-1")
	has(t, a.get("/x_vehicles?group=x0a_x_fuel"), "Diesel", "Power")
	has(t, a.get("/export/x_vehicles"), "VEH-1,Transit", "Diesel")
	has(t, a.get("/x_vehicles?mode=board"), `class="board workboard ownboard"`, `data-put="x0a_x_fuel=Diesel"`, "VEH-1", `data-key-for="x0a_x_fuel"`, "By fuel")
	has(t, a.get("/x_vehicles?mode=calendar&month=2027-01"), "January 2027", `data-put="x0a_x_next_check=2027-01-11"`, "Transit", `draggable="true"`)
	has(t, a.get("/api/commands?q=kang"), `"number":"VEH-2"`)
	has(t, a.get("/x_vehicles/1"), "VEH-1", "Transit", "Upkeep", "Archive", "Discussion", "Files")
	has(t, a.get("/x_vehicles/1?tab=edit"), `name="x0a_name"`)
	a.do("PATCH", "/api/x_vehicles/2", `{"x0a_version":1,"x0a_active":false}`, 200)
	has(t, a.get("/x_vehicles/2"), "Archived", "Use again")
	a.do("GET", "/own_lists", "", 404)

	a.token = "sales"
	has(t, a.get("/x_vehicles/1"), "Transit")
	if x := a.get("/x_vehicles/1"); strings.Contains(x, ">Archive<") || strings.Contains(x, "tab=edit") {
		t.Fatal("somebody who reads can change it", x)
	}
	a.do("PATCH", "/api/accounts/1", fmt.Sprintf(`{"acc_version":%v,"acc_x0a_x_usual_van_fk":1}`, records(t, a, "accounts")[0]["acc_version"]), 200)
	has(t, a.get("/x_vehicles/1"), "Accounts", "Northwind")
	has(t, a.get("/accounts/1"), "Usual van", "Transit")
	a.token = "buyer"
	a.do("GET", "/x_vehicles", "", 404)
	if strings.Contains(a.get("/suppliers"), "x_vehicles") {
		t.Fatal("the menu of a buyer has the list")
	}

	// Every form opens in the editor, and a changed one shows as it was put.
	a.token = "admin"
	var forms struct {
		Resources []struct{ Route string }
	}
	if e := json.Unmarshal([]byte(a.get("/api/layouts")), &forms); e != nil || len(forms.Resources) < 16 {
		t.Fatal(e, forms)
	}
	for _, x := range forms.Resources {
		has(t, a.get("/own_forms?of="+x.Route), "data-layout-preview", "data-layout-field", "Save form")
	}
	a.do("POST", "/api/layouts", `{"op":"save","resource":"accounts","layout":{"parts":[{"name":"","fields":["acc_name"]},{"name":"Money matters","fields":["acc_currency","acc_taxid"]}],"away":{"sales":["acc_taxid"]}}}`, 200)
	a.do("POST", "/api/layouts", `{"op":"save","resource":"orders","layout":{"parts":[{"name":"","fields":["sor_name","sor_acc_fk"]},{"name":"When it goes out","fields":["sor_due"]}]}}`, 200)
	has(t, a.get("/create?resource=accounts"), "Money matters", `name="acc_taxid"`)
	has(t, a.get("/create?resource=orders"), "When it goes out", `name="sor_name"`)
	a.token = "sales"
	if x := a.get("/create?resource=accounts"); !strings.Contains(x, "Money matters") || strings.Contains(x, `name="acc_taxid"`) {
		t.Fatal("the form of sales", x)
	}
	a.token = "admin"
	a.do("POST", "/api/own-lists", `{"op":"change","list":"x_vehicles","opens":"board","lanes":"x0a_x_fuel","day":"x0a_x_next_check"}`, 200)
	has(t, a.get("/own_lists?list=x_vehicles"), "Opens as", `value="board" selected`, "Day in the calendar")
	has(t, a.get("/x_vehicles"), "ownboard")
	has(t, a.get("/own_versions"), "Vehicles", "Go back to this")
	a.do("POST", "/api/layouts", `{"op":"reset","resource":"accounts"}`, 200)
	if strings.Contains(a.get("/create?resource=accounts"), "Money matters") {
		t.Fatal("the usual form did not come back")
	}
	has(t, a.do("POST", "/api/own-lists", `{"op":"archive","list":"x_vehicles"}`, 422), "Usual van")
	a.do("POST", "/api/own-fields", `{"op":"archive","field":"acc_x0a_x_usual_van_fk"}`, 200)
	a.do("POST", "/api/own-lists", `{"op":"archive","list":"x_vehicles"}`, 200)
	a.do("GET", "/x_vehicles", "", 404)
	has(t, a.get("/own_lists"), "Use again", "2 records")
	has(t, a.get("/accounts/1"), "Northwind")
}
