package erp_test

import (
	"fmt"
	"strings"
	"testing"
)

// The yellow jacket in M is on hand 18 times and lies on shelf B-03-2.
const jacketMediumYellow, gateway, sensor, sensorBox = 22, 7, 6, 1

// released makes an order that is ready to pick.
func (a *suite) released(name string, lines ...string) int {
	a.t.Helper()
	id := a.add("orders", fmt.Sprintf(`{"sor_name":%q,"sor_acc_fk":3,"sor_booked":"2026-12-22","order_lines":[%s]}`, name, strings.Join(lines, ",")))
	a.does("book_order", "orders", id, "", 200)
	a.does("release_order", "orders", id, "", 200)
	return id
}

// picks writes how many of each line were taken.
func (a *suite) picks(id int, status int, lines ...string) string {
	a.t.Helper()
	old := a.row("picks", id)
	var list []string
	for i, x := range old["pick_lines"].([]any) {
		list = append(list, fmt.Sprintf(`{"pkl_id":%v,%s}`, x.(map[string]any)["pkl_id"], lines[i]))
	}
	return a.do("PATCH", fmt.Sprintf("/api/picks/%d", id), fmt.Sprintf(`{"pck_version":%v,"pick_lines":[%s]}`, old["pck_version"], strings.Join(list, ",")), status)
}

