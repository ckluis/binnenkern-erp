package erp_test

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
	"time"
)

// away makes what the till sends for a sale without a connection: products,
// how many and a discount, and the cash somebody gave.
func (a *suite) away(list map[string]any, key string, total, given float64, lines ...[3]float64) map[string]any {
	a.t.Helper()
	var rows []any
	for _, l := range lines {
		for _, item := range list["items"].([]any) {
			i := item.(map[string]any)
			if i["id"] != l[0] {
				continue
			}
			var row map[string]any
			for _, p := range i["prices"].([]any) {
				if y := p.(map[string]any); y["unit"] == 0.0 && y["from"].(float64) <= l[1] {
					row = maps.Clone(y)
				}
			}
			row["title"], row["quantity"] = i["title"], l[1]
			if l[2] > 0 {
				row["asks"] = map[string]any{"tsn_percent": l[2]}
			}
			rows = append(rows, row)
		}
	}
	if len(rows) != len(lines) {
		a.t.Fatal("not everything is on the device")
	}
	way := maps.Clone(list["ways"].([]any)[0].(map[string]any))
	way["amount"] = given
	return map[string]any{"key": key + strings.Repeat("0", 20), "at": clock().Add(time.Second).Format(time.RFC3339), "head": list["head"], "total": total, "lines": rows, "payments": []any{way}}
}

func (a *suite) sendsTill(x map[string]any, status string) map[string]any {
	a.t.Helper()
	raw, _ := json.Marshal(x)
	var out map[string]any
	if json.Unmarshal([]byte(a.do("POST", "/api/offline/till", string(raw), 200)), &out) != nil || out["status"] != status {
		a.t.Fatalf("%v instead of %s", out, status)
	}
	return out
}

