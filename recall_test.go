package erp_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// making turns parts into a new batch, two parts in each unit.
func (a *suite) making(product, part, units int) string {
	a.t.Helper()
	today := clock().UTC().Format(time.DateOnly)
	bom := 0
	for _, x := range a.rows("boms") {
		if x["bom_prd_made_fk"] == float64(product) {
			bom = int(x["bom_id"].(float64))
		}
	}
	if bom == 0 {
		bom = a.add("boms", fmt.Sprintf(`{"bom_name":"How to make %d","bom_prd_made_fk":%d,"bom_lines":[{"bml_prd_fk":%d,"bml_quantity":2}]}`, product, product, part))
		a.does("activate_bom", "boms", bom, "", 200)
	}
	work := fmt.Sprint(a.add("works", fmt.Sprintf(`{"wor_name":"Make it","wor_prd_made_fk":%d,"wor_bom_fk":%d,"wor_quantity":%d,"wor_start":"%s","wor_due":"2027-01-20"}`, product, bom, units, today)))
	a.perform("release_work", "works", work, "", 200)
	a.perform("issue_materials", "works", work, `,"mis_date":"`+today+`"`, 200)
	return work
}
func (a *suite) finishes(work string, units int, numbers string) {
	a.t.Helper()
	more := fmt.Sprintf(`,"out_date":"%s","out_good":%d,"out_rejected":0`, clock().UTC().Format(time.DateOnly), units)
	if numbers != "" {
		more += fmt.Sprintf(`,"out_numbers":%q`, numbers)
	}
	a.perform("finish_work", "works", work, more, 200)
}
func (a *suite) state(number string) string { return fmt.Sprint(a.lot(number)["lot_status"]) }

// lettersOf gives the units on the letters of a recall, by customer.
func (a *suite) lettersOf(recall int) map[float64]float64 {
	out := map[float64]float64{}
	for _, x := range a.rows("recall_notices") {
		if x["rcn_rca_fk"] == float64(recall) {
			if _, twice := out[x["rcn_acc_fk"].(float64)]; twice {
				a.t.Fatalf("customer %v gets two letters", x["rcn_acc_fk"])
			}
			out[x["rcn_acc_fk"].(float64)] = x["rcn_quantity"].(float64)
		}
	}
	return out
}