func TestPicking(t *testing.T) {
	a, as := trade(t)
	as("admin")
	// Twenty are ordered and eighteen are there, so the list asks for those.
	order := a.released("Yard crew", fmt.Sprintf(`{"sol_prd_fk":%d,"sol_quantity":20}`, jacketMediumYellow), `{"sol_prd_fk":10,"sol_quantity":1}`)
	as("ops")
	has(t, a.get("/inbox"), "Yard crew")
	a.does("pick_order", "orders", order, "", 200)
	pick := a.last("picks", "pck")
	a.holds("picks", pick, map[string]any{"pck_status": "To pick", "pck_name": "Yard crew", "pck_asked": 18})
	line := a.firstLine("picks", pick, "pick_lines")
	if line["pkl_place"] != "B-03-2" || line["pkl_asked"] != 18.0 || len(a.row("picks", pick)["pick_lines"].([]any)) != 1 {
		t.Fatal(line)
	}
	a.holds("orders", order, map[string]any{"sor_reserved": 18, "sor_picks": 1})
	if x := a.firstLine("orders", order, "order_lines")["sol_pck_fk"]; x != float64(pick) {
		t.Fatal(x)
	}
	as("admin")
	a.placesAgree()
	as("ops")

	// One list at a time, and nothing leaves while somebody is walking.
	has(t, a.does("pick_order", "orders", order, "", 409), "has a pick list already")
	has(t, a.does("deliver_order", "orders", order, `"dlv_date":"2026-12-23"`, 409), "Somebody is picking this order")
	has(t, a.does("finish_pick", "picks", pick, "", 409), "Nothing is picked yet")
	a.does("start_pick", "picks", pick, "", 200)
	a.holds("picks", pick, map[string]any{"pck_status": "Picking", "pck_usr_fk": 2})
	has(t, a.get("/walk"), "One walk", "B-03-2", "18")
	has(t, a.get(fmt.Sprintf("/picks/%d", pick)), "data-counts", "HIVIS-M-YEL", "0850012340222", "Done picking")

	// Sixteen are found. More than the list asks for is a mistake.
	has(t, a.picks(pick, 422, `"pkl_picked":19`), "more than the order asks for")
	a.picks(pick, 200, `"pkl_picked":16`)
	a.does("finish_pick", "picks", pick, "", 200)
	a.holds("picks", pick, map[string]any{"pck_status": "Picked", "pck_short": 2, "pck_loose": 16})
	a.picks(pick, 422, `"pkl_picked":18`)

	// Two boxes, and one of them is packed again.
	pkl := int(line["pkl_id"].(float64))
	pack := func(n, status int) string {
		return a.does("pack_pick", "picks", pick, fmt.Sprintf(`"pkg_kind":"Box","package_lines":[{"pgl_pkl_fk":%d,"pgl_quantity":%d}]`, pkl, n), status)
	}
	pack(10, 200)
	first := a.last("packages", "pkg")
	a.holds("packages", first, map[string]any{"pkg_gross": 7, "pkg_status": "Packed"})
	pack(7, 422)
	pack(6, 200)
	second := a.last("packages", "pkg")
	has(t, pack(1, 409), "Everything is packed")
	a.does("unpack_package", "packages", second, "", 200)
	a.holds("picks", pick, map[string]any{"pck_loose": 6, "pck_packages": 1})
	pack(6, 200)
	third := a.last("packages", "pkg")
	a.does("track_package", "packages", third, `"pkg_tracking":"1Z-77","pkg_weight":5.5`, 200)
	a.holds("packages", third, map[string]any{"pkg_gross": 5.5, "pkg_tracking": "1Z-77"})
	has(t, a.get(fmt.Sprintf("/print/packages/%d", third)), "Box 2 of 2", "1Z-77", "5.5 kg")
	has(t, a.get(fmt.Sprintf("/print/picks/%d", pick)), "B-03-2", "Yellow")
	a.holds("picks", pick, map[string]any{"pck_weight": 12.5, "pck_packages": 2})

	// Shipping takes what was picked and all that has no shelf, and bills that.
	before := a.onhand(jacketMediumYellow)
	a.does("deliver_order", "orders", order, `"dlv_date":"2026-12-23","dlv_carrier":"Northern Freight","dlv_tracking":"NF-1"`, 200)
	delivery := a.last("deliveries", "dlv")
	a.holds("picks", pick, map[string]any{"pck_status": "Shipped", "pck_dlv_fk": delivery})
	lines := a.row("deliveries", delivery)["delivery_lines"].([]any)
	if len(lines) != 2 || lines[0].(map[string]any)["dll_quantity"] != 16.0 || a.onhand(jacketMediumYellow) != before-16 {
		t.Fatal(lines)
	}
	has(t, a.get(fmt.Sprintf("/print/deliveries/%d", delivery)), "Northern Freight", "NF-1", "Packages", "2, 12.5 kg")
	has(t, a.does("unpack_package", "packages", third, "", 409), "left already")
	a.holds("orders", order, map[string]any{"sor_status": "Released", "sor_picks": 0, "sor_to_pick": 4})
	as("admin")
	a.placesAgree()
	as("ops")

	// The rest gets a list of its own.
	a.does("pick_order", "orders", order, "", 200)
	a.holds("picks", a.last("picks", "pck"), map[string]any{"pck_asked": 2})
}

func TestPickingNumbers(t *testing.T) {
	a, as := trade(t)
	as("admin")
	order := a.released("Two gateways", fmt.Sprintf(`{"sol_prd_fk":%d,"sol_quantity":2}`, gateway))
	as("ops")
	a.does("pick_order", "orders", order, "", 200)
	pick := a.last("picks", "pck")
	a.picks(pick, 200, `"pkl_picked":2,"pkl_numbers":"GW-20405, GW-20402"`)
	a.does("finish_pick", "picks", pick, "", 200)
	// Whoever ships it does not type the numbers again.
	a.does("deliver_order", "orders", order, `"dlv_date":"2026-12-23"`, 200)
	numbers := a.firstLine("deliveries", a.last("deliveries", "dlv"), "delivery_lines")["dll_numbers"]
	if s := fmt.Sprint(numbers); !strings.Contains(s, "GW-20405") || !strings.Contains(s, "GW-20402") {
		t.Fatal(numbers)
	}
	a.holds("orders", order, map[string]any{"sor_status": "Delivered"})
	if x := a.firstLine("orders", order, "order_lines")["sol_numbers"]; x != nil {
		t.Fatal(x)
	}
	as("admin")
	a.placesAgree()
}

