package erp_test

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// numbersAgree checks that every tracked unit has a number, in the warehouse
// where it is, and that a serial number is in one place at most.
func (a *suite) numbersAgree() {
	a.t.Helper()
	kinds := map[any]any{}
	for _, x := range a.rows("products") {
		kinds[x["prd_id"]] = x["prd_track"]
	}
	placed, total := map[any]float64{}, map[any]float64{}
	for _, x := range a.rows("lot_places") {
		placed[x["lpl_bin_fk"]] += x["lpl_onhand"].(float64)
		total[x["lpl_lot_fk"]] += x["lpl_onhand"].(float64)
	}
	for _, x := range a.rows("bins") {
		if kind := kinds[x["bin_prd_fk"]]; kind == "Batch" || kind == "Serial" {
			if n := x["bin_onhand"].(float64); math.Abs(n-placed[x["bin_id"]]) > .001 {
				a.t.Fatalf("warehouse %v has %v of product %v and numbers for %v", x["bin_whs_fk"], n, x["bin_prd_fk"], placed[x["bin_id"]])
			}
		}
	}
	for _, x := range a.rows("lots") {
		n := x["lot_onhand"].(float64)
		if math.Abs(n-total[x["lot_id"]]) > .001 || x["lot_kind"] == "Serial" && n != 0 && n != 1 {
			a.t.Fatalf("%v is in stock %v times and in places %v times", x["lot_name"], n, total[x["lot_id"]])
		}
	}
	a.workAgrees()
	a.statementsAgree()
}

// newest is the id of the record that was made last.
func (a *suite) newest(route, key string) string {
	id := 0.0
	for _, x := range a.rows(route) {
		id = math.Max(id, x[key].(float64))
	}
	return fmt.Sprint(id)
}

func openQuality(t *testing.T) *suite {
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), Mailer: &bk.Mailer{Folder: t.TempDir(), From: "office@fieldwork.example"}, DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
		{Login: "ops", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "buyer", User: 3, Role: "buyer", Secret: "buyer"},
		{Login: "make", User: 4, Role: "production", Secret: "make"},
		{Login: "bench", User: 3, Role: "operator", Secret: "shop"},
		{Login: "check", User: 4, Role: "quality", Secret: "check"},
		{Login: "sales", User: 1, Role: "sales", Secret: "sales"},
		{Login: "support", User: 3, Role: "support", Secret: "support"},
		{Login: "finance", User: 3, Role: "finance", Secret: "finance"},
	}
	return open(t, o)
}

func (a *suite) lot(name string) map[string]any {
	a.t.Helper()
	for _, x := range a.rows("lots") {
		if x["lot_name"] == name {
			return x
		}
	}
	a.t.Fatalf("no number %s", name)
	return nil
}

