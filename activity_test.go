package erp_test

import (
	"os"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Every record says who changed what. A cashier who opens a product does not
// read there what it costs.
func TestActivity(t *testing.T) {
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
		{Login: "seller", User: 1, Role: "sales", Secret: "sales"},
		{Login: "counter", User: 2, Role: "cashier", Secret: "till"},
	}
	a := open(t, o)
	activity := func(path string) string {
		_, text, ok := strings.Cut(a.get(path), `id="activity"`)
		if !ok {
			t.Fatalf("no activity on %s", path)
		}
		return text
	}
	a.token = "admin"
	a.do("PATCH", "/api/products/6", `{"prd_version":`+a.version("products", 6, "prd")+`,"prd_cost":77.25}`, 200)
	has(t, activity("/products/6"), "Alex Morgan", "Updated", "$77.25", "→")
	a.token = "till"
	if text := activity("/products/6"); strings.Contains(text, "77.25") || strings.Contains(text, "Alex Morgan") {
		t.Fatal("a cashier reads what a product costs")
	}
	a.token = "admin"
	a.do("PATCH", "/api/products/6", `{"prd_version":`+a.version("products", 6, "prd")+`,"prd_price":151.75}`, 200)
	a.token = "till"
	has(t, activity("/products/6"), "Alex Morgan", "$149.50", "$151.75")

	// An order tells about its lines, and an action is one entry with its result.
	a.token = "sales"
	a.do("PATCH", "/api/orders/5", `{"sor_version":`+a.version("orders", 5, "sor")+`,"sor_reference":"PO-7731","order_lines":[{"sol_id":12,"sol_prd_fk":6,"sol_quantity":122,"sol_price":144.5},{"sol_prd_fk":3,"sol_quantity":4}]}`, 200)
	text := activity("/orders/5")
	has(t, text, "PO-7731", "Temperature sensor · Quantity", "120", "122", "$144.50", "<b>Added</b> Installation", "<b>Removed</b> <s>Sensor gateway")
	a.do("POST", "/api/actions/book_order", `{"id":5,"version":`+a.version("orders", 5, "sor")+`}`, 200)
	has(t, activity("/orders/5"), "Book order", "Draft", "Booked")
}
