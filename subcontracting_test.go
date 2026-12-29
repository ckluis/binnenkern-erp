package erp_test

import (
	"fmt"
	"testing"
	"time"
)

// Materials wait at the supplier who works on them. They stay ours, nobody can
// sell them from there, and what comes back uses them up.
func TestSupplierKeepsOurMaterials(t *testing.T) {
	apart(t)
	a := easy(t)
	today := clock().UTC().Format(time.DateOnly)
	agrees := func() {
		t.Helper()
		a.stockAgrees()
		a.workAgrees()
		a.numbersAgree()
	}
	stock := func(product, quantity int, more string) {
		t.Helper()
		a.perform("count_stock", "products", fmt.Sprint(product), fmt.Sprintf(`,"cnt_whs_fk":1,"cnt_quantity":%d,"cnt_price":7,"cnt_date":"%s","cnt_reason":"Count"%s`, quantity, today, more), 200)
	}
	sheet := a.added("products", `{"prd_name":"Plain sheet","prd_code":"SUB-1","prd_price":20,"prd_stocked":true}`, "prd_id")
	paint := a.added("products", `{"prd_name":"Paint","prd_code":"SUB-2","prd_price":5,"prd_stocked":true}`, "prd_id")
	stock(sheet, 30, "")
	coated := a.added("products", `{"prd_name":"Coated sheet","prd_code":"SUB-3","prd_price":90,"prd_stocked":true,"prd_sup_work_fk":6,"prd_fee":10}`, "prd_id")
	bom := a.added("boms", fmt.Sprintf(`{"bom_prd_made_fk":%d,"bom_lines":[{"bml_prd_fk":%d,"bml_quantity":2},{"bml_prd_fk":%d,"bml_quantity":1,"bml_brought":true}]}`, coated, sheet, paint), "bom_id")
	a.perform("activate_bom", "boms", fmt.Sprint(bom), "", 200)
	order := func(n int) string {
		t.Helper()
		a.perform("make_product", "products", fmt.Sprint(coated), fmt.Sprintf(`,"wor_quantity":%d,"wor_start":"%s","wor_due":"2027-02-01"`, n, today), 200)
		work := a.newest("works", "wor_id")
		a.perform("release_work", "works", work, "", 200)
		return work
	}

	// Without a place of its own the supplier gets the materials when the work begins.
	work := order(1)
	a.says("works/"+work, "wor_missing", 2, "wor_to_send", 2, "wor_whs_from_fk", 1)
	a.perform("send_materials", "works", work, `,"trf_date":"`+today+`"`, 409)
	a.perform("cancel_work", "works", work, "", 200)

	place := a.added("warehouses", `{"whs_name":"With the painter","whs_sup_fk":6}`, "whs_id")
	a.do("POST", "/api/warehouses", `{"whs_name":"Twice","whs_sup_fk":6}`, 422)
	work = order(10)
	a.says("works/"+work, "wor_missing", 20, "wor_to_send", 20, "wor_whs_from_fk", place)
	worth := a.stockAgrees()
	a.perform("send_materials", "works", work, `,"trf_date":"`+today+`"`, 200)
	agrees()
	if a.bin(sheet, 1) != 10 || a.bin(sheet, place) != 20 || a.stockAgrees() != worth {
		t.Fatal(a.bin(sheet, 1), a.bin(sheet, place), a.stockAgrees(), worth)
	}
	a.says("works/"+work, "wor_to_send", 0, "wor_missing", 20, "wor_unreserved", 0)
	a.says("transfers/"+a.newest("transfers", "trf_id"), "trf_status", "Received", "trf_wor_fk", work)
	a.perform("send_materials", "works", work, `,"trf_date":"`+today+`"`, 409)
	a.says(fmt.Sprint("products/", sheet), "prd_onhand", 30, "prd_free", 10)

	// Nobody sells from there.
	a.do("POST", "/api/orders", fmt.Sprintf(`{"sor_name":"From there","sor_acc_fk":1,"sor_whs_fk":%d,"order_lines":[{"sol_prd_fk":%d,"sol_quantity":1}]}`, place, sheet), 422)

	// What comes back uses up its share. Somebody can write down that it took more.
	a.perform("receive_work", "works", work, `,"mis_date":"`+today+`","mis_good":4,"mis_rejected":0`, 200)
	agrees()
	a.says("works/"+work, "wor_finished", 4, "wor_missing", 12, "wor_wip", 0, "wor_status", "In progress")
	a.says("bills/"+a.newest("bills", "bil_id"), "bil_status", "Draft", "bil_amount", 40)
	if a.bin(sheet, place) != 12 || a.bin(coated, 1) != 4 {
		t.Fatal(a.bin(sheet, place), a.bin(coated, 1))
	}
	a.perform("receive_work", "works", work, `,"mis_date":"`+today+`","mis_good":0,"mis_rejected":0`, 422)
	a.perform("receive_work", "works", work, `,"mis_date":"`+today+`","mis_good":7,"mis_rejected":0`, 422)
	a.perform("receive_work", "works", work, `,"mis_date":"`+today+`","mis_good":5,"mis_rejected":1`, 200)
	agrees()
	a.says("works/"+work, "wor_status", "Finished", "wor_finished", 9, "wor_rejected", 1, "wor_missing", 0)
	if a.bin(sheet, place) != 0 {
		t.Fatal(a.bin(sheet, place))
	}

	// Units that were counted wrong go back, and come in again with the same materials.
	stock(sheet, 50, "")
	work = order(4)
	a.perform("send_materials", "works", work, `,"trf_date":"`+today+`"`, 200)
	receive := func(good int) string {
		t.Helper()
		a.perform("receive_work", "works", work, fmt.Sprintf(`,"mis_date":"%s","mis_good":%d,"mis_rejected":0`, today, good), 200)
		agrees()
		return a.newest("outputs", "out_id")
	}
	out := receive(2)
	a.says("outputs/"+out, "out_cost", 48, "out_share", 28)
	a.perform("undo_output", "outputs", out, "", 200)
	agrees()
	a.says("works/"+work, "wor_wip", 28, "wor_finished", 0)
	out = receive(2)
	a.says("outputs/"+out, "out_cost", 48)
	a.says("works/"+work, "wor_wip", 0, "wor_missing", 4)
	receive(2)
	a.says("works/"+work, "wor_wip", 0, "wor_status", "Finished")

	// What a supplier has already counts first. Only the rest is sent.
	a.perform("make_product", "products", fmt.Sprint(sheet), "", 409)
	a.perform("count_stock", "products", fmt.Sprint(sheet), fmt.Sprintf(`,"cnt_whs_fk":%d,"cnt_quantity":3,"cnt_price":7,"cnt_date":"%s","cnt_reason":"Count"`, place, today), 200)
	work = order(4)
	a.perform("send_materials", "works", work, `,"trf_date":"`+today+`"`, 200)
	agrees()
	if a.bin(sheet, place) != 8 {
		t.Fatal(a.bin(sheet, place))
	}
	a.says("works/"+work, "wor_to_send", 0)
}
