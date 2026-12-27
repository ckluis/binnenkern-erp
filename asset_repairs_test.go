package erp_test

import (
	"fmt"
	"strings"
	"testing"
)

const sentBack = `,"ret_date":"2026-12-23","ret_reason":"Wrong"`

// assetBill posts a bill with one asset on it and returns both.
func (a *suite) assetBill(more, line string) (bill, asset string) {
	a.t.Helper()
	bill = ownID(a.t, "bil", a.do("POST", "/api/bills", `{"bil_name":"Forklift","bil_sup_fk":7,"bil_date":"2026-12-20"`+more+`,"bill_lines":[`+line+`]}`, 200))
	a.perform("post_bill", "bills", bill, "", 200)
	return bill, a.newest("assets", "ast_id")
}

func (a *suite) booksAgree() {
	a.t.Helper()
	a.assetsAgree()
	a.payablesAgree()
	has(a.t, a.get("/ledger"), "In balance")
}

// adjust changes a record the way its form does.
func (a *suite) adjust(route, id, more string, status int) string {
	a.t.Helper()
	x := a.entry(route, id)
	for k, v := range x {
		if strings.HasSuffix(k, "_version") {
			return a.do("PATCH", "/api/"+route+"/"+id, fmt.Sprintf(`{"%s":%v,%s}`, k, v, more), status)
		}
	}
	a.t.Fatal("no version", route, id)
	return ""
}

func openAssets(t *testing.T) *suite {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	return a
}

const oneForklift = `{"bll_name":"Forklift","bll_asc_fk":1,"bll_quantity":1,"bll_price":1000}`

// A bill that is void takes its drafts along, and one with an asset in use stays.
func TestAssetsOfAVoidedBill(t *testing.T) {
	a := openAssets(t)
	bill, asset := a.assetBill("", oneForklift)
	a.perform("void_bill", "bills", bill, "", 200)
	a.carries("assets", asset, map[string]any{"ast_status": "Removed"})
	a.perform("return_asset", "assets", asset, sentBack, 409)
	a.booksAgree()

	bill, asset = a.assetBill("", oneForklift)
	a.perform("start_asset", "assets", asset, `,"asm_date":"2026-12-20"`, 200)
	has(t, a.perform("void_bill", "bills", bill, "", 409), "was put in use")
	a.perform("return_asset", "assets", asset, sentBack, 200)
	a.booksAgree()
	a.perform("undo_return", "returns", a.newest("returns", "ret_id"), "", 200)
	a.booksAgree()
	a.perform("void_bill", "bills", bill, "", 409)
}

func TestUndoneAssetReturnKeepsProject(t *testing.T) {
	a := openAssets(t)
	sum := func(k string) (n float64) {
		for _, x := range a.rows("posting_lines") {
			if x[k] == 1.0 {
				n += x["jln_change"].(float64)
			}
		}
		return
	}
	_, asset := a.assetBill(`,"bil_prj_fk":1,"bil_dep_fk":1`, `{"bll_name":"Press","bll_asc_fk":1,"bll_quantity":1,"bll_price":1000}`)
	p, d := sum("jln_prj_fk"), sum("jln_dep_fk")
	a.perform("return_asset", "assets", asset, sentBack, 200)
	a.perform("undo_return", "returns", a.newest("returns", "ret_id"), "", 200)
	a.is("project", sum("jln_prj_fk"), p)
	a.is("department", sum("jln_dep_fk"), d)
}

// countOf starts a count of everything and gives its items by asset.
func (a *suite) countOf(day string) (count string, items map[string]string) {
	a.t.Helper()
	count = a.made("asset_counts", "aco", `{"aco_name":"All","aco_date":"`+day+`"}`)
	a.perform("start_asset_count", "asset_counts", count, "", 200)
	items = map[string]string{}
	for _, x := range a.rows("asset_count_items") {
		if fmt.Sprint(x["aci_aco_fk"]) == count {
			items[fmt.Sprint(x["aci_ast_fk"])] = fmt.Sprint(x["aci_id"])
		}
	}
	return count, items
}

