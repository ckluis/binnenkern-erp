package erp_test

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

func (a *suite) form(path, kind string, body io.Reader, status int) string {
	a.t.Helper()
	r := httptest.NewRequest("POST", "http://localhost"+path, body)
	r.Header.Set("Accept", "application/json")
	r.Header.Set("Content-Type", kind)
	if a.token != "" {
		r.Header.Set("Authorization", "Bearer "+a.token)
	} else {
		r.SetBasicAuth("demo", "pass")
	}
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	if w.Code != status {
		a.t.Fatalf("%s returned %d, wanted %d: %.350s", path, w.Code, status, w.Body.String())
	}
	return w.Body.String()
}
func (a *suite) email(status int, pairs ...string) string {
	a.t.Helper()
	form := url.Values{}
	for i := 0; i < len(pairs); i += 2 {
		form.Add(pairs[i], pairs[i+1])
	}
	return a.form("/api/emails", "application/x-www-form-urlencoded", strings.NewReader(form.Encode()), status)
}
func (a *suite) attach(about, name, text string, status int) string {
	a.t.Helper()
	var b bytes.Buffer
	w := multipart.NewWriter(&b)
	w.WriteField("about", about)
	p, _ := w.CreateFormFile("file", name)
	io.WriteString(p, text)
	w.Close()
	return a.form("/api/attachments", w.FormDataContentType(), &b, status)
}

var mailLink = regexp.MustCompile(`href="/app/email\?about=([a-z]+)/`)

// Each role emails the documents of its own job, to addresses it may see. All
// emails go to a folder of the test.
func TestCorrespondence(t *testing.T) {
	apart(t)
	outbox := t.TempDir()
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), Mailer: &bk.Mailer{Folder: outbox, From: "office@fieldwork.example"}, DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != ""}
	if o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "operations", User: 2, Role: "fulfillment", Secret: "ops"},
		{Login: "purchasing", User: 2, Role: "buyer", Secret: "buyer"},
		{Login: "controller", User: 1, Role: "finance", Secret: "finance"},
		{Login: "seller", User: 1, Role: "sales", Secret: "sales", Purposes: []string{"sales"}},
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
	}
	a := open(t, o)

	// Sales works with the addresses of the people at a customer. Nobody else
	// meets them.
	a.token = "sales"
	has(t, a.get("/contacts/201"), "elena.brooks@northwind.example")
	page := a.get("/email?about=quotes/1")
	has(t, page, "accounts@northwind.example", "Elena Brooks", "Quotation QUO-1: Fleet tablets", "$61,063.49", "QUO-1 Northwind.pdf", "Follow up on a quotation")
	has(t, a.get("/email?about=quotes/1&template=1"), "Our quotation QUO-1", "anything I can explain")
	if strings.Contains(page, "Mark as sent") {
		t.Fatal("an accepted quotation can be sent again")
	}
	has(t, a.get("/email?about=leads/1"), "dana.whitfield@kestrelfreight.example")
	a.token = "finance"
	page = a.get("/email?about=accounts/1")
	has(t, page, "accounts@northwind.example", "Your statement for "+clock().Format("2006")+" is attached", `name="period"`)
	if strings.Contains(page, "elena.brooks") {
		t.Fatal("finance sees the address of a person")
	}

	// What a role does not send, it cannot write about, and nothing goes out
	// before it is ready.
	for token, list := range map[string]string{"sales": "purchases/1 invoices/1", "finance": "quotes/1 purchases/1 leads/1", "buyer": "orders/1 invoices/1 accounts/1", "ops": "quotes/1 invoices/1 accounts/1"} {
		a.token = token
		for _, about := range strings.Fields(list) {
			has(t, a.get("/email?about="+about), "You can’t write an email about this")
		}
	}
	a.token = "buyer"
	a.do("POST", "/api/purchases", `{"pur_name":"Tablets","pur_sup_fk":1,"purchase_lines":[{"pul_prd_fk":8,"pul_quantity":4,"pul_price":700}]}`, 200)
	has(t, a.get("/email?about=purchases/9"), "You can’t write an email about this")
	a.email(403, "about", "purchases/9", "to", "a@b.example", "subject", "x", "body", "x")
	if mailLink.MatchString(a.get("/purchases/9")) {
		t.Fatal("a purchase nobody approved can be emailed")
	}

	// Sending a draft marks the quotation as sent, and the customer gets it
	// without the word Draft.
	a.token = "sales"
	page = a.get("/email?about=quotes/5")
	has(t, page, "Mark as sent", "accounts@harborfoods.example")
	has(t, a.attach("QUO-5", "Floor plan.txt", "Hall 3", 200), "Floor plan.txt")
	has(t, a.email(200, "about", "quotes/5", "to", "accounts@harborfoods.example", "subject", "Quotation QUO-5", "body", "Hello", "document", "yes", "files", "1", "then", "send_quote"), `"href":"/quotes/5"`)
	page = a.get("/quotes/5")
	has(t, page, "Quotation QUO-5", "QUO-5 Harbor Foods.pdf", "Floor plan.txt", "Sending", "Undo", "Accept")
	var letters []string
	for i := 0; i < 80 && len(letters) == 0; i++ {
		time.Sleep(250 * time.Millisecond)
		letters, _ = filepath.Glob(filepath.Join(outbox, "*.eml"))
	}
	if len(letters) != 1 {
		t.Fatal("the email did not leave")
	}
	raw, _ := os.ReadFile(letters[0])
	has(t, string(raw), "To: accounts@harborfoods.example", `From: "Fieldwork Supply Co." <office@fieldwork.example>`, "QUO-5 Harbor Foods.pdf", "Floor plan.txt")
	has(t, a.get("/print/quotes/5?pdf=1"), "%PDF-1.4")

	// A role that sees the quotation sees its files. Fulfillment does not.
	a.token = "finance"
	has(t, a.get("/quotes/5"), "Floor plan.txt")
	a.token = "ops"
	a.do("GET", "/attachment/1", "", 404)

	// Every document can be a PDF.
	a.token = "admin"
	for _, path := range []string{"orders/1", "deliveries/1", "invoices/1", "credits/1", "purchases/1", "accounts/1", "banks/1", "tax_returns/1"} {
		has(t, a.get("/print/"+path+"?pdf=1"), "%PDF-1.4", "%%EOF")
	}
}

