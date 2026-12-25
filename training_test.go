package erp_test

import (
	"fmt"
	"testing"
)

// Personnel plan a session, managers send their people, and whoever looks after
// it writes down who passed. Passing gives the certificate of the course.
func TestTraining(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "people"
	kind := a.made("certificate_kinds", "ctk", `{"ctk_name":"Forklift","ctk_months":12,"ctk_warn":30}`)
	course := a.made("courses", "crs", `{"crs_name":"Forklift driving","crs_hours":8,"crs_ctk_fk":`+kind+`}`)
	id := a.made("training_sessions", "tse", `{"tse_crs_fk":`+course+`,"tse_date":"2026-01-10","tse_more":2,"tse_usr_fk":4,"tse_places":2}`)
	x := a.entry("training_sessions", id)
	a.is("last day", x["tse_until"], "2026-01-12")
	a.is("name", x["tse_name"], "Forklift driving")

	// Maya sends Sam, who works for her, and not Noah, who does not.
	a.token = "maya"
	a.unseen("training_sessions", "invite_to_session", id, 403)
	a.unseen("employees", "invite_training", "4", 403, 404)
	a.perform("invite_training", "employees", "3", `,"tpe_tse_fk":`+id, 200)
	a.perform("invite_training", "employees", "3", `,"tpe_tse_fk":`+id, 422)
	sam := fmt.Sprint(a.latestOf("training_people", "tpe_id", map[string]any{"tpe_tse_fk": id})["tpe_id"])

	// Everybody answers for themselves.
	a.unseen("training_people", "accept_training", sam, 403)
	a.token = "sam"
	if !a.inbox().has("trainings_to_answer/" + sam) {
		t.Fatal("the invitation is not in the inbox")
	}
	a.perform("accept_training", "training_people", sam, "", 200)
	a.unseen("training_people", "pass_training", sam, 403)

	// Noah looks after it. There are two places.
	a.token = "noah"
	a.perform("invite_to_session", "training_sessions", id, `,"tpe_emp_fk":4`, 200)
	has(t, a.perform("invite_to_session", "training_sessions", id, `,"tpe_emp_fk":2`, 422), "There is no place left.")
	own := fmt.Sprint(a.latestOf("training_people", "tpe_id", map[string]any{"tpe_tse_fk": id, "tpe_emp_fk": 4})["tpe_id"])
	a.perform("decline_training", "training_people", own, "", 422)
	a.perform("decline_training", "training_people", own, `,"tpe_reason":"The books close"`, 200)
	a.perform("invite_to_session", "training_sessions", id, `,"tpe_emp_fk":6`, 200)
	luis := fmt.Sprint(a.latestOf("training_people", "tpe_id", map[string]any{"tpe_tse_fk": id, "tpe_emp_fk": 6})["tpe_id"])
	a.is("places left", a.entry("training_sessions", id)["tse_free"], 0)
	has(t, a.perform("invite_again", "training_people", own, "", 422), "There is no place left.")
	if !a.inbox().has("trainings_to_record/" + sam) {
		t.Fatal("the result to write down is not in the inbox")
	}
	a.perform("finish_session", "training_sessions", id, "", 409)
	a.perform("miss_training", "training_people", luis, "", 200)
	a.perform("pass_training", "training_people", sam, `,"tpe_score":91,"tpe_remark":"Careful driver"`, 200)
	a.perform("cancel_session", "training_sessions", id, "", 409)

	// The certificate starts on the last day.
	a.token = "sam"
	mine := a.latestOf("certificates", "crt_id", map[string]any{"crt_ctk_fk": kind})
	first := fmt.Sprint(mine["crt_id"])
	a.is("first day", mine["crt_from"], "2026-01-12")
	a.is("last day", mine["crt_until"], "2027-01-12")
	a.is("reminder", mine["crt_remind"], "2026-12-13")
	has(t, a.get("/training_people/"+sam), "Careful driver", "/certificates/"+first)
	has(t, a.get("/me"), "Training and certificates", "Forklift")

	// A result that was wrong takes the certificate with it.
	a.token = "noah"
	a.perform("redo_result", "training_people", sam, "", 200)
	a.token = "people"
	a.is("certificate", a.entry("certificates", first)["crt_status"], "Withdrawn")
	a.token = "noah"
	a.is("score", a.entry("training_people", sam)["tpe_score"], nil)
	a.perform("fail_training", "training_people", sam, "", 200)
	a.perform("redo_result", "training_people", sam, "", 200)
	a.perform("pass_training", "training_people", sam, "", 200)
	a.perform("finish_session", "training_sessions", id, "", 200)
	a.token = "people"
	second := a.latestOf("certificates", "crt_id", map[string]any{"crt_ctk_fk": kind})
	a.is("newer certificate", second["crt_newest"], true)
	a.is("state", second["crt_status"], "Valid")
	a.unseen("training_sessions", "invite_to_session", id, 403, 404, 409)
	// A mistake that somebody finds later can still be corrected.
	a.token = "noah"
	a.perform("redo_result", "training_people", sam, "", 200)
	a.perform("miss_training", "training_people", sam, "", 200)
}

