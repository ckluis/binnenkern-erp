package erp_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

func (a *suite) act(name string, id int, more string, status int) string {
	a.t.Helper()
	d := map[string][2]string{"reserve_order": {"orders", "sor"}, "unreserve_order": {"orders", "sor"}, "move_order": {"orders", "sor"}, "deliver_order": {"orders", "sor"}, "book_order": {"orders", "sor"}, "release_order": {"orders", "sor"}, "reopen_order": {"orders", "sor"}, "cancel_order": {"orders", "sor"}, "close_order": {"orders", "sor"},
		"send_transfer": {"transfers", "trf"}, "receive_transfer": {"transfers", "trf"}, "move_transfer": {"transfers", "trf"}, "return_transfer": {"transfers", "trf"}, "cancel_transfer": {"transfers", "trf"},
		"receive_purchase": {"purchases", "pur"}, "move_purchase": {"purchases", "pur"}, "approve_purchase": {"purchases", "pur"}, "cancel_purchase": {"purchases", "pur"}, "return_receipt": {"receipts", "rcp"}, "credit_invoice": {"invoices", "inv"}, "count_stock": {"products", "prd"}, "set_reorder": {"products", "prd"}, "order_stock": {"suppliers", "sup"}}[name]
	return a.do("POST", "/api/actions/"+name, fmt.Sprintf(`{"id":%d,"version":%s%s}`, id, a.version(d[0], id, d[1]), more), status)
}

// The stock of the warehouses adds up to the stock of each product, and what
// orders reserved is really there.
func (a *suite) placesAgree() {
	a.t.Helper()
	held, reserved, kept := map[any]float64{}, map[any]float64{}, map[any]float64{}
	for _, x := range a.list("order_lines") {
		n := x["sol_reserved"].(float64)
		if n > x["sol_due"].(float64) {
			a.t.Fatalf("order line %v reserved more than it needs", x["sol_id"])
		}
		if n > 0 {
			kept[x["sol_bin_fk"]] += n
		}
	}
	pairs := map[string]bool{}
	for _, x := range a.list("bins") {
		pair := fmt.Sprint(x["bin_prd_fk"], "/", x["bin_whs_fk"])
		if pairs[pair] {
			a.t.Fatal("two stock records for", pair)
		}
		pairs[pair] = true
		n, r := x["bin_onhand"].(float64), x["bin_reserved"].(float64)
		if r > n || !near(r, kept[x["bin_id"]]) {
			a.t.Fatalf("%s has %v, reserves %v, and orders hold %v", pair, n, r, kept[x["bin_id"]])
		}
		held[x["bin_prd_fk"]] += n
		reserved[x["bin_prd_fk"]] += r
	}
	for _, x := range a.list("products") {
		if id := x["prd_id"]; !near(held[id], x["prd_onhand"].(float64)) || !near(reserved[id], x["prd_reserved"].(float64)) {
			a.t.Fatalf("product %v has %v, and its warehouses %v", id, x["prd_onhand"], held[id])
		}
	}
	a.stockAgrees()
}

func (a *suite) bin(product, warehouse int) float64 {
	a.t.Helper()
	for _, x := range a.list("bins") {
		if x["bin_prd_fk"] == float64(product) && x["bin_whs_fk"] == float64(warehouse) {
			return x["bin_onhand"].(float64)
		}
	}
	return 0
}

