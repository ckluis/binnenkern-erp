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
