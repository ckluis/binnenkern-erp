package erp_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// openHiring opens the application with people in several roles, and with a
// clock that a test can move on.
func openHiring(t *testing.T) (*suite, *atomic.Int64) {
	t.Helper()
	o, later := hiring(t)
	return open(t, o), later
}

func hiring(t *testing.T) (bk.Options, *atomic.Int64) {
	t.Helper()
	later := new(atomic.Int64)
	now := func() time.Time { return clock().Add(time.Duration(later.Load())) }
	o := bk.Options{Now: now, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), Mailer: &bk.Mailer{Folder: t.TempDir(), From: "office@fieldwork.example"}, DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.File, o.InitDatabase = "", true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"},
		{Login: "priya", User: 5, Role: "people", Secret: "people"},
		{Login: "maya", User: 2, Role: "project_manager", Secret: "maya"},
		{Login: "sam", User: 3, Role: "team", Secret: "sam"},
		{Login: "noah", User: 4, Role: "finance", Secret: "noah"},
	}
	return o, later
}

// apply sends the public form with a file.
func (a *suite) apply(path, file, text string, fields map[string]string) (int, string) {
	a.t.Helper()
	_, page := a.outside("GET", path, nil)
	stamp := regexp.MustCompile(`name="form" value="([^"]+)"`).FindStringSubmatch(page)
	if stamp == nil {
		a.t.Fatal("no form: ", page)
	}
	time.Sleep(3100 * time.Millisecond)
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	m.WriteField("form", stamp[1])
	for k, v := range fields {
		m.WriteField(k, v)
	}
	if file != "" {
		w, _ := m.CreateFormFile("files", file)
		w.Write([]byte(text))
	}
	m.Close()
	r := httptest.NewRequest("POST", "http://localhost"+path, &body)
	r.Header.Set("Content-Type", m.FormDataContentType())
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

// From a job on the website to an employee with first steps.
func TestHiring(t *testing.T) {
	apart(t)
	a, _ := openHiring(t)
	a.token = "people"
	job := a.made("openings", "jop", `{"jop_name":"Welder","jop_dep_fk":3,"jop_emp_manager_fk":2,"jop_usr_manager_fk":2,"jop_place":"Trenton","jop_least":4000,"jop_most":4400,"jop_text":"You weld frames.","jop_hours":36}`)
	if _, page := a.outside("GET", "/portal/form/jobs", nil); strings.Contains(page, "Welder") {
		t.Fatal("a draft is on the website")
	}
	if code, _ := a.outside("GET", "/portal/form/jobs/"+job, nil); code != 404 {
		t.Fatal(code)
	}
	a.perform("open_opening", "openings", job, "", 200)
	_, page := a.outside("GET", "/portal/form/jobs/"+job, nil)
	has(t, page, "Welder", "Trenton", "You weld frames.", "Your CV")
	without(t, page, "4,000", "4,400", "Maya Chen", "Priya Nair")
	has(t, a.get("/openings/"+job+"?tab=about"), "/portal/form/jobs/"+job, "$4,000.00 up to $4,400.00")

	form := map[string]string{"name": "Ada <b>Novak", "address": "ada@novak.example", "phone": "+1 609 555 0100", "text": "I weld since 2015.", "cnd_jop_fk": "1"}
	if code, page := a.apply("/portal/form/jobs/"+job, "cv.pdf", "MZ no pdf", form); code != 422 {
		t.Fatal(code, page)
	}
	if code, page := a.apply("/portal/form/jobs/"+job, "cv.pdf", "%PDF-1.4 my life", form); code != http.StatusSeeOther {
		t.Fatal(code, page)
	}
	var ada map[string]any
	for _, x := range a.rows("applicants") {
		if x["cnd_email"] == "ada@novak.example" {
			ada = x
		}
	}
	id := fmt.Sprint(ada["cnd_id"])
	a.is("job", fmt.Sprint(ada["cnd_jop_fk"]), job)
	a.is("source", ada["cnd_source"], "Website")
	a.is("looked after by", ada["cnd_usr_fk"], 5)
	a.is("new applicants", a.entry("openings", job)["jop_new"], 1)
	detail := a.get("/applicants/" + id)
	has(t, detail, "cv.pdf", "I weld since 2015.", "Ada &lt;b&gt;Novak")
	without(t, detail, "<b>Novak")

	// The hiring manager sees the applicant, and nobody else outside personnel.
	a.token = "maya"
	seen := a.get("/applicants/" + id)
	has(t, seen, "ada@novak.example", "cv.pdf")
	without(t, seen, "Make an offer", "Asks for")
	without(t, a.get("/api/openings/"+job), "jop_least", "jop_most")
	a.do("GET", "/api/job_offers", "", 404)
	a.token = "sam"
	a.do("GET", "/api/applicants/"+id, "", 404)
	a.do("GET", "/api/openings/"+job, "", 404)
	without(t, a.get("/applicants"), "Ada")
	a.token = "noah"
	a.do("GET", "/api/applicants/"+id, "", 404)

	// An interviewer joins the team, and writes down only the own interview.
	a.token = "maya"
	a.perform("plan_interview", "applicants", id, `,"itv_name":"Trial task","itv_usr_fk":3,"itv_date":"2027-01-06","itv_time":"9 am","itv_minutes":60,"itv_kind":"Trial task"`, 422)
	a.perform("plan_interview", "applicants", id, `,"itv_name":"Trial task","itv_usr_fk":3,"itv_date":"2027-01-06","itv_time":"09:00","itv_minutes":60,"itv_kind":"Trial task"`, 200)
	a.perform("plan_interview", "applicants", id, `,"itv_name":"First talk","itv_usr_fk":2,"itv_date":"2027-01-06","itv_time":"11:00","itv_minutes":60,"itv_kind":"Phone"`, 200)
	talks := map[string]string{}
	for _, x := range a.rows("interviews") {
		if fmt.Sprint(x["itv_cnd_fk"]) == id {
			talks[fmt.Sprint(x["itv_name"])] = fmt.Sprint(x["itv_id"])
		}
	}
	a.token = "sam"
	a.is("stage", a.entry("applicants", id)["cnd_status"], "Interview")
	has(t, a.get("/inbox"), "Trial task", "Novak")
	has(t, a.perform("finish_interview", "interviews", talks["First talk"], `,"itv_score":1,"itv_advice":"Stop","itv_notes":"No"`, 403), "Only the interviewer")
	a.perform("finish_interview", "interviews", talks["Trial task"], `,"itv_score":6,"itv_advice":"Go on","itv_notes":"Good"`, 422)
	a.perform("finish_interview", "interviews", talks["Trial task"], `,"itv_score":5,"itv_advice":"Go on","itv_notes":"Clean seams."`, 200)
	a.perform("make_offer", "applicants", id, `,"jof_start":"2027-02-01","jof_salary":1,"jof_until":"2027-01-20"`, 403)
	a.is("own score", a.entry("interviews", talks["Trial task"])["itv_score"], 5)

	// Maya still has to talk to the applicant, so she does not read it yet.
	a.token = "maya"
	early := ""
	for _, path := range []string{"/applicants/" + id, "/interviews/" + talks["Trial task"], "/interviews", "/applicants?view=list", "/openings/" + job, "/api/interviews", "/search?q=seams"} {
		early += a.get(path)
	}
	without(t, early, "Clean seams")
	without(t, a.get("/applicants/"+id)+a.get("/interviews/"+talks["Trial task"]), "5 of 5", `title="Average`)
	has(t, early, "once you have given your own", "Has given a score")
	for _, name := range []string{"itv_score", "itv_advice", "itv_notes", "itv_points", "itv_judged"} {
		if v := a.entry("interviews", talks["Trial task"])[name]; v != nil {
			t.Fatal(name, v)
		}
	}
	a.is("average", a.entry("applicants", id)["cnd_score"], nil)
	a.token = "people"
	has(t, a.get("/interviews/"+talks["Trial task"]), "Clean seams")
	a.token = "maya"
	a.perform("finish_interview", "interviews", talks["First talk"], `,"itv_score":4,"itv_advice":"Go on","itv_notes":"Nice."`, 200)
	a.is("score", a.entry("applicants", id)["cnd_score"], 4.5)
	has(t, a.get("/applicants/"+id), "Clean seams", "Nice.")

	// One offer at a time, and it needs a pay before it goes out.
	a.token = "people"
	a.perform("make_offer", "applicants", id, `,"jof_start":"2027-02-01","jof_until":"2027-01-20"`, 200)
	a.perform("make_offer", "applicants", id, `,"jof_start":"2027-02-01","jof_until":"2027-01-20"`, 409)
	offer := func() map[string]any {
		var last map[string]any
		for _, x := range a.rows("job_offers") {
			if fmt.Sprint(x["jof_cnd_fk"]) == id && (last == nil || x["jof_id"].(float64) > last["jof_id"].(float64)) {
				last = x
			}
		}
		return last
	}
	of := fmt.Sprint(offer()["jof_id"])
	a.is("job in the offer", offer()["jof_job"], "Welder")
	a.is("hours in the offer", offer()["jof_hours"], 36)
	a.is("first steps", offer()["jof_chl_fk"], 1)
	a.perform("send_job_offer", "job_offers", of, "", 409)
	a.do("PATCH", "/api/job_offers/"+of, fmt.Sprintf(`{"jof_version":%v,"jof_salary":4200}`, offer()["jof_version"]), 200)
	a.perform("send_job_offer", "job_offers", of, "", 200)
	a.do("PATCH", "/api/job_offers/"+of, fmt.Sprintf(`{"jof_version":%v,"jof_salary":4300}`, offer()["jof_version"]), 422)
	has(t, a.get("/print/job_offers/"+of), "Welder", "$4,200.00 a month", "Feb 1, 2027", "I accept this offer")
	a.perform("withdraw_job_offer", "job_offers", of, "", 200)
	a.is("stage after taking it back", a.entry("applicants", id)["cnd_status"], "Shortlisted")
	a.perform("make_offer", "applicants", id, `,"jof_start":"2027-02-01","jof_salary":4300,"jof_until":"2027-01-20"`, 200)
	of = fmt.Sprint(offer()["jof_id"])
	a.perform("hire_applicant", "job_offers", of, `,"emp_start":"2027-02-01"`, 409)
	a.perform("send_job_offer", "job_offers", of, "", 200)
	a.perform("accept_job_offer", "job_offers", of, "", 200)
	has(t, a.get("/inbox"), "Accepted offers")
	a.perform("hire_applicant", "job_offers", of, `,"emp_start":"2027-02-01","emp_email":"ada.novak@fieldwork.example"`, 200)
	a.perform("hire_applicant", "job_offers", of, `,"emp_start":"2027-02-01"`, 409)

	who := fmt.Sprint(offer()["jof_emp_fk"])
	ada = a.entry("applicants", id)
	a.is("stage at the end", ada["cnd_status"], "Hired")
	a.is("employee", fmt.Sprint(ada["cnd_emp_hired_fk"]), who)
	x := a.entry("employees", who)
	a.is("name", x["emp_name"], "Ada <b>Novak")
	a.is("state", x["emp_status"], "Joining")
	a.is("manager", x["emp_emp_manager_fk"], 2)
	a.is("hours", x["emp_hours"], 36)
	a.is("tasks", x["emp_open"], 6)
	personal, pay := 0, 0
	for _, x := range a.rows("personal") {
		if fmt.Sprint(x["prs_emp_fk"]) == who && x["prs_email"] == "ada@novak.example" && x["prs_phone"] == "+1 609 555 0100" {
			personal++
		}
	}
	for _, x := range a.rows("salaries") {
		if fmt.Sprint(x["sal_emp_fk"]) == who && x["sal_amount"] == 4300.0 && x["sal_from"] == "2027-02-01" {
			pay++
		}
	}
	a.is("personal file", personal, 1)
	a.is("salary", pay, 1)
	managers := 0
	for _, x := range a.rows("employee_tasks") {
		if fmt.Sprint(x["etk_emp_fk"]) == who && x["etk_usr_fk"] == 2.0 {
			managers++
		}
	}
	if managers == 0 {
		t.Fatal("no first steps for the manager")
	}
	has(t, a.get("/inbox"), "Jobs that are filled")
	a.perform("fill_opening", "openings", job, "", 200)
	if code, _ := a.outside("GET", "/portal/form/jobs/"+job, nil); code != 404 {
		t.Fatal("a job that is filled stays on the website")
	}
}

// Applicants are forgotten after some months, by hand or by the schedule, and
// only what counts for reports stays.
func TestForgetApplicants(t *testing.T) {
	apart(t)
	a, later := openHiring(t)
	a.token = "people"
	a.perform("forget_applicant", "applicants", "1", "", 409)
	a.attach("applicants/1", "cv.txt", "Hannah Brooks was here", 200)
	a.do("POST", "/api/calendar", `{"do":"plan","title":"Meet Hannah Brooks","start":"2027-01-12T10:00","minutes":45,"about":"applicants/1","people":[{"address":"hannah.brooks@example.com","name":"Hannah Brooks"}]}`, 200)
	// A document and a canvas of the applicant, and others that name them.
	for route, prefix := range map[string]string{"documents": "doc", "canvases": "cvs"} {
		own := a.made(route, prefix, fmt.Sprintf(`{"%s_name":"About her","%s_about":"applicants/1"}`, prefix, prefix))
		other := a.made(route, prefix, fmt.Sprintf(`{"%s_name":"Shortlist with Hannah Brooks"}`, prefix))
		for _, id := range []string{own, other} {
			path, step := "/api/texts", `"kind":"text"`
			if route == "canvases" {
				path, step = "/api/canvas", `"kind":"note","x":0,"y":0,"w":200,"h":120`
			}
			a.do("POST", path, fmt.Sprintf(`{"about":"%s/%s","steps":[{"key":"aaaaaa","text":"Ask hannah brooks at hannah.brooks@example.com, then Tom Becker",%s}]}`, route, id, step), 200)
		}
	}
	a.perform("turn_down_applicant", "applicants", "1", `,"cnd_reason":"Pay does not fit","cnd_remark":"Hannah wants more"`, 200)
	x := a.entry("applicants", "1")
	a.is("kept until", x["cnd_keep"], fmt.Sprintf("%d%s", clock().Year()+1, clock().Format("-01-02")))
	a.perform("keep_applicant", "applicants", "1", `,"cnd_months":1`, 200)
	a.token = "maya"
	a.perform("forget_applicant", "applicants", "1", "", 403)
	a.token = "people"
	has(t, a.post("/api/schedules", 200, "name", "forget_applicants", "do", "run"), `"done":[]`)
	later.Store(int64(40 * 24 * time.Hour))
	has(t, a.get("/applicants?scope=expired"), "Hannah Brooks")
	a.post("/api/schedules", 200, "name", "forget_applicants", "do", "run")
	all := ""
	for _, path := range []string{"/api/applicants", "/api/interviews", "/api/job_offers", "/api/conversations", "/conversations?view=all", "/api/meetings", "/calendar?date=2027-01-12", "/applicants/1", "/interviews/1", "/inbox", "/search?q=brooks", "/api/documents", "/api/canvases", "/documents", "/canvases"} {
		text := a.get(path)
		if i := strings.Index(strings.ToLower(text), "hannah"); i >= 0 {
			t.Error(path, text[max(0, i-150):i+80])
		}
		all += text
	}
	has(t, all, "Shortlist with [removed]", "Ask [removed] at [removed], then Tom Becker")
	without(t, all, "Hannah", "hannah", "215 555 0181", "lifts", "cv.txt", "month of notice")
	x = a.entry("applicants", "1")
	a.is("stage", x["cnd_status"], "Turned down")
	a.is("forgotten", x["cnd_forgotten"], true)
	a.is("score", x["cnd_score"], 4)
	has(t, a.get("/applicants/1"), "Personal data deleted")
	a.perform("reopen_applicant", "applicants", "1", "", 409)
	a.perform("forget_applicant", "applicants", "1", "", 409)
	has(t, a.get("/api/applicants"), "Peter Novak")

	// At once, for somebody who asks for it. An employee keeps the own file.
	a.perform("forget_applicant", "applicants", "10", "", 200)
	without(t, a.get("/api/applicants")+a.get("/api/interviews"), "Tom Becker", "tom.becker@")
	has(t, a.get("/employees/7"), "Tom Becker")
}

// A confidential job is for its team, also among personnel.
func TestConfidentialJob(t *testing.T) {
	apart(t)
	a, _ := openHiring(t)
	a.token = "admin"
	job := a.made("openings", "jop", `{"jop_name":"Head of people","jop_private":true,"jop_usr_manager_fk":1,"jop_usr_fk":1}`)
	a.perform("open_opening", "openings", job, "", 200)
	id := a.made("applicants", "cnd", `{"cnd_name":"Quiet Quinn","cnd_jop_fk":`+job+`}`)
	if code, page := a.outside("GET", "/portal/form/jobs", nil); code != 200 || strings.Contains(page, "Head of people") {
		t.Fatal("a confidential job is on the website")
	}
	a.token = "people"
	a.do("GET", "/api/openings/"+job, "", 404)
	a.do("GET", "/api/applicants/"+id, "", 404)
	without(t, a.get("/openings")+a.get("/applicants")+a.get("/search?q=quinn"), "Head of people", "Quiet Quinn")
	a.token = "admin"
	place := a.made("opening_members", "jom", `{"jom_jop_fk":`+job+`,"jom_usr_fk":5}`)
	a.token = "people"
	has(t, a.get("/api/applicants/"+id), "Quiet Quinn")
	a.token = "admin"
	var x map[string]any
	json.Unmarshal([]byte(a.get("/api/opening_members/"+place)), &x)
	a.do("PATCH", "/api/opening_members/"+place, fmt.Sprintf(`{"jom_version":%v,"jom_active":false}`, x["jom_version"]), 200)
	a.token = "people"
	a.do("GET", "/api/applicants/"+id, "", 404)

	// Nobody outside personnel adds somebody to a team or opens a job.
	a.token = "sam"
	a.do("POST", "/api/opening_members", `{"jom_jop_fk":2,"jom_usr_fk":3}`, 403)
	a.do("POST", "/api/openings", `{"jop_name":"My helper"}`, 403)
	a.do("POST", "/api/applicants", `{"cnd_name":"A friend","cnd_jop_fk":1}`, 403)
}
