package erp_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// quietLine stands in for the server that passes sound and pictures on.
// tests/calls.mjs tries the real one with two browsers.
type quietLine struct{}

func (quietLine) Enter(context.Context, string, string, string, func()) (string, error) {
	return "answer", nil
}
func (quietLine) Leave(string, string) {}
func (quietLine) Share(string, string) {}
func (quietLine) Seats(string, string) ([]bk.CallSeat, map[string]bk.CallPlace) {
	return nil, nil
}
func (quietLine) Close() error { return nil }

// Whoever is in a conversation or a meeting can call the others in it, who see
// that the call goes on wherever they are.
func TestCalls(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", Calls: quietLine{}, DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != ""}
	for role, user := range map[string]int{"admin": 1, "fulfillment": 2, "buyer": 3, "finance": 4} {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: user, Role: role, Secret: role})
	}
	if o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	a := open(t, o)
	as := func(who, path string) string { a.token = who; return a.get(path) }
	// What a page shows changes a moment after somebody comes or goes.
	shows := func(who, path, want string, there bool) {
		t.Helper()
		page := ""
		for range 1500 {
			if page = as(who, path); strings.Contains(page, want) == there {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("%s on %s: %q should be %v", who, path, want, there)
	}
	enter := func(who, about string, status int) string {
		t.Helper()
		a.token = who
		out := a.do("POST", "/api/call?about="+about, `{"do":"enter","offer":"offer"}`, status)
		_, seat, _ := strings.Cut(out, `"seat":"`)
		seat, _, _ = strings.Cut(seat, `"`)
		return seat
	}
	leave := func(who, about, seat string) {
		t.Helper()
		a.token = who
		a.do("POST", "/api/call?about="+about, fmt.Sprintf(`{"do":"leave","seat":%q}`, seat), 200)
	}
	const card = "data-call-card"

	// A direct message of two people.
	has(t, as("admin", "/app/channels/5"), `href="/app/call?about=channels/5"`, ">Call<")
	has(t, as("admin", "/app/call?about=channels/5"), "Start a call", `data-call="channels/5"`, "Everybody in Noah Patel sees")
	has(t, as("buyer", "/app/call?about=channels/5"), "There is no call here")
	enter("buyer", "channels/5", 404)
	seat := enter("admin", "channels/5", 200)
	shows("finance", "/app/home", card, true)
	has(t, as("finance", "/app/home"), "Alex Morgan is in a call", `href="/app/call?about=channels/5"`)
	has(t, as("finance", "/app/channels/5"), "Join the call · 1")
	has(t, as("admin", "/app/channels/5"), "Back to the call")
	for _, who := range []string{"admin", "buyer", "fulfillment"} {
		without(t, as(who, "/app/home"), card)
	}
	other := enter("finance", "channels/5", 200)
	leave("admin", "channels/5", seat)
	shows("admin", "/app/home", "Noah Patel is in a call", true)
	leave("finance", "channels/5", other)
	shows("admin", "/app/home", card, false)

	// A meeting has a call, unless it has the address of another one.
	has(t, as("admin", "/app/meetings/9"), "Start the call", `href="/app/call?about=meetings/9"`)
	without(t, as("admin", "/app/meetings/4"), "/app/call?about=")
	seat = enter("admin", "meetings/9", 200)
	shows("finance", "/app/home", "Security questions about the platform", true)
	has(t, as("finance", "/app/meetings/9"), "Join the call · 1")
	without(t, as("fulfillment", "/app/home"), card)
	leave("admin", "meetings/9", seat)
	shows("finance", "/app/home", card, false)

	// A private meeting is only for its people, whatever their role.
	enter("admin", "meetings/6", 404)
	enter("fulfillment", "meetings/6", 200)

	// Nothing else has calls, and nobody lists them.
	enter("admin", "orders/4", 404)
	a.token = "admin"
	a.do("GET", "/api/calls", "", 404)
}

func TestCallsNeedAPort(t *testing.T) {
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app"})
	without(t, a.get("/app/channels/1")+a.get("/app/meetings/9"), "/app/call?about=")
	has(t, a.get("/app/call?about=channels/1"), "There is no call here")
}
