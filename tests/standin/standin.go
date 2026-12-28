// Package standin answers like Stripe does, as far as the ERP uses it. Tests
// and a look around without an account at Stripe use it. No money moves, and it
// takes one key that belongs to nobody.
package standin

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// These only look like keys.
const (
	Key    = "sk_test_" + "standinstandin1234"
	Secret = "whsec_" + "standinstandinstandin"
)

type Row = map[string]any

// Stripe is the stand-in. Hook is where it sends its messages, when it is set.
type Stripe struct {
	Hook string
	Now  func() time.Time
	// Settles is the currency of the balance. Rate is what one of another
	// currency is worth in it.
	Settles string
	Rate    float64
	// Declines is why the bank refuses a saved card, or nothing.
	Declines string

	mu       sync.Mutex
	n        int
	home     string
	sessions map[string]Row
	intents  map[string]Row
	refunds  []Row
	disputes []Row
	events   []Row
	known    map[string][]byte
	gone     map[string]bool
}

func New() *Stripe {
	return &Stripe{Now: time.Now, Settles: "usd", Rate: 1.1, sessions: map[string]Row{}, intents: map[string]Row{}, known: map[string][]byte{}, gone: map[string]bool{}}
}

func (s *Stripe) id(kind string) string {
	s.n++
	return fmt.Sprintf("%s_test_%d%05d", kind, s.Now().Unix(), s.n)
}
func (s *Stripe) balance(amount, fee int64, code string) Row {
	x := Row{"id": s.id("txn"), "amount": amount, "fee": fee, "net": amount - fee, "currency": s.Settles, "created": s.Now().Unix()}
	if code != s.Settles {
		x["amount"], x["exchange_rate"] = int64(float64(amount)*s.Rate), s.Rate
	}
	return x
}
func fail(w http.ResponseWriter, code int, kind, word string) {
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(Row{"error": Row{"type": kind, "code": word}})
}

