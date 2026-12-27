package erp_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/quotedprintable"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

func calendarSuite(t *testing.T, people ...bk.Identity) *suite {
	a, _ := calendarOffice(t, people...)
	return a
}

// calendarOffice also tells where the emails go.
func calendarOffice(t *testing.T, people ...bk.Identity) (*suite, string) {
	outbox := t.TempDir()
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), Address: "https://fieldwork.example", Mailer: &bk.Mailer{Folder: outbox, From: "office@fieldwork.example"}, DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = people
	return open(t, o), outbox
}

type planned struct {
	ID   int
	Said string
	Undo json.RawMessage
}

func (a *suite) meet(body string, status int) planned {
	a.t.Helper()
	var x planned
	text := a.do("POST", "/api/calendar", body, status)
	if status == 200 && json.Unmarshal([]byte(text), &x) != nil {
		a.t.Fatal(text)
	}
	return x
}

// titles lists what a calendar shows: the title, or that somebody is busy.
func (a *suite) titles(query string) string {
	a.t.Helper()
	var x struct {
		Days []struct {
			Date         string
			Whole, Items []struct{ Title, Time string }
			Away         []struct{ Text string }
		}
	}
	if e := json.Unmarshal([]byte(a.get("/api/calendar?"+query)), &x); e != nil {
		a.t.Fatal(e)
	}
	var out []string
	for _, d := range x.Days {
		for _, y := range d.Away {
			out = append(out, d.Date+" "+y.Text)
		}
		for _, y := range d.Whole {
			out = append(out, d.Date+" "+y.Title)
		}
		for _, y := range d.Items {
			out = append(out, d.Date+" "+y.Time+" "+y.Title)
		}
	}
	return strings.Join(out, "\n")
}