// A bad delivery is traced to every customer, also through what was made from
// it, and recalled as a whole.
func TestRecallOfADelivery(t *testing.T) {
	apart(t)
	a := openQuality(t)
	as := func(token string) { a.token = token }
	as("admin")
	part, whole, other := a.thing("Valve", "Batch"), a.thing("Pump", "Serial"), a.thing("Hose", "None")
	receipt := a.takes(part, 40, 5, "V-1 x 30, V-2 x 10")
	good := a.takes(part, 10, 5, "V-3")
	north, south, east := a.client("North"), a.client("South"), a.client("East")
	work := a.making(whole, part, 4) // takes 8 of V-1
	a.finishes(work, 3, "P-1, P-2, P-3")
	loose := a.making(other, part, 2) // takes 4 of V-1
	a.finishes(loose, 2, "")
	a.sells(north, part, 5, "V-1 x 5")
	a.sells(north, whole, 1, "P-1")
	a.sells(south, whole, 1, "P-2")
	a.sells(east, part, 4, "V-3 x 4")
	back := a.sells(south, part, 3, "V-2 x 3")
	a.credits(back)
	a.numbersAgree()

	path := fmt.Sprintf("/trace?receipt=%d", receipt)
	page := a.get(path)
	has(t, page, "Maker", "V-1", "V-2", "P-1", "P-3", "North", "South", "Hose", "which has no numbers", "Still open")
	lacks(t, page, "V-3", "East")
	// Back from a pump to the delivery its valves came with.
	page = a.get(fmt.Sprintf("/trace?lot=%v", a.lot("P-2")["lot_id"]))
	has(t, page, "Made from", "V-1", fmt.Sprintf("RCP-%d", receipt), "South")
	lacks(t, page, "V-2", "North")
	has(t, a.get("/trace?code=p-2"), "South")
	has(t, a.get(fmt.Sprintf("/trace?code=RCP-%d", receipt)), "Hose")
	has(t, a.get("/trace?code=nothing"), "is called nothing")
	has(t, a.get("/trace"), "Type or scan a number")

	// Quality staff see the customers, and a colleague who may not does not.
	as("check")
	has(t, a.get(path), "North", "South")
	has(t, a.get(fmt.Sprintf("/lots/%v", a.lot("P-2")["lot_id"])), "Customers who have it", "South")
	as("buyer")
	page = a.get(path)
	lacks(t, page, "North", "South")
	has(t, page, "with customers you cannot see")

	const words = `"rca_name":"Valves and pumps","rca_reason":"They leak","rca_text":"Stop using it.","rca_through":true`
	a.does("recall_receipt", "receipts", receipt, words, 403)
	as("check")
	has(t, a.get(fmt.Sprintf("/receipts/%d", receipt)), "Recall this delivery", "This reaches 5 batches or serial numbers.")
	a.does("recall_receipt", "receipts", receipt, words, 200)
	recall := a.last("recalls", "rca")
	for number, want := range map[string]string{"V-1": "Recalled", "V-2": "Recalled", "P-1": "Recalled", "P-2": "Recalled", "P-3": "Recalled", "V-3": "Available"} {
		a.is(number, a.state(number), want)
	}
	letters := a.lettersOf(recall)
	if len(letters) != 2 || letters[float64(north)] != 6 || letters[float64(south)] != 1 {
		t.Fatal(letters)
	}
	page = a.get(fmt.Sprintf("/recalls/%d", recall))
	has(t, page, "Everything that came with", "North", "South", "5 × Valve", "1 × Pump", "P-1", "Not sent yet")
	lacks(t, page, "East")
	letter := a.last("recall_notices", "rcn")
	has(t, a.get(fmt.Sprintf("/print/recall_notices/%d", letter)), "Pump", "P-2", "Stop using it.")
	lacks(t, a.get(fmt.Sprintf("/print/recall_notices/%d", letter)), "P-1", "V-1")

	// The pump that was still in work is blocked when it is ready.
	as("admin")
	a.finishes(work, 1, "P-4")
	a.is("the last pump", a.state("P-4"), "Blocked")
	has(t, a.get(fmt.Sprintf("/recalls/%d", recall)), "P-4", "after the recall started")
	has(t, a.get(fmt.Sprintf("/lots/%v", a.lot("P-4")["lot_id"])), "It was made from recalled goods.")

	// What comes back counts, and the goods stay on hold.
	for _, x := range a.rows("invoices") {
		if x["inv_acc_fk"] == float64(south) && x["inv_credited"] != x["inv_amount"] {
			a.credits(int(x["inv_id"].(float64)))
		}
	}
	a.is("the pump that came back", a.state("P-2"), "Recalled")
	page = a.get(fmt.Sprintf("/recalls/%d", recall))
	if !strings.Contains(page, "Of 7 when it started") {
		t.Fatal("the recall does not say how many there were")
	}
	a.numbersAgree()
	a.stockAgrees()

	// Nothing to follow, nothing to recall.
	plain := a.takes(other, 5, 5, "")
	has(t, a.get(fmt.Sprintf("/trace?receipt=%d", plain)), "nothing to follow")
	a.does("recall_receipt", "receipts", plain, words, 409)

	// The other delivery is recalled without its products. Nobody else gets a letter.
	a.does("recall_receipt", "receipts", good, words, 200)
	if letters = a.lettersOf(a.last("recalls", "rca")); len(letters) != 1 || letters[float64(east)] != 4 {
		t.Fatal(letters)
	}
}