func (a *suite) countRest(items map[string]string) {
	a.t.Helper()
	for _, id := range items {
		if a.entry("asset_count_items", id)["aci_status"] == "Not counted" {
			a.perform("found_asset", "asset_count_items", id, "", 200)
		}
	}
}

// What the register learned after somebody counted is newer than the count.
func TestCountLeavesNewerFacts(t *testing.T) {
	a := openAssets(t)
	was := a.entry("assets", "5")
	count, items := a.countOf("2026-12-22")
	a.perform("found_elsewhere", "asset_count_items", items["4"], `,"aci_loc_here_fk":2,"aci_usr_fk":2,"aci_quantity":1`, 200)
	// What a caller leaves out stays as the register has it.
	a.perform("found_elsewhere", "asset_count_items", items["5"], fmt.Sprintf(`,"aci_quantity":%v`, was["ast_quantity"]), 200)
	a.perform("found_elsewhere", "asset_count_items", items["1"], `,"aci_quantity":0`, 422)
	a.countRest(items)
	a.perform("move_asset", "assets", "4", `,"asm_date":"2026-12-23","asm_loc_fk":3,"asm_usr_fk":3`, 200)
	has(t, a.get("/asset_counts/"+count), "Changed after the count", "Finishing leaves them alone")
	a.perform("finish_asset_count", "asset_counts", count, "", 200)
	a.carries("assets", "4", map[string]any{"ast_loc_fk": 3, "ast_usr_fk": 3, "ast_seen": nil})
	a.carries("assets", "5", map[string]any{"ast_loc_fk": was["ast_loc_fk"], "ast_usr_fk": was["ast_usr_fk"], "ast_seen": "2026-12-22"})
	has(t, a.get("/asset_counts/"+count), "This count left them alone")
}

func TestOlderCountFinishedLast(t *testing.T) {
	a := openAssets(t)
	old, first := a.countOf("2026-12-20")
	late, second := a.countOf("2026-12-23")
	a.perform("lost_asset", "asset_count_items", first["4"], "", 200)
	a.perform("found_elsewhere", "asset_count_items", first["5"], `,"aci_loc_here_fk":2,"aci_quantity":4`, 200)
	a.perform("found_elsewhere", "asset_count_items", second["5"], `,"aci_loc_here_fk":3,"aci_quantity":4`, 200)
	a.countRest(first)
	a.countRest(second)
	a.perform("finish_asset_count", "asset_counts", late, "", 200)
	a.perform("finish_asset_count", "asset_counts", old, "", 200)
	a.carries("assets", "5", map[string]any{"ast_loc_fk": 3, "ast_seen": "2026-12-23"})
	a.carries("assets", "4", map[string]any{"ast_lost": nil, "ast_seen": "2026-12-23"})

	// In the right order, the later count finds what the older one missed.
	old, first = a.countOf("2026-12-24")
	late, second = a.countOf("2026-12-25")
	a.perform("lost_asset", "asset_count_items", first["4"], "", 200)
	a.countRest(first)
	a.countRest(second)
	a.perform("finish_asset_count", "asset_counts", old, "", 200)
	a.carries("assets", "4", map[string]any{"ast_lost": "2026-12-24"})
	a.perform("finish_asset_count", "asset_counts", late, "", 200)
	a.carries("assets", "4", map[string]any{"ast_lost": nil, "ast_seen": "2026-12-25"})
}

func TestTaxPlanOfAnAssetInUse(t *testing.T) {
	a := openAssets(t)
	a.adjust("assets", "1", `"ast_tax_method":"Straight line","ast_tax_months":60,"ast_tax_every":"Year","ast_tax_start":20000,"ast_tax_through":"2025-12-31"`, 200)
	a.carries("assets", "1", map[string]any{"ast_tax_worn": 20000, "ast_tax_value": 28000})
	sum := 0.0
	for _, p := range a.planned("asset_tax_parts", "atx_ast_fk", "1") {
		sum += p["atx_amount"].(float64)
	}
	a.is("planned", cents(sum), cents(28000.0))
}

