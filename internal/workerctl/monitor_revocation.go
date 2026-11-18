package workerctl

import (
	"context"
	"fmt"
	"os"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/safefs"
)

type monitorRevocation struct {
	Target  string              `json:"target"`
	Receipt monitorAgentReceipt `json:"receipt"`
}

func inspectMonitorRevocations(d *safefs.Directory, prep monitorPreparation) error {
	for alias, hash := range prep.Revocations {
		if !config.ValidInventoryName(alias) || !validDigest(hash) {
			return fmt.Errorf("invalid monitoring revocation history")
		}
		var v monitorRevocation
		if err := d.ReadJSON("revocations/"+hash+".json", &v); err != nil {
			return fmt.Errorf("monitoring revocation authority unavailable: %w", err)
		}
		if protocol.Hash(v) != hash || v.Target != alias || !v.Receipt.Revoked || v.Receipt.Reservation != prep.Reservation {
			return fmt.Errorf("monitoring revocation history changed")
		}
	}
	return nil
}

func (c CLI) completeMonitorRevocation(ctx context.Context, server config.ServerConfig, helper Artifact, request ControlRequest, source ControlResult) error {
	if source.State != "revoked" || source.Code != "ok" || source.Monitor == nil || source.Monitor.Revocation == nil {
		return fmt.Errorf("monitoring source revocation was not confirmed")
	}
	request.Action = "revoke-complete"
	request.Inputs = nil
	request.Monitor = &MonitorControlInput{Revocation: source.Monitor.Revocation}
	_, err := c.Controller.Apply(ctx, server, helper, request)
	return err
}

func recordMonitorRevocation(d *safefs.Directory, prep *monitorPreparation, v monitorRevocation) error {
	r := v.Receipt
	if !config.ValidInventoryName(v.Target) || r.Version != 1 || !r.Revoked || r.Reservation != prep.Reservation || r.Reservation.Validate() != nil || !validDigest(r.PolicyHash) || !validDigest(r.HelperHash) || r.Line == "" || r.GrantID != "" && !safefs.ValidID(r.GrantID, "n") {
		return fmt.Errorf("monitoring revocation receipt changed")
	}
	hash := protocol.Hash(v)
	public, pending := prep.PublicKeys[v.Target]
	if pending {
		if public != r.PublicKey || prep.KeyGrants[v.Target] != r.GrantID {
			return fmt.Errorf("monitoring revocation belongs to another key grant")
		}
	} else if prep.Revocations[v.Target] != hash {
		return fmt.Errorf("monitoring revocation has no retained key authority")
	}
	if err := d.Mkdir("revocations"); err != nil {
		return err
	}
	name := "revocations/" + hash + ".json"
	var retained monitorRevocation
	if err := d.ReadJSON(name, &retained); os.IsNotExist(err) {
		if !pending {
			return fmt.Errorf("monitoring revocation authority is missing")
		}
		if err = d.WriteJSON(name, v, false); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if protocol.Hash(retained) != hash {
		return fmt.Errorf("monitoring revocation archive changed")
	}
	if prep.Revocations == nil {
		prep.Revocations = map[string]string{}
	}
	prep.Revocations[v.Target] = hash
	delete(prep.PublicKeys, v.Target)
	delete(prep.KeyGrants, v.Target)
	return d.WriteJSON("installation.json", *prep, true)
}
