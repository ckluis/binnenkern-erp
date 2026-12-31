package erp_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Everybody draws. A private folder and a record keep their canvases to whoever
// can open them, and a card shows a record only to people who may read it.
func TestCanvases(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != ""}
	for role, user := range map[string]int{"admin": 1, "project_manager": 2, "team": 4, "buyer": 5} {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: user, Role: role, Secret: role})
	}
	if o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	a := open(t, o)
	drawn := func(id int) string { return a.get(fmt.Sprintf("/api/canvas?about=canvases/%d", id)) }
	draw := func(id, status int, steps string) string {
		return a.do("POST", "/api/canvas", fmt.Sprintf(`{"about":"canvases/%d","steps":[%s]}`, id, steps), status)
	}
	everywhere := func(word string) string {
		q := strings.ReplaceAll(word, " ", "+")
		return a.get("/app/canvases") + a.get("/app/canvases?q="+q) + a.get("/app/search?q="+q) + a.get("/api/commands?q="+q) + a.get("/api/canvases")
	}

	a.token = "team"
	// Pieces have no list of their own beside their canvas.
	a.do("GET", "/api/pieces", "", 404)

	// A canvas in a private folder.
	has(t, a.get("/app/canvases?folder=3"), "Who does what in 2027")
	has(t, everywhere("train Noah"), "Who does what in 2027", "/canvases/5#k-")
	for _, role := range []string{"project_manager", "buyer"} {
		a.token = role
		without(t, everywhere("train Noah")+a.get("/app/canvases?folder=3"), "Who does what in 2027", "/canvases/5", "do we train")
		a.do("GET", "/app/canvases/5", "", 404)
		a.do("GET", "/api/canvas?about=canvases/5", "", 404)
		draw(5, 404, `{"key":"zzzzzz01","kind":"note","text":"No"}`)
	}

	// One about an account goes with the account.
	a.token = "admin"
	has(t, a.get("/app/accounts/2"), "Who decides at Harbor Foods", "+ Canvas")
	has(t, drawn(3), "Harbor Foods", "signs above 50,000")
	a.token = "buyer"
	a.do("GET", "/app/canvases/3", "", 404)
	without(t, everywhere("signs above"), "Who decides at Harbor", "signs above 50")

	// A new one starts with what is on a template, which stays as it is.
	a.token = "project_manager"
	a.token = "admin"
	if office := a.add("canvases", `{"cvs_name":"Of the office","cvs_cvs_from_fk":6}`); drawn(office) == drawn(1) || len(drawn(office)) < 300 {
		t.Error("an administrator starts with", drawn(office))
	}
	a.token = "project_manager"
	mine := a.add("canvases", `{"cvs_name":"After the move","cvs_cvs_from_fk":6}`)
	a.holds("canvases", mine, map[string]any{"cvs_usr_owner_fk": 2, "cvs_template": false})
	has(t, drawn(mine), "What went well", "What we try next")
	draw(mine, 200, `{"key":"monday01","kind":"note","text":"The ramp was icy","x":0,"y":0,"w":200,"h":120},{"key":"monday02","kind":"record","record":"accounts/2","x":300,"y":0,"w":280,"h":120},{"key":"monday03","kind":"line","from":"monday01","to":"monday02"}`)
	has(t, everywhere("ramp was icy"), "After the move", fmt.Sprintf("/canvases/%d#k-monday01", mine))
	without(t, drawn(6), "icy")

	// The card of an account tells a buyer nothing but its number.
	a.token = "buyer"
	seen := drawn(mine)
	has(t, seen, "The ramp was icy", "ACC-2")
	without(t, seen, "Harbor Foods")
	draw(mine, 200, `{"key":"monday01","text":"The ramp was very icy","was":"The ramp was icy"}`)
	draw(mine, 404, `{"key":"monday04","kind":"record","record":"accounts/3","x":0,"y":300,"w":280,"h":120}`)
	a.token = "project_manager"
	has(t, drawn(mine), "very icy", "Harbor Foods")

	// Somebody draws by hand, and people talk about one piece. A buyer who reads
	// what was said about the card learns its number and no more.
	draw(mine, 200, `{"key":"monday05","kind":"pen","path":"0,0 500,900 1000,0","look":"large","x":0,"y":300,"w":200,"h":80},{"key":"monday03","look":"curved dashed"}`)
	has(t, drawn(mine), `"path":"0,0 500,900 1000,0"`, `"look":"curved dashed"`)
	about := fmt.Sprintf("canvases/%d", mine)
	a.talk(200, "about", about, "text", "Ask them on Monday", "passage", "monday02", "quote", "Harbor Foods")
	a.talk(200, "about", about, "text", "Who spreads the salt?", "passage", "monday01")
	a.token = "buyer"
	page := a.get("/app/" + about)
	has(t, page, `data-passage="monday02" data-quote="ACC-2"`, `data-quote="The ramp was very icy"`, "Ask them on Monday", "Show on the canvas", "data-canvas-picture")
	without(t, page, "Harbor Foods")
	a.token = "project_manager"
	draw(mine, 200, `{"key":"monday01","do":"remove","was":"The ramp was very icy"}`)
	has(t, a.get("/app/"+about), "no longer on the canvas")

	// Out of the way, and read only.
	a.change("canvases", mine, "cvs", `"cvs_archived":true`, 200)
	without(t, a.get("/app/canvases"), "After the move")
	has(t, a.get("/app/canvases?scope=archive"), "After the move")
	has(t, a.get(fmt.Sprintf("/app/canvases/%d", mine)), `data-fixed="yes"`)
}