// A meeting about a customer stands in the calendar, on the page of the
// customer and in the inbox of whoever is asked, and nowhere else.
func TestCalendar(t *testing.T) {
	apart(t)
	a := calendarSuite(t,
		bk.Identity{Login: "admin", User: 1, Role: "admin", Secret: "admin", Purposes: []string{"sales"}},
		bk.Identity{Login: "maya", User: 2, Role: "project_manager", Secret: "maya"},
		bk.Identity{Login: "sam", User: 3, Role: "operator", Secret: "sam"},
		bk.Identity{Login: "noah", User: 4, Role: "sales", Secret: "noah", Purposes: []string{"sales"}},
		bk.Identity{Login: "priya", User: 5, Role: "people", Secret: "priya"})

	// The week before the holidays, as each of them sees it.
	a.token = "maya"
	week := a.titles("view=week&date=2026-12-23")
	has(t, week, "2026-12-21 09:00 to 09:30 Plan the week", "2026-12-23 13:00 to 14:00 Walk through the new layout", "2026-12-24 08:30 to 09:30 Dentist")
	without(t, a.titles("view=week&date=2026-12-28"), "Plan the week")
	has(t, a.titles("view=week&date=2027-01-05"), "2027-01-05 08:30 to 09:00 Plan the week")
	a.token = "sam"
	week = a.titles("view=week&date=2026-12-23&people=2")
	has(t, week, "08:30 to 09:30 Busy", "10:00 to 10:45 Busy", "Walk through the new layout")
	without(t, week+a.get("/app/calendar?date=2026-12-23&people=2")+a.get("/app/search?q=dentist")+a.get("/api/commands?q=dentist"), "Dentist", "Revised proposal")
	a.do("GET", "/app/meetings/6", "", 404)
	a.do("GET", "/api/calendar/meeting?id=6", "", 404)
	a.do("GET", "/api/meetings/6", "", 404)
	// The administrator meets no private meeting either.
	a.token = "admin"
	without(t, a.titles("view=week&date=2026-12-23&people=2")+a.get("/app/search?q=dentist"), "Dentist")
	// Leave that is approved shows, and why does not.
	a.token = "sam"
	away := a.titles("view=week&date=2026-12-29&people=1,3")
	has(t, away, "2026-12-29 Alex Morgan is away")
	without(t, away, "Holiday", "2026-12-24")

	// Everybody who reads the lead sees its demo, and can plan the next one.
	a.token = "noah"
	has(t, a.get("/app/leads/4"), "Demo for Birch &amp; Barrow", "Plan a meeting", "Mina Okafor")
	has(t, a.get("/app/accounts/1"), "Look back at the year with Northwind", "Elena Brooks")
	has(t, a.get("/app/opportunities/105"), "Security questions about the platform")
	has(t, a.get("/app/contacts/201"), "Contract with Elena Brooks")
	has(t, a.get("/app/projects/2"), "Review of the cold room sensors")
	x := a.meet(`{"do":"plan","title":"Prices for next year","start":"2027-01-13T10:00","minutes":30,"about":"accounts/1","place":"By phone","people":[2,{"contact":201},{"address":"guest@elsewhere.example"}]}`, 200)
	here := fmt.Sprintf("/app/meetings/%d", x.ID)
	has(t, a.get(here), "Prices for next year", "Northwind", "Elena Brooks", "guest@elsewhere.example", "Cancel meeting", "3 not answered")
	has(t, a.get("/app/accounts/1"), "Prices for next year")
	a.token = "maya"
	has(t, a.get("/app/inbox?source=calendar"), "Prices for next year", "Noah Patel invites you", `value="Maybe"`)
	page := a.get(here)
	has(t, page, "Do you come?")
	without(t, page, "guest@elsewhere.example", "elena.brooks@", "popovertarget=\"meeting-cancel")
	a.meet(fmt.Sprintf(`{"do":"answer","id":%d,"answer":"Yes"}`, x.ID), 200)
	without(t, a.get("/app/inbox?source=calendar"), "Prices for next year")
	a.meet(fmt.Sprintf(`{"do":"cancel","id":%d}`, x.ID), 403)
	// Priya reads neither the account nor the meeting.
	a.token = "priya"
	a.do("GET", here, "", 404)
	has(t, a.titles("view=day&date=2027-01-13&people=4"), "10:00 to 10:30 Busy")
	without(t, a.get("/app/search?q=prices+for+next")+a.get("/api/commands?q=prices+for+next"), "Prices for next year")
	a.meet(`{"do":"plan","title":"Smuggled","start":"2027-01-13T10:00","minutes":30,"about":"accounts/1"}`, 422)

	// Dragging sends a move, and undo brings the answers back.
	a.token = "noah"
	moved := a.meet(fmt.Sprintf(`{"do":"move","id":%d,"start":"2027-01-14T11:00"}`, x.ID), 200)
	has(t, a.get(here), "14 January 2027, 11:00 to 11:30", "3 not answered")
	a.do("POST", "/api/calendar", string(moved.Undo), 200)
	has(t, a.get(here), "13 January 2027, 10:00 to 10:30", "2 coming, 2 not answered")

	// A free time for two people who work, and not on their leave.
	var free struct{ Times []struct{ Start string } }
	json.Unmarshal([]byte(a.get("/api/calendar/free?people=1,4&minutes=60&from=2026-12-28&days=10")), &free)
	if len(free.Times) == 0 || !strings.HasPrefix(free.Times[0].Start, "2027-01-04T08:00") {
		t.Fatal(free)
	}
	// The pages of the day and an empty form start there too.
	a.token = "admin"
	has(t, a.get("/app/today"), "Meetings today", "No meetings today")
	has(t, a.get("/app/calendar?about=accounts/1"), "Northwind", "data-new-meeting")

	// An agent works with the same rights.
	a.token = "sam"
	has(t, a.rpc("tools/call", `{"name":"calendar","arguments":{"people":[2],"view":"week","date":"2026-12-24"}}`), "Busy", "Walk through the new layout")
	without(t, a.rpc("tools/call", `{"name":"calendar","arguments":{"people":[2],"view":"week","date":"2026-12-24"}}`), "Dentist")
	has(t, a.rpc("tools/call", `{"name":"find_free_time","arguments":{"people":[2,3],"minutes":30,"from":"2027-01-11"}}`), "2027-01-11T")
	var made planned
	json.Unmarshal([]byte(a.rpc("tools/call", `{"name":"plan_meeting","arguments":{"title":"Clean the saw","start":"2027-01-11T10:00","minutes":45,"people":[{"user":2}]}}`)), &made)
	has(t, a.rpc("tools/call", fmt.Sprintf(`{"name":"move_meeting","arguments":{"id":%d,"start":"2027-01-11T11:00"}}`, made.ID)), "Moved")
	has(t, a.titles("view=day&date=2027-01-11"), "11:00 to 11:45 Clean the saw")

	// The private address, once for programs and never for a page.
	var feed struct{ Path string }
	json.Unmarshal([]byte(a.do("POST", "/api/calendar/feed", `{"do":"new"}`, 200)), &feed)
	token := a.token
	a.token = "nobody"
	ics := a.get(feed.Path)
	has(t, ics, "BEGIN:VCALENDAR", "SUMMARY:Clean the saw", "SUMMARY:Plan the week")
	a.token = token
	without(t, a.get("/app/calendar"), strings.TrimSuffix(feed.Path[len(feed.Path)-20:], ".ics"))
	a.do("POST", "/api/calendar/feed", `{"do":"off"}`, 200)
	a.do("GET", feed.Path, "", 404)
}

