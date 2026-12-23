#!/usr/bin/env bash
# Runs the ERP flows against a disposable local PostgreSQL database.
set -euo pipefail
cd "$(dirname "$0")"
# Removes the databases and builds of this run, however it ends.
source ../binnenkern/tests/scratch.sh
for name in TestCommerce TestInventory TestReturns TestRoleScreens TestSupplierReturns TestCreditUse TestStatementsAndClosing TestDocumentLists TestQuotations TestCollecting TestBank TestTermsBillsAndTax TestWarehouses TestTransfers TestReordering TestInbox TestLeads TestLostDeals TestTalk TestCorrespondence TestRecurring TestProjects TestSupport TestManufacturing TestNumbers TestQuality TestSupplierWork TestAssets TestAssetsFromPurchases TestDeferrals TestAssetRoles TestFewerInstalments TestEmployees TestLeave TestTimesheets TestExpenses TestPayroll TestPrivatePay TestTill TestOwnRequests TestPriceLists TestCreditLimit TestQuoteRequests TestApprovalLimits TestLandedCost TestFreightToTheCent TestSpendingLimits TestSalesFigures TestExpectedCash TestWorkPutRight TestForgottenClock TestTheirInvoice TestTheirInvoiceWithTax TestAnswerThatStays TestNextStepsFromTheInbox TestHelp TestSmallForms; do
  scratch_db erp
  BK_COMMERCE_DB="postgres://127.0.0.1/$db?sslmode=disable" go test -race -count=1 -run "^$name\$" -v .
  drop_db
done
