package erp_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// assetsAgree checks that the register matches the ledger: the cost, the
// depreciation so far, costs that were paid ahead and income that came early.
func (a *suite) assetsAgree() {
	a.t.Helper()
	ledger := map[float64]float64{}
	for _, x := range a.rows("posting_lines") {
		ledger[x["jln_lac_fk"].(float64)] += x["jln_change"].(float64)
	}
	cost, worn, ahead, early := 0.0, 0.0, 0.0, 0.0
	entries := map[any]float64{}
	for _, x := range a.rows("asset_entries") {
		entries[x["ase_ast_fk"]] += x["ase_change"].(float64)
	}
	for _, x := range a.rows("assets") {
		cost += x["ast_cost"].(float64) + x["ast_waiting"].(float64)
		worn += x["ast_depreciated"].(float64)
		if math.Abs(entries[x["ast_id"]]-x["ast_value"].(float64)) > .001 {
			a.t.Fatalf("%v is worth %v, its entries add up to %v", x["ast_name"], x["ast_value"], entries[x["ast_id"]])
		}
	}
	for _, x := range a.rows("deferrals") {
		if x["dfr_kind"] == "Cost" {
			ahead += x["dfr_left"].(float64)
		} else {
			early += x["dfr_left"].(float64)
		}
	}
	for account, want := range map[float64]float64{1500: cost, 1590: -worn, 1400: ahead, 2400: -early} {
		if math.Abs(ledger[account]-want) > .005 {
			a.t.Fatalf("account %v has %.2f, the register says %.2f", account, ledger[account], want)
		}
	}
	a.statementsAgree()
}

func (a *suite) entry(route, id string) map[string]any {
	a.t.Helper()
	for _, x := range a.rows(route) {
		for k, v := range x {
			if len(k) == 6 && k[3:] == "_id" && fmt.Sprint(v) == id {
				return x
			}
		}
	}
	a.t.Fatalf("no %s %s", route, id)
	return nil
}

func (a *suite) planned(route, link, id string) (out []map[string]any) {
	p := link[:3]
	for _, x := range a.rows(route) {
		if fmt.Sprint(x[link]) == id && x[p+"_status"] == "Planned" {
			out = append(out, x)
		}
	}
	return out
}

