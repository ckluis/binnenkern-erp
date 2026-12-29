package erp_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Everybody writes documents. A private folder and a record keep theirs to
// whoever can open them, wherever somebody looks.
func TestDocuments(t *testing.T) {
	apart(t)
	o := documentsOn(t, "app")
	for role, user := range map[string]int{"admin": 1, "project_manager": 2, "fulfillment": 3, "team": 4, "buyer": 5} {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: user, Role: role, Secret: role})
	}
	a := open(t, o)
	everywhere := func(word string) string {
		q := strings.ReplaceAll(word, " ", "+")
		return a.get("/app/documents") + a.get("/app/documents?q="+q) + a.get("/app/search?q="+q) + a.get("/api/commands?q="+q) + a.get("/api/documents")
	}

	// Somebody outside a private folder meets nothing of it.
	a.token = "team"
	has(t, a.get("/app/documents?folder=3"), "Plan for 2027")
	has(t, everywhere("not decided"), "Plan for 2027", "/documents/6#p-")
	for _, role := range []string{"project_manager", "fulfillment", "buyer"} {
		a.token = role
		without(t, everywhere("not decided")+a.get("/app/documents?folder=3"), "Plan for 2027", "Management", "/documents/6")
		a.do("GET", "/app/documents/6", "", 404)
		a.do("GET", "/api/texts?about=documents/6", "", 404)
		a.do("GET", "/api/discussions?about=documents/6", "", 404)
		a.do("POST", "/api/texts", `{"about":"documents/6","steps":[{"key":"zzzzzz","kind":"text","text":"No"}]}`, 404)
		a.do("POST", "/api/documents", `{"doc_name":"Smuggled","doc_fld_fk":3}`, 422)
		has(t, a.get("/app/documents"), "What the warehouse needs from sales")
	}

	// A document about an account goes with the account.
	a.token = "admin"
	has(t, a.get("/app/accounts/2"), "Renewal plan for Harbor Foods", "+ Document")
	has(t, a.get("/app/documents/2"), "For everyone who can open", "Harbor Foods")
	a.token = "buyer"
	a.do("GET", "/app/documents/2", "", 404)
	without(t, everywhere("Harbor Foods decides"), "Renewal plan", "/documents/2")

	// One starts with the text of a template, which stays as it is.
	a.token = "fulfillment"
	mine := a.add("documents", `{"doc_name":"Notes of Monday","doc_doc_from_fk":3}`)
	a.holds("documents", mine, map[string]any{"doc_usr_owner_fk": 3, "doc_template": false})
	has(t, a.get(fmt.Sprintf("/app/documents/%d", mine)), "What we decided", "Notes of Monday")
	a.token = "admin"
	has(t, a.get(fmt.Sprintf("/app/documents/%d", a.add("documents", `{"doc_name":"Notes of the office","doc_doc_from_fk":3}`))), "What we decided", "Notes of the office")
	a.token = "fulfillment"
	about := fmt.Sprintf("documents/%d", mine)
	a.do("POST", "/api/texts", `{"about":"`+about+`","steps":[{"key":"monday01","kind":"text","text":"The ramp is icy"}]}`, 200)
	has(t, everywhere("ramp is icy"), "Notes of Monday")
	a.token = "buyer"
	without(t, a.get("/app/documents/3"), "ramp is icy")
	has(t, a.get("/app/"+about), "ramp is icy")

	// Colleagues comment on a passage and settle it.
	a.talk(200, "about", about, "text", "Who spreads the salt?", "passage", "monday01", "quote", "ramp is icy")
	a.token = "fulfillment"
	has(t, a.get("/app/"+about), "Who spreads the salt?", `data-passage="monday01"`)
	has(t, a.get("/app/search?q=spreads+the+salt"), "In messages", "Who spreads the salt?")

	// A private place takes the document and all that was said about it along.
	private := a.add("folders", `{"fld_name":"Mine alone","fld_private":true}`)
	a.change("documents", mine, "doc", fmt.Sprintf(`"doc_fld_fk":%d`, private), 200)
	has(t, a.get("/app/"+about), "ramp is icy", "Who spreads the salt?")
	a.token = "buyer"
	a.do("GET", "/app/"+about, "", 404)
	without(t, everywhere("ramp is icy")+everywhere("spreads the salt"), "Notes of Monday", "Who spreads the salt?")

	// The archive keeps a document out of the way, and gives it back.
	a.token = "fulfillment"
	a.change("documents", mine, "doc", `"doc_archived":true`, 200)
	without(t, a.get("/app/documents"), "Notes of Monday")
	has(t, a.get("/app/documents?scope=archive"), "Notes of Monday")
	a.change("documents", mine, "doc", `"doc_archived":false`, 200)
	has(t, a.get("/app/documents"), "Notes of Monday")

	// A version stays readable next to what was written later.
	a.token = "team"
	page := a.get("/app/documents/1")
	has(t, page, "As shown to the team")
	has(t, a.get("/app/documents/1?edition=1"), "As shown to the team")
}

