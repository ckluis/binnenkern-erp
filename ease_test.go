package erp_test

import (
	"fmt"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

func easy(t *testing.T, now ...func() time.Time) *suite {
	t.Helper()
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", FileDirectory: t.TempDir(), Mailer: &bk.Mailer{Folder: t.TempDir(), From: "office@fieldwork.example"}, DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: os.Getenv("BK_COMMERCE_DB") != ""}
	if o.InitDatabase {
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	for _, f := range now {
		o.Now = f
	}
	for i, role := range []string{"admin", "sales", "buyer", "finance", "support", "production", "operator", "fulfillment"} {
		o.Identities = append(o.Identities, bk.Identity{Login: role, User: i%5 + 1, Role: role, Secret: role})
	}
	a := open(t, o)
	a.token = "admin"
	return a
}

// says checks fields of a record.
func (a *suite) says(path string, pairs ...any) {
	a.t.Helper()
	x := a.one("/api/" + path)
	for i := 0; i < len(pairs); i += 2 {
		if fmt.Sprint(x[pairs[i].(string)]) != fmt.Sprint(pairs[i+1]) {
			a.t.Fatalf("%s of %s is %v, not %v", pairs[i], path, x[pairs[i].(string)], pairs[i+1])
		}
	}
}

// Only units that passed every step are finished, and both the units and the
// hours of the workshop can be put right afterwards.
func TestWorkPutRight(t *testing.T) {
	apart(t)
	a := easy(t)
	today := clock().UTC().Format(time.DateOnly)
	for product, n := range map[string]int{"13": 40, "14": 40, "15": 40, "16": 40} {
		a.do("POST", "/api/actions/count_stock", fmt.Sprintf(`{"id":%s,"version":%v,"cnt_whs_fk":1,"cnt_quantity":%d,"cnt_price":5,"cnt_date":"%s","cnt_reason":"Count"}`, product, a.one("/api/products/" + product)["prd_version"], n, today), 200)
	}
	a.perform("make_product", "products", "12", `,"wor_quantity":4,"wor_start":"`+today+`","wor_due":"2027-02-01"`, 200)
	work := a.newest("works", "wor_id")
	a.perform("release_work", "works", work, "", 200)
	a.perform("issue_materials", "works", work, `,"mis_date":"`+today+`"`, 200)
	finish := func(good, rejected, status int) string {
		t.Helper()
		return a.perform("finish_work", "works", work, fmt.Sprintf(`,"out_date":"%s","out_good":%d,"out_rejected":%d`, today, good, rejected), status)
	}
	has(t, finish(1, 0, 422), "Not that many units have passed every operation yet")
	a.passed(work, 3)
	has(t, finish(4, 0, 422), "Not that many units have passed every operation yet")
	before, held := a.one("/api/works/" + work)["wor_wip"], a.account(1200)
	finish(3, 0, 200)
	a.workAgrees()
	out := a.newest("outputs", "out_id")
	if a.one("/api/works/" + work)["wor_wip"] == before {
		t.Fatal("finished units cost nothing")
	}

	// Taken back, the units leave stock at the cost they came with.
	a.token = "sales"
	a.do("POST", "/api/actions/undo_output", `{"id":`+out+`,"version":1}`, 403)
	a.token = "admin"
	a.perform("undo_output", "outputs", out, "", 200)
	a.says("outputs/"+out, "out_status", "Taken back", "out_undone", today)
	a.says("works/"+work, "wor_wip", before, "wor_ready", 3, "wor_status", "In progress")
	if got := a.account(1200); !near(got, held) {
		t.Fatalf("stock holds %v and held %v before", got, held)
	}
	a.workAgrees()
	has(t, a.perform("undo_output", "outputs", out, "", 409), "can no longer be taken back")

	// Hours are corrected in both directions, and the difference is booked.
	clock := ""
	for _, x := range a.rows("work_times") {
		if fmt.Sprint(x["wtm_wor_fk"]) == work {
			clock = fmt.Sprint(x["wtm_id"])
		}
	}
	spent := a.one("/api/works/" + work)["wor_wip"].(float64)
	fix := func(hours string, status int) string {
		t.Helper()
		return a.perform("correct_work", "work_times", clock, `,"wtm_hours":`+hours+`,"wtm_good":3,"wtm_rejected":0,"wtm_final":false`, status)
	}
	fix("2", 200)
	more := a.one("/api/works/" + work)["wor_wip"].(float64) - spent
	if more <= 0 {
		t.Fatal("two hours cost nothing")
	}
	a.workAgrees()
	fix("1", 200)
	if got := a.one("/api/works/" + work)["wor_wip"].(float64) - spent; !near(got, more/2) {
		t.Fatalf("one hour costs %v and two cost %v", got, more)
	}
	a.workAgrees()
	finish(3, 0, 200)
	a.workAgrees()
}

// A clock that ran through the night does not become a day of work by itself.
func TestForgottenClock(t *testing.T) {
	apart(t)
	// The app reads the clock in the background too.
	var later atomic.Int64
	a := easy(t, func() time.Time { return clock().Add(time.Duration(later.Load())) })
	clock := ""
	for _, x := range a.rows("work_operations") {
		if x["wop_wor_fk"] == 3.0 {
			a.token = "operator"
			a.perform("start_work", "works", "3", fmt.Sprintf(`,"wtm_wop_fk":%v`, x["wop_id"]), 200)
			break
		}
	}
	for _, x := range a.rows("work_times") {
		if x["wtm_status"] == "Running" {
			clock = fmt.Sprint(x["wtm_id"])
		}
	}
	later.Store(int64(11 * time.Hour))
	has(t, a.perform("stop_work", "work_times", clock, `,"wtm_good":0,"wtm_rejected":0,"wtm_final":false`, 422), "hours")
	a.says("work_times/"+clock, "wtm_status", "Running")
	a.perform("stop_work", "work_times", clock, `,"wtm_good":0,"wtm_rejected":0,"wtm_final":false,"wtm_hours":3`, 200)
	a.says("work_times/"+clock, "wtm_status", "Done", "wtm_hours", 3)
}

// The invoice of a supplier has its own number, and sometimes another amount.
func TestTheirInvoice(t *testing.T) {
	apart(t)
	a := easy(t)
	a.token = "finance"
	enter := func(bill, number, net, tax string, status int) string {
		t.Helper()
		return a.perform("enter_bill", "bills", bill, `,"bil_reference":"`+number+`","bil_told":`+net+`,"bil_told_tax":`+tax, status)
	}
	if !a.inbox().has("bills_to_number/4") {
		t.Fatal("nobody asks for the number of a bill")
	}
	entries := len(a.rows("postings"))
	has(t, a.get("/bills/4"), "Enter their invoice")

	// The same amounts only add the number.
	enter("4", "RD-1", "11925", "0", 200)
	a.says("bills/4", "bil_reference", "RD-1", "bil_more", 0, "bil_balance", 11925)
	if n := len(a.rows("postings")); n != entries {
		t.Fatalf("%d entries for no difference", n-entries)
	}
	if a.inbox().has("bills_to_number/4") {
		t.Fatal("the number is still asked for")
	}

	// A higher price of goods in stock is a difference in stock value.
	differences, owed, spent := a.account(5100), a.account(2000), a.account(6200)
	enter("4", "RD-1", "12000", "15", 200)
	a.says("bills/4", "bil_more", 90, "bil_amount", 12015, "bil_next", 12015)
	a.moved(5100, differences, 90)
	a.moved(2000, owed, -90)
	enter("4", "RD-1", "11900", "0", 200)
	a.says("bills/4", "bil_more", -25)
	a.moved(5100, differences, -25)
	a.moved(2000, owed, 25)
	a.payablesAgree()

	// A cost goes to its own account, and a bill that is paid by then is settled.
	enter("5", "TC-9", "2500", "0", 200)
	a.moved(6200, spent, 20)
	enter("3", "PS-2", "2700", "0", 200)
	a.says("bills/3", "bil_status", "Paid", "bil_balance", 0)
	a.payablesAgree()

	// Less than what was paid cannot be, nor a number of this supplier twice,
	// and only bills of goods that were received have their amounts here.
	enter("7", "HL-1", "900", "0", 409)
	enter("1", "X-1", "-5", "0", 422)
	a.token = "buyer"
	a.do("POST", "/api/actions/enter_bill", `{"id":1,"version":1,"bil_reference":"X-1","bil_told":1,"bil_told_tax":0}`, 403)
}

// The tax on a difference is claimed back with the rest.
func TestTheirInvoiceWithTax(t *testing.T) {
	apart(t)
	a := easy(t)
	a.do("PATCH", "/api/suppliers/2", fmt.Sprintf(`{"sup_version":%v,"sup_reclaim":true}`, a.one("/api/suppliers/2")["sup_version"]), 200)
	a.do("POST", "/api/tax_codes", `{"txc_name":"Ten","txc_rate":10}`, 200)
	code := a.newest("tax_codes", "txc_id")
	order := ownID(t, "pur", a.do("POST", "/api/purchases", `{"pur_name":"Racks","pur_sup_fk":2,"purchase_lines":[{"pul_prd_fk":8,"pul_quantity":3,"pul_price":10,"pul_txc_fk":`+code+`},{"pul_name":"Advice","pul_lac_fk":6100,"pul_quantity":1,"pul_price":60,"pul_txc_fk":`+code+`}]}`, 200))
	a.token = "buyer"
	a.perform("approve_purchase", "purchases", order, "", 200)
	a.token = "admin"
	a.perform("receive_purchase", "purchases", order, `,"rcp_date":"`+clock().UTC().Format(time.DateOnly)+`"`, 200)
	bill := a.newest("bills", "bil_id")
	a.says("bills/"+bill, "bil_subtotal", 90, "bil_tax", 9)
	tax, stock, advice := a.account(1300), a.account(5100), a.account(6100)
	a.perform("enter_bill", "bills", bill, `,"bil_reference":"R-10","bil_told":100,"bil_told_tax":10`, 200)
	a.moved(1300, tax, 1)
	a.moved(5100, stock, 3.33)
	a.moved(6100, advice, 6.67)
	a.payablesAgree()
	a.taxAgrees()
	net := 0.0
	for _, x := range a.rows("posting_lines") {
		if fmt.Sprint(x["jln_txc_fk"]) == code {
			net += x["jln_net"].(float64)
		}
	}
	if !near(net, 100) {
		t.Fatalf("the tax return counts %v", net)
	}
}

// An answer counts when it goes out. Kept or taken back, the clock goes on.
func TestAnswerThatStays(t *testing.T) {
	apart(t)
	a := easy(t)
	a.token = "support"
	issue := ""
	for _, x := range a.rows("issues") {
		if x["iss_status"] == "Open" && x["iss_answered"] == false {
			issue = fmt.Sprint(x["iss_id"])
		}
	}
	a.perform("answer_issue", "issues", issue, "", 200)
	a.says("issues/"+issue, "iss_status", "Waiting", "iss_answered", true)
	a.perform("unanswer_issue", "issues", issue, "", 200)
	a.says("issues/"+issue, "iss_status", "Open", "iss_answered", false)
	a.perform("unanswer_issue", "issues", issue, "", 409)
}

func TestNextStepsFromTheInbox(t *testing.T) {
	apart(t)
	a := easy(t)
	a.token = "sales"
	deal := ""
	for _, x := range a.rows("opportunities") {
		if s := fmt.Sprint(x["opp_stage"]); !strings.HasPrefix(s, "closed") {
			deal = fmt.Sprint(x["opp_id"])
		}
	}
	a.perform("move_deal", "opportunities", deal, `,"opp_closeDate":"2027-05-05"`, 200)
	a.says("opportunities/"+deal, "opp_closeDate", "2027-05-05")

	a.token = "support"
	for _, x := range a.rows("equipment") {
		if x["eqp_status"] == "In use" && x["eqp_svl_fk"] != nil {
			id := fmt.Sprint(x["eqp_id"])
			a.perform("renew_agreement", "equipment", id, `,"eqp_covered":"2028-01-31"`, 200)
			a.says("equipment/"+id, "eqp_covered", "2028-01-31")
			return
		}
	}
	t.Fatal("no agreement to renew")
}

// Help answers in the words people use, with pages their role can open.
func TestHelp(t *testing.T) {
	apart(t)
	a := easy(t)
	for _, x := range [][4]string{
		{"fulfillment", "receive+goods", "Receive a purchase", `/purchases?scope=approved"`},
		{"finance", "how+do+I+close+the+month", "Close a period", `/periods"`},
		{"finance", "supplier+sent+a+wrong+invoice", "Enter the invoice of a supplier", `/bills"`},
		{"support", "reply+to+a+customer", "Answer a customer", `/issues"`},
		{"fulfillment", "write+to+a+colleague", "Write to a colleague", `/channels"`},
		{"sales", "share+an+order", "Share a record in a chat", `/channels"`},
		{"sales", "give+a+discount", "Give a customer other prices", ""},
	} {
		a.token = x[0]
		page := a.get("/help?q=" + x[1])
		has(t, page, x[2], x[3], "workspace.css", `class="helpanswer"`)
	}
	a.token = "buyer"
	page := a.get("/help")
	has(t, page, "Approve a purchase")
	without(t, page, "Run payroll", "Close a period", `/work?`)
	has(t, a.get("/help?q=xyzzy"), "Nothing in the help fits")
}

// A new customer is added from the quotation, by those who may add one.
func TestSmallForms(t *testing.T) {
	apart(t)
	a := easy(t)
	a.token = "sales"
	has(t, a.get("/create?resource=quotes"), `data-add="accounts"`)
	form := a.post("/query/quick", 200, "resource", "accounts", "name", "Zuid <b>")
	has(t, form, "New account", `value="Zuid &lt;b&gt;"`, `name="acc_usr_owner_fk" value="2"`)
	a.post("/query/quick", 404, "resource", "suppliers", "name", "Zuid")
	a.token = "buyer"
	has(t, a.post("/query/quick", 200, "resource", "suppliers", "name", "Zuid"), "New supplier")
	without(t, a.get("/create?resource=purchases"), `data-add="products"`)
}