// Numbers follow the goods through every document, forwards and back.
func TestNumbers(t *testing.T) {
	apart(t)
	a := openQuality(t)
	as := func(token string) { a.token = token }
	as("admin")
	a.numbersAgree()

	// The batch that expires first is suggested, serial numbers have to be named.
	as("sales")
	a.perform("book_order", "orders", "5", "", 200)
	as("ops")
	a.perform("release_order", "orders", "5", "", 200)
	line := map[float64]string{}
	for _, x := range a.rows("order_lines") {
		if p, ok := x["sol_prd_fk"].(float64); ok && x["sol_sor_fk"] == 5.0 {
			line[p] = fmt.Sprint(x["sol_id"])
		}
	}
	deliver := func(product float64, quantity, numbers string, status int) string {
		return a.perform("deliver_order", "orders", "5", `,"dlv_date":"2026-12-22","delivery_lines":[{"dll_sol_fk":`+line[product]+`,"dll_quantity":`+quantity+`,"dll_numbers":"`+numbers+`"}]`, status)
	}
	has(t, deliver(7, "2", "", 422), "say which serial numbers of Sensor gateway leave")
	deliver(7, "2", "GW-20401", 422)
	deliver(7, "2", "GW-20401, GW-20401", 422)
	deliver(7, "2", "GW-20401, GW-99999", 422)
	deliver(7, "2", "GW-20401, GW-20402", 200)
	deliver(6, "20", "", 200)
	as("admin")
	a.numbersAgree()
	if a.lot("GW-20401")["lot_onhand"] != 0.0 {
		t.Fatal("the gateway is still here")
	}
	deliver(7, "1", "GW-20401", 422)

	// The equipment of the customer knows its number.
	found := false
	for _, x := range a.rows("equipment") {
		found = found || x["eqp_lot_fk"] == a.lot("GW-20402")["lot_id"]
	}
	if !found {
		t.Fatal("no equipment for the gateway")
	}
	as("support")
	has(t, a.get("/api/codes?code=GW-20402"), `"route":"lots"`)
	has(t, a.get("/scan?code=GW-20402"), "GW-20402", "Sensor gateway")
	as("ops")

	// What comes back is what went out.
	as("admin")
	back := ""
	for _, x := range a.rows("invoice_lines") {
		if x["ivl_name"] == "Sensor gateway" && x["ivl_left"] == 2.0 {
			back = fmt.Sprintf(`,"crd_date":"2026-12-22","crd_reason":"Not needed","credit_lines":[{"crl_ivl_fk":%v,"crl_quantity":1,"crl_returned":1,"crl_numbers":"%%s"}]`, x["ivl_id"])
			invoice := fmt.Sprint(x["ivl_inv_fk"])
			a.perform("credit_invoice", "invoices", invoice, fmt.Sprintf(back, "GW-20403"), 422)
			a.perform("credit_invoice", "invoices", invoice, fmt.Sprintf(back, "GW-20401"), 200)
			a.perform("credit_invoice", "invoices", invoice, fmt.Sprintf(back, "GW-20401"), 422)
			// Taken back, the gateway is at the customer again, and can come back once more.
			a.perform("undo_credit", "credits", a.newest("credits", "crd_id"), "", 200)
			a.numbersAgree()
			if a.lot("GW-20401")["lot_onhand"] != 0.0 {
				t.Fatal("the gateway stayed in stock")
			}
			used := ""
			for _, x := range a.rows("equipment") {
				if x["eqp_lot_fk"] == a.lot("GW-20401")["lot_id"] {
					used = fmt.Sprint(x["eqp_status"])
				}
			}
			a.is("the equipment of the customer", used, "In use")
			a.perform("credit_invoice", "invoices", invoice, fmt.Sprintf(back, "GW-20401"), 200)
		}
	}
	if back == "" || a.lot("GW-20401")["lot_onhand"] != 1.0 {
		t.Fatal("the gateway did not come back")
	}
	a.numbersAgree()
	has(t, a.get(fmt.Sprintf("/lots/%v", a.lot("GW-20402")["lot_id"])), "Harbor Foods", "Cold chain sensors")

	// A count names what is on the shelf. What is missing leaves, what is new gets a number.
	count := func(product, warehouse, quantity, numbers string, status int) string {
		return a.perform("count_stock", "products", product, `,"cnt_whs_fk":`+warehouse+`,"cnt_quantity":`+quantity+`,"cnt_numbers":"`+numbers+`","cnt_price":410,"cnt_date":"2026-12-22","cnt_reason":"Shelf check"`, status)
	}
	var here []string
	for _, x := range a.rows("lot_places") {
		if x["lpl_bin_fk"] == 3.0 && x["lpl_onhand"] == 1.0 {
			for _, l := range a.rows("lots") {
				if l["lot_id"] == x["lpl_lot_fk"] {
					here = append(here, l["lot_name"].(string))
				}
			}
		}
	}
	if len(here) != 19 {
		t.Fatalf("%d gateways", len(here))
	}
	count("7", "1", "19", strings.Join(append(here[1:], "GW-NEW-1"), ", "), 200)
	if a.lot(here[0])["lot_onhand"] != 0.0 || a.lot("GW-NEW-1")["lot_onhand"] != 1.0 {
		t.Fatal("the count changed nothing")
	}
	a.numbersAgree()

	// A transfer carries the numbers to the other warehouse.
	transfer := ownID(t, "trf", a.do("POST", "/api/transfers", `{"trf_name":"To Reno","trf_whs_from_fk":1,"trf_whs_to_fk":3,"trf_date":"2026-12-22","transfer_lines":[{"tfl_prd_fk":7,"tfl_quantity":1,"tfl_numbers":"GW-NEW-1"},{"tfl_prd_fk":6,"tfl_quantity":5}]}`, 200))
	a.perform("send_transfer", "transfers", transfer, `,"trf_date":"2026-12-22"`, 200)
	a.numbersAgree()
	a.perform("receive_transfer", "transfers", transfer, `,"arv_date":"2026-12-22"`, 200)
	a.numbersAgree()
	has(t, a.get(fmt.Sprintf("/lots/%v", a.lot("GW-NEW-1")["lot_id"])), "Reno depot", "To Reno")

	// A blocked batch stays where it is.
	as("check")
	lot := fmt.Sprint(a.lot("TS-2609")["lot_id"])
	a.perform("block_lot", "lots", lot, `,"lot_note":"Waiting for the laboratory"`, 200)
	as("ops")
	deliver(6, "10", "TS-2609", 422)
	as("check")
	a.perform("release_lot", "lots", lot, `,"lot_expiry":"2027-09-30","lot_note":"Fine"`, 200)
	as("ops")
	deliver(6, "10", "TS-2609", 200)

	// A recall blocks the batch and writes to everybody who has units of it.
	a.do("POST", "/api/actions/recall_lot", `{"id":`+lot+`,"version":1}`, 403)
	as("check")
	a.perform("recall_lot", "lots", lot, `,"rca_name":"Temperature sensor","rca_reason":"The seal can leak","rca_text":"Send it back."`, 200)
	a.perform("recall_lot", "lots", lot, `,"rca_name":"Temperature sensor","rca_reason":"The seal can leak","rca_text":"Send it back."`, 409)
	recall := a.newest("recalls", "rca_id")
	as("admin")
	letters := 0
	for _, x := range a.rows("recall_notices") {
		if fmt.Sprint(x["rcn_rca_fk"]) != recall {
			continue
		}
		letters++
		if x["rcn_acc_fk"] == 1.0 && x["rcn_quantity"] != 30.0 {
			t.Fatalf("Harbor Foods has 30 sensors of the batch, not %v", x["rcn_quantity"])
		}
	}
	if letters == 0 {
		t.Fatal("nobody hears of the recall")
	}
	has(t, a.get("/recalls/"+recall), "The seal can leak", "Harbor Foods")
	as("check")
	if !a.inbox().has("notices_to_send/1") {
		t.Fatal("the letters are not waiting")
	}
	a.perform("close_recall", "recalls", recall, "", 409)
	// Emailing a letter marks it as sent.
	has(t, a.get("/email?about=recall_notices/1"), "Temperature sensor", "The attached letter names them")
	has(t, a.get("/print/recall_notices/1"), "TS-2609")
	a.email(200, "about", "recall_notices/1", "to", "accounts@harborfoods.example", "subject", "Recall", "body", "Please send them back.", "document", "yes", "then", "mark_notice_sent")
	if a.one("/api/recall_notices/1")["rcn_sent"] == nil {
		t.Fatal("the letter is still waiting")
	}
	for i := 1; i <= letters; i++ {
		if i > 1 {
			a.perform("mark_notice_sent", "recall_notices", fmt.Sprint(i), "", 200)
		}
		a.perform("settle_notice", "recall_notices", fmt.Sprint(i), `,"rcn_answer":"All sent back"`, 200)
	}
	a.perform("close_recall", "recalls", recall, "", 200)
	as("ops")
	deliver(6, "1", "", 422)
	as("admin")
	a.numbersAgree()
}

