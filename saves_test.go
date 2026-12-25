package erp_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// TestSavesPerSecond times many people who save at once. BK_SAVES is how long
// each round takes, in seconds, BK_SCALE adds paid orders as in TestScale, and
// BK_SERVERS spreads the people over that many servers with one database.
func TestSavesPerSecond(t *testing.T) {
	seconds, _ := strconv.Atoi(os.Getenv("BK_SAVES"))
	if seconds == 0 {
		t.Skip("set BK_SAVES to a number of seconds")
	}
	dir := demo(t)
	if n, _ := strconv.Atoi(os.Getenv("BK_SCALE")); n > 0 {
		grow(t, filepath.Join(dir, "seed.json"), n, n)
	}
	o := bk.Options{SaveApart: os.Getenv("BK_APART") == "1", HoldSchedules: true, Dir: dir, DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}}}
	if o.DatabaseURL != "" {
		o.InitDatabase, o.CheckOnly = true, true
		x, e := bk.Open(o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase, o.CheckOnly = false, false
	}
	servers := 1
	if n, _ := strconv.Atoi(os.Getenv("BK_SERVERS")); n > 1 && o.DatabaseURL != "" {
		servers = n
	}
	var list []*suite
	for range servers {
		list = append(list, open(t, o))
	}
	at := func(server int, method, path, body string) (int, string) {
		r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer admin")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		list[server].h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}
	number := func(body, key string) int {
		var x map[string]any
		json.Unmarshal([]byte(body), &x)
		n, _ := x[key].(float64)
		return int(n)
	}
	var made atomic.Int64
	create := func() (int, string) {
		return at(0, "POST", "/api/accounts", fmt.Sprintf(`{"acc_name":"Customer %d"}`, made.Add(1)))
	}
	if code, body := create(); code != 200 {
		t.Fatal(code, body)
	}
	// What is sold differs, so that few people want the same thing at once.
	var products []int
	for i := range 200 {
		_, body := at(0, "POST", "/api/products", fmt.Sprintf(`{"prd_name":"Part %d","prd_code":"PART-%d","prd_price":10}`, i, i))
		if id := number(body, "prd_id"); id > 0 {
			products = append(products, id)
		} else {
			t.Fatal(body)
		}
	}
	kinds := []struct {
		name string
		save func(server, id, version int) (int, string)
	}{
		{"edit a customer", func(server, id, version int) (int, string) {
			return at(server, "PATCH", fmt.Sprint("/api/accounts/", id), fmt.Sprintf(`{"acc_city":"City %d","acc_version":%d}`, version, version))
		}},
		{"create an order", func(server, id, version int) (int, string) {
			return at(server, "POST", "/api/orders", fmt.Sprintf(`{"sor_name":"New","sor_acc_fk":%d,"order_lines":[{"sol_prd_fk":1,"sol_quantity":2},{"sol_prd_fk":3,"sol_quantity":4}]}`, id))
		}},
		{"order anything", func(server, id, version int) (int, string) {
			n := id*7919 + version*104729
			return at(server, "POST", "/api/orders", fmt.Sprintf(`{"sor_name":"New","sor_acc_fk":%d,"order_lines":[{"sol_prd_fk":%d,"sol_quantity":2},{"sol_prd_fk":%d,"sol_quantity":4}]}`, id, products[n%len(products)], products[n/7%len(products)]))
		}},
		{"post an entry", func(server, id, version int) (int, string) {
			return at(server, "POST", "/api/postings", `{"jrn_name":"Accrual","posting_lines":[{"jln_lac_fk":6000,"jln_debit":5},{"jln_lac_fk":2000,"jln_credit":5}]}`)
		}},
	}
	for _, kind := range kinds {
		for _, people := range []int{1, 8, 32} {
			var all sync.WaitGroup
			var lock sync.Mutex
			var times []time.Duration
			refused := map[string]int{}
			ids := make([]int, people)
			for i := range ids {
				_, body := create()
				if ids[i] = number(body, "acc_id"); ids[i] == 0 {
					t.Fatal(body)
				}
			}
			start := time.Now()
			end := start.Add(time.Duration(seconds) * time.Second)
			for i, id := range ids {
				all.Go(func() {
					version := 1
					for time.Now().Before(end) {
						began := time.Now()
						code, body := kind.save(i%servers, id, version)
						took := time.Since(began)
						lock.Lock()
						if code == 200 {
							times = append(times, took)
							version++
						} else {
							refused[fmt.Sprintf("%d %.120s", code, body)]++
						}
						lock.Unlock()
					}
				})
			}
			all.Wait()
			took := time.Since(start)
			if len(times) == 0 {
				t.Fatal(kind.name, refused)
			}
			slices.Sort(times)
			t.Logf("%-16s %3d people %7.1f saves/s  median %8v  95%% %8v  worst %8v  refused %v", kind.name, people, float64(len(times))/took.Seconds(),
				times[len(times)/2].Round(100*time.Microsecond), times[len(times)*95/100].Round(100*time.Microsecond), times[len(times)-1].Round(100*time.Microsecond), refused)
		}
	}
}