func TestAssets(t *testing.T) {
	apart(t)
	a := openQuality(t)
	as := func(token string) { a.token = token }
	is := func(what string, got, want any) {
		t.Helper()
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("%s: %v, wanted %v", what, got, want)
		}
	}
	as("finance")
	a.assetsAgree()

	// An asset that is already in use brings its depreciation along.
	id := ownID(t, "ast", a.do("POST", "/api/assets", `{"ast_name":"Compressor","ast_asc_fk":1,"ast_price":6000,"ast_worn":2000,"ast_bought":"2024-12-01","ast_start":"2024-12-01","ast_through":"2026-11-30","ast_months":60,"ast_rest":400}`, 200))
	x := a.entry("assets", id)
	is("method from the category", x["ast_method"], "Straight line")
	is("draft plans", x["ast_next"], "2026-12-31")
	is("draft amount", x["ast_part"], 100)
	a.perform("start_asset", "assets", id, `,"asm_date":"2024-12-01","asm_loc_fk":2`, 200)
	x = a.entry("assets", id)
	is("value", x["ast_value"], 4000)
	is("place", x["ast_loc_fk"], 2)
	a.assetsAgree()
	a.do("PATCH", "/api/assets/"+id, fmt.Sprintf(`{"ast_version":%v,"ast_price":1}`, x["ast_version"]), 422)
	a.do("PATCH", "/api/assets/"+id, fmt.Sprintf(`{"ast_version":%v,"ast_months":48}`, x["ast_version"]), 200)
	is("shorter life", a.entry("assets", id)["ast_part"], 150)

	// The plan is booked part by part, and nobody writes it.
	parts := a.planned("asset_parts", "asp_ast_fk", id)
	is("parts", len(parts), 24)
	a.do("POST", "/api/asset_parts", `{"asp_ast_fk":1}`, 403)
	a.do("POST", "/api/asset_entries", `{"ase_ast_fk":1}`, 403)
	a.perform("book_depreciation", "asset_parts", fmt.Sprint(parts[1]["asp_id"]), "", 409)
	a.perform("book_depreciation", "asset_parts", fmt.Sprint(parts[0]["asp_id"]), "", 200)
	is("after one month", a.entry("assets", id)["ast_value"], 3850)
	a.assetsAgree()

	// A write-down, and a repair that makes it last longer.
	a.perform("revalue_asset", "assets", id, `,"asv_date":"2026-12-22","asv_value":2700,"asv_reason":"Rust"`, 200)
	is("written down", a.entry("assets", id)["ast_part"], 100)
	a.assetsAgree()
	as("make")
	a.perform("report_job", "assets", id, `,"job_name":"Valve sticks","job_kind":"Repair","job_stopped":true`, 200)
	job := a.newest("asset_jobs", "job_id")
	is("stands still", a.entry("assets", id)["ast_down"], 1)
	a.perform("take_job", "asset_jobs", job, "", 200)
	before := a.entry("products", "13")["prd_onhand"].(float64)
	a.perform("use_part", "asset_jobs", job, `,"jpa_prd_fk":13,"jpa_quantity":2,"jpa_whs_fk":1,"jpa_date":"2026-12-22"`, 200)
	is("parts leave the stock", a.entry("products", "13")["prd_onhand"], before-2)
	spent := a.entry("asset_jobs", job)["job_total"].(float64)
	as("finance")
	a.assetsAgree()
	a.perform("finish_job", "asset_jobs", job, `,"job_done":"2026-12-22","job_work":"New valve","job_cost":300,"job_adds":true,"job_months":12`, 200)
	x = a.entry("assets", id)
	is("improved", x["ast_value"], 2700+300+spent)
	is("longer", x["ast_life"], 60)
	is("runs again", x["ast_down"], 0)
	is("plan", len(a.planned("asset_parts", "asp_ast_fk", id)), 35)
	a.assetsAgree()
	a.perform("finish_job", "asset_jobs", job, `,"job_done":"2026-12-22"`, 409)

	// Moves keep who had it.
	a.perform("move_asset", "assets", "4", `,"asm_date":"2026-12-22","asm_usr_fk":3,"asm_reason":"New project"`, 200)
	move := a.entry("asset_moves", a.newest("asset_moves", "asm_id"))
	is("from", move["asm_usr_from_fk"], 2)
	is("holder", a.entry("assets", "4")["ast_usr_fk"], 3)

	// One laptop out of four, and nothing is lost to rounding.
	four := a.entry("assets", "5")
	a.perform("split_asset", "assets", "5", `,"ast_quantity":4,"ast_name":"All"`, 422)
	a.perform("split_asset", "assets", "5", `,"ast_quantity":1,"ast_name":"Laptop of Noah","ast_serial":"X1"`, 200)
	part, rest := a.entry("assets", a.newest("assets", "ast_id")), a.entry("assets", "5")
	is("cost", part["ast_cost"], 1300)
	is("left", rest["ast_quantity"], 3)
	is("value", math.Round((part["ast_value"].(float64)+rest["ast_value"].(float64))*100), math.Round(four["ast_value"].(float64)*100))
	is("same plan", len(a.planned("asset_parts", "asp_ast_fk", fmt.Sprint(part["ast_id"]))), len(a.planned("asset_parts", "asp_ast_fk", "5")))
	a.assetsAgree()

	// A sale books the days until then, and drafts the invoice.
	van := a.entry("assets", "3")
	a.perform("sell_asset", "assets", "3", `,"dsp_date":"2026-10-15","dsp_acc_fk":1,"dsp_price":30000,"dsp_txc_fk":1`, 422)
	a.perform("sell_asset", "assets", "3", `,"dsp_date":"2026-12-15","dsp_price":30000,"dsp_txc_fk":1`, 422)
	a.perform("sell_asset", "assets", "3", `,"dsp_date":"2026-12-15","dsp_acc_fk":1,"dsp_price":30000,"dsp_txc_fk":1`, 200)
	sale := a.entry("disposals", a.newest("disposals", "dsp_id"))
	is("booked until the sale", sale["dsp_value"], math.Round((van["ast_value"].(float64)-math.Round(500*15/31.*100)/100)*100)/100)
	is("result", sale["dsp_result"], math.Round((30000-sale["dsp_value"].(float64))*100)/100)
	is("gone", a.entry("assets", "3")["ast_value"], 0)
	is("no plan", len(a.planned("asset_parts", "asp_ast_fk", "3")), 0)
	a.assetsAgree()
	invoice := a.newest("invoices", "inv_id")
	is("for the sale", a.entry("invoices", invoice)["inv_dsp_fk"], sale["dsp_id"])
	a.perform("post_invoice", "invoices", invoice, "", 200)
	result := 0.0
	for _, l := range a.rows("posting_lines") {
		if l["jln_lac_fk"] == 4800.0 {
			result -= l["jln_change"].(float64)
		}
	}
	is("in the books", math.Round(result*100)/100, sale["dsp_result"])
	a.perform("scrap_asset", "assets", "6", `,"dsp_date":"2026-12-22","dsp_reason":"Broken axle"`, 200)
	a.assetsAgree()
	a.perform("remove_asset", "assets", "8", "", 200)
	a.assetsAgree()

	// Closed months are not booked again.
	as("make")
	a.perform("open_plan_job", "asset_plans", "1", "", 200)
	is("next time", a.entry("asset_plans", "1")["apl_next"], "2027-02-04")
	a.perform("cancel_job", "asset_jobs", a.newest("asset_jobs", "job_id"), "", 200)
	a.perform("open_plan_job", "asset_plans", "3", "", 409)
	a.perform("sell_asset", "assets", "1", `,"dsp_date":"2026-12-22","dsp_acc_fk":1,"dsp_price":1,"dsp_txc_fk":1`, 403)
	if _, ok := a.entry("assets", "1")["ast_value"]; ok {
		t.Fatal("production reads what the machine is worth")
	}
}

