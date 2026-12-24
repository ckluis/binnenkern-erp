package erp_test

import (
	"os"
	"path/filepath"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// The saved workspace is from the version before inventory. It has to open
// with its documents unchanged and be ready to keep stock.
func TestUpgrade(t *testing.T) {
	apart(t)
	b, e := os.ReadFile("testdata/before-inventory.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/ledger"), "In balance", "Cost of sales", "Inventory")
	has(t, a.get("/orders/3"), "Delivered")
	has(t, a.get("/api/invoices/1"), `"inv_dlv_fk":null`)
	a.do("PATCH", "/api/products/8", `{"prd_version":2,"prd_stocked":true}`, 200)
	has(t, a.do("POST", "/api/actions/count_stock", `{"id":8,"version":3,"cnt_quantity":60,"cnt_price":780,"cnt_date":"2026-12-21","cnt_reason":"Opening count"}`, 200), `"prd_worth":46800`)
	// An order released before the upgrade is delivered in the new way.
	has(t, a.do("POST", "/api/actions/deliver_order", `{"id":6,"version":2,"dlv_date":"2026-12-21"}`, 200), `"sor_status":"Delivered"`)
	has(t, a.get("/orders/6"), "45 of 45", "DLV-1")
	a.stockAgrees()
	a = open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/api/products/8"), `"prd_onhand":15`)
	a.stockAgrees()
}
