package erp_test

import (
	"bytes"
	"fmt"
	"html"
	"mime/multipart"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Each supplier fills in their own prices on a page behind the link in the
// email, and the buyer finds them side by side.
func TestSuppliersEnterTheirPrices(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), Address: "https://erp.example", Mailer: &bk.Mailer{Folder: t.TempDir(), From: "office@fieldwork.example"}, DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != "", Accounts: true}
	if o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{{Login: "alex", User: 1, Role: "admin", Secret: "admin"}, {Login: "sam", User: 3, Role: "buyer", Secret: "buyer"}, {Login: "noah", User: 4, Role: "finance", Secret: "finance"}}
	a := open(t, o)
	a.token = "admin"
	abroad := a.add("suppliers", `{"sup_name":"Van Dijk","sup_category":"Devices","sup_email":"verkoop@vandijk.example","sup_currency":"EUR","sup_language":"nl-NL"}`)
	a.token = "buyer"
	id := a.add("quote_requests", fmt.Sprintf(`{"rfq_name":"Gateways","rfq_until":"2026-12-30","rfq_notes":"In one box, please.","request_lines":[{"rql_prd_fk":7,"rql_quantity":10},{"rql_name":"Mounting","rql_quantity":2}],"request_suppliers":[{"rqs_sup_fk":6},{"rqs_sup_fk":%d}]}`, abroad))
	a.does("send_request", "quote_requests", id, "", 200)
	first, second := a.last("supplier_quotes", "sqo")-1, a.last("supplier_quotes", "sqo")

	// The email has the link, and so does the page of the buyer. Who cannot enter
	// prices does not see it.
	link := regexp.MustCompile(`https://erp\.example(/portal/answer/prices/[0-9]+-[0-9a-f]{40})`)
	find := func(path string) string {
		t.Helper()
		m := link.FindStringSubmatch(a.get(path))
		if m == nil {
			t.Fatal("no link on", path)
		}
		return m[1]
	}
	at, dutch := find(fmt.Sprintf("/email?about=supplier_quotes/%d", first)), find(fmt.Sprintf("/email?about=supplier_quotes/%d", second))
	if at != find(fmt.Sprintf("/supplier_quotes/%d", first)) || at == dutch {
		t.Fatal(at, dutch)
	}
	letter := regexp.MustCompile(`(?s)<textarea[^>]*name="body"[^>]*>(.*?)</textarea>`).FindStringSubmatch(a.get(fmt.Sprintf("/email?about=supplier_quotes/%d", first)))
	has(t, letter[1], at)
	a.email(200, "about", fmt.Sprintf("supplier_quotes/%d", first), "to", "sales@ridgeline.example", "subject", "Prices", "body", html.UnescapeString(letter[1]))
	// Finance reads that email, and not the address in it.
	a.token = "finance"
	page := a.get(fmt.Sprintf("/supplier_quotes/%d", first))
	without(t, page, "/portal/answer/")
	has(t, page, "[private link]")
	without(t, a.get(fmt.Sprintf("/email?about=supplier_quotes/%d", first)), "/portal/answer/")
	a.token = "buyer"

	c := &customer{t: t, h: a.h, cookies: map[string]string{}}
	page = c.do("GET", at, 200)
	has(t, page, "Your prices", fmt.Sprintf("RFQ-%d", id), "Gateways", "Ridgeline Devices", "In one box, please.", "Mounting", "USD")
	without(t, page, "Van Dijk", "Sam Rivera")
	has(t, c.do("GET", dutch, 200), "Jouw prijzen", "EUR", `lang="nl"`)
	inputs := func(page string) (names []string, version string) {
		for _, m := range regexp.MustCompile(`name="(sql_price-[0-9]+)"`).FindAllStringSubmatch(page, -1) {
			names = append(names, m[1])
		}
		return names, portalAt.FindStringSubmatch(page)[1]
	}
	lines, version := inputs(page)
	if len(lines) != 2 {
		t.Fatal(lines)
	}
	has(t, c.do("POST", at, 422, "version", version, "sqo_reference", "RD-1"), "Price for one", "RD-1")
	a.holds("supplier_quotes", first, map[string]any{"sqo_status": "Asked", "sqo_reference": nil})
	has(t, c.do("POST", at, 422, "version", version, lines[0], "1.234"), "can have 2 decimals at most", "1.234")

	// The first answer comes with the quotation as a file.
	send := func(status int, fields map[string]string, files ...string) *httptest.ResponseRecorder {
		t.Helper()
		var body bytes.Buffer
		f := multipart.NewWriter(&body)
		for k, v := range fields {
			f.WriteField(k, v)
		}
		for _, name := range files {
			part, _ := f.CreateFormFile("files", name)
			part.Write([]byte("%PDF-1.4 our quotation"))
		}
		f.Close()
		r := httptest.NewRequest("POST", "http://localhost"+at, &body)
		r.Header.Set("Content-Type", f.FormDataContentType())
		w := httptest.NewRecorder()
		a.h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatal(w.Code, w.Body.String())
		}
		return w
	}
	w := send(303, map[string]string{"version": version, lines[0]: "400", lines[1]: "30", "sqo_extra": "25", "sqo_delivery": "2027-01-11", "sqo_valid": "2027-02-28", "sqo_reference": "RD-1", "sqo_notes": "Two boxes", "sqo_ter_fk": "3"}, "quotation.pdf")
	has(t, c.do("GET", w.Header().Get("Location"), 200), "We have your prices", "$4,085.00")
	a.holds("supplier_quotes", first, map[string]any{"sqo_status": "Answered", "sqo_goods": 4060, "sqo_amount": 4085, "sqo_missing": 0, "sqo_reference": "RD-1", "sqo_notes": "Two boxes", "sqo_delivery": "2027-01-11", "sqo_ter_fk": 1})
	page = a.get(fmt.Sprintf("/supplier_quotes/%d", first))
	has(t, page, "quotation.pdf", "Ridgeline Devices")

	// They can send better versions, up to nine files in all. What does not fit
	// changes nothing.
	better := func(status int, price string, files ...string) string {
		t.Helper()
		_, version := inputs(c.do("GET", at, 200))
		return send(status, map[string]string{"version": version, lines[0]: price, lines[1]: "30", "sqo_extra": "25", "sqo_delivery": "2027-01-11"}, files...).Body.String()
	}
	better(303, "400", "b1.pdf", "b2.pdf", "b3.pdf")
	better(303, "400", "c1.pdf", "c2.pdf", "c3.pdf")
	has(t, better(422, "1", "d1.pdf", "d2.pdf", "d3.pdf"), "You have sent 7 files, and there is no room for more")
	a.holds("supplier_quotes", first, map[string]any{"sqo_goods": 4060})
	better(303, "400", "d1.pdf", "d2.pdf")
	better(422, "1", "e1.pdf")
	page = a.get(fmt.Sprintf("/supplier_quotes/%d", first))
	has(t, page, "quotation.pdf", "c3.pdf", "d2.pdf")
	without(t, page, "d3.pdf", "e1.pdf")
	better(303, "400")

	// The other one leaves a price out, in their own currency, and changes it.
	lines, version = inputs(c.do("GET", dutch, 200))
	c.do("POST", dutch, 303, "version", version, lines[0], "390")
	a.holds("supplier_quotes", second, map[string]any{"sqo_status": "Answered", "sqo_currency": "EUR", "sqo_goods": 3900, "sqo_missing": 1})
	lines, version = inputs(c.do("GET", dutch, 200))
	c.do("POST", dutch, 303, "version", version, lines[0], "380")
	c.do("POST", dutch, 409, "version", version, lines[0], "1")
	a.holds("supplier_quotes", second, map[string]any{"sqo_goods": 3800})
	a.holds("quote_requests", id, map[string]any{"rfq_waiting": 0, "rfq_answers": 2})

	// Once the buyer has ordered, it is over for everybody.
	a.does("order_offer", "supplier_quotes", first, `"pur_due":"2027-01-11"`, 200)
	for _, path := range []string{at, dutch} {
		without(t, c.do("GET", path, 200), "<form")
		c.do("POST", path, 422, "version", version, lines[0], "1")
	}
	has(t, c.do("GET", at, 200), "This is closed")
	if strings.Contains(a.get(fmt.Sprintf("/supplier_quotes/%d", second)), "/portal/answer/") {
		t.Fatal("a closed request still has a link")
	}

	// A supplier who has nothing says so, with a reason.
	id = a.add("quote_requests", `{"rfq_name":"Cables","request_lines":[{"rql_name":"Cable","rql_quantity":5}],"request_suppliers":[{"rqs_sup_fk":6}]}`)
	a.does("send_request", "quote_requests", id, "", 200)
	no := a.last("supplier_quotes", "sqo")
	at = find(fmt.Sprintf("/supplier_quotes/%d", no))
	_, version = inputs(c.do("GET", at, 200))
	c.do("POST", at, 303, "do", "decline_request", "version", version, "sqo_reason", "Not our trade")
	has(t, c.do("GET", c.to, 200), "Thank you for telling us")
	a.holds("supplier_quotes", no, map[string]any{"sqo_status": "Declined", "sqo_reason": "Not our trade"})
}
