package erp_test

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

// Two accounts of one customer become one, with their orders, invoices and
// people, and what they owe together.
func TestMergeCustomers(t *testing.T) {
	apart(t)
	a := selling(t)
	a.token = "sales"
	var x map[string]any
	made := func(route, body, key string) int {
		t.Helper()
		if e := json.Unmarshal([]byte(a.do("POST", "/api/"+route, body, 200)), &x); e != nil {
			t.Fatal(e)
		}
		return int(x[key].(float64))
	}
	same := made("accounts", `{"acc_name":"Nortwind Inc.","acc_usr_owner_fk":1,"acc_city":"Boston","acc_taxid":"36-4400121"}`, "acc_id")
	other := made("accounts", `{"acc_name":"North Quay","acc_usr_owner_fk":1,"acc_currency":"EUR"}`, "acc_id")
	first := a.one("/api/contacts/201")
	person := made("contacts", fmt.Sprintf(`{"con_name":"Somebody","con_acc_fk":%d,"con_usr_owner_fk":1,"con_email":%q}`, same, first["con_email"]), "con_id")
	deal := made("opportunities", fmt.Sprintf(`{"opp_name":"More trucks","opp_acc_fk":%d,"opp_con_fk":%d,"opp_amount":5000,"opp_stage":"discovery","opp_usr_owner_fk":1}`, same, person), "opp_id")
	page := a.get("/merge?resource=accounts")
	has(t, page, "Duplicate accounts", "Nortwind Inc.", fmt.Sprintf("keep=1&amp;other=%d", same))
	if strings.Contains(page, "North Quay") {
		t.Error("a different name looks like a duplicate")
	}
	has(t, a.get(fmt.Sprintf("/accounts/%d", same)), "This may be the same", "Northwind")
	has(t, a.get("/accounts/1"), "/merge?resource=accounts&amp;keep=1")
	has(t, a.get("/merge?resource=accounts&keep=1"), "Which account is the same?", "Probably these", "Nortwind Inc.")
	has(t, a.get(fmt.Sprintf("/merge?resource=accounts&keep=1&opp_acc_fk=%d", same)), "Make one account of two", `name="take.acc_city" value="other"`, "Chicago", "Boston", "Merge into ACC-1", "<b>1</b> contact")
	has(t, a.get(fmt.Sprintf("/merge?resource=accounts&keep=1&other=%d", other)), "different currency, so they stay apart")
	// People of two accounts belong together only once the accounts do.
	has(t, a.get(fmt.Sprintf("/merge?resource=contacts&keep=201&other=%d", person)), "different account, so they stay apart")

	owed := a.one("/api/accounts/1")["acc_ordered"]
	merge := func(route, prefix string, keep, other int, status int) string {
		t.Helper()
		return a.do("POST", "/api/merges/"+route, fmt.Sprintf(`{"keep":%d,"other":%d,"keep_version":%s,"other_version":%s}`, keep, other, a.version(route, keep, prefix), a.version(route, other, prefix)), status)
	}
	a.token = "ops"
	a.do("GET", "/api/merges/accounts", "", 403)
	a.do("GET", "/merge?resource=accounts", "", 404)
	a.token = "sales"
	merge("accounts", "acc", 1, same, 200)
	if x := a.one("/api/accounts/1"); x["acc_city"] != "Chicago" || x["acc_ordered"] != owed {
		t.Error(x)
	}
	merge("contacts", "con", 201, person, 200)
	if x := a.one(fmt.Sprintf("/api/opportunities/%d", deal)); x["opp_acc_fk"] != 1.0 || x["opp_con_fk"] != 201.0 {
		t.Error(x)
	}
	has(t, a.get("/accounts/1?tab=activity"), fmt.Sprintf("Merged ACC-%d into ACC-1", same))
	has(t, a.get("/merge?resource=accounts"), "No duplicates found")

	// A customer with a whole history of documents moves as well, also what is
	// posted in a month that is closed.
	a.token = "admin"
	was := [2]map[string]any{a.one("/api/accounts/1"), a.one("/api/accounts/2")}
	merge("accounts", "acc", 1, 2, 200)
	now := a.one("/api/accounts/1")
	for _, key := range []string{"acc_owed", "acc_ordered", "acc_ahead"} {
		if math.Abs(now[key].(float64)-was[0][key].(float64)-was[1][key].(float64)) > 0.001 {
			t.Error(key, now[key], was[0][key], was[1][key])
		}
	}
	for _, route := range []string{"orders:sor", "invoices:inv", "payments:pay", "deliveries:dlv", "movements:mov", "projects:prj"} {
		name, prefix, _ := strings.Cut(route, ":")
		for _, x := range a.list(name) {
			if x[prefix+"_acc_fk"] == 2.0 {
				t.Error(name, x[prefix+"_id"], "stayed behind")
			}
		}
	}
	has(t, a.get("/aging/1"), "Northwind")
	a.do("GET", "/accounts/2", "", 302)
}
