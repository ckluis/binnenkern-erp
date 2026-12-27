package erp_test

import (
	"os"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Everybody finds and judges the published articles. Those who write them see
// drafts too, and support answers customers with them.
func TestArticles(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	for i, role := range []string{"team", "support", "buyer", "finance", "cashier"} {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: i + 1, Role: role, Secret: role})
	}
	a := open(t, o)

	// Readers get what was published, and nothing of a draft.
	for _, role := range []string{"team", "finance", "cashier"} {
		a.token = role
		has(t, a.get("/articles"), "How can we help?", "Devices", "A tablet does not charge in the dock", "Who may give a discount")
		without(t, a.get("/articles")+a.get("/articles?scope=draft"), "Swap a label printer", "New article", "Drafts <b>")
		has(t, a.get("/articles?q=contacts"), "A tablet does not charge in the dock", "/articles/2#p-")
		without(t, a.get("/articles?q=fingernail"), "Swap a label", "/articles/8")
		without(t, a.get("/articles?q=45+minutes"), "/articles/2#p-")
		page := a.get("/articles/2")
		has(t, page, "30 minutes", "dust on the contacts")
		asks, note := "Did this help?", ""
		if role == "finance" {
			asks, note = "You said this did not help.", "Say how long to wait"
		}
		has(t, page, asks, note)
		without(t, page, "45 minutes", "data-text=", ">Publish", "Used in issues")
		if note == "" {
			without(t, page, "Say how long to wait")
		}
		a.do("GET", "/articles/8", "", 404)
		a.do("GET", "/api/articles/8", "", 404)
		a.do("GET", "/api/texts?about=articles/8", "", 404)
		a.do("POST", "/api/texts", `{"about":"articles/2","steps":[{"key":"zzzzzz","kind":"text","text":"No"}]}`, 403)
		a.do("POST", "/api/articles", `{"art_name":"Mine"}`, 403)
		a.do("POST", "/api/article_uses", `{"aus_art_fk":1,"aus_iss_fk":1}`, 403)
	}

	// One vote each, which its owner can change.
	a.token = "finance"
	a.do("POST", "/api/article_votes", `{"avt_art_fk":1,"avt_yes":true}`, 200)
	has(t, a.get("/articles/1"), "You said this helped.")
	a.do("POST", "/api/article_votes", `{"avt_art_fk":1,"avt_yes":false}`, 422)
	a.token = "team"
	has(t, a.get("/articles/1"), "Did this help?")

	// Support writes, publishes and takes offline.
	a.token = "support"
	has(t, a.get("/articles"), "Drafts <b>1</b>", "New article")
	has(t, a.get("/articles?scope=draft"), "Swap a label printer")
	has(t, a.get("/articles?q=fingernail"), "/articles/8#p-")
	has(t, a.get("/articles/2"), "45 minutes", "Publish changes", "Changed</span>", "Say how long to wait", `data-text="articles/2"`)
	has(t, a.get("/articles/2?as=reader"), "30 minutes", "Back to writing")
	without(t, a.get("/articles/2?as=reader"), "45 minutes")
	without(t, a.get("/articles/1"), "Publish changes")
	// What support changes stays with the writers until it is published, also in
	// the record itself and its history.
	a.do("POST", "/api/texts", `{"about":"articles/2","steps":[{"key":"hushhush","kind":"text","text":"Hushed words"}]}`, 200)
	a.token = "cashier"
	without(t, a.do("GET", "/api/articles/2", "", 200)+a.do("GET", "/api/articles", "", 200)+a.get("/articles/2"), "Hushed", "45 minutes")
	a.token = "support"
	a.do("POST", "/api/texts", `{"about":"articles/8","do":"publish"}`, 200)
	a.token = "team"
	has(t, a.get("/articles?q=fingernail"), "/articles/8#p-")
	has(t, a.get("/articles/8"), "fingernail")
	a.token = "support"
	a.do("POST", "/api/texts", `{"about":"articles/8","do":"withdraw"}`, 200)
	a.token = "team"
	a.do("GET", "/articles/8", "", 404)

	// The issue offers what fits. Only what customers may read goes in the answer.
	a.token = "support"
	page := a.get("/issues/1")
	block := page[strings.Index(page, "issuearticles"):]
	block = block[:strings.Index(block, "</section>")]
	has(t, block, "A gateway loses its connection", "Put in answer", `data-into="answer-1-`, "Press the power plug in")
	without(t, block, "**", "Swap a label printer")
	a.do("POST", "/api/article_uses", `{"aus_art_fk":1,"aus_iss_fk":1}`, 200)
	a.do("POST", "/api/article_uses", `{"aus_art_fk":1,"aus_iss_fk":1}`, 422)
	has(t, a.get("/issues/1"), "Used here")
	has(t, a.get("/articles/1"), "Used in issues", "Gateway on the roof")
	a.token = "team"
	without(t, a.get("/articles/1"), "Used in issues")
}