func TestWarehouses(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	o.InitDatabase = o.DatabaseURL != ""
	if o.DatabaseURL != "" {
		o.File = ""
	}
	a := open(t, o)
	a.placesAgree()
	has(t, a.get("/stock"), "Reno depot", "$116,485.69")
	// On 20 November the sensors were between the two warehouses.
	has(t, a.get("/stock?on=2026-11-20"), "In transit", "140")
	has(t, a.get("/api/reports/stock_on?period=2026-11-20..2026-11-20"), `"Net":140`)
	has(t, a.get("/movements?scope=moved"), "TRF-1", "Stock for the west coast")

	// What one order reserves, another cannot take.
	has(t, a.get("/orders/6"), "Stock for this order", "Free in Main warehouse")
	has(t, a.act("reserve_order", 6, `,"reservation_lines":[{"rsl_sol_fk":15,"rsl_quantity":6}]`, 422), "reserved or on hold")
	has(t, a.act("reserve_order", 6, `,"reservation_lines":[{"rsl_sol_fk":16,"rsl_quantity":26}]`, 422), "cannot go below zero")
	has(t, a.act("reserve_order", 6, "", 200), `"sor_reserved":30`)
	a.placesAgree()
	has(t, a.do("POST", "/api/orders", `{"sor_name":"More docks","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":9,"sol_quantity":10}]}`, 200), `"sor_status":"Draft"`)
	id := len(a.list("orders"))
	line := int(a.list("order_lines")[len(a.list("order_lines"))-1]["sol_id"].(float64))
	a.act("reserve_order", id, "", 409)
	a.act("book_order", id, "", 200)
	a.act("release_order", id, "", 200)
	has(t, a.act("deliver_order", id, fmt.Sprintf(`,"dlv_date":"2026-12-21","delivery_lines":[{"dll_sol_fk":%d,"dll_quantity":10}]`, line), 422), "reserved or on hold")
	// Without quantities it takes the five that are free.
	has(t, a.act("deliver_order", id, `,"dlv_date":"2026-12-21"`, 200), `"sor_remaining":5`, `"sor_status":"Released"`)
	a.act("reserve_order", id, "", 422)
	a.placesAgree()
	// The rest comes from the other warehouse.
	a.act("move_order", id, `,"sor_whs_fk":2`, 422)
	a.do("PATCH", fmt.Sprint("/api/orders/", id), `{"sor_version":`+a.version("orders", id, "sor")+`,"sor_whs_fk":3}`, 422)
	a.act("move_order", id, `,"sor_whs_fk":3`, 200)
	has(t, a.act("deliver_order", id, `,"dlv_date":"2026-12-21"`, 200), `"sor_status":"Delivered"`)
	if n := a.bin(9, 3); n != 15 {
		t.Fatal("Reno has", n)
	}
	a.placesAgree()

	// A delivery uses up what was reserved, and reserved goods cannot move away.
	has(t, a.act("move_order", 6, `,"sor_whs_fk":3`, 422), "reserved or on hold")
	has(t, a.act("deliver_order", 6, `,"dlv_date":"2026-12-21","delivery_lines":[{"dll_sol_fk":16,"dll_quantity":10}]`, 200), `"sor_reserved":20`)
	a.placesAgree()
	has(t, a.act("unreserve_order", 6, "", 200), `"sor_reserved":0`)
	a.placesAgree()
	a.act("reserve_order", 6, "", 200)
	has(t, a.act("close_order", 6, "", 200), `"sor_reserved":0`)
	a.placesAgree()

	// Back to a draft gives the goods free, and its lines can go.
	has(t, a.get("/api/orders/1"), `"sor_reserved":40`)
	has(t, a.act("reopen_order", 1, "", 200), `"sor_reserved":0`)
	a.do("PATCH", "/api/orders/1", `{"sor_version":`+a.version("orders", 1, "sor")+`,"order_lines":[{"sol_prd_fk":1,"sol_quantity":5}]}`, 200)
	a.act("book_order", 1, "", 200)
	has(t, a.act("reserve_order", 1, "", 200), `"sor_reserved":5`)
	has(t, a.act("cancel_order", 1, "", 200), `"sor_reserved":0`)
	has(t, a.get("/reservations"), "Released", "Reserved")
	a.placesAgree()

	// Returns and credits go through the warehouse of their document.
	a.act("move_purchase", 6, `,"pur_whs_fk":3`, 200)
	a.act("receive_purchase", 6, `,"rcp_date":"2026-12-21"`, 200)
	if n := a.bin(8, 3); n != 25 {
		t.Fatal("Reno received", n)
	}
	receipt := a.list("receipts")
	last := int(receipt[len(receipt)-1]["rcp_id"].(float64))
	lines := a.list("receipt_lines")
	tablet := 0
	for _, x := range lines {
		if x["rcl_rcp_fk"] == float64(last) && x["rcl_prd_fk"] == 8.0 {
			tablet = int(x["rcl_id"].(float64))
		}
	}
	has(t, a.get(fmt.Sprintf("/receipts/%d", last)), "25 free in stock", "Into Reno depot")
	a.act("return_receipt", last, fmt.Sprintf(`,"ret_date":"2026-12-21","ret_reason":"Broken","return_lines":[{"rtl_rcl_fk":%d,"rtl_quantity":2,"rtl_returned":2}]`, tablet), 200)
	if n := a.bin(8, 3); n != 23 {
		t.Fatal("Reno keeps", n)
	}
	a.placesAgree()

	// A count is about one warehouse.
	has(t, a.act("count_stock", 6, `,"cnt_whs_fk":3,"cnt_quantity":138,"cnt_price":61.5,"cnt_date":"2026-12-21","cnt_reason":"Cycle count"`, 200), `"prd_onhand":356`)
	has(t, a.get("/api/counts/1"), `"cnt_expected":140`, `"cnt_loss":2`)
	a.act("count_stock", 6, `,"cnt_whs_fk":2,"cnt_quantity":1,"cnt_price":61.5,"cnt_date":"2026-12-21","cnt_reason":"Cycle count"`, 422)
	a.placesAgree()
	a.receivablesAgree()
}

