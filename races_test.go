package erp_test

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Three servers save in one database. Many people want the same thing at the
// same moment, and only as many get it as there is.
func TestRacesOnThreeServers(t *testing.T) {
	address := os.Getenv("BK_COMMERCE_DB")
	if address == "" {
		t.Skip("needs PostgreSQL")
	}
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: demo(t), DatabaseURL: address, InitDatabase: true, Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "other", User: 2, Role: "admin", Secret: "other"}}}
	x, e := prepared(t, o)
	if e != nil {
		t.Fatal(e)
	}
	x.Close()
	o.InitDatabase = false
	var servers []*suite
	for range 3 {
		a := open(t, o)
		a.token = "admin"
		servers = append(servers, a)
	}
	a := servers[0]
	send := func(i int, token, method, path, body string) (int, string) {
		r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Accept", "application/json")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		servers[i%len(servers)].h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	// race lets everybody go at once, and counts the answers.
	race := func(name string, people int, do func(i int) (int, string)) map[int]int {
		t.Helper()
		var lock sync.Mutex
		answers := map[int]int{}
		var all sync.WaitGroup
		start := make(chan struct{})
		for i := range people {
			all.Go(func() {
				<-start
				code, body := do(i)
				lock.Lock()
				defer lock.Unlock()
				answers[code]++
				if code >= 500 {
					t.Errorf("%s: %d %.600s", name, code, body)
				}
			})
		}
		close(start)
		all.Wait()
		t.Log(name, answers)
		return answers
	}
	wants := func(name string, got map[int]int, saved int) {
		t.Helper()
		if got[200] != saved {
			t.Errorf("%s: %d were saved instead of %d", name, got[200], saved)
		}
	}
	id := func(body, key string) int {
		var x map[string]any
		json.Unmarshal([]byte(body), &x)
		n, _ := x[key].(float64)
		return int(n)
	}

	// Everybody gets a number of their own, without a gap.
	const people = 36
	before := len(a.list("orders"))
	orders := make([]int, people)
	wants("new orders", race("new orders", people, func(i int) (int, string) {
		code, body := send(i, "admin", "POST", "/api/orders", fmt.Sprintf(`{"sor_name":"Race %d","sor_acc_fk":%d,"order_lines":[{"sol_prd_fk":8,"sol_quantity":1}]}`, i, 1+i%4))
		orders[i] = id(body, "sor_id")
		return code, body
	}), people)
	sorted := slices.Sorted(slices.Values(orders))
	for i, n := range sorted {
		if n != sorted[0]+i {
			t.Fatalf("the numbers are %v", sorted)
		}
	}
	if n := len(a.list("orders")); n != before+people {
		t.Fatalf("there are %d orders instead of %d", n, before+people)
	}

	// One code belongs to one product.
	wants("the same code", race("the same code", 18, func(i int) (int, string) {
		return send(i, "admin", "POST", "/api/products", fmt.Sprintf(`{"prd_name":"Lamp %d","prd_code":"LAMP-1","prd_price":10}`, i))
	}), 1)

	// Five tablets are in stock, and everybody delivers one.
	for _, step := range []string{"book_order", "release_order"} {
		wants(step, race(step, people, func(i int) (int, string) {
			return send(i, "admin", "POST", "/api/actions/"+step, fmt.Sprintf(`{"id":%d,"version":%d}`, orders[i], map[string]int{"book_order": 1, "release_order": 2}[step]))
		}), people)
	}
	left := int(a.entry("products", "8")["prd_onhand"].(float64))
	version := make([]string, people)
	for i, n := range orders {
		version[i] = a.version("orders", n, "sor")
	}
	wants("the last in stock", race("the last in stock", people, func(i int) (int, string) {
		return send(i, "admin", "POST", "/api/actions/deliver_order", fmt.Sprintf(`{"id":%d,"version":%s,"dlv_date":"2026-12-22"}`, orders[i], version[i]))
	}), left)
	if n := a.entry("products", "8")["prd_onhand"]; n != 0.0 {
		t.Errorf("%v are left", n)
	}
	a.placesAgree()

	// An invoice is paid once, however many people enter the payment.
	var open map[string]any
	for _, x := range a.list("invoices") {
		if x["inv_status"] == "Open" && x["inv_balance"].(float64) > 20 {
			open = x
		}
	}
	pay := func(i int, amount float64, version any) (int, string) {
		return send(i, "admin", "POST", "/api/actions/collect_invoice", fmt.Sprintf(`{"id":%v,"version":%v,"pay_amount":%.2f,"pay_date":"2026-12-22","pay_reference":"BANK-%d"}`, open["inv_id"], version, amount, i))
	}
	owed := open["inv_balance"].(float64)
	part := math.Floor(owed*100/4) / 100
	wants("one version of an invoice", race("one version of an invoice", people, func(i int) (int, string) { return pay(i, part, open["inv_version"]) }), 1)
	// Whoever is too late looks again and tries once more.
	race("the rest of an invoice", people, func(i int) (code int, body string) {
		for range 200 {
			_, now := send(i, "admin", "GET", fmt.Sprintf("/api/invoices/%v", open["inv_id"]), "")
			if code, body = pay(1000+i, part, id(now, "inv_version")); code != 409 {
				return
			}
		}
		return
	})
	left4 := a.entry("invoices", fmt.Sprint(open["inv_id"]))["inv_balance"].(float64)
	if left4 < 0 || left4 >= part {
		t.Errorf("%.2f of %.2f is still open after payments of %.2f", left4, owed, part)
	}
	a.receivablesAgree()

	// A budget has $720, and refuses what goes over it.
	_, department := send(0, "admin", "POST", "/api/departments", `{"dep_name":"Legal"}`)
	if code, body := send(0, "admin", "POST", "/api/budgets", fmt.Sprintf(`{"bdg_name":"Advice","bdg_dep_fk":%d,"bdg_from":"2026-07-01","bdg_until":"2026-12-31","bdg_stop":true,"budget_lines":[{"bdl_lac_fk":6100,"bdl_amount":720}]}`, id(department, "dep_id"))); code != 200 {
		t.Fatal(department, body)
	} else if code, body = send(0, "admin", "POST", "/api/actions/start_budget", fmt.Sprintf(`{"id":%d,"version":1}`, id(body, "bdg_id"))); code != 200 {
		t.Fatal(body)
	}
	buy := make([]int, 12)
	for i := range buy {
		_, body := send(0, "admin", "POST", "/api/purchases", fmt.Sprintf(`{"pur_name":"Advice","pur_sup_fk":1,"pur_dep_fk":%d,"pur_due":"2026-12-30","purchase_lines":[{"pul_name":"Hours","pul_quantity":1,"pul_price":300,"pul_lac_fk":6100}]}`, id(department, "dep_id")))
		if buy[i] = id(body, "pur_id"); buy[i] == 0 {
			t.Fatal(body)
		}
	}
	wants("the last of a budget", race("the last of a budget", len(buy), func(i int) (int, string) {
		return send(i, "other", "POST", "/api/actions/approve_purchase", fmt.Sprintf(`{"id":%d,"version":1}`, buy[i]))
	}), 2)

	// Once a month is closed, nothing is added to it.
	entries := func() (n int) {
		for _, x := range a.list("postings") {
			if x["jrn_date"] == "2026-11-29" {
				n++
			}
		}
		return
	}
	late := `{"jrn_name":"Late","jrn_date":"2026-11-29","posting_lines":[{"jln_lac_fk":6000,"jln_debit":5},{"jln_lac_fk":2000,"jln_credit":5}]}`
	// One is there before, since the closing can win from all the others.
	if code, body := send(0, "admin", "POST", "/api/postings", late); code != 200 {
		t.Fatal(body)
	}
	closed := 0
	race("a closing month", people, func(i int) (int, string) {
		if i == people/2 {
			code, body := send(0, "admin", "POST", "/api/periods", `{"per_end":"2026-11-30","per_name":"Checked"}`)
			closed = entries()
			return code, body
		}
		return send(i, "admin", "POST", "/api/postings", late)
	})
	if n := entries(); n != closed || closed == 0 {
		t.Errorf("%d entries when the month was closed, and %d later", closed, n)
	}
	a.stockAndMoneyAgree()
}