// A document leaves as a page to print and as Markdown, for whoever may read it.
func TestDocumentsLeave(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", KeepRows: -1}
	for role, user := range map[string]int{"admin": 1, "team": 4, "buyer": 5} {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: user, Role: role, Secret: role})
	}
	a := open(t, o)
	a.token = "buyer"
	has(t, a.get("/app/documents/1"), `<table class="bk-table" data-head>`, "/print/documents/1", "as=markdown")
	has(t, a.get("/print/documents/1"), "Winter release", `<table class="bk-table" data-head>`, "Noah Patel")
	has(t, a.get("/api/texts?as=markdown&about=documents/1"), "# Winter release", "\n- [x] Alarms by text message\n", "\n| Who | What | Until |\n| --- | --- | --- |\n| @Noah Patel |")
	for _, path := range []string{"/print/documents/6", "/api/texts?as=markdown&about=documents/6", "/print/documents/2"} {
		a.do("GET", path, "", 404)
	}
	a.token = "team"
	has(t, a.get("/print/documents/6"), "Plan for 2027")
	has(t, a.get("/print/articles/1"), "bk-block")
	a.do("POST", "/api/texts", `{"about":"documents/1","steps":[{"key":"budget01","kind":"table","text":"| Item | Cost |\\n|---|---:|\\n| Stand | 3000 |"}]}`, 200)
	has(t, a.get("/app/search?q=stand"), "Winter release")
}

// Older versions and suggestions stay with those who may read the document, and
// a template gives away nothing that its reader may not see.
func TestDocumentsStayPrivate(t *testing.T) {
	apart(t)
	o := documentsOn(t, "app")
	for role, user := range map[string]int{"admin": 1, "team": 4, "buyer": 5, "fulfillment": 3} {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: user, Role: role, Secret: role})
	}
	a := open(t, o)
	tell := func(name, in string) string {
		return a.do("POST", "/mcp", fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, in), 200)
	}
	a.token = "team"
	write := func(about, steps string) {
		t.Helper()
		a.do("POST", "/api/texts", `{"about":"`+about+`","steps":[`+steps+`]}`, 200)
	}
	write("documents/6", `{"key":"secret01","kind":"text","text":"The budget is zebra"}`)
	a.do("POST", "/api/texts", `{"about":"documents/6","do":"keep","name":"Before the giraffe"}`, 200)
	found := regexp.MustCompile(`/documents/6\?edition=(\d+)`).FindStringSubmatch(a.get("/app/documents/6"))
	if found == nil {
		t.Fatal("the page does not list the version")
	}
	edition, _ := strconv.Atoi(found[1])
	write("documents/6", `{"key":"secret01","was":"The budget is zebra","text":"The budget is open"}`)
	a.talk(200, "about", "documents/6", "passage", "secret01", "was", "The budget is open", "proposal", "The budget is ostrich", "text", "Better a flamingo")
	found = regexp.MustCompile(`name="id" value="(\d+)"><button class="outline" name="do" value="take"`).FindStringSubmatch(a.get("/app/documents/6"))
	if found == nil {
		t.Fatal("the page does not offer to take the words over")
	}
	message, _ := strconv.Atoi(found[1])
	old := fmt.Sprintf("/app/documents/6?edition=%d", edition)
	has(t, a.get(old), "zebra", "Before the giraffe", "Bring back")
	has(t, a.get("/app/documents/6"), "ostrich", "flamingo", "Take over")
	has(t, tell("read_text", `{"about":"documents/6"}`), "The budget is open")
	for _, role := range []string{"buyer", "fulfillment"} {
		a.token = role
		a.do("GET", old, "", 404)
		a.do("GET", fmt.Sprintf("/api/editions/%d", edition), "", 404)
		a.do("GET", fmt.Sprintf("/api/messages/%d", message), "", 404)
		a.do("POST", "/api/texts", fmt.Sprintf(`{"about":"documents/6","do":"back","id":%d,"key":"secret01"}`, edition), 404)
		a.talk(404, "do", "take", "id", fmt.Sprint(message))
		// Not by way of a document of their own either.
		a.do("POST", "/api/documents", `{"doc_name":"Copy","doc_doc_from_fk":6}`, 422)
		mine := a.add("documents", `{"doc_name":"Mine"}`)
		without(t, a.get(fmt.Sprintf("/app/documents/%d?edition=%d", mine, edition)), "zebra", "giraffe")
		a.do("POST", "/api/texts", fmt.Sprintf(`{"about":"documents/%d","do":"back","id":%d}`, mine, edition), 404)
		all := tell("read_text", `{"about":"documents/6"}`) + tell("search_texts", `{"words":"budget is"}`)
		for _, word := range []string{"zebra", "giraffe", "ostrich", "flamingo", "budget"} {
			all += a.get("/app/search?q="+word) + a.get("/api/commands?q="+word) + a.get("/app/documents?q="+word) + tell("search_texts", `{"words":"`+word+`"}`)
		}
		without(t, all, "Plan for 2027", "The budget is", "Before the giraffe", "Better a")
	}

	// A suggestion becomes the text when somebody takes it over.
	a.token = "team"
	a.talk(200, "do", "take", "id", fmt.Sprint(message))
	has(t, a.get("/app/documents/6"), "The budget is ostrich", "Taken over")

	// A template knows the customer of what the document is about.
	a.token = "admin"
	plan := func(about string) string {
		t.Helper()
		return a.get(fmt.Sprintf("/app/documents/%d", a.add("documents", `{"doc_name":"Plan for {customer}","doc_doc_from_fk":4`+about+`}`)))
	}
	order := a.rows("orders")[0]
	name := fmt.Sprint(a.row("accounts", int(order["sor_acc_fk"].(float64)))["acc_name"])
	has(t, plan(`,"doc_about":"accounts/2"`), "Plan for Harbor Foods", "Who decides at Harbor Foods, when")
	has(t, plan(fmt.Sprintf(`,"doc_about":"orders/%v"`, order["sor_id"])), "Plan for "+name, "Who decides at "+name)
	has(t, plan(""), "Who decides at {customer}")
	has(t, a.get("/app/documents/4"), "{customer}", "fills in what stands between braces")
}