// A batch can be recalled alone, without what was made from it, and also when
// no customer has any.
func TestRecallOfOneBatch(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	part, whole := a.thing("Valve", "Batch"), a.thing("Pump", "Serial")
	first := a.takes(part, 20, 5, "V-1")
	a.finishes(a.making(whole, part, 2), 2, "P-1, P-2")
	north := a.client("North")
	a.sells(north, whole, 1, "P-1")
	recall := func(number string, through bool) int {
		t.Helper()
		a.does("recall_lot", "lots", int(a.lot(number)["lot_id"].(float64)), fmt.Sprintf(`"rca_name":"It","rca_reason":"Bad","rca_text":"Stop.","rca_through":%t`, through), 200)
		return a.last("recalls", "rca")
	}
	id := recall("V-1", false)
	a.is("the pump", a.state("P-2"), "Available")
	if n := len(a.lettersOf(id)); n != 0 {
		t.Fatal(n, "letters")
	}
	has(t, a.get(fmt.Sprintf("/recalls/%d", id)), "No customer has units of it.", "It also went into other goods", "P-1")
	a.does("close_recall", "recalls", id, "", 200)
	// The whole delivery can follow, also with a number that is held already.
	a.does("block_lot", "lots", int(a.lot("P-2")["lot_id"].(float64)), `"lot_note":"Scratched"`, 200)
	a.does("recall_receipt", "receipts", first, `"rca_name":"All","rca_reason":"Bad","rca_text":"Stop.","rca_through":true`, 200)
	a.is("the blocked pump", a.state("P-2"), "Recalled")
	a.is("the batch", a.state("V-1"), "Recalled")
	if letters := a.lettersOf(a.last("recalls", "rca")); len(letters) != 1 || letters[float64(north)] != 1 {
		t.Fatal(letters)
	}
	a.does("release_lot", "lots", int(a.lot("P-2")["lot_id"].(float64)), "", 200)

	// Goods are with the customer again after a credit note was a mistake.
	invoice := a.sells(north, whole, 1, "P-2")
	a.does("undo_credit", "credits", a.credits(invoice), "", 200)
	id = recall("P-2", true)
	if letters := a.lettersOf(id); letters[float64(north)] != 1 {
		t.Fatal(letters)
	}

	// The till does not always know who bought something.
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":200}`, 200)
	loose := a.takes(part, 3, 5, "V-9")
	a.do("PATCH", fmt.Sprintf("/api/products/%d", part), fmt.Sprintf(`{"prd_version":%v,"prd_counter":true}`, a.row("products", part)["prd_version"]), 200)
	a.do("POST", "/api/sales?then=pay_sale", fmt.Sprintf(`{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":%d,"tsn_quantity":2,"tsn_numbers":"V-9 x 2"}],"sale_payments":[{"tsp_tnd_fk":1,"tsp_amount":300}]}`, part), 200)
	has(t, a.get(fmt.Sprintf("/trace?receipt=%d", loose)), "2 units went to customers whose name nobody wrote down")
	a.numbersAgree()
}

func (a *suite) reached(number string) map[string]any {
	a.t.Helper()
	return a.one(fmt.Sprintf("/api/numbers/numbers?reach=%v", a.lot(number)["lot_id"]))
}

func serials(prefix string, n int) string {
	var out []string
	for i := range n {
		out = append(out, fmt.Sprintf("%s-%d", prefix, 1001+i))
	}
	return strings.Join(out, ", ")
}

const badGoods = `"rca_name":"All","rca_reason":"Bad","rca_text":"Stop.","rca_through":true`

// A recall of a large delivery starts too, and its pages open.
func TestLargeRecall(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	part := a.thing("Valve", "Serial")
	receipt := a.takes(part, 420, 5, serials("S", 420))
	north := a.client("North")
	a.sells(north, part, 215, serials("S", 215))
	a.does("recall_receipt", "receipts", receipt, badGoods, 200)
	recall := a.last("recalls", "rca")
	if letters := a.lettersOf(recall); letters[float64(north)] != 215 {
		t.Fatal(letters)
	}
	a.is("the last one", a.state("S-1420"), "Recalled")
	has(t, a.get(fmt.Sprintf("/trace?receipt=%d", receipt)), "and 203 more")
	has(t, a.get(fmt.Sprintf("/recalls/%d", recall)), "and 203 more", "North")
	has(t, a.get(fmt.Sprintf("/print/recall_notices/%d", a.last("recall_notices", "rcn"))), "S-1215")
}

