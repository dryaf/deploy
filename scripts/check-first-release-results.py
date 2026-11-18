#!/usr/bin/env python3
"""Require actual core fixture passes in a complete `go test -json ./...` log."""
import argparse
import json
import re
from pathlib import Path

PACKAGE = 'github.com/dryaf/deploy/internal/workerctl'
REQUIRED_PACKAGES = tuple('github.com/dryaf/deploy/internal/' + name for name in (
    'backup', 'backup/source', 'monitor', 'config', 'deployment', 'notification/install',
    'notification/provider', 'notification/worker', 'safefs', 'workerctl', 'workerweb', 'cli',
))
REQUIRED = (
    'TestWorkerCLIMonitoringThroughSSH',
    'TestWorkerCLIMonitoringSignalThroughSSH',
    'TestWorkerCLIThroughSSHBackupGateway',
    'TestWorkerCLIDeliveryProducerThroughSSH',
    'TestWorkerCLIDeliveryProvidersThroughSSH',
    'TestWorkerCLIDeliveryRoutesThroughSSH',
    'TestWorkerCLIDeliveryDerivedFreshnessThroughSSH',
    'TestWorkerCLISharedActivityThroughSSH',
    'TestWorkerCLISharedPolicyThroughSSH',
    'TestSharedActivityCoordinatorRetriesAllPhasesAndPinsFullDeclaration',
    'TestDeliveryProvidersCoordinateRepeatedRotationAndQualification',
    'TestTypedTransitionEnvelopeKeepsLegacyDigestAndRejectsWrongKind',
    'TestEquivalentDeclarationContinuationRequiresAppliedBackupAndCanonicalEvidence',
    'TestCoreBundleRequiresBackupImagesButNotPreviewProviders',
)
CORE_REQUIRED = tuple((PACKAGE, name) for name in REQUIRED) + (
    ('github.com/dryaf/deploy/internal/safefs',
     'TestReadOpenRetriesAtomicReplacementWithoutAcceptingUnsafeFiles'),
    ('github.com/dryaf/deploy/internal/backup',
     'TestBackupSourceExpansionInstallsAndRecoversPublication'),
    ('github.com/dryaf/deploy/internal/backup',
     'TestBackupWorkerUnitsUseRealGeneratorAndSeparateCredentials'),
    ('github.com/dryaf/deploy/internal/monitor',
     'TestSaturatedOutboxRecoversAfterStaleGatewayOutageWithoutChangingIntents'),
    ('github.com/dryaf/deploy/internal/monitor',
     'TestGuardedMonitorMessagesRespectFiveMinuteHorizonWithLongerStatusFreshness'),
    ('github.com/dryaf/deploy/internal/monitor',
     'TestExpiredRecoveryStillQueuesCurrentCatchupWithinLongerFreshnessWindow'),
    ('github.com/dryaf/deploy/internal/monitor',
     'TestBackpressureCannotQualifyMissingObservations'),
    ('github.com/dryaf/deploy/internal/monitor',
     'TestBackpressureReservesRecordSpaceForFreshEvidence'),
    ('github.com/dryaf/deploy/internal/monitor',
     'TestLowerHistoryBudgetShrinksBeforePolicyCommitAndPreservesAuthority'),
    (PACKAGE, 'TestMonitorSourceRetirementAcknowledgesDurablyAndFencesOldGrantReplay'),
    (PACKAGE, 'TestMonitorApplyAndUninstallNoLongerRequireCompletedRetiredHost'),
    (PACKAGE, 'TestMonitorGatewayCompilerEnrollsBothRealConsumers'),
    ('github.com/dryaf/deploy/internal/monitor',
     'TestMonitorInspectionDuringCollectionPreservesWriterAndHistory'),
    ('github.com/dryaf/deploy/internal/monitor',
     'TestMonitorInspectionRefusesMissingAndDamagedAuthority'),
    ('github.com/dryaf/deploy/internal/monitor',
     'TestMonitorRuntimeValidationDoesNotNormalizeSharedPolicy'),
    (PACKAGE, 'TestWorkersGuideResumesMonitoringCoordinator'),
    (PACKAGE, 'TestMonitorInterruptedUninstallResumesThroughCoordinator'),
    ('github.com/dryaf/deploy/internal/workerweb', 'TestWebOverviewReadOnlySurfaceAndOriginBoundary'),
    ('github.com/dryaf/deploy/internal/workerweb', 'TestWebOverviewRequestsOnlyReadCachedEvidence'),
    ('github.com/dryaf/deploy/internal/workerweb', 'TestWebOverviewRefusesPublicListenersAndPrivateErrors'),
    ('github.com/dryaf/deploy/internal/backup', 'TestWebBackupOverviewPreservesAuthorityAndHidesPrivateInputs'),
    (PACKAGE, 'TestWebLocalOverviewMissingWorkersRemainUnknownWithoutSideEffects'),
    ('github.com/dryaf/deploy/internal/config', 'TestPiServerDocumentationSamplesMatchSupportedDefaults'),
    ('github.com/dryaf/deploy/internal/cli', 'TestDeclarativeWorkerCLIActualArguments'),
)
INNER_CASES = {
    'TestWorkerCLIMonitoringThroughSSH': 'monitor',
    'TestWorkerCLIMonitoringSignalThroughSSH': 'monitor-signal',
    'TestWorkerCLIDeliveryProducerThroughSSH': 'delivery-producer',
    'TestWorkerCLIDeliveryProvidersThroughSSH': 'delivery-providers',
    'TestWorkerCLIDeliveryRoutesThroughSSH': 'delivery-routes',
    'TestWorkerCLIDeliveryDerivedFreshnessThroughSSH': 'delivery-derived-freshness',
    'TestWorkerCLISharedActivityThroughSSH': 'shared-activity',
    'TestWorkerCLISharedPolicyThroughSSH': 'shared-policy',
}
RECOVERY_REQUIRED = (
    ('github.com/dryaf/deploy/internal/backup', 'TestBackupRecoveryActivationNativeHelper'),
    ('github.com/dryaf/deploy/internal/notification/install', 'TestManagedRecoveryNativeExecutable'),
    ('github.com/dryaf/deploy/internal/notification/install', 'TestManagedRecoveredTelegramDeliveryNative'),
)
# Installer services for the supported Telegram lifecycle. Command expansion,
# native Signal service replacement and production LED migration stress belong
# to the extended matrix. Every named core case must actually pass.
INSTALLER_PACKAGE = 'github.com/dryaf/deploy/internal/notification/install'
INSTALLER_CORE_TESTS = tuple('''
TestManagedSetupUpdateUninstallRetainIdentityAndHelper
TestManagedResumeEveryDurableBoundary
TestManagedRejectsForeignAndDamagedArtifacts
TestManagedLostStartAckAndHealthFailureRemainResumable
TestManagedLeasesPreventConcurrentResumeAndStopWhileBusy
TestManagedUninstallCanAbortUnhealthyOrInterruptedInstallation
TestManagedUnboundGateway
TestManagedBootstrapEnrollmentResumes
TestManagedDeliveryLifecycle
TestManagedDeliveryInterruptedAndCancel
TestManagedDeliveryRejectsQualificationAndCapability
TestManagedDeliveryQualificationTimeAndSealedLoss
TestManagedDeliverySendGate
TestManagedDeliveryReactivation
TestDeliveryAdmissionTypedRetryPinsQualification
TestDeliveryAdmissionReviewDoesNotInventQualification
TestDeliveryPauseTypedRetryRetainsOwnerAndRequiresFreshQualification
TestDeliveryPauseRequiresBothCapableExecutablesBeforeStopping
TestGuidedQualificationStartsFreshForEachDeliveryPause
TestPausedDeliveryLimitsPreserveQueueOwnerAndReporting
TestPausedDeliveryProviderRotationRetainsActiveQueueAndReporting
TestPausedDeliveryProviderRotationRejectsChangedAuthorityBeforeEffects
TestDeliveryProviderReviewRejectsDriftAndOldHelpersWithoutEffects
TestDeliveryDeclarationReviewDoesNotPauseLiveRuntime
TestManagedEnrolledLimitsDurableBoundaries
TestManagedEnrolledFreshnessDurableBoundaries
TestManagedEnrolledProducerPolicyDurableBoundaries
TestManagedEnrolledRoutesDurableBoundaries
TestManagedEnrolledProvidersDurableBoundaries
TestSharedActivityServiceResumesWithoutChangingQueuedAuthority
TestSharedActivityVerificationRestorationCannotReuseQualification
TestSharedActivityRejectsExplicitRemovalAndIncapableExecutables
TestQualificationRejectsEvidenceAndBindingDrift
TestQualificationJournalInterruption
TestGuidedQualificationResumesAndPreservesObservationWindow
TestGuidedQualificationCannotOverrideNewerFailedEvidence
TestManagedRecoveryLifecycle
TestManagedRecoveryInterrupted
TestManagedRecoveryRefusesWrongPinsAndCapabilities
TestManagedRepeatedRecoveryLifecycle
TestManagedRecoveredDeliveryLifecycle
TestManagedRecoveredDeliveryAdoptionInterrupted
TestManagedRecoveredDeliveryRequiresCapableBinaries
TestManagedTelegramRenewalLifecycle
TestManagedTelegramRenewalInterrupted
TestManagedTelegramRenewalRejectsAuthorityDrift
TestManagedReportProfileReadOnlyAndPinned
TestPolicyReviewChecksOwnershipWithoutMutation
TestManagedProducerCutoverResumeAndRevoke
TestManagedProducerPinsBeforeStop
TestQualificationCLIRecordsEvidenceWithoutActivation
TestActivationReviewQualificationAndCredentials
TestActivationReviewRefusesAuthorityLoss
TestManagedSIGKILLRecovery
TestManagedDeliverySIGKILL
'''.split())
RUNTIME_PACKAGE = 'github.com/dryaf/deploy/internal/notification/worker'
RUNTIME_CORE_TESTS = tuple('''
TestStatusOrderingAndIdempotence
TestDelayedReceiptKeepsAcceptanceEvidence
TestCancellationConsumesSequenceWithoutSending
TestBatchSupersessionPreservesInflightReservations
TestRevokeDrainsAndNeverReactivates
TestRestartDoesNotRenewStatusAndPreservesAmbiguity
TestCriticalSurvivesMissingSubjectAndStaleStatus
TestUnixRoundTripAndIdentityFence
TestStateMissingNeverInitializes
TestWaitingPrefixCannotStarveLaterIncident
TestTransitionBacklogIndependentOfFullSupport
TestTransitionAtomicConflictAndQuota
TestAcceptanceDeadlineAndSeparateFaults
TestDeliveryProducerPolicyKeepsObservationsAndQueuedWork
TestDeliveryProducerAccessChangesRequireSettledQueue
TestDeliveryProducerAccessChangesKeepOwnerWithSettledQueue
TestDeliveryLimitsRetainOwnerAndActiveQueuedWork
TestDeliveryLimitsRefuseUndersizedBudgetAndLostAuthorityBeforeIntent
TestDeliveryDeclarationReviewRetainsLiveLeaseAndQueuedWork
TestEnrolledLimitsResumeAndHistory
TestEnrolledLimitsRefusesUnrelatedAndInsufficientPolicy
TestEnrolledLimitsKeepsQueuedWorkAndRejectsSmallerBudgets
TestEnrolledFreshnessPreservesObservationsAcrossResume
TestEnrolledFreshnessRejectsOtherProducerChanges
TestEnrolledRoutesResumePreservesHistory
TestEnrolledRoutesRefusePendingMessagesWithoutIntent
TestEnrolledProvidersFencesUnchangedRoutesAcrossResume
TestManagedVerificationRejectsWrongIdentityBeforeAttemptRecovery
TestVerificationModeKeepsDurableAdmissionWithoutGrants
TestVerificationModeRevokesHealthyAndRetainsFaults
TestProducerRetirementRequiresStableLeaseAndIdentity
TestProducerRetirementPreservesHistoryAndFencesAdmission
TestProducerRetirementRefusesOutstandingObligations
TestProducerRetirementInterruptedPublicationAndLostReply
TestSnapshotRecoveryDoesNotResendPostSnapshotAcceptance
TestSnapshotRecoveryQuarantinesEveryNonterminalAndOldReceiptStream
TestSnapshotRecoveryRejectsDifferentInstallationBeforeFencing
TestSnapshotRecoveryRefusesCorruptCandidateAndReusesOwnedSource
TestRecoveryOriginalIncludesCommittedWAL
TestRecoveryOriginalDamagedAuthorityAndSourceRefused
TestRecoveryOriginalRevalidatesSourceBeforeSQLCommit
TestRecoveryPublicationRequiresCurrentPinsBeforeWriting
TestRecoveryPublicationNeverOverwritesAnchor
TestRecoveryPublicationPreparationPreservesSourceAndFences
TestRecoveryPublicationInterruptedPreparation
TestRecoveryVerificationRuntime
TestRecoveryVerificationInterrupted
TestRecoveryVerificationRefusesChangedAuthority
TestRecoveryVerificationLostCompletionAfterRuntime
TestRecoveryVerificationBoundaryRejectsChangedEvidence
'''.split())
PROFILES = ('core', 'race', 'installer', 'runtime', 'recovery')


