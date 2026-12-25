package erp_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// tablet is a browser without a sign-in.
type tablet struct {
	a       *suite
	cookies map[string]string
	// secretive is true after a page that keeps its address to itself. A
	// browser then does not say where a form comes from either.
	secretive bool
}

func (d *tablet) ask(method, path string, form url.Values) *httptest.ResponseRecorder {
	d.a.t.Helper()
	r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(form.Encode()))
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Origin", "http://localhost")
		if d.secretive {
			r.Header.Set("Origin", "null")
		}
	}
	r.Header.Set("Accept", "text/html")
	r.Header.Set("Sec-Fetch-Mode", "navigate")
	for name, value := range d.cookies {
		r.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	w := httptest.NewRecorder()
	d.a.h.ServeHTTP(w, r)
	d.secretive = w.Header().Get("Referrer-Policy") == "no-referrer"
	for _, c := range w.Result().Cookies() {
		d.cookies[c.Name] = c.Value
	}
	return w
}
func (d *tablet) sees(path string, status int, words ...string) string {
	d.a.t.Helper()
	w := d.ask("GET", path, nil)
	if w.Code != status {
		d.a.t.Fatalf("GET %s: %d, want %d: %.600s", path, w.Code, status, w.Body)
	}
	has(d.a.t, w.Body.String(), words...)
	return w.Body.String()
}

var doorForm = regexp.MustCompile(`name="form" value="([^"]+)"`)

// clock opens the page of a person and sends their code.
func (d *tablet) clock(who, code, do string, status int, words ...string) (string, url.Values) {
	d.a.t.Helper()
	page := d.sees("/door/?who="+who, 200)
	form := url.Values{"who": {who}, "code": {code}, "do": {do}, "form": {doorForm.FindStringSubmatch(page)[1]}}
	w := d.ask("POST", "/door/", form)
	if w.Code != status {
		d.a.t.Fatalf("clock %s of %s: %d, want %d: %.900s", do, who, w.Code, status, w.Body)
	}
	has(d.a.t, w.Body.String(), words...)
	return w.Body.String(), form
}

