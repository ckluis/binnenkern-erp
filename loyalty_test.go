package erp_test

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func TestLoyalty(t *testing.T) {
	apart(t)
	var months atomic.Int64
	a := shop(t, func() time.Time { return clock().AddDate(0, int(months.Load()), 0) })
	a.token = "maya"
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":200}`, 200)
	n := 0
	sell := func(customer, lines, payments string, want int) string {
		t.Helper()
		if customer != "" {
			customer = `"tsl_acc_fk":` + customer + `,`
		}
		text := a.do("POST", "/api/sales?then=pay_sale", `{`+customer+`"tsl_til_fk":1,"sale_lines":[`+lines+`],"sale_payments":[`+payments+`]}`, want)
		if want == 200 {
			n++
		}
		return text
	}
	cash := func(amount float64) string { return fmt.Sprintf(`{"tsp_tnd_fk":1,"tsp_amount":%v}`, amount) }
	points := func(amount float64) string { return fmt.Sprintf(`{"tsp_tnd_fk":102,"tsp_amount":%v}`, amount) }
	hour := `{"tsn_prd_fk":3,"tsn_quantity":1}`

	// Nobody collects before joining, and only a customer with a card pays with
	// points.
	sell("3", hour, cash(200), 200)
	a.amounts("/api/sales/1", map[string]float64{"tsl_points": 0})
	has(t, sell("3", hour, points(200), 422), "Choose a customer with a loyalty card")
	a.run("join_loyalty", "accounts", 3, `,"lyc_lyp_fk":1`, 200)
	a.run("join_loyalty", "accounts", 3, `,"lyc_lyp_fk":1`, 422)
	a.run("join_loyalty", "accounts", 6, `,"lyc_lyp_fk":1,"lyc_name":"club 0002"`, 200)
	has(t, a.get("/api/codes?code=club-0002"), `"ofRoute":"accounts"`, `"of":6`)

	// A tablet with tax and a gift card: points for the tablet before tax.
	sell("3", `{"tsn_prd_fk":8,"tsn_quantity":1,"tsn_percent":0.5},{"tsn_prd_fk":27,"tsn_quantity":1,"tsn_worth":50}`, `{"tsp_tnd_fk":2,"tsp_amount":1256.34}`, 200)
	a.amounts("/api/sales/2", map[string]float64{"tsl_subtotal": 1114.4, "tsl_points": 1114, "tsl_had": 0})
	a.amounts("/api/loyalty_cards/1", map[string]float64{"lyc_points": 1114, "lyc_worth": 11.14})
	if a.balance(2360) != -11.14 || a.balance(4600) != 11.14 {
		t.Fatal(a.balance(2360), a.balance(4600))
	}
	// What is paid with points earns nothing.
	has(t, sell("3", hour, points(11.15)+`,`+cash(188.85), 422), "fewer points")
	sell("3", hour, points(10)+`,`+cash(190), 200)
	a.amounts("/api/sales/3", map[string]float64{"tsl_used": 1000, "tsl_points": 190, "tsl_had": 1114, "tsl_points_left": 114, "tsl_due": 0})
	a.amounts("/api/loyalty_cards/1", map[string]float64{"lyc_points": 304})
	a.amounts("/api/shifts/1", map[string]float64{"shf_cash": 390, "shf_other": 1266.34})
	// The scheme asks for 100 points before anybody uses them.
	sell("6", `{"tsn_prd_fk":3,"tsn_quantity":0.25}`, cash(50), 200)
	has(t, sell("6", hour, points(0.2)+`,`+cash(199.8), 422), "needs more points")

	// The tablet comes back, first with what it earned, and the rest later as
	// points. The card keeps what other purchases earned.
	a.run("return_sale", "sales", 3, `,"trt_shf_fk":1,"trt_tnd_fk":102,"trt_name":"Too late","sale_return_lines":[{"trl_tsn_fk":4,"trl_quantity":0.5,"trl_shelf":0.5}]`, 200)
	a.amounts("/api/sale_returns/1", map[string]float64{"trt_given": 10000, "trt_points": 95})
	a.run("return_sale", "sales", 3, `,"trt_shf_fk":1,"trt_tnd_fk":1,"trt_name":"Too late","sale_return_lines":[{"trl_tsn_fk":4,"trl_quantity":0.5,"trl_shelf":0.5}]`, 200)
	a.amounts("/api/sale_returns/2", map[string]float64{"trt_given": 0, "trt_points": 95, "trt_cash": 100})
	a.amounts("/api/loyalty_cards/1", map[string]float64{"lyc_points": 304 + 10000 - 190})
	has(t, a.run("return_sale", "sales", 1, `,"trt_shf_fk":1,"trt_tnd_fk":102,"trt_name":"No card","sale_return_lines":[{"trl_tsn_fk":1,"trl_quantity":1,"trl_shelf":1}]`, 422), "no loyalty card")

	a.token = "priya"
	a.run("give_points", "loyalty_cards", 2, `,"lym_in":0.5,"lym_note":"Sorry"`, 422)
	a.run("give_points", "loyalty_cards", 2, `,"lym_in":60,"lym_note":"Sorry"`, 200)
	a.run("stop_loyalty", "loyalty_cards", 2, "", 200)
	a.amounts("/api/loyalty_cards/2", map[string]float64{"lyc_points": 0})
	a.token = "maya"
	sell("6", hour, cash(200), 200)
	a.amounts("/api/sales/5", map[string]float64{"tsl_points": 0})

	// A sale that waited while somebody joined earns points after all. One that
	// waited while the card was stopped neither uses points nor earns any.
	park := func(customer int, payments string) int {
		t.Helper()
		a.do("POST", "/api/sales", fmt.Sprintf(`{"tsl_acc_fk":%d,"tsl_til_fk":1,"sale_lines":[%s],"sale_payments":[%s]}`, customer, hour, payments), 200)
		return a.last("sales", "tsl")
	}
	joins := park(7, cash(200))
	a.run("join_loyalty", "accounts", 7, `,"lyc_lyp_fk":1`, 200)
	a.run("pay_sale", "sales", joins, `,"tsl_shf_fk":1`, 200)
	a.amounts("/api/loyalty_cards/3", map[string]float64{"lyc_points": 200})
	uses, earns := park(7, points(1)+`,`+cash(199)), park(7, cash(200))
	a.token = "priya"
	a.run("stop_loyalty", "loyalty_cards", 3, "", 200)
	a.token = "maya"
	has(t, a.run("pay_sale", "sales", uses, `,"tsl_shf_fk":1`, 422), "")
	a.run("pay_sale", "sales", earns, `,"tsl_shf_fk":1`, 200)
	has(t, a.run("return_sale", "sales", joins, `,"trt_shf_fk":1,"trt_tnd_fk":102,"trt_name":"Late","sale_return_lines":[{"trl_tsn_fk":`+plainNumber(float64(a.lineOf(joins)))+`,"trl_quantity":1,"trl_shelf":1}]`, 422), "no loyalty card that is in use")
	a.token = "admin"
	a.amounts("/api/loyalty_cards/3", map[string]float64{"lyc_points": 0})
	a.token = "maya"

	// Points are a debt, so the ledger agrees with the cards, also when a
	// change of the scheme counts for who joins later.
	a.token = "priya"
	a.do("PATCH", "/api/loyalty_programs/1", `{"lyp_version":`+plainNumber(a.one("/api/loyalty_programs/1")["lyp_version"])+`,"lyp_point":0.05,"lyp_earn":2}`, 200)
	a.token = "maya"
	sell("3", hour, cash(200), 200)
	a.amounts("/api/loyalty_cards/1", map[string]float64{"lyc_points": 304 + 10000 - 190 + 400, "lyc_worth": 105.14})
	a.token = "admin"
	if a.balance(2360) != -105.14 {
		t.Fatal(a.balance(2360))
	}

	// A year and eleven months later the points are there. After two years
	// without a purchase scheduled work takes them.
	until := a.one("/api/loyalty_cards/1")["lyc_until"]
	if until != clock().AddDate(0, 24, 0).Format(time.DateOnly) {
		t.Fatal(until)
	}
	months.Store(25)
	// They do not pay any more, also when that work has not run yet.
	a.token = "maya"
	has(t, sell("3", hour, points(1)+`,`+cash(199), 422), "fewer points")
	a.token = "noah"
	a.run("expire_points", "loyalty_cards", 1, "", 200)
	a.token = "admin"
	a.amounts("/api/loyalty_cards/1", map[string]float64{"lyc_points": 0})
	if a.balance(2360) != 0 {
		t.Fatal(a.balance(2360))
	}
	a.placesAgree()
	a.taxAgrees()
	a.statementsAgree()
}

