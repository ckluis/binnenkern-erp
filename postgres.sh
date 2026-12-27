#!/usr/bin/env bash
# Runs the ERP flows against disposable local PostgreSQL databases.
# "postgres.sh 2 4" runs the second of four parts. BK_TOGETHER=4 runs four next
# to each other.
set -euo pipefail
cd "$(dirname "$0")"
# Removes the databases and builds of this run, however it ends.
source ../binnenkern/tests/scratch.sh
part=${1:-1} of=${2:-1} at=0
[[ $part =~ ^[1-9]$ && $of =~ ^[1-9]$ && $part -le $of ]] || { echo "usage: postgres.sh [PART OF]" >&2; exit 2; }
# Those that take long go first: they are divided over the parts, and none of
# them is left for the end.
slow="TestOwnFields TestRoleScreens TestCompanies TestReports TestOwnLists TestSavesTogetherOnTwoServers TestSignUp TestDealingsInEuros TestDocumentLists TestSavesTogetherWhileItBreaks TestSavesTogether TestDealingsReturns TestDealingsMakeAPartnerInEuros TestDealingsTogether TestWorkInEuros TestLaidOutRecords TestOwnLines TestOwnTexts TestDealingsBothWays TestDealingsMoney TestDealings TestCalendarRoles TestInbox"
names="" mine=""
for name in TestLaterCountWins TestCountWhileOthersWork TestDraftStaysWithItsBill TestAssetBackToDraft TestOldMonthKeepsItsRules TestAnotherRuleOnACorrection TestOneStatementAYear TestAssetsOfAVoidedBill TestUndoneAssetReturnKeepsProject TestCountLeavesNewerFacts TestOlderCountFinishedLast TestTaxPlanOfAnAssetInUse TestAssetLeavesBeforeItsTaxPart TestDraftKeepsItsQuantity TestWorkAddsNothingToAnAssetThatLeft TestCorrectedPayKeepsOldRules TestAdvanceFollowsThePayRun TestAdvanceTakesAllThePay TestCorrectionStaysACorrection TestStatementOncePerYear TestCorrectedPay TestYearlyStatements TestAssetsReturned TestAssetsForTax TestAssetCounts TestReturnsWithoutReceipt TestGiftCards TestLoyalty TestOfflineTill TestDiscountAtTheEdges TestDiscountBetweenCompanies TestStatementsOfAMonth TestEntryOverSeveralBankLines TestDiscountForPayingEarly TestDiscountForPayingEarlyElsewhere TestUndoneAfterCorrectedCount TestUndoneCreditCostInSales TestEntriesStayWithTheirDocument TestReopenedReturnOfLaterDay TestUndoneUseLeavesOneCredit TestUndoneReturnOfNumberReceivedAgain TestUndoneReturnOfRejectedGoods TestUndoneCreditAfterPriceChange TestUndoneCreditOfEquipment TestUndoneUseAndItsEntry TestUndoneCreditOfNextMonth TestReopenedReturnComesFirst TestUndoneCreditOfClosedMonth TestDirectoryKeepsPeople TestDutch TestOwnTexts TestDoor TestDoorKeepsOthersOut TestExtraPay TestExtraPayByTheHour TestExtraPayRules TestClock TestClockIsPrivate TestShifts TestPeoplePagesOpen TestAppraisal TestAppraisalIsPrivate TestTraining TestTrainingSignUp TestTrainingIsPrivate TestCertificateReminder TestCertificateNeeded TestCalls TestSavesTogether TestSavesTogetherOnTwoServers TestSavesTogetherWhileItBreaks TestRacesOnThreeServers TestCommerce TestComfort TestActivity TestEditInPlace TestOwnFields TestOwnLines TestOwnLists TestLaidOutRecords TestInventory TestLevelsPerWarehouse TestBuyingForAWarehouse TestPartOfATransfer TestPartOfATransferWithNumbers TestOrderFromTwoWarehouses TestAWholeLineFromElsewhere TestReturns TestRoleScreens TestSupplierReturns TestCreditUse TestTakenBack TestTakenBackCents TestTakenBackTwoWarehouses TestStatementsAndClosing TestDocumentLists TestQuotations TestCollecting TestBank TestTermsBillsAndTax TestWarehouses TestTransfers TestReordering TestInbox TestLeads TestLostDeals TestTalk TestChannels TestCorrespondence TestRecurring TestSubscriptions TestSubscriptionDatesMoveOn TestSubscriptionQuantities TestSubscriptionInvoicesTakenBack TestSubscriptionUse TestSubscriptionPauses TestSubscriptionLinesAndPrices TestSubscriptionOlderInvoiceTakenBack TestSubscriptionPausesStayOut TestSubscriptionFreeUse TestSubscriptionLateChanges TestSubscriptionMoreAfterAll TestSubscriptionUpAndDown TestSubscriptionUseAtTheEnd TestSubscriptionNothingForgotten TestSubscriptionNothingTwice TestProjects TestSupport TestManufacturing TestNumbers TestQuality TestSupplierWork TestAssets TestAssetsFromPurchases TestDeferrals TestAssetRoles TestFewerInstalments TestEmployees TestLeave TestHiring TestForgetApplicants TestConfidentialJob TestTimesheets TestPaidHours TestExpenses TestPayroll TestPrivatePay TestTill TestOwnRequests TestPriceLists TestCreditLimit TestQuoteRequests TestSuppliersEnterTheirPrices TestFinishedUnitsGoBack TestPartOfTheUnitsGoesBack TestUnitsGoBackAfterTheirCostChanged TestUnusualOrdersOfWork TestUnitsGoBackWithWhatCameWithThem TestWorkIsMovedByHand TestApprovalLimits TestLandedCost TestFreightToTheCent TestSpendingLimits TestSalesFigures TestReports TestReportsByEmail TestExpectedCash TestWorkPutRight TestForgottenClock TestTheirInvoice TestTheirInvoiceWithTax TestAnswerThatStays TestNextStepsFromTheInbox TestHelp TestSmallForms TestPeoplePage TestCurrencies TestCompanies TestDealings TestDealingsBothWays TestDealingsReturns TestDealingsTogether TestDealingsMoney TestDealingsInEuros TestDealingsMakeAPartnerInEuros TestWorkInEuros TestTriage TestEveryRoleInItsTeam TestTeamTasks TestPrivateTeam TestCycles TestProjectNews TestAutomations TestAutomationsOutside TestSellingInUnits TestBuyingInUnits TestSeveralSuppliers TestMovingAndMakingInUnits TestSellingUnitsAtTheTill TestVariants TestFamilyPrices TestVariantsPerRole TestPicking TestPickingNumbers TestPickingInUnits TestPickCancelled TestPickingPerRole TestCustomerPortal TestCustomerOrders TestCustomerHelp TestMergeCustomers TestTargets TestTerritories TestCampaigns TestDocuments TestMailboxes TestArticles TestKeepers TestCalendar TestCalendarBooking TestCalendarRoles TestCoupons TestSalesTargets TestSplitDeal TestSatisfactionSurveys TestCreditUsedAcrossMerge TestPeopleApartThenCustomersApart TestOldTaskTied TestSurveyLinkAfterUndo TestOlderIssueGoesAlong; do
  names="$names $name"
done
for name in $(in_order "$slow" "$names"); do
  at=$((at + 1))
  [ $((at % of)) -eq $((part % of)) ] || continue
  mine="$mine $name"
done
go test -race -c -o "$scratch/erp.test" .
# The first test that needs a filled database keeps a copy for the next ones.
export BK_PREPARED="bk_scratch_$$_ready_"
one() { BK_COMMERCE_DB="postgres://127.0.0.1/$db?sslmode=disable" run_test "$scratch/erp.test" "$1" -test.timeout 20m; }
passed=0
together erp one $mine || passed=$?
for name in $(psql -X -w -d postgres -Atc "SELECT datname FROM pg_database WHERE starts_with(datname,'$BK_PREPARED')"); do
  scratch_dbs="$scratch_dbs $name"
done
exit $passed