// A part booked for tax through the end of the year does not hold an asset here.
func TestAssetLeavesBeforeItsTaxPart(t *testing.T) {
	a := openAssets(t)
	a.adjust("asset_categories", "4", `"asc_tax_method":"Straight line","asc_tax_months":24,"asc_tax_every":"Year"`, 200)
	for _, leave := range [][2]string{{"return_asset", sentBack}, {"scrap_asset", `,"dsp_date":"2026-12-23","dsp_reason":"Broken"`}} {
		_, asset := a.assetBill("", `{"bll_name":"Laptop","bll_asc_fk":4,"bll_quantity":1,"bll_price":1000}`)
		a.perform("start_asset", "assets", asset, `,"asm_date":"2026-12-20"`, 200)
		for _, p := range a.planned("asset_tax_parts", "atx_ast_fk", asset) {
			if p["atx_first"] == true {
				a.perform("book_tax_depreciation", "asset_tax_parts", fmt.Sprint(p["atx_id"]), "", 200)
			}
		}
		a.perform(leave[0], "assets", asset, leave[1], 200)
		a.carries("assets", asset, map[string]any{"ast_tax_value": 0})
		a.booksAgree()
	}
}

func TestDraftKeepsItsQuantity(t *testing.T) {
	a := openAssets(t)
	_, asset := a.assetBill("", `{"bll_name":"Laptops","bll_asc_fk":4,"bll_quantity":2,"bll_price":1000}`)
	has(t, a.adjust("assets", asset, `"ast_quantity":1`, 422), "split it then")
	a.adjust("assets", asset, `"ast_name":"Two laptops"`, 200)
	a.perform("return_asset", "assets", asset, sentBack, 200)
	a.is("result", a.entry("disposals", a.newest("disposals", "dsp_id"))["dsp_result"], 0.0)
	a.booksAgree()
}

func TestWorkAddsNothingToAnAssetThatLeft(t *testing.T) {
	a := openAssets(t)
	_, asset := a.assetBill("", oneForklift)
	a.perform("start_asset", "assets", asset, `,"asm_date":"2026-12-20"`, 200)
	a.perform("report_job", "assets", asset, `,"job_name":"Mast","job_kind":"Repair","job_stopped":true`, 200)
	job := a.newest("asset_jobs", "job_id")
	a.perform("return_asset", "assets", asset, sentBack, 200)
	done := `,"job_done":"2026-12-23","job_work":"New","job_cost":300,"job_months":0,"job_adds":`
	has(t, a.perform("finish_job", "asset_jobs", job, done+"true", 422), "not in the register any more")
	a.perform("finish_job", "asset_jobs", job, done+"false", 200)
	a.carries("assets", asset, map[string]any{"ast_cost": 0})
	a.booksAgree()
}