// Goods and bills with a category become assets.
func TestAssetsFromPurchases(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	x := a.entry("products", "2")
	a.do("PATCH", "/api/products/2", fmt.Sprintf(`{"prd_version":%v,"prd_asc_fk":4,"prd_lac_buy_fk":1500}`, x["prd_version"]), 200)
	order := ownID(t, "pur", a.do("POST", "/api/purchases", `{"pur_name":"Laptops","pur_sup_fk":6,"purchase_lines":[{"pul_prd_fk":2,"pul_quantity":2,"pul_price":1500},{"pul_name":"Bags","pul_quantity":2,"pul_price":40}]}`, 200))
	a.token = "buyer"
	a.perform("approve_purchase", "purchases", order, "", 200)
	a.token = "ops"
	a.perform("receive_purchase", "purchases", order, `,"rcp_date":"2026-12-22"`, 200)
	a.token = "admin"
	asset := a.entry("assets", a.newest("assets", "ast_id"))
	for k, want := range map[string]any{"ast_status": "Draft", "ast_quantity": 2.0, "ast_price": 3000.0, "ast_sup_fk": 6.0, "ast_waiting": 3000.0, "ast_months": 36.0, "ast_part": nil} {
		if want != nil && asset[k] != want {
			t.Fatalf("%s: %v, wanted %v", k, asset[k], want)
		}
	}
	a.assetsAgree()
	a.perform("start_asset", "assets", fmt.Sprint(asset["ast_id"]), `,"asm_date":"2027-01-01"`, 200)
	a.assetsAgree()

	bill := ownID(t, "bil", a.do("POST", "/api/bills", `{"bil_name":"Forklift","bil_sup_fk":7,"bil_date":"2026-12-20","bill_lines":[{"bll_name":"Electric forklift","bll_asc_fk":1,"bll_quantity":1,"bll_price":24000},{"bll_name":"Delivery","bll_quantity":1,"bll_price":300}]}`, 200))
	a.perform("post_bill", "bills", bill, "", 200)
	asset = a.entry("assets", a.newest("assets", "ast_id"))
	if asset["ast_price"] != 24000.0 || asset["ast_bought"] != "2026-12-20" {
		t.Fatal(asset)
	}
	a.assetsAgree()
	a.perform("start_asset", "assets", fmt.Sprint(asset["ast_id"]), `,"asm_date":"2026-12-20"`, 200)
	a.assetsAgree()
}

