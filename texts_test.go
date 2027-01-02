package erp_test

import (
	"encoding/json"
	"os"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// An administrator corrects a text, adds a language and names what the company
// made itself in it. People read it at once.
func TestOwnTexts(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, FixedPages: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != ""}
	if o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	for _, x := range []struct{ login, role, locale string }{{"admin", "admin", "en-US"}, {"anna", "sales", "nl-NL"}, {"kurt", "sales", "de-DE"}, {"baas", "admin", "nl-NL"}} {
		o.Identities = append(o.Identities, bk.Identity{Login: x.login, User: 1, Role: x.role, Secret: x.login, Preferences: bk.Preferences{Locale: x.locale}})
	}
	a := open(t, o)
	as := func(who, path string) string {
		t.Helper()
		a.token = who
		defer func() { a.token = "admin" }()
		return a.get(path)
	}
	a.token = "admin"
	send := func(status int, in map[string]string) string {
		t.Helper()
		raw, _ := json.Marshal(in)
		return a.do("POST", "/api/translations", string(raw), status)
	}
	save := func(lang, text, words string) {
		t.Helper()
		send(200, map[string]string{"op": "save", "language": lang, "text": text, "words": words})
	}
	has(t, as("anna", "/accounts"), "Klanten")
	save("nl", "Accounts", "Relaties")
	has(t, as("anna", "/accounts"), "Relaties")
	without(t, as("admin", "/accounts"), "Relaties")

	send(200, map[string]string{"op": "add", "locale": "de-DE"})
	has(t, a.get("/languages"), "Deutsch", "People cannot choose it yet", "Translate")
	has(t, a.get("/languages?in=de&show=missing"), "Let people choose it", "What is missing (CSV)", "data-text=")
	save("de", "Accounts", "Kunden")
	without(t, as("kurt", "/accounts"), "Kunden")
	send(200, map[string]string{"op": "on", "language": "de"})
	has(t, as("kurt", "/accounts"), "Kunden", "Messages")

	a.do("POST", "/api/own-lists", `{"op":"add","name":"Vehicles","one":"Vehicle","icon":"stock","place":"Projects","roles":{"sales":"write"}}`, 200)
	a.do("POST", "/api/own-fields", `{"op":"add","resource":"accounts","kind":"text","label":"House mark","listed":true}`, 200)
	has(t, a.get("/languages?in=nl&show=own"), "Vehicles", "House mark")
	save("nl", "Vehicles (own)", "Voertuigen")
	save("nl", "House mark (own)", "Huismerk")
	has(t, as("anna", "/accounts"), "Voertuigen", "Huismerk")
	has(t, as("anna", "/accounts/1"), "Huismerk")
	has(t, as("admin", "/accounts"), "Vehicles", "House mark")
	has(t, as("baas", "/own_lists"), "Vehicles", "Voertuigen")
	has(t, a.get("/languages?in=nl&show=changed"), "Relaties", "Voertuigen", "Back to “Klanten”")

	// The page is for administrators.
	a.token = "anna"
	a.do("GET", "/languages", "", 404)
	send(403, map[string]string{"op": "save", "language": "nl", "text": "Accounts", "words": "Iets"})
	a.do("GET", "/api/own_texts", "", 404)
	without(t, a.get("/home"), `href="/languages"`)
}
