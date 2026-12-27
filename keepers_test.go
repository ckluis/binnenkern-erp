package erp_test

import (
	"fmt"
	"os"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// An open channel belongs to whoever looks after it, and a team to its
// members. Everybody else uses them and changes nothing about them.
func TestKeepers(t *testing.T) {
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
	for role, user := range map[string]int{"admin": 1, "project_manager": 2, "support": 3, "team": 4, "fulfillment": 5} {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: user, Role: role, Secret: role})
	}
	a := open(t, o)

	// Everybody talks in General, and only its keeper changes it.
	for _, role := range []string{"project_manager", "support", "team", "fulfillment"} {
		a.token = role
		for _, values := range []string{`"chn_name":"Taken over"`, `"chn_archived":true`, `"chn_private":true`, `"chn_usr_fk":2`} {
			has(t, a.change("channels", 1, "chn", values, 403), "Only whoever looks after the channel")
		}
		page := a.get("/app/channels/1")
		has(t, page, "Alex Morgan looks after this channel")
		without(t, page, "Change channel", `name="chn_archived"`)
	}
	a.token = "support"
	id := a.add("channels", `{"chn_name":"Repairs"}`)
	a.holds("channels", id, map[string]any{"chn_usr_fk": 3})
	has(t, a.get(fmt.Sprintf("/app/channels/%d", id)), "Change channel", `name="chn_archived"`)
	a.change("channels", id, "chn", `"chn_name":"Repairs and parts"`, 200)
	a.token = "team"
	a.change("channels", id, "chn", `"chn_archived":true`, 403)
	// The keeper hands it over, and has no say after that.
	a.token = "support"
	a.change("channels", id, "chn", `"chn_usr_fk":4`, 200)
	a.change("channels", id, "chn", `"chn_archived":true`, 403)
	a.token = "team"
	a.change("channels", id, "chn", `"chn_archived":true`, 200)
	a.token = "admin"
	a.change("channels", id, "chn", `"chn_archived":false`, 200)

	// The team role is in team 1 and not in team 2.
	a.do("PATCH", "/api/teams/2", fmt.Sprintf(`{"tem_version":%v,"tem_triage":true}`, a.row("teams", 2)["tem_version"]), 200)
	a.token = "support"
	a.token = "team"
	ask := a.add("tasks", `{"tsk_name":"Please look at this","tsk_tem_fk":2,"tsk_stage":"To do"}`)
	a.holds("tasks", ask, map[string]any{"tsk_stage": "Triage"})
	for _, name := range []string{"accept_work", "later_work", "decline_work"} {
		has(t, a.does(name, "tasks", ask, "", 403), "Only members of the team decide")
	}
	a.change("tasks", ask, "tsk", `"tsk_stage":"To do"`, 403)
	has(t, a.change("teams", 2, "tem", `"tem_name":"Mine now"`, 403), "Only members of the team")
	a.do("POST", "/api/team_members", `{"tmb_tem_fk":2,"tmb_usr_fk":4}`, 403)
	a.do("POST", "/api/states", `{"tst_tem_fk":2,"tst_name":"Mine","tst_kind":"To do","tst_place":9}`, 403)
	page := a.get("/app/teams/2")
	has(t, page, "You are not in this team")
	without(t, a.get("/app/teams/2?tab=setup"), "Take out of the team")
	a.change("teams", 1, "tem", `"tem_note":"We build the product."`, 200)
	// A team of their own starts with its maker in it.
	mine := a.add("teams", `{"tem_name":"Tools"}`)
	a.change("teams", mine, "tem", `"tem_note":"Small helpers."`, 200)
	a.token = "project_manager"
	a.does("accept_work", "tasks", ask, "", 200)
	a.change("teams", 2, "tem", `"tem_note":"Plans every team."`, 200)

	a.token = "support"
	box := a.add("folders", `{"fld_name":"How we repair"}`)
	a.token = "team"
	has(t, a.change("folders", box, "fld", `"fld_private":true`, 403), "Only whoever looks after the folder")
}