// The saved workspace is from the version before files and emails. It opens
// with the contacts of sales, and can keep files and write emails.
func TestUpgradeToFiles(t *testing.T) {
	apart(t)
	b, e := os.ReadFile("testdata/before-files.json")
	if e != nil {
		t.Fatal(e)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "state.json")
	if e = os.WriteFile(file, b, 0o600); e != nil {
		t.Fatal(e)
	}
	a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	has(t, a.get("/orders/1"), "Before the upgrade", "No emails about this yet")
	has(t, a.get("/contacts/201"), "elena.brooks@northwind.example")
	// There is no template and no general address yet.
	has(t, a.get("/email?about=quotes/1"), "Quotation QUO-1: Fleet tablets", "Elena Brooks", "Keep email")
	a.attach("orders/1", "note.txt", "Ring twice", 200)
	a.email(200, "about", "quotes/1", "to", "a@b.example", "subject", "Hello", "body", "Hello", "document", "yes")
	a = open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: "app", File: file})
	if a.get("/attachment/1") != "Ring twice" {
		t.Fatal("the file is gone")
	}
	has(t, a.get("/quotes/1"), "QUO-1 Northwind.pdf")
	if _, e = os.Stat(filepath.Join(dir, "files")); e != nil {
		t.Fatal(e)
	}
	a.statementsAgree()
	a.placesAgree()
}

// Many customers get their own statement of the same month at once.
func TestStatementsOfAMonth(t *testing.T) {
	apart(t)
	outbox := t.TempDir()
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), Mailer: &bk.Mailer{Folder: outbox, From: "office@fieldwork.example"}, DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != ""}
	if o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{{Login: "controller", User: 1, Role: "finance", Secret: "finance"}, {Login: "seller", User: 1, Role: "sales", Secret: "sales", Purposes: []string{"sales"}}}
	a := open(t, o)
	a.token = "finance"
	has(t, a.get("/aging"), "Email statements", "Print statements")
	has(t, a.get("/aging/5?period=2026-11"), "about=accounts/5&amp;period=2026-11")
	page := a.get("/email?about=accounts&rows=1,4,5&period=2026-11")
	has(t, page, "Your statement from Fieldwork Supply Co.: November 2026", "Your statement for November 2026 is attached", "November 2026.pdf", `name="period" value="2026-11"`, "about=accounts%2f4&amp;period=2026-11", `<option value="2026-11" selected`)
	has(t, a.get("/app/print/accounts?where=acc_id:eq:1&where=acc_id:eq:4&period=2026-11"), "2 documents", "November 2026")
	a.email(422, "do", "each", "about", "accounts", "rows", "1,4,5", "period", "soon")
	has(t, a.email(200, "do", "each", "about", "accounts", "rows", "1,4,5", "period", "2026-11"), "Northwind", "Orbit Labs", "Arcwell", "period=2026-11")
	has(t, a.get("/accounts/5"), "Your statement from Fieldwork Supply Co.: November 2026", "ACC-5 Arcwell November 2026.pdf")
	var letters []string
	for i := 0; i < 120 && len(letters) < 3; i++ {
		time.Sleep(250 * time.Millisecond)
		letters, _ = filepath.Glob(filepath.Join(outbox, "*.eml"))
	}
	if len(letters) != 3 {
		t.Fatal(len(letters), "statements left")
	}
	for _, name := range letters {
		raw, _ := os.ReadFile(name)
		has(t, string(raw), "November 2026.pdf")
	}
	a.token = "sales"
	without(t, a.get("/email?about=accounts/1&period=2026-11"), "is attached", "November 2026.pdf")
}
