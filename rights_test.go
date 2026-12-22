package erp_test

import (
	"os"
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
