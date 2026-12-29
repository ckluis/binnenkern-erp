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

// A customer brings material and keeps owning it. We count it, make something of
// it for that customer only, and send back the rest. It never has a value here.
func TestCustomerSuppliesMaterials(t *testing.T) {
	apart(t)
	a := easy(t)
	today := clock().UTC().Format(time.DateOnly)
	agrees := func() {
		t.Helper()
		a.stockAgrees()
		a.workAgrees()
		a.numbersAgree()
		for _, x := range a.rows("products") {
			if x["prd_theirs"] == true && x["prd_worth"] != 0.0 {
				t.Fatalf("%v has a value of %v", x["prd_name"], x["prd_worth"])
			}
		}
	}
	bad := func(route, body, word string) {
		t.Helper()
		has(t, a.do("POST", "/api/"+route, body, 422), word)
	}
	bad("products", `{"prd_name":"Whose","prd_code":"CUS-0","prd_price":1,"prd_stocked":true,"prd_theirs":true}`, "Say which customer supplies this product")
	bad("products", `{"prd_name":"Whose","prd_code":"CUS-0","prd_price":1,"prd_acc_fk":1}`, "kept in stock")
	bad("products", `{"prd_name":"Whose","prd_code":"CUS-0","prd_price":1,"prd_stocked":true,"prd_acc_fk":1,"prd_counter":true}`, "not sold at the till")
	cloth := a.added("products", `{"prd_name":"Their cloth","prd_code":"CUS-1","prd_price":0,"prd_stocked":true,"prd_acc_fk":1,"prd_theirs":true}`, "prd_id")
	dye := a.added("products", `{"prd_name":"Their dye","prd_code":"CUS-2","prd_price":0,"prd_stocked":true,"prd_acc_fk":1,"prd_theirs":true,"prd_track":"Batch"}`, "prd_id")
	shirt := a.added("products", `{"prd_name":"Shirt for one","prd_code":"CUS-3","prd_price":40,"prd_stocked":true,"prd_acc_fk":1}`, "prd_id")
	common := a.added("products", `{"prd_name":"Shirt for all","prd_code":"CUS-4","prd_price":40,"prd_stocked":true}`, "prd_id")

	// It is only a part of what is made for that customer, and nobody buys or sells it.
	part := func(product int) string {
		return fmt.Sprintf(`{"bom_prd_made_fk":%d,"bom_lines":[{"bml_prd_fk":%d,"bml_quantity":2},{"bml_prd_fk":%d,"bml_quantity":1},{"bml_prd_fk":6,"bml_quantity":1}]}`, product, cloth, dye)
	}
	bad("boms", part(common), "Their cloth is only for")
	bad("boms", part(cloth), "")
	bom := a.added("boms", part(shirt), "bom_id")
	a.perform("activate_bom", "boms", fmt.Sprint(bom), "", 200)
	order := func(customer, product int) string {
		return fmt.Sprintf(`{"sor_name":"Shirts","sor_acc_fk":%d,"order_lines":[{"sol_prd_fk":%d,"sol_quantity":5}]}`, customer, product)
	}
	bad("orders", order(1, cloth), "")
	bad("orders", order(2, shirt), "Shirt for one is only for")
	sale := fmt.Sprint(a.added("orders", order(1, shirt), "sor_id"))
	a.do("PATCH", "/api/orders/"+sale, fmt.Sprintf(`{"sor_version":%v,"sor_acc_fk":2}`, a.one("/api/orders/" + sale)["sor_version"]), 422)
	bad("purchases", fmt.Sprintf(`{"pur_name":"Cloth","pur_sup_fk":1,"purchase_lines":[{"pul_prd_fk":%d,"pul_quantity":5,"pul_price":1}]}`, cloth), "")

	a.perform("count_stock", "products", "6", `,"cnt_whs_fk":1,"cnt_quantity":50,"cnt_price":7,"cnt_date":"`+today+`","cnt_reason":"Count"`, 200)
	a.perform("make_product", "products", fmt.Sprint(shirt), `,"wor_quantity":5,"wor_start":"`+today+`","wor_due":"2027-02-01"`, 200)
	work := a.newest("works", "wor_id")
	a.perform("release_work", "works", work, "", 200)
	a.says(fmt.Sprint("products/", cloth), "prd_ask", 10, "prd_worth", 0)
	has(t, a.get("/api/supply/materials"), `"ask"`)

	// They bring more than is needed.
	worth := a.stockAgrees()
	a.perform("receive_supplied", "accounts", "2", `,"cgd_date":"`+today+`"`, 409)
	a.perform("receive_supplied", "accounts", "1", fmt.Sprintf(`,"cgd_date":"%s","cgd_reference":"DN-7","customer_goods_lines":[{"cgl_prd_fk":%d,"cgl_quantity":15},{"cgl_prd_fk":%d,"cgl_quantity":6,"cgl_numbers":"DYE-1"}]`, today, cloth, dye), 200)
	agrees()
	came := a.newest("customer_goods", "cgd_id")
	a.says("customer_goods/"+came, "cgd_kind", "Received", "cgd_units", 21, "cgd_status", "Posted")
	a.says(fmt.Sprint("products/", cloth), "prd_onhand", 15, "prd_ask", 0, "prd_worth", 0, "prd_brought", 15)
	if a.stockAgrees() != worth {
		t.Fatal("their goods changed the value of our stock")
	}
	// Their goods stay theirs while they are here.
	x := a.one(fmt.Sprint("/api/products/", cloth))
	has(t, a.do("PATCH", fmt.Sprint("/api/products/", cloth), fmt.Sprintf(`{"prd_version":%v,"prd_theirs":false}`, x["prd_version"]), 422), "can change once this is zero")
	has(t, a.perform("count_stock", "products", fmt.Sprint(cloth), `,"cnt_whs_fk":1,"cnt_quantity":16,"cnt_price":7,"cnt_date":"`+today+`","cnt_reason":"Count"`, 422), "worth nothing in our books")

	// Only our own material and work are in the cost of what is made.
	own := a.one("/api/products/6")["prd_average"].(float64)
	a.perform("issue_materials", "works", work, fmt.Sprintf(`,"mis_date":"%s"`, today), 200)
	agrees()
	a.perform("finish_work", "works", work, `,"out_date":"`+today+`","out_good":5,"out_rejected":0`, 200)
	agrees()
	if got := a.one(fmt.Sprint("/api/products/", shirt))["prd_worth"].(float64); !near(got, 5*own) {
		t.Fatal(got, 5*own)
	}
	a.says(fmt.Sprint("products/", cloth), "prd_onhand", 5, "prd_used", 10, "prd_other", 0)

	// The rest goes back.
	a.perform("return_supplied", "accounts", "1", `,"cgd_date":"`+today+`"`, 200)
	agrees()
	a.says(fmt.Sprint("products/", cloth), "prd_onhand", 0, "prd_given_back", 5, "prd_other", 0)
	back := a.newest("customer_goods", "cgd_id")
	a.perform("undo_supplied", "customer_goods", back, "", 200)
	agrees()
	a.says(fmt.Sprint("products/", cloth), "prd_onhand", 5, "prd_given_back", 0, "prd_other", 0)
	// What was used already cannot be taken back.
	a.perform("undo_supplied", "customer_goods", came, "", 422)
	agrees()
}

