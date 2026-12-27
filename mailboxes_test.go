package erp_test

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Everybody has a mailbox, and sales share one. Only the people in a mailbox
// read it, wherever somebody looks, and the page of a customer says as much as
// the mailbox wants it to.
func TestMailboxes(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), DatabaseURL: os.Getenv("BK_COMMERCE_DB"),
		Mailer: &bk.Mailer{Folder: t.TempDir(), From: "office@fieldwork.example", Incoming: mailSecret}}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	for role, user := range map[string]int{"admin": 1, "sales": 2, "support": 3, "finance": 4, "buyer": 5, "team": 4} {
		x := bk.Identity{Login: role, User: user, Role: role, Secret: role}
		if role == "admin" || role == "sales" || role == "finance" {
			x.Purposes = []string{"sales"}
		}
		o.Identities = append(o.Identities, x)
	}
	a := open(t, o)
	everywhere := func(word string) string {
		q := strings.ReplaceAll(word, " ", "+")
		out := a.get("/app/conversations?view=all") + a.get("/app/conversations?q="+q) + a.get("/app/search?q="+q) + a.get("/api/commands?q="+q) + a.get("/api/conversations") + a.get("/app/inbox")
		return out + a.rpc("tools/call", `{"name":"search_texts","arguments":{"words":"`+word+`"}}`) + a.rpc("tools/call", `{"name":"list_conversations","arguments":{}}`)
	}

	// Priya wrote to a customer. An administrator is not in that mailbox.
	a.token = "buyer"
	has(t, everywhere("usage together"), "Renewal in spring", "look at the usage")
	has(t, a.get("/app/conversations/11"), "look at the usage together", "Leo Hayes")
	for _, role := range []string{"admin", "sales", "support", "finance"} {
		a.token = role
		without(t, everywhere("usage together"), "Renewal in spring", "look at the usage")
		has(t, a.get("/app/mailboxes"), "Mailboxes")
	}
	for _, role := range []string{"sales", "support", "finance"} {
		a.token = role
		a.do("GET", "/app/conversations/11", "", 404)
		a.do("GET", "/api/conversations/11", "", 404)
		a.do("GET", "/app/mailboxes/5", "", 404)
		a.post("/api/mailbox", 404, "do", "done", "id", "11")
	}
	a.token = "admin"
	has(t, a.get("/app/conversations/11"), "belongs to others")
	without(t, a.get("/app/conversations/11")+a.get("/api/conversations/11")+a.get("/export/conversations"), "Renewal in spring", "look at the usage")

	// Nor can one open it from outside. Letting oneself in is heard inside.
	has(t, a.change("mailboxes", 5, "mbx", `"mbx_share":"everything"`, 403), "Only somebody in this mailbox")
	without(t, a.get("/app/mailboxes/5"), `value="everything"`)
	a.do("POST", "/api/mailboxes", `{"mbx_name":"Copy","mbx_address":"PRIYA.Nair@fieldwork.example"}`, 422)
	in := a.add("mailbox_members", `{"mbm_mbx_fk":5,"mbm_usr_fk":1}`)
	a.change("mailbox_members", in, "mbm", `"mbm_active":false`, 200)
	a.token = "buyer"
	has(t, a.get("/app/inbox"), "out of this mailbox")
	has(t, a.get("/app/mailboxes/5"), "Alex Morgan joined, and now reads everything")
	a.token = "admin"
	a.post("/api/mailbox", 404, "do", "done", "id", "11")
	a.do("GET", "/api/discussions?about=conversations/11", "", 404)

	// The page of the customer says that there was contact, and no more.
	has(t, a.get("/app/accounts/6"), "An email", "Priya Nair, ")
	without(t, a.get("/app/accounts/6"), "Renewal in spring", "look at the usage")
	a.token = "buyer"
	a.post("/api/mailbox", 200, "do", "share", "id", "11", "share", "everything")
	a.token = "admin"
	has(t, a.get("/app/accounts/6"), "Renewal in spring", "look at the usage")
	has(t, a.get("/app/conversations/11"), "Shared from the mailbox Priya Nair", "look at the usage together")
	without(t, a.get("/app/conversations/11"), "Your answer", `value="done"`)
	a.email(403, "about", "conversations/11", "to", "leo.hayes@lumenpower.example", "subject", "Hi", "body", "Hi")

	// Nobody takes the settings away from whoever looks after a mailbox.
	has(t, a.change("mailboxes", 5, "mbx", `"mbx_usr_fk":1`, 403), "passes it on")
	has(t, a.get("/app/mailboxes/5"), "Priya Nair looks after it")
	without(t, a.get("/app/mailboxes/5"), `name="mbx_usr_fk"`)
	a.token = "buyer"
	has(t, a.get("/app/mailboxes/5"), `name="mbx_usr_fk"`, `name="mbx_signature"`)
	has(t, a.change("mailboxes", 5, "mbx", `"mbx_usr_fk":2`, 403), "has to be in it")
	a.token = "admin"
	box := a.add("mailboxes", `{"mbx_name":"Yard","mbx_address":"yard@fieldwork.example","mbx_usr_fk":5}`)
	a.token = "buyer"
	has(t, a.get(fmt.Sprintf("/app/mailboxes/%d", box)), "Priya Nair (you)")
	a.change("mailboxes", box, "mbx", `"mbx_usr_fk":null`, 200)
	a.change("mailboxes", box, "mbx", `"mbx_name":"Mine"`, 403)

	// Taking somebody out first does not lock them out for good.
	a.token = "admin"
	in = a.memberOf(5, 5)
	a.change("mailbox_members", in, "mbm", `"mbm_active":false`, 200)
	me := a.memberOf(5, 1)
	a.change("mailbox_members", me, "mbm", `"mbm_active":true`, 200)
	has(t, a.change("mailboxes", 5, "mbx", `"mbx_usr_was_fk":null,"mbx_usr_fk":1`, 200), `"mbx_usr_was_fk":5`)
	a.change("mailbox_members", in, "mbm", `"mbm_active":true`, 200)
	a.token = "buyer"
	has(t, a.get("/app/mailboxes/5"), "Alex Morgan changed who looks after this mailbox: Alex Morgan", "Choose yourself to take it back", `name="mbx_signature"`)
	a.change("mailboxes", 5, "mbx", `"mbx_signature":"Priya"`, 200)
	has(t, a.change("mailboxes", 5, "mbx", `"mbx_usr_fk":5`, 200), `"mbx_usr_was_fk":null`)
	a.token = "admin"
	has(t, a.change("mailboxes", 5, "mbx", `"mbx_usr_fk":1`, 403), "passes it on")
	a.change("mailbox_members", me, "mbm", `"mbm_active":false`, 200)

	// Nobody but an administrator decides which address arrives where.
	a.token = "sales"
	a.change("mailboxes", 2, "mbx", `"mbx_signature":"Maya"`, 200)
	for _, values := range []string{`"mbx_address":"priya.nair@fieldwork.example"`, `"mbx_private":false`, `"mbx_seen":"1:1"`} {
		a.change("mailboxes", 2, "mbx", values, 422)
	}
	has(t, a.change("mailboxes", 6, "mbx", `"mbx_name":"Mine"`, 403), "Only whoever looks after the mailbox")
	a.do("POST", "/api/mailboxes", `{"mbx_name":"Trap","mbx_address":"trap@fieldwork.example"}`, 403)
	a.do("POST", "/api/mailbox_members", `{"mbm_mbx_fk":5,"mbm_usr_fk":2}`, 403)
	a.do("POST", "/api/conversations", `{"cnv_mbx_fk":2,"cnv_name":"No","cnv_last":"2026-12-23T10:00:00Z"}`, 403)
	a.do("PATCH", "/api/conversations/8", `{"cnv_version":1,"cnv_name":"No"}`, 403)

	// An email arrives in both mailboxes, and each goes its own way.
	letter := func(to, subject, key, answers, text string) {
		t.Helper()
		a.letterTo("Vera Stone <vera.stone@arcwell.example>", to, subject, key, answers, text, 200)
	}
	letter("maya.chen@fieldwork.example, sales@fieldwork.example", "Ladders", "v1", "", "Do you also sell ladders?")
	has(t, a.get("/app/conversations"), "Ladders", "Fieldwork Sales", "Maya Chen", "data-unread")
	a.token = "support"
	if page := a.get("/app/conversations"); strings.Count(page, "<strong>Ladders</strong>") != 1 {
		t.Error("support sees the wrong copies")
	}
	a.token = "sales"
	mine := a.last("conversations", "cnv") - 1
	about := fmt.Sprintf("conversations/%d", mine)
	a.holds("conversations", mine, map[string]any{"cnv_mbx_fk": 2, "cnv_unread": true, "cnv_with": "Vera Stone"})
	a.email(200, "about", about, "to", "vera.stone@arcwell.example", "subject", "Re: Ladders", "body", "Not yet.", "after", "done")
	a.holds("conversations", mine, map[string]any{"cnv_state": "done", "cnv_unread": false, "cnv_ours": true, "cnv_start": "Not yet."})
	letter("maya.chen@fieldwork.example", "Re: Ladders", "v2", "v1@test.example", "What a pity.")
	a.holds("conversations", mine, map[string]any{"cnv_state": "open", "cnv_unread": true, "cnv_start": "What a pity."})
	a.post("/api/mailbox", 200, "do", "later", "id", fmt.Sprint(mine), "until", "tomorrow")
	without(t, a.get("/app/conversations?box=2"), "What a pity")
	has(t, a.get("/app/conversations?box=2&view=later"), "What a pity")
	a.post("/api/mailbox", 200, "do", "link", "id", fmt.Sprint(mine), "about", "ACC-5")
	has(t, a.get("/app/accounts/5"), "Ladders", "What a pity")

	// A new email, and what a stranger puts into one, stay text.
	letter("sales@fieldwork.example", `<img src=x onerror=alert(1)> {{.}}`, "v3", "", `<script>alert(1)</script> {{range rows "users"}}x{{end}}`)
	without(t, a.get("/app/conversations?view=all")+a.get(fmt.Sprintf("/app/conversations/%d", a.last("conversations", "cnv"))), "<img src=x", "<script>alert")
	a.post("/api/emails", 200, "do", "send", "box", "2", "to", "Zoe Ash <zoe@acme.example>", "subject", "Hello", "body", "Hi Zoe")
	has(t, a.get("/app/conversations?view=waiting"), "Zoe Ash", "Hi Zoe")
	a.post("/api/emails", 403, "do", "send", "box", "5", "to", "zoe@acme.example", "subject", "Hello", "body", "Hi Zoe")

	// What somebody deletes is in no list and on no page of a customer, until
	// they bring it back.
	a.token = "support"
	a.post("/api/mailbox", 200, "do", "trash", "id", "13")
	without(t, a.get("/app/conversations?view=all")+a.get("/app/conversations?view=done")+a.get("/app/conversations"), "Do you deliver to Norway?")
	without(t, a.get("/app/conversations?q=Norway"), "Do you deliver to Norway?")
	has(t, a.get("/app/conversations?view=trash"), "Do you deliver to Norway?", "Back to the inbox")
	has(t, a.get("/app/conversations/13?view=trash"), "<strong>Deleted</strong>", "Back to the inbox")
	a.post("/api/mailbox", 200, "do", "open", "id", "13")
	has(t, a.get("/app/conversations"), "Do you deliver to Norway?")
	a.do("GET", "/api/email_copies", "", 404)

	// Whoever leaves a mailbox reads nothing of it any more.
	a.token = "support"
	has(t, a.get("/app/conversations/13"), "Do you deliver to Norway?")
	a.token = "admin"
	a.change("mailbox_members", 8, "mbm", `"mbm_active":false`, 200)
	a.token = "support"
	without(t, a.get("/app/conversations")+a.get("/app/conversations?view=all"), "Do you deliver to Norway?")
	a.email(404, "about", "conversations/13", "to", "nils.aker@fjordline.example", "subject", "Hi", "body", "Hi")
}

// memberOf finds the row that lets a person into a mailbox.
func (a *suite) memberOf(box, user int) int {
	a.t.Helper()
	var rows []map[string]any
	if e := json.Unmarshal([]byte(a.get("/api/mailbox_members")), &rows); e != nil {
		a.t.Fatal(e)
	}
	for _, x := range rows {
		if x["mbm_mbx_fk"] == float64(box) && x["mbm_usr_fk"] == float64(user) {
			return int(x["mbm_id"].(float64))
		}
	}
	a.t.Fatal("not in the mailbox", box, user)
	return 0
}
