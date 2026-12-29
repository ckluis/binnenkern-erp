package erp_test

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// Somebody signs up without help, and the workspace that comes out works: every
// page opens, and an order goes all the way to the money.
func TestSignUp(t *testing.T) {
	at := os.Getenv("BK_COMMERCE_DB")
	if at == "" {
		t.Skip("workspaces of their own need PostgreSQL")
	}
	u, e := url.Parse(at)
	if e != nil {
		t.Fatal(e)
	}
	// The name of the test database tells which run made something.
	prefix := regexp.MustCompile(`^/bk_scratch_[0-9]+_`).FindString(u.Path)
	if prefix == "" {
		t.Fatal("run this through postgres.sh")
	}
	letters, kept := t.TempDir(), t.TempDir()
	os.Chmod(kept, 0700)
	var shift atomic.Int64
	now := func() time.Time { return clock().Add(time.Duration(shift.Load())) }
	h, e := bk.OpenHall(bk.HallOptions{
		Workspace:   bk.Options{Dir: "app", MaxResidentRows: 100000, HoldSchedules: true, Mailer: &bk.Mailer{Folder: letters, From: "hello@example.com"}},
		DatabaseURL: at, Prefix: prefix[1:], Directory: kept, Address: "http://start.localhost:8200", Domain: "localhost", Most: 5, Daily: 5, Each: 2, Now: now})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		list := h.List(context.Background())
		h.Close()
		db, e := sql.Open("pgx", at)
		if e != nil {
			t.Error(e)
			return
		}
		defer db.Close()
		for _, w := range list {
			if _, e := db.Exec(`DROP DATABASE IF EXISTS "` + w.Database + `" WITH (FORCE)`); e != nil {
				t.Error(e)
			}
		}
	})
	door := h.Handler()
	send := func(method, path string, status int, form url.Values) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "http://start.localhost:8200"+path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		door.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: %d %.400s", method, path, w.Code, w.Body.String())
		}
		return w
	}
	page := send("GET", "/", 200, nil).Body.String()
	has(t, page, "Run your company from one place", "/static/signin.css")
	stamp := regexp.MustCompile(`name="form" value="([^"]+)"`).FindStringSubmatch(page)[1]
	shift.Store(int64(5 * time.Second))
	send("POST", "/", 303, url.Values{"form": {stamp}, "email": {"ann@harbor.example"}})
	key := ""
	for range 100 {
		files, _ := filepath.Glob(filepath.Join(letters, "*"))
		for _, name := range files {
			f, _ := os.Open(name)
			if m, e := mail.ReadMessage(f); e == nil {
				text, _ := io.ReadAll(quotedprintable.NewReader(m.Body))
				if m := regexp.MustCompile(`/start\?key=([A-Za-z0-9_-]{43})`).FindSubmatch(text); m != nil {
					key = string(m[1])
				}
			}
			f.Close()
		}
		if key != "" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if key == "" {
		t.Fatal("no email came")
	}
	send("POST", "/start", 303, url.Values{"key": {key}, "company": {"Harbor Tools Inc."}, "person": {"Ann Lee"}, "word": {"harbor"}})
	// A machine with other tests next to this one can take minutes. One that
	// takes too long says what it was at, twice, so that slow and stuck differ.
	var w bk.Workspace
	began := time.Now()
	for time.Since(began) < 10*time.Minute {
		var ok bool
		if w, ok = h.Find(t.Context(), "harbor.localhost"); ok {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if w.Status != "ready" {
		t.Log(making(at, h.List(t.Context())))
		time.Sleep(10 * time.Second)
		t.Log(making(at, h.List(t.Context())))
		t.Fatalf("the workspace was not ready after %v", time.Since(began).Round(time.Second))
	}
	t.Logf("the workspace was ready after %v", time.Since(began).Round(time.Second))
	to := send("POST", "/start", 303, url.Values{"key": {key}}).Header().Get("Location")
	join, ok := strings.CutPrefix(to, "http://harbor.localhost:8200/app/join?key=")
	if !ok {
		t.Fatal(to)
	}

	o, e := h.Options(w)
	if e != nil {
		t.Fatal(e)
	}
	o.Identities = []bk.Identity{{Login: "robot", User: 1, Role: "admin", Secret: "admin"}}
	a := open(t, o)
	ann := &browser{t: t, h: a.h, cookies: map[string]string{}}
	ann.do("GET", "/home", 303)
	ann.do("POST", "/join", 200, "key", join, "password", quietWords)
	ann.do("POST", "/login", 303, "login", "ann@harbor.example", "password", quietWords)
	has(t, ann.do("GET", "/access", 200), "Ann Lee", "Company sign-in")
	has(t, ann.do("GET", "/access?tab=provider", 200), "http://harbor.localhost:8200/app/login/provider")

	a.token = "admin"
	home := a.get("/app/home")
	has(t, home, "Set up Harbor Tools Inc.")
	has(t, a.get("/app/company"), "Enter the opening balances", "Bring your customers", "Invite your colleagues")
	pages, e := os.ReadDir("app/pages")
	if e != nil {
		t.Fatal(e)
	}
	for _, page := range pages {
		name := strings.TrimSuffix(page.Name(), ".html")
		for _, path := range []string{"/app/" + name, "/app/" + name + "/1", "/app/" + name + "/new"} {
			r := httptest.NewRequest("GET", "http://localhost"+path, nil)
			r.Header.Set("Authorization", "Bearer admin")
			w := httptest.NewRecorder()
			a.h.ServeHTTP(w, r)
			if w.Code >= http.StatusInternalServerError {
				t.Errorf("%s: %d %.300s", path, w.Code, w.Body.String())
			}
			for _, word := range []string{"Fieldwork Supply", "Northwind", "Maya Chen"} {
				if strings.Contains(w.Body.String(), word) {
					t.Errorf("%s shows %s of the example", path, word)
				}
			}
		}
	}

	// From nothing to a paid invoice.
	bank := a.add("banks", `{"bnk_name":"Checking","bnk_lac_fk":1000,"bnk_opening":5000,"bnk_start":"2026-12-01"}`)
	a.add("postings", `{"jrn_name":"Opening balances","jrn_date":"2026-12-01","posting_lines":[{"jln_lac_fk":1000,"jln_debit":5000},{"jln_lac_fk":3000,"jln_credit":5000}]}`)
	customer := a.add("accounts", `{"acc_name":"Quay Works","acc_city":"Boston","acc_industry":"Retail","acc_segment":"Enterprise","acc_usr_owner_fk":1}`)
	product := a.add("products", `{"prd_name":"Pump","prd_code":"PUMP-1","prd_unit":"each","prd_price":100,"prd_lac_fk":4000,"prd_stocked":true,"prd_lac_buy_fk":1200,"prd_reorder":0}`)
	a.perform("count_stock", "products", fmt.Sprint(product), `,"cnt_whs_fk":1,"cnt_quantity":10,"cnt_price":40,"cnt_date":"2026-12-02","cnt_reason":"Count"`, 200)
	order := a.add("orders", fmt.Sprintf(`{"sor_name":"Pumps","sor_acc_fk":%d,"order_lines":[{"sol_prd_fk":%d,"sol_quantity":4,"sol_price":100}]}`, customer, product))
	if order != 1 {
		t.Fatal("the first order has number", order)
	}
	a.does("book_order", "orders", order, "", 200)
	a.does("release_order", "orders", order, "", 200)
	a.does("deliver_order", "orders", order, fmt.Sprintf(`"dlv_date":"2026-12-03","delivery_lines":[{"dll_sol_fk":%d,"dll_quantity":4}]`, a.last("order_lines", "sol")), 200)
	inv := a.last("invoices", "inv")
	has(t, a.get(fmt.Sprintf("/app/print/invoices/%d", inv)), "Harbor Tools Inc.")
	a.does("collect_invoice", "invoices", inv, fmt.Sprintf(`"pay_amount":400,"pay_date":"2026-12-04","pay_reference":"Q-1","pay_bnk_fk":%d`, bank), 200)
	a.holds("invoices", inv, map[string]any{"inv_status": "Paid"})
	a.holds("products", product, map[string]any{"prd_onhand": 6})
}

// making tells what the makers of workspaces are doing: here, and in PostgreSQL.
func making(at string, list map[string]bk.Workspace) string {
	var out strings.Builder
	fmt.Fprintln(&out, time.Now().Format(time.TimeOnly), list)
	stacks := make([]byte, 8<<20)
	for _, one := range strings.Split(string(stacks[:runtime.Stack(stacks, true)]), "\n\n") {
		if strings.Contains(one, "(*Hall).make") {
			fmt.Fprintln(&out, one)
		}
	}
	db, e := sql.Open("pgx", at)
	if e != nil {
		return out.String() + e.Error()
	}
	defer db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	rows, e := db.QueryContext(ctx, `SELECT concat_ws(' | ',datname,state,wait_event_type,wait_event,now()-query_start,'held by '||nullif(pg_blocking_pids(pid)::text,'{}'),left(query,200)) FROM pg_stat_activity WHERE datname IS NOT NULL AND pid<>pg_backend_pid() ORDER BY 1`)
	if e != nil {
		return out.String() + e.Error()
	}
	defer rows.Close()
	for rows.Next() {
		var line string
		if e := rows.Scan(&line); e != nil {
			return out.String() + e.Error()
		}
		fmt.Fprintln(&out, line)
	}
	if e := rows.Err(); e != nil {
		fmt.Fprintln(&out, e)
	}
	return out.String()
}
