package erp_test

import (
	"fmt"
	"strings"
	"testing"
)

// The jacket comes in four sizes and two colors, and six of them are products.
const jacket, jacketSmallYellow = 1, 21

func TestVariants(t *testing.T) {
	a, as := trade(t)
	as("admin")
	made := fmt.Sprintf("/api/combinations/families/%d", jacket)
	has(t, a.get(made), `"Missing":2`)
	has(t, a.get(fmt.Sprintf("/families/%d", jacket)), "Hi-vis jacket", "2 more possible", "Make chosen variants", "Extra")
	a.do("POST", made, `{"Make":["4-5"]}`, 200)
	has(t, a.get(made), `"Missing":1`)
	id := a.last("products", "prd")
	a.holds("products", id, map[string]any{"prd_name": "Hi-vis jacket, XL, Yellow", "prd_code": "HIVIS-XL-YEL", "prd_price": 64, "prd_cost": 27.5, "prd_pgr_fk": 3, "prd_stocked": true})

	// The same combination cannot be there twice, and a value belongs to its own
	// choice.
	a.do("POST", "/api/products", fmt.Sprintf(`{"prd_fam_fk":%d,"prd_opv_one_fk":4,"prd_opv_two_fk":5}`, jacket), 422)
	a.do("POST", "/api/products", fmt.Sprintf(`{"prd_fam_fk":%d,"prd_opv_one_fk":5,"prd_opv_two_fk":4}`, jacket), 422)

	// Another name for a value leaves the products as they are.
	values := a.row("options", 1)
	if n := len(values["option_values"].([]any)); n != 4 {
		t.Fatal(n, values)
	}
}

func TestFamilyPrices(t *testing.T) {
	a, as := trade(t)
	as("admin")
	price := func() any {
		t.Helper()
		id := a.add("orders", fmt.Sprintf(`{"sor_name":"Jackets","sor_acc_fk":3,"sor_prl_fk":1,"sor_booked":"2026-12-22","order_lines":[{"sol_prd_fk":%d,"sol_quantity":3}]}`, jacketSmallYellow))
		return a.firstLine("orders", id, "order_lines")["sol_price"]
	}
	if p := price(); p != 52.0 {
		t.Fatalf("a dealer pays %v", p)
	}
	// A price for one product goes before that of its family.
	a.add("prices", fmt.Sprintf(`{"prc_prl_fk":1,"prc_prd_fk":%d,"prc_price":50,"prc_from":"2026-01-01"}`, jacketSmallYellow))
	if p := price(); p != 50.0 {
		t.Fatalf("the price of the product is %v", p)
	}
}

func TestVariantsPerRole(t *testing.T) {
	a, as := trade(t)
	for who, may := range map[string]int{"buyer": 403, "sales": 403, "ops": 403, "admin": 200} {
		as(who)
		has(t, a.get("/families/1"), "Hi-vis jacket")
		a.do("POST", "/api/combinations/families/1", `{"Make":["4-5"]}`, may)
	}
	// Sales looks and orders, and gets no box to tick.
	as("sales")
	if page := a.get("/families/1"); strings.Contains(page, "Make chosen") {
		t.Fatal("sales may make variants")
	}
	has(t, a.get("/families/1?take=1"), "data-fill", "free")
	has(t, a.get("/create?resource=orders"), "Add from a family")
}
