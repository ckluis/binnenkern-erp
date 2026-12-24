package erp_test

import (
	"fmt"
	"testing"
)

// The tablet usually comes from Ridgeline, and others sell it too.
func TestSeveralSuppliers(t *testing.T) {
	a, as := trade(t)
	as("buyer")
	const tablet, usual, other = 8, 6, 1
	start := a.onhand(tablet)
	theirs := a.add("supplier_prices", fmt.Sprintf(`{"spr_sup_fk":%d,"spr_prd_fk":%d,"spr_least":10,"spr_price":760,"spr_code":"CE-8","spr_from":"2026-01-01"}`, other, tablet))
	a.add("supplier_prices", fmt.Sprintf(`{"spr_sup_fk":%d,"spr_prd_fk":%d,"spr_least":10,"spr_price":780,"spr_from":"2026-01-01"}`, usual, tablet))

	// Each purchase takes the price of its own supplier, from its own quantity.
	buy := func(supplier, quantity int, price float64) int {
		t.Helper()
		id := a.add("purchases", fmt.Sprintf(`{"pur_name":"Tablets","pur_sup_fk":%d,"purchase_lines":[{"pul_prd_fk":%d,"pul_quantity":%d}]}`, supplier, tablet, quantity))
		if x := a.firstLine("purchases", id, "purchase_lines"); x["pul_price"] != price {
			t.Errorf("%d tablets of supplier %d cost %v each, not %v", quantity, supplier, x["pul_price"], price)
		}
		return id
	}
	buy(usual, 10, 780)
	buy(other, 9, 795)
	pur := buy(other, 10, 760)

	// The goods arrive and are paid at that price.
	as("admin")
	a.does("approve_purchase", "purchases", pur, "", 200)
	line := a.firstLine("purchases", pur, "purchase_lines")
	a.does("receive_purchase", "purchases", pur, fmt.Sprintf(`"rcp_date":"2026-12-22","rcp_reference":"CE-1","receipt_lines":[{"rcl_pul_fk":%v,"rcl_quantity":10}]`, line["pul_id"]), 200)
	if n := a.onhand(tablet); n != start+10 {
		t.Errorf("%v tablets are there, not %v", n, start+10)
	}
	bill := a.row("bills", a.last("bills", "bil"))
	if bill["bil_sup_fk"] != float64(other) || bill["bil_subtotal"] != 7600.0 {
		t.Error("the bill is not what the other supplier asks:", bill)
	}
	a.placesAgree()

	// The usual supplier can change while everybody's prices stay.
	a.do("PATCH", fmt.Sprintf("/api/products/%d", tablet), fmt.Sprintf(`{"prd_version":%v,"prd_sup_fk":%d}`, a.row("products", tablet)["prd_version"], other), 200)
	buy(usual, 10, 780)

	// A unit of another product is still refused.
	price := a.row("supplier_prices", theirs)
	a.do("PATCH", fmt.Sprintf("/api/supplier_prices/%d", theirs), fmt.Sprintf(`{"spr_version":%v,"spr_pun_fk":%d}`, price["spr_version"], dockCase), 422)

	// Somebody other than the seller can look after an asset, and answer for a
	// problem with goods that usually come from another supplier.
	a.add("asset_plans", `{"apl_name":"Yearly service","apl_ast_fk":1,"apl_every":"Year","apl_sup_fk":2}`)
	a.add("problems", fmt.Sprintf(`{"prb_name":"Scratched on arrival","prb_prd_fk":%d,"prb_sup_fk":%d}`, tablet, usual))
}