// Somebody outside chooses a time, and learns nothing else.
func (a *suite) outside(method, path string, form url.Values) (int, string) {
	r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(form.Encode()))
	if method == "POST" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func TestCalendarBooking(t *testing.T) {
	apart(t)
	a, outbox := calendarOffice(t, bk.Identity{Login: "maya", User: 2, Role: "fulfillment", Secret: "maya"}, bk.Identity{Login: "sam", User: 3, Role: "support", Secret: "sam", Purposes: []string{"sales"}})
	code, page := a.outside("GET", "/portal/meet/maya-chen?zone=Europe/Berlin", nil)
	if code != http.StatusOK {
		t.Fatal(code, page)
	}
	has(t, page, "Call with Maya Chen", "Europe/Berlin", "10:00")
	without(t, page, "With Maya Chen", "Dentist", "Walk through", "Busy", "@fieldwork.example")
	if code, _ = a.outside("GET", "/portal/meet/nobody", nil); code != 404 {
		t.Fatal(code)
	}
	at := regexp.MustCompile(`at=([^"&]+)`).FindStringSubmatch(page)
	if at == nil {
		t.Fatal(page)
	}
	when, _ := url.QueryUnescape(at[1])
	if x, e := time.Parse(time.RFC3339, when); e != nil || x.Before(clock().Add(24*time.Hour)) {
		t.Fatal(when, e)
	}
	_, page = a.outside("GET", "/portal/meet/maya-chen?at="+url.QueryEscape(when), nil)
	stamp := regexp.MustCompile(`name="form" value="([^"]+)"`).FindStringSubmatch(page)
	if stamp == nil {
		t.Fatal(page)
	}
	form := url.Values{"at": {when}, "name": {"Rosa <b>Lind"}, "address": {"rosa@lind.example"}, "note": {"<script>alert(1)</script>"}, "form": {stamp[1]}}
	time.Sleep(3100 * time.Millisecond)
	if code, page = a.outside("POST", "/portal/meet/maya-chen", form); code != 303 {
		t.Fatal(code, page)
	}
	// The address that was typed confirms it. Before that nothing is planned.
	_, page = a.outside("GET", "/portal/meet/maya-chen", nil)
	has(t, page, "at=")
	a.token = "maya"
	without(t, a.get("/app/calendar?date="+when[:10]), "Rosa")
	letters, _ := filepath.Glob(filepath.Join(outbox, "*.eml"))
	if len(letters) != 1 {
		t.Fatal(letters)
	}
	raw, _ := os.ReadFile(letters[0])
	raw, _ = io.ReadAll(quotedprintable.NewReader(bytes.NewReader(raw)))
	without(t, string(raw), "Rosa", "alert")
	link := regexp.MustCompile(`https://fieldwork\.example(/portal/meet/maya-chen/confirm)\?key=(\S+)`).FindSubmatch(raw)
	if link == nil {
		t.Fatal(string(raw))
	}
	if code, page = a.outside("GET", string(link[1])+"?key="+string(link[2]), nil); code != 200 {
		t.Fatal(code, page)
	}
	has(t, page, "Confirm this time")
	if code, page = a.outside("POST", string(link[1]), url.Values{"key": {string(link[2])}}); code != 200 {
		t.Fatal(code, page)
	}
	has(t, page, "this time is yours")
	// The next one finds it taken.
	_, page = a.outside("GET", "/portal/meet/maya-chen", nil)
	without(t, page, url.QueryEscape(when), "at="+when)
	a.token = "maya"
	seen := a.get("/app/calendar?date=" + when[:10])
	has(t, seen, "Call with Maya Chen and Rosa")
	without(t, seen, "<b>Lind", "<script>alert")

	// Only its owner changes a page, and nobody makes one for somebody else.
	a.token = "sam"
	a.do("PATCH", "/api/booking_pages/1", `{"bkp_version":1,"bkp_length":10}`, 404)
	a.do("POST", "/api/booking_pages", `{"bkp_name":"For Maya","bkp_usr_fk":2,"bkp_word":"trick","booking_hours":[{"bkh_day":"Monday","bkh_from":"09:00","bkh_to":"12:00"}]}`, 403)
	mine := a.add("booking_pages", `{"bkp_name":"Repair questions","bkp_word":"repairs","booking_hours":[{"bkh_day":"Monday","bkh_from":"09:00","bkh_to":"12:00"}]}`)
	has(t, a.get(fmt.Sprintf("/app/booking_pages/%d", mine)), "/portal/meet/repairs", "Monday")
	a.do("POST", "/api/booking_pages", `{"bkp_name":"Twice","bkp_word":"repairs","booking_hours":[{"bkh_day":"Monday","bkh_from":"09:00","bkh_to":"12:00"}]}`, 422)
}

