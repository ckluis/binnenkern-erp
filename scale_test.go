package erp_test

import (
	"database/sql"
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
// its invoice, payment, journal entries and lines. See scaleSeed. On PostgreSQL
// everything past the first 40,000 is copied inside the database, without the
// change log that real saves would leave.
func TestScale(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("BK_SCALE"))
	if n == 0 {
		t.Skip("set BK_SCALE to a number of orders")
	}
	dir := filepath.Join(t.TempDir(), "app")
	if out, e := exec.Command("rsync", "-a", "--exclude=.data", "app/", dir+"/").CombinedOutput(); e != nil {
		t.Fatal(string(out))
	}
	seeded := n
	if os.Getenv("BK_COMMERCE_DB") != "" {
		seeded = min(n, 40000)
	}
	records := n * 26
	if os.Getenv("BK_SCALE_READY") == "" {
		records = grow(t, filepath.Join(dir, "seed.json"), seeded, n)
	}
	o := bk.Options{HoldSchedules: true, Dir: dir, DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Identities: []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
		{Login: "controller", User: 1, Role: "finance", Secret: "finance"},
	}}
	at := time.Now()
	// BK_SCALE_READY=1 measures again on a database that an earlier run filled.
	if o.DatabaseURL != "" && os.Getenv("BK_SCALE_READY") == "" {
		o.InitDatabase, o.CheckOnly = true, true
		x, e := bk.Open(o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase, o.CheckOnly = false, false
		t.Logf("install   %v", time.Since(at).Round(time.Millisecond))
		at = time.Now()
		if n > seeded {
			records += multiply(t, o.DatabaseURL, seeded, n/seeded)
			t.Logf("copies    %v", time.Since(at).Round(time.Millisecond))
			at = time.Now()
		}
		// The first start builds the indexes.
		first, e := bk.Open(o)
		if e != nil {
			t.Fatal(e)
		}
		first.Close()
		t.Logf("indexes   %v", time.Since(at).Round(time.Millisecond))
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
	measure("search the orders", "admin", 3, get("/app/orders?q=tablets"))
	measure("search for nothing", "admin", 3, get("/app/orders?q=qqzx"))
	measure("page 500 of the orders", "admin", 3, get("/app/orders?page=500"))
	measure("orders by status", "admin", 3, get("/app/orders?group=sor_status"))
	measure("orders by customer", "admin", 3, get("/app/orders?group=sor_acc_fk&sort=-sor_total"))
	measure("orders by month", "admin", 3, get("/app/orders?group=sor_date"))
	measure("customer account", "admin", 3, get("/app/aging/4"))
	measure("ledger account", "admin", 3, get("/app/ledger/1100"))
	measure("income statement", "admin", 3, get("/app/income"))
	measure("balance sheet", "admin", 3, get("/app/balance"))
	measure("bank account", "admin", 3, get("/app/banks/1"))
	measure("aging", "admin", 3, get("/app/aging"))
	for _, name := range []string{"orders_month", "orders_customers", "products_sold", "invoiced_month", "unpaid_customers", "bills_due"} {
		measure("report "+name, "finance", 3, get("/app/reports?report="+name))
	}
	measure("own report over all lines", "admin", 3, get("/app/reports?on=order_lines&by=sol_prd_fk&by=sol_sor_fk.sor_booked:quarter&sum=sol_amount:sum"))
	measure("own report, calculated", "admin", 3, get("/app/reports?on=order_lines&by=sol_prd_fk&by=sol_sor_fk.sor_booked:quarter&sum=%3D%5Bsol_home:sum%5D%2Ftotal(%5Bsol_home:sum%5D)%7C%25%7CPart"))
	measure("own report, narrowed", "admin", 3, get("/app/reports?on=orders&by=sor_booked:month&sum=sor_net_home:med&where=sor_net_home:gt:500&compare=year&dated=sor_booked&period=last12Months"))
	measure("dashboard money", "finance", 3, get("/app/dashboards?board=money"))
	measure("dashboard selling", "admin", 3, get("/app/dashboards?board=selling"))
	// No other page may be left out: one that reads a whole list shows here.
	pages, e := os.ReadDir("app/pages")
	if e != nil {
		t.Fatal(e)
	}
	count := 0
	for _, page := range pages {
		name := strings.TrimSuffix(page.Name(), ".html")
		for _, path := range []string{"/app/" + name, "/app/" + name + "/1"} {
			r := httptest.NewRequest("GET", "http://localhost"+path, nil)
			r.Header.Set("Authorization", "Bearer admin")
			w, start := httptest.NewRecorder(), time.Now()
			a.h.ServeHTTP(w, r)
			if w.Code >= 500 {
				t.Errorf("%s: %d %.300s", path, w.Code, w.Body.String())
			}
			if count++; time.Since(start) > 500*time.Millisecond {
				t.Logf("slow page %-28s %v, %d kB", path, time.Since(start).Round(time.Millisecond), w.Body.Len()>>10)
			}
		}
	}
	t.Logf("%d pages opened", count)
	a.token = "admin"
	var account struct {
		Version int `json:"acc_version"`
	}
	if e := json.Unmarshal([]byte(a.get("/api/accounts/1")), &account); e != nil {
		t.Fatal(e)
	}
	measure("edit a contact field", "admin", 5, func(i int) (string, string, string) {
		return "PATCH", "/api/accounts/1", fmt.Sprintf(`{"acc_city":"City %d","acc_version":%d}`, i, i+account.Version)
	})
	measure("create an order", "admin", 5, func(i int) (string, string, string) {
		return "POST", "/api/orders", fmt.Sprintf(`{"sor_name":"New %d","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":1,"sol_quantity":2},{"sol_prd_fk":3,"sol_quantity":4}]}`, i)
	})
	if os.Getenv("BK_SCALE_READY") != "" {
		return
	}
	measure("deliver an order", "admin", 1, func(int) (string, string, string) {
		return "POST", "/api/actions/deliver_order", `{"id":6,"version":1,"dlv_date":"2026-12-21","delivery_lines":[{"dll_sol_fk":16,"dll_quantity":25}]}`
	})
}

// grow appends copies of the seeded paid order with fresh ids and links.
func grow(t *testing.T, file string, n, all int) int {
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
	out := scaleSeed(t, seed, n, all)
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

// The opening stock is enough for all of them.
func scaleSeed(t *testing.T, seed map[string]json.RawMessage, n, all int) map[string][]map[string]any {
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
				y["in"] = y["in"].(float64) + x["out"].(float64)*float64(all)
				y["added"] = y["added"].(float64) + x["used"].(float64)*float64(all)
			}
		}
	}
	pick("invoices", "id", 2)
	pick("invoice_lines", "inv_fk", 2)
	pick("payments", "id", 1)
	pick("postings", "id", 3, 4)
	pick("posting_lines", "jrn_fk", 3, 4)
	links := map[string]bool{"id": true, "order": true, "invoice": true, "payment": true, "sor_fk": true, "sol_fk": true, "delivery": true, "dlv_fk": true, "dll_fk": true, "inv_fk": true, "jrn_fk": true}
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

