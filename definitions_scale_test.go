package erp_test

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// TestDefinitionsAtScale changes the definitions of the database that TestScale
// filled, and tells how long that takes and how much memory it needs at most.
// BK_CHANGE names the change, so that each one can have a process of its own.
// BK_STORE=1 stores it, and BK_ALL=1 looks at every record again. The change
// "save" makes none. It is a server on which people save until BK_UNTIL exists.
func TestDefinitionsAtScale(t *testing.T) {
	change := os.Getenv("BK_CHANGE")
	if change == "" {
		t.Skip("set BK_CHANGE to check, nothing, page, field, rule, formula, fill or save")
	}
	if change == "save" {
		saveMeanwhile(t)
		return
	}
	o := bk.Options{Dir: "app", CheckOnly: true, HoldSchedules: true, DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Trusted: change != "check", Whole: os.Getenv("BK_ALL") != ""}
	o.WholeReads = func(route, who string) { t.Logf("reads %s: %s", route, who) }
	var most atomic.Uint64
	stop := make(chan bool)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				most.Store(max(most.Load(), m.HeapInuse))
			}
		}
	}()
	defer close(stop)
	start := time.Now()
	tell := func(what string) {
		t.Logf("%-8s %-7s %8v, at most %d MB of memory", change, what, time.Since(start).Round(time.Millisecond), most.Load()>>20)
		most.Store(0)
		start = time.Now()
	}
	a, e := bk.Open(o)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	tell("opened")
	if change == "check" {
		for _, c := range a.Checks() {
			if !c.Pass {
				t.Errorf("%s: %s", c.Name, c.Actual)
			}
		}
		tell("checked")
		return
	}
	now, e := a.Catalog("export", "", 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	raw, _ := json.Marshal(now)
	var s map[string]any
	json.Unmarshal(raw, &s)
	config := s["config"].(map[string]any)
	fields := func(table string, use func([]any) []any) {
		for _, x := range s["entities"].([]any) {
			if r := x.(map[string]any); r["table"] == table {
				r["fields"] = use(r["fields"].([]any))
				return
			}
		}
		t.Fatal("no table " + table)
	}
	field := func(name, kind, label string, more map[string]any) map[string]any {
		x := map[string]any{"name": name, "key": name[strings.Index(name, "_")+1:], "type": kind, "label": label, "description": label + "."}
		for k, v := range more {
			x[k] = v
		}
		return x
	}
	switch change {
	case "nothing":
	case "page":
		config["home"] = "/orders"
	case "field":
		fields("journal_line_jln", func(list []any) []any {
			return append(list, field("jln_seen", "string", "Seen by", map[string]any{"optional": true, "limit": 80}))
		})
	case "rule":
		config["Lifecycles"].(map[string]any)["sor_status"].(map[string]any)["Required"] = map[string]any{"Closed": []string{"sor_name"}}
	case "formula":
		fields("sales_order_line_sol", func(list []any) []any {
			return append(list, field("sol_double", "number", "Double", map[string]any{"optional": true, "formula": "sol_quantity*2"}))
		})
	case "fill":
		fields("sales_order_line_sol", func(list []any) []any {
			return append(list, field("sol_kind", "string", "Kind", map[string]any{"limit": 20, "default": "Plain"}))
		})
	default:
		t.Fatal("unknown change " + change)
	}
	raw, _ = json.Marshal(s)
	file := filepath.Join(t.TempDir(), "next.json")
	if e = os.WriteFile(file, raw, 0600); e != nil {
		t.Fatal(e)
	}
	op := "plan"
	if os.Getenv("BK_STORE") != "" {
		op = "extend"
	}
	past, e := a.Catalog("history", "", 0, 0)
	if e != nil {
		t.Fatal(e)
	}
	base := past.([]bk.Row)[0]["id"].(int64)
	tell("read")
	out, e := a.Catalog(op, file, base, 0)
	if e != nil {
		t.Fatal(e)
	}
	said, _ := json.Marshal(out)
	tell(op)
	t.Logf("%.300s", said)
}

// saveMeanwhile adds an order and changes an older one, again and again, and
// tells how long somebody had to wait at most.
func saveMeanwhile(t *testing.T) {
	a := open(t, bk.Options{Dir: "app", HoldSchedules: true, DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Trusted: true, Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}}})
	call := func(method, path, body string) (int, map[string]any) {
		r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer admin")
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		a.h.ServeHTTP(w, r)
		var x map[string]any
		json.Unmarshal(w.Body.Bytes(), &x)
		return w.Code, x
	}
	saves, failed, most := 0, map[int]int{}, time.Duration(0)
	var last string
	made := 0.0
	try := func(method, path, body string) map[string]any {
		start := time.Now()
		code, x := call(method, path, body)
		most = max(most, time.Since(start))
		if saves++; code != 200 {
			failed[code]++
			last = fmt.Sprint(x)
		}
		return x
	}
	for i := 0; ; i++ {
		if _, e := os.Stat(os.Getenv("BK_UNTIL")); e == nil {
			break
		}
		x := try("POST", "/api/orders", fmt.Sprintf(`{"sor_name":"Meanwhile %d","sor_acc_fk":4,"order_lines":[{"sol_prd_fk":1,"sol_quantity":%d}]}`, i, 1+i%7))
		// The order before gets another number of its product.
		if code, x := call("GET", fmt.Sprintf("/api/orders/%.0f", made), ""); code == 200 {
			line := x["order_lines"].([]any)[0].(map[string]any)["sol_id"]
			try("PATCH", fmt.Sprintf("/api/orders/%.0f", made), fmt.Sprintf(`{"sor_version":%v,"order_lines":[{"sol_id":%.0f,"sol_quantity":%d}]}`, x["sor_version"], line, 9+i%5))
		}
		made, _ = x["sor_id"].(float64)
		time.Sleep(200 * time.Millisecond)
	}
	t.Logf("%d saves, the longest took %v, refused %v %.200s", saves, most.Round(time.Millisecond), failed, last)
	if saves == 0 {
		t.Fatal("nobody saved")
	}
}