// Goods with a checklist wait for an inspection, and rejected ones for a decision.
func TestQuality(t *testing.T) {
	apart(t)
	a := openQuality(t)
	today := clock().UTC().Format(time.DateOnly)
	as := func(token string) { a.token = token }
	free := func() float64 {
		for _, x := range a.rows("bins") {
			if x["bin_id"] == 4.0 {
				return x["bin_free"].(float64)
			}
		}
		return -1
	}
	answer := func(id, how string) {
		t.Helper()
		x := a.one("/api/inspections/" + id)
		lines := []string{}
		for _, l := range x["inspection_lines"].([]any) {
			l := l.(map[string]any)
			v := fmt.Sprintf(`{"inl_id":%v,"inl_answer":%q}`, l["inl_id"], how)
			if l["inl_kind"] == "Measure" {
				at := 0.0
				if n, ok := l["inl_low"].(float64); ok {
					at = n
				} else if n, ok := l["inl_high"].(float64); ok {
					at = n
				}
				if how == "Fail" {
					at = 1e6
				}
				v = fmt.Sprintf(`{"inl_id":%v,"inl_value":%v}`, l["inl_id"], at)
			}
			lines = append(lines, v)
		}
		a.do("PATCH", "/api/inspections/"+id, fmt.Sprintf(`{"ins_version":%v,"inspection_lines":[%s]}`, x["ins_version"], strings.Join(lines, ",")), 200)
	}

	// The tablets arrive and stay on hold.
	as("check")
	a.perform("check_product", "products", "8", `,"prd_cpl_receipt_fk":4,"prd_cpl_work_fk":null,"prd_cpl_delivery_fk":null`, 200)
	as("admin")
	before := free()
	as("ops")
	a.perform("receive_purchase", "purchases", "6", `,"rcp_date":"`+today+`"`, 200)
	as("admin")
	if got := free(); got != before {
		t.Fatalf("%v tablets are free, %v before", got, before)
	}
	id := a.newest("inspections", "ins_id")
	as("check")
	if !a.inbox().has("goods_to_inspect/" + id) {
		t.Fatal("nobody is asked to inspect")
	}
	a.perform("accept_inspection", "inspections", id, "", 409)
	answer(id, "Pass")
	a.perform("accept_inspection", "inspections", id, "", 200)
	as("admin")
	if got := free(); got != before+25 {
		t.Fatalf("%v tablets are free after the inspection", got)
	}
	a.numbersAgree()
	as("check")
	has(t, a.get("/quality"), "Ridgeline Devices")
	has(t, a.get("/print/inspections/"+id), "Rugged tablet")

	// A rejected box becomes a problem and waits for a decision.
	a.perform("scrap_rejected", "inspections", "1", `,"ind_scrapped":2,"ind_numbers":"CB-261203","ind_reason":"Burnt"`, 422)
	as("admin")
	stock, scrap := a.account(1200), a.account(5400)
	as("check")
	a.perform("scrap_rejected", "inspections", "1", `,"ind_scrapped":1,"ind_numbers":"CB-261203","ind_reason":"Burnt"`, 200)
	as("admin")
	if lost := stock - a.account(1200); lost <= 0 || math.Abs(a.account(5400)-scrap-lost) > .001 {
		t.Fatalf("%.2f left stock and %.2f is scrap", lost, a.account(5400)-scrap)
	}
	a.numbersAgree()

	// Only the batch that was inspected can be thrown away, not an older one.
	bought := ownID(t, "pur", a.do("POST", "/api/purchases", `{"pur_name":"Boards","pur_sup_fk":6,"purchase_lines":[{"pul_prd_fk":16,"pul_quantity":20,"pul_price":41}]}`, 200))
	as("buyer")
	a.perform("approve_purchase", "purchases", bought, "", 200)
	as("ops")
	a.perform("receive_purchase", "purchases", bought, `,"rcp_date":"`+today+`"`, 200)
	as("check")
	id = a.newest("inspections", "ins_id")
	answer(id, "Fail")
	a.perform("reject_inspection", "inspections", id, `,"prb_quantity":4,"prb_severity":"Major","prb_name":"Bent pins"`, 200)
	has(t, a.perform("scrap_rejected", "inspections", id, `,"ind_scrapped":4,"ind_numbers":"PCB-2631 x 4","ind_reason":"Bent"`, 422), "PCB-2631")
	old := a.lot("PCB-2631")["lot_onhand"]
	a.perform("scrap_rejected", "inspections", id, `,"ind_scrapped":4,"ind_reason":"Bent"`, 200)
	if a.lot("PCB-2631")["lot_onhand"] != old {
		t.Fatal("the wrong batch is gone")
	}
	as("admin")
	a.numbersAgree()

	// A colleague takes the problem, says why, and it is closed.
	as("support")
	issue := ""
	for _, x := range a.rows("issues") {
		if x["iss_status"] != "Closed" && x["iss_status"] != "Solved" && x["iss_prd_fk"] != nil {
			issue = fmt.Sprint(x["iss_id"])
		}
	}
	a.perform("report_problem", "issues", issue, `,"prb_name":"Screen goes dark","prb_severity":"Major","prb_text":"After an hour in the sun"`, 200)
	problem := a.newest("problems", "prb_id")
	as("check")
	if !a.inbox().has("problems_to_take/" + problem) {
		t.Fatal("the problem waits for nobody")
	}
	a.perform("take_problem", "problems", problem, "", 200)
	a.perform("close_problem", "problems", problem, `,"prb_cause":"Design","prb_why":"Heat","prb_action":"New screen"`, 200)
	has(t, a.get("/problems/"+problem), "Closed", "New screen")
	a.perform("check_product", "products", "8", `,"prd_cpl_receipt_fk":null`, 200)
	if a.one("/api/products/8")["prd_cpl_receipt_fk"] != nil {
		t.Fatal("the checklist stays")
	}
	a.do("POST", "/api/actions/deliver_order", `{"id":6,"version":1}`, 403)

	// Goods with a check before delivery do not leave without it.
	a.perform("check_product", "products", "9", `,"prd_cpl_receipt_fk":null,"prd_cpl_work_fk":null,"prd_cpl_delivery_fk":3`, 200)
	as("ops")
	order := ownID(t, "sor", a.do("POST", "/api/orders", `{"sor_name":"Five docks","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":9,"sol_quantity":5}]}`, 200))
	as("admin")
	a.perform("book_order", "orders", order, "", 200)
	as("ops")
	a.perform("release_order", "orders", order, "", 200)
	has(t, a.perform("deliver_order", "orders", order, `,"dlv_date":"`+today+`"`, 422), "need an inspection before they leave")
	as("shop")
	id = a.newest("inspections", "ins_id")
	answer(id, "Fail")
	a.perform("accept_inspection", "inspections", id, "", 409)
	a.perform("reject_inspection", "inspections", id, `,"prb_quantity":2,"prb_severity":"Minor","prb_name":"Scratches"`, 200)
	as("ops")
	a.perform("deliver_order", "orders", order, `,"dlv_date":"`+today+`"`, 422)
	a.perform("inspect_order", "orders", order, "", 200)
	as("check")
	id = a.newest("inspections", "ins_id")
	answer(id, "Pass")
	a.perform("accept_inspection", "inspections", id, "", 200)
	as("ops")
	a.perform("deliver_order", "orders", order, `,"dlv_date":"`+today+`"`, 200)
	as("admin")
	a.numbersAgree()
}

