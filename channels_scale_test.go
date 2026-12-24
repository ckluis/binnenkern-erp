package erp_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// TestChatScale times the pages of a chat with BK_CHAT messages, half of them in
// one channel and the rest in two hundred others, of which one in eight has
// something new.
func TestChatScale(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("BK_CHAT"))
	if n == 0 {
		t.Skip("set BK_CHAT to a number of messages")
	}
	dir := filepath.Join(t.TempDir(), "app")
	if e := os.CopyFS(dir, os.DirFS("app")); e != nil {
		t.Fatal(e)
	}
	os.RemoveAll(filepath.Join(dir, ".data"))
	raw, e := os.ReadFile(filepath.Join(dir, "seed.json"))
	if e != nil {
		t.Fatal(e)
	}
	var seed map[string]any
	if e = json.Unmarshal(raw, &seed); e != nil {
		t.Fatal(e)
	}
	add := func(list string, x map[string]any) {
		have, _ := seed[list].([]any)
		x["id"], x["version"] = len(have)+1, 1
		seed[list] = append(have, x)
	}
	for i := range 200 {
		add("channels", map[string]any{"name": fmt.Sprintf("Subject %d", i), "private": i%4 == 0, "direct": false, "archived": false})
		for u := range 5 {
			add("channel_members", map[string]any{"chn_fk": 6 + i, "usr_fk": u + 1, "active": true})
			add("follows", map[string]any{"about": fmt.Sprintf("channels/%d", 6+i), "usr_fk": u + 1, "seen": n + 100 - 1100*(i%8/7), "muted": false})
		}
	}
	from := clock().AddDate(-1, 0, 0)
	for i := range n {
		room := 1
		if i%2 == 1 {
			room = 6 + i/2%200
		}
		x := map[string]any{"about": fmt.Sprintf("channels/%d", room), "usr_fk": i%5 + 1, "at": from.Add(time.Duration(i) * time.Minute / 2).Format(time.RFC3339), "text": fmt.Sprintf("Message %d says something about the work of today", i), "removed": false}
		if i%10 == 0 && i > 20 {
			x["msg_under_fk"] = len(seed["messages"].([]any)) - 9
		}
		add("messages", x)
	}
	if raw, e = json.Marshal(seed); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(dir, "seed.json"), raw, 0o600); e != nil {
		t.Fatal(e)
	}
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: dir, DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Identities: []bk.Identity{
		{Login: "ops", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "lead", User: 3, Role: "buyer", Secret: "buyer"},
	}}
	at := time.Now()
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := bk.Open(o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
		t.Logf("install %v", time.Since(at).Round(time.Millisecond))
		at = time.Now()
	}
	a := open(t, o)
	t.Logf("open %v", time.Since(at).Round(time.Millisecond))
	measure := func(name string, work func(i int)) {
		took := []time.Duration{}
		for i := range 9 {
			at := time.Now()
			work(i)
			took = append(took, time.Since(at))
		}
		slices.Sort(took)
		t.Logf("%-22s middle %v, slowest %v", name, took[4].Round(time.Millisecond/10), took[8].Round(time.Millisecond/10))
	}
	a.token = "ops"
	measure("long channel", func(int) { a.get("/channels/1") })
	measure("start page", func(int) { a.get("/channels") })
	measure("another page", func(int) { a.get("/works") })
	measure("post", func(i int) { a.talk(200, "do", "post", "to", "channels/1", "text", fmt.Sprint("Now ", i)) })
	measure("answer", func(i int) {
		a.talk(200, "do", "post", "to", "channels/1", "under", "5", "text", fmt.Sprint("Answer ", i))
	})
	measure("sign", func(i int) { a.talk(200, "do", "react", "id", fmt.Sprint(100+i*2), "sign", "👍") })
	a.token = "buyer"
	measure("read by another", func(int) { a.get("/channels/1") })
}