// multiply copies the grown records inside the database, times in all, with
// their links to each other.
func multiply(t *testing.T, url string, n, times int) int {
	t.Helper()
	db, e := sql.Open("pgx", url)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	text := func(query string, args ...any) (out []string) {
		t.Helper()
		rows, e := db.Query(query, args...)
		if e != nil {
			t.Fatal(e)
		}
		defer rows.Close()
		for rows.Next() {
			var x string
			if e = rows.Scan(&x); e != nil {
				t.Fatal(e)
			}
			out = append(out, x)
		}
		if e = rows.Err(); e != nil {
			t.Fatal(e)
		}
		return
	}
	names := []string{"sales_order_sor", "sales_order_line_sol", "sales_invoice_inv", "sales_invoice_line_ivl", "sales_invoice_part_ivp", "delivery_dlv", "delivery_line_dll", "stock_movement_mov", "payment_pay", "journal_entry_jrn", "journal_line_jln"}
	grown := "'" + strings.Join(names, "','") + "'"
	shift, total := strconv.Itoa(n*1000+1000), 0
	for _, name := range names {
		schema := text("SELECT quote_ident(schemaname) FROM pg_tables WHERE tablename=$1", name)[0]
		id := name[strings.LastIndex(name, "_")+1:] + "_id"
		// Grown ids lie between 1000 and shift, and links to them move along.
		moved := map[string]bool{id: true}
		for _, x := range text(`SELECT a.attname FROM pg_constraint c JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=c.conkey[1]
			WHERE c.contype='f' AND c.conrelid=($1)::regclass AND (SELECT relname FROM pg_class WHERE oid=c.confrelid) IN (`+grown+`)`, schema+"."+name) {
			moved[x] = true
		}
		var into, from []string
		unique := map[string]bool{}
		for _, x := range text(`SELECT a.attname FROM pg_constraint c JOIN pg_attribute a ON a.attrelid=c.conrelid AND a.attnum=c.conkey[1]
			WHERE c.contype='u' AND a.atttypid IN ('text'::regtype,'varchar'::regtype) AND c.conrelid=($1)::regclass`, schema+"."+name) {
			unique[x] = true
		}
		for _, x := range text("SELECT attname FROM pg_attribute WHERE attrelid=($1)::regclass AND attnum>0 AND NOT attisdropped ORDER BY attnum", schema+"."+name) {
			into = append(into, x)
			switch {
			case moved[x]:
				from = append(from, x+"+k*"+shift)
			case unique[x]:
				from = append(from, x+"||'-'||k")
			default:
				from = append(from, x)
			}
		}
		// The server numbers the parts of an invoice itself.
		grownRows := id + ">=1000"
		if name == "sales_invoice_part_ivp" {
			grownRows = "ivp_inv_fk>=1000"
		}
		conn, e := db.Conn(t.Context())
		if e != nil {
			t.Fatal(e)
		}
		for _, q := range []string{"SET synchronous_commit=off", "SET session_replication_role=replica"} {
			if _, e = conn.ExecContext(t.Context(), q); e != nil {
				t.Fatal(e)
			}
		}
		out, e := conn.ExecContext(t.Context(), "INSERT INTO "+schema+"."+name+" ("+strings.Join(into, ",")+") SELECT "+strings.Join(from, ",")+" FROM "+schema+"."+name+", generate_series(1,"+strconv.Itoa(times-1)+") k WHERE "+grownRows+" ORDER BY k,"+id)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = conn.ExecContext(t.Context(), "ANALYZE "+schema+"."+name); e != nil {
			t.Fatal(e)
		}
		added, _ := out.RowsAffected()
		total += int(added)
		conn.Close()
	}
	return total
}
