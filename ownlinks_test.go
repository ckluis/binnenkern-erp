package erp_test

import (
	"fmt"
	"os"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// A company can add a link of its own to records that the application already
// ties to the same list. Its totals and rules go on with their own link.
func TestOwnLinksBesideThoseOfTheApp(t *testing.T) {
	apart(t)
	db := os.Getenv("BK_COMMERCE_DB")
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", DatabaseURL: db, InitDatabase: db != "", Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}}})
	a.token = "admin"
	was := a.get("/api/products")
	for _, x := range [][2]string{{"orders", "accounts"}, {"invoices", "accounts"}, {"works", "products"}, {"order_lines", "products"}, {"purchases", "suppliers"}} {
		a.do("POST", "/api/own-fields", fmt.Sprintf(`{"op":"add","resource":%q,"kind":"link","label":"Reference","to":%q}`, x[0], x[1]), 200)
	}
	if now := a.get("/api/products"); now != was {
		t.Error("the products changed because of links that a company added")
	}
}
