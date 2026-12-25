package erp_test

import (
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// These tests let many people save whatever comes up, at the same time and on
// the same records. Then they do again, one by one, what was saved, in the order
// in which it was. Both have to give the same answers and leave the same
// database.

func TestSavesTogether(t *testing.T) { sameAsOneByOne(t, 1, false, false) }

// The connections to PostgreSQL break all the time.
func TestSavesTogetherWhileItBreaks(t *testing.T) { sameAsOneByOne(t, 1, true, false) }

// Two servers save in one database.
func TestSavesTogetherOnTwoServers(t *testing.T) { sameAsOneByOne(t, 2, false, false) }

// A server that waits prepares its saves. Each one that is used is decided
// again, and has to come out the same.
func TestSavesPreparedOnTwoServers(t *testing.T) { sameAsOneByOne(t, 2, false, true) }

// The same while connections break.
func TestSavesPreparedWhileItBreaks(t *testing.T) { sameAsOneByOne(t, 3, true, true) }

type savedRequest struct {
	key, method, path, kind, body string
	status                        int
	answer                        string
	revision                      int
}

func sameAsOneByOne(t *testing.T, servers int, breaks, check bool) {
	address := os.Getenv("BK_COMMERCE_DB")
	if address == "" {
		t.Skip("needs PostgreSQL")
	}
	people, each := 12, 25
	if n, _ := strconv.Atoi(os.Getenv("BK_TOGETHER")); n > 0 {
		each = n
	}
	seed, _ := strconv.ParseUint(os.Getenv("BK_SEED"), 10, 64)
	if seed == 0 {
		seed = uint64(time.Now().UnixNano())
	}
	t.Logf("BK_SEED=%d", seed)
	db, e := sql.Open("pgx", address)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	// One moment for everybody, so that both runs write the same dates.
	moment := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	options := func(address string) bk.Options {
		return bk.Options{CheckPrepared: check, SaveApart: os.Getenv("BK_APART") == "1", Now: func() time.Time { return moment }, HoldSchedules: true, Dir: demo(t), DatabaseURL: address, Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "other", User: 2, Role: "admin", Secret: "other"}}}
	}
	install := func(o bk.Options) {
		o.InitDatabase = true
		x, e := bk.Open(o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
	}
	install(options(address))
	var list []*suite
	var engines []*bk.Engine
	for range servers {
		a, engine := serve(t, options(address))
		list, engines = append(list, a), append(engines, engine)
	}
	send := func(a *suite, x savedRequest) (int, string) {
		r := httptest.NewRequest(x.method, "http://localhost"+x.path, strings.NewReader(x.body))
		r.Header.Set("Authorization", "Bearer admin")
		r.Header.Set("Accept", "application/json")
		r.Header.Set("Content-Type", x.kind)
		if x.key != "" {
			r.Header.Set("Idempotency-Key", x.key)
		}
		w := httptest.NewRecorder()
		a.h.ServeHTTP(w, r)
		return w.Code, w.Body.String()
	}

	var lock sync.Mutex
	var log []savedRequest
	stop := make(chan struct{})
	var others sync.WaitGroup
	if breaks {
		others.Go(func() {
			dice := rand.New(rand.NewPCG(seed, 99))
			for {
				select {
				case <-stop:
					return
				case <-time.After(time.Duration(20+dice.IntN(300)) * time.Millisecond):
				}
				// Not this connection, and not always all of them.
				db.Exec("SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname=current_database() AND pid<>pg_backend_pid() AND random()<$1", []float64{.3, 1}[dice.IntN(2)])
			}
		})
	}
	// Those who only look never see less than what they saw before.
	for i := range 3 {
		others.Go(func() {
			seen := 0
			for {
				select {
				case <-stop:
					return
				case <-time.After(2 * time.Millisecond):
				}
				code, body := send(list[i%servers], savedRequest{method: "GET", path: "/api/revision"})
				if n, _ := strconv.Atoi(strings.TrimSpace(body)); code == 200 {
					if n < seen {
						t.Errorf("revision %d came after %d", n, seen)
					}
					seen = n
				}
			}
		})
	}
	var all sync.WaitGroup
	for person := range people {
		all.Go(func() {
			dice := rand.New(rand.NewPCG(seed, uint64(person)))
			next := guesses(t, dice)
			a := list[person%servers]
			for i := range each {
				x := next(func(path string) string { _, body := send(a, savedRequest{method: "GET", path: path}); return body })
				x.key = fmt.Sprintf("p%d-%d", person, i)
				x.status, x.answer = send(a, x)
				lock.Lock()
				log = append(log, x)
				lock.Unlock()
			}
		})
	}
	all.Wait()
	close(stop)
	others.Wait()

	revisions := map[string]int{}
	rows, e := db.Query("SELECT token,revision FROM bk_fieldwork.receipts")
	if e != nil {
		// The pool may still hold a connection that was broken.
		rows, e = db.Query("SELECT token,revision FROM bk_fieldwork.receipts")
	}
	if e != nil {
		t.Fatal(e)
	}
	for rows.Next() {
		var token string
		var revision int
		if e = rows.Scan(&token, &revision); e != nil {
			t.Fatal(e)
		}
		revisions[token] = revision
	}
	rows.Close()
	var saved []savedRequest
	answers := map[int]int{}
	for _, x := range log {
		x.revision = revisions[fmt.Sprintf("%x", sha256.Sum256([]byte("admin\x00"+x.key)))]
		answers[x.status]++
		switch {
		case strings.Contains(x.answer, "prepared differently"):
			t.Errorf("%s %s %s: %.2000s", x.method, x.path, x.body, x.answer)
		case x.status == 200 && x.revision == 0:
			t.Errorf("%s %s answered that it was saved, and was not: %.200s", x.method, x.path, x.answer)
		case x.status != 200 && x.revision != 0 && (!breaks || x.status != 503):
			t.Errorf("%s %s was saved, and answered %d: %.200s", x.method, x.path, x.status, x.answer)
		case x.status >= 500 && x.status != 503:
			// A busy machine may let somebody wait too long. That is 503, and
			// nothing is saved.
			t.Errorf("%s %s answered %d: %.200s", x.method, x.path, x.status, x.answer)
		}
		if x.revision != 0 {
			saved = append(saved, x)
		}
	}
	slices.SortFunc(saved, func(x, y savedRequest) int { return x.revision - y.revision })
	t.Logf("%d requests, %d saved, answers %v", len(log), len(saved), answers)
	if servers > 1 {
		var used, again int64
		for _, a := range engines {
			x, y := a.Prepared()
			used, again = used+x, again+y
		}
		t.Logf("%d saves were prepared while another server saved, and %d of those had to be decided again", used+again, again)
		if used == 0 {
			t.Error("no save was prepared")
		}
	}
	if len(saved) < len(log)/5 {
		t.Errorf("only %d of %d were saved", len(saved), len(log))
	}

	// What the server holds in memory is what a new one reads.
	for i, a := range list {
		fresh := open(t, options(address))
		for _, path := range []string{"/api/snapshot", "/api/reports/pipeline_value", "/app/ledger", "/app/stock", "/app/aging", "/app/orders", "/app/products/6"} {
			_, x := send(a, savedRequest{method: "GET", path: path})
			_, y := send(fresh, savedRequest{method: "GET", path: path})
			// Whether an empty field is left out or null says nothing.
			x, y = empty.ReplaceAllString(x, ""), empty.ReplaceAllString(y, "")
			if x != y {
				t.Errorf("server %d shows %s differently from a new one: %s", i+1, path, apartAt(x, y))
			}
		}
		fresh.stockAndMoneyAgree()
	}

	// Again, one by one.
	at, e := url.Parse(address)
	if e != nil {
		t.Fatal(e)
	}
	name := strings.TrimPrefix(at.Path, "/") + "_again"
	if _, e = db.Exec(`CREATE DATABASE "` + name + `"`); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Exec(`DROP DATABASE IF EXISTS "` + name + `" WITH (FORCE)`) })
	at.Path = "/" + name
	o := options(at.String())
	install(o)
	o.SaveApart = true
	a := open(t, o)
	for _, x := range saved {
		status, answer := send(a, x)
		if x.status == 503 {
			x.status, x.answer = 200, answer
		}
		if status != x.status || timeless(answer) != timeless(x.answer) {
			t.Fatalf("revision %d, %s %s %s: together\n%d %.600s\none by one\n%d %.600s", x.revision, x.method, x.path, x.body, x.status, x.answer, status, answer)
		}
	}
	again, e := sql.Open("pgx", at.String())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { again.Close() })
	x, y := contents(t, db), contents(t, again)
	for table := range x {
		if x[table] != y[table] {
			t.Errorf("%s differs: %s", table, apartAt(x[table], y[table]))
		}
	}
	t.Logf("%d tables are the same", len(x))
}

