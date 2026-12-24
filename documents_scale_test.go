package erp_test

import (
	"database/sql"
	"fmt"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// TestManyDocuments times BK_SCALE_DOCS documents of 30 paragraphs, one of
// 3,000 paragraphs and ten messages for each document, on PostgreSQL.
func TestManyDocuments(t *testing.T) {
	n, _ := strconv.Atoi(os.Getenv("BK_SCALE_DOCS"))
	if n == 0 || os.Getenv("BK_COMMERCE_DB") == "" {
		t.Skip("set BK_SCALE_DOCS to a number of documents and BK_COMMERCE_DB to an empty database")
	}
	o := bk.Options{Now: clock, HoldSchedules: true, Dir: "app", DatabaseURL: os.Getenv("BK_COMMERCE_DB"), InitDatabase: true, Identities: []bk.Identity{
		{Login: "admin", User: 1, Role: "admin", Secret: "admin"}, {Login: "buyer", User: 5, Role: "buyer", Secret: "buyer"}}}
	x, e := bk.Open(o)
	if e != nil {
		t.Fatal(e)
	}
	x.Close()
	o.InitDatabase = false
	db, e := sql.Open("pgx", o.DatabaseURL)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	place := func(table string) (schema string) {
		if e := db.QueryRow("SELECT quote_ident(schemaname)||'.'||quote_ident(tablename) FROM pg_tables WHERE tablename LIKE $1", "%"+table).Scan(&schema); e != nil {
			t.Fatal(table, e)
		}
		return
	}
	words := `'Paragraph '||p||' of document '||d||' about '||(ARRAY['pumps','sensors','cold rooms','invoices','tablets','returns'])[1+(d*7+p)%6]||' and what we agreed with the customer in the last meeting.'`
	for _, q := range []string{
		fmt.Sprintf(`INSERT INTO %s(doc_id,doc_version,doc_name,doc_fld_fk,doc_about,doc_usr_owner_fk,doc_template,doc_archived,doc_changed,doc_usr_last_fk,doc_start)
			SELECT d,1,'Document '||d,CASE WHEN d%%4=0 THEN 1+d%%3 END,CASE WHEN d%%4=1 THEN 'accounts/2' END,1+d%%5,false,d%%20=0,to_char(timestamp '2026-01-01'+d*interval '20 minutes','YYYY-MM-DD"T"HH24:MI:SS"Z"'),1+d%%5,'Paragraph 1' FROM generate_series(1000,%d) d`, place("_doc"), 999+n),
		fmt.Sprintf(`INSERT INTO %s(blk_id,blk_version,blk_about,blk_key,blk_kind,blk_text,blk_depth,blk_checked,blk_place,blk_usr_fk,blk_at)
			SELECT d*10000+p,1,'documents/'||d,'k'||lpad(p::text,7,'0'),'text',%s,0,false,p,1,'2026-06-01T10:00:00Z' FROM generate_series(1000,%d) d, generate_series(1,CASE WHEN d=1000 THEN 3000 ELSE 30 END) p`, place("_blk"), words, 999+n),
		fmt.Sprintf(`INSERT INTO %s(msg_id,msg_version,msg_about,msg_text,msg_usr_fk,msg_at,msg_removed)
			SELECT d*100+p,1,CASE WHEN p=1 THEN 'documents/'||d ELSE 'channels/1' END,%s,1+d%%5,'2026-06-01T10:00:00Z',false FROM generate_series(1000,%d) d, generate_series(1,10) p`, place("_msg"), words, 999+n),
	} {
		if _, e := db.Exec(q); e != nil {
			t.Fatal(e, q)
		}
	}
	at := time.Now()
	first, e := bk.Open(o)
	if e != nil {
		t.Fatal(e)
	}
	first.Close()
	t.Logf("indexes %v", time.Since(at).Round(time.Millisecond))
	at = time.Now()
	a := open(t, o)
	t.Logf("open %v", time.Since(at).Round(time.Millisecond))
	measure := func(name, token string, count int, call func(int) (string, string, string)) {
		t.Helper()
		var times []time.Duration
		size := 0
		for i := range count {
			method, path, body := call(i)
			r := httptest.NewRequest(method, "http://localhost"+path, strings.NewReader(body))
			r.Header.Set("Authorization", "Bearer "+token)
			if body != "" {
				r.Header.Set("Content-Type", "application/json")
			}
			w := httptest.NewRecorder()
			start := time.Now()
			a.h.ServeHTTP(w, r)
			times = append(times, time.Since(start))
			if size = w.Body.Len(); w.Code != 200 {
				t.Fatalf("%s: %d %.300s", name, w.Code, w.Body.String())
			}
		}
		slices.Sort(times)
		t.Logf("%-32s %-6s median %8v  worst %8v  %d KB", name, token, times[len(times)/2].Round(100*time.Microsecond), times[len(times)-1].Round(100*time.Microsecond), size>>10)
	}
	get := func(path string) func(int) (string, string, string) {
		return func(int) (string, string, string) { return "GET", path, "" }
	}
	for _, who := range []string{"admin", "buyer"} {
		measure("documents", who, 5, get("/app/documents"))
		measure("a folder", who, 5, get("/app/documents?folder=1"))
		measure("on a record", who, 5, get("/app/documents?scope=records"))
		measure("page 50", who, 5, get("/app/documents?page=50"))
		measure("a document", who, 5, get("/app/documents/1002"))
		measure("a long document", who, 5, get("/app/documents/1000"))
		measure("find words", who, 5, get("/app/documents?q=cold+rooms"))
		measure("find rare words", who, 5, get("/app/documents?q=paragraph+2999"))
		measure("search page", who, 5, get("/app/search?q=sensors"))
		measure("command search", who, 5, get("/api/commands?q=sensors"))
		measure("command search, nothing", who, 5, get("/api/commands?q=qqzxqq"))
		measure("channel", who, 5, get("/app/channels/1"))
		measure("home", who, 5, get("/app/home"))
		measure("knowledge base", who, 5, get("/app/articles"))
		measure("type in a document", who, 20, func(i int) (string, string, string) {
			return "POST", "/api/texts", fmt.Sprintf(`{"about":"documents/1002","steps":[{"key":"%s%05d","kind":"text","text":"New"}]}`, who[:3], i)
		})
		measure("type in the long one", who, 20, func(i int) (string, string, string) {
			return "POST", "/api/texts", fmt.Sprintf(`{"about":"documents/1000","steps":[{"key":"%s%05d","kind":"text","text":"New"}]}`, who[:3], i)
		})
	}
	measure("account with many documents", "admin", 5, get("/app/accounts/2"))
}