// sends a form from a page of the application.
func (a *suite) sends(path string, status int, values ...string) string {
	a.t.Helper()
	form := url.Values{}
	for i := 0; i < len(values); i += 2 {
		form.Set(values[i], values[i+1])
	}
	r := httptest.NewRequest("POST", "http://localhost"+path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Accept", "text/html")
	r.Header.Set("Authorization", "Bearer "+a.token)
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	if w.Code != status {
		a.t.Fatalf("%s POST %s %v: %d, want %d: %.600s", a.token, path, values, w.Code, status, w.Body)
	}
	return w.Body.String()
}

var (
	doorLink = regexp.MustCompile(`value="http://localhost(/door/set\?key=[^"]+)"`)
	bigCode  = regexp.MustCompile(`bigcode">(\d{6})<`)
)

func (a *suite) door(name string) *tablet {
	a.t.Helper()
	page := a.sends("/doors", 200, "do", "add", "name", name)
	d := &tablet{a: a, cookies: map[string]string{}}
	path := doorLink.FindStringSubmatch(page)[1]
	d.sees(path, 200, "Use this device as a clock", name)
	key := strings.TrimPrefix(path, "/door/set?key=")
	if w := d.ask("POST", "/door/set", url.Values{"key": {key}}); w.Code != 303 {
		a.t.Fatal(w.Code, w.Body)
	}
	other := &tablet{a: a, cookies: map[string]string{}}
	other.sees(path, 410, "no longer works")
	if w := other.ask("POST", "/door/set", url.Values{"key": {key}}); w.Code != 410 || len(other.cookies) > 0 {
		a.t.Fatal("a link works twice", w.Code)
	}
	return d
}

// Two people use the clock at the door, and neither sees the other.
func TestDoor(t *testing.T) {
	apart(t)
	a := openPeople(t)
	stranger := &tablet{a: a, cookies: map[string]string{}}
	stranger.sees("/door/", 403, "This device is not a clock")
	if s := stranger.sees("/door/?who=3", 403); strings.Contains(s, "Sam") {
		t.Fatal("a stranger sees a name")
	}
	for _, token := range []string{"sam", "maya", "noah"} {
		a.token = token
		a.sends("/doors", 403, "do", "add", "name", "Mine")
		a.do("GET", "/doors", "", 404)
	}
	a.token = "people"
	a.change("employees", 3, "emp", `"emp_clocks":true`, 200)
	d := a.door("Front door")
	page := d.sees("/door/", 200, "Sam", "Priya Nair", "Front door")
	lacks(t, page, "Maya", "08:", "09:", "Clocked in", "running", "since")
	has(t, a.get("/doors"), "Front door", "Used today", "No code yet")
	has(t, a.sends("/doors", 200, "do", "add", "name", "front DOOR"), "a device with this name already")

	// Personnel hand out a code, and somebody chooses one.
	priya := bigCode.FindStringSubmatch(a.sends("/doors", 200, "do", "code", "id", "5"))[1]
	lacks(t, a.get("/doors"), priya)
	has(t, a.sends("/doors", 200, "do", "code", "id", "2"), "does not use the clock")
	a.token = "sam"
	const sam = "804715"
	has(t, a.sends("/clock", 200, "code", "123456", "again", "123456"), "easy to guess")
	has(t, a.sends("/clock", 200, "code", sam, "again", "804716"), "not the same")
	d.clock("3", sam, "in", 422, "not right")
	has(t, a.sends("/clock", 200, "code", sam, "again", sam), "Your code is saved")
	a.token = "maya"
	has(t, a.sends("/clock", 200, "code", sam, "again", sam), "do not use the clock")

	d.clock("3", priya, "in", 422, "not right")
	d.clock("3", sam, "out", 409, "You are not clocked in")
	page, form := d.clock("3", sam, "in", 200, "Clocked in", "12:")
	lacks(t, page, "Priya", "week")
	d.clock("3", sam, "in", 409, "already clocked in, since 12:")
	// The page that was sent cannot be sent again by who comes next.
	form.Set("do", "out")
	if w := d.ask("POST", "/door/", form); w.Code != 303 {
		t.Fatal("a page works twice", w.Code)
	}
	lacks(t, d.sees("/door/", 200), "12:", "Clocked")
	lacks(t, d.sees("/door/?who=3", 200), "12:", "Clocked in", "since")
	d.clock("5", sam, "in", 422, "not right")

	a.token = "sam"
	x := a.latestOf("clockings", "clk_id", map[string]any{"clk_usr_fk": 3})
	a.is("state", x["clk_status"], "Running")
	a.is("source", x["clk_source"], "On the clock")
	d.clock("3", sam, "out", 200, "Clocked out", "12:")
	a.is("stopped", a.entry("clockings", fmt.Sprint(x["clk_id"]))["clk_status"], "Done")
	a.token = "admin"
	lacks(t, a.everywhere("/clockings/"+fmt.Sprint(x["clk_id"]), "/api/clockings", "/api/activity/clockings/"+fmt.Sprint(x["clk_id"]), "/api/graph"), "Front door", priya, sam)

	// The key of the device opens nothing but the clock.
	for _, path := range []string{"/", "/home", "/clockings", "/employees/3", "/api/employees", "/api/clockings", "/api/graph", "/me", "/doors", "/access", "/portal/", "/mcp"} {
		w, other := d.ask("GET", path, nil), stranger.ask("GET", path, nil)
		if w.Code != other.Code || w.Header().Get("Location") != other.Header().Get("Location") || path != "/" && w.Code < 300 || strings.Contains(w.Body.String(), "Sam ") {
			t.Fatalf("the device opens %s: %d, a stranger %d", path, w.Code, other.Code)
		}
	}
	for _, path := range []string{"/door/api/employees", "/door/../employees", "/door/doors"} {
		if w := d.ask("GET", path, nil); w.Code < 300 {
			t.Fatalf("the device opens %s: %d", path, w.Code)
		}
	}
	if w := d.ask("POST", "/api/actions/clock_in", url.Values{"id": {"3"}, "version": {"1"}}); w.Code < 300 {
		t.Fatal("the device sends an action")
	}
	// Somebody who does not use the clock has no page here.
	d.sees("/door/?who=2", 303)
	form.Set("who", "2")
	if w := d.ask("POST", "/door/", form); w.Code != 303 {
		t.Fatal("somebody without a clock uses it", w.Code)
	}
}

// Guessing ends, also when many try at once, and a device that is taken away
// is nothing any more.
func TestDoorKeepsOthersOut(t *testing.T) {
	apart(t)
	a := openPeople(t)
	a.token = "people"
	d := a.door("Front door")
	code := bigCode.FindStringSubmatch(a.sends("/doors", 200, "do", "code", "id", "5"))[1]
	wrong := "730184"
	if wrong == code {
		wrong = "730185"
	}
	page := d.sees("/door/?who=5", 200)
	var wait sync.WaitGroup
	var mu sync.Mutex
	checked := 0
	for i := range 12 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			one := &tablet{a: a, cookies: map[string]string{}}
			for k, v := range d.cookies {
				one.cookies[k] = v
			}
			w := one.ask("POST", "/door/", url.Values{"who": {"5"}, "code": {wrong}, "do": {"in"}, "form": {doorForm.FindStringSubmatch(page)[1] + fmt.Sprint(i)}})
			mu.Lock()
			defer mu.Unlock()
			if strings.Contains(w.Body.String(), "not right") {
				checked++
			}
		}()
	}
	wait.Wait()
	a.is("codes that were checked", checked, 5)
	d.clock("5", code, "in", 422, "Too many attempts")
	// A new code works at once, and the old one never again.
	next := bigCode.FindStringSubmatch(a.sends("/doors", 200, "do", "code", "id", "5"))[1]
	if next != code {
		d.clock("5", code, "in", 422, "not right")
	}

	// Somebody who no longer uses the clock is gone from the door.
	a.change("employees", 5, "emp", `"emp_clocks":false`, 200)
	lacks(t, d.sees("/door/", 200), "Priya")
	d.ask("GET", "/door/?who=5", nil)
	a.change("employees", 5, "emp", `"emp_clocks":true`, 200)

	id := regexp.MustCompile(`name="id" value="(\d+)"><button class="outline" name="do" value="link"`).FindStringSubmatch(a.get("/doors"))[1]
	link := doorLink.FindStringSubmatch(a.sends("/doors", 200, "do", "link", "id", id))[1]
	d.sees("/door/", 200)
	other := &tablet{a: a, cookies: map[string]string{}}
	if w := other.ask("POST", "/door/set", url.Values{"key": {strings.TrimPrefix(link, "/door/set?key=")}}); w.Code != 303 {
		t.Fatal(w.Code)
	}
	d.sees("/door/", 403)
	other.sees("/door/", 200)
	a.sends("/doors", 200, "do", "remove", "id", id)
	other.sees("/door/", 403, "not a clock")
}