func (a *suite) stockAndMoneyAgree() {
	a.token = "admin"
	a.stockAgrees()
	a.receivablesAgree()
}

// apartAt shows two texts from a little before where they differ.
func apartAt(x, y string) string {
	i := 0
	for i < min(len(x), len(y)) && x[i] == y[i] {
		i++
	}
	from := max(0, i-200)
	return fmt.Sprintf("%.500s\ninstead of\n%.500s", x[from:], y[from:])
}

var empty = regexp.MustCompile(`"\w+":null,|,"\w+":null`)

var instant = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|\+00:00)`)

func timeless(text string) string { return instant.ReplaceAllString(text, "then") }

// contents reads every table that says something about the workspace.
func contents(t *testing.T, db *sql.DB) map[string]string {
	t.Helper()
	var names string
	if e := db.QueryRow("SELECT string_agg(tablename,' ' ORDER BY tablename) FROM pg_tables WHERE schemaname='bk_fieldwork' AND tablename !~ '^(obs_|eval|privacy_|product_usage|runtime_version|operator_|support_|access_)'").Scan(&names); e != nil {
		t.Fatal(e)
	}
	out := map[string]string{}
	for _, name := range strings.Fields(names) {
		var text string
		if e := db.QueryRow(`SELECT coalesce(string_agg(x,E'\n'),'') FROM (SELECT (to_jsonb(t)-'recorded'-'definition'-'ticket'-'next_attempt')::text x FROM bk_fieldwork."` + name + `" t) y`).Scan(&text); e != nil {
			t.Fatal(name, e)
		}
		// The order must not depend on the times, which differ.
		lines := strings.Split(timeless(text), "\n")
		slices.Sort(lines)
		out[name] = strings.Join(lines, "\n")
	}
	return out
}

// guesses makes up what somebody could do next: often a whole order, and
// sometimes any action on any record, whether it is possible or not.
func guesses(t *testing.T, dice *rand.Rand) func(read func(path string) string) savedRequest {
	var app struct {
		Actions map[string]struct {
			Resource, Event  string
			Inputs, Optional []string
			Extension        any
		}
	}
	var model []struct {
		Route  string
		Fields []struct {
			Name, Type, Ref string
			Options         []any
		}
	}
	for file, into := range map[string]any{"app/app.json": &app, "app/registry.json": &model} {
		raw, e := os.ReadFile(file)
		if e == nil {
			e = json.Unmarshal(raw, into)
		}
		if e != nil {
			t.Error(e)
		}
	}
	var names []string
	for name, d := range app.Actions {
		// Reversing the opening entry is allowed, and then the stock and the
		// ledger rightly differ. Entries made here are reversed below.
		if d.Extension == nil && name != "reverse_entry" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	value := func(name string) any {
		for _, r := range model {
			for _, f := range r.Fields {
				if f.Name != name {
					continue
				}
				switch {
				case len(f.Options) > 0:
					return f.Options[dice.IntN(len(f.Options))]
				case f.Ref != "":
					return 1 + dice.IntN(6)
				case f.Type == "integer", f.Type == "number":
					return 1 + dice.IntN(20)
				case f.Type == "boolean":
					return dice.IntN(2) == 0
				case f.Type == "date":
					return fmt.Sprintf("2026-12-%02d", 18+dice.IntN(8))
				}
			}
		}
		return fmt.Sprintf("Made up %d", dice.IntN(1000000))
	}
	return func(read func(path string) string) savedRequest {
		record := func(route string) (id, version int, status string) {
			var rows []map[string]any
			json.Unmarshal([]byte(read("/api/"+route)), &rows)
			if len(rows) == 0 {
				return 1, 1, ""
			}
			// Mostly one of the last, so that people meet.
			x := rows[max(0, len(rows)-1-dice.IntN(8))]
			if dice.IntN(4) == 0 {
				x = rows[dice.IntN(len(rows))]
			}
			for key, v := range x {
				if n, ok := v.(float64); ok && len(key) == 6 && strings.HasSuffix(key, "_id") {
					id = int(n)
				} else if ok && strings.HasSuffix(key, "_version") {
					version = int(n)
				} else if strings.HasSuffix(key, "_status") {
					status, _ = v.(string)
				}
			}
			return
		}
		post := func(path string, body any) savedRequest {
			raw, _ := json.Marshal(body)
			return savedRequest{method: "POST", path: path, kind: "application/json", body: string(raw)}
		}
		type row = map[string]any
		act := func(name string, more row) savedRequest {
			d := app.Actions[name]
			id, version, _ := record(d.Resource)
			body := row{"id": id, "version": version}
			if d.Event != "" {
				body["message"] = "Called about the order"
			}
			for _, k := range d.Inputs {
				if !slices.Contains(d.Optional, k) || dice.IntN(3) == 0 {
					body[k] = value(k)
				}
			}
			for k, v := range more {
				body[k] = v
			}
			return post("/api/actions/"+name, body)
		}
		switch n := dice.IntN(20); {
		case n < 4:
			var lines []row
			for range 1 + dice.IntN(3) {
				lines = append(lines, row{"sol_prd_fk": 1 + dice.IntN(8), "sol_quantity": 1 + dice.IntN(4)})
			}
			return post("/api/orders", row{"sor_name": fmt.Sprint("Order ", dice.IntN(1000)), "sor_acc_fk": 1 + dice.IntN(4), "order_lines": lines})
		case n < 9:
			// The next step of an order that somebody else may be busy with too.
			id, version, status := record("orders")
			step := map[string][]string{"Draft": {"book_order", "book_order", "cancel_order"}, "Booked": {"release_order", "release_order", "reopen_order", "reserve_order"}, "Released": {"deliver_order", "deliver_order", "reserve_order", "pick_order", "unreserve_order"}}[status]
			if len(step) == 0 {
				return act("post_invoice", nil)
			}
			name := step[dice.IntN(len(step))]
			body := row{"id": id, "version": version}
			if name == "deliver_order" {
				body["dlv_date"] = "2026-12-22"
			}
			return post("/api/actions/"+name, body)
		case n < 10:
			var entries []row
			json.Unmarshal([]byte(read("/api/postings")), &entries)
			entries = slices.DeleteFunc(entries, func(x row) bool { return x["jrn_name"] != "Accrual" })
			if len(entries) > 0 && dice.IntN(3) == 0 {
				x := entries[dice.IntN(len(entries))]
				return post("/api/actions/reverse_entry", row{"id": x["jrn_id"], "version": x["jrn_version"]})
			}
			amount := 1 + dice.IntN(500)
			return post("/api/postings", row{"jrn_name": "Accrual", "posting_lines": []row{{"jln_lac_fk": 6000, "jln_debit": amount}, {"jln_lac_fk": 2000, "jln_credit": amount}}})
		case n < 12:
			return act("collect_invoice", row{"pay_date": "2026-12-22", "pay_amount": 1 + dice.IntN(300)})
		case n < 13:
			from := 1 + dice.IntN(3)
			return post("/api/transfers", row{"trf_name": "Balance", "trf_whs_from_fk": from, "trf_whs_to_fk": from%3 + 1, "trf_date": "2026-12-21", "transfer_lines": []row{{"tfl_prd_fk": 6, "tfl_quantity": 1 + dice.IntN(3)}}})
		case n < 15:
			id, version, _ := record("accounts")
			x := post(fmt.Sprint("/api/accounts/", id), row{"acc_version": version, "acc_city": fmt.Sprint("City ", dice.IntN(100))})
			x.method = "PATCH"
			return x
		case n < 16:
			id, _, _ := record("orders")
			form := url.Values{"about": {fmt.Sprintf("orders/%d", id)}, "text": {fmt.Sprint("What about this one? ", dice.IntN(100))}}
			return savedRequest{method: "POST", path: "/api/discussions", kind: "application/x-www-form-urlencoded", body: form.Encode()}
		case n < 17 && dice.IntN(6) == 0:
			return post("/api/periods", row{"per_end": []string{"2026-10-31", "2026-11-30", "2026-12-21"}[dice.IntN(3)], "per_name": "Checked"})
		}
		return act(names[dice.IntN(len(names))], nil)
	}
}
