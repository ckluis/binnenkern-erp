package erp_test

import (
	"os"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// A form for a customer, a supplier, a lead, a product or somebody who applies
// tells when there is one like it.
func TestLikeThis(t *testing.T) {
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
	for _, x := range []string{"admin", "sales", "buyer"} {
		o.Identities = append(o.Identities, bk.Identity{Login: x, User: 1, Role: x, Secret: x})
	}
	a := open(t, o)
	a.token = "admin"
	for _, route := range []string{"accounts", "contacts", "leads", "suppliers", "products", "applicants", "employees"} {
		has(t, a.get("/create?resource="+route), `data-alike="`+route+`"`)
	}
	without(t, a.get("/create?resource=orders"), "data-alike")
	has(t, a.do("POST", "/api/alike/accounts", `{"values":{"acc_name":"harbor foods LTD"}}`, 200), `"number":"ACC-2"`)
	a.token = "buyer"
	has(t, a.get("/create?resource=suppliers"), `data-alike="suppliers"`)
	a.do("POST", "/api/alike/accounts", `{"values":{"acc_name":"harbor foods"}}`, 404)
}