// Two counts are finished in the order of their days, and the later one wins.
func TestLaterCountWins(t *testing.T) {
	a := openAssets(t)
	was := a.entry("assets", "7")
	old, first := a.countOf("2026-12-20")
	late, second := a.countOf("2026-12-23")
	same, third := a.countOf("2026-12-23")
	a.perform("found_elsewhere", "asset_count_items", first["5"], `,"aci_loc_here_fk":2,"aci_quantity":4`, 200)
	a.perform("found_elsewhere", "asset_count_items", first["7"], `,"aci_loc_here_fk":3,"aci_quantity":12`, 200)
	a.perform("found_elsewhere", "asset_count_items", second["5"], `,"aci_loc_here_fk":3,"aci_quantity":4`, 200)
	a.perform("found_elsewhere", "asset_count_items", third["5"], `,"aci_loc_here_fk":3,"aci_quantity":4`, 200)
	a.perform("lost_asset", "asset_count_items", second["4"], "", 200)
	for _, items := range []map[string]string{first, second, third} {
		a.countRest(items)
	}
	a.perform("finish_asset_count", "asset_counts", old, "", 200)
	a.carries("assets", "5", map[string]any{"ast_loc_fk": 2, "ast_seen": "2026-12-20"})
	a.carries("assets", "7", map[string]any{"ast_loc_fk": 3})
	a.perform("finish_asset_count", "asset_counts", late, "", 200)
	a.carries("assets", "5", map[string]any{"ast_loc_fk": 3, "ast_seen": "2026-12-23"})
	a.carries("assets", "7", map[string]any{"ast_loc_fk": was["ast_loc_fk"], "ast_seen": "2026-12-23"})
	a.carries("assets", "4", map[string]any{"ast_lost": "2026-12-23"})
	// The third found on the same day what the second did not.
	a.perform("finish_asset_count", "asset_counts", same, "", 200)
	a.carries("assets", "4", map[string]any{"ast_lost": nil, "ast_seen": "2026-12-23"})

	// A count of an earlier day that somebody only fills in now stays behind.
	old, first = a.countOf("2026-12-21")
	a.perform("lost_asset", "asset_count_items", first["4"], "", 200)
	a.countRest(first)
	a.perform("finish_asset_count", "asset_counts", old, "", 200)
	a.carries("assets", "4", map[string]any{"ast_lost": nil, "ast_seen": "2026-12-23"})
	a.carries("assets", "5", map[string]any{"ast_seen": "2026-12-23"})
}

func TestCountWhileOthersWork(t *testing.T) {
	a := openAssets(t)
	count, items := a.countOf("2026-12-22")
	a.perform("lost_asset", "asset_count_items", items["4"], "", 200)
	// It went somewhere and came back, so it is there.
	was := a.entry("assets", "4")
	a.perform("move_asset", "assets", "4", `,"asm_date":"2026-12-23","asm_loc_fk":3,"asm_usr_fk":3`, 200)
	a.perform("move_asset", "assets", "4", fmt.Sprintf(`,"asm_date":"2026-12-23","asm_loc_fk":%v,"asm_usr_fk":%v`, was["ast_loc_fk"], was["ast_usr_fk"]), 200)
	has(t, a.perform("split_asset", "assets", "5", `,"ast_quantity":1,"ast_name":"One laptop"`, 409), "count that still runs")
	// A place that closes keeps what is there.
	van := fmt.Sprint(a.entry("assets", "3")["ast_loc_fk"])
	a.perform("found_elsewhere", "asset_count_items", items["5"], `,"aci_loc_here_fk":`+van+`,"aci_quantity":4`, 200)
	a.adjust("locations", van, `"loc_active":false`, 200)
	a.countRest(items)
	has(t, a.perform("finish_asset_count", "asset_counts", count, "", 409), "closed by now")
	a.perform("recount_asset", "asset_count_items", items["5"], "", 200)
	a.perform("found_elsewhere", "asset_count_items", items["5"], `,"aci_loc_here_fk":`+van+`,"aci_quantity":4`, 422)
	a.adjust("locations", van, `"loc_active":true`, 200)
	a.perform("found_elsewhere", "asset_count_items", items["5"], `,"aci_loc_here_fk":`+van+`,"aci_quantity":4`, 200)
	a.perform("finish_asset_count", "asset_counts", count, "", 200)
	a.perform("split_asset", "assets", "5", `,"ast_quantity":1,"ast_name":"One laptop"`, 200)
	a.adjust("locations", van, `"loc_active":false`, 200)
	a.carries("assets", "4", map[string]any{"ast_lost": nil, "ast_loc_fk": was["ast_loc_fk"]})
	a.is("place", a.entry("assets", "5")["ast_loc_fk"], a.entry("assets", "3")["ast_loc_fk"])
	a.perform("move_asset", "assets", "4", `,"asm_date":"2026-12-24","asm_loc_fk":`+van, 422)
	next, items := a.countOf("2026-12-24")
	a.countRest(items)
	a.perform("finish_asset_count", "asset_counts", next, "", 200)
	a.booksAgree()
}

