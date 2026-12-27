package erp_test

import (
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// tries posts something that may be refused.
func (a *suite) tries(path, body string) (int, string) {
	r := httptest.NewRequest("POST", "http://localhost"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+a.token)
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func TestReturnsWithoutReceipt(t *testing.T) {
	apart(t)
	days := 0
	a := shop(t, func() time.Time { return clock().AddDate(0, 0, days) })
	a.token = "maya"
	a.do("POST", "/api/actions/open_till", `{"id":1,"version":1,"shf_float":200}`, 200)
	line := func(product int, quantity float64, more string) string {
		return fmt.Sprintf(`{"trl_prd_fk":%d,"trl_quantity":%v%s}`, product, quantity, more)
	}
	back := func(then string, way int, want int, lines string, more ...string) string {
		t.Helper()
		return a.do("POST", "/api/sale_returns"+then, fmt.Sprintf(`{"trt_name":"Wrong size","trt_shf_fk":1,"trt_tnd_fk":%d%s,"sale_return_lines":[%s]}`, way, strings.Join(more, ""), lines), want)
	}
	const give = "?then=post_return"
	before := a.onhand(8)

	// A small one becomes store credit at once, and what can be sold again is
	// in stock again.
	back(give, 101, 200, line(13, 2, `,"trl_shelf":1`))
	one := a.one("/api/sale_returns/1")
	if one["trt_status"] != "Posted" || one["trt_loose"] != 1.0 || one["trt_tsl_fk"] != nil {
		t.Fatal(one)
	}
	amount := one["trt_amount"].(float64)
	if amount <= 0 || amount > 50 {
		t.Fatalf("this product is not a small one: %v", amount)
	}
	a.token = "admin"
	a.amounts("/api/gift_cards/1", map[string]float64{"gfc_balance": amount})
	a.amounts(fmt.Sprintf("/api/movements/%d", a.last("movements", "mov")), map[string]float64{"mov_in": 1, "mov_trt_fk": 1})
	if a.balance(2350) != -amount {
		t.Fatal(a.balance(2350))
	}
	a.token = "maya"

	// Cash, or more than the till allows, waits for the store manager.
	has(t, back(give, 1, 422, line(13, 1, "")), "store manager has to allow")
	has(t, back(give, 101, 422, line(8, 1, "")), "store manager has to allow")
	back("", 1, 200, line(8, 0.1, `,"trl_shelf":0.1`))
	id := a.last("sale_returns", "trt")
	path := fmt.Sprintf("/api/sale_returns/%d", id)
	a.amounts("/api/shifts/1", map[string]float64{"shf_cash_back": 0, "shf_refunds": amount, "shf_loose": amount})
	a.run("post_return", "sale_returns", id, `,"trt_shf_fk":1`, 409)
	a.run("allow_return", "sale_returns", id, "", 403)
	a.token = "priya"
	a.run("allow_return", "sale_returns", id, "", 200)
	a.run("allow_return", "sale_returns", id, "", 409)
	a.token = "maya"
	// Nobody changes it after that.
	more := `{"trt_version":` + plainNumber(a.one(path)["trt_version"]) + `,"trt_name":"More"}`
	a.do("PATCH", path, more, 403)
	a.token = "admin"
	a.do("PATCH", path, more, 422)
	a.token = "maya"
	a.run("post_return", "sale_returns", id, `,"trt_shf_fk":1`, 200)
	a.run("post_return", "sale_returns", id, `,"trt_shf_fk":1`, 409)
	two := a.one(path)
	a.amounts("/api/shifts/1", map[string]float64{"shf_cash_back": two["trt_amount"].(float64), "shf_loose": amount + two["trt_amount"].(float64)})
	if two["trt_usr_allowed_fk"] == nil || two["trt_usr_fk"] == two["trt_usr_allowed_fk"] {
		t.Fatal(two)
	}

	// One that waits books nothing, and can be dropped.
	back("", 1, 200, line(8, 1, `,"trl_shelf":1`))
	id = a.last("sale_returns", "trt")
	a.run("drop_return", "sale_returns", id, "", 200)
	a.run("drop_return", "sale_returns", id, "", 409)

	// Less than the price of today is fine, more is not, and a gift card does
	// not come back this way. The prices of the till count.
	back("", 101, 200, line(8, 1, `,"trl_price":10`))
	has(t, back("", 101, 422, line(8, 1, `,"trl_price":1120.01`)), "no more than the price of today")
	has(t, back("", 101, 422, line(27, 1, "")), "gift card has a page of its own")
	has(t, back("", 101, 422, line(8, 1, `,"trl_shelf":2`)), "No more can go back on the shelf")
	has(t, back(give, 102, 422, line(13, 1, "")), "")
	back(give, 101, 422, "")

	has(t, back("", 101, 422, line(2, 1, "")), "needs a receipt")
	has(t, back(give, 101, 422, line(13, 0, "")), "Enter what comes back")

	// Small ones add up during a session, so that ten of them are no way around
	// the limit. What the store manager allowed does not count.
	a.token = "admin"
	most := a.one("/api/tills/1")["til_back"].(float64)
	a.token = "maya"
	left := 0
	for given := amount; given+amount <= most; given += amount {
		back(give, 101, 200, line(13, 2, ""))
		left++
	}
	has(t, back(give, 101, 422, line(13, 2, "")), "store manager has to allow")
	a.token = "admin"
	a.amounts("/api/shifts/1", map[string]float64{"shf_unasked": amount * float64(1+left)})
	a.token = "maya"
	// Asked for while there was room, and given back when there is none.
	a.token = "sam"
	a.do("POST", "/api/actions/open_till", `{"id":2,"version":1,"shf_float":150}`, 200)
	again := func(then string, want int) string {
		return a.do("POST", "/api/sale_returns"+then, fmt.Sprintf(`{"trt_name":"Wrong size","trt_shf_fk":2,"trt_tnd_fk":101,"sale_return_lines":[%s]}`, line(13, 2, "")), want)
	}
	var early []int
	for range int(most/amount) + 1 {
		again("", 200)
		early = append(early, a.last("sale_returns", "trt"))
	}
	for i, id := range early {
		want := 200
		if float64(i+1)*amount > most {
			want = 409
		}
		a.run("post_return", "sale_returns", id, `,"trt_shf_fk":2`, want)
	}
	a.token = "maya"

	// The browser cannot say that there was a receipt, that somebody allowed
	// it, or that it is done already.
	for _, more := range []string{`,"trt_status":"Posted"`, `,"trt_status":"Allowed"`, `,"trt_loose":0`, `,"trt_tsl_fk":1`, `,"trt_most":5000`, `,"trt_usr_allowed_fk":2`, `,"trt_usr_fk":2`, `,"trt_date":"2026-01-01"`, `,"trt_point":5`} {
		if code, text := a.tries("/api/sale_returns", `{"trt_name":"X","trt_shf_fk":1,"trt_tnd_fk":1`+more+`,"sale_return_lines":[`+line(8, 1, "")+`]}`); code < 400 {
			t.Errorf("%s was accepted: %.300s", more, text)
		}
	}
	for _, more := range []string{`,"trl_most":5000`, `,"trl_percent":0`, `,"trl_tsn_fk":1`, `,"trl_average":1`, `,"trl_rate":50`, `,"trl_stocked":false`} {
		if code, text := a.tries("/api/sale_returns", `{"trt_name":"X","trt_shf_fk":1,"trt_tnd_fk":1,"sale_return_lines":[`+line(8, 1, more)+`]}`); code < 400 {
			t.Errorf("%s was accepted: %.300s", more, text)
		}
	}

	// A receipt still gives back what was paid, also after the price fell.
	a.do("POST", "/api/sales?then=pay_sale", `{"tsl_til_fk":1,"sale_lines":[{"tsn_prd_fk":8,"tsn_quantity":1}],"sale_payments":[{"tsp_tnd_fk":2,"tsp_amount":1212.4}]}`, 200)
	a.token = "admin"
	a.do("PATCH", "/api/products/8", `{"prd_version":`+plainNumber(a.one("/api/products/8")["prd_version"])+`,"prd_price":900}`, 200)
	a.token = "maya"
	sold := a.one("/api/sales/1")
	a.run("return_sale", "sales", 1, `,"trt_shf_fk":1,"trt_tnd_fk":2,"trt_name":"Too small","sale_return_lines":[{"trl_tsn_fk":1,"trl_quantity":1,"trl_shelf":1}]`, 200)
	paid := a.one(fmt.Sprintf("/api/sale_returns/%d", a.last("sale_returns", "trt")))
	if paid["trt_amount"] != sold["tsl_amount"] || paid["trt_loose"] != 0.0 || paid["trt_status"] != "Posted" {
		t.Fatal(paid)
	}
	has(t, back("", 101, 422, line(8, 1, `,"trl_price":1000`)), "no more than the price of today")

	a.token = "admin"
	if got := a.onhand(8) - before; got > 0.1001 || got < 0.0999 {
		t.Fatalf("%v came into stock", got)
	}
	a.placesAgree()
	a.taxAgrees()
	a.statementsAgree()
}
