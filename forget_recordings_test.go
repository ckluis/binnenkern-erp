package erp_test

import (
	"bytes"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// Forgetting an applicant also deletes what was recorded in an interview, with
// its file. When the database refuses, nothing is forgotten, whoever asked for
// it hears that, and doing it again removes everything.
func TestForgetRecordings(t *testing.T) {
	apart(t)
	forgetRecording(t, func(a *suite, _ *atomic.Int64) (string, int) {
		a.token = "people"
		var x map[string]any
		json.Unmarshal([]byte(a.get("/api/applicants/1")), &x)
		return a.answer("POST", "/api/actions/forget_applicant", fmt.Sprintf(`{"id":1,"version":%v}`, x["cnd_version"]))
	})
}

// Every day it happens by itself for whoever was turned down long enough ago.
func TestForgetRecordingsByItself(t *testing.T) {
	apart(t)
	forgetRecording(t, func(a *suite, later *atomic.Int64) (string, int) {
		later.Add(int64(400 * 24 * time.Hour))
		a.token = "people"
		text := a.post("/api/schedules", 200, "name", "forget_applicants", "do", "run")
		if !strings.Contains(text, `"failed":[]`) {
			return text, 500
		}
		return text, 200
	})
}

func TestForgetRecordingsByThePrivacyPage(t *testing.T) {
	apart(t)
	forgetRecording(t, func(a *suite, _ *atomic.Int64) (string, int) {
		a.token = "admin"
		in := `"operation":"forget","resource":"applicants","id":1`
		var plan map[string]any
		if e := json.Unmarshal([]byte(a.do("POST", "/api/privacy/cleanup", "{"+in+"}", 200)), &plan); e != nil {
			t.Fatal(e)
		}
		return a.answer("POST", "/api/privacy/cleanup", fmt.Sprintf(`{%s,"revision":%v,"confirm":%q}`, in, plan["revision"], plan["confirmation"]))
	})
}

func forgetRecording(t *testing.T, forget func(*suite, *atomic.Int64) (string, int)) {
	o, later := hiring(t)
	o.Calls = quietLine{}
	a := open(t, o)
	a.token = "people"
	a.do("POST", "/api/calendar", `{"do":"plan","title":"Meet Hannah Brooks","start":"2027-01-12T10:00","minutes":45,"about":"applicants/1","people":[{"address":"hannah.brooks@example.com","name":"Hannah Brooks"}]}`, 200)
	meeting := ""
	for _, x := range a.rows("meetings") {
		if x["mee_name"] == "Meet Hannah Brooks" {
			meeting = fmt.Sprintf("meetings/%v", x["mee_id"])
		}
	}
	call := func(who, body string) (x struct {
		Seat     string
		Recorded struct{ ID string }
	}) {
		t.Helper()
		a.token = who
		if e := json.Unmarshal([]byte(a.do("POST", "/api/call?about="+meeting, body, 200)), &x); e != nil {
			t.Fatal(e)
		}
		return x
	}
	seat := call("people", `{"do":"enter","offer":"x"}`).Seat
	call("people", fmt.Sprintf(`{"do":"record","seat":%q}`, seat))
	// Whoever comes in hears the number of the recording.
	tape := call("admin", `{"do":"enter","offer":"x"}`).Recorded.ID
	a.token = "people"
	a.do("PUT", "/api/recording?of="+tape+"&n=0", string(aWebm()), 200)
	a.do("PUT", "/api/recording?of="+tape+"&n=0&last", "", 200)
	call("people", fmt.Sprintf(`{"do":"leave","seat":%q}`, seat))
	page, there := "/recordings", "/recordings?id=1"
	for range 500 {
		if strings.Contains(a.get(page), there) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	has(t, a.get(page), there)
	files := func() int {
		x, _ := filepath.Glob(filepath.Join(o.FileDirectory, "*", "*"))
		return len(x)
	}
	if files() != 1 {
		t.Fatal("files: ", files())
	}
	a.perform("turn_down_applicant", "applicants", "1", `,"cnd_reason":"Pay does not fit"`, 200)

	key := ""
	if o.DatabaseURL != "" {
		db, e := sql.Open("pgx", o.DatabaseURL)
		if e != nil {
			t.Fatal(e)
		}
		defer db.Close()
		run := func(text string) {
			t.Helper()
			if _, e := db.Exec(text); e != nil {
				t.Fatal(e)
			}
		}
		if e = db.QueryRow("SELECT crc_key FROM bk_fieldwork.call_crc").Scan(&key); e != nil || key == "" {
			t.Fatal("no recording: ", e)
		}
		run(`CREATE FUNCTION no() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'not now'; END$$; CREATE TRIGGER no BEFORE DELETE ON bk_fieldwork.call_crc FOR EACH ROW EXECUTE FUNCTION no()`)
		if text, status := forget(a, later); status == 200 {
			t.Fatal("it says that all is forgotten: ", text)
		} else {
			t.Logf("refused: %d %.400s", status, text)
		}
		a.token = "people"
		x := a.entry("applicants", "1")
		if x["cnd_forgotten"] == true || x["cnd_name"] != "Hannah Brooks" || files() != 1 {
			t.Fatal("half of it is forgotten: ", x, files())
		}
		kept := 0
		if e = db.QueryRow("SELECT count(*) FROM bk_fieldwork.call_crc").Scan(&kept); e != nil || kept != 1 {
			t.Fatal("recordings: ", kept, e)
		}
		has(t, a.get("/"+meeting), "Hannah Brooks")
		run("DROP TRIGGER no ON bk_fieldwork.call_crc")
	}
	if text, status := forget(a, later); status != 200 {
		t.Fatal(status, text)
	}
	a.token = "people"
	without(t, a.get(page), there, "Hannah")
	a.is("name", a.entry("applicants", "1")["cnd_name"], "Removed 1")
	a.do("GET", "/api/recording?id=1", "", 404)
	without(t, a.get("/"+meeting), "Hannah")
	if files() != 0 {
		t.Error("the file of the recording is still there")
	}
	if key != "" {
		without(t, everythingIn(t, o.DatabaseURL), key)
	}
}

// answer gives what a request says, also when it is refused.
func (a *suite) answer(method, path, body string) (string, int) {
	r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+a.token)
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	return w.Body.String(), w.Code
}

// aWebm is five seconds of a recording, as a browser sends it.
func aWebm() []byte {
	put := func(id uint32, body []byte) []byte {
		out := binary.BigEndian.AppendUint32(nil, id)
		for out[0] == 0 {
			out = out[1:]
		}
		return append(binary.BigEndian.AppendUint64(out, 1<<56|uint64(len(body))), body...)
	}
	open := []byte{0x01, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
	out := put(0x1A45DFA3, put(0x4282, []byte("webm")))
	out = append(append(out, 0x18, 0x53, 0x80, 0x67), open...)
	out = append(out, put(0x1549A966, put(0x2AD7B1, []byte{0x0f, 0x42, 0x40}))...)
	out = append(out, put(0x1654AE6B, put(0xAE, append(put(0xD7, []byte{1}), put(0x83, []byte{2})...)))...)
	out = append(append(out, 0x1F, 0x43, 0xB6, 0x75), open...)
	out = append(out, put(0xE7, []byte{0})...)
	for i := range 6 {
		out = append(out, put(0xA3, append([]byte{0x81, byte(i * 1000 >> 8), byte(i * 1000 & 255), 0x80}, bytes.Repeat([]byte{byte(i)}, 500)...))...)
	}
	return out
}