// Stock from before a product had numbers gets one as it leaves. It went out,
// and did not come in then.
func TestRecallOfOldStock(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	part, whole := a.thing("Valve", "None"), a.thing("Pump", "Serial")
	a.takes(part, 40, 5, "")
	a.does("track_product", "products", part, `"prd_track":"Batch"`, 200)
	north, south := a.client("North"), a.client("South")
	a.sells(north, part, 5, "OLD-1 x 5")
	page := a.get(fmt.Sprintf("/trace?lot=%v", a.lot("OLD-1")["lot_id"]))
	has(t, page, "North", "Stock from before its numbers")
	a.does("recall_lot", "lots", int(a.lot("OLD-1")["lot_id"].(float64)), badGoods, 200)
	if letters := a.lettersOf(a.last("recalls", "rca")); letters[float64(north)] != 5 {
		t.Fatal(letters)
	}
	// The same, on its way into work.
	today := clock().UTC().Format("2006-01-02")
	bom := a.add("boms", fmt.Sprintf(`{"bom_name":"Pump","bom_prd_made_fk":%d,"bom_lines":[{"bml_prd_fk":%d,"bml_quantity":2}]}`, whole, part))
	a.does("activate_bom", "boms", bom, "", 200)
	work := a.add("works", fmt.Sprintf(`{"wor_name":"Make it","wor_prd_made_fk":%d,"wor_bom_fk":%d,"wor_quantity":2,"wor_start":"%s","wor_due":"2027-01-20"}`, whole, bom, today))
	a.does("release_work", "works", work, "", 200)
	a.does("issue_materials", "works", work, fmt.Sprintf(`"mis_date":"%s","material_issue_lines":[{"mil_wom_fk":%d,"mil_quantity":4,"mil_numbers":"OLD-2 x 4"}]`, today, a.last("work_materials", "wom")), 200)
	a.finishes(fmt.Sprint(work), 1, "P-1")
	a.sells(south, whole, 1, "P-1")
	a.does("recall_lot", "lots", int(a.lot("OLD-2")["lot_id"].(float64)), badGoods, 200)
	if letters := a.lettersOf(a.last("recalls", "rca")); len(letters) != 1 || letters[float64(south)] != 1 {
		t.Fatal(letters)
	}
	a.finishes(fmt.Sprint(work), 1, "P-2")
	a.is("the pump made later", a.state("P-2"), "Blocked")
	a.numbersAgree()
	a.stockAgrees()
}

// What was taken back from a work order was not made there after all.
func TestRecallAfterWorkTakenBack(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	part, whole := a.thing("Valve", "Batch"), a.thing("Pump", "Batch")
	a.takes(part, 4, 5, "V-1")
	a.finishes(a.making(whole, part, 2), 2, "B-1")
	a.does("undo_output", "outputs", a.last("outputs", "out"), "", 200)
	if n := len(a.reached("V-1")["into"].([]any)); n != 0 {
		t.Fatal(n, "numbers were made from it")
	}
	a.takes(part, 4, 5, "V-2")
	a.finishes(a.making(whole, part, 2), 2, "B-1")
	a.sells(a.client("North"), whole, 2, "B-1 x 2")
	a.does("recall_lot", "lots", int(a.lot("V-1")["lot_id"].(float64)), badGoods, 200)
	a.is("the pumps", a.state("B-1"), "Available")
	if letters := a.lettersOf(a.last("recalls", "rca")); len(letters) != 0 {
		t.Fatal(letters)
	}
	a.does("recall_lot", "lots", int(a.lot("V-2")["lot_id"].(float64)), badGoods, 200)
	a.is("the pumps", a.state("B-1"), "Recalled")
}

