package erp_test

import (
	"encoding/json"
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

// A shop from before gift cards has ways to pay of its own, and returns whose
// price is above the one of today. It opens, and keeps both as they were.
func TestUpgradeOfTheTill(t *testing.T) {
	apart(t)
	file := filepath.Join(t.TempDir(), "state.json")
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file}
	a := open(t, o)
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":200}`, 200)
	a.do("POST", "/api/sales?then=pay_sale", `{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":8,"tsn_quantity":1}],"sale_payments":[{"tsp_tnd_fk":2,"tsp_amount":1212.4}]}`, 200)
	a.do("POST", "/api/actions/return_sale", `{"id":1,"version":`+plainNumber(a.one("/api/sales/1")["tsl_version"])+`,"trt_shf_fk":1,"trt_tnd_fk":2,"trt_name":"Too small","sale_return_lines":[{"trl_tsn_fk":1,"trl_quantity":1,"trl_shelf":1}]}`, 200)
	a.do("PATCH", "/api/products/8", `{"prd_version":`+plainNumber(a.one("/api/products/8")["prd_version"])+`,"prd_price":900}`, 200)

	raw, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	var state map[string]any
	if e = json.Unmarshal(raw, &state); e != nil {
		t.Fatal(e)
	}
	rows := state["rows"].(map[string]any)
	forgets := func(route string, keys ...string) {
		for _, x := range rows[route].([]any) {
			for _, k := range keys {
				delete(x.(map[string]any), k)
			}
		}
	}
	forgets("tenders", "gift", "points", "offline")
	forgets("sale_returns", "loose", "most", "before", "ask", "ready", "right", "gift", "known", "member", "way_points")
	forgets("sale_return_lines", "most", "room", "loose", "counter", "sold", "goods")
	rows["tenders"] = append(rows["tenders"].([]any)[:2], map[string]any{"id": 3, "version": 1, "name": "Gift card", "drawer": false, "lac_fk": 1050, "position": 10, "active": true}, map[string]any{"id": 4, "version": 1, "name": "Voucher", "drawer": false, "lac_fk": 1050, "position": 11, "active": true})
	if raw, e = json.Marshal(state); e != nil {
		t.Fatal(e)
	}
	o.File = filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(o.File, raw, 0o600); e != nil {
		t.Fatal(e)
	}
	a = open(t, o)
	for id, want := range map[string][3]any{"1": {"Cash", false, false}, "3": {"Gift card", false, false}, "4": {"Voucher", false, false}, "101": {"Gift card 2", true, false}, "102": {"Loyalty points", false, true}} {
		if x := a.one("/api/tenders/" + id); x["tnd_name"] != want[0] || x["tnd_gift"] != want[1] || x["tnd_points"] != want[2] {
			t.Error(x)
		}
	}
	a.amounts("/api/sale_returns/1", map[string]float64{"trt_loose": 0, "trt_amount": 1212.4})
	a.amounts("/api/shifts/1", map[string]float64{"shf_loose": 0, "shf_refunds": 1212.4})
}