// A supplier works with our materials, and the result carries both costs.
func TestSupplierWork(t *testing.T) {
	apart(t)
	a := openQuality(t)
	today := clock().UTC().Format(time.DateOnly)
	as := func(token string) { a.token = token }
	as("admin")
	stock, progress, owed := a.account(1200), a.account(1250), a.account(2050)
	as("buyer")
	if !a.inbox().has("materials_to_send/5") {
		t.Fatal("the materials are not waiting")
	}
	has(t, a.get("/works/5"), "Cedar Engineering", "does the work", "Materials from", "At Cedar Engineering", "Send materials")
	a.perform("send_materials", "works", "5", `,"trf_date":"`+today+`"`, 200)
	if a.inbox().has("materials_to_send/5") {
		t.Fatal("the materials still wait after they were sent")
	}
	a.perform("issue_materials", "works", "5", `,"mis_date":"`+today+`"`, 200)
	a.passed("5", 8)
	a.perform("finish_work", "works", "5", `,"out_date":"`+today+`","out_good":5,"out_rejected":0`, 200)
	as("admin")
	a.numbersAgree()
	if got := owed - a.account(2050); math.Abs(got-32.5) > .001 {
		t.Fatalf("we owe %.2f for five units", got)
	}
	a.perform("finish_work", "works", "5", `,"out_date":"`+today+`","out_good":3,"out_rejected":0`, 200)
	if got := a.account(1200) - stock; math.Abs(got-52) > .001 {
		t.Fatalf("stock is worth %.2f more", got)
	}
	if got := a.account(1250) - progress; math.Abs(got) > .001 {
		t.Fatalf("%.2f stays in progress", got)
	}
	if got := owed - a.account(2050); math.Abs(got-52) > .001 {
		t.Fatalf("we owe %.2f", got)
	}
	a.numbersAgree()

	// The bill of the supplier settles what we owe.
	bills := 0
	for _, x := range a.rows("bills") {
		if x["bil_status"] == "Draft" && x["bil_sup_fk"] == 1.0 {
			for _, l := range a.rows("bill_lines") {
				if l["bll_bil_fk"] == x["bil_id"] && l["bll_lac_fk"] == 2050.0 {
					bills++
					a.perform("post_bill", "bills", fmt.Sprint(x["bil_id"]), "", 200)
					break
				}
			}
		}
	}
	if got := a.account(2050) - owed; bills == 0 || math.Abs(got) > .001 {
		t.Fatalf("%d bills leave %.2f open", bills, got)
	}
	a.numbersAgree()
}