// A recall says where it cannot follow the goods, and which customers it did
// not write to.
func TestRecallTellsWhatItMisses(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	part, casting := a.thing("Valve", "Batch"), a.thing("Casting", "None")
	a.takes(part, 20, 5, "V-1")
	a.finishes(a.making(casting, part, 2), 2, "")
	north, south := a.client("North"), a.client("South")
	a.sells(north, part, 2, "V-1 x 2")
	credit := a.credits(a.sells(south, part, 4, "V-1 x 4"))
	lot := int(a.lot("V-1")["lot_id"].(float64))
	const why = "nobody can follow those any further: 2 × Casting"
	has(t, a.get(fmt.Sprintf("/lots/%d", lot)), why)
	a.does("recall_lot", "lots", lot, badGoods, 200)
	path := fmt.Sprintf("/recalls/%d", a.last("recalls", "rca"))
	page := a.get(path)
	has(t, page, why)
	lacks(t, page, "no letter was written", "South")
	a.does("undo_credit", "credits", credit, "", 200)
	has(t, a.get(path), "no letter was written", "South")
}

// What was called back does not become free stock at the till.
func TestRecalledGoodsAtTheTill(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	part := a.thing("Valve", "Batch")
	a.do("PATCH", fmt.Sprintf("/api/products/%d", part), fmt.Sprintf(`{"prd_version":%v,"prd_counter":true,"prd_price":10}`, a.row("products", part)["prd_version"]), 200)
	a.takes(part, 5, 5, "V-9")
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":900}`, 200)
	a.do("POST", "/api/sales?then=pay_sale", fmt.Sprintf(`{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":%d,"tsn_quantity":2,"tsn_numbers":"V-9 x 2"}],"sale_payments":[{"tsp_tnd_fk":1,"tsp_amount":300}]}`, part), 200)
	a.does("recall_lot", "lots", int(a.lot("V-9")["lot_id"].(float64)), badGoods, 200)
	back := func(more string, status int) string {
		t.Helper()
		return a.do("POST", "/api/sale_returns?then=post_return", fmt.Sprintf(`{"trt_name":"Recalled","trt_shf_fk":1,"trt_tnd_fk":101,"sale_return_lines":[{"trl_prd_fk":%d,"trl_quantity":1,"trl_shelf":1%s}]}`, part, more), status)
	}
	has(t, back("", 422), "say which number of Valve")
	back(`,"trl_numbers":"V-9"`, 200)
	a.is("in stock", a.lot("V-9")["lot_onhand"], 4.0)
	a.is("with customers", a.reached("V-9")["unknown"], 1.0)
	a.numbersAgree()
}

// A transfer that names no numbers leaves recalled goods for last.
func TestTransferLeavesRecalledGoods(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	part := a.thing("Valve", "Batch")
	a.takes(part, 5, 5, "V-1")
	a.takes(part, 5, 5, "V-2")
	a.does("recall_lot", "lots", int(a.lot("V-1")["lot_id"].(float64)), badGoods, 200)
	const from, to = 1, 3
	move := func(n int) string {
		t.Helper()
		a.do("POST", "/api/transfers", fmt.Sprintf(`{"trf_name":"Move","trf_whs_from_fk":%d,"trf_whs_to_fk":%d,"trf_date":"2026-12-21","transfer_lines":[{"tfl_prd_fk":%d,"tfl_quantity":%d}]}`, from, to, part, n), 200)
		a.does("move_transfer", "transfers", a.last("transfers", "trf"), `"trf_date":"2026-12-21"`, 200)
		return fmt.Sprint(a.row("movements", a.last("movements", "mov"))["mov_numbers"])
	}
	bin := 0.0
	for _, x := range a.rows("bins") {
		if x["bin_prd_fk"] == float64(part) && x["bin_whs_fk"] == float64(from) {
			bin = x["bin_id"].(float64)
		}
	}
	a.is("offered", a.one(fmt.Sprintf("/api/numbers/numbers?item=%d&place=%v&quantity=3&with=mov_trf_fk:%d", part, bin, 1))["suggestion"], "V-2 x 3")
	a.is("moved", move(3), "V-2 x 3")
	a.is("the batch on hold", a.state("V-1"), "Recalled")
	a.numbersAgree()
}

