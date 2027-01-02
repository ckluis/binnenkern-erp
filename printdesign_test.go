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

	// One name for two pieces would hide or name both at once.
	files, _ := filepath.Glob("app/components/print-*.html")
	marks := regexp.MustCompile(`<(\w+)[^>]* data-piece="([^"]+)"`)
	for _, path := range files {
		raw, _ := os.ReadFile(path)
		tags := map[string]string{}
		for _, m := range marks.FindAllStringSubmatch(string(raw), -1) {
			if was := tags[m[2]]; was != "" && was != m[1] {
				t.Errorf("%s has two pieces with the name %s", path, m[2])
			}
			tags[m[2]] = m[1]
		}
	}
	// What the law asks for stays, and the name of the company only makes room
	// for its logo.
	for _, name := range []string{"company_address", "company_taxid", "invoice_date", "quantity"} {
		has(t, a.do("POST", "/api/print-designs", fmt.Sprintf(`{"op":"save","resource":"invoices","design":{"hidden":[%q]}}`, name), 422), "not complete without")
	}
	name := regexp.MustCompile(`data-piece="company"`)
	if !name.MatchString(preview("invoices", `{"hidden":["company"]}`)) {
		t.Error("a document without a logo lost the name of the company")
	}
	a.do("POST", "/api/print-designs", `{"op":"save","resource":"works","design":{"texts":{"text1":"Made before {wor_due}"},"foot":"Our foot"}}`, 200)

	// Each language has its own words, also around a field, and the foot is in
	// the language of the paper.
	for from, to := range map[string]string{"Made before {wor_due}": "Gemaakt voor {wor_due}", "Our foot": "Onze voet"} {
		a.do("POST", "/api/translations", fmt.Sprintf(`{"op":"save","language":"nl","text":%q,"words":%q}`, from+" (own)", to), 200)
	}
	has(t, a.get("/print/works/1?language=nl-NL"), "Gemaakt voor", "in=nl-NL")
	has(t, a.get("/print.css?for=works&in=nl-NL"), "Onze voet")
	has(t, a.get("/print.css?for=works&in=en-US"), "Our foot")
	// Two fields with the same label stay apart.
	fields := map[string]bool{}
	var page struct {
		Fields []struct{ Name, Label string }
	}
	if e := json.Unmarshal([]byte(a.get("/api/print-designs?resource=shifts")), &page); e == nil {
		for _, f := range page.Fields {
			if fields[strings.ToLower(f.Label)] {
				t.Errorf("two fields are called %s", f.Label)
			}
			fields[strings.ToLower(f.Label)] = true
		}
	}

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
	// A picture that says one size and has no dots.
	send([]byte("GIF89a\x04\x00\x04\x00\x80\x00\x00\x00\x00\x00\xff\xff\xff,\x00\x00\x00\x00\x00\x00\x04\x00\x00\x02\x01\x44\x00;"), 422)
	send(logo.Bytes(), 200)
	without(t, a.get("/api/attachments?about=company/1"), "logo.png")
	if name.MatchString(preview("invoices", `{"hidden":["company"]}`)) {
		t.Error("the name of the company stays beside its logo")
	}
	a.token = "sales"
	small, e := png.Decode(strings.NewReader(a.get("/print-logo")))
	if e != nil || small.Bounds().Dx() != 900 || small.Bounds().Dy() != 150 {
		t.Fatal(e, small)
	}
	sheet := a.get("/app/print/quotes/1")
	has(t, sheet, "data-logo", `src="/print-logo?v=`)
	has(t, a.get("/print/quotes/1?pdf=1"), "/XObject", "/Width 900")
	a.token = "admin"
	send(nil, 200)
	a.do("GET", "/print-logo", "", 404)
	without(t, a.get("/print/quotes/1?pdf=1"), "/XObject")
	without(t, a.get("/print/quotes/1"), "data-logo")
}
