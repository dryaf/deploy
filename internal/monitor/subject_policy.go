package monitor

import (
	"strings"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/protocol"
)

func actualSubjectKey(base string, epochs map[string]string) string {
	if epoch := epochs[base]; epoch != "" {
		return base + "/" + epoch
	}
	return base
}

// A new endpoint or criterion is a new subject incarnation. Changing retention,
// credentials or the gateway does not declare an old server incident recovered.
func subjectPolicies(r Runtime) map[string]string {
	out := map[string]string{}
	for _, spec := range subjects(r.Policy) {
		probe := config.MonitorProbe{}
		if strings.HasPrefix(spec.Probe, "probe/") {
			probe = r.Policy.Probes[strings.TrimPrefix(spec.Probe, "probe/")]
			probe.Thresholds = nil
			probe.HeadersFile = ""
			probe.HeadersInput = ""
		}
		server := probe.Server
		if strings.HasPrefix(spec.Probe, "host/") {
			server = strings.TrimPrefix(spec.Probe, "host/")
		}
		remote := r.Remotes[server]
		out[spec.Key] = protocol.Hash(struct {
			Probe                config.MonitorProbe
			Rule                 *config.MonitorThreshold
			Host, User, Trust    string
			Port                 int
			Timeout              string
			Failures, Recoveries int
		}{probe, spec.Rule, remote.Host, remote.User, remote.KnownHostsFile, remote.Port, r.Policy.Timeout, r.Policy.FailureCount, r.Policy.RecoveryCount})
	}
	return out
}