// lineOf is the first line of a sale.
func (a *suite) lineOf(sale int) int {
	a.t.Helper()
	was := a.token
	a.token = "admin"
	defer func() { a.token = was }()
	var all []map[string]any
	a.read("/api/sale_lines", &all)
	for _, x := range all {
		if x["tsn_tsl_fk"] == float64(sale) {
			return int(x["tsn_id"].(float64))
		}
	}
	a.t.Fatal("no lines")
	return 0
}

// Two customers who turn out to be one keep the points of both on one card.
func TestLoyaltyOfOneCustomerTwice(t *testing.T) {
	apart(t)
	a := shop(t)
	a.token = "admin"
	made := func(name string) int {
		a.do("POST", "/api/accounts", fmt.Sprintf(`{"acc_name":%q,"acc_usr_owner_fk":1}`, name), 200)
		return a.last("accounts", "acc")
	}
	one, two := made("Corner Bakery"), made("Corner Bakery Ltd")
	for i, id := range []int{one, two} {
		a.run("join_loyalty", "accounts", id, `,"lyc_lyp_fk":1`, 200)
		a.run("give_points", "loyalty_cards", i+1, fmt.Sprintf(`,"lym_in":%d,"lym_note":"Welcome"`, 100*(i+1)), 200)
	}
	owed := a.balance(2360)
	merge := func(status int) string {
		return a.do("POST", "/api/merges/accounts", fmt.Sprintf(`{"keep":%d,"other":%d,"keep_version":%s,"other_version":%s}`, one, two, a.version("accounts", one, "acc"), a.version("accounts", two, "acc")), status)
	}
	a.run("stop_loyalty", "loyalty_cards", 1, "", 200)
	has(t, merge(422), "status differs")
	a.run("start_loyalty", "loyalty_cards", 1, "", 200)
	has(t, a.get(fmt.Sprintf("/merge?resource=accounts&keep=%d&other=%d", one, two)), "loyalty card", "You cannot take this back")
	merge(200)
	a.amounts("/api/loyalty_cards/1", map[string]float64{"lyc_points": 200, "lyc_acc_fk": float64(one)})
	a.do("GET", "/api/loyalty_cards/2", "", 302)
	if owed != -3 || a.balance(2360) != -2 {
		t.Fatal(owed, a.balance(2360))
	}
	has(t, a.do("POST", "/api/merges/accounts", fmt.Sprintf(`{"undo":%d,"keep_version":%s}`, two, a.version("accounts", one, "acc")), 422), "their loyalty cards became one as well")
	a.do("PATCH", "/api/users/1", fmt.Sprintf(`{"usr_version":%s,"usr_language":"nl-NL"}`, a.version("users", 1, "usr")), 200)
	has(t, a.get(fmt.Sprintf("/merge?resource=accounts&undo=%d", two)), "Hun klantenkaarten zijn ook één geworden")
	a.statementsAgree()
}
