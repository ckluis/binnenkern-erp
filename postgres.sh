#!/usr/bin/env bash
# Runs the ERP flows against disposable local PostgreSQL databases.
# "postgres.sh 2 4" runs the second of four parts.
set -euo pipefail
cd "$(dirname "$0")"
# Removes the databases and builds of this run, however it ends.
source ../binnenkern/tests/scratch.sh
part=${1:-1} of=${2:-1} at=0
[[ $part =~ ^[1-9]$ && $of =~ ^[1-9]$ && $part -le $of ]] || { echo "usage: postgres.sh [PART OF]" >&2; exit 2; }
go test -race -c -o "$scratch/erp.test" .
for name in TestDirectoryKeepsPeople TestDutch TestOwnTexts TestDoor TestDoorKeepsOthersOut TestExtraPay TestExtraPayByTheHour TestExtraPayRules TestClock TestClockIsPrivate TestShifts TestPeoplePagesOpen TestAppraisal TestAppraisalIsPrivate TestTraining TestTrainingSignUp TestTrainingIsPrivate TestCertificateReminder TestCertificateNeeded TestCalls TestSavesTogether TestSavesTogetherOnTwoServers TestSavesTogetherWhileItBreaks TestRacesOnThreeServers TestCommerce TestComfort TestActivity TestEditInPlace TestOwnFields TestOwnLines TestOwnLists TestLaidOutRecords TestInventory TestLevelsPerWarehouse TestBuyingForAWarehouse TestPartOfATransfer TestPartOfATransferWithNumbers TestOrderFromTwoWarehouses TestAWholeLineFromElsewhere TestReturns TestRoleScreens TestSupplierReturns TestCreditUse TestTakenBack TestTakenBackCents TestTakenBackTwoWarehouses TestStatementsAndClosing TestDocumentLists TestQuotations TestCollecting TestBank TestTermsBillsAndTax TestWarehouses TestTransfers TestReordering TestInbox TestLeads TestLostDeals TestTalk TestChannels TestCorrespondence TestRecurring TestSubscriptions TestProjects TestSupport TestManufacturing TestNumbers TestQuality TestSupplierWork TestAssets TestAssetsFromPurchases TestDeferrals TestAssetRoles TestFewerInstalments TestEmployees TestLeave TestHiring TestForgetApplicants TestConfidentialJob TestTimesheets TestPaidHours TestExpenses TestPayroll TestPrivatePay TestTill TestOwnRequests TestPriceLists TestCreditLimit TestQuoteRequests TestApprovalLimits TestLandedCost TestFreightToTheCent TestSpendingLimits TestSalesFigures TestReports TestReportsByEmail TestExpectedCash TestWorkPutRight TestForgottenClock TestTheirInvoice TestTheirInvoiceWithTax TestAnswerThatStays TestNextStepsFromTheInbox TestHelp TestSmallForms TestPeoplePage TestCurrencies TestCompanies TestDealings TestDealingsBothWays TestDealingsReturns TestDealingsTogether TestDealingsMoney TestDealingsInEuros TestDealingsMakeAPartnerInEuros TestWorkInEuros TestTriage TestEveryRoleInItsTeam TestTeamTasks TestPrivateTeam TestCycles TestProjectNews TestAutomations TestAutomationsOutside TestSellingInUnits TestBuyingInUnits TestSeveralSuppliers TestMovingAndMakingInUnits TestSellingUnitsAtTheTill TestVariants TestFamilyPrices TestVariantsPerRole TestPicking TestPickingNumbers TestPickingInUnits TestPickCancelled TestPickingPerRole TestCustomerPortal TestCustomerOrders TestCustomerHelp TestMergeCustomers TestTargets TestTerritories TestCampaigns TestDocuments TestMailboxes TestArticles TestKeepers TestCalendar TestCalendarBooking TestCalendarRoles TestSignUp; do
  at=$((at + 1))
  [ $((at % of)) -eq $((part % of)) ] || continue
  scratch_db erp
  BK_COMMERCE_DB="postgres://127.0.0.1/$db?sslmode=disable" "$scratch/erp.test" -test.timeout 20m -test.count=1 -test.run "^$name\$" -test.v
  drop_db
done
