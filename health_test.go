package erp_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

type deskHouse struct {
	*testing.T
	h  http.Handler
	db *sql.DB
}

// deskOf opens a desk over the ERP, over an application with a rollout, and
// over four workspaces from the sign-up that are only in the list.
func deskOf(t *testing.T, north, south, desk string) *deskHouse {
	t.Helper()
	at := os.Getenv("BK_COMMERCE_DB")
	if at == "" {
		t.Skip("set BK_COMMERCE_DB")
	}
	db, e := sql.Open("pgx", at)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	run := func(text string, args ...any) {
		t.Helper()
		if _, e := db.Exec(text, args...); e != nil {
			t.Fatal(text, ": ", e)
		}
	}
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), DatabaseURL: at, InitDatabase: true, Tenant: "north", MaxResidentRows: 50000}
	o.Identities = []bk.Identity{{Login: "alex", User: 1, Role: "admin", Secret: "alex"}}
	x, e := prepared(t, o)
	if e != nil {
		t.Fatal(e)
	}
	x.Close()
	o.InitDatabase = false
	inDatabase(&o)
	run("UPDATE bk_fieldwork.email_eml SET eml_status='failed',eml_at='2026-12-22T09:00:00Z',eml_detail='Jane Private does not exist' WHERE eml_id IN (1,2)")
	run("UPDATE bk_fieldwork.email_eml SET eml_status='failed',eml_at='2026-11-22T09:00:00Z' WHERE eml_id=3")
	run("INSERT INTO bk_fieldwork.schedule_log_scl(scl_id,scl_version,scl_schedule,scl_status,scl_day,scl_at,scl_done,scl_failed,scl_detail) VALUES(9001,1,'recurring_bills','Ran','2026-12-21','2026-12-21T01:00:00Z',1,2,'Jane Private'),(9002,1,'due_reminders','Ran','2026-12-21','2026-12-21T01:00:00Z',1,2,'Jane Private'),(9003,1,'due_reminders','Ran','2026-12-22','2026-12-22T01:00:00Z',1,0,'')")
	run("INSERT INTO bk_fieldwork.automation_aut(aut_id,aut_version,aut_name,aut_on,aut_rule) VALUES(1,1,'Tell Jane Private',false,$1)", `{"of":"leads","when":{"do":"added"},"then":[{"do":"tell","text":"Hello"}]}`)
	run("INSERT INTO bk_fieldwork.automation_run_aur(aur_id,aur_version,aur_aut_fk,aur_status,aur_at,aur_detail) VALUES(1,1,1,'Failed','2026-12-22T01:00:00Z','Jane Private'),(2,1,1,'Failed','2026-11-22T01:00:00Z',''),(3,1,1,'Done','2026-12-22T01:00:00Z','')")
	// One waits for tomorrow, one should have gone on this morning, and one was
	// never looked at.
	run("INSERT INTO bk_fieldwork.automation_run_aur(aur_id,aur_version,aur_aut_fk,aur_status,aur_at,aur_until,aur_left) VALUES(4,1,1,'Paused','2026-12-22T01:00:00Z','2026-12-24T01:00:00Z','{}'),(5,1,1,'Paused','2026-12-22T01:00:00Z','2026-12-23T08:00:00Z','{}'),(6,1,1,'Waiting','2026-12-23T09:00:00Z',NULL,NULL)")
	// One message between companies is late. Another waits for an earlier one,
	// which a person has to take in first.
	run("INSERT INTO bk_fieldwork.company_dealing_dea(dea_id,dea_version,dea_company,dea_way,dea_rule,dea_status,dea_at,dea_over) VALUES(9001,1,'harbor','Sent','x','Sending','2026-12-20T01:00:00Z',false),(9002,1,'quay','Sent','x','Waiting','2026-12-20T01:00:00Z',false),(9003,1,'quay','Sent','x','Sending','2026-12-20T01:00:00Z',false)")
	run("UPDATE bk_fieldwork.mailbox_mbx SET mbx_problem='The mailbox of Jane Private refuses the password.' WHERE mbx_id=1")
	erp, e := bk.Open(o)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(erp.Close)
	other, e := bk.Open(bk.Options{Dir: "../binnenkern/apps/dispatch", DatabaseURL: at, InitDatabase: true, Tenant: "south", Identities: []bk.Identity{{Login: "sam", User: 1, Role: "admin", Secret: "sam"}}})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(other.Close)
	fleet, e := bk.Fleet(map[string]*bk.Engine{north: erp, south: other})
	if e != nil {
		t.Fatal(e)
	}
	kept := t.TempDir()
	if e = os.Chmod(kept, 0700); e != nil {
		t.Fatal(e)
	}
	hall, e := bk.OpenHall(bk.HallOptions{Workspace: bk.Options{Dir: "app", MaxResidentRows: 100000}, DatabaseURL: at, Prefix: "never_", Directory: kept, Address: "http://start.localhost:8200", Domain: "localhost", Most: 9, Daily: 9, Each: 9, Idle: true})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(hall.Close)
	run("INSERT INTO bk_signup.workspace(word,tenant,db,company,person,login,status,created,problem) VALUES" +
		"('harbor','signup_harbor','x1','Private Company','Jane Private','jane@private.example','ready',now()-interval '3 days','')," +
		"('quay','signup_quay','x2','Private Company','Jane Private','jane@private.example','stopped',now()-interval '3 days','')," +
		"('pier','signup_pier','','Private Company','Jane Private','jane@private.example','failed',now()-interval '3 days','Jane Private has no room')," +
		"('dock','signup_dock','','Private Company','Jane Private','jane@private.example','waiting',now()-interval '3 days','')")
	// One address fails, as a workspace can.
	broken := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/broken/") {
			http.Error(w, "Jane Private broke it", 500)
			return
		}
		fleet.ServeHTTP(w, r)
	})
	both := []string{"north", "south"}
	h, e := bk.OperatorFleet(broken, map[string]string{north: "north", south: "south"}, bk.OperatorDirectory{Host: desk, Hall: hall, Reports: bk.KeptReports(), Users: []bk.Operator{
		{Login: "olga", Role: "operations", Secret: strings.Repeat("olga", 6), Tenants: both, Workspaces: true},
		{Login: "oscar", Role: "operations", Secret: strings.Repeat("oscar", 5), Tenants: both},
		{Login: "helen", Role: "support", Secret: strings.Repeat("helen", 5), Tenants: both, Workspaces: true},
	}})
	if e != nil {
		t.Fatal(e)
	}
	for _, wrong := range []bk.Operator{{Login: "ann", Role: "aggregate", Secret: strings.Repeat("ann", 9), Workspaces: true}, {Login: "ann", Role: "operations", Secret: strings.Repeat("ann", 9)}} {
		if _, e := bk.OperatorFleet(broken, map[string]string{north: "north"}, bk.OperatorDirectory{Host: desk, Hall: hall, Users: []bk.Operator{wrong}}); e == nil {
			t.Fatal("this operator should not work: ", wrong.Role)
		}
	}
	return &deskHouse{t, h, db}
}

