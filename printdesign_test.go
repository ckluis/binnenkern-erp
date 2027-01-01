package erp_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Every kind of document can be arranged, and keeps all it says.
func TestPrintDesigner(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, FixedPages: true, Dir: "app", FileDirectory: t.TempDir(), DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != ""}
	if o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	} else {
		o.File = filepath.Join(t.TempDir(), "s.json")
	}
	for _, x := range []string{"admin", "sales"} {
		o.Identities = append(o.Identities, bk.Identity{Login: x, User: 1, Role: x, Secret: x})
	}
	a := open(t, o)
	a.token = "admin"
	type design struct {
		Types  []struct{ Route string }
		Sample int
		Groups []struct {
			Kind  string
			Items []struct {
				Name, Title string
				Kept        bool
			}
		}
	}
	read := func(route string) (x design) {
		t.Helper()
		if e := json.Unmarshal([]byte(a.get("/api/print-designs?resource="+route)), &x); e != nil {
			t.Fatal(e)
		}
		return x
	}
	preview := func(route, design string) string {
		t.Helper()
		var x struct{ HTML string }
		if e := json.Unmarshal([]byte(a.do("POST", "/api/print-designs", fmt.Sprintf(`{"op":"preview","resource":%q,"design":%s}`, route, design), 200)), &x); e != nil {
			t.Fatal(e)
		}
		return x.HTML
	}
	text := regexp.MustCompile(`<section class="bk-text bk-keep"><p>More</p></section>`)
	drawn, types := 0, read("all").Types
	for _, kind := range types {
		x := read(kind.Route)
		names := map[string]bool{}
		var order, hidden []string
		for _, g := range x.Groups {
			for _, p := range g.Items {
				if names[p.Name] || p.Title == "" {
					t.Errorf("%s has %q twice, or without words", kind.Route, p.Name)
				}
				names[p.Name] = true
				order = append([]string{p.Name}, order...)
				if !p.Kept {
					hidden = append(hidden, p.Name)
				}
			}
		}
		if x.Sample == 0 {
			continue
		}
		drawn++
		usual := preview(kind.Route, `{}`)
		if more := preview(kind.Route, `{"texts":{"text1":"More"}}`); text.ReplaceAllString(more, "") != usual || more == usual {
			t.Errorf("%s is different with a text", kind.Route)
		}
		// Saving takes a while with a database, so a few stand for all there.
		if o.DatabaseURL != "" && drawn%8 != 1 {
			continue
		}
		both, _ := json.Marshal(map[string]any{"order": order, "hidden": hidden, "title": "Other"})
		a.do("POST", "/api/print-designs", fmt.Sprintf(`{"op":"save","resource":%q,"design":%s}`, kind.Route, both), 200)
		has(t, a.get(fmt.Sprintf("/print/%s/%d?pdf=1", kind.Route, x.Sample)), "%PDF-1.4")
		a.do("POST", "/api/print-designs", fmt.Sprintf(`{"op":"reset","resource":%q}`, kind.Route), 200)
		has(t, a.get("/own_prints?of="+kind.Route), "data-design-preview", "Look")
	}
	if drawn < 15 {
		t.Errorf("only %d of %d kinds have a record to draw", drawn, len(types))
	}
	has(t, a.get("/own_prints"), "All documents", "Add the logo")

	// The logo is for whoever may change the company, and for every document.
	send := func(raw []byte, status int) string {
		t.Helper()
		var body bytes.Buffer
		form := multipart.NewWriter(&body)
		if raw == nil {
			form.WriteField("do", "remove")
		} else if w, e := form.CreateFormFile("file", "a.png"); e == nil {
			w.Write(raw)
		}
		form.Close()
		return a.form("/api/print-logo", form.FormDataContentType(), &body, status)
	}
	dots := image.NewNRGBA(image.Rect(0, 0, 1800, 300))
	for i := range dots.Bounds().Dx() {
		dots.Set(i, i%300, color.NRGBA{200, 20, 20, 255})
	}
	var logo bytes.Buffer
	png.Encode(&logo, dots)
	a.token = "sales"
	send(logo.Bytes(), 403)
	a.do("GET", "/print-logo", "", 404)
	a.token = "admin"
	send([]byte("<svg/>"), 422)
	send(logo.Bytes(), 200)
	a.token = "sales"
	small, e := png.Decode(strings.NewReader(a.get("/print-logo")))
	if e != nil || small.Bounds().Dx() != 900 || small.Bounds().Dy() != 150 {
		t.Fatal(e, small)
	}
	page := a.get("/app/print/quotes/1")
	has(t, page, "data-logo", `src="/print-logo?v=`)
	has(t, a.get("/print/quotes/1?pdf=1"), "/XObject", "/Width 900")
	a.token = "admin"
	send(nil, 200)
	a.do("GET", "/print-logo", "", 404)
	without(t, a.get("/print/quotes/1?pdf=1"), "/XObject")
	without(t, a.get("/print/quotes/1"), "data-logo")
}
