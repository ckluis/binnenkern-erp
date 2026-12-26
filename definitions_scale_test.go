package erp_test

import (
	"encoding/json"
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
// BK_STORE=1 stores it, and BK_ALL=1 looks at every record again.
func TestDefinitionsAtScale(t *testing.T) {
	change := os.Getenv("BK_CHANGE")
	if change == "" {
		t.Skip("set BK_CHANGE to check, nothing, page, field, rule, formula or fill")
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