// atTheTill opens the till and lets it sell and take back a product.
func (a *suite) atTheTill(product int) func(more, head string, status int) string {
	a.t.Helper()
	a.do("PATCH", fmt.Sprintf("/api/products/%d", product), fmt.Sprintf(`{"prd_version":%v,"prd_counter":true,"prd_price":10}`, a.row("products", product)["prd_version"]), 200)
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":900}`, 200)
	return func(more, head string, status int) string {
		a.t.Helper()
		return a.do("POST", "/api/sale_returns?then=post_return", fmt.Sprintf(`{"trt_name":"Back","trt_shf_fk":1,"trt_tnd_fk":101%s,"sale_return_lines":[{"trl_prd_fk":%d,%s}]}`, head, product, more), status)
	}
}
func (a *suite) recallsAll(number string) map[float64]float64 {
	a.t.Helper()
	a.does("recall_lot", "lots", int(a.lot(number)["lot_id"].(float64)), badGoods, 200)
	return a.lettersOf(a.last("recalls", "rca"))
}

// Goods that come back without a receipt come from somebody who had them.
func TestRecallAfterReturnWithoutReceipt(t *testing.T) {
	for _, named := range []bool{true, false} {
		t.Run(fmt.Sprint("named ", named), func(t *testing.T) {
			a := openQuality(t)
			a.token = "admin"
			part := a.thing("Valve", "Serial")
			a.takes(part, 2, 5, "S-1, S-2")
			north, south := a.client("North"), a.client("South")
			back, head := a.atTheTill(part), ""
			if named {
				head = fmt.Sprintf(`,"trt_acc_fk":%d`, south)
			}
			a.sells(north, part, 1, "S-1")
			back(`"trl_quantity":1,"trl_shelf":1,"trl_numbers":"S-1"`, head, 200)
			back(`"trl_quantity":1,"trl_shelf":1,"trl_numbers":"S-1"`, head, 422)
			a.sells(south, part, 1, "S-1")
			// Nobody is left out. North gets a letter too, and the page says why.
			if letters := a.recallsAll("S-1"); len(letters) != 2 || letters[float64(south)] != 1 {
				t.Fatal(letters)
			}
			has(t, a.get(fmt.Sprintf("/recalls/%d", a.last("recalls", "rca"))), "came back without a word on who had them")
			a.numbersAgree()
		})
	}
	// Units of a batch cannot come back twice. When two customers can have
	// brought them, both get a letter.
	a := openQuality(t)
	a.token = "admin"
	part := a.thing("Valve", "Batch")
	a.takes(part, 9, 5, "V-9")
	north, south := a.client("North"), a.client("South")
	back := a.atTheTill(part)
	a.sells(north, part, 2, "V-9 x 2")
	back(`"trl_quantity":2,"trl_shelf":2,"trl_numbers":"V-9"`, "", 200)
	back(`"trl_quantity":1,"trl_shelf":1,"trl_numbers":"V-9"`, "", 422)
	a.is("in stock", a.lot("V-9")["lot_onhand"], 9.0)
	a.sells(north, part, 1, "V-9 x 1")
	a.sells(south, part, 1, "V-9 x 1")
	back(`"trl_quantity":1,"trl_shelf":1,"trl_numbers":"V-9"`, "", 200)
	if letters := a.recallsAll("V-9"); len(letters) != 2 {
		t.Fatal(letters)
	}
	// A number that nobody knows is no way around the hold.
	for _, number := range []string{"V-7", "Not numbered"} {
		has(t, back(fmt.Sprintf(`"trl_quantity":1,"trl_shelf":1,"trl_numbers":%q`, number), "", 422), "say which number of Valve")
	}
	a.numbersAgree()
}

