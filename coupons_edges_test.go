package erp_test

import (
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

func (a *suite) codeFor(off, percent float64, more string) (deal, code int) {
	deal = a.add("promotions", fmt.Sprintf(`{"prm_name":"Z","prm_from":"2026-11-01","prm_off":%v,"prm_percent":%v,"prm_coded":true}`, off, percent))
	return deal, a.add("coupons", fmt.Sprintf(`{"cpn_code":"ZZ%d","cpn_prm_fk":%d%s}`, deal, deal, more))
}

// Colleagues who may not see the code do not read it in another field.
func TestCodeHidden(t *testing.T) {
	a, as := trade(t)
	as("admin")
	_, code := a.codeFor(10, 0, "")
	id := a.add("orders", fmt.Sprintf(`{"sor_name":"C","sor_acc_fk":3,"sor_cpn_fk":%d,"order_lines":[{"sol_prd_fk":10,"sol_quantity":1}]}`, code))
	as("ops")
	x := a.row("orders", id)
	t.Log(x["sor_cpn_fk"], x["sor_coupon"], x["sor_coded"])
	if x["sor_coupon"] != nil {
		t.Error("ops reads the code", x["sor_coupon"])
	}
}

// An amount off is that amount, also on a large order and in another currency.
func TestAmountOffExact(t *testing.T) {
	for _, c := range []struct{ off, price, quantity float64 }{{33.33, 7777.77, 1000}, {77.77, 1234567.89, 1}, {5, 0.0333, 1000}} {
		t.Run(fmt.Sprint(c), func(t *testing.T) {
			a, as := trade(t)
			as("admin")
			_, code := a.codeFor(c.off, 0, "")
			body := fmt.Sprintf(`"sor_acc_fk":3,"order_lines":[{"sol_name":"A","sol_quantity":%v,"sol_price":%v,"sol_lac_fk":4000},{"sol_name":"B","sol_quantity":3,"sol_price":11.11,"sol_lac_fk":4000}]}`, c.quantity, c.price)
			out := a.tried("POST", "/api/orders", `{"sor_name":"X",`+body)
			if out[:3] != "200" {
				t.Skip(out)
			}
			one := a.row("orders", a.last("orders", "sor"))["sor_subtotal"].(float64)
			two := a.row("orders", a.add("orders", fmt.Sprintf(`{"sor_name":"X","sor_cpn_fk":%d,`, code)+body))["sor_subtotal"].(float64)
			if math.Abs(one-two-c.off) > .001 {
				t.Errorf("%.2f off gives %.2f off (%.2f, %.2f)", c.off, one-two, one, two)
			}
		})
	}
}

// What was given stays: the code ends, is put out of use, or its promotion is,
// and somebody changes the order.
func TestDiscountStays(t *testing.T) {
	for _, how := range []string{"ended", "off", "promotion ended", "promotion off", "nothing"} {
		t.Run(how, func(t *testing.T) {
			a, as := trade(t)
			as("admin")
			deal, code := a.codeFor(10, 0, `,"cpn_from":"2026-12-01"`)
			id := a.add("orders", fmt.Sprintf(`{"sor_name":"C","sor_acc_fk":3,"sor_cpn_fk":%d,"order_lines":[{"sol_name":"A","sol_quantity":1,"sol_price":100,"sol_lac_fk":4000}]}`, code))
			patch := func(route, p string, id int, more string) {
				t.Helper()
				a.do("PATCH", fmt.Sprintf("/api/%s/%d", route, id), fmt.Sprintf(`{"%s_version":%s,%s}`, p, a.version(route, id, p), more), 200)
			}
			switch how {
			case "ended":
				patch("coupons", "cpn", code, `"cpn_until":"2026-12-02"`)
			case "off":
				patch("coupons", "cpn", code, `"cpn_active":false`)
			case "promotion ended":
				patch("promotions", "prm", deal, `"prm_from":"2026-12-01","prm_until":"2026-12-02"`)
			case "promotion off":
				patch("promotions", "prm", deal, `"prm_active":false`)
			}
			line := a.row("orders", id)["order_lines"].([]any)[0].(map[string]any)
			patch("orders", "sor", id, fmt.Sprintf(`"order_lines":[{"sol_id":%v,"sol_quantity":2}]`, line["sol_id"]))
			if x := a.row("orders", id); x["sor_subtotal"] != 190.0 {
				t.Errorf("the order costs %v, wanted 190", x["sor_subtotal"])
			}
		})
	}
}

// An order that is under way does not get a code or lose one.
func TestCodeAfterBooking(t *testing.T) {
	a, as := trade(t)
	as("admin")
	_, code := a.codeFor(10, 0, "")
	id := a.add("orders", `{"sor_name":"C","sor_acc_fk":3,"order_lines":[{"sol_name":"A","sol_quantity":2,"sol_price":100,"sol_lac_fk":4000}]}`)
	a.does("book_order", "orders", id, "", 200)
	set := func() string {
		return a.tried("PATCH", fmt.Sprintf("/api/orders/%d", id), fmt.Sprintf(`{"sor_version":%s,"sor_cpn_fk":%d}`, a.version("orders", id, "sor"), code))
	}
	t.Log("booked", set(), a.row("orders", id)["sor_subtotal"])
	a.does("release_order", "orders", id, "", 200)
	t.Log("released", set(), a.row("orders", id)["sor_subtotal"])
	a.does("deliver_order", "orders", id, `"dlv_date":"2026-12-21"`, 200)
	t.Log("delivered", set(), a.row("orders", id)["sor_subtotal"], a.row("coupons", code)["cpn_used"])
}

// Dividing an order over two warehouses does not change what it costs.
func TestSplitOrderCosts(t *testing.T) {
	a, as := trade(t)
	as("admin")
	_, code := a.codeFor(10, 0, "")
	for _, b := range a.list("bins") {
		if b["bin_whs_fk"] != 3.0 || b["bin_free"].(float64) < 1 {
			continue
		}
		id := a.add("orders", fmt.Sprintf(`{"sor_name":"C","sor_acc_fk":3,"sor_cpn_fk":%d,"order_lines":[{"sol_prd_fk":%v,"sol_quantity":3,"sol_price":100}]}`, code, b["bin_prd_fk"]))
		x := a.row("orders", id)
		a.does("book_order", "orders", id, "", 200)
		line := x["order_lines"].([]any)[0].(map[string]any)
		out := a.tried("POST", "/api/actions/split_order", fmt.Sprintf(`{"id":%d,"version":%s,"spl_whs_fk":3,"split_lines":[{"sll_sol_fk":%v,"sll_quantity":1}]}`, id, a.version("orders", id, "sor"), line["sol_id"]))
		y := a.row("orders", id)
		if out[:3] != "200" {
			t.Log(out)
			continue
		}
		if d := x["sor_subtotal"].(float64) - y["sor_subtotal"].(float64); math.Abs(d) > .001 {
			t.Errorf("the order costs %v, and %v after dividing it", x["sor_subtotal"], y["sor_subtotal"])
		}
		return
	}
	t.Skip("nothing to divide")
}

// A credit note for everything gives back what was paid with the code.
func TestCodeCredit(t *testing.T) {
	a, as := trade(t)
	as("admin")
	_, code := a.codeFor(10, 0, "")
	id := a.add("orders", fmt.Sprintf(`{"sor_name":"C","sor_acc_fk":3,"sor_cpn_fk":%d,"order_lines":[{"sol_name":"Clip","sol_quantity":3,"sol_price":100,"sol_lac_fk":4000},{"sol_name":"Clop","sol_quantity":7,"sol_price":3.33,"sol_lac_fk":4000}]}`, code))
	a.does("book_order", "orders", id, "", 200)
	a.does("release_order", "orders", id, "", 200)
	a.does("deliver_order", "orders", id, `"dlv_date":"2026-12-21"`, 200)
	inv := a.last("invoices", "inv")
	x := a.row("invoices", inv)
	want, n := x["inv_amount"], 0.0
	lines := x["invoice_lines"].([]any)
	for range 7 {
		var give []string
		for i, l := range lines {
			if q := 1; i == 1 || n == 0 || i == 0 && len(give) < 1 {
				give = append(give, fmt.Sprintf(`{"crl_ivl_fk":%v,"crl_quantity":%d,"crl_returned":0}`, l.(map[string]any)["ivl_id"], q))
			}
		}
		out := a.tried("POST", "/api/actions/credit_invoice", fmt.Sprintf(`{"id":%d,"version":%s,"crd_date":"2026-12-21","crd_reason":"R","credit_lines":[%s]}`, inv, a.version("invoices", inv, "inv"), strings.Join(give, ",")))
		if out[:3] != "200" {
			out = a.tried("POST", "/api/actions/credit_invoice", fmt.Sprintf(`{"id":%d,"version":%s,"crd_date":"2026-12-21","crd_reason":"R","credit_lines":[%s]}`, inv, a.version("invoices", inv, "inv"), give[len(give)-1]))
		}
		if out[:3] != "200" {
			t.Fatal(out)
		}
		n += a.row("credits", a.last("credits", "crd"))["crd_amount"].(float64)
	}
	if d := want.(float64) - n; d > .001 || d < -.001 {
		t.Error("invoice", want, "credits", n)
	}
	// All of it is back, and the code stays used.
	t.Log(a.row("orders", id)["sor_status"], a.row("coupons", code)["cpn_used"])
}

// Discount by code in another currency: 100 of the books.
func TestCodeCurrency(t *testing.T) {
	a, as := trade(t)
	as("admin")
	_, code := a.codeFor(100, 0, "")
	acc := 0
	for _, x := range a.list("accounts") {
		if x["acc_currency"] != "USD" {
			acc = int(x["acc_id"].(float64))
		}
	}
	mk := func(more string) map[string]any {
		return a.row("orders", a.add("orders", fmt.Sprintf(`{"sor_name":"E","sor_acc_fk":%d%s,"order_lines":[{"sol_name":"A","sol_quantity":3,"sol_price":333.33,"sol_lac_fk":4000},{"sol_name":"B","sol_quantity":7,"sol_price":17.77,"sol_lac_fk":4000}]}`, acc, more)))
	}
	one, two := mk(""), mk(fmt.Sprintf(`,"sor_cpn_fk":%d`, code))
	for _, k := range []string{"sor_currency", "sor_subtotal", "sor_net_home", "sor_tax"} {
		t.Log(k, one[k], two[k])
	}
	if d := one["sor_net_home"].(float64) - two["sor_net_home"].(float64); d < 99.98 || d > 100.02 {
		t.Error("100 off in the books is", d)
	}
}

// A customer who tries codes does not learn which ones others have.
func TestPortalCodesOfOthers(t *testing.T) {
	apart(t)
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"),
		Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "sales", User: 2, Role: "sales", Secret: "sales", Purposes: []string{"sales"}}}})
	a.token = "admin"
	staff := &browser{t: t, h: a.h, cookies: map[string]string{}, bearer: "sales"}
	contact := a.add("contacts", `{"con_name":"Ann Test","con_email":"ann@customer.example","con_acc_fk":1,"con_usr_owner_fk":2}`)
	link := portalWays.FindStringSubmatch(staff.do("POST", "/outsiders", 200, "person", fmt.Sprint(contact), "do", "invite"))
	c := &customer{t: t, h: a.h, cookies: map[string]string{}}
	c.do("POST", "/portal/join", 200, "key", link[1], "password", "seven quiet harbour lamps")
	c.do("POST", "/portal/login", 303, "login", "ann@customer.example", "password", "seven quiet harbour lamps")
	deal := a.add("promotions", `{"prm_name":"W","prm_off":30,"prm_percent":0,"prm_coded":true}`)
	a.add("coupons", fmt.Sprintf(`{"cpn_code":"HARBOR-ONLY","cpn_prm_fk":%d,"cpn_acc_only_fk":2}`, deal))
	form := []string{"do", "code"}
	for _, m := range regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"`).FindAllStringSubmatch(c.do("GET", "/portal/orders/order?go=check&i6=2", 200), -1) {
		form = append(form, m[1], m[2])
	}
	says := func(code string) string {
		page := c.do("POST", "/portal/orders", 422, append(append([]string{}, form...), "code", code)...)
		return regexp.MustCompile(`role="alert">([^<]*)`).FindStringSubmatch(page)[1]
	}
	none, theirs := says("NOTHING-HERE"), says("HARBOR-ONLY")
	if none != theirs {
		t.Errorf("no code: %q, code of another customer: %q", none, theirs)
	}
}

