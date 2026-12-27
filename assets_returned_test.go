package erp_test

import (
	"fmt"
	"testing"
)

// carries compares fields of a record.
func (a *suite) carries(route, id string, want map[string]any) {
	a.t.Helper()
	x := a.entry(route, id)
	for k, v := range want {
		if n, ok := v.(int); ok {
			v = float64(n)
		}
		if x[k] != v {
			a.t.Fatalf("%s of %s %s is %v, wanted %v", k, route, id, x[k], v)
		}
	}
}

// An asset goes back to its supplier: the bill is lowered as with any return,
// and the asset leaves the books. Taking it back undoes both.
func TestAssetsReturned(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	x := a.entry("products", "2")
	a.do("PATCH", "/api/products/2", fmt.Sprintf(`{"prd_version":%v,"prd_asc_fk":4,"prd_lac_buy_fk":1500}`, x["prd_version"]), 200)
	buy := func() (receipt, asset string) {
		a.token = "admin"
		order := ownID(t, "pur", a.do("POST", "/api/purchases", `{"pur_name":"Laptops","pur_sup_fk":6,"purchase_lines":[{"pul_prd_fk":2,"pul_quantity":2,"pul_price":1500},{"pul_name":"Bags","pul_quantity":2,"pul_price":40}]}`, 200))
		a.token = "buyer"
		a.perform("approve_purchase", "purchases", order, "", 200)
		a.token = "ops"
		a.perform("receive_purchase", "purchases", order, `,"rcp_date":"2026-12-22"`, 200)
		a.token = "admin"
		return a.newest("receipts", "rcp_id"), a.newest("assets", "ast_id")
	}
	receipt, asset := buy()
	bill := fmt.Sprint(a.entry("receipts", receipt)["rcp_bil_fk"])
	if bill == "<nil>" {
		bill = a.newest("bills", "bil_id")
	}
	before := a.entry("bills", bill)["bil_balance"].(float64)

	// Not used yet, and broken on arrival. Nothing is lost on it.
	a.token = "buyer"
	a.perform("return_asset", "assets", asset, `,"ret_date":"2026-12-23"`, 422)
	has(t, a.perform("return_asset/preview", "assets", asset, `,"ret_date":"2026-12-23","ret_reason":"Broken screens"`, 200), "$3,000.00")
	a.perform("return_asset", "assets", asset, `,"ret_date":"2026-12-23","ret_reason":"Broken screens"`, 200)
	a.token = "admin"
	back := a.newest("returns", "ret_id")
	a.carries("assets", asset, map[string]any{"ast_status": "Returned", "ast_cost": 0, "ast_waiting": 0, "ast_value": 0})
	a.carries("returns", back, map[string]any{"ret_subtotal": 3000, "ret_ast_fk": num64(asset), "ret_status": "Posted"})
	gone := a.newest("disposals", "dsp_id")
	a.carries("disposals", gone, map[string]any{"dsp_kind": "Returned", "dsp_price": 3000, "dsp_value": 3000, "dsp_result": 0, "dsp_ret_fk": num64(back)})
	if now := a.entry("bills", bill)["bil_balance"].(float64); cents(before-now) != cents(a.entry("returns", back)["ret_amount"].(float64)) {
		t.Fatal(before, now)
	}
	a.assetsAgree()
	a.do("PATCH", "/api/assets/"+asset, fmt.Sprintf(`{"ast_version":%v,"ast_status":"Draft"}`, a.entry("assets", asset)["ast_version"]), 422)
	a.perform("return_asset", "assets", asset, `,"ret_date":"2026-12-23","ret_reason":"Again"`, 409)
	// Taking it back puts it where it was.
	a.perform("undo_return", "returns", back, "", 200)
	a.carries("assets", asset, map[string]any{"ast_status": "Draft", "ast_waiting": 3000, "ast_price": 3000})
	a.carries("disposals", gone, map[string]any{"dsp_status": "Taken back"})
	a.carries("bills", bill, map[string]any{"bil_balance": before})
	a.assetsAgree()

	// In use for some days, with a person. The wear comes back as a gain.
	a.perform("start_asset", "assets", asset, `,"asm_date":"2026-12-01","asm_usr_fk":2`, 200)
	a.assetsAgree()
	a.perform("return_asset", "assets", asset, `,"ret_date":"2026-12-23","ret_reason":"Too slow"`, 200)
	gone = a.newest("disposals", "dsp_id")
	left := a.entry("disposals", gone)
	if worn := left["dsp_worn"].(float64); worn <= 0 || left["dsp_result"] != worn || left["dsp_cost"] != 3000.0 {
		t.Fatal(left)
	}
	a.carries("assets", asset, map[string]any{"ast_status": "Returned", "ast_usr_fk": nil, "ast_value": 0})
	if n := len(a.planned("asset_parts", "asp_ast_fk", asset)); n != 0 {
		t.Fatalf("%d parts are planned for an asset that left", n)
	}
	a.assetsAgree()
	back = a.newest("returns", "ret_id")
	a.perform("undo_return", "returns", back, "", 200)
	a.carries("assets", asset, map[string]any{"ast_status": "In use", "ast_usr_fk": 2, "ast_cost": 3000, "ast_depreciated": left["dsp_worn"]})
	if len(a.planned("asset_parts", "asp_ast_fk", asset)) == 0 {
		t.Fatal("nothing is planned for an asset that came back")
	}
	a.assetsAgree()

	// One of the two goes back after it was split off, the other one stays.
	a.perform("split_asset", "assets", asset, `,"ast_quantity":1,"ast_name":"Second laptop"`, 200)
	second := a.newest("assets", "ast_id")
	if second == asset {
		t.Fatal("nothing was split off")
	}
	a.assetsAgree()
	a.perform("return_asset", "assets", second, `,"ret_date":"2026-12-23","ret_reason":"One too many"`, 200)
	a.carries("returns", a.newest("returns", "ret_id"), map[string]any{"ret_subtotal": 1500})
	a.assetsAgree()
	// The receipt itself only takes back what is not in the register.
	a.perform("return_receipt", "receipts", receipt, `,"ret_date":"2026-12-23","ret_reason":"Wrong bags"`, 200)
	a.carries("returns", a.newest("returns", "ret_id"), map[string]any{"ret_subtotal": 80})
	a.assetsAgree()
	a.perform("return_asset", "assets", asset, `,"ret_date":"2026-12-23","ret_reason":"The other one too"`, 200)
	a.carries("returns", a.newest("returns", "ret_id"), map[string]any{"ret_subtotal": 1500})
	a.carries("bills", bill, map[string]any{"bil_balance": 0, "bil_status": "Credited"})
	a.assetsAgree()

	// Entered with a bill of its own, and paid before it goes back.
	bill = ownID(t, "bil", a.do("POST", "/api/bills", `{"bil_name":"Forklift","bil_sup_fk":7,"bil_date":"2026-12-20","bill_lines":[{"bll_name":"Electric forklift","bll_asc_fk":1,"bll_quantity":1,"bll_price":24000},{"bll_name":"Delivery","bll_quantity":1,"bll_price":300}]}`, 200))
	a.perform("post_bill", "bills", bill, "", 200)
	asset = a.newest("assets", "ast_id")
	a.perform("start_asset", "assets", asset, `,"asm_date":"2026-12-20"`, 200)
	owes := a.entry("bills", bill)["bil_balance"].(float64)
	a.perform("return_asset", "assets", asset, `,"ret_date":"2026-12-23","ret_reason":"Too heavy for the floor"`, 200)
	back = a.newest("returns", "ret_id")
	a.carries("returns", back, map[string]any{"ret_subtotal": 24000, "ret_rcp_fk": nil})
	if now := a.entry("bills", bill)["bil_balance"].(float64); cents(owes-now) != cents(a.entry("returns", back)["ret_amount"].(float64)) {
		t.Fatal(owes, now)
	}
	a.assetsAgree()
	a.perform("undo_return", "returns", back, "", 200)
	a.carries("bills", bill, map[string]any{"bil_balance": owes})
	a.assetsAgree()

	// The purchase of an older one is not known here.
	refused := a.perform("return_asset", "assets", "1", `,"ret_date":"2026-12-23","ret_reason":"Old"`, 409)
	has(t, refused, "The purchase of this asset is not known here")
}

