package erp_test

import (
	"regexp"
	"testing"
)

// A form offers what the server takes. Links that say nothing about each other,
// such as the income account of a product and the asset it becomes, leave no
// choice out.
func TestFormsOfferWhatIsAllowed(t *testing.T) {
	apart(t)
	a := easy(t)
	a.token = "admin"
	free := func(page, name string) {
		t.Helper()
		tag := regexp.MustCompile(`<(select|span)[^>]*"` + name + `"[^>]*>`).FindString(a.get(page))
		if tag == "" {
			t.Fatal(page, "has no", name)
		}
		without(t, tag, "data-parent", "data-depends")
	}
	free("/products/2?tab=edit", "prd_asc_fk")
	free("/employees/6?tab=edit", "emp_emp_manager_fk")
	free("/create?resource=bank_rules", "bru_bnk_fk")
	a.do("PATCH", "/api/employees/6", `{"emp_version":1,"emp_emp_manager_fk":1}`, 200)
	a.do("PATCH", "/api/bank_rules/1", `{"bru_version":1,"bru_bnk_fk":1}`, 200)
	has(t, a.get("/create?resource=opportunities"), `data-parent="opp_acc_fk"`)
	has(t, a.get("/asset_counts"), "New count")
	has(t, a.get("/pay_years"), "New yearly statements")
}
