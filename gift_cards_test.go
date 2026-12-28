package erp_test

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

func TestGiftCards(t *testing.T) {
	apart(t)
	var months atomic.Int64
	a := shop(t, func() time.Time { return clock().AddDate(0, int(months.Load()), 0) })
	a.token = "maya"
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":200}`, 200)
	sell := func(lines, payments string, want int) string {
		t.Helper()
		return a.do("POST", "/api/sales", `{"tsl_til_fk":1,"sale_lines":[`+lines+`],"sale_payments":[`+payments+`]}`, want)
	}
	pay := func(id, shift int) {
		t.Helper()
		a.run("pay_sale", "sales", id, fmt.Sprintf(`,"tsl_shf_fk":%d`, shift), 200)
	}
	// A card has an amount, a number of its own, and nothing else does.
	has(t, sell(`{"tsn_prd_fk":27,"tsn_quantity":1}`, ``, 422), "Enter what the gift card is worth")
	has(t, sell(`{"tsn_prd_fk":27,"tsn_quantity":2,"tsn_worth":50}`, ``, 422), "one by one")
	has(t, sell(`{"tsn_prd_fk":3,"tsn_quantity":1,"tsn_worth":50}`, ``, 422), "Only a gift card")

	// An hour of work with two cards, one of them printed in advance. Neither
	// the discount nor tax touches the cards, and they are no income yet.
	income := a.balance(4200)
	sell(`{"tsn_prd_fk":3,"tsn_quantity":1,"tsn_percent":10},{"tsn_prd_fk":27,"tsn_quantity":1,"tsn_worth":50},{"tsn_prd_fk":27,"tsn_quantity":1,"tsn_worth":25,"tsn_card":"gift-0001"}`, `{"tsp_tnd_fk":1,"tsp_amount":260}`, 200)
	pay(1, 1)
	a.amounts("/api/sales/1", map[string]float64{"tsl_subtotal": 180, "tsl_saved": 20, "tsl_tax": 0, "tsl_gifts": 75, "tsl_amount": 255, "tsl_change": 5, "tsl_left": 1})
	if a.balance(2350) != -75 || a.balance(4200)-income != -180 {
		t.Fatal(a.balance(2350), a.balance(4200)-income)
	}
	a.amounts("/api/gift_cards/1", map[string]float64{"gfc_first": 50, "gfc_balance": 50, "gfc_tsl_fk": 1, "gfc_months": 24})
	a.amounts("/api/gift_cards/2", map[string]float64{"gfc_balance": 25})
	first := a.one("/api/gift_cards/1")["gfc_name"].(string)
	if len(first) != 12 || a.one("/api/gift_cards/2")["gfc_name"] != "GIFT0001" {
		t.Fatal(first)
	}
	a.amounts("/api/shifts/1", map[string]float64{"shf_sold": 255, "shf_net": 180, "shf_gifts": 75, "shf_expected": 455})

	// Another cashier takes the card by its number, without seeing the cards.
	a.token = "sam"
	a.do("POST", "/api/actions/open_till", `{"id":2,"version":1,"shf_float":150}`, 200)
	without(t, a.get("/api/gift_cards"), first, "GIFT0001")
	card := func(number string, amount float64) string {
		return fmt.Sprintf(`{"tsp_tnd_fk":101,"tsp_card":%q,"tsp_amount":%v}`, number, amount)
	}
	other := func(payments string, want int) string {
		t.Helper()
		return a.do("POST", "/api/sales", `{"tsl_til_fk":2,"sale_lines":[{"tsn_prd_fk":3,"tsn_quantity":1}],"sale_payments":[`+payments+`]}`, want)
	}
	has(t, other(card("NOTHING", 10), 422), "Scan or type the number of a gift card")
	has(t, other(`{"tsp_tnd_fk":101,"tsp_amount":10}`, 422), "Scan or type the number of a gift card")
	has(t, other(card(first, 51), 422), "less than that on this gift card")
	other(card(first[:4]+" "+first[4:], 40)+`,`+card("gift 0001", 25)+`,{"tsp_tnd_fk":1,"tsp_amount":135}`, 200)
	// The same card pays elsewhere before this sale is finished.
	other(card(first, 20)+`,{"tsp_tnd_fk":1,"tsp_amount":180}`, 200)
	pay(2, 2)
	// Whoever knows a number can pay with it, so a cashier types it and never
	// reads it back, not even by looking for it.
	for path, status := range map[string]int{"/api/sales/2": 200, "/api/sales": 200, "/api/sale_payments": 200, "/api/sale_lines": 200, "/api/sale_payments?tsp_card=" + first: 200, "/sales/2": 200, "/print/sales/2": 200, "/print/sales/1": 200, "/search?q=" + first[:6]: 200} {
		without(t, a.do("GET", path, "", status), first, "GIFT0001", `"tsp_card"`)
	}
	has(t, a.run("pay_sale", "sales", 3, `,"tsl_shf_fk":2`, 422), "less than that on this gift card")
	a.amounts("/api/shifts/2", map[string]float64{"shf_sold": 200, "shf_cash": 135, "shf_other": 65})
	if a.balance(2350) != -10 {
		t.Fatal(a.balance(2350))
	}

	// Goods come back onto the card they were paid with, and onto a new one.
	a.run("return_sale", "sales", 2, `,"trt_shf_fk":2,"trt_tnd_fk":101,"trt_card":"GIFT-0001","trt_name":"Too late","sale_return_lines":[{"trl_tsn_fk":4,"trl_quantity":0.5,"trl_shelf":0.5}]`, 200)
	a.run("return_sale", "sales", 2, `,"trt_shf_fk":2,"trt_tnd_fk":101,"trt_name":"Never came","sale_return_lines":[{"trl_tsn_fk":4,"trl_quantity":0.25,"trl_shelf":0.25}]`, 200)
	a.token = "priya"
	a.amounts("/api/gift_cards/2", map[string]float64{"gfc_balance": 100, "gfc_added": 100, "gfc_used": 25})
	a.amounts("/api/gift_cards/3", map[string]float64{"gfc_balance": 50, "gfc_trt_fk": 2})
	if a.balance(2350) != -160 {
		t.Fatal(a.balance(2350))
	}

	// A lost card is blocked, then gets a new number. A sale that was parked
	// with the old one no longer pays with it.
	a.token = "maya"
	sell(`{"tsn_prd_fk":3,"tsn_quantity":0.05}`, card(first, 10), 200)
	sell(`{"tsn_prd_fk":27,"tsn_quantity":1,"tsn_worth":10,"tsn_card":"`+first+`"}`, `{"tsp_tnd_fk":1,"tsp_amount":10}`, 200)
	a.token = "priya"
	a.run("block_gift_card", "gift_cards", 1, `,"gfc_note":"Lost"`, 200)
	a.token = "maya"
	has(t, sell(`{"tsn_prd_fk":3,"tsn_quantity":1}`, card(first, 5), 422), "unknown or blocked")
	has(t, a.run("pay_sale", "sales", 4, `,"tsl_shf_fk":1`, 422), "unknown or blocked")
	has(t, a.run("pay_sale", "sales", 5, `,"tsl_shf_fk":1`, 422), "blocked or past its date")
	has(t, sell(`{"tsn_prd_fk":27,"tsn_quantity":1,"tsn_worth":10,"tsn_card":"`+first+`"}`, ``, 422), "blocked or past its date")
	a.token = "priya"
	a.run("renumber_gift_card", "gift_cards", 1, "", 200)
	second := a.one("/api/gift_cards/1")["gfc_name"].(string)
	a.token = "maya"
	sell(`{"tsn_prd_fk":3,"tsn_quantity":1}`, card(first, 5), 422)
	has(t, a.run("pay_sale", "sales", 4, `,"tsl_shf_fk":1`, 422), "unknown or blocked")
	// The new number is for the customer, and not for who sold the card.
	without(t, a.get("/api/gift_cards"), first, second)
	a.do("GET", "/api/gift_cards/1", "", 404)
	// More goes on a card that is in use.
	sell(`{"tsn_prd_fk":27,"tsn_quantity":1,"tsn_worth":15,"tsn_card":"`+second+`"}`, `{"tsp_tnd_fk":2,"tsp_amount":15}`, 200)
	pay(6, 1)
	a.token = "priya"
	a.amounts("/api/gift_cards/1", map[string]float64{"gfc_first": 50, "gfc_added": 15, "gfc_used": 40, "gfc_balance": 25})

	// The rest of one is paid out, and what expired becomes income.
	a.run("cash_gift_card", "gift_cards", 1, `,"csh_shf_fk":2`, 200)
	a.amounts("/api/gift_cards/1", map[string]float64{"gfc_balance": 0})
	a.amounts("/api/shifts/2", map[string]float64{"shf_taken": 25})
	a.token = "noah"
	a.run("take_gift_card", "gift_cards", 2, "", 409)
	a.token = "admin"
	cards := 0.0
	var all []map[string]any
	a.read("/api/gift_cards", &all)
	for _, x := range all {
		cards += x["gfc_balance"].(float64)
	}
	if a.balance(2350) != -cards || cards != 150 {
		t.Fatal(a.balance(2350), cards)
	}

	// Two years later the sold card is past its date. The one that was given
	// for a return has none.
	months.Store(25)
	a.token = "sam"
	has(t, other(card("GIFT0001", 10), 422), "past its date")
	has(t, a.do("POST", "/api/sales", `{"tsl_til_fk":2,"sale_lines":[{"tsn_prd_fk":27,"tsn_quantity":1,"tsn_worth":10,"tsn_card":"GIFT0001"}]}`, 422), "past its date")
	has(t, a.run("return_sale", "sales", 2, `,"trt_shf_fk":2,"trt_tnd_fk":101,"trt_card":"GIFT-0001","trt_name":"Late","sale_return_lines":[{"trl_tsn_fk":4,"trl_quantity":0.1,"trl_shelf":0.1}]`, 422), "past its date")
	other(card(a.asAdmin("/api/gift_cards/3")["gfc_name"].(string), 10)+`,{"tsp_tnd_fk":1,"tsp_amount":190}`, 200)
	a.token = "priya"
	a.run("take_gift_card", "gift_cards", 2, "", 403)
	a.token = "noah"
	a.run("take_gift_card", "gift_cards", 2, "", 200)
	a.run("take_gift_card", "gift_cards", 2, "", 409)
	a.run("take_gift_card", "gift_cards", 3, "", 409)
	a.token = "admin"
	if a.balance(2350) != -50 || a.balance(4300) != -100 {
		t.Fatal(a.balance(2350), a.balance(4300))
	}
	a.placesAgree()
	a.taxAgrees()
	a.statementsAgree()
}

// Who sold a card reads its number for the receipt, until the session closes.
func TestGiftCardNumbersAfterTheDay(t *testing.T) {
	apart(t)
	a := shop(t)
	a.token = "maya"
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":200}`, 200)
	a.do("POST", "/api/sales?then=pay_sale", `{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":27,"tsn_quantity":1,"tsn_worth":50}],"sale_payments":[{"tsp_tnd_fk":1,"tsp_amount":50}]}`, 200)
	number := a.one("/api/gift_cards/1")["gfc_name"].(string)
	has(t, a.get("/print/sales/1"), number)
	a.do("POST", "/api/actions/close_shift", `{"id":1,"version":`+plainNumber(a.one("/api/shifts/1")["shf_version"])+`,"shf_counted":250,"shf_left":200}`, 200)
	a.do("GET", "/api/gift_cards/1", "", 404)
	for _, path := range []string{"/print/sales/1", "/sales/1", "/api/gift_cards", "/api/gift_moves"} {
		without(t, a.get(path), number)
	}
}

// asAdmin reads a record as somebody who sees everything.
func (a *suite) asAdmin(path string) map[string]any {
	a.t.Helper()
	was := a.token
	a.token = "admin"
	x := a.one(path)
	a.token = was
	return x
}
