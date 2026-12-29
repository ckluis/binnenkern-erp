package erp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// scripted proposes the change that a question names after its last bar.
type scripted struct{ got *[]string }

func (scripted) Name() string { return "Script" }
func (m scripted) Answer(_ context.Context, q bk.ModelQuestion) (bk.ModelAnswer, error) {
	last := q.Said[len(q.Said)-1]
	*m.got = append(*m.got, last.Text)
	name, in, ok := strings.Cut(last.Text, "|")
	if last.Who != "person" || !ok {
		return bk.ModelAnswer{Text: "Fine."}, nil
	}
	_, name, _ = strings.Cut(name, ": ")
	var x bk.Row
	e := json.Unmarshal([]byte(in), &x)
	return bk.ModelAnswer{Calls: []bk.ModelCall{{ID: "a", Name: "change", In: bk.Row{"name": name, "in": x}}}}, e
}

// The card of a proposal says what it changes: the old values, nothing that
// stays, and the task that is the next step of a deal.
func TestAssistantCards(t *testing.T) {
	apart(t)
	var got []string
	o := bk.Options{Now: clock, Model: scripted{&got}, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB")}
	if o.DatabaseURL != "" {
		o.InitDatabase = true
		x, e := prepared(t, o)
		if e != nil {
			t.Fatal(e)
		}
		x.Close()
		o.InitDatabase = false
	}
	o.Identities = []bk.Identity{{Login: "admin", User: 1, Role: "admin", Secret: "admin"}}
	a := open(t, o)
	a.token = "admin"
	type line struct{ Label, From, To string }
	type talk struct {
		ID    int
		State string
		Items []struct {
			ID         int
			Kind, Text string
			Change     struct{ Fields []line }
		}
	}
	tell := func(a *suite, pairs ...string) (x talk) {
		t.Helper()
		form := url.Values{}
		for i := 0; i < len(pairs); i += 2 {
			form.Set(pairs[i], pairs[i+1])
		}
		r := httptest.NewRequest("POST", "http://localhost/api/assistant", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Accept", "application/json")
		r.Header.Set("Authorization", "Bearer admin")
		w := httptest.NewRecorder()
		if a.h.ServeHTTP(w, r); w.Code != 200 {
			t.Fatalf("%v: %d %s", pairs, w.Code, w.Body.String())
		}
		json.Unmarshal(w.Body.Bytes(), &x)
		for range 500 {
			next := talk{}
			json.Unmarshal([]byte(a.get(fmt.Sprintf("/api/assistant?chat=%d", x.ID))), &next)
			if next.State != "working" {
				return next
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("no answer")
		return
	}
	last := func(x talk) string { return fmt.Sprintf("%+v", x.Items[len(x.Items)-1].Change.Fields) }
	number := func(path, field string) (n float64) {
		var x map[string]any
		json.Unmarshal([]byte(a.get(path)), &x)
		n, _ = x[field].(float64)
		return
	}

	version := number("/api/products/1", "prd_version")
	level, lot := number("/api/products/1", "prd_reorder"), number("/api/products/1", "prd_lot")
	x := tell(a, "text", fmt.Sprintf(`Change it: act_set_reorder|{"id":1,"version":%v,"prd_reorder":%v,"prd_lot":%v}`, version, level+7, lot))
	if want := fmt.Sprintf("[{Label:Reorder at From:%v To:%v}]", level, level+7); last(x) != want {
		t.Errorf("the card of an action: %s, wanted %s", last(x), want)
	}

	x = tell(a, "text", `Call Jon Bell: update_opportunities|{"opp_id":101,"opp_version":1,"opp_nextStep":"Call Jon Bell"}`)
	if want := "[{Label:Next step From:Schedule a site visit To:Call Jon Bell} {Label:Name, also on TSK-306 Schedule a site visit From:Schedule a site visit To:Call Jon Bell}]"; last(x) != want {
		t.Errorf("the card of a deal: %s", last(x))
	}
	x = tell(a, "text", `Plan it: update_tasks|{"tsk_id":306,"tsk_version":1,"tsk_name":"Plan the site visit"}`)
	if want := "[{Label:Name From:Schedule a site visit To:Plan the site visit} {Label:Next step, also on OPP-101 Cold storage retrofit From:Schedule a site visit To:Plan the site visit}]"; last(x) != want {
		t.Errorf("the card of a task: %s", last(x))
	}
	// The day of the task is that of the deal.
	x = tell(a, "text", `Later: update_tasks|{"tsk_id":306,"tsk_version":1,"tsk_dueDate":"2027-01-05"}`)
	if want := "[{Label:Due From:2026-12-16 To:2027-01-05} {Label:Next step due, also on OPP-101 Cold storage retrofit From:2026-12-16 To:2027-01-05}]"; last(x) != want {
		t.Errorf("the card of a day: %s", last(x))
	}
	// With another day, another task can become the next step, from both sides.
	a.do("POST", "/api/tasks", `{"tsk_name":"Send the quote","tsk_opp_fk":101,"tsk_dueDate":"2027-02-01"}`, 200)
	x = tell(a, "text", `Later: update_opportunities|{"opp_id":101,"opp_version":1,"opp_nextStep":"Visit the site","opp_nextStepDate":"2027-03-01"}`)
	if want := "[{Label:Next step From:Schedule a site visit To:Send the quote} {Label:Next step due From:2026-12-16 To:2027-02-01} {Label:Name, also on TSK-306 Schedule a site visit From:Schedule a site visit To:Visit the site} {Label:Due, also on TSK-306 Schedule a site visit From:2026-12-16 To:2027-03-01}]"; last(x) != want {
		t.Errorf("the card of a deal with two tasks: %s", last(x))
	}
	if y := tell(a, "text", `Empty it: update_opportunities|{"opp_id":101,"opp_version":1,"opp_nextStep":null}`); y.State != "idle" {
		t.Errorf("a proposal that can never be done: %+v", y)
	}
	// Two customers with one name are not the same.
	var other struct {
		ID int `json:"acc_id"`
	}
	json.Unmarshal([]byte(a.do("POST", "/api/accounts", `{"acc_name":"Harbor Foods"}`, 200)), &other)
	x = tell(a, "text", fmt.Sprintf(`Move it: update_opportunities|{"opp_id":101,"opp_version":1,"opp_acc_fk":%d}`, other.ID))
	if want := fmt.Sprintf("[{Label:Account From:Harbor Foods (2) To:Harbor Foods (%d)}]", other.ID); last(x) != want {
		t.Errorf("the card of another customer: %s", last(x))
	}
	if y := tell(a, "text", `Later: update_tasks|{"tsk_id":306,"tsk_version":1,"tsk_name":"Plan the site visit","tsk_dueDate":"2027-03-01"}`); !strings.Contains(last(y), "Next step, also on OPP-101 Cold storage retrofit From:Schedule a site visit To:Send the quote") {
		t.Errorf("the card of a task that is not next any more: %s", last(y))
	}

	// The name that was typed arrives, and what the card says happens.
	if !strings.HasPrefix(got[1], "Call Jon Bell: ") {
		t.Fatal("the model got", got[1])
	}
	x = tell(a, "text", `Call Jon Bell: update_opportunities|{"opp_id":101,"opp_version":1,"opp_nextStep":"Call Jon Bell"}`)
	tell(a, "chat", fmt.Sprint(x.ID), "turn", fmt.Sprint(x.Items[len(x.Items)-1].ID), "do", "approve")
	has(t, a.get("/api/opportunities/101"), `"opp_nextStep":"Call Jon Bell"`)
	has(t, a.get("/api/tasks/306"), `"tsk_name":"Call Jon Bell"`)

	if y := tell(a, "text", `Again: update_opportunities|{"opp_id":101,"opp_version":1,"opp_nextStep":"Schedule a site visit"}`); y.State != "idle" {
		t.Errorf("a proposal that changes nothing: %+v", y)
	}
	// Who became one with somebody else leaves them too, because nobody could tell
	// later on that both were the same person.
	contact := func(name string) (id int) {
		var y struct {
			ID int `json:"con_id"`
		}
		json.Unmarshal([]byte(a.do("POST", "/api/contacts", fmt.Sprintf(`{"con_name":%q,"con_acc_fk":2}`, name), 200)), &y)
		return y.ID
	}
	wendy, wanda := contact("Wendy Marsh"), contact("Wanda Quill")
	same := tell(a, "text", "Is Wanda Quill the same as Wendy Marsh?")
	a.do("POST", "/api/merges/contacts", fmt.Sprintf(`{"keep":%d,"other":%d,"keep_version":1,"other_version":1}`, wendy, wanda), 200)
	has(t, a.get(fmt.Sprintf("/api/assistant?chat=%d", same.ID)), "Is [redacted] the same as Wendy Marsh?")
	// The one that is left keeps a name that both had.
	twin := contact("Wendy Marsh")
	a.do("POST", "/api/merges/contacts", fmt.Sprintf(`{"keep":%d,"other":%d,"keep_version":%s,"other_version":1}`, wendy, twin, a.version("contacts", wendy, "con")), 200)
	has(t, a.get(fmt.Sprintf("/api/assistant?chat=%d", same.ID)), "Is [redacted] the same as Wendy Marsh?")

	// Somebody who is removed leaves the conversations of every company.
	a.do("POST", "/api/companies", `{"name":"Harbor Tools Inc.","word":"harbor"}`, 200)
	b := a.within("harbor")
	b.do("POST", "/api/assistant_limits", `{"asl_budget":20}`, 200)
	there := tell(b, "text", "Is Jon Bell friendly?")
	page := func(a *suite, id int) string { return a.get(fmt.Sprintf("/api/assistant?chat=%d", id)) }
	has(t, page(b, there.ID), "Is Jon Bell friendly?")
	var people []map[string]any
	json.Unmarshal([]byte(a.get("/api/contacts")), &people)
	for _, y := range people {
		if y["con_name"] != "Jon Bell" {
			continue
		}
		in, plan := fmt.Sprintf(`{"operation":"pseudonymize","resource":"contacts","id":%v`, y["con_id"]), map[string]any{}
		json.Unmarshal([]byte(a.do("POST", "/api/privacy/cleanup", in+"}", 200)), &plan)
		a.do("POST", "/api/privacy/cleanup", in+fmt.Sprintf(`,"revision":%v,"confirm":%q}`, plan["revision"], plan["confirmation"]), 200)
	}
	b.get("/app/contacts")
	without(t, page(b, there.ID), "Jon Bell")
	has(t, page(b, there.ID), "friendly?")
	without(t, strings.ReplaceAll(page(a, x.ID), "TSK-306 Call Jon Bell", ""), `"text":"Call Jon Bell`)
}
