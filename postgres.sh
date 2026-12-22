#!/usr/bin/env bash
# Runs the ERP flows against a disposable local PostgreSQL database.
set -euo pipefail
cd "$(dirname "$0")"
export PGHOST=127.0.0.1
db="bk_erp_test_$(date +%s)_$$"
trap 'dropdb -w --if-exists "$db"' EXIT
for name in TestCommerce TestInventory TestReturns TestRoleScreens TestSupplierReturns TestCreditUse TestStatementsAndClosing TestDocumentLists TestQuotations TestCollecting TestBank TestTermsBillsAndTax TestWarehouses TestTransfers TestReordering TestInbox TestLeads TestLostDeals TestTalk TestCorrespondence TestRecurring TestProjects TestSupport TestManufacturing TestNumbers TestQuality TestSupplierWork TestAssets TestAssetsFromPurchases TestDeferrals TestAssetRoles TestFewerInstalments TestEmployees TestLeave TestTimesheets TestExpenses TestPayroll TestPrivatePay; do
  createdb -w "$db"
  BK_COMMERCE_DB="postgres://127.0.0.1/$db?sslmode=disable" go test -race -count=1 -run "^$name\$" -v .
  dropdb -w "$db"
done