// Companies share their products. What a customer supplies to one company can be
// bought by the other, with a value of its own.
func TestEachCompanyKnowsWhoseMaterialItIs(t *testing.T) {
	apart(t)
	a := easy(t)
	today := clock().UTC().Format(time.DateOnly)
	a.do("POST", "/api/companies", `{"name":"Harbor Tools Inc.","word":"harbor"}`, 200)
	b := a.within("harbor")
	id := a.added("products", `{"prd_name":"Cloth","prd_code":"CUS-9","prd_price":1,"prd_stocked":true}`, "prd_id")
	cloth := fmt.Sprint(id)
	b.perform("count_stock", "products", cloth, `,"cnt_whs_fk":1,"cnt_quantity":5,"cnt_price":7,"cnt_date":"`+today+`","cnt_reason":"Count"`, 200)
	a.do("PATCH", "/api/products/"+cloth, `{"prd_version":`+a.version("products", id, "prd")+`,"prd_acc_fk":1,"prd_theirs":true}`, 200)
	a.perform("receive_supplied", "accounts", "1", `,"cgd_date":"`+today+`","customer_goods_lines":[{"cgl_prd_fk":`+cloth+`,"cgl_quantity":4}]`, 200)
	a.says("products/"+cloth, "prd_theirs", true, "prd_onhand", 4, "prd_worth", 0)
	b = a.within("harbor")
	b.says("products/"+cloth, "prd_theirs", false, "prd_acc_fk", nil, "prd_onhand", 5, "prd_worth", 35)
	a.stockAgrees()
	b.stockAgrees()
}
