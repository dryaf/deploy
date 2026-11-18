package workerctl

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/monitor"
)

func (c CLI) uninstallMonitor(ctx context.Context, v Invocation, inv config.ServerInventory, facts TargetFacts, helper Artifact, r ControlRequest) error {
	server := inv.Servers[v.Server]
	r.Action = "status"
	observed, err := c.Controller.Apply(ctx, server, helper, r)
	if err != nil {
		return err
	}
	if observed.Monitor == nil {
		return fmt.Errorf("monitor source revocation authority unavailable")
	}
	type target struct {
		server config.ServerConfig
		facts  TargetFacts
		helper Artifact
		public string
		grant  string
	}
	targets := map[string]target{}
	catalog := v.Options.Catalog
	if catalog == "" {
		catalog = DefaultCatalog()
	}
	for alias, public := range observed.Monitor.PublicKeys {
		s, ok := inv.Servers[alias]
		if !ok {
			return fmt.Errorf("retain source alias %s until monitoring access has been revoked", alias)
		}
		f, e := c.Inspector.Inspect(ctx, s)
		if e != nil {
			return e
		}
		a, e := ResolveArtifacts(inv.Servers[v.Server].Desired.Monitor.Artifacts, f.Arch, catalog)
		if e != nil {
			return e
		}
		targets[alias] = target{s, f, a.Helper, public, observed.Monitor.KeyGrants[alias]}
	}
	// The uninstalling journal is committed only after the service is stopped
	// and disabled. Its unit may already be gone; go straight to the existing
	// removal recovery instead of requiring that deleted file to disable again.
	if observed.State != "uninstalling" && observed.State != "uninstalled" {
		r.Action = "disable"
		if _, err = c.Controller.Apply(ctx, server, helper, r); err != nil {
			return err
		}
	}
	for alias, t := range targets {
		policy := monitor.AgentPolicy{Version: monitor.Version, Target: alias}
		revoke := ControlRequest{Version: 1, Worker: "monitor-agent", Server: alias, Action: "revoke", Facts: t.facts, DesiredHash: r.DesiredHash, Monitor: &MonitorControlInput{Policy: &policy, Reservation: &observed.Monitor.Reservation, PublicKey: t.public, GrantID: t.grant}}
		receipt, err := c.Controller.Apply(ctx, t.server, t.helper, revoke)
		if err != nil {
			return err
		}
		if err = c.completeMonitorRevocation(ctx, server, helper, r, receipt); err != nil {
			return err
		}
	}
	r.Action = "uninstall"
	result, err := c.Controller.Apply(ctx, server, helper, r)
	if err != nil {
		return err
	}
	result.Next = "monitoring source access revoked and owned service removed; incident/outbox state, observations and audit receipts retained"
	if v.Options.JSON {
		return json.NewEncoder(c.Out).Encode(result)
	}
	return printControlResult(c.Out, v.Server, "monitor-worker", result)
}