// Units without a number have nothing in common, so no trail leads through them.
func TestRecallStopsAtStockWithoutNumbers(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	part, whole := a.thing("Valve", "Batch"), a.thing("Pump", "None")
	a.takes(part, 20, 5, "V-1")
	work := a.making(whole, part, 5)
	a.finishes(work, 2, "")
	a.does("track_product", "products", whole, `"prd_track":"Batch"`, 200)
	east := a.client("East")
	a.sells(east, whole, 1, "")
	// What was taken back does not keep the order from giving new numbers.
	a.does("undo_output", "outputs", a.last("outputs", "out"), `"obk_good":1,"obk_numbers":"B x 1"`, 200)
	a.finishes(work, 4, "N x 4")
	a.numbersAgree()
	if letters := a.recallsAll("V-1"); len(letters) != 0 {
		t.Fatal(letters)
	}
	a.is("the new pumps", a.state("N"), "Recalled")
	has(t, a.get(fmt.Sprintf("/recalls/%d", a.last("recalls", "rca"))), "nobody can follow those any further: 1 × Pump")
}

// A delivery can bring goods without a number too. The recall says so.
func TestRecallNamesGoodsWithoutNumbers(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	part, gasket := a.thing("Valve", "Batch"), a.thing("Gasket", "None")
	sup := a.add("suppliers", `{"sup_name":"Maker","sup_category":"Goods"}`)
	pur := a.add("purchases", fmt.Sprintf(`{"pur_name":"Things","pur_sup_fk":%d,"purchase_lines":[{"pul_prd_fk":%d,"pul_quantity":5,"pul_price":5},{"pul_prd_fk":%d,"pul_quantity":3,"pul_price":5}]}`, sup, part, gasket))
	a.token = "finance"
	a.does("approve_purchase", "purchases", pur, "", 200)
	a.token = "admin"
	line := a.last("purchase_lines", "pul")
	a.does("receive_purchase", "purchases", pur, fmt.Sprintf(`"rcp_date":"2026-12-10","receipt_lines":[{"rcl_pul_fk":%d,"rcl_quantity":5,"rcl_numbers":"V-1"},{"rcl_pul_fk":%d,"rcl_quantity":3}]`, line-1, line), 200)
	receipt := a.last("receipts", "rcp")
	const why = "nobody can follow those: 3 × Gasket"
	has(t, a.get(fmt.Sprintf("/trace?receipt=%d", receipt)), why)
	has(t, a.get(fmt.Sprintf("/receipts/%d", receipt)), why)
	a.does("recall_receipt", "receipts", receipt, badGoods, 200)
	has(t, a.get(fmt.Sprintf("/recalls/%d", a.last("recalls", "rca"))), why)
}