func (s *Stripe) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	var tell []Row
	defer func() {
		s.mu.Unlock()
		for _, x := range tell {
			s.send(x)
		}
	}()
	raw, _ := io.ReadAll(r.Body)
	form, _ := url.ParseQuery(string(raw))
	s.home = "http://" + r.Host
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	if parts[0] == "pay" && len(parts) == 2 {
		if r.Method == "GET" {
			s.page(w, parts[1])
			return
		}
		x := s.sessions[parts[1]]
		if x == nil || x["status"] != "open" {
			http.Error(w, "This page is closed.", 410)
			return
		}
		if form.Get("how") == "back" {
			http.Redirect(w, r, x["cancel_url"].(string), 303)
			return
		}
		tell = append(tell, s.pay(parts[1], form.Get("how")))
		http.Redirect(w, r, x["success_url"].(string), 303)
		return
	}
	if key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "); key != Key {
		fail(w, 401, "invalid_request_error", "api_key_invalid")
		return
	}
	answer := func(x any) {
		raw, _ := json.Marshal(x)
		if k := r.Header.Get("Idempotency-Key"); k != "" {
			s.known[k] = raw
		}
		w.Write(raw)
	}
	list := func(rows []Row) { answer(Row{"object": "list", "data": append([]Row{}, rows...), "has_more": false}) }
	if old, ok := s.known[r.Header.Get("Idempotency-Key")]; ok {
		w.Write(old)
		return
	}
	q := r.URL.Query()
	belongs := func(rows []Row) (out []Row) {
		for _, x := range rows {
			if x["payment_intent"] == q.Get("payment_intent") {
				out = append(out, x)
			}
		}
		return out
	}
	switch path := strings.Join(parts[1:], "/"); {
	case path == "balance":
		answer(Row{"object": "balance", "livemode": false})
	case path == "account":
		answer(Row{"id": "acct_standin", "charges_enabled": true, "settings": Row{"dashboard": Row{"display_name": "Stand-in for tests"}}})
	case path == "checkout/sessions" && r.Method == "POST":
		amount, _ := strconv.ParseInt(form.Get("line_items[0][price_data][unit_amount]"), 10, 64)
		if amount < 50 {
			fail(w, 400, "invalid_request_error", "amount_too_small")
			return
		}
		id := s.id("cs")
		until, _ := strconv.ParseInt(form.Get("expires_at"), 10, 64)
		s.sessions[id] = Row{"id": id, "object": "checkout.session", "status": "open", "payment_status": "unpaid", "amount_total": amount, "currency": form.Get("line_items[0][price_data][currency]"), "client_reference_id": form.Get("client_reference_id"),
			"livemode": false, "url": s.home + "/pay/" + id, "payment_intent": nil, "success_url": form.Get("success_url"), "cancel_url": form.Get("cancel_url"), "title": form.Get("line_items[0][price_data][product_data][name]"), "keeps": form.Get("payment_intent_data[setup_future_usage]"), "expires_at": until}
		answer(s.sessions[id])
	case strings.HasPrefix(path, "checkout/sessions/"):
		x := s.sessions[parts[3]]
		if x == nil {
			fail(w, 404, "invalid_request_error", "resource_missing")
			return
		}
		if x["status"] == "open" && s.Now().Unix() >= x["expires_at"].(int64) {
			x["status"], x["url"] = "expired", nil
		}
		if len(parts) == 5 {
			if x["status"] != "open" {
				fail(w, 400, "invalid_request_error", "")
				return
			}
			x["status"], x["url"] = "expired", nil
		}
		y := Row{}
		for k, v := range x {
			y[k] = v
		}
		if pi, ok := y["payment_intent"].(string); ok {
			y["payment_intent"] = s.intents[pi]
		}
		answer(y)
	case path == "refunds" && r.Method == "POST":
		amount, _ := strconv.ParseInt(form.Get("amount"), 10, 64)
		x := s.refund(form.Get("payment_intent"), amount, form.Get("metadata[binnenkern]"))
		if x == nil {
			fail(w, 400, "invalid_request_error", "charge_already_refunded")
			return
		}
		answer(x)
		tell = append(tell, s.event("refund.created", x))
	case path == "refunds":
		list(belongs(s.refunds))
	case path == "disputes":
		list(belongs(s.disputes))
	case path == "events":
		var out []Row
		since, _ := strconv.ParseInt(q.Get("created[gte]"), 10, 64)
		for i := len(s.events) - 1; i >= 0; i-- {
			if s.events[i]["created"].(int64) >= since {
				out = append(out, s.events[i])
			}
		}
		list(out)
	case path == "payment_intents" && r.Method == "POST":
		if s.gone[form.Get("payment_method")] {
			fail(w, 400, "invalid_request_error", "resource_missing")
			return
		}
		amount, _ := strconv.ParseInt(form.Get("amount"), 10, 64)
		x := s.intent(amount, form.Get("currency"), form.Get("metadata[binnenkern]"))
		x["customer"], x["payment_method"] = form.Get("customer"), form.Get("payment_method")
		if s.Declines != "" {
			x["status"] = "requires_payment_method"
			x["latest_charge"].(Row)["status"], x["latest_charge"].(Row)["balance_transaction"] = "failed", nil
			w.WriteHeader(402)
			json.NewEncoder(w).Encode(Row{"error": Row{"type": "card_error", "code": "card_declined", "decline_code": s.Declines, "payment_intent": x}})
			return
		}
		answer(x)
	case path == "payment_intents" && q.Get("customer") != "":
		var out []Row
		for _, x := range s.intents {
			if x["customer"] == q.Get("customer") {
				out = append(out, x)
			}
		}
		list(out)
	case parts[1] == "payment_methods" && len(parts) == 4 && parts[3] == "detach":
		s.gone[parts[2]] = true
		answer(Row{"id": parts[2], "customer": nil})
	case parts[1] == "payment_intents" && len(parts) == 3 && s.intents[parts[2]] != nil:
		answer(s.intents[parts[2]])
	case parts[1] == "payment_intents" || path == "checkout/sessions":
		list(nil)
	default:
		fail(w, 404, "invalid_request_error", "resource_missing")
	}
}
func (s *Stripe) event(kind string, x Row) Row {
	v := Row{"id": s.id("evt"), "object": "event", "type": kind, "created": s.Now().Unix(), "livemode": false, "data": Row{"object": x}}
	s.events = append(s.events, v)
	return v
}

// send gives a message to the ERP, signed like Stripe signs.
func (s *Stripe) send(x Row) {
	if s.Hook == "" {
		return
	}
	raw, _ := json.Marshal(x)
	at := s.Now().Unix()
	h := hmac.New(sha256.New, []byte(Secret))
	fmt.Fprintf(h, "%d.%s", at, raw)
	r, e := http.NewRequest("POST", s.Hook, bytes.NewReader(raw))
	if e != nil {
		return
	}
	r.Header.Set("Stripe-Signature", fmt.Sprintf("t=%d,v1=%s", at, hex.EncodeToString(h.Sum(nil))))
	if res, e := (&http.Client{Timeout: 5 * time.Second}).Do(r); e == nil {
		res.Body.Close()
	}
}

// Forget drops everything, as if the key were for another account.
func (s *Stripe) Forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions, s.intents, s.events = map[string]Row{}, map[string]Row{}, nil
}