// Every role plans its own meetings and sees no more of others than it reads.
func TestCalendarRoles(t *testing.T) {
	apart(t)
	roles := strings.Fields("rep manager success executive assistant fulfillment finance buyer sales team project_manager support production operator quality people cashier store_manager")
	var people []bk.Identity
	for _, role := range roles {
		people = append(people, bk.Identity{Login: role, User: 3, Role: role, Secret: role})
	}
	a := calendarSuite(t, append(people, bk.Identity{Login: "maya", User: 2, Role: "manager", Secret: "maya"})...)
	a.token = "maya"
	secret := a.meet(`{"do":"plan","title":"Quiet word","start":"2027-02-01T10:00","minutes":30,"private":true}`, 200)
	plain := a.meet(`{"do":"plan","title":"Maya alone","start":"2027-02-01T12:00","minutes":30}`, 200)
	for _, role := range roles {
		a.token = role
		for _, bad := range []string{
			`{"do":"plan","title":"","start":"2027-02-02T10:00","minutes":30}`,
			`{"do":"plan","title":"Backwards","start":"2027-02-02T10:00","end":"2027-02-02T09:00"}`,
			`{"do":"plan","title":"Nowhere","start":"2027-02-02T10:00","minutes":30,"zone":"../../etc/passwd"}`,
			`{"do":"plan","title":"Forever","start":"2027-02-02T10:00","minutes":30,"repeat":"FREQ=SECONDLY"}`,
			`{"do":"plan","title":"Two lines","start":"2027-02-02T10:00","minutes":30,"people":[{"address":"a@b.example\r\nBcc: c@d.example"}]}`,
		} {
			if text := a.do("POST", "/api/calendar", bad, 422); text == "" {
				t.Fatal(role, bad)
			}
		}
		x := a.meet(`{"do":"plan","title":"<img src=x onerror=alert(1)>","start":"2027-02-01T09:00","minutes":30,"people":[2]}`, 200)
		day := a.titles("view=day&date=2027-02-01&people=3,2")
		has(t, day, "09:00 to 09:30 <img", "10:00 to 10:30 Busy", "12:00 to 12:30 Busy")
		without(t, day, "Quiet word", "Maya alone")
		a.do("GET", fmt.Sprintf("/api/calendar/meeting?id=%d", secret.ID), "", 404)
		a.do("GET", fmt.Sprintf("/api/calendar/meeting?id=%d", plain.ID), "", 404)
		a.meet(fmt.Sprintf(`{"do":"move","id":%d,"start":"2027-02-01T15:00"}`, plain.ID), 404)
		a.meet(fmt.Sprintf(`{"do":"cancel","id":%d}`, secret.ID), 404)
		without(t, a.do("GET", "/api/meetings", "", 200), "Quiet word", "Maya alone")
		// These two work through tools and have no pages at all.
		if role != "assistant" && role != "success" {
			page := a.get("/app/calendar?view=day&date=2027-02-01&people=3,2")
			has(t, page, "&lt;img", "data-plan-meeting")
			without(t, page, "<img src=x", "Quiet word", "Maya alone")
			has(t, a.get(fmt.Sprintf("/app/meetings/%d", x.ID)), "Cancel meeting")
			for _, view := range []string{"week", "month", "list", "nonsense"} {
				a.get("/app/calendar?view=" + view + "&date=2027-02-01&people=3,2,99,abc")
			}
		}
		a.meet(fmt.Sprintf(`{"do":"cancel","id":%d}`, x.ID), 200)
		// Lists behind the calendar stay behind it.
		for _, list := range []string{"calendar_feeds", "meeting_changes"} {
			a.do("GET", "/api/"+list, "", 404)
		}
		a.do("PATCH", fmt.Sprintf("/api/meetings/%d", plain.ID), `{"mee_version":1,"mee_name":"Mine now"}`, 404)
		a.do("DELETE", fmt.Sprintf("/api/meetings/%d", plain.ID), `{"mee_version":1}`, 403)
	}
}
