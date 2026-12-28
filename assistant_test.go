package erp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// seller drafts an order when it is asked to, and otherwise only practises.
type seller struct{ bk.PracticeModel }

func (s seller) Answer(ctx context.Context, q bk.ModelQuestion) (bk.ModelAnswer, error) {
	last := q.Said[len(q.Said)-1]
	if last.Who == "person" && strings.HasPrefix(last.Text, "Draft") {
		var in bk.Row
		e := json.Unmarshal([]byte(`{"name":"create_orders","in":{"sor_acc_fk":1,"sor_name":"Two docks","order_lines":[{"sol_prd_fk":1,"sol_quantity":2}]}}`), &in)
		return bk.ModelAnswer{Calls: []bk.ModelCall{{ID: "a", Name: "change", In: in}}, Cost: 0.5}, e
	}
	return s.PracticeModel.Answer(ctx, q)
}

// The assistant finds what somebody may see, and changes nothing by itself.
func TestAssistant(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, Model: seller{}, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != ""}
	for role, user := range map[string]int{"admin": 1, "sales": 3, "team": 4, "buyer": 5} {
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
	post := func(who string, status int, pairs ...string) string {
		t.Helper()
		form := url.Values{}
		for i := 0; i < len(pairs); i += 2 {
			form.Set(pairs[i], pairs[i+1])
		}
		r := httptest.NewRequest("POST", "http://localhost/api/assistant", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "application/json")
		r.Header.Set("Authorization", "Bearer "+who)
		w := httptest.NewRecorder()
		a.h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %v: %d %s", who, pairs, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	// ask gives the page of the conversation when the answer is there.
	ask := func(who string, pairs ...string) (int, string) {
		t.Helper()
		var x struct {
			ID    int
			State string
		}
		json.Unmarshal([]byte(post(who, 200, pairs...)), &x)
		a.token = who
		for range 500 {
			json.Unmarshal([]byte(a.get(fmt.Sprintf("/api/assistant?chat=%d", x.ID))), &x)
			if x.State != "working" {
				return x.ID, a.get(fmt.Sprintf("/app/assistant?chat=%d", x.ID))
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("no answer")
		return 0, ""
	}

	_, page := ask("sales", "text", "Show the open opportunities")
	has(t, page, "Read opportunities, open", "There are <strong>", `href="/app/opportunities/`)
	_, page = ask("buyer", "text", "Show the open opportunities")
	without(t, page, "/app/opportunities/", "OPP-")
	_, page = ask("team", "text", "What is SOR-4?")
	without(t, page, "Clinic tablet rollout")
	_, page = ask("sales", "text", "What is this?", "about", "orders/4")
	has(t, page, "Clinic tablet rollout")
	post("team", 404, "text", "What is this?", "about", "orders/4")

	orders := func() int {
		a.token = "admin"
		var list []map[string]any
		json.Unmarshal([]byte(a.get("/api/orders")), &list)
		return len(list)
	}
	before := orders()
	id, page := ask("sales", "text", "Draft an order for two docks")
	has(t, page, "New sales order", "Two docks", "Quantity 2", "Approve", "Nothing changes until you decide")
	if orders() != before {
		t.Fatal("it changed something by itself")
	}
	var x struct {
		Items []struct {
			ID   int
			Kind string
		}
	}
	a.token = "sales"
	json.Unmarshal([]byte(a.get(fmt.Sprintf("/api/assistant?chat=%d", id))), &x)
	turn := fmt.Sprint(x.Items[len(x.Items)-1].ID)
	chat := fmt.Sprint(id)
	post("admin", 404, "chat", chat, "do", "approve", "turn", turn)
	_, page = ask("sales", "chat", chat, "do", "approve", "turn", turn)
	has(t, page, "You approved this, and it is done.", `href="/app/orders/`)
	if orders() != before+1 {
		t.Fatal("the order is missing")
	}

	// Administrators see what it costs, and not what was asked.
	a.token = "admin"
	page = a.get("/app/assistant")
	has(t, page, "$0.50 of $20", "Cost this month")
	without(t, page, "two docks")
	without(t, a.get("/app/assistant?chat="+chat), "two docks", "Two docks")
	a.token = "sales"
	page = a.get("/app/assistant")
	has(t, page, "Draft an order for two docks")
	without(t, page, "$0.50", "Cost this month")

	// Beside a page it knows what is open there, as far as the person sees it.
	a.token = "sales"
	page = a.get("/app/assistant_panel?at=" + url.QueryEscape("/orders/4"))
	has(t, page, "SOR-4 Clinic tablet rollout", "Catch me up on this", `name="at" value="/orders/4"`)
	page = a.get("/app/orders/4")
	has(t, page, `data-helper="/assistant_panel"`)
	id, _ = ask("sales", "text", "Catch me up on this", "at", "/orders/4", "panel", "1")
	page = a.get(fmt.Sprintf("/app/assistant_panel?at=/orders/4&chat=%d", id))
	has(t, page, "Read what happened to SOR-4", "The newest first:", `<a data-open href="/app/orders/4">SOR-4 Clinic tablet rollout</a>`)
	a.token = "team"
	without(t, a.get("/app/assistant_panel?at="+url.QueryEscape("/orders/4")), "Clinic tablet rollout", "Catch me up on this")
	a.token = "admin"
	has(t, a.get("/app/assistant_panel?at=/issues"), "What stands out here?")
	// The newest comes first, also among entries whose time has no zone.
	page = a.get("/app/opportunities/100")
	page = page[strings.Index(page, `id="activity"`):]
	has(t, page, `data-ask="Catch me up on this"`, `data-write="opportunities/100"`)
	if newer, older := strings.Index(page, "Elena wants the Midwest routes"), strings.Index(page, "Stage set to Proposal"); newer < 0 || older < newer || !strings.Contains(page[:older], "Dec 13") {
		t.Fatal("the activity is out of order or lacks its day")
	}

	// It fills in a form, which the person checks and saves.
	fill := func(who string, status int, pairs ...string) string {
		t.Helper()
		form := url.Values{}
		for i := 0; i < len(pairs); i += 2 {
			form.Set(pairs[i], pairs[i+1])
		}
		r := httptest.NewRequest("POST", "http://localhost/api/assistant/fill", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "application/json")
		r.Header.Set("Authorization", "Bearer "+who)
		w := httptest.NewRecorder()
		if a.h.ServeHTTP(w, r); w.Code != status {
			t.Fatalf("%s %v: %d %s", who, pairs, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	made := orders()
	got := fill("sales", 200, "resource", "orders", "text", "Customer: Northwind\n\n3 x Pallet racking bay\n1 x Something unknown")
	has(t, got, `"name":"sor_acc_fk","ref":true,"text":"Northwind","value":"1"`, `"name":"sol_prd_fk","ref":true,"text":"Pallet racking bay"`, `"name":"sol_quantity","ref":false,"text":"3","value":"3"`, `"left":[{"label":"Product","text":"Something unknown, Quantity: 1"}]`)
	has(t, fill("sales", 200, "resource", "leads", "text", "From: Bo Boats <bo@boats.example>"), `"value":"bo@boats.example"`, `"value":"Bo Boats"`)
	fill("team", 403, "resource", "orders", "text", "3 x Pallet racking bay")
	if orders() != made {
		t.Fatal("filling in a form saved something")
	}
	a.token = "sales"
	has(t, a.get("/app/create?resource=orders&from=conversations/1"), `data-fill="orders" data-from="conversations/1"`)
	has(t, a.get("/app/create?resource=leads"), `data-fill="leads"`)
	without(t, a.get("/app/create?resource=price_lists"), "data-fill")
	a.token = "admin"
	has(t, a.get("/app/conversations/1"), "Make from this email", "resource=orders&amp;from=conversations/1")
	has(t, a.get("/app/documents/1"), `data-write="documents/1"`)
	has(t, a.get("/app/channels/1"), `data-write="channels/1"`)

	// Without a model it is not in the way.
	o.Model = nil
	o.File = t.TempDir() + "/state.json"
	b := open(t, o)
	b.token = "sales"
	without(t, b.get("/app/orders/4"), "/assistant", "data-write", "data-helper")
	without(t, b.get("/app/create?resource=leads"), "data-fill")
	without(t, b.get("/app/documents/1"), `data-write="documents`)
	has(t, b.get("/app/assistant"), "There is no assistant here yet")
}

// An administrator connects a model with a key, and nobody else sees that part.
func TestAssistantIsConnected(t *testing.T) {
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("X-Api-Key") != "test-key-0123456789-abcd":
			w.WriteHeader(401)
		case r.Method == "GET":
			w.Write([]byte(`{"data":[{"id":"claude-opus-5-6","display_name":"Claude Opus 5.6"},{"id":"claude-next-9","display_name":"Claude Next 9"}]}`))
		default:
			w.Write([]byte(`{"content":[{"type":"text","text":"From the stand-in."}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":10}}`))
		}
	}))
	defer provider.Close()
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", ModelAddresses: map[string]string{"anthropic": provider.URL},
		Identities: []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "sales", User: 3, Role: "sales", Secret: "sales"}}})
	page := func(who string, want, not string) {
		t.Helper()
		a.token = who
		got := a.get("/app/assistant")
		if !strings.Contains(got, want) || not != "" && strings.Contains(got, not) {
			t.Fatalf("%s should see %q and not %q", who, want, not)
		}
	}
	post := func(who string, status int, pairs ...string) {
		t.Helper()
		form := url.Values{}
		for i := 0; i < len(pairs); i += 2 {
			form.Set(pairs[i], pairs[i+1])
		}
		r := httptest.NewRequest("POST", "http://localhost/api/assistant/connection", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "application/json")
		r.Header.Set("Authorization", "Bearer "+who)
		w := httptest.NewRecorder()
		if a.h.ServeHTTP(w, r); w.Code != status {
			t.Fatalf("%s %v: %d %s", who, pairs, w.Code, w.Body.String())
		}
	}
	page("sales", "There is no assistant here yet", "Connect a language model")
	page("admin", "What leaves your server", "What would you like to know?")
	post("sales", 403, "do", "key", "provider", "anthropic", "key", "test-key-0123456789-abcd")
	post("admin", 422, "do", "key", "provider", "anthropic", "key", "test-key-wrong-one-1234")
	post("admin", 200, "do", "key", "provider", "anthropic", "key", "test-key-0123456789-abcd")
	page("admin", "the key that ends in abcd", "0123456789-abcd")
	page("admin", "Claude Next 9 · price not known", "")
	page("sales", "Claude Opus 5.6", "helper-model")
	post("admin", 200, "do", "disconnect")
	page("sales", "There is no assistant here yet", "")
}
