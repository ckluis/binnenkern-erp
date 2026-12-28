package erp_test

import (
	"os"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// An administrator sets up signing in at a mail provider, and only the people
// in a mailbox get the button for it.
func TestMailboxSignInPages(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), Address: "http://localhost", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != "", Accounts: true,
		MailAddresses: map[string]string{"google": "http://127.0.0.1:1", "microsoft": "http://127.0.0.1:1"}}
	if o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	inDatabase(&o)
	x, e := bk.Open(o)
	if e != nil {
		t.Fatal(e)
	}
	defer x.Close()
	person := func(name, role string, user int) *customer {
		t.Helper()
		link, e := x.Invite(name, role, user)
		if e != nil {
			t.Fatal(e)
		}
		_, key, _ := strings.Cut(link, "?key=")
		c := &customer{t: t, h: x.Handler(), cookies: map[string]string{}}
		c.do("POST", "/app/join", 200, "key", key, "password", quietWords)
		c.do("POST", "/app/login", 303, "login", name, "password", quietWords)
		return c
	}
	alex, maya := person("alex@localhost.test", "admin", 1), person("maya@localhost.test", "sales", 2)

	has(t, maya.do("GET", "/app/mailboxes/2", 200), "Where the emails come from", "An administrator can set up signing in")
	without(t, maya.do("GET", "/app/mailboxes", 200), "Client secret", "gmail.readonly")
	has(t, alex.do("GET", "/app/mailboxes", 200), "http://localhost/api/mailbox/google", "http://localhost/api/mailbox/microsoft", "gmail.readonly", "Mail.Read", "Not set up")
	maya.do("POST", "/api/mailbox/google", 403, "do", "app", "client", "client-of-us", "secret", "secret-of-us")
	alex.do("POST", "/api/mailbox/google", 303, "do", "app", "client", "client-of-us", "secret", "secret-of-us")
	page := alex.do("GET", "/app/mailboxes", 200)
	has(t, page, "client-of-us", "Set up")
	// The mailbox of somebody else is not theirs to connect.
	other := alex.do("GET", "/app/mailboxes/2", 200)
	has(t, other, "Only somebody in this mailbox can sign in for it")
	without(t, page+other, "secret-of-us", "Sign in with Google<")
	page = maya.do("GET", "/app/mailboxes/2", 200)
	has(t, page, "Sign in with Google<", "Only read", `value="false" checked`, "the last 3 days", "data-away")
	without(t, page, "Sign in with Microsoft<", "secret-of-us")
}
