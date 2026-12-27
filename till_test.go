package erp_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// shop opens the workspace with a cashier, a second one, a store manager and
// finance. Set BK_COMMERCE_DB to repeat the same steps on PostgreSQL.
func shop(t *testing.T, now ...func() time.Time) *suite {
	t.Helper()
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: filepath.Join(t.TempDir(), "state.json"), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if len(now) > 0 {
		o.Now = now[0]
	}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	for _, x := range []struct {
		login, role string
		user        int
	}{{"maya", "cashier", 2}, {"sam", "cashier", 3}, {"priya", "store_manager", 5}, {"noah", "finance", 4}, {"admin", "admin", 1}} {
		o.Identities = append(o.Identities, bk.Identity{Login: x.login, User: x.user, Role: x.role, Secret: x.login})
	}
	return open(t, o)
}

func (a *suite) amounts(path string, want map[string]float64) {
	a.t.Helper()
	row := a.one(path)
	for k, v := range want {
		if got, _ := row[k].(float64); got-v > .0001 || v-got > .0001 {
			a.t.Fatalf("%s of %s is %v, wanted %v", k, path, row[k], v)
		}
	}
}

// balance is what a ledger account holds, whoever is asking.
func (a *suite) balance(account float64) float64 {
	a.t.Helper()
	token := a.token
	a.token = "admin"
	defer func() { a.token = token }()
	return math.Round(a.account(account)*100) / 100
}