// Costs that were paid ahead and income that came early wait for their month.
func TestDeferrals(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "finance"
	a.assetsAgree()
	bill := ownID(t, "bil", a.do("POST", "/api/bills", `{"bil_name":"Software 2027","bil_sup_fk":3,"bil_date":"2026-12-16","bill_lines":[{"bll_name":"One year","bll_quantity":1,"bll_price":1200}]}`, 200))
	a.perform("post_bill", "bills", bill, "", 200)
	a.perform("spread_bill", "bills", bill, `,"dfr_amount":1300,"dfr_lac_fk":6000,"dfr_start":"2026-12-16","dfr_months":12`, 422)
	has(t, a.perform("spread_bill/preview", "bills", bill, `,"dfr_amount":1200,"dfr_lac_fk":6000,"dfr_start":"2026-12-16","dfr_months":12`, 200), `"$51.61"`, "Dec 31, 2026")
	a.perform("spread_bill", "bills", bill, `,"dfr_amount":1200,"dfr_lac_fk":6000,"dfr_start":"2026-12-16","dfr_months":12`, 200)
	a.assetsAgree()
	a.perform("void_bill", "bills", bill, "", 409)
	id := a.newest("deferrals", "dfr_id")
	x := a.entry("deferrals", id)
	if x["dfr_part"] != 51.61 || x["dfr_end"] != "2027-12-15" || len(a.planned("deferral_parts", "dfp_dfr_fk", id)) != 13 {
		t.Fatal(x)
	}
	a.perform("book_deferral", "deferral_parts", fmt.Sprint(a.planned("deferral_parts", "dfp_dfr_fk", id)[0]["dfp_id"]), "", 200)
	a.assetsAgree()
	a.perform("end_deferral", "deferrals", id, "", 200)
	if x = a.entry("deferrals", id); x["dfr_status"] != "Finished" || x["dfr_left"] != 0.0 {
		t.Fatal(x)
	}
	a.assetsAgree()

	invoice := ownID(t, "inv", a.do("POST", "/api/invoices", `{"inv_name":"Support 2027","inv_acc_fk":1,"inv_issued":"2026-12-20","invoice_lines":[{"ivl_name":"One year of support","ivl_quantity":1,"ivl_price":2400,"ivl_lac_fk":4100}]}`, 200))
	a.perform("post_invoice", "invoices", invoice, "", 200)
	a.perform("spread_invoice", "invoices", invoice, `,"dfr_amount":2400,"dfr_lac_fk":4100,"dfr_start":"2027-01-01","dfr_months":2`, 200)
	id = a.newest("deferrals", "dfr_id")
	a.assetsAgree()
	for range 2 {
		a.perform("book_deferral", "deferral_parts", fmt.Sprint(a.planned("deferral_parts", "dfp_dfr_fk", id)[0]["dfp_id"]), "", 200)
		a.assetsAgree()
	}
	if x = a.entry("deferrals", id); x["dfr_status"] != "Finished" {
		t.Fatal(x)
	}
}