// Data from before numbers opens. A product that is in stock already can be
// followed from today, and old deliveries can still come back.
func TestUpgradeToNumbers(t *testing.T) {
	apart(t)
	data, e := os.ReadFile("testdata/before-numbers.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	os.WriteFile(file, data, 0600)
	for _, first := range []bool{true, false} {
		a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
		if !first {
			if a.lot("GW-A2")["lot_onhand"] != 0.0 || a.lot("GW-A3")["lot_onhand"] != 1.0 {
				t.Fatal("the numbers are gone")
			}
			a.workAgrees()
			a.statementsAgree()
			continue
		}
		has(t, a.get("/orders"), "Old order")
		for _, p := range []string{"/home", "/lots", "/scan", "/inspections", "/problems", "/check_plans", "/recalls", "/recall_notices", "/quality", "/products/7", "/works/3", "/purchases/6", "/orders/11", "/deliveries", "/receipts", "/equipment", "/equipment/1", "/stock", "/inbox", "/planning"} {
			a.get(p)
		}
		a.workAgrees()
		a.perform("track_product", "products", "7", `,"prd_track":"Serial"`, 200)
		order := ownID(t, "sor", a.do("POST", "/api/orders", `{"sor_name":"Numbered","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":7,"sol_quantity":2}]}`, 200))
		a.perform("book_order", "orders", order, "", 200)
		a.perform("release_order", "orders", order, "", 200)
		line := a.newest("order_lines", "sol_id")
		a.perform("deliver_order", "orders", order, `,"dlv_date":"2026-12-22","delivery_lines":[{"dll_sol_fk":`+line+`,"dll_quantity":2,"dll_numbers":"GW-A1, GW-A2"}]`, 200)
		// The three from before have no number yet, and get one on their way back.
		for _, x := range a.rows("invoice_lines") {
			if x["ivl_name"] == "Sensor gateway" && x["ivl_left"] == 3.0 {
				a.perform("credit_invoice", "invoices", fmt.Sprint(x["ivl_inv_fk"]), fmt.Sprintf(`,"crd_date":"2026-12-22","crd_reason":"Broken","credit_lines":[{"crl_ivl_fk":%v,"crl_quantity":1,"crl_returned":1,"crl_numbers":"GW-A3"}]`, x["ivl_id"]), 200)
			}
		}
		a.perform("receive_purchase", "purchases", "6", `,"rcp_date":"2026-12-22"`, 409)
		a.workAgrees()
		a.statementsAgree()
	}
}
