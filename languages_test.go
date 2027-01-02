package erp_test

import (
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Every text has its Dutch, and what the ERP fills in is in both.
func TestDutchIsComplete(t *testing.T) {
	apart(t)
	a, e := bk.Open(bk.Options{Dir: "app", CheckOnly: true})
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	if missing, unused := a.Untranslated("nl"); len(missing)+len(unused) > 0 {
		t.Errorf("app/languages/nl.json lacks %d texts: %.800q\nand has %d that are not there any more: %.800q", len(missing), missing, len(unused), unused)
	}
	var texts map[string]string
	raw, e := os.ReadFile("app/languages/nl.json")
	if e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal(raw, &texts); e != nil {
		t.Fatal(e)
	}
	gap := regexp.MustCompile(`\{[^{}]*\}`)
	for _, text := range slices.Sorted(maps.Keys(texts)) {
		want, got := gap.FindAllString(text, -1), gap.FindAllString(texts[text], -1)
		slices.Sort(want)
		slices.Sort(got)
		if !slices.Equal(slices.Compact(want), slices.Compact(got)) {
			t.Errorf("%q fills in something else than %q", texts[text], text)
		}
	}
}

// A colleague reads the pages in Dutch. A customer gets paper and emails in
// the language of the customer, whoever sends them.
func TestDutch(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), Mailer: &bk.Mailer{Folder: t.TempDir(), From: "office@fieldwork.example"}, DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != "",
		Identities: []bk.Identity{{Login: "alex", User: 1, Role: "admin", Secret: "alex"}, {Login: "maya", User: 2, Role: "admin", Secret: "maya"}}}
	if o.DatabaseURL != "" {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	a := open(t, o)
	a.token = "alex"
	english := a.get("/works/1")
	has(t, english, `lang="en"`, "Hours", "8.8")
	a.do("PATCH", "/api/users/1", `{"usr_version":`+a.version("users", 1, "usr")+`,"usr_language":"nl-NL"}`, 200)

	has(t, a.get("/home"), `lang="nl"`, "Rapporten", "Hallo Alex")
	work := a.get("/works/1")
	has(t, work, "Uren", "8,8", "Materialen")
	without(t, work, ">8.8", ">Hours<")
	has(t, a.get("/timesheet"), "Uren opslaan")
	has(t, a.get("/calendar?view=month"), "december 2026")
	a.token = "maya"
	has(t, a.get("/works/1"), `lang="en"`, "Hours", "8.8")

	// Paper follows the customer.
	a.token = "alex"
	paper := a.get("/print/invoices/1")
	has(t, paper, `lang="en"`, "Invoice date")
	without(t, paper, "Factuur")
	a.do("PATCH", "/api/accounts/4", `{"acc_version":`+a.version("accounts", 4, "acc")+`,"acc_language":"nl-NL"}`, 200)
	for _, who := range []string{"alex", "maya"} {
		a.token = who
		paper = a.get("/print/invoices/1")
		has(t, paper, `lang="nl"`, "Factuurdatum", "05-12-2026")
		without(t, paper, "Invoice date")
	}
	letter := a.get("/email?about=invoices/1")
	if !strings.Contains(letter, "Beste") || !strings.Contains(letter, "Met vriendelijke groet") {
		t.Errorf("the email is not in Dutch: %.600s", letter[max(0, strings.Index(letter, "<textarea")):])
	}
}