func TestPickingInUnits(t *testing.T) {
	a, as := trade(t)
	as("admin")
	// Eighteen boxes of ten are ordered. 178 sensors fill seventeen.
	order := a.released("Boxes", fmt.Sprintf(`{"sol_prd_fk":%d,"sol_pun_fk":%d,"sol_quantity":18}`, sensor, sensorBox))
	as("ops")
	a.does("pick_order", "orders", order, "", 200)
	pick := a.last("picks", "pck")
	line := a.firstLine("picks", pick, "pick_lines")
	if line["pkl_asked"] != 17.0 || line["pkl_units"] != 170.0 || line["pkl_unit"] != "Box of 10" {
		t.Fatal(line)
	}
	has(t, a.get(fmt.Sprintf("/picks/%d", pick)), "Box of 10", "0850012340601")
	a.picks(pick, 200, `"pkl_picked":17`)
	a.does("finish_pick", "picks", pick, "", 200)
	a.does("deliver_order", "orders", order, `"dlv_date":"2026-12-23"`, 200)
	if n := a.firstLine("deliveries", a.last("deliveries", "dlv"), "delivery_lines")["dll_units"]; n != 170.0 {
		t.Fatal(n)
	}
	as("admin")
	a.placesAgree()
}

func TestPickCancelled(t *testing.T) {
	a, as := trade(t)
	as("admin")
	order := a.released("Changed their mind", fmt.Sprintf(`{"sol_prd_fk":%d,"sol_quantity":5}`, jacketMediumYellow))
	a.does("pick_order", "orders", order, "", 200)
	pick := a.last("picks", "pck")
	a.picks(pick, 200, `"pkl_picked":5`)
	a.does("finish_pick", "picks", pick, "", 200)
	a.does("repeat_pick", "picks", pick, "", 200)
	a.does("cancel_pick", "picks", pick, "", 200)
	// The goods stay reserved, and the order can ship without a list.
	a.holds("orders", order, map[string]any{"sor_pck_fk": nil, "sor_picks": 0, "sor_reserved": 5})
	a.does("pick_order", "orders", order, "", 200)
	again := a.last("picks", "pck")
	// Closing the order takes its list along and lets the goods go.
	a.does("close_order", "orders", order, "", 200)
	a.holds("picks", again, map[string]any{"pck_status": "Cancelled"})
	a.holds("orders", order, map[string]any{"sor_reserved": 0, "sor_pck_fk": nil})
	a.placesAgree()

	// Without a list an order ships as before.
	other := a.released("Straight away", fmt.Sprintf(`{"sol_prd_fk":%d,"sol_quantity":5}`, jacketMediumYellow))
	a.does("deliver_order", "orders", other, `"dlv_date":"2026-12-23"`, 200)
	a.holds("orders", other, map[string]any{"sor_status": "Delivered"})
}

func TestPickingPerRole(t *testing.T) {
	a, as := trade(t)
	as("admin")
	order := a.released("Jackets", fmt.Sprintf(`{"sol_prd_fk":%d,"sol_quantity":5}`, jacketMediumYellow))
	for _, who := range []string{"sales", "finance", "buyer"} {
		as(who)
		a.do("POST", "/api/actions/pick_order", fmt.Sprintf(`{"id":%d,"version":3}`, order), 403)
	}
	as("ops")
	a.does("pick_order", "orders", order, "", 200)
	pick := a.last("picks", "pck")
	// Sales follows the list and has nothing to press or fill in.
	as("sales")
	page := a.get(fmt.Sprintf("/picks/%d", pick))
	has(t, page, "B-03-2", "To pick")
	without(t, page, "data-counts", "Start picking", "Cancel pick list")
	a.picks(pick, 403, `"pkl_picked":5`)
	as("buyer")
	a.do("GET", fmt.Sprintf("/api/picks/%d", pick), "", 404)
}
