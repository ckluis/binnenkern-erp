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
	o := bk.Options{HoldSchedules: true, FixedPages: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != ""}
	if o.InitDatabase {
		x, e := bk.Open(o)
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
		Resources []struct{ Route string }
	}
	if e := json.Unmarshal([]byte(a.get("/api/own-fields")), &list); e != nil || len(list.Resources) < 15 {
		t.Fatal(e, list)
	}
	imports := " accounts contacts leads suppliers products equipment assets employees "
	for _, x := range list.Resources {
		r := x.Route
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