func (d *deskHouse) ask(login, secret, path string, form url.Values, code int) string {
	d.Helper()
	method := "GET"
	if form != nil {
		method = "POST"
	}
	r := httptest.NewRequest(method, "http://desk.test"+path, strings.NewReader(form.Encode()))
	r.SetBasicAuth(login, secret)
	if form != nil {
		r.Header.Set("Origin", "http://desk.test")
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	w := httptest.NewRecorder()
	d.h.ServeHTTP(w, r)
	if w.Code != code {
		d.Fatalf("%s %s %v: %d, not %d: %.300s", login, path, form, w.Code, code, w.Body)
	}
	return w.Body.String()
}

// The desk counts what fails, and never says about whom.
func TestHealthOfWorkspaces(t *testing.T) {
	d := deskOf(t, "north.test", "south.test", "desk.test")
	olga, helen, oscar := strings.Repeat("olga", 6), strings.Repeat("helen", 5), strings.Repeat("oscar", 5)
	for range 6 {
		r := httptest.NewRequest("GET", "http://north.test/broken/x", nil)
		d.h.ServeHTTP(httptest.NewRecorder(), r)
	}
	// A refusal is no fault, and an unknown host is nobody's.
	d.h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "http://north.test/nowhere", nil))
	d.h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "http://stranger.test/broken/x", nil))
	var v struct {
		Reports []*bk.TenantReport
		Spaces  []*bk.DeskSpace
	}
	raw := d.ask("olga", olga, "/api/portfolio", nil, 200)
	if e := json.Unmarshal([]byte(raw), &v); e != nil || len(v.Reports) != 2 || len(v.Spaces) != 4 {
		t.Fatal(e, raw)
	}
	n := v.Reports[0]
	if h := n.Health; h == nil || h.EmailsFailed != 2 || h.SchedulesFailed != 1 || h.RunsFailed != 1 || h.RunsWaiting != 2 || h.RunsLate != 2 || h.DealsLate != 1 || h.MailboxesFailing != 1 || h.CalendarsFailing+h.PaymentsSilent != 0 || h.RatesFailing || h.Bytes < 1<<20 || n.Faults != 6 || n.Refused != 0 || h.LastUse != "" || h.Room < 1 || h.Room > 90 {
		t.Fatalf("%+v %+v", n, n.Health)
	}
	if h := v.Reports[1].Health; h == nil || h.EmailsFailed+h.SchedulesFailed != 0 || v.Reports[1].Faults != 0 {
		t.Fatalf("%+v", v.Reports[1])
	}
	page := d.ask("olga", olga, "/", nil, 200)
	has(t, page, "2 emails could not be sent in the last week", "1 automation failed in the last week", "2 automations should have gone on more than an hour ago", "waiting: 2", "1 mailbox cannot be read", "1 message between companies is on its way for more than an hour", "The last run of 1 schedule left something undone", "6 answers with a server error", "could not be made", "still waiting", "Stop this workspace", "Start this workspace", "Make it again")
	look := d.ask("helen", helen, "/", nil, 200)
	has(t, look, "/visits?tenant=signup_harbor", "harbor")
	for _, text := range []string{raw, page, look} {
		if strings.Contains(strings.ToLower(text), "private") {
			t.Fatal("the desk says something about a customer")
		}
	}
	if strings.Contains(look, `action="/workspace"`) || strings.Contains(look, "/visits?tenant=signup_quay") {
		t.Fatal("support can stop a workspace, or look at a stopped one")
	}
	if text := d.ask("oscar", oscar, "/", nil, 200); strings.Contains(text, "harbor") {
		t.Fatal("an operator sees workspaces that are not assigned")
	}

	// A disk without room refuses a save. The answer looks like any refusal, and
	// the desk still counts it.
	save := func(code int) {
		t.Helper()
		r := httptest.NewRequest("POST", "http://north.test/api/tasks", strings.NewReader(`{"tsk_name":"Call the harbor"}`))
		r.SetBasicAuth("alex", "alex")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		if d.h.ServeHTTP(w, r); w.Code != code {
			t.Fatal(w.Code, w.Body)
		}
	}
	now := func() *bk.TenantReport {
		t.Helper()
		v.Reports = nil
		if e := json.Unmarshal([]byte(d.ask("olga", olga, "/api/portfolio", nil, 200)), &v); e != nil {
			t.Fatal(e)
		}
		return v.Reports[0]
	}
	save(200)
	if n = now(); n.Refused != 0 || n.Health.LastUse != time.Now().UTC().Format(time.DateOnly) {
		t.Fatalf("%+v %+v", n, n.Health)
	}
	for _, text := range []string{"CREATE FUNCTION bk_fieldwork.full() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no space left for Jane Private' USING ERRCODE='53100'; END $$", "CREATE TRIGGER full_disk BEFORE INSERT ON bk_fieldwork.task_tsk FOR EACH ROW EXECUTE FUNCTION bk_fieldwork.full()"} {
		if _, e := d.db.Exec(text); e != nil {
			t.Fatal(e)
		}
	}
	save(422)
	// The save is tried once more by itself.
	if n = now(); n.Refused < 1 || n.Refused > 2 {
		t.Fatalf("%+v", n)
	}
	if text := d.ask("olga", olga, "/", nil, 200); !strings.Contains(text, "The database could not do its work") || strings.Contains(text, "Private") {
		t.Fatal(text)
	}

	turn := func(word, do, confirm string) url.Values {
		return url.Values{"word": {word}, "do": {do}, "confirm": {confirm}}
	}
	status := func(word string) (out string) {
		if e := d.db.QueryRowContext(context.Background(), "SELECT status FROM bk_signup.workspace WHERE word=$1", word).Scan(&out); e != nil {
			t.Fatal(e)
		}
		return out
	}
	d.ask("helen", helen, "/workspace", turn("harbor", "stop", "harbor"), 403)
	d.ask("oscar", oscar, "/workspace", turn("harbor", "stop", "harbor"), 403)
	has(t, d.ask("olga", olga, "/workspace", turn("harbor", "stop", ""), 422), "Nothing changed")
	d.ask("olga", olga, "/workspace", turn("harbor", "stop", "quay"), 422)
	d.ask("olga", olga, "/workspace", turn("harbor", "drop", "harbor"), 409)
	d.ask("olga", olga, "/workspace", turn("nobody", "stop", "nobody"), 409)
	if status("harbor") != "ready" {
		t.Fatal(status("harbor"))
	}
	has(t, d.ask("olga", olga, "/workspace", turn("harbor", "stop", "harbor"), 200), "harbor is stopped")
	d.ask("olga", olga, "/workspace", turn("harbor", "stop", "harbor"), 409)
	d.ask("olga", olga, "/workspace", turn("quay", "start", "quay"), 200)
	d.ask("olga", olga, "/workspace", turn("pier", "retry", "pier"), 200)
	if a, b, c := status("harbor"), status("quay"), status("pier"); a != "stopped" || b != "ready" || c != "waiting" {
		t.Fatal(a, b, c)
	}
	has(t, d.ask("olga", olga, "/", nil, 200), "Stopped, started and made again", "<div>stop</div><b>olga</b>", "<div>start</div><b>olga</b>", "<div>retry</div><b>olga</b>")
	count := 0
	if e := d.db.QueryRow("SELECT count(*) FROM bk_signup.workspace_turn WHERE by='olga'").Scan(&count); e != nil || count != 3 {
		t.Fatal(count, e)
	}
	for _, text := range []string{"DELETE FROM", "TRUNCATE"} {
		if _, e := d.db.Exec(text + " bk_signup.workspace_turn"); e == nil {
			t.Fatal("the list of who stopped what can change: ", text)
		}
	}
}

// Every form on the desk works in a browser. See tests/desk.mjs.
func TestDeskInBrowser(t *testing.T) {
	if os.Getenv("BK_SUPPORT_BROWSER") == "" {
		t.Skip("set BK_SUPPORT_BROWSER")
	}
	d := deskOf(t, "127.0.0.1", "south.localhost", "localhost")
	server := httptest.NewServer(d.h)
	defer server.Close()
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	if out, e := exec.Command("node", "tests/desk.mjs", port).CombinedOutput(); e != nil {
		t.Fatalf("%v: %s", e, out)
	}
}