func TestOfflineTill(t *testing.T) {
	apart(t)
	a := shop(t)
	a.token = "maya"
	has(t, a.get("/api/offline/till"), `"open":false`)
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":200}`, 200)
	var list map[string]any
	a.read("/api/offline/till", &list)
	// Only cash works without a connection, and serial numbers do not.
	if ways := list["ways"].([]any); len(ways) != 1 || ways[0].(map[string]any)["title"] != "Cash" {
		t.Fatal(ways)
	}
	raw, _ := json.Marshal(list["items"])
	without(t, string(raw), "cost", "average", `"id":7,"prices"`)

	// Two tablets and an hour with a discount, like at the till.
	first := a.away(list, "a", 2604.8, 2620, [3]float64{8, 2, 0}, [3]float64{3, 1, 10})
	stock := a.balance(1200)
	a.sendsTill(first, "Booked")
	a.sendsTill(first, "Booked")
	a.amounts("/api/sales/1", map[string]float64{"tsl_subtotal": 2420, "tsl_tax": 184.8, "tsl_amount": 2604.8, "tsl_change": 15.2, "tsl_counted": 2604.8, "tsl_missed": 0})
	a.amounts("/api/shifts/1", map[string]float64{"shf_count": 1, "shf_cash": 2604.8, "shf_expected": 2804.8})
	if a.balance(1030) != 2804.8 || stock == a.balance(1200) {
		t.Fatal(a.balance(1030))
	}

	// A discount above the limit of the till, and one more than there is.
	a.sendsTill(a.away(list, "b", 150, 150, [3]float64{3, 1, 25}), "Waiting")
	a.sendsTill(a.away(list, "c", 200, 200, [3]float64{3, 1, 0}), "Booked")
	other := a.away(list, "d", 1, 1, [3]float64{3, 1, 0})
	row := other["lines"].([]any)[0].(map[string]any)
	row["keeps"] = maps.Clone(row["keeps"].(map[string]any))
	row["keeps"].(map[string]any)["tsn_price"] = 1
	a.sendsTill(other, "Waiting")
	a.amounts("/api/shifts/1", map[string]float64{"shf_cash": 2804.8, "shf_waiting": 151, "shf_expected": 3155.8})
	// The cashier sees that they wait, not what was sent, and cannot book them.
	has(t, a.get("/api/offline_sales"), "such a high discount", "did not come from this server")
	without(t, a.get("/api/offline_sales"), "ofs_data")
	a.do("POST", "/api/actions/book_offline_sale", `{"id":2,"version":1}`, 403)
	has(t, a.do("GET", "/shifts/1", "", 200), "2 sales wait")
	a.token = "sam"
	without(t, a.get("/api/offline_sales"), "ofs_amount")

	// The till closes while they wait. Their cash is part of the count.
	a.token = "maya"
	a.do("POST", "/api/offline/till/device", `{"device":"device-000000000000","waiting":1,"amount":200}`, 200)
	has(t, a.do("GET", "/shifts/1", "", 200), "still had 1 to send")
	a.do("POST", "/api/actions/close_shift", `{"id":1,"version":`+plainNumber(a.one("/api/shifts/1")["shf_version"])+`,"shf_counted":3155.8,"shf_left":155.8}`, 200)
	a.amounts("/api/shifts/1", map[string]float64{"shf_difference": 0, "shf_banked": 3000})
	// The store manager books the first at what was paid and sets the other
	// aside. The count of the closed session does not change.
	a.token = "priya"
	has(t, a.do("GET", "/offline_sales/2", "", 200), "Book it", "25%", "This is not in the books yet")
	has(t, a.do("GET", "/offline_sales/4", "", 200), "This price did not come from the server")
	a.run("book_offline_sale", "offline_sales", 2, "", 200)
	a.amounts("/api/offline_sales/2", map[string]float64{"ofs_tsl_fk": 3, "ofs_counted": 0})
	a.amounts("/api/sales/3", map[string]float64{"tsl_amount": 150, "tsl_usr_fk": 2, "tsl_shf_fk": 1})
	a.run("leave_offline_sale", "offline_sales", 4, "", 422)
	a.run("leave_offline_sale", "offline_sales", 4, `,"ofs_why":"Typed in again"`, 200)
	a.amounts("/api/shifts/1", map[string]float64{"shf_difference": 0, "shf_expected": 3155.8, "shf_waiting": 1, "shf_cash": 2954.8})
	// What stays in the drawer is what the ledger says.
	if a.balance(1030) != 155.8 || a.balance(6900) != -1 {
		t.Fatal(a.balance(1030), a.balance(6900))
	}

	// One that nobody knew of arrives now. The drawer was counted, so its cash
	// is a difference and not in the drawer of the next session.
	a.token = "maya"
	a.sendsTill(a.away(list, "e", 200, 200, [3]float64{3, 1, 0}), "Booked")
	a.amounts("/api/shifts/1", map[string]float64{"shf_expected": 3155.8, "shf_missed": 200, "shf_sold": 3154.8})
	if a.balance(1030) != 155.8 || a.balance(6900) != 199 {
		t.Fatal(a.balance(1030), a.balance(6900))
	}
	a.token = "priya"
	has(t, a.do("GET", "/shifts/1", "", 200), "arrived after this session was closed")
	a.token = "admin"
	a.placesAgree()
	a.taxAgrees()
	a.statementsAgree()
}

// A promotion looks at the whole sale, and the till cannot work it out without
// a connection. The customer paid the price without it, so that is booked.
func TestOfflineWithoutPromotion(t *testing.T) {
	apart(t)
	a := shop(t)
	a.token = "maya"
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":200}`, 200)
	three := `{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":21,"tsn_quantity":3}]}`
	a.do("POST", "/api/sales", three, 200)
	online := a.one("/api/sales/1")["tsl_amount"].(float64)
	var list map[string]any
	a.read("/api/offline/till", &list)
	x := a.away(list, "p", 207.84, 220, [3]float64{21, 3, 0})
	a.sendsTill(x, "Booked")
	a.amounts("/api/sales/2", map[string]float64{"tsl_amount": 207.84, "tsl_change": 12.16, "tsl_saved": 0})
	if online >= 207.84 {
		t.Fatal("there is no promotion for this any more")
	}
	// Two things are odd about another one. Booked by hand it is still what the
	// customer paid.
	y := a.away(list, "q", 155.88, 160, [3]float64{21, 3, 25})
	a.sendsTill(y, "Waiting")
	a.token = "priya"
	a.run("book_offline_sale", "offline_sales", 2, "", 200)
	a.amounts("/api/sales/3", map[string]float64{"tsl_amount": 155.88, "tsl_change": 4.12})
	a.token = "admin"
	a.amounts("/api/shifts/1", map[string]float64{"shf_cash": 363.72})
	a.taxAgrees()
	a.statementsAgree()
}