// A certificate comes up before it ends, for the person and for personnel, until
// there is a newer one.
func TestCertificateReminder(t *testing.T) {
	apart(t)
	a := openPeople(t)
	both := func(id string, want bool) {
		t.Helper()
		a.token = "sam"
		if a.inbox().has("my_certificates/"+id) != want {
			t.Errorf("the inbox of the person: wanted %v", want)
		}
		a.token = "people"
		if a.inbox().has("certificates_ending/"+id) != want {
			t.Errorf("the inbox of personnel: wanted %v", want)
		}
		a.token = "maya"
		if a.inbox().has("certificates_ending/" + id) {
			t.Error("a manager reads it as personnel does")
		}
	}
	a.token = "people"
	old := a.made("certificates", "crt", `{"crt_emp_fk":3,"crt_ctk_fk":1,"crt_from":"2024-01-05"}`)
	a.is("last day", a.entry("certificates", old)["crt_until"], "2026-01-05")
	both(old, true)
	a.token = "people"
	next := a.made("certificates", "crt", `{"crt_emp_fk":3,"crt_ctk_fk":1,"crt_from":"2026-06-01","crt_until":"2040-06-01"}`)
	both(old, false)
	a.token = "people"
	a.perform("withdraw_certificate", "certificates", next, `,"crt_reason":"Wrong person"`, 200)
	both(old, true)
	a.token = "people"
	a.perform("restore_certificate", "certificates", next, "", 200)
	both(old, false)
	a.token = "people"
	a.do("POST", "/api/certificates", `{"crt_emp_fk":3,"crt_ctk_fk":1,"crt_from":"2026-06-01","crt_until":"2026-05-01"}`, 422)
}

