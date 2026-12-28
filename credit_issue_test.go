package erp_test

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	bk "github.com/ckluis/binnenkern/framework"
)

// Support asks for a credit on an issue. Finance makes the credit note from
// that issue or says no, and taking the note back opens the question again.
func TestCreditForAnIssue(t *testing.T) {
	apart(t)
	o := bk.Options{Now: clock, Dir: "app", FileDirectory: t.TempDir(), File: filepath.Join(t.TempDir(), "state.json"), HoldSchedules: true, DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{
		{Login: "helper", User: 3, Role: "support", Secret: "support", Purposes: []string{"sales"}},
		{Login: "controller", User: 4, Role: "finance", Secret: "finance"},
		{Login: "seller", User: 1, Role: "sales", Secret: "sales", Purposes: []string{"sales"}},
	}
	a := open(t, o)
	today := clock().UTC().Format("2006-01-02")
	state := func(id, want string) {
		t.Helper()
		if got := a.one("/api/issues/" + id)["iss_credit"]; fmt.Sprint(got) != want {
			t.Fatalf("the credit of issue %s is %v, wanted %s", id, got, want)
		}
	}
	credit := func(issue, line string, status int) string {
		t.Helper()
		return a.perform("credit_invoice", "invoices", "2", `,"crd_date":"`+today+`","crd_reason":"Broken gateway","crd_iss_fk":`+issue+`,"credit_lines":[{"crl_ivl_fk":`+line+`,"crl_quantity":1,"crl_returned":0}]`, status)
	}

	a.token = "support"
	id := idIn(t, a.do("POST", "/api/issues", `{"iss_name":"The gateway lost its settings","iss_acc_fk":4,"iss_eqp_fk":2,"iss_type":"Warranty"}`, 200))
	other := idIn(t, a.do("POST", "/api/issues", `{"iss_name":"Another customer","iss_acc_fk":5}`, 200))
	nobody := idIn(t, a.do("POST", "/api/issues", `{"iss_name":"Nobody we know"}`, 200))
	has(t, a.get("/issues/"+id), "Ask for a credit")
	lacks(t, a.get("/issues/"+nobody), "Ask for a credit")
	a.perform("ask_credit", "issues", nobody, `,"iss_credit_ask":"Money back"`, 409)
	a.perform("ask_credit", "issues", id, ``, 422)
	a.perform("ask_credit", "issues", id, `,"iss_credit_ask":"One unit, they keep the old one"`, 200)
	a.perform("ask_credit", "issues", id, `,"iss_credit_ask":"Again"`, 409)
	a.perform("ask_credit", "issues", other, `,"iss_credit_ask":"Something else"`, 200)
	state(id, "Asked")
	page := a.get("/issues/" + id)
	has(t, page, "One unit, they keep the old one", "Finance has this question", "Withdraw the credit")
	lacks(t, page, "Decline the credit", "Create credit note", "INV-2")
	a.do("POST", "/api/actions/credit_invoice", `{"id":2,"version":1,"crd_date":"`+today+`","crd_reason":"x"}`, 403)
	a.perform("decline_credit", "issues", id, `,"iss_credit_answer":"No"`, 403)
	// Nobody writes the outcome by hand.
	a.do("PATCH", "/api/issues/"+id, fmt.Sprintf(`{"iss_version":%v,"iss_credit":"Given"}`, a.one("/api/issues/" + id)["iss_version"]), 422)

	a.token = "finance"
	if !a.inbox().has("credits_asked/" + id) {
		t.Fatal("finance does not see that a credit was asked")
	}
	page = a.get("/issues/" + id)
	has(t, page, "One unit, they keep the old one", "Sensor gateway is on this invoice", "INV-2", "Create credit note", "Decline the credit", `name="crd_iss_fk" value="`+id+`"`)
	lacks(t, page, "INV-1<")
	// The issue belongs to the customer of the invoice and has the question.
	line := ""
	for _, x := range a.rows("invoice_lines") {
		if fmt.Sprint(x["ivl_inv_fk"]) == "2" && x["ivl_name"] == "Sensor gateway" {
			line = fmt.Sprint(x["ivl_id"])
		}
	}
	credit(other, line, 422)
	credit(nobody, line, 422)
	credit("99999", line, 403)
	credit(id, line, 200)
	state(id, "Given")
	note := fmt.Sprint(a.last("credits", "crd"))
	has(t, a.get("/issues/"+id), "Credit given.", "CRD-"+note)
	has(t, a.get("/credits/"+note), "ISS-"+id)
	credit(id, line, 422)
	if a.inbox().has("credits_asked/" + id) {
		t.Fatal("the credit was given and still waits")
	}
	a.perform("undo_credit", "credits", note, "", 200)
	state(id, "Asked")
	a.perform("decline_credit", "issues", id, ``, 422)
	a.perform("decline_credit", "issues", id, `,"iss_credit_answer":"The warranty ended"`, 200)
	state(id, "Declined")
	credit(id, line, 422)
	// A credit note that is for no issue stays as it was.
	a.perform("credit_invoice", "invoices", "2", `,"crd_date":"`+today+`","crd_reason":"Kindness","credit_lines":[{"crl_ivl_fk":`+line+`,"crl_quantity":1,"crl_returned":0}]`, 200)
	state(id, "Declined")

	a.token = "support"
	has(t, a.get("/issues/"+id), "No credit.", "The warranty ended", "Ask for a credit")
	a.perform("ask_credit", "issues", id, `,"iss_credit_ask":"It ends next year, please look again"`, 200)
	lacks(t, a.get("/issues/"+id), "The warranty ended")
	a.perform("withdraw_credit", "issues", id, "", 200)
	state(id, "<nil>")
	lacks(t, a.get("/issues/"+id), "please look again")

	// The same complaint came in twice. A question to finance is answered or
	// taken back before one of the two goes away, or both would be credited.
	twin := idIn(t, a.do("POST", "/api/issues", `{"iss_name":"The gateway lost its settings, again","iss_acc_fk":4,"iss_eqp_fk":2}`, 200))
	a.perform("ask_credit", "issues", twin, `,"iss_credit_ask":"Money back"`, 200)
	a.perform("merge_issue", "issues", twin, `,"iss_iss_duplicate_fk":`+id, 409)
	a.perform("solve_issue", "issues", twin, `,"iss_solution":"Replaced"`, 409)
	a.perform("ask_credit", "issues", id, `,"iss_credit_ask":"Money back"`, 200)

	// A credit that was given stands until it is taken back, and then the issue
	// is open again, also when it was solved.
	a.token = "finance"
	credit(id, line, 200)
	note = fmt.Sprint(a.last("credits", "crd"))
	a.token = "support"
	a.perform("ask_credit", "issues", id, `,"iss_credit_ask":"Some more"`, 409)
	a.perform("take_issue", "issues", id, "", 200)
	// The credited issue cannot go into the other one, which could then be
	// credited too. The other way round is fine.
	a.perform("withdraw_credit", "issues", twin, "", 200)
	a.perform("merge_issue", "issues", id, `,"iss_iss_duplicate_fk":`+twin, 409)
	a.perform("merge_issue", "issues", twin, `,"iss_iss_duplicate_fk":`+id, 200)
	a.perform("solve_issue", "issues", id, `,"iss_solution":"Money back"`, 200)
	a.perform("ask_credit", "issues", id, `,"iss_credit_ask":"Some more"`, 409)
	a.token = "finance"
	a.perform("undo_credit", "credits", note, "", 200)
	state(id, "Asked")
	if got := a.one("/api/issues/" + id)["iss_status"]; got != "Open" {
		t.Fatal("the issue without its credit is", got)
	}
	a.perform("decline_credit", "issues", id, `,"iss_credit_answer":"Once is enough"`, 200)
	a.token = "support"
	if !a.inbox().has("credits_decided/" + id) {
		t.Fatal("support does not hear what finance decided")
	}
	a.perform("solve_issue", "issues", id, `,"iss_solution":"Explained"`, 200)

	// One unit was asked for. A product on two lines is still filled in once.
	a.token = "finance"
	bill := idIn(t, a.do("POST", "/api/invoices", `{"inv_name":"Two halls","inv_acc_fk":4,"inv_issued":"`+today+`","inv_due":"`+today+`","invoice_lines":[{"ivl_name":"Hall A","ivl_prd_fk":3,"ivl_quantity":5,"ivl_price":10},{"ivl_name":"Hall B","ivl_prd_fk":3,"ivl_quantity":5,"ivl_price":10}]}`, 200))
	a.perform("post_invoice", "invoices", bill, "", 200)
	a.token = "support"
	halls := idIn(t, a.do("POST", "/api/issues", `{"iss_name":"`+strings.Repeat("Größe ", 40)+`","iss_acc_fk":4,"iss_prd_fk":3}`, 200))
	a.perform("ask_credit", "issues", halls, `,"iss_credit_ask":"One unit"`, 200)
	a.token = "finance"
	_, page, _ = strings.Cut(a.get("/issues/"+halls), `id="credit_invoice-`+bill+`"`)
	page, _, _ = strings.Cut(page, "</form>")
	found := regexp.MustCompile(`crl_quantity\]"[^>]* value="([^"]*)"`).FindAllStringSubmatch(page, -1)
	if len(found) != 2 || found[0][1] != "1" || found[1][1] != "0" {
		t.Fatal("the form fills in", found)
	}
	if reason := regexp.MustCompile(`name="crd_reason"[^>]* value="([^"]*)"`).FindStringSubmatch(page); len(reason) != 2 || len([]rune(reason[1])) > 160 || !strings.HasPrefix(reason[1], "Größe") {
		t.Fatal("the reason is", reason)
	}

	// The issue turns out to be of somebody else. Taking the credit back does
	// not ask for the money of that customer.
	a.perform("credit_invoice", "invoices", bill, `,"crd_date":"`+today+`","crd_reason":"Hall","crd_iss_fk":`+halls+`,"credit_lines":[{"crl_ivl_fk":`+fmt.Sprint(a.last("invoice_lines", "ivl"))+`,"crl_quantity":1,"crl_returned":0}]`, 200)
	note = fmt.Sprint(a.last("credits", "crd"))
	a.token = "support"
	a.do("PATCH", "/api/issues/"+halls, fmt.Sprintf(`{"iss_version":%v,"iss_acc_fk":5}`, a.one("/api/issues/" + halls)["iss_version"]), 200)
	a.token = "finance"
	a.perform("undo_credit", "credits", note, "", 200)
	state(halls, "<nil>")

	a.token = "sales"
	a.perform("ask_credit", "issues", id, `,"iss_credit_ask":"Money back"`, 403)
}