func num64(id string) float64 {
	var n float64
	fmt.Sscan(id, &n)
	return n
}

// Tax has a plan of its own beside the books. It never touches the ledger.
func TestAssetsForTax(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "finance"
	x := a.entry("asset_categories", "1")
	a.do("PATCH", "/api/asset_categories/1", fmt.Sprintf(`{"asc_version":%v,"asc_tax_method":"Straight line","asc_tax_months":24,"asc_tax_every":"Month"}`, x["asc_version"]), 200)
	asset := ownID(t, "ast", a.do("POST", "/api/assets", `{"ast_name":"Compressors","ast_asc_fk":1,"ast_quantity":2,"ast_price":4800,"ast_bought":"2026-07-01","ast_start":"2026-07-01","ast_worn":480,"ast_through":"2026-11-30","ast_tax_start":1000,"ast_tax_through":"2026-11-30"}`, 200))
	a.carries("assets", asset, map[string]any{"ast_tax_method": "Straight line", "ast_tax_months": 24, "ast_tax_every": "Month"})
	a.perform("start_asset", "assets", asset, `,"asm_date":"2026-07-01"`, 200)
	// 3,800 is left for 19 months of tax, 4,320 for 55 months of the books.
	a.carries("assets", asset, map[string]any{"ast_value": 4320, "ast_tax_value": 3800, "ast_tax_worn": 1000, "ast_tax_next": "2026-12-31", "ast_tax_part": 200, "ast_tax_end": "2028-06-30", "ast_tax_gap": -520})
	a.assetsAgree()
	next := func() string {
		for _, x := range a.rows("asset_tax_parts") {
			if fmt.Sprint(x["atx_ast_fk"]) == asset && x["atx_first"] == true {
				return fmt.Sprint(x["atx_id"])
			}
		}
		t.Fatal("nothing is planned for tax")
		return ""
	}
	entries := len(a.rows("postings"))
	a.perform("book_tax_depreciation", "asset_tax_parts", next(), "", 200)
	if n := len(a.rows("postings")); n != entries {
		t.Fatal("tax depreciation went to the ledger")
	}
	a.carries("assets", asset, map[string]any{"ast_value": 4320, "ast_tax_value": 3600, "ast_tax_next": "2027-01-31"})
	a.assetsAgree()
	// A lower value in the books does not change the plan for tax.
	a.perform("revalue_asset", "assets", asset, `,"asv_date":"2026-12-22","asv_value":4000,"asv_reason":"Damaged"`, 200)
	a.carries("assets", asset, map[string]any{"ast_value": 4000, "ast_tax_value": 3600, "ast_tax_part": 200})
	// Half of it goes along with a part.
	a.perform("split_asset", "assets", asset, `,"ast_quantity":1,"ast_name":"Second compressor"`, 200)
	second := a.newest("assets", "ast_id")
	for _, id := range []string{asset, second} {
		a.carries("assets", id, map[string]any{"ast_value": 2000, "ast_tax_value": 1800, "ast_tax_worn": 600, "ast_tax_part": 100, "ast_tax_next": "2027-01-31"})
	}
	a.assetsAgree()
	// Sold for the same price, the profit for tax is another one.
	a.perform("sell_asset", "assets", second, `,"dsp_date":"2026-12-31","dsp_price":2500,"dsp_acc_fk":1,"dsp_txc_fk":1`, 200)
	gone := a.entry("disposals", a.newest("disposals", "dsp_id"))
	if gone["dsp_tax_value"] != 1800.0 || gone["dsp_tax_result"] != 700.0 {
		t.Fatal(gone)
	}
	a.carries("assets", second, map[string]any{"ast_tax_value": 0, "ast_tax_worn": 0, "ast_tax_next": nil})
	a.assetsAgree()
	// In the middle of a month, tax counts through the last day too.
	a.perform("scrap_asset", "assets", asset, `,"dsp_date":"2027-01-15","dsp_reason":"Worn out"`, 200)
	gone = a.entry("disposals", a.newest("disposals", "dsp_id"))
	if v := gone["dsp_tax_value"].(float64); v >= 1800 || v <= 1700 {
		t.Fatal(gone)
	}
	a.assetsAgree()
	// Without a plan of its own, tax follows the books.
	x = a.entry("assets", "1")
	if x["ast_tax_value"] != x["ast_value"] || x["ast_tax_gap"] != 0.0 || x["ast_tax_next"] != nil {
		t.Fatal(x)
	}
}