// Results and certificates stay with the person, the managers and personnel.
// Whoever looks after a session reads its results, and no certificates.
func TestTrainingIsPrivate(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "people"
	id := a.made("training_sessions", "tse", `{"tse_crs_fk":2,"tse_date":"2026-01-10","tse_usr_fk":4}`)
	a.perform("invite_to_session", "training_sessions", id, `,"tpe_emp_fk":3`, 200)
	one := fmt.Sprint(a.latestOf("training_people", "tpe_id", map[string]any{"tpe_tse_fk": id})["tpe_id"])
	a.perform("pass_training", "training_people", one, `,"tpe_remark":"Pelican remark"`, 200)
	paper := a.made("certificates", "crt", `{"crt_emp_fk":3,"crt_ctk_fk":3,"crt_number":"Heron 7"}`)
	for _, token := range []string{"sam", "maya", "alex", "people", "admin"} {
		a.token = token
		has(t, a.get("/api/training_people/"+one)+a.get("/api/certificates/"+paper), "Pelican remark", "Heron 7")
	}
	a.token = "noah"
	has(t, a.get("/training_sessions/"+id)+a.get("/training_people/"+one), "Pelican remark")
	a.token = "people"
	a.do("PATCH", "/api/training_sessions/"+id, fmt.Sprintf(`{"tse_version":%v,"tse_usr_fk":5}`, a.entry("training_sessions", id)["tse_version"]), 200)
	a.token = "noah"
	for _, path := range []string{"/api/training_people/" + one, "/api/certificates/" + paper, "/app/print/certificates/" + paper} {
		a.do("GET", path, "", 404)
	}
	all := a.everywhere("/training_sessions", "/training_sessions/"+id, "/training_people", "/training_people/"+one, "/api/training_people", "/export/training_people", "/certificates", "/certificates/"+paper, "/api/certificates", "/export/certificates",
		"/search?q=pelican", "/search?q=heron", "/api/commands?q=heron", "/inbox", "/api/inbox", "/home", "/activity", "/me", "/employees/3", "/users/3", "/api/history/certificates/"+paper, "/api/activity/training_people/"+one)
	lacks(t, all, "Pelican remark", "Heron 7")
	for _, action := range []string{"accept_training", "decline_training", "pass_training", "redo_result", "invite_again"} {
		a.unseen("training_people", action, one, 403, 404)
	}
	a.unseen("certificates", "withdraw_certificate", paper, 403, 404)
	a.do("POST", "/api/certificates", `{"crt_emp_fk":4,"crt_ctk_fk":3}`, 403)
	for _, x := range a.rows("certificates") {
		a.is("employee", x["crt_emp_fk"], 4)
	}
	a.token = "sam"
	a.unseen("certificates", "withdraw_certificate", paper, 403, 404)
}

// A kind of shift and a workstation can ask for a certificate.
func TestCertificateNeeded(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "people"
	kind := a.made("certificate_kinds", "ctk", `{"ctk_name":"Night guard","ctk_months":12}`)
	night := a.made("shift_types", "sht", `{"sht_name":"Guard","sht_from":"20:00","sht_to":"23:00","sht_ctk_fk":`+kind+`}`)
	shift := func(person, day string, want int) string {
		t.Helper()
		return a.do("POST", "/api/work_shifts", fmt.Sprintf(`{"wsh_tem_fk":2,"wsh_usr_fk":%s,"wsh_date":%q,"wsh_sht_fk":%s}`, person, day, night), want)
	}
	has(t, shift("3", "2027-03-01", 422), "Sam Rivera has no valid certificate for Night guard on Mar 1, 2027")
	shift("null", "2027-03-01", 200)
	paper := a.made("certificates", "crt", `{"crt_emp_fk":3,"crt_ctk_fk":`+kind+`,"crt_from":"2026-03-01"}`)
	id := ownID(t, "wsh", shift("3", "2027-03-01", 200))
	shift("3", "2027-03-02", 422)

	// The roster and the page of the shift say it when it is withdrawn later,
	// and only to those who plan and to the person.
	a.perform("withdraw_certificate", "certificates", paper, `,"crt_reason":"Lost"`, 200)
	a.perform("publish_shift", "work_shifts", id, "", 200)
	for token, want := range map[string]bool{"people": true, "sam": true, "maya": false} {
		a.token = token
		all := a.get("/roster?team=2&start=2027-03-01") + a.get("/work_shifts/"+id)
		if want {
			has(t, all, "The certificate for Night guard is missing", "A valid certificate for Night guard is missing on this day")
		} else {
			lacks(t, all, "certificate for Night guard is missing")
		}
	}

	a.token = "admin"
	x := a.entry("workstations", "2")
	a.do("PATCH", "/api/workstations/2", fmt.Sprintf(`{"wks_version":%v,"wks_ctk_fk":%s}`, x["wks_version"], kind), 200)
	has(t, a.get("/workstations/2"), "Only with a valid certificate: Night guard")
	said := a.perform("log_work", "works", "2", `,"wtm_wop_fk":4,"wtm_date":"2026-12-22","wtm_hours":1,"wtm_good":1,"wtm_rejected":0,"wtm_final":false`, 422)
	has(t, said, "ou have no valid certificate for Night guard")
}
