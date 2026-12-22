package erp_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// TestScale times real requests against BK_SCALE extra paid orders, each with
// its invoice, payment, journal entries and lines. See scaleSeed.
func TestScale(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("BK_SCALE"))
	if n == 0 {
		t.Skip("set BK_SCALE to a number of orders")
	}
	dir := filepath.Join(t.TempDir(), "app")
	if out, e := exec.Command("rsync", "-a", "--exclude=.data", "app/", dir+"/").CombinedOutput(); e != nil {
		t.Fatal(string(out))
	}
	records := grow(t, filepath.Join(dir, "seed.json"), n)
	o := bk.Options{HoldSchedules: true, Dir: dir, DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Identities: []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
		{Login: "controller", User: 1, Role: "finance", Secret: "finance"},
	}}
	at := time.Now()
	if o.DatabaseURL != "" {
		o.InitDatabase, o.CheckOnly = true, true
		x, e := bk.Open(o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase, o.CheckOnly = false, false
		t.Logf("install   %v", time.Since(at).Round(time.Millisecond))
		at = time.Now()
	}
	a := open(t, o)
	opened := time.Since(at)
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	t.Logf("%d records, open %v, heap %d MB", records, opened.Round(time.Millisecond), m.HeapAlloc>>20)
	measure := func(name, token string, count int, call func(i int) (string, string, string)) {
		var times []time.Duration
		for i := range count {
			method, path, body := call(i)
			r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
			r.Header.Set("Authorization", "Bearer "+token)
			if body != "" {
				r.Header.Set("Content-Type", "application/json")
			}
			w := httptest.NewRecorder()
			start := time.Now()
			a.h.ServeHTTP(w, r)
			times = append(times, time.Since(start))
			if w.Code != http.StatusOK {
				t.Fatalf("%s: %d %.300s", name, w.Code, w.Body.String())
			}
		}
		slices.Sort(times)
		t.Logf("%-28s median %8v  worst %8v", name, times[len(times)/2].Round(100*time.Microsecond), times[len(times)-1].Round(100*time.Microsecond))
	}
	get := func(path string) func(int) (string, string, string) {
		return func(int) (string, string, string) { return "GET", path, "" }
	}
	measure("order page", "admin", 5, get("/app/orders/1"))
	measure("order list", "admin", 3, get("/app/orders"))
	measure("open invoices", "admin", 3, get("/app/invoices?scope=open"))
	measure("trial balance", "admin", 3, get("/app/ledger"))
	measure("product page", "admin", 3, get("/app/products/6"))
	measure("stock on a day", "admin", 3, get("/app/stock?on=2026-11-20"))
	measure("movements", "admin", 3, get("/app/movements"))
	measure("journal", "admin", 3, get("/app/postings"))
	measure("api record", "admin", 5, get("/api/orders/1"))
	measure("finance home", "finance", 9, get("/app/home"))
	measure("schedules", "finance", 9, get("/app/schedules"))
	measure("admin home", "admin", 3, get("/app/home"))
	measure("planning", "admin", 3, get("/app/planning"))
	measure("capacity", "admin", 3, get("/app/capacity"))
	measure("work order", "admin", 3, get("/app/works/2"))
	measure("asset register", "admin", 3, get("/app/asset_register"))
	measure("inbox", "admin", 3, get("/app/inbox"))
	measure("find a record", "admin", 5, get("/api/commands?q=inv-9"))
	measure("find a name", "admin", 5, get("/api/commands?q=support"))
	measure("edit a contact field", "admin", 5, func(i int) (string, string, string) {
		return "PATCH", "/api/accounts/1", fmt.Sprintf(`{"acc_city":"City %d","acc_version":%d}`, i, i+1)
	})
	measure("create an order", "admin", 5, func(i int) (string, string, string) {
		return "POST", "/api/orders", fmt.Sprintf(`{"sor_name":"New %d","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":1,"sol_quantity":2},{"sol_prd_fk":3,"sol_quantity":4}]}`, i)
	})
	measure("deliver an order", "admin", 1, func(int) (string, string, string) {
		return "POST", "/api/actions/deliver_order", `{"id":6,"version":1,"dlv_date":"2026-12-21","delivery_lines":[{"dll_sol_fk":16,"dll_quantity":25}]}`
	})
}

// grow appends copies of the seeded paid order with fresh ids and links.
func grow(t *testing.T, file string, n int) int {
	t.Helper()
	raw, e := os.ReadFile(file)
	if e != nil {
		t.Fatal(e)
	}
	var seed map[string]json.RawMessage
	if e = json.Unmarshal(raw, &seed); e != nil {
		t.Fatal(e)
	}
	records := 0
	out := scaleSeed(t, seed, n)
	for _, rows := range out {
		records += len(rows)
	}
	for route, rows := range out {
		seed[route], _ = json.Marshal(rows)
	}
	raw, _ = json.Marshal(seed)
	if e = os.WriteFile(file, raw, 0600); e != nil {
		t.Fatal(e)
	}
	return records
}

func scaleSeed(t *testing.T, seed map[string]json.RawMessage, n int) map[string][]map[string]any {
	t.Helper()
	out := map[string][]map[string]any{}
	for _, route := range []string{"orders", "order_lines", "invoices", "invoice_lines", "deliveries", "delivery_lines", "movements", "payments", "postings", "posting_lines"} {
		var rows []map[string]any
		if e := json.Unmarshal(seed[route], &rows); e != nil {
			t.Fatal(e)
		}
		out[route] = rows
	}
	// Seeded order 3 is delivered, invoiced and paid.
	copies := map[string][]map[string]any{}
	pick := func(route, link string, ids ...float64) {
		for _, x := range out[route] {
			if v, _ := x[link].(float64); slices.Contains(ids, v) {
				copies[route] = append(copies[route], x)
			}
		}
	}
	pick("orders", "id", 3)
	pick("order_lines", "sor_fk", 3)
	pick("deliveries", "id", 1)
	pick("delivery_lines", "dlv_fk", 1)
	pick("movements", "delivery", 1)
	// Enough opening stock for every copy.
	for _, x := range copies["movements"] {
		for _, y := range out["movements"] {
			if y["product"] == x["product"] && y["date"] == "2026-10-01" {
				y["in"] = y["in"].(float64) + x["out"].(float64)*float64(n)
				y["added"] = y["added"].(float64) + x["used"].(float64)*float64(n)
			}
		}
	}
	pick("invoices", "id", 2)
	pick("invoice_lines", "inv_fk", 2)
	pick("payments", "id", 1)
	pick("postings", "id", 3, 4)
	pick("posting_lines", "jrn_fk", 3, 4)
	links := map[string]bool{"id": true, "order": true, "invoice": true, "payment": true, "sor_fk": true, "sol_fk": true, "delivery": true, "dlv_fk": true, "inv_fk": true, "jrn_fk": true}
	for i := 1; i <= n; i++ {
		for route, rows := range copies {
			for _, x := range rows {
				y := map[string]any{}
				for k, v := range x {
					if id, ok := v.(float64); ok && links[k] {
						v = id + float64(i*1000)
					}
					y[k] = v
				}
				if route == "payments" {
					y["reference"] = fmt.Sprintf("ACH-S%d", i)
				}
				if route == "orders" || route == "invoices" || route == "deliveries" || route == "payments" {
					y["account"] = float64(i%8 + 1)
				}
				out[route] = append(out[route], y)
			}
		}
	}
	return out
}
