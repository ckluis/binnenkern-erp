package erp_test

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

type waiting struct {
	Count   int
	Unread  int
	Sources []struct {
		Name  string
		Count int
	}
	Items []struct {
		Key, Href, Number string
		Actions           []struct{ Name string }
	}
	Snoozed []struct{ Key string }
}

func (a *suite) inbox() waiting {
	a.t.Helper()
	var box waiting
	if e := json.Unmarshal([]byte(a.do("GET", "/api/inbox", "", 200)), &box); e != nil {
		a.t.Fatal(e)
	}
	return box
}
func (w waiting) names() string {
	var out []string
	for _, s := range w.Sources {
		out = append(out, s.Name)
	}
	return strings.Join(out, " ")
}
func (w waiting) has(key string) bool {
	return slices.ContainsFunc(w.Items, func(x struct {
		Key, Href, Number string
		Actions           []struct{ Name string }
	}) bool {
		return x.Key == key
	})
}
func (a *suite) mark(do, item, until string) {
	a.t.Helper()
	r := httptest.NewRequest("POST", "http://localhost/api/inbox", strings.NewReader("do="+do+"&item="+item+"&until="+until))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Accept", "application/json")
	r.Header.Set("Authorization", "Bearer "+a.token)
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	if w.Code != 200 {
		a.t.Fatalf("%s %s: %d %s", do, item, w.Code, w.Body.String())
	}
}

func TestInbox(t *testing.T) {
	apart(t)
	// What waits depends on the day: this is the day of the sample records.
	noon := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	o := bk.Options{Now: func() time.Time { return noon }, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "ops", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "lead", User: 3, Role: "buyer", Secret: "buyer"},
		{Login: "controller", User: 4, Role: "finance", Secret: "finance"},
		{Login: "seller", User: 1, Role: "sales", Secret: "sales"},
		{Login: "cs", User: 2, Role: "success", Secret: "success"},
		{Login: "foreman", User: 4, Role: "production", Secret: "make"},
		{Login: "bench", User: 3, Role: "operator", Secret: "shop"},
		{Login: "inspector", User: 4, Role: "quality", Secret: "check"},
	}
	a := open(t, o)
	// Every role finds its own work, and nothing it cannot do.
	for token, want := range map[string]string{
		"ops":     "discussions my_tasks orders_to_book orders_to_release orders_to_pick orders_to_deliver goods_to_receive transfers_to_send transfers_to_receive warehouses_to_fill batches_expiring materials_to_send employee_tasks leave_to_decide talks_to_hold trainings_to_record hours_to_hand_in hours_to_approve claims_to_approve interviews_planned",
		"buyer":   "my_tasks purchases_to_approve materials_to_send reorder warehouses_to_buy swaps_asked appraisals_to_prepare trainings_to_answer my_certificates claims_returned interviews_planned",
		"finance": "calendar my_tasks rises_to_tell terms_renewing projects_to_bill orders_held purchases_to_approve invoices_late reminders_to_write bills_to_post bills_to_number bills_to_pay landed_to_post refunds_to_send refunds_to_collect bank_lines tax_to_file assets_to_start warranties_ending hours_to_hand_in claims_to_approve claims_to_book advances_to_pay",
		"sales":   "discussions calendar my_tasks leads_new leads_due late_deals quotes_to_send quotes_expired orders_to_book leave_to_decide hours_to_approve hours_missing claims_to_approve advances_to_approve",
		"make":    "calendar my_tasks clocks_forgotten rejected_goods works_to_release jobs_to_take warranties_ending hours_to_hand_in",
		"check":   "calendar my_tasks rejected_goods problems_to_take batches_expiring hours_to_hand_in",
		"shop":    "my_tasks work_running swaps_asked appraisals_to_prepare trainings_to_answer my_certificates claims_returned interviews_planned",
	} {
		a.token = token
		box := a.inbox()
		if got := box.names(); got != want {
			t.Errorf("%s: %s, want %s", token, got, want)
		}
		page := a.get("/")
		if token == "shop" {
			// The workshop starts with the work itself.
			has(t, a.get("/shop"), "You are working on")
		} else {
			if token != "" {
				page = a.get("/home")
			}
			has(t, page, "Needs attention", "<h1>Hello, ")
		}
		has(t, a.get("/inbox"), "Mark all as read")
		for _, x := range box.Items {
			if x.Href == "" {
				t.Errorf("%s has no page for %s", token, x.Key)
			}
			if len(x.Actions) == 0 && !strings.HasPrefix(x.Key, "discussions/") && !strings.HasPrefix(x.Key, "calendar/") && !strings.HasPrefix(x.Key, "my_certificates/") {
				t.Errorf("%s can do nothing about %s", token, x.Key)
			}
			path, _, _ := strings.Cut(x.Href, "#")
			a.get(path)
		}
	}
	a.token = "success"
	has(t, a.get("/work"), "Waiting for you")

	// The work leaves one inbox and turns up in the next.
	a.token = "sales"
	if !a.inbox().has("orders_to_book/5") {
		t.Fatal("the draft order is not waiting")
	}
	has(t, a.act("book_order", 5, "", 200), `"sor_status":"Booked"`)
	if a.inbox().has("orders_to_book/5") {
		t.Fatal("a booked order still waits to be booked")
	}
	a.token = "ops"
	if !a.inbox().has("orders_to_release/5") {
		t.Fatal("the booked order does not wait for release")
	}
	// The menu starts with the delivery the order waits for, not with closing it.
	menu := a.do("GET", "/api/commands?resource=orders&id=6", "", 200)
	if deliver := strings.Index(menu, `"name":"deliver_order"`); deliver < 0 || deliver > strings.Index(menu, `"name":"close_order"`) {
		t.Fatalf("delivering is not the first command: %s", menu)
	}
	// Reading and putting off belong to one person and stay with the data.
	before := a.inbox()
	a.mark("read", "orders_to_release/5", "")
	if got := a.inbox(); got.Unread != before.Unread-1 || got.Count != before.Count {
		t.Fatalf("read: %d of %d", got.Unread, got.Count)
	}
	a.mark("snooze", "orders_to_release/5", "in1days")
}

// Data from the version without an inbox opens, and gets one.
func TestUpgradeToInbox(t *testing.T) {
	apart(t)
	b, e := os.ReadFile("testdata/before-inbox.json")
	if e != nil {
		t.Fatal(e)
	}
	file := filepath.Join(t.TempDir(), "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	a.placesAgree()
	has(t, a.get("/invoices"), "Late ones")
	box := a.inbox()
	if !box.has("invoices_late/5") || box.has("my_tasks/301") {
		t.Fatalf("inbox %+v", box)
	}
	a.mark("snooze", "invoices_late/5", "2099-01-01")
	a = open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	if box = a.inbox(); box.has("invoices_late/5") || len(box.Snoozed) != 1 {
		t.Fatal("the item did not stay put off")
	}
	has(t, a.get("/inbox?view=snoozed"), "Bring back")
	has(t, a.get("/home"), "Needs attention")
}