func (s *Stripe) pay(session, how string) Row {
	x := s.sessions[session]
	intent := s.intent(x["amount_total"].(int64), x["currency"].(string), x["client_reference_id"].(string))
	pi, charge := intent["id"], intent["latest_charge"].(Row)
	if x["keeps"] == "off_session" {
		intent["customer"], intent["payment_method"], intent["setup_future_usage"] = s.id("cus"), s.id("pm"), "off_session"
	}
	x["status"], x["payment_status"], x["payment_intent"], x["url"] = "complete", "paid", pi, nil
	if how == "slow" {
		x["payment_status"], intent["status"], charge["status"], charge["balance_transaction"] = "unpaid", "processing", "pending", nil
		charge["payment_method_details"] = Row{"type": "sepa_debit"}
	}
	return s.event("checkout.session.completed", x)
}
func (s *Stripe) intent(amount int64, code, key string) Row {
	charge := Row{"id": s.id("ch"), "object": "charge", "amount": amount, "amount_captured": amount, "currency": code, "created": s.Now().Unix(), "status": "succeeded", "payment_method_details": Row{"type": "card", "card": Row{"brand": "visa", "last4": "4242"}}, "balance_transaction": s.balance(amount, amount*15/1000+25, code)}
	x := Row{"id": s.id("pi"), "object": "payment_intent", "status": "succeeded", "amount": amount, "currency": code, "livemode": false, "metadata": Row{"binnenkern": key}, "latest_charge": charge}
	s.intents[x["id"].(string)] = x
	return x
}
func (s *Stripe) refund(pi string, amount int64, asked string) Row {
	x := s.intents[pi]
	if x == nil {
		return nil
	}
	left := x["amount"].(int64)
	for _, y := range s.refunds {
		if y["payment_intent"] == pi {
			left -= y["amount"].(int64)
		}
	}
	if amount <= 0 || amount > left {
		return nil
	}
	y := Row{"id": s.id("re"), "object": "refund", "amount": amount, "currency": x["currency"], "status": "succeeded", "created": s.Now().Unix(), "payment_intent": pi, "metadata": Row{"binnenkern": asked}, "balance_transaction": s.balance(-amount, 0, x["currency"].(string))}
	s.refunds = append(s.refunds, y)
	return y
}

// Last is the newest page that was made.
func (s *Stripe) Last() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	last, at := "", ""
	for id := range s.sessions {
		if tail := id[len("cs_test_"):]; tail > at {
			last, at = id, tail
		}
	}
	return last
}

// Pay does what somebody does on that page, and returns the payment.
func (s *Stripe) Pay(session, how string) string {
	s.mu.Lock()
	v := s.pay(session, how)
	pi := s.sessions[session]["payment_intent"].(string)
	s.mu.Unlock()
	s.send(v)
	return pi
}

// Refund does what somebody does at Stripe itself, without the ERP.
func (s *Stripe) Refund(pi string, units int64) bool {
	s.mu.Lock()
	x := s.refund(pi, units, "")
	var v Row
	if x != nil {
		v = s.event("refund.created", x)
	}
	s.mu.Unlock()
	if v != nil {
		s.send(v)
	}
	return x != nil
}

// Dispute has the bank of the customer take a payment back.
func (s *Stripe) Dispute(pi string) {
	s.mu.Lock()
	x := s.intents[pi]
	amount, code := x["amount"].(int64), x["currency"].(string)
	d := Row{"id": s.id("dp"), "object": "dispute", "status": "needs_response", "amount": amount, "currency": code, "created": s.Now().Unix(), "payment_intent": pi, "balance_transactions": []Row{s.balance(-amount, 1500, code)}}
	s.disputes = append(s.disputes, d)
	v := s.event("charge.dispute.created", d)
	s.mu.Unlock()
	s.send(v)
}

// Win gives the money of a dispute back.
func (s *Stripe) Win(pi string) {
	s.mu.Lock()
	var v Row
	for _, d := range s.disputes {
		if d["payment_intent"] == pi {
			d["status"] = "won"
			d["balance_transactions"] = append(d["balance_transactions"].([]Row), s.balance(d["amount"].(int64), -1500, d["currency"].(string)))
			v = s.event("charge.dispute.closed", d)
		}
	}
	s.mu.Unlock()
	s.send(v)
}

var page = template.Must(template.New("").Parse(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Pay</title>
<style>body{font:16px/1.5 system-ui;max-width:420px;margin:12vh auto;padding:0 20px}button{font:inherit;padding:10px 16px;margin:6px 6px 0 0}</style>
<p><b>This stands in for the page of Stripe.</b> No money moves, and it asks for no card.</p><h1>{{.Title}}</h1><p>{{.Amount}} {{.Code}}</p>
{{if .Open}}<form method="post"><button name="how" value="card">Pay</button><button name="how" value="slow">Pay with a bank debit</button><button name="how" value="back">Go back</button></form>{{else}}<p>This page is closed.</p>{{end}}</html>`))

func (s *Stripe) page(w http.ResponseWriter, id string) {
	x := s.sessions[id]
	if x == nil {
		http.Error(w, "There is no such page.", 404)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	page.Execute(w, Row{"Title": x["title"], "Amount": fmt.Sprintf("%.2f", float64(x["amount_total"].(int64))/100), "Code": strings.ToUpper(x["currency"].(string)), "Open": x["status"] == "open"})
}
