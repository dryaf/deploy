package workerctl

// These explanations describe observations, not automatic tests or substitutes
// for the release/live checklist. Unknown IDs receive the checklist guidance.
func qualificationGuidance(id string) string {
	help := map[string]string{
		"automated-release":            "Check the software-gate evidence for the exact release artifacts you installed.",
		"native-runtime":               "Observe the installed executable running on the actual host and architecture.",
		"systemd-restart":              "Observe an actual service restart and its recovery using the retained state.",
		"reboot-recovery":              "Observe recovery after a real host reboot.",
		"power-loss":                   "Use the disposable live-test environment to observe recovery after an unclean shutdown.",
		"external-monitor":             "Observe the configured independent monitor detecting a stopped or unreachable worker.",
		"destination-receipt":          "Check that the intended person can actually see the test alert. Provider acceptance alone is insufficient.",
		"payload-boundaries":           "Observe the supported message-size and formatting limits at the real destination.",
		"delivery-recovery":            "Observe provider outage and recovery while preserving accepted and uncertain outcomes.",
		"outage-catchup":               "Observe queued notifications catching up after an outage without replaying accepted work.",
		"fallback-receipt":             "Observe a real alert arriving through the configured fallback route.",
		"both-providers-fail":          "Observe retained delivery state when both configured providers are unavailable.",
		"generation-cutover":           "Observe the producer transition retaining its original reporting ownership and history.",
		"receipt-reconciliation":       "Observe delivery receipts reconciling without resubmitting accepted work.",
		"report-monitoring":            "Observe missing or stale producer reporting being detected.",
		"account-continuity":           "Observe Signal account identity surviving service restart without linking again.",
		"relay-contention":             "Observe the Signal account refusing a second concurrent owner.",
		"receive-maintenance":          "Observe Signal receive/session maintenance continuing on the real linked account.",
		"storage_crash_recovery":       "Observe archive and backup-state recovery after a storage/process interruption in the disposable test environment.",
		"isolated_application_restore": "Restore a selected real application into isolation and verify its data and startup.",
		"notification_receipt":         "Observe an actual backup notification at its intended destination.",
		"missed_worker_route":          "Observe the configured alert when backup work or evidence is missing/stale.",
		"daily_delivery_route":         "Observe the daily backup report arriving through its configured route.",
	}
	if text, ok := help[id]; ok {
		return text + " Leave pending until you have performed and recorded the check."
	}
	return "Follow the live checklist for this check. Leave pending until you have performed and recorded the actual observation."
}