func TestTill(t *testing.T) {
	apart(t)
	a := shop(t)
	a.token = "maya"
	// Nothing can be sold before a till is open.
	sale := `{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":8,"tsn_quantity":2},{"tsn_prd_fk":3,"tsn_quantity":1,"tsn_percent":10}],"sale_payments":[{"tsp_tnd_fk":2,"tsp_amount":2000},{"tsp_tnd_fk":1,"tsp_amount":620}]}`
	a.do("POST", "/api/sales?then=pay_sale", sale, 422)
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":200}`, 200)
	a.amounts("/api/shifts/1", map[string]float64{"shf_float": 200, "shf_brought": 200, "shf_expected": 200, "shf_live": 1})
	if n := a.balance(1030); n != 200 {
		t.Fatal(n)
	}
	// One person has one till, and a till has one person.
	a.do("POST", "/api/actions/open_till", `{"id":2,"version":1,"shf_float":100}`, 422)
	a.token = "sam"
	has(t, a.do("POST", "/api/actions/open_till", `{"id":1,"version":2,"shf_float":200}`, 409), "")
	a.do("GET", "/api/shifts/1", "", 404)

	// Two tablets and an hour with a discount: 2240 + 180, tax on the tablets.
	a.token = "maya"
	stock, cost := a.balance(1200), a.balance(5000)
	has(t, a.do("POST", "/api/sales?then=pay_sale", sale, 200), `"tsl_status":"Paid"`)
	a.amounts("/api/sales/1", map[string]float64{"tsl_subtotal": 2420, "tsl_tax": 184.8, "tsl_amount": 2604.8, "tsl_given": 2620, "tsl_change": 15.2, "tsl_kept": 604.8, "tsl_shf_fk": 1, "tsl_usr_fk": 2, "tsl_left": 3})
	a.amounts("/api/shifts/1", map[string]float64{"shf_count": 1, "shf_sold": 2604.8, "shf_cash": 604.8, "shf_other": 2000, "shf_expected": 804.8, "shf_discounts": 20})
	if a.balance(1030) != 804.8 || a.balance(1050) != 2000 || stock-a.balance(1200) != a.balance(5000)-cost || stock == a.balance(1200) {
		t.Fatal(a.balance(1030), a.balance(1050), stock-a.balance(1200))
	}
	// Costs stay hidden, also in the lines, and finance pages stay closed.
	without(t, a.get("/api/sales/1"), "tsl_cost", "tsn_average", "tsn_cost", "tsn_lac_fk", "tsp_lac_fk")
	without(t, a.get("/api/products/8"), "prd_cost", "prd_average", "prd_worth")
	for _, path := range []string{"/api/postings", "/api/invoices", "/api/ledger", "/api/movements"} {
		a.do("GET", path, "", 404)
	}

	// What the till refuses: more than the drawer gives, too little, too high
	// a discount, another price, and a product that is not for the counter.
	line := func(lines, payments string) string {
		return `{"tsl_til_fk":1,"sale_lines":[` + lines + `],"sale_payments":[` + payments + `]}`
	}
	for want, body := range map[string]string{
		"Only cash gives change":       line(`{"tsn_prd_fk":3}`, `{"tsp_tnd_fk":2,"tsp_amount":250}`),
		"do not cover":                 line(`{"tsn_prd_fk":3}`, `{"tsp_tnd_fk":1,"tsp_amount":150}`),
		"such a high discount":         line(`{"tsn_prd_fk":3,"tsn_percent":25}`, `{"tsp_tnd_fk":1,"tsp_amount":150}`),
		"set by the application":       line(`{"tsn_prd_fk":3,"tsn_price":1}`, `{"tsp_tnd_fk":1,"tsp_amount":1}`),
		"not sold at the till":         line(`{"tsn_prd_fk":2}`, `{"tsp_tnd_fk":1,"tsp_amount":99999}`),
		"On hand cannot go below zero": line(`{"tsn_prd_fk":8,"tsn_quantity":100000}`, `{"tsp_tnd_fk":2,"tsp_amount":121240000}`),
	} {
		has(t, a.do("POST", "/api/sales?then=pay_sale", body, 422), want)
	}
	a.do("GET", "/api/sales/2", "", 404)

	// A parked sale waits, takes a change, and can be paid or dropped.
	has(t, a.do("POST", "/api/sales", `{"tsl_til_fk":1,"tsl_label":"Red coat","sale_lines":[{"tsn_prd_fk":13,"tsn_quantity":4}]}`, 200), "Parked")
	a.amounts("/api/shifts/1", map[string]float64{"shf_count": 1, "shf_sold": 2604.8})
	has(t, a.do("PATCH", "/api/sales/2?then=pay_sale", `{"tsl_version":1,"tsl_percent":10,"sale_payments":[{"tsp_tnd_fk":1,"tsp_amount":30}]}`, 200), "Paid")
	a.amounts("/api/sales/2", map[string]float64{"tsl_subtotal": 23.4, "tsl_tax": 1.93, "tsl_change": 4.67, "tsl_saved": 2.6})
	a.do("PATCH", "/api/sales/2", `{"tsl_version":3,"tsl_label":"Changed"}`, 422)
	a.do("POST", "/api/sales", line(`{"tsn_prd_fk":13}`, ""), 200)
	a.do("POST", "/api/actions/drop_sale", `{"id":3,"version":1}`, 200)

	// One tablet comes back damaged and one is as new. The money leaves the drawer.
	stock = a.balance(1200)
	has(t, a.do("POST", "/api/actions/return_sale", `{"id":1,"version":2,"trt_shf_fk":1,"trt_tnd_fk":1,"trt_name":"Broken","sale_return_lines":[{"trl_tsn_fk":1,"trl_quantity":3,"trl_shelf":0}]}`, 422), "Not returned cannot go below zero")
	has(t, a.do("POST", "/api/actions/return_sale", `{"id":1,"version":2,"trt_shf_fk":1,"trt_tnd_fk":2,"trt_name":"Broken","sale_return_lines":[{"trl_tsn_fk":1,"trl_quantity":1,"trl_shelf":0}]}`, 200), "")
	if a.balance(1200) != stock {
		t.Fatal("a damaged product went back into stock")
	}
	version := a.one("/api/sales/1")["tsl_version"].(float64)
	body, _ := json.Marshal(map[string]any{"id": 1, "version": version, "trt_shf_fk": 1, "trt_tnd_fk": 1, "trt_name": "Changed mind", "sale_return_lines": []any{map[string]any{"trl_tsn_fk": 2, "trl_quantity": 1, "trl_shelf": 0}}})
	a.do("POST", "/api/actions/return_sale", string(body), 200)
	a.amounts("/api/sales/1", map[string]float64{"tsl_returned": 1392.4, "tsl_left": 1})
	a.amounts("/api/shifts/1", map[string]float64{"shf_refunds": 1392.4, "shf_cash_back": 180})

	// Cash moves between the drawer, the safe and a small purchase.
	shift := func(action, more string) {
		t.Helper()
		v := a.one("/api/shifts/1")["shf_version"]
		raw, _ := json.Marshal(v)
		a.do("POST", "/api/actions/"+action, `{"id":1,"version":`+string(raw)+","+more+`}`, 200)
	}
	shift("drop_cash", `"csh_out":300,"csh_name":"Lunch"`)
	shift("add_cash", `"csh_in":50,"csh_name":"Coins"`)
	shift("pay_out", `"csh_out":7.25,"csh_name":"Milk"`)
	expected := 200 + 604.8 + 25.33 - 180 - 300 + 50 - 7.25
	a.amounts("/api/shifts/1", map[string]float64{"shf_expected": expected})
	if n := a.balance(1030); n != 392.88 {
		t.Fatal(n)
	}
	has(t, a.do("POST", "/api/actions/drop_cash", `{"id":1,"version":`+plainNumber(a.one("/api/shifts/1")["shf_version"])+`,"csh_out":5000,"csh_name":"Too much"}`, 422), "not that much cash")

	// Two dollars are missing. Change money stays, and the rest is for the safe.
	shift("close_shift", `"shf_counted":390.88,"shf_left":150,"shf_note":"Counted twice"`)
	a.amounts("/api/shifts/1", map[string]float64{"shf_difference": -2, "shf_banked": 240.88, "shf_live": 0})
	if a.balance(1030) != 150 || a.balance(6900) != 2 || a.balance(1040) != -200+300-50+240.88 {
		t.Fatal(a.balance(1030), a.balance(6900), a.balance(1040))
	}
	a.do("POST", "/api/sales?then=pay_sale", sale, 422)
	// The next session finds the change money, and puts some of it back.
	a.token = "sam"
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":`+plainNumber(a.one("/api/tills/1")["til_version"])+`,"shf_float":100}`, 200)
	a.amounts("/api/shifts/2", map[string]float64{"shf_found": 150, "shf_sent": 50, "shf_expected": 100})
	if n := a.balance(1030); n != 100 {
		t.Fatal(n)
	}
	a.do("GET", "/api/shifts/1", "", 404)

	// The manager sees every till and what each of them did.
	a.token = "priya"
	has(t, a.get("/api/shifts/1"), `"shf_difference":-2`)
	has(t, a.get("/api/reports/till_sales"), "2630.13")
	a.do("GET", "/api/postings", "", 404)
	a.token = "maya"
	a.do("GET", "/api/reports/till_sales", "", 403)

	// A scanned serial number sells exactly that unit, once, and it comes back
	// by its own number.
	a.token = "sam"
	has(t, string(a.do("GET", "/api/codes?code=GW-20405", "", 200)), `"of":7,"ofRoute":"products"`)
	unit := `{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":7,"tsn_numbers":"GW-20405"},{"tsn_prd_fk":6,"tsn_quantity":2}],"sale_payments":[{"tsp_tnd_fk":2,"tsp_amount":1287.10}]}`
	has(t, a.do("POST", "/api/sales?then=pay_sale", unit, 200), `"tsl_status":"Paid"`)
	a.do("POST", "/api/sales?then=pay_sale", unit, 422)
	has(t, a.do("POST", "/api/sales?then=pay_sale", `{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":7}],"sale_payments":[{"tsp_tnd_fk":2,"tsp_amount":963.43}]}`, 422), "serial numbers")
	last := a.one("/api/sales/4")
	lines := last["sale_lines"].([]any)
	back, _ := json.Marshal(map[string]any{"id": 4, "version": last["tsl_version"], "trt_shf_fk": 2, "trt_tnd_fk": 2, "trt_name": "Faulty", "sale_return_lines": []any{map[string]any{"trl_tsn_fk": lines[0].(map[string]any)["tsn_id"], "trl_quantity": 1, "trl_shelf": 1, "trl_numbers": "GW-20405"}}})
	a.do("POST", "/api/actions/return_sale", string(back), 200)

	// Stock, tax and the ledger still agree with the records.
	a.token = "admin"
	a.placesAgree()
	a.taxAgrees()
	a.statementsAgree()
}

func plainNumber(v any) string { b, _ := json.Marshal(v); return strings.TrimSpace(string(b)) }
