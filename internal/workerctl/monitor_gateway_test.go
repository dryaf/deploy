package workerctl

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dryaf/deploy/internal/config"
)

func TestMonitorGatewayRejectsSharedContractChangesBeforeEffects(t *testing.T) {
	for _, change := range []string{"cadence", "route", "backup-activity", "gateway-activity", "remove-monitor", "history"} {
		t.Run(change, func(t *testing.T) {
			f := newMappingFixture(t)
			inv, err := config.ReadInventory(writeMonitorScopeFixture(t))
			if err != nil {
				t.Fatal(err)
			}
			f.r.Server, f.r.Desired = "pi", *inv.Servers["pi"].Desired
			f.r.DesiredScope = 1
			f.r.DesiredHash, _ = f.r.Desired.NotificationFingerprint()
			if err := retainDeclaration(f.d, f.r.Desired, f.r.DesiredHash, 1); err != nil {
				t.Fatal(err)
			}
			j := f.journal(t)
			j.Pins.DesiredScope, j.Pins.DesiredHash = 1, f.r.DesiredHash
			if err := f.d.WriteJSON("operation.json", j, true); err != nil {
				t.Fatal(err)
			}
			original, _ := os.ReadFile(filepath.Join(f.paths.Control, "operation.json"))
			disabled := false
			switch change {
			case "cadence":
				f.r.Desired.Monitor.Interval = "2m"
			case "route":
				f.r.Desired.Monitor.Notifications.Route = "other"
			case "backup-activity":
				f.r.Desired.Backup.Enabled = &disabled
			case "gateway-activity":
				f.r.Desired.Notification.Enabled = &disabled
			case "remove-monitor":
				f.r.Desired.Monitor = nil
			case "history":
				f.r.Desired.Monitor.History.Retention = "48h"
			}
			err = requireStableMonitorGateway(f.r, f.paths)
			if (err == nil) != (change == "history") {
				t.Fatal("incorrect monitor transition boundary", err)
			}
			after, _ := os.ReadFile(filepath.Join(f.paths.Control, "operation.json"))
			if string(after) != string(original) || f.calls != 0 {
				t.Fatal("shared gateway guard changed retained authority")
			}
		})
	}
}
