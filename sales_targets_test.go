package erp_test

import (
	"fmt"
	"testing"
)

// Targets for what is invoiced, set and divided on the page of the figures.
func TestSalesTargets(t *testing.T) {
	a, as := trade(t)
	as("admin")
	has(t, a.get("/sales_figures?period=2026-Q4&by=person"), "of the target of", "Set targets", "Reached")
	has(t, a.get("/api/analyses/sales?period=2026-Q4"), `"Goals"`, `"Amount":60000`)
	as("finance")
	has(t, a.get("/sales_figures?period=2027&targets=1&by=kind"), "Devices", "to set targets inside it", "All sales", "Divide over the months")
	// Set one for what an account owner sells of a group, and divide it.
	a.do("POST", "/api/sales_targets", `{"stg_name":"2027","stg_usr_fk":1,"stg_pgr_fk":1,"stg_amount":12000.5}`, 200)
	a.do("POST", "/api/sales_targets", `{"stg_name":"2027","stg_usr_fk":1,"stg_pgr_fk":1,"stg_amount":1}`, 422)
	has(t, a.do("POST", "/api/analyses/sales", `{"divide":"2027","only":{"person":1,"kind":1}}`, 200), `"added":12`)
	has(t, a.get("/api/analyses/sales?period=2027-02&person=1&by=kind"), `"Amount":1000.04`)
	has(t, a.get("/sales_figures?period=2027&targets=1&by=kind&person=1"), "12000.5", "Replace the 12 targets")
	page := a.get("/sales_figures?period=2027-Q1&targets=1&by=kind&person=1")
	has(t, page, "3000.1", "from the months")
	has(t, a.get(fmt.Sprintf("/sales_targets/%d", a.last("sales_targets", "stg"))), "Sales target")
	// Sales sees its own, and sets none.
	as("sales")
	lacks(t, a.get("/sales_figures?period=2026-Q4&targets=1"), "Set targets", "All sales")
	a.do("POST", "/api/sales_targets", `{"stg_name":"2028","stg_amount":1}`, 403)
	a.do("POST", "/api/analyses/sales", `{"divide":"2027"}`, 403)
}
