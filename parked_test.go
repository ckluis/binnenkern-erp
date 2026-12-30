package erp_test

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// A workspace that nobody visits still does its work, in every company, at each
// maintenance pass. What waited survives a stop and a start, and happens once,
// also when two passes and a server come at the same time.
func TestWaitingWhileParked(t *testing.T) {
	at := os.Getenv("BK_COMMERCE_DB")
	if at == "" {
		t.Skip("set BK_COMMERCE_DB")
	}
	out, after := t.TempDir(), time.Duration(0)
	o := bk.Options{Dir: "app", DatabaseURL: at, Tenant: "north", InitDatabase: true, FileDirectory: t.TempDir(), Now: func() time.Time { return clock().Add(after) },
		Mailer: &bk.Mailer{Folder: out, From: "office@fieldwork.example"}, Identities: []bk.Identity{{Login: "alex", User: 1, Role: "admin", Secret: "admin"}}}
	x, e := prepared(t, o)
	if e != nil {
		t.Fatal(e)
	}
	x.Close()
	o.InitDatabase = false
	inDatabase(&o)

	// Two companies each start an automation, and the server stops before it
	// does anything.
	held := o
	held.HoldSchedules = true
	first, e := bk.Open(held)
	if e != nil {
		t.Fatal(e)
	}
	a := &suite{t, first.Handler(), "admin"}
	a.do("POST", "/api/companies", `{"name":"Harbor Tools Inc.","word":"harbor"}`, 200)
	for _, in := range []*suite{a, a.within("harbor")} {
		in.automate("Look again", `{"of":"accounts","when":{"kind":"button","label":"Look again","roles":["admin"]},"then":[{"do":"wait","days":2},{"do":"create","create":"tasks","values":{"tsk_name":"Look at this account"}},{"do":"email","to":"jo@example.com","subject":"Looked again","text":"It is time"}]}`, 200)
		in.do("POST", "/api/automations/press", fmt.Sprintf(`{"id":1,"record":"accounts/%d"}`, in.add("accounts", `{"acc_name":"Vale and sons"}`)), 200)
	}
	first.Close()

	db, e := sql.Open("pgx", at)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	count := func(text string) (n int) {
		t.Helper()
		if e := db.QueryRow(text).Scan(&n); e != nil {
			t.Fatal(text, e)
		}
		return n
	}
	schemas := []string{"bk_fieldwork.", "bk_fieldwork__harbor."}
	is := func(when, status string, done int) {
		t.Helper()
		for _, in := range schemas {
			if n := count("SELECT count(*) FROM " + in + "automation_run_aur WHERE aur_status='" + status + "'"); n != 1 {
				t.Fatalf("%s: %d runs in %s are %s", when, n, in, status)
			}
			if n := count("SELECT count(*) FROM " + in + "task_tsk WHERE tsk_name='Look at this account'"); n != done {
				t.Fatalf("%s: %d tasks in %s", when, n, in)
			}
		}
	}
	pass := func() {
		p := o
		p.CheckOnly = true
		x, e := bk.Open(p)
		if e != nil {
			t.Error(e)
			return
		}
		defer x.Close()
		if e = x.ServiceTenant(t.Context()); e != nil {
			t.Error(e)
		}
	}
	is("before", "Waiting", 0)
	start := time.Now()
	pass()
	t.Log("a first pass took", time.Since(start))
	is("after a pass", "Paused", 0)
	after = 24 * time.Hour
	start = time.Now()
	pass()
	t.Log("a quiet pass took", time.Since(start))
	is("a day later", "Paused", 0)

	// The next one finds nothing to do, and saves nothing.
	commits := func() (n int) {
		for _, in := range schemas {
			n += count("SELECT count(*) FROM " + in + "commits")
		}
		return n
	}
	was := commits()
	pass()
	if n := commits(); n != was {
		t.Fatalf("a pass without work saves %d times", n-was)
	}

	after = 49 * time.Hour
	var all sync.WaitGroup
	all.Go(pass)
	all.Go(pass)
	all.Go(func() {
		live, e := bk.Open(o)
		if e != nil {
			t.Error(e)
			return
		}
		time.Sleep(5 * time.Second)
		live.Close()
	})
	all.Wait()
	// Somebody can still take an email back for a moment, so it leaves later.
	after += time.Hour
	all.Go(pass)
	all.Go(pass)
	all.Wait()
	is("two days later", "Done", 1)
	sent := 0
	files, e := filepath.Glob(filepath.Join(out, "*"))
	if e != nil {
		t.Fatal(e)
	}
	for _, name := range files {
		if b, e := os.ReadFile(name); e == nil && strings.Contains(string(b), "Subject: Looked again") {
			sent++
		}
	}
	if sent != 2 {
		t.Fatalf("%d emails of %d files", sent, len(files))
	}
}
