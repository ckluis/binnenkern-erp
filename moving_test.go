package erp_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// A contact changes to another customer. Open deals and issues can go along,
// what is over or already quoted stays where it was.
func TestMoveContact(t *testing.T) {
	apart(t)
	a := selling(t)
	a.token = "sales"
	made := func(route, body, key string) int {
		t.Helper()
		var x map[string]any
		if e := json.Unmarshal([]byte(a.do("POST", "/api/"+route, body, 200)), &x); e != nil {
			t.Fatal(e)
		}
		return int(x[key].(float64))
	}
	deal := func(name, stage string) int {
		t.Helper()
		return made("opportunities", fmt.Sprintf(`{"opp_name":%q,"opp_acc_fk":1,"opp_con_fk":201,"opp_amount":5000,"opp_stage":%q,"opp_usr_owner_fk":1}`, name, stage), "opp_id")
	}
	goes, stays := deal("More trucks", "discovery"), deal("Fewer trucks", "discovery")

	// The form of the contact leaves the customer to the page that shows what
	// goes along, and nobody gets around that page.
	has(t, a.get("/contacts/201"), "/move?resource=contacts&amp;id=201")
	if strings.Contains(a.get("/contacts/201?tab=edit"), `name="con_acc_fk"`) {
		t.Error("the form still changes the customer")
	}
	has(t, a.do("PATCH", "/api/contacts/201", fmt.Sprintf(`{"con_version":%s,"con_acc_fk":3}`, a.version("contacts", 201, "con")), 422), "still runs with this account")

	has(t, a.get("/move?resource=contacts&id=201"), "Move Elena Brooks to another account", "Look at the move")
	page := a.get("/move?resource=contacts&id=201&con_acc_fk=3")
	has(t, page, "What goes along to Forma", "More trucks", "Fewer trucks", "Route optimization", "Stays at Northwind", "OPP-100 and QUO-", "Move to Forma")
	a.token = "ops"
	a.do("GET", "/move?resource=contacts&id=201", "", 404)
	a.do("GET", "/api/moves/contacts?id=201&to=3", "", 403)
	a.token = "sales"

	move := func(along string, status int) string {
		t.Helper()
		return a.do("POST", "/api/moves/contacts", fmt.Sprintf(`{"id":201,"to":3,"version":%s,"along":[%s]}`, a.version("contacts", 201, "con"), along), status)
	}
	has(t, move(`"opportunities/100"`, 422), "would belong to different accounts")
	move(fmt.Sprintf(`"opportunities/%d"`, goes), 200)
	of := func(id int) [2]any {
		x := a.one(fmt.Sprintf("/api/opportunities/%d", id))
		return [2]any{x["opp_acc_fk"], x["opp_con_fk"]}
	}
	if x := of(goes); x != [2]any{3.0, 201.0} {
		t.Error(x)
	}
	if x := of(stays); x != [2]any{1.0, 201.0} {
		t.Error(x)
	}
	if a.one("/api/contacts/201")["con_acc_fk"] != 3.0 {
		t.Error("the contact did not move")
	}
	// The deal that stayed says where its contact is now, and still changes.
	has(t, a.get(fmt.Sprintf("/opportunities/%d", stays)), "now at Forma")
	a.do("PATCH", fmt.Sprintf("/api/opportunities/%d", stays), fmt.Sprintf(`{"opp_version":%s,"opp_amount":6000}`, a.version("opportunities", stays, "opp")), 200)
	a.do("PATCH", "/api/opportunities/100", fmt.Sprintf(`{"opp_version":%s,"opp_nextStep":"Call"}`, a.version("opportunities", 100, "opp")), 200)
	// An old link to somebody who is gone is no failure of the page.
	a.do("GET", "/move?resource=contacts&id=99999", "", 404)
}