// A template fills in only what its new writer may read, in every language of
// the app, and names no people in what is kept.
func TestTemplateTellsNoSecrets(t *testing.T) {
	apart(t)
	o := documentsOn(t, "app")
	for role, user := range map[string]int{"admin": 1, "buyer": 5, "sales": 2} {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: user, Role: role, Secret: role})
	}
	a := open(t, o)
	a.token = "admin"
	x := a.rows("problems")[0]
	about := fmt.Sprintf("problems/%v", x["prb_id"])
	a.do("PATCH", "/api/"+about, fmt.Sprintf(`{"prb_version":%v,"prb_acc_fk":2}`, x["prb_version"]), 200)
	person := a.rows("contacts")[0]
	from := a.add("documents", `{"doc_name":"T {record} for {customer}","doc_template":true}`)
	a.do("POST", "/api/texts", fmt.Sprintf(`{"about":"documents/%d","steps":[{"key":"aaaaaa","text":"{record}, {customer}, {klant}, {datum}"}]}`, from), 200)
	start := func(role, about string) string {
		t.Helper()
		a.token = role
		id := a.add("documents", fmt.Sprintf(`{"doc_name":"T {record} for {customer}","doc_doc_from_fk":%d,"doc_about":%q}`, from, about))
		return fmt.Sprint(a.row("documents", id)["doc_name"], a.get(fmt.Sprintf("/api/texts?about=documents/%d&as=markdown", id)))
	}
	a.token = "buyer"
	a.do("GET", "/api/accounts/2", "", 404)
	got := start("buyer", about)
	has(t, got, "{customer}", "{klant}")
	without(t, got, "Harbor", "{datum}")
	got = start("admin", about)
	has(t, got, "for Harbor Foods", "Harbor Foods, Harbor Foods")
	got = start("sales", "accounts/2")
	has(t, got, "for Harbor Foods", "Harbor Foods, Harbor Foods, Harbor Foods")
	for _, role := range []string{"admin", "sales"} {
		without(t, start(role, fmt.Sprintf("contacts/%v", person["con_id"])), fmt.Sprint(person["con_name"]), "[masked]", "[redacted]")
	}
}

// When a person is erased, nothing of what was suggested about them stays,
// also not in a history of before the quote was left out of it.
func TestSuggestionsLeaveWithPerson(t *testing.T) {
	apart(t)
	quotesLeave(t, func(a *suite) { a.perform("forget_applicant", "applicants", "1", "", 200) })
}