def requirements(profile):
    if profile == 'core':
        return CORE_REQUIRED, REQUIRED_PACKAGES
    if profile == 'race':
        return CORE_REQUIRED, tuple(p for p in REQUIRED_PACKAGES if p not in (INSTALLER_PACKAGE, RUNTIME_PACKAGE))
    if profile == 'installer':
        return tuple((INSTALLER_PACKAGE, name) for name in INSTALLER_CORE_TESTS), (INSTALLER_PACKAGE,)
    if profile == 'runtime':
        return tuple((RUNTIME_PACKAGE, name) for name in RUNTIME_CORE_TESTS), (RUNTIME_PACKAGE,)
    if profile == 'recovery':
        return RECOVERY_REQUIRED, tuple({package for package, _ in RECOVERY_REQUIRED})
    raise ValueError('unknown software gate profile: ' + profile)


def audit(stream, profile='core'):
    tests = {}
    packages = {}
    started = set()
    children = set()
    failed = []
    for line in stream:
        try:
            event = json.loads(line)
        except ValueError:
            continue  # Compiler diagnostics are followed by missing/failed results.
        action = event.get('Action')
        package = event.get('Package', '')
        test = event.get('Test')
        if action == 'start' and not test:
            started.add(package)
        # Namespace children are separate test processes. Their successful
        # output is retained by the outer test, not emitted as JSON pass events.
        if action == 'output' and package == PACKAGE and test in INNER_CASES:
            child = test + '/' + INNER_CASES[test]
            if re.search(r'--- PASS: ' + re.escape(child) + r' \(', event.get('Output', '')):
                children.add(test)
        if action not in ('pass', 'fail', 'skip'):
            continue
        if action == 'fail':
            failed.append(package + ('/' + test if test else ''))
        if test:
            tests[(package, test)] = action
        elif not test:
            packages[package] = action
    required, required_packages = requirements(profile)
    missing = [name for package, name in required if tests.get((package, name)) != 'pass']
    missing += [name for name in required_packages if packages.get(name) != 'pass']
    if profile in ('core', 'race'):
        missing += [name + '/' + child for name, child in INNER_CASES.items() if name not in children]
    missing += ['unfinished package ' + name for name in sorted(started - packages.keys())]
    if profile in ('core', 'race') and packages.get(PACKAGE) != 'pass':
        missing.append('completed coordinator package')
    if failed or missing:
        raise ValueError('core software gate incomplete; failed: ' + ', '.join(failed)
                         + '; missing/skipped: ' + ', '.join(missing))
    return len(required)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('log', type=Path)
    parser.add_argument('--profile', choices=PROFILES, default='core')
    args = parser.parse_args()
    with args.log.open() as stream:
        count = audit(stream, args.profile)
    print(f'{args.profile} software gate: {count} mandatory fixture results passed; no failed results.')


if __name__ == '__main__':
    main()
