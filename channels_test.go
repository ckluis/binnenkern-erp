package erp_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Every role talks in channels and direct messages. Of a record that somebody
// shares, each sees and does what their role allows.
func TestChannels(t *testing.T) {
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
	raw, e := os.ReadFile("app/app.json")
	if e != nil {
		t.Fatal(e)
	}
	var app struct {
		Policies map[string]struct{ Pages []string }
	}
	if e = json.Unmarshal(raw, &app); e != nil {
		t.Fatal(e)
	}
	users := map[string]int{"sales": 1, "fulfillment": 2, "buyer": 3, "finance": 4, "cashier": 5}
	for role := range app.Policies {
		user := users[role]
		if user == 0 {
			user = 2
		}
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: user, Role: role, Secret: role})
	}
	o.Identities = append(o.Identities, bk.Identity{Login: "root", User: 5, Role: "admin", Secret: "root"})
	a := open(t, o)

	// The pages open for every role, with the public channels and without the
	// private one and the conversation of two others.
	for role, p := range app.Policies {
		a.token = role
		if users[role] > 0 && len(p.Pages) > 0 {
			has(t, a.get("/channels"), "General", "New channel")
			has(t, a.get("/channels/2"), "Summit Works", "2 answers")
		}
		if role != "sales" && role != "cashier" && users[role] != 4 {
			a.do("GET", "/api/channels/4", "", 404)
			a.do("GET", "/api/channels/5", "", 404)
			without(t, a.get("/api/channels")+a.get("/api/discussions?about=channels/1"), "ten minutes", "Leadership")
		}
	}
	// The administrator does not read what two others write to each other.
	a.token = "root"
	has(t, a.get("/channels/5"), "belongs to others")
	without(t, a.get("/channels/5")+a.get("/channels"), "ten minutes", "Alex Morgan, Noah Patel")
	a.do("GET", "/api/discussions?about=channels/5", "", 404)
	a.do("POST", "/api/channel_members", `{"cmb_chn_fk":5,"cmb_usr_fk":5}`, 422)

	// A purchase in a direct message shows its state and what this reader can do.
	a.token = "sales"
	a.talk(404, "do", "post", "to", "users/4", "record", "purchases/7", "text", "What is this?")
	a.token = "buyer"
	var said struct{ About string }
	if e = json.Unmarshal([]byte(a.talk(200, "do", "post", "to", "users/4", "record", "purchases/7", "text", "Can you look at the price?")), &said); e != nil {
		t.Fatal(e)
	}
	a.token = "finance"
	page := a.get("/" + said.About)
	has(t, page, "Racking for the winter", "Requested", "/api/actions/approve_purchase", "$22,900")
	a.do("POST", "/api/actions/approve_purchase", `{"id":7,"version":1}`, 200)
	page = a.get("/" + said.About)
	has(t, page, "Approved")
	without(t, page, "/api/actions/approve_purchase")

	// In a channel the same number stays closed to who may not open the record.
	a.token = "cashier"
	page = a.get("/channels/3")
	has(t, page, "PUR-7", "Your role does not open this record")
	without(t, page, "Racking for the winter", "$22,900")

	// The record says where it was talked about, and only to who reads it there.
	a.token = "fulfillment"
	page = a.get("/purchases/7")
	has(t, page, "Share this in a channel", "Warehouse")
	without(t, page, "Can you look at the price?")

	// A new private channel is found by its members only.
	a.token = "fulfillment"
	var made map[string]any
	if e = json.Unmarshal([]byte(a.do("POST", "/api/channels", `{"chn_name":"Winter plan","chn_private":true}`, 200)), &made); e != nil {
		t.Fatal(e)
	}
	room := fmt.Sprintf("channels/%v", made["chn_id"])
	a.talk(200, "do", "post", "to", room, "text", "Only for us")
	a.token = "buyer"
	a.do("GET", "/"+room, "", 404)
	a.token = "fulfillment"
	a.talk(200, "do", "invite", "about", room, "person", "3")
	a.token = "buyer"
	if page = a.get("/" + room); !strings.Contains(page, "Only for us") {
		t.Fatal("somebody who was added does not read the channel")
	}
}

// Files go with a message, a message can be pinned for everybody, and both stay
// with the people of the conversation.
func TestFilesAndPinsInAChat(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "sales", User: 2, Role: "sales", Secret: "sales"}}
	a := open(t, o)
	send := func(who string, status int, fields map[string]string, files ...string) string {
		t.Helper()
		a.token = who
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		for k, v := range fields {
			w.WriteField(k, v)
		}
		for i := 0; i < len(files); i += 2 {
			p, _ := w.CreateFormFile("file", files[i])
			io.WriteString(p, files[i+1])
		}
		w.Close()
		return a.form("/api/discussions", w.FormDataContentType(), &b, status)
	}
	send("sales", 200, map[string]string{"about": "channels/1", "text": ""}, "plan.txt", "The plan", "prices.csv", "a,b")
	page := a.get("/app/channels/1")
	// Everybody is in General, so there is nobody to choose.
	has(t, page, "Everybody is in this channel already.")
	without(t, page, "Choose a colleague")
	has(t, a.get("/app/channels/2"), "Choose a colleague")
	has(t, page, `class="sentfiles"`, "plan.txt", "Files sent here", "Pin for everybody")
	var said struct{ Last int }
	if e := json.Unmarshal([]byte(a.get("/api/discussions?about=channels/1")), &said); e != nil {
		t.Fatal(e)
	}
	a.post("/api/discussions", 200, "do", "pin", "id", fmt.Sprint(said.Last))
	has(t, a.get("/app/channels/1"), "1 pinned", "Show in place")
	send("sales", 200, map[string]string{"about": "accounts/6", "text": "The signed order"}, "order.txt", "Signed")
	has(t, a.get("/app/accounts/6"), "The signed order", "order.txt")

	// A page of a record renews as a whole after somebody wrote there.
	for _, path := range []string{"accounts/6", "leads/1", "projects/1", "issues/1"} {
		a.token = "admin"
		if text := a.get("/app/" + path); strings.Contains(text[strings.Index(text, `id="content"`):], "data-region=") {
			t.Error(path, "renews only a part of itself")
		}
	}
}