// A role sees what it works with: a workshop has the machines without their
// value, and only finance changes the books.
func TestAssetRoles(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "make"
	if page := a.get("/assets/1"); strings.Contains(page, "$23,095.84") || !strings.Contains(page, "Laser cutter") {
		t.Fatal("the workshop sees the value, or no asset")
	}
	if strings.Contains(a.get("/api/assets/1"), "ast_value") {
		t.Fatal("the value is in the data for the workshop")
	}
	a.do("GET", "/api/asset_entries", "", 404)
	a.do("GET", "/api/deferrals", "", 404)
	a.perform("sell_asset", "assets", "1", `,"dsp_date":"2026-12-22","dsp_price":1,"dsp_acc_fk":1,"dsp_txc_fk":1`, 403)
	a.perform("scrap_asset", "assets", "1", `,"dsp_date":"2026-12-22","dsp_reason":"Old"`, 403)
	a.perform("move_asset", "assets", "1", `,"asm_date":"2026-12-22","asm_loc_fk":1,"asm_usr_fk":2`, 200)
	a.token = "shop"
	a.perform("report_job", "assets", "2", `,"job_name":"It rattles","job_kind":"Repair","job_text":"On the left","job_stopped":true`, 200)
	a.perform("move_asset", "assets", "2", `,"asm_date":"2026-12-22"`, 403)
	job := a.newest("asset_jobs", "job_id")
	a.token = "make"
	a.perform("take_job", "asset_jobs", job, "", 200)
	// Every input that names a record offers records to choose from.
	for _, k := range []string{"asm_usr_fk", "asm_loc_fk"} {
		page := a.get("/assets/2")
		if i := strings.Index(page, `name="`+k+`"`); i < 0 || strings.Count(strings.Split(page[i:], "</select>")[0], "<option") < 3 {
			t.Fatalf("nothing to choose for %s", k)
		}
	}
	// Others see what they hold themselves, without its value.
	a.token = "sales"
	for _, x := range a.rows("assets") {
		if x["ast_usr_fk"] != 1.0 {
			t.Fatalf("sales sees %v", x)
		}
	}
	lacks(t, a.get("/api/assets"), "ast_cost", "ast_value")
}

// Fewer instalments than before leave nothing of the old ones behind.
func TestFewerInstalments(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "finance"
	bill := ownID(t, "bil", a.do("POST", "/api/bills", `{"bil_name":"Parts","bil_sup_fk":7,"bil_date":"2026-12-10","bil_ter_fk":5,"bill_lines":[{"bll_name":"Parts","bll_quantity":1,"bll_price":900}]}`, 200))
	count := func(want int) {
		t.Helper()
		n := 0
		for _, x := range a.rows("bill_parts") {
			if fmt.Sprint(x["blp_bil_fk"]) == bill {
				n++
			}
		}
		if n != want {
			t.Fatalf("%d instalments, wanted %d", n, want)
		}
	}
	count(3)
	x := a.entry("bills", bill)
	a.do("PATCH", "/api/bills/"+bill, fmt.Sprintf(`{"bil_version":%v,"bil_ter_fk":1}`, x["bil_version"]), 200)
	count(1)
}

// An installation of the version before assets opens with its data, and can
// register what it owns and spread what it already booked.
func TestUpgradeToAssets(t *testing.T) {
	apart(t)
	data, e := os.ReadFile("testdata/before-assets.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(file, data, 0600)
	for _, first := range []bool{true, false} {
		a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
		if !first {
			if x := a.entry("assets", "1"); x["ast_status"] != "In use" || x["ast_value"] != 5000.0 {
				t.Fatal(x)
			}
			a.assetsAgree()
			a.statementsAgree()
			continue
		}
		has(t, a.get("/bills"), "Old plotter")
		for _, p := range []string{"/home", "/inbox", "/assets", "/asset_register", "/asset_register?by=category", "/asset_categories", "/asset_categories/1", "/locations", "/asset_moves", "/disposals", "/asset_jobs", "/asset_plans", "/deferrals", "/bills/7", "/invoices/1", "/products/7", "/purchases/9", "/ledger", "/scan"} {
			a.get(p)
		}
		a.assetsAgree()
		a.do("POST", "/api/assets", `{"ast_name":"Old lathe","ast_asc_fk":1,"ast_bought":"2022-01-01","ast_start":"2022-01-01","ast_price":12000,"ast_worn":7000,"ast_through":"2026-11-30","ast_months":120}`, 200)
		a.perform("start_asset", "assets", "1", `,"asm_date":"2022-01-01"`, 200)
		a.perform("spread_bill", "bills", "7", `,"dfr_amount":2400,"dfr_lac_fk":6000,"dfr_start":"2026-12-01","dfr_months":12`, 200)
		a.assetsAgree()
		a.statementsAgree()
	}
}