// A draft with a bill is in the ledger already, for exactly what the bill says.
func TestDraftStaysWithItsBill(t *testing.T) {
	a := openAssets(t)
	bill, asset := a.assetBill("", `{"bll_name":"Laptops","bll_asc_fk":4,"bll_quantity":2,"bll_price":1000}`)
	has(t, a.adjust("assets", asset, `"ast_quantity":3`, 422), "split it then")
	has(t, a.adjust("assets", asset, `"ast_price":400`, 422), "in the ledger already")
	has(t, a.perform("remove_asset", "assets", asset, "", 409), "void the bill")
	a.booksAgree()
	a.perform("void_bill", "bills", bill, "", 200)
	a.booksAgree()
}

// What was put in use by mistake can wait as a draft again.
func TestAssetBackToDraft(t *testing.T) {
	a := openAssets(t)
	a.adjust("asset_categories", "4", `"asc_tax_method":"Straight line","asc_tax_months":24,"asc_tax_every":"Month"`, 200)
	bill, asset := a.assetBill("", `{"bll_name":"Laptops","bll_asc_fk":4,"bll_quantity":2,"bll_price":1800}`)
	was := a.ledgers()
	a.perform("start_asset", "assets", asset, `,"asm_date":"2026-11-01"`, 200)
	for _, plan := range [][3]string{{"asset_parts", "asp", "book_depreciation"}, {"asset_tax_parts", "atx", "book_tax_depreciation"}} {
		for _, p := range a.planned(plan[0], plan[1]+"_ast_fk", asset) {
			if p[plan[1]+"_first"] == true {
				a.perform(plan[2], plan[0], fmt.Sprint(p[plan[1]+"_id"]), "", 200)
			}
		}
	}
	a.booksAgree()
	a.perform("reopen_asset", "assets", asset, "", 200)
	a.carries("assets", asset, map[string]any{"ast_status": "Draft", "ast_cost": 0, "ast_depreciated": 0, "ast_tax_worn": 0, "ast_through": nil})
	a.booksAgree()
	for k, n := range a.ledgers() {
		a.is(fmt.Sprint("account ", k), cents(n), cents(was[k]))
	}
	a.perform("start_asset", "assets", asset, `,"asm_date":"2026-12-01"`, 200)
	sum := 0.0
	for _, p := range a.planned("asset_parts", "asp_ast_fk", asset) {
		if p["asp_status"] != "Reversed" {
			sum += p["asp_amount"].(float64)
		}
	}
	a.is("planned", cents(sum), cents(3600.0))
	// What was reversed is no part of the plan on the page.
	has(t, a.get("/assets/"+asset), "Dec 31, 2026")
	lacks(t, a.get("/assets/"+asset), "Nov 30, 2026")
	a.booksAgree()
	a.perform("reopen_asset", "assets", asset, "", 200)
	a.perform("void_bill", "bills", bill, "", 200)
	a.booksAgree()

	_, asset = a.assetBill("", `{"bll_name":"Laptops","bll_asc_fk":4,"bll_quantity":2,"bll_price":1800}`)
	a.perform("start_asset", "assets", asset, `,"asm_date":"2026-12-01"`, 200)
	a.perform("split_asset", "assets", asset, `,"ast_quantity":1,"ast_name":"One laptop"`, 200)
	has(t, a.perform("reopen_asset", "assets", asset, "", 409), "split off or added")
	has(t, a.perform("reopen_asset", "assets", a.newest("assets", "ast_id"), "", 409), "split off from")
	has(t, a.perform("reopen_asset", "assets", "1", "", 409), "entered by hand")
}