// A supplier already used the material when it was called back. What they made
// comes in, and stays on hold.
func TestRecallWhileASupplierWorks(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	today := clock().UTC().Format("2006-01-02")
	sheet, coated := a.thing("Sheet", "Batch"), a.thing("Coated", "Batch")
	a.takes(sheet, 20, 5, "V-1")
	a.do("PATCH", fmt.Sprintf("/api/products/%d", coated), fmt.Sprintf(`{"prd_version":%v,"prd_sup_work_fk":6,"prd_fee":10}`, a.row("products", coated)["prd_version"]), 200)
	bom := a.add("boms", fmt.Sprintf(`{"bom_prd_made_fk":%d,"bom_lines":[{"bml_prd_fk":%d,"bml_quantity":2}]}`, coated, sheet))
	a.does("activate_bom", "boms", bom, "", 200)
	a.add("warehouses", `{"whs_name":"With the painter","whs_sup_fk":6}`)
	a.does("make_product", "products", coated, fmt.Sprintf(`"wor_quantity":6,"wor_start":"%s","wor_due":"2027-02-01"`, today), 200)
	work := a.last("works", "wor")
	a.does("release_work", "works", work, "", 200)
	a.does("send_materials", "works", work, fmt.Sprintf(`"trf_date":"%s"`, today), 200)
	receive := func(numbers string) {
		t.Helper()
		a.does("receive_work", "works", work, fmt.Sprintf(`"mis_date":"%s","mis_good":2,"mis_rejected":0,"mis_numbers":%q`, today, numbers), 200)
	}
	receive("C-1")
	// Only what was called back hands on its hold. Other held goods stay refused.
	lot := int(a.lot("V-1")["lot_id"].(float64))
	a.does("block_lot", "lots", lot, `"lot_note":"Look at it"`, 200)
	a.does("receive_work", "works", work, fmt.Sprintf(`"mis_date":"%s","mis_good":2,"mis_rejected":0,"mis_numbers":"C-2"`, today), 422)
	a.recallsAll("V-1")
	a.is("made before", a.state("C-1"), "Recalled")
	receive("C-2")
	a.is("made after", a.state("C-2"), "Blocked")
	a.is("still at the painter", a.lot("V-1")["lot_onhand"], 12.0)
	a.numbersAgree()
	a.stockAgrees()
}

// The same return can be booked twice, and a return can bring a number that
// nobody knew. Neither hides a later customer, or keeps them from returning it.
func TestReturnsBookedTwice(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	part := a.thing("Valve", "None")
	a.takes(part, 9, 5, "")
	a.does("track_product", "products", part, `"prd_track":"Batch"`, 200)
	north, south := a.client("North"), a.client("South")
	back := a.atTheTill(part)
	one := func(number string) string {
		return fmt.Sprintf(`"trl_quantity":1,"trl_shelf":1,"trl_numbers":%q`, number)
	}
	a.takes(part, 5, 5, "V-9")
	invoice := a.sells(north, part, 1, "V-9 x 1")
	back(one("V-9"), "", 200)
	a.sells(south, part, 1, "V-9 x 1")
	credit := a.credits(invoice)
	who := func() (out []any) {
		for _, x := range a.reached("V-9")["parties"].([]any) {
			out = append(out, x.(map[string]any)["id"])
		}
		return
	}
	if got := who(); len(got) != 1 || got[0] != float64(south) {
		t.Fatal(got)
	}
	a.does("undo_credit", "credits", credit, "", 200)
	if got := who(); len(got) != 2 {
		t.Fatal(got)
	}
	// Nothing was called back, so old stock comes in under a new number.
	back(one("OLD-1"), "", 200)
	a.sells(south, part, 1, "OLD-1 x 1")
	back(one("OLD-1"), "", 200)
	back(one("OLD-1"), "", 422)
	a.numbersAgree()
}

// Recalled goods are not taken apart either, wherever they are.
func TestRecalledGoodsStayWhole(t *testing.T) {
	apart(t)
	a := openQuality(t)
	a.token = "admin"
	part, whole := a.thing("Valve", "Batch"), a.thing("Pump", "Serial")
	a.takes(part, 9, 5, "V-1")
	a.finishes(a.making(whole, part, 1), 1, "P-1")
	place := a.add("warehouses", `{"whs_name":"With the painter","whs_sup_fk":6}`)
	a.recallsAll("P-1")
	a.do("POST", "/api/transfers", fmt.Sprintf(`{"trf_name":"Move","trf_whs_from_fk":1,"trf_whs_to_fk":%d,"trf_date":"2026-12-21","transfer_lines":[{"tfl_prd_fk":%d,"tfl_quantity":1,"tfl_numbers":"P-1"}]}`, place, whole), 200)
	a.does("move_transfer", "transfers", a.last("transfers", "trf"), `"trf_date":"2026-12-21"`, 200)
	has(t, a.does("take_apart", "products", whole, fmt.Sprintf(`"tka_whs_fk":%d,"tka_quantity":1,"tka_date":"2026-12-22","tka_numbers":"P-1"`, place), 422), "on hold")
}