func TestTransfers(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	o.InitDatabase = o.DatabaseURL != ""
	a := open(t, o)
	send := func(from, to int, product int, quantity string, status int) string {
		return a.do("POST", "/api/transfers", fmt.Sprintf(`{"trf_name":"Balance","trf_whs_from_fk":%d,"trf_whs_to_fk":%d,"trf_date":"2026-12-21","transfer_lines":[{"tfl_prd_fk":%d,"tfl_quantity":%s}]}`, from, to, product, quantity), status)
	}
	send(1, 1, 9, "1", 422)
	send(1, 2, 9, "1", 422)
	send(1, 3, 3, "1", 422)
	worth := a.stockAgrees()
	send(1, 3, 1, "30", 200)
	// Forty of the sixty bays are reserved.
	has(t, a.act("send_transfer", 4, `,"trf_date":"2026-12-21"`, 422), "reserved or on hold")
	has(t, a.act("cancel_transfer", 4, "", 200), `"trf_status":"Cancelled"`)
	send(1, 3, 1, "20", 200)
	has(t, a.act("send_transfer", 5, `,"trf_date":"2026-12-21"`, 200), `"trf_status":"In transit"`)
	if a.bin(1, 1) != 40 || a.bin(1, 2) != 20 || a.bin(1, 3) != 0 {
		t.Fatal("the goods are not in transit")
	}
	a.placesAgree()
	has(t, a.act("return_transfer", 5, `,"arv_date":"2026-12-21"`, 200), `"trf_status":"Cancelled"`)
	send(1, 3, 1, "2.5", 200)
	has(t, a.act("move_transfer", 6, `,"trf_date":"2026-12-20"`, 200), `"trf_status":"Received"`, `"trf_arrived":"2026-12-20"`)
	if a.bin(1, 1) != 57.5 || a.bin(1, 2) != 0 || a.bin(1, 3) != 2.5 {
		t.Fatal("the goods did not arrive")
	}
	has(t, a.act("receive_transfer", 2, `,"arv_date":"2026-12-21"`, 200), `"trf_status":"Received"`)
	a.placesAgree()
	if n := a.stockAgrees(); n != worth {
		t.Fatalf("moving goods changed their value from %v to %v", worth, n)
	}
	has(t, a.get("/transfers/2"), "6 into Reno depot", "Arrived")
	a.do("PATCH", "/api/transfers/2", `{"trf_version":`+a.version("transfers", 2, "trf")+`,"trf_name":"Other"}`, 422)
	has(t, a.get("/warehouses/3"), "Sensor gateway")
}

func TestReordering(t *testing.T) {
	apart(t)
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != "", Identities: []bk.Identity{
		{Login: "purchasing", User: 3, Role: "buyer", Secret: "buyer"},
		{Login: "operations", User: 2, Role: "fulfillment", Secret: "ops"},
	}})
	a.token = "ops"
	a.do("POST", "/api/actions/order_stock", `{"id":6,"version":1}`, 403)
	a.token = "buyer"
	a.do("POST", "/api/actions/send_transfer", `{"id":3,"version":1,"trf_date":"2026-12-21"}`, 403)
	a.do("POST", "/api/actions/reserve_order", `{"id":6,"version":1}`, 403)
	// Five tablets will be left once the open order and purchase are done.
	has(t, a.get("/api/products/8"), `"prd_projected":5`, `"prd_short":15`, `"prd_suggest":20`)
	has(t, a.get("/reorder"), "Ridgeline Devices", "2 products", "No supplier yet", "$22,110.00")
	has(t, a.act("order_stock", 6, "", 200), `"sup_low":0`)
	purchases := a.list("purchases")
	made := purchases[len(purchases)-1]
	if made["pur_status"] != "Requested" || made["pur_subtotal"] != 20000.0 || made["pur_usr_fk"] != 3.0 {
		t.Fatal("unexpected purchase", made)
	}
	id := int(made["pur_id"].(float64))
	has(t, a.get("/api/products/8"), `"prd_coming":45`, `"prd_suggest":0`)
	a.act("order_stock", 6, "", 409)
	// Without the purchase the goods are short again.
	a.act("cancel_purchase", id, "", 200)
	has(t, a.get("/api/products/8"), `"prd_coming":25`, `"prd_suggest":20`)
	has(t, a.act("set_reorder", 9, `,"prd_reorder":30,"prd_lot":40,"prd_sup_fk":6,"prd_cost":70`, 200), `"prd_suggest":40`)
	has(t, a.act("order_stock", 6, `,"pur_whs_fk":3,"purchase_lines":[{"pul_prd_fk":9,"pul_quantity":12,"pul_price":69.5}]`, 200), `"sup_low":2`)
	purchases = a.list("purchases")
	if made = purchases[len(purchases)-1]; made["pur_subtotal"] != 834.0 || made["pur_whs_fk"] != 3.0 {
		t.Fatal("unexpected purchase", made)
	}
	// A product nobody keeps in stock is never short.
	has(t, a.get("/api/products/3"), `"prd_short":0`)
}

// Data from the version with a single place opens with everything in the main
// warehouse, and open documents carry on.
func TestUpgradeToWarehouses(t *testing.T) {
	apart(t)
	b, e := os.ReadFile("testdata/before-stock.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	a.placesAgree()
	has(t, a.get("/warehouses"), "Main warehouse", "In transit")
	has(t, a.get("/api/products/8"), `"prd_onhand":10`, `"prd_needed":20`, `"prd_coming":15`)
	a.get("/stock")
	a.get("/reorder")
	has(t, a.act("reserve_order", 6, "", 200), `"sor_reserved":35`)
	has(t, a.act("deliver_order", 6, `,"dlv_date":"2026-12-21"`, 200), `"sor_remaining":10`, `"sor_reserved":0`)
	a.placesAgree()
	a = open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	a.placesAgree()
}
