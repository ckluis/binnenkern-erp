package erp_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// inDatabase leaves every list in PostgreSQL when BK_KEEP is 0, so that the
// same tests show that both ways give the same answers. BK_SCANS names a file
// for whoever reads a whole list. BK_TWICE set to 1 prepares each save as a
// server does that waits for another one, and compares it with the real one.
func inDatabase(o *bk.Options) {
	o.CheckPrepared = o.CheckPrepared || os.Getenv("BK_TWICE") == "1"
	if os.Getenv("BK_KEEP") != "0" || o.DatabaseURL == "" {
		return
	}
	o.KeepRows = -1
	if file := os.Getenv("BK_SCANS"); file != "" {
		o.WholeReads = func(route, who string) {
			if f, e := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); e == nil {
				fmt.Fprintln(f, route, who)
				f.Close()
			}
		}
	}
}

type suite struct {
	t     *testing.T
	h     http.Handler
	token string
}

// apart runs a test next to the others. Every test opens its own workspace, but
// with a database they share one.
func apart(t *testing.T) {
	if os.Getenv("BK_COMMERCE_DB") == "" {
		t.Parallel()
	}
}

func open(t *testing.T, o bk.Options) *suite {
	t.Helper()
	a, _ := serve(t, o)
	return a
}
func serve(t *testing.T, o bk.Options) (*suite, *bk.Engine) {
	t.Helper()
	inDatabase(&o)
	a, e := bk.Open(o)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		defer a.Close()
		if o.DatabaseURL != "" && !o.CheckOnly {
			// Whatever a test did, the stored totals have to match the records.
			if _, wrong, e := a.CheckTotals(context.Background(), false); e == nil && len(wrong) > 0 {
				t.Errorf("stored totals differ: %v", wrong)
			}
		}
	})
	return &suite{t, a.Handler(), ""}, a
}
func (a *suite) do(method, path, body string, status int) string {
	a.t.Helper()
	r := httptest.NewRequest(method, "http://localhost"+path, bytes.NewBufferString(body))
	r.Header.Set("Accept", "application/json, text/event-stream")
	if strings.HasPrefix(path, "/help") {
		r.Header.Set("Accept", "text/html")
	}
	r.Header.Set("Content-Type", "application/json")
	if strings.HasPrefix(path, "/actions/") || strings.HasPrefix(path, "/own-") {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if a.token != "" {
		r.Header.Set("Authorization", "Bearer "+a.token)
	} else {
		r.SetBasicAuth("demo", "pass")
	}
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	if w.Code != status {
		a.t.Fatalf("%s %s returned %d, wanted %d: %.350s", method, path, w.Code, status, w.Body.String())
	}
	return w.Body.String()
}
func (a *suite) get(path string) string { a.t.Helper(); return a.do("GET", path, "", 200) }
func (a *suite) rpc(method, params string) string {
	a.t.Helper()
	resp := a.do("POST", "/mcp", fmt.Sprintf(`{"jsonrpc":"2.0","id":5,"method":"%s","params":%s}`, method, params), 200)
	var out struct {
		Result struct {
			IsError bool
			Content []struct{ Text string }
		}
		Error any
	}
	if json.Unmarshal([]byte(resp), &out) != nil || out.Error != nil {
		a.t.Fatal(resp)
	}
	if out.Result.IsError {
		a.t.Fatal(resp)
	}
	if len(out.Result.Content) > 0 {
		return out.Result.Content[0].Text
	}
	return resp
}
func has(t *testing.T, s string, words ...string) {
	t.Helper()
	for _, w := range words {
		if !strings.Contains(s, w) {
			t.Fatalf("missing %q in %.360s", w, s)
		}
	}
}
func without(t *testing.T, s string, words ...string) {
	t.Helper()
	for _, w := range words {
		if strings.Contains(s, w) {
			t.Fatalf("unexpected %q in %.360s", w, s)
		}
	}
}

// clock starts at noon on the day the example data was made for, so that a test
// that passes today also passes next year.
func clock() time.Time {
	return time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC).Add(time.Since(began))
}

var began = time.Now()

// approved hands in and approves every timesheet that has hours, as the
// people role does for a manager who is away.
func (a *suite) approved(token string) {
	a.t.Helper()
	was := a.token
	a.token = token
	for _, x := range a.rows("timesheets") {
		id := fmt.Sprint(x["tms_id"])
		if x["tms_hours"] == 0.0 || x["tms_status"] == "Approved" {
			continue
		}
		if x["tms_status"] == "Open" {
			a.perform("hand_in_hours", "timesheets", id, "", 200)
		}
		a.perform("approve_hours", "timesheets", id, "", 200)
	}
	a.token = was
}
