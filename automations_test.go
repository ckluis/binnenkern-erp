package erp_test

import (
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// ran waits until every automation has done its work, and returns the runs.
func (a *suite) ran() []map[string]any {
	a.t.Helper()
	was := a.token
	a.token = "admin"
	defer func() { a.token = was }()
	for range 200 {
		var runs []map[string]any
		if e := json.Unmarshal([]byte(a.get("/api/automation_runs")), &runs); e != nil {
			a.t.Fatal(e)
		}
		if !strings.Contains(fmt.Sprint(runs), "Waiting") {
			return runs
		}
		time.Sleep(50 * time.Millisecond)
	}
	a.t.Fatal("an automation still waits")
	return nil
}

func (a *suite) automate(name, rule string, status int) string {
	a.t.Helper()
	return a.do("POST", "/api/automations", fmt.Sprintf(`{"op":"save","name":%q,"rule":%s}`, name, rule), status)
}

// An administrator lets urgent work skip triage, shares the rest between two
// people, and sees what went wrong.
func TestAutomations(t *testing.T) {
	apart(t)
	o := bk.Options{Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Now: clock}
	if o.InitDatabase = o.DatabaseURL != ""; o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	for _, x := range []bk.Identity{{Role: "admin", User: 1}, {Role: "project_manager", User: 2}, {Role: "support", User: 3}, {Role: "team", User: 4}, {Role: "sales", User: 5}} {
		x.Login, x.Secret = x.Role, x.Role
		o.Identities = append(o.Identities, x)
	}
	a := open(t, o)

	// Nobody else makes them, sees them or reads what they did.
	for _, role := range []string{"project_manager", "support", "team", "sales"} {
		a.token = role
		a.automate("Mine", `{"of":"tasks","when":{"kind":"created"},"then":[{"do":"run","action":"complete_task"}]}`, 403)
		a.do("GET", "/api/automations", "", 403)
		a.do("GET", "/api/automations?find=accounts&q=no", "", 403)
		a.do("GET", "/api/automation_runs", "", 404)
		without(t, a.get("/app/me"), `href="/app/automations"`)
		without(t, a.get("/app/teams/1?tab=triage"), "Sort new work by a rule")
	}
	a.token = "admin"
	has(t, a.get("/app/me"), `href="/app/automations"`)
	has(t, a.get("/app/teams/1?tab=triage"), "Sort new work by a rule")

	// Each example opens a form that says in words what it does.
	page := a.get("/app/automations")
	has(t, page, "Nothing runs by itself yet", "Urgent work skips triage")
	for _, part := range strings.Split(page, `href="/app/automations?new=1&amp;`)[1:] {
		link, _, _ := strings.Cut(part, `"`)
		form := a.get("/app/automations?new=1&" + strings.ReplaceAll(link, "&amp;", "&"))
		has(t, form, "data-rule-words", "<p>")
		if strings.Contains(form, "To do:") && !strings.Contains(form, "To do: choose who") {
			_, why, _ := strings.Cut(form, "To do:")
			t.Fatalf("an example does not work: %.120s", why)
		}
	}

	a.automate("Urgent skips triage", `{"of":"tasks","when":{"kind":"fits"},"if":[{"field":"tsk_stage","op":"eq","values":["Triage"]},{"field":"tsk_priority","op":"eq","values":["High"]}],"then":[{"do":"run","action":"accept_work"},{"do":"set","values":{"tsk_dueDate":"tomorrow"}},{"do":"write","text":"@Maya Chen {Name} cannot wait."}]}`, 200)
	a.automate("Share triage", `{"of":"tasks","when":{"kind":"fits"},"if":[{"field":"tsk_stage","op":"eq","values":["Triage"]},{"field":"tsk_priority","op":"not","values":["High"]}],"then":[{"do":"turns","field":"tsk_usr_owner_fk","people":[2,4]}]}`, 200)
	a.automate("Words", `{"of":"tasks","when":{"kind":"created"},"if":[{"field":"tsk_name","op":"contains","values":["flood, leak"]}],"then":[{"do":"set","values":{"tsk_priority":"High"}}]}`, 200)
	a.automate("Wrong", `{"of":"tasks","when":{"kind":"changed","field":"tsk_priority","to":["Low"]},"then":[{"do":"set","values":{"tsk_note":"Half"}},{"do":"set","values":{"tsk_start":"2027-05-01","tsk_dueDate":"2027-04-01"}}]}`, 200)
	a.token = "support"
	flood := a.add("tasks", `{"tsk_name":"Leak in the boiler room","tsk_tem_fk":1}`)
	first := a.add("tasks", `{"tsk_name":"Another colour","tsk_tem_fk":1}`)
	second := a.add("tasks", `{"tsk_name":"Larger letters","tsk_tem_fk":1}`)
	a.ran()
	a.token = "admin"
	// It took the first turn before its name made it urgent.
	a.holds("tasks", flood, map[string]any{"tsk_priority": "High", "tsk_usr_owner_fk": 2, "tsk_stage": "To do", "tsk_dueDate": "2026-12-24"})
	a.holds("tasks", first, map[string]any{"tsk_stage": "Triage", "tsk_usr_owner_fk": 4})
	a.holds("tasks", second, map[string]any{"tsk_stage": "Triage", "tsk_usr_owner_fk": 2})
	has(t, a.get(fmt.Sprintf("/app/tasks/%d", flood)), "Urgent skips triage", "Automation of Alex Morgan", "Leak in the boiler room cannot wait.", "Words (automation)")
	a.token = "project_manager"
	has(t, a.get("/app/inbox"), "Urgent skips triage mentioned you")

	// What fails changes nothing, and waits in the inbox of an administrator.
	a.token = "admin"
	a.change("tasks", second, "tsk", `"tsk_priority":"Low"`, 200)
	a.ran()
	a.holds("tasks", second, map[string]any{"tsk_priority": "Low", "tsk_note": nil})
	has(t, a.get("/app/inbox"), "Automations with a problem", "Wrong: 1 not done")
	has(t, a.get("/app/automations?tab=runs&status=Failed"), "Start is after due", "Larger letters", "Run again")
	for _, x := range a.ran() {
		if x["aur_status"] == "Failed" {
			a.do("POST", "/api/automations", fmt.Sprintf(`{"op":"leave","id":%v}`, x["aur_id"]), 200)
		}
	}
	without(t, a.get("/app/inbox"), "Automations with a problem")
}

// Orders go two ways, a customer gets an email with the order, and a chat
// program outside hears of it.
func TestAutomationsOutside(t *testing.T) {
	apart(t)
	var mu sync.Mutex
	var heard []string
	broken := false
	chat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		heard = append(heard, r.Header.Get("Authorization")+" "+r.URL.Path+" "+string(raw))
		if broken {
			w.WriteHeader(500)
		}
	}))
	t.Cleanup(chat.Close)
	outbox := t.TempDir()
	o := bk.Options{Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), Now: clock, FileDirectory: t.TempDir(), Mailer: &bk.Mailer{Folder: outbox, From: "office@fieldwork.example"}, InsideServices: []string{strings.TrimPrefix(chat.URL, "http://")}}
	if o.InitDatabase = o.DatabaseURL != ""; o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	for _, x := range []bk.Identity{{Role: "admin", User: 1}, {Role: "project_manager", User: 2}, {Role: "support", User: 3}, {Role: "team", User: 4}, {Role: "sales", User: 5}} {
		x.Login, x.Secret = x.Role, x.Role
		o.Identities = append(o.Identities, x)
	}
	a := open(t, o)
	called := func(want string) {
		t.Helper()
		a.token = "admin"
		for range 200 {
			if page := a.get("/app/automations?tab=runs"); strings.Contains(page, want) {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("no call says %s", want)
	}

	// Nobody else adds a service, tests one or reads what goes out.
	service := fmt.Sprintf(`{"op":"service-save","name":"Chat of the warehouse","address":%q,"header":"Authorization","value":"Bearer hush"}`, chat.URL+"/hook-7f3a")
	for _, role := range []string{"project_manager", "support", "team", "sales"} {
		a.token = role
		a.do("POST", "/api/automations", service, 403)
		a.do("POST", "/api/automations", `{"op":"service-test","id":1}`, 403)
		a.do("GET", "/api/automation_services", "", 404)
		a.do("GET", "/api/automation_calls", "", 404)
		without(t, a.get("/app/me"), "automations")
	}
	a.token = "admin"
	has(t, a.get("/app/automations?tab=services"), "No services yet")
	has(t, a.get("/app/automations?new=1&of=orders&_rule="+url.QueryEscape(`{"of":"orders","when":{"kind":"created"},"then":[{"do":"call"}]}`)), "There is no service yet")
	a.do("POST", "/api/automations", `{"op":"service-save","name":"Router","address":"https://192.168.1.1/"}`, 422)
	a.do("POST", "/api/automations", service, 200)
	page := a.get("/app/automations?tab=services&id=1") + a.get("/app/automations?tab=services")
	has(t, page, "Chat of the warehouse", "Leave empty to keep it")
	without(t, page, "hush", "hook-7f3a")

	rule := `{"of":"orders","when":{"kind":"changed","field":"sor_status","to":["Booked"]},"then":[{"do":"choose","branches":[
		{"if":[{"field":"sor_amount","op":"gte","values":["1000"]}],"then":[{"do":"call","service":1,"send":[{"name":"text","text":"Large order {number} for {customer}: {amount}"},{"name":"order.amount","text":"{sor_amount}"}]}]},
		{"then":[{"do":"create","create":"tasks","values":{"tsk_name":"Pack it today"}}]}]},
		{"do":"email","subject":"Your order {number}","text":"Hello {first name},\n\nThank you for order {number}.\n\n{company}","document":true}]}`
	form := a.get("/app/automations?new=1&_rule=" + url.QueryEscape(rule))
	has(t, form, `data-at="0_0"`, `data-at="0_1"`, "Otherwise", "Behind the address", "Add the document as a PDF", `id="rule-step-0_0_0-send-1"`, "{customer}")
	if _, why, bad := strings.Cut(form, "To do:"); bad {
		t.Fatalf("%.200s", why)
	}
	a.automate("New orders", rule, 200)
	large := a.add("orders", `{"sor_name":"Tablets","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":8,"sol_quantity":4,"sol_price":500}]}`)
	small := a.add("orders", `{"sor_name":"One tablet","sor_acc_fk":2,"order_lines":[{"sol_prd_fk":8,"sol_quantity":1,"sol_price":50}]}`)
	for _, id := range []int{large, small} {
		a.does("book_order", "orders", id, "", 200)
	}
	a.ran()
	called("200 OK")
	if n := strings.Count(a.get("/api/tasks"), "Pack it today"); n != 1 {
		t.Fatalf("%d tasks for %d", n, small)
	}
	mu.Lock()
	if len(heard) != 1 || !strings.HasPrefix(heard[0], "Bearer hush /hook-7f3a {") || !strings.Contains(heard[0], fmt.Sprintf("Large order SOR-%d for Northwind", large)) || !strings.Contains(heard[0], `"order":{"amount":2`) {
		t.Fatal(heard)
	}
	broken = true
	mu.Unlock()

	// The email stands with the order, names the automation and leaves with the
	// document.
	mail := a.get(fmt.Sprintf("/app/orders/%d", large))
	has(t, mail, fmt.Sprintf("Your order SOR-%d", large), "with the automation New orders", ".pdf")
	letters := ""
	for range 300 {
		letters = ""
		files, _ := filepath.Glob(filepath.Join(outbox, "*"))
		for _, file := range files {
			raw, _ := os.ReadFile(file)
			letters += string(raw)
		}
		if strings.Count(letters, "Auto-Submitted: auto-generated") == 2 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	has(t, letters, "Auto-Submitted: auto-generated", "accounts@northwind.example", "accounts@harborfoods.example", "application/pdf")

	// A service that fails leaves the order alone, and an administrator hears it.
	third := a.add("orders", `{"sor_name":"More tablets","sor_acc_fk":1,"order_lines":[{"sol_prd_fk":8,"sol_quantity":4,"sol_price":500}]}`)
	a.does("book_order", "orders", third, "", 200)
	a.ran()
	called("It may have had the call")
	a.holds("orders", third, map[string]any{"sor_status": "Booked"})
	has(t, a.get("/app/inbox"), "New orders: 1 not done", "Chat of the warehouse")
	has(t, a.get("/app/automations?tab=runs&status=Failed"), "Call again", "Call failed", "More tablets")

	// Every example on the page is ready to use.
	examples := regexp.MustCompile(`href="(/app/automations\?new=1&[^"]*_rule=[^"]*)"`).FindAllStringSubmatch(a.get("/app/automations?new=1"), -1)
	if len(examples) != 12 {
		t.Fatalf("%d examples", len(examples))
	}
	for _, x := range examples {
		form := a.get(html.UnescapeString(x[1]))
		has(t, form, "data-rule-step")
		// Only who takes turns and which service to call is left to fill in.
		_, why, _ := strings.Cut(form, "To do:")
		why, _, _ = strings.Cut(why, "<")
		if why = strings.TrimSpace(why); why != "" && why != "choose who takes turns." && !(strings.Contains(x[1], "chat") && strings.Contains(why, "service")) {
			t.Fatalf("%.80s: %s", x[1], why)
		}
	}

}