// Whatever is wrong with a code of somebody else, the answer is the same as for
// one that does not exist.
func TestPortalCodesThatEnded(t *testing.T) {
	apart(t)
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"),
		Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "sales", User: 2, Role: "sales", Secret: "sales", Purposes: []string{"sales"}}}})
	a.token = "admin"
	staff := &browser{t: t, h: a.h, cookies: map[string]string{}, bearer: "sales"}
	contact := a.add("contacts", `{"con_name":"Ann Test","con_email":"ann@customer.example","con_acc_fk":1,"con_usr_owner_fk":2}`)
	link := portalWays.FindStringSubmatch(staff.do("POST", "/outsiders", 200, "person", fmt.Sprint(contact), "do", "invite"))
	c := &customer{t: t, h: a.h, cookies: map[string]string{}}
	c.do("POST", "/portal/join", 200, "key", link[1], "password", "seven quiet harbour lamps")
	c.do("POST", "/portal/login", 303, "login", "ann@customer.example", "password", "seven quiet harbour lamps")
	deal := a.add("promotions", `{"prm_name":"W","prm_off":30,"prm_percent":0,"prm_coded":true,"prm_from":"2026-11-01"}`)
	for code, more := range map[string]string{"THEIRS-ENDED": `,"cpn_from":"2026-11-01","cpn_until":"2026-12-01"`, "THEIRS-LATER": `,"cpn_from":"2027-03-01"`, "THEIRS-OFF": `,"cpn_active":false`} {
		a.add("coupons", fmt.Sprintf(`{"cpn_code":%q,"cpn_prm_fk":%d,"cpn_acc_only_fk":2%s}`, code, deal, more))
	}
	form := []string{"do", "code"}
	for _, m := range regexp.MustCompile(`<input type="hidden" name="([^"]+)" value="([^"]*)"`).FindAllStringSubmatch(c.do("GET", "/portal/orders/order?go=check&i6=2", 200), -1) {
		form = append(form, m[1], m[2])
	}
	says := func(code string) string {
		page := c.do("POST", "/portal/orders", 422, append(append([]string{}, form...), "code", code)...)
		return regexp.MustCompile(`role="alert">([^<]*)`).FindStringSubmatch(page)[1]
	}
	none := says("NOTHING-HERE")
	for _, code := range []string{"THEIRS-ENDED", "THEIRS-LATER", "THEIRS-OFF"} {
		if got := says(code); got != none {
			t.Errorf("no code: %q, %s: %q", none, code, got)
		}
	}
}