// A count goes past every asset in use. Finishing it moves what was somewhere
// else, and names what nobody found.
func TestAssetCounts(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "make"
	count := ownID(t, "aco", a.do("POST", "/api/asset_counts", `{"aco_name":"December","aco_date":"2026-12-22"}`, 200))
	using := map[string]map[string]any{}
	for _, x := range a.rows("assets") {
		if x["ast_status"] == "In use" {
			using[fmt.Sprint(x["ast_id"])] = x
		}
	}
	a.perform("start_asset_count", "asset_counts", count, "", 200)
	a.carries("asset_counts", count, map[string]any{"aco_status": "Counting", "aco_all": len(using), "aco_open": len(using)})
	items := map[string]string{}
	for _, x := range a.rows("asset_count_items") {
		if fmt.Sprint(x["aci_aco_fk"]) == count {
			items[fmt.Sprint(x["aci_ast_fk"])] = fmt.Sprint(x["aci_id"])
		}
	}
	if len(items) != len(using) {
		t.Fatal(items)
	}
	a.do("PATCH", "/api/asset_count_items/"+items["1"], fmt.Sprintf(`{"aci_version":%v,"aci_status":"Found"}`, a.entry("asset_count_items", items["1"])["aci_version"]), 403)
	refused := a.perform("finish_asset_count", "asset_counts", count, "", 409)
	has(t, refused, "Some assets are not counted yet")
	for id, item := range items {
		if id != "2" && id != "3" && id != "4" {
			a.perform("found_asset", "asset_count_items", item, "", 200)
		}
	}
	a.token = "ops"
	a.perform("found_elsewhere", "asset_count_items", items["2"], `,"aci_loc_here_fk":1,"aci_usr_fk":3,"aci_quantity":1`, 200)
	a.perform("lost_asset", "asset_count_items", items["3"], `,"aci_note":"Nobody knows"`, 200)
	a.perform("found_asset", "asset_count_items", items["4"], "", 200)
	a.perform("recount_asset", "asset_count_items", items["4"], "", 200)
	a.carries("asset_count_items", items["4"], map[string]any{"aci_status": "Not counted", "aci_quantity": nil, "aci_counted": nil})
	a.perform("lost_asset", "asset_count_items", items["4"], "", 200)
	a.carries("asset_counts", count, map[string]any{"aco_open": 0, "aco_moved": 1, "aco_missing": 2})
	moves := len(a.rows("asset_moves"))
	a.perform("finish_asset_count", "asset_counts", count, "", 200)
	if n := len(a.rows("asset_moves")); n != moves+1 {
		t.Fatalf("%d moves for one asset at another place", n-moves)
	}
	a.carries("assets", "2", map[string]any{"ast_loc_fk": 1, "ast_usr_fk": 3, "ast_seen": "2026-12-22", "ast_lost": nil})
	a.carries("assets", "3", map[string]any{"ast_lost": "2026-12-22", "ast_seen": nil, "ast_loc_fk": using["3"]["ast_loc_fk"]})
	a.perform("found_asset", "asset_count_items", items["3"], "", 409)
	// Somebody finds it after all. It had moved before, and can move again.
	a.perform("move_asset", "assets", "3", `,"asm_date":"2026-12-23","asm_loc_fk":1`, 200)
	a.perform("move_asset", "assets", "3", `,"asm_date":"2026-12-24","asm_loc_fk":3`, 200)
	a.carries("assets", "3", map[string]any{"ast_lost": nil, "ast_loc_fk": 3})
	a.token = "finance"
	a.assetsAgree()

	// One place only, and an asset that is sold while somebody counts.
	place := fmt.Sprint(a.entry("assets", "1")["ast_loc_fk"])
	there := 0
	for _, x := range a.rows("assets") {
		if x["ast_status"] == "In use" && fmt.Sprint(x["ast_loc_fk"]) == place {
			there++
		}
	}
	count = ownID(t, "aco", a.do("POST", "/api/asset_counts", `{"aco_name":"Workshop","aco_loc_fk":`+place+`}`, 200))
	a.perform("start_asset_count", "asset_counts", count, "", 200)
	a.carries("asset_counts", count, map[string]any{"aco_all": there})
	a.perform("scrap_asset", "assets", "1", `,"dsp_date":"2026-12-23","dsp_reason":"Broken"`, 200)
	a.carries("asset_counts", count, map[string]any{"aco_all": there - 1, "aco_open": there - 1})
	a.perform("cancel_asset_count", "asset_counts", count, "", 200)
	a.token = "sales"
	a.do("GET", "/api/asset_counts", "", 404)
}
