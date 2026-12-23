package erp_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// app/rights.txt says what every role may do and what holds an action back. A
// change of the rules changes that list in the same commit, where a reviewer
// sees it.
func TestRights(t *testing.T) {
	apart(t)
	a, e := bk.Open(bk.Options{Dir: "app", CheckOnly: true})
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	saved, e := os.Open("app/rights.txt")
	if e != nil {
		t.Fatal(e)
	}
	defer saved.Close()
	changes, e := a.CompareRights(saved)
	if e != nil {
		t.Fatal(e)
	}
	if len(changes) > 0 {
		t.Fatalf("the rights changed. If that is meant, save them again with\n  go run ../binnenkern/cmd/binnenkern rights -app app -save app/rights.txt\n%s", strings.Join(changes, "\n"))
	}
}

// Whoever may write emails about a record can open the page to write them.
func TestEmailRightsHaveTheirPage(t *testing.T) {
	raw, e := os.ReadFile("app/app.json")
	if e != nil {
		t.Fatal(e)
	}
	var app struct {
		Policies map[string]struct{ Pages, Email []string }
	}
	if e = json.Unmarshal(raw, &app); e != nil {
		t.Fatal(e)
	}
	n := 0
	for role, p := range app.Policies {
		if len(p.Email) == 0 {
			continue
		}
		if n++; !slices.Contains(p.Pages, "email") {
			t.Errorf("%s writes emails about %v and cannot open the page for it", role, p.Email)
		}
	}
	if n < 5 {
		t.Fatalf("only %d roles write emails", n)
	}
}
