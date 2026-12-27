package erp_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	bk "github.com/ckluis/binnenkern/framework"
)

// Every kind of record with a date stays out of a closed month because of its
// own date. Most are written together with an entry or a movement that is closed
// as well, so each one is tried in an application that closes nothing else.
func TestClosedMonths(t *testing.T) {
	apart(t)
	today := clock().UTC().Format(time.DateOnly)
	// Each step prepares what it needs and ends with the record itself, which
	// gives the status it is told to expect.
	steps := map[string]func(a *suite, status int) string{
		"jrn_date": func(a *suite, status int) string {
			return a.do("POST", "/api/postings", `{"jrn_name":"Rent","jrn_date":"`+today+`","posting_lines":[{"jln_lac_fk":6000,"jln_debit":100},{"jln_lac_fk":1000,"jln_credit":100}]}`, status)
		},
		"mov_date": func(a *suite, status int) string {
			return a.perform("count_stock", "products", "13", `,"cnt_whs_fk":1,"cnt_quantity":3,"cnt_price":5,"cnt_date":"`+today+`","cnt_reason":"Count"`, status)
		},
		"cnt_date": func(a *suite, status int) string {
			return a.perform("count_stock", "products", "13", `,"cnt_whs_fk":1,"cnt_quantity":3,"cnt_price":5,"cnt_date":"`+today+`","cnt_reason":"Count"`, status)
		},
		"mis_date": func(a *suite, status int) string {
			return a.perform("issue_materials", "works", "3", `,"mis_date":"`+today+`"`, status)
		},
		"wtm_date": func(a *suite, status int) string {
			for _, x := range a.rows("work_operations") {
				if fmt.Sprint(x["wop_wor_fk"]) == "3" {
					return a.perform("log_work", "works", "3", fmt.Sprintf(`,"wtm_wop_fk":%v,"wtm_date":"%s","wtm_hours":1,"wtm_good":1,"wtm_rejected":0,"wtm_final":false`, x["wop_id"], today), status)
				}
			}
			return "no operation"
		},
		"out_date": func(a *suite, status int) string {
			a.perform("issue_materials", "works", "3", `,"mis_date":"`+today+`"`, 200)
			a.passed("3", 100)
			return a.perform("finish_work", "works", "3", `,"out_date":"`+today+`","out_good":100,"out_rejected":0,"output_lines":[]`, status)
		},
		"tka_date": func(a *suite, status int) string {
			a.perform("count_stock", "products", "11", `,"cnt_whs_fk":1,"cnt_quantity":2,"cnt_price":100,"cnt_date":"`+today+`","cnt_reason":"Count"`, 200)
			return a.perform("take_apart", "products", "11", `,"tka_whs_fk":1,"tka_quantity":1,"tka_date":"`+today+`"`, status)
		},
		"ind_date": func(a *suite, status int) string {
			return a.perform("scrap_rejected", "inspections", "1", `,"ind_scrapped":1,"ind_numbers":"CB-261203","ind_reason":"Burnt"`, status)
		},
		"dsp_date": func(a *suite, status int) string {
			return a.perform("scrap_asset", "assets", "3", `,"dsp_date":"`+today+`","dsp_reason":"Crash"`, status)
		},
		"asv_date": func(a *suite, status int) string {
			return a.perform("revalue_asset", "assets", "3", `,"asv_date":"`+today+`","asv_value":100,"asv_reason":"Rust"`, status)
		},
		"jpa_date": func(a *suite, status int) string {
			return a.perform("use_part", "asset_jobs", "3", `,"jpa_prd_fk":13,"jpa_quantity":1,"jpa_whs_fk":1,"jpa_date":"`+today+`"`, status)
		},
		"adu_date": func(a *suite, status int) string {
			a.perform("book_claim", "expense_claims", "2", "", 200)
			money := a.made("advances", "adv", `{"adv_name":"Trip","adv_emp_fk":2,"adv_amount":20,"adv_date":"`+today+`"}`)
			a.perform("approve_advance", "advances", money, "", 200)
			a.perform("pay_advance", "advances", money, `,"pay_date":"`+today+`","pay_bnk_fk":1,"pay_reference":"T-1"`, 200)
			return a.perform("cover_claim", "expense_claims", "2", `,"adu_adv_fk":`+money+`,"adu_amount":10,"adu_date":"`+today+`"`, status)
		},
		"tsl_date": func(a *suite, status int) string {
			a.perform("open_till", "tills", "1", `,"shf_float":100`, 200)
			return a.do("POST", "/api/sales?then=pay_sale", `{"tsl_til_fk":1,"tsl_acc_fk":1,"sale_lines":[{"tsn_prd_fk":13,"tsn_quantity":1}],"sale_payments":[{"tsp_tnd_fk":1,"tsp_amount":500}]}`, status)
		},
		"trt_date": func(a *suite, status int) string {
			a.perform("open_till", "tills", "1", `,"shf_float":100`, 200)
			a.do("POST", "/api/sales?then=pay_sale", `{"tsl_til_fk":1,"tsl_acc_fk":1,"sale_lines":[{"tsn_prd_fk":13,"tsn_quantity":1}],"sale_payments":[{"tsp_tnd_fk":1,"tsp_amount":500}]}`, 200)
			return a.perform("return_sale", "sales", "1", `,"trt_name":"Wrong size","trt_shf_fk":1,"trt_tnd_fk":1,"sale_return_lines":[{"trl_tsn_fk":1,"trl_quantity":1,"trl_shelf":1}]`, status)
		},
		"gft_date": func(a *suite, status int) string {
			a.perform("open_till", "tills", "1", `,"shf_float":100`, 200)
			// The second sale adds to the card of the first.
			sale := `{"tsl_til_fk":1,"tsl_acc_fk":1,"sale_lines":[{"tsn_prd_fk":27,"tsn_quantity":1,"tsn_worth":50,"tsn_card":"gift-0001"}],"sale_payments":[{"tsp_tnd_fk":1,"tsp_amount":50}]}`
			a.do("POST", "/api/sales?then=pay_sale", sale, 200)
			return a.do("POST", "/api/sales?then=pay_sale", sale, status)
		},
		"lym_date": func(a *suite, status int) string {
			a.perform("join_loyalty", "accounts", "6", `,"lyc_lyp_fk":1`, 200)
			return a.perform("give_points", "loyalty_cards", "1", `,"lym_in":100,"lym_note":"Sorry"`, status)
		},
		"csh_date": func(a *suite, status int) string {
			a.perform("open_till", "tills", "1", `,"shf_float":100`, 200)
			return a.perform("add_cash", "shifts", "1", `,"csh_in":50,"csh_name":"Coins"`, status)
		},
	}
	read := func(name string) map[string]any {
		b, e := os.ReadFile(filepath.Join("app", name))
		out := map[string]any{}
		if e == nil {
			e = json.Unmarshal(b, &out)
		}
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	var closed []string
	for _, x := range read("app.json")["Locks"].(map[string]any)["books"].(map[string]any)["Dates"].([]any) {
		closed = append(closed, x.(string))
	}
	slices.Sort(closed)
	if want := slices.Sorted(maps.Keys(steps)); !slices.Equal(closed, want) {
		t.Fatalf("a closed month keeps out %v, and this test tries %v", closed, want)
	}
	for field, step := range steps {
		t.Run(field, func(t *testing.T) {
			t.Parallel()
			for _, status := range []int{200, 422} {
				dir := t.TempDir()
				for _, name := range []string{"components", "pages", "public"} {
					if e := os.CopyFS(filepath.Join(dir, name), os.DirFS(filepath.Join("app", name))); e != nil {
						t.Fatal(e)
					}
				}
				rules, seed := read("app.json"), read("seed.json")
				lock := rules["Locks"].(map[string]any)["books"].(map[string]any)
				lock["Dates"] = []string{field}
				if field != "out_date" {
					delete(lock, "Later")
				}
				if status == 422 {
					seed["periods"].([]any)[0].(map[string]any)["end"] = clock().UTC().AddDate(0, 0, 7).Format(time.DateOnly)
				}
				for name, x := range map[string]any{"app.json": rules, "seed.json": seed, "registry.json": nil} {
					b, e := json.Marshal(x)
					if x == nil {
						b, e = os.ReadFile("app/registry.json")
					}
					if e == nil {
						e = os.WriteFile(filepath.Join(dir, name), b, 0600)
					}
					if e != nil {
						t.Fatal(e)
					}
				}
				a := open(t, bk.Options{Now: clock, HoldSchedules: true, Dir: dir})
				if answer := step(a, status); (status == 422) != strings.Contains(answer, "closed through") {
					t.Fatal(answer)
				}
			}
		})
	}
}