// The privacy page of an administrator does the same, although an administrator
// does not see what people write to each other in the lists.
func TestSuggestionsLeaveByThePrivacyPage(t *testing.T) {
	apart(t)
	quotesLeave(t, func(a *suite) {
		a.token = "admin"
		in := `"operation":"forget","resource":"applicants","id":1`
		var plan map[string]any
		if e := json.Unmarshal([]byte(a.do("POST", "/api/privacy/cleanup", "{"+in+"}", 200)), &plan); e != nil {
			t.Fatal(e)
		}
		a.do("POST", "/api/privacy/cleanup", fmt.Sprintf(`{%s,"revision":%v,"confirm":%q}`, in, plan["revision"], plan["confirmation"]), 200)
		a.token = "people"
	})
}

func quotesLeave(t *testing.T, forget func(*suite)) {
	t.Helper()
	old, file := t.TempDir(), filepath.Join(t.TempDir(), "state.json")
	if e := os.CopyFS(old, os.DirFS("app")); e != nil {
		t.Fatal(e)
	}
	model, e := os.ReadFile("app/registry.json")
	if e != nil {
		t.Fatal(e)
	}
	plain := regexp.MustCompile(`(?s)("name": "msg_quote".*?)"privacy": \{.*?\},`).ReplaceAll(model, []byte("$1"))
	if e = os.WriteFile(filepath.Join(old, "registry.json"), plain, 0o600); e != nil || len(plain) == len(model) {
		t.Fatal("the quote has no privacy class", e)
	}
	o := documentsOn(t, old)
	o.FileDirectory, o.Identities = t.TempDir(), []bk.Identity{{Login: "priya", User: 5, Role: "people", Secret: "people"}, {Login: "admin", User: 1, Role: "admin", Secret: "admin"}}
	if o.DatabaseURL == "" {
		o.File = file
	}
	kept := func() string {
		t.Helper()
		if o.DatabaseURL != "" {
			return everythingIn(t, o.DatabaseURL)
		}
		raw, e := os.ReadFile(file)
		if e != nil {
			t.Fatal(e)
		}
		return string(raw)
	}
	begin := func() (*suite, *bk.Engine) {
		t.Helper()
		b, e := bk.Open(o)
		if e != nil {
			t.Fatal(e)
		}
		return &suite{t: t, h: b.Handler(), token: "people"}, b
	}
	a, b := begin()
	about := fmt.Sprintf("documents/%d", a.add("documents", `{"doc_name":"Talk","doc_about":"applicants/1"}`))
	a.do("POST", "/api/texts", fmt.Sprintf(`{"about":%q,"steps":[{"key":"aaaaaa","text":"Likes zebras"}]}`, about), 200)
	a.talk(200, "about", about, "passage", "aaaaaa", "was", "Likes zebras", "proposal", "Likes giraffes", "text", "Says the ostrich", "quote", "zebras")
	b.Close()
	if all := kept(); !regexp.MustCompile(`"to": ?"zebras"`).MatchString(all) || !strings.Contains(all, "giraffes") {
		t.Fatal("the suggestion is not saved")
	}
	if o.DatabaseURL == "" {
		// A database needs its new definitions approved first.
		o.Dir = "app"
	}
	a, b = begin()
	defer b.Close()
	a.perform("turn_down_applicant", "applicants", "1", `,"cnd_reason":"Pay does not fit"`, 200)
	forget(a)
	without(t, kept(), "zebras", "giraffes", "ostrich")
}

// documentsOn gives the options for a test of documents, on files or on the
// database that BK_COMMERCE_DB names, which gets the example records first.
func documentsOn(t *testing.T, dir string) bk.Options {
	t.Helper()
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: dir, DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	return o
}

// everythingIn is all that a database keeps, as text.
func everythingIn(t *testing.T, address string) string {
	t.Helper()
	db, e := sql.Open("pgx", address)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	names, e := db.Query(`SELECT quote_ident(schemaname)||'.'||quote_ident(tablename) FROM pg_tables WHERE schemaname NOT IN ('pg_catalog','information_schema')`)
	if e != nil {
		t.Fatal(e)
	}
	defer names.Close()
	list := []string{}
	for names.Next() {
		var name string
		if e = names.Scan(&name); e != nil {
			t.Fatal(e)
		}
		list = append(list, name)
	}
	if e = names.Err(); e != nil {
		t.Fatal(e)
	}
	var all strings.Builder
	for _, name := range list {
		var text sql.NullString
		if e = db.QueryRow("SELECT string_agg(x::text, E'\\n') FROM " + name + " x").Scan(&text); e != nil {
			t.Fatal(name, e)
		}
		// A row as text doubles its quotes.
		all.WriteString(strings.ReplaceAll(text.String, `""`, `"`) + "\n")
	}
	return all.String()
}
