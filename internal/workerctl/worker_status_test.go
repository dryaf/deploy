package workerctl

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/config"
)

func TestOverviewPreservesControlFailureAndStopsSetup(t *testing.T) {
	file, catalog := setupFixture(t, cliInventory)
	inv, err := config.ReadInventory(file)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	inspector := &installedGuideInspector{}
	c := CLI{Inspector: inspector, Out: &out, Controller: qualificationController(func(r ControlRequest) (ControlResult, error) {
		if r.Action != "status" {
			t.Fatal(r.Action)
		}
		if r.Worker == "backup-worker" {
			return ControlResult{}, controlResponseError{Result: controlFailure(errors.New("check the archive mount"))}
		}
		return ControlResult{Version: 1, State: "active", Code: "ok"}, nil
	})}
	v := Invocation{Server: "manager", Options: Options{Inventory: file, Catalog: catalog}}
	lines, states, err := c.overview(t.Context(), inv, v)
	if err == nil || len(lines) != 2 || lines[0].State != "active" || lines[1].State != "needs_action" || lines[1].Code != "operation_failed" || lines[1].Next != "check the archive mount" || out.Len() != 0 || len(inspector.calls) != 1 {
		t.Fatal(lines, err, out.String(), inspector.calls)
	}
	if _, err = nextGuideStep(*inv.Servers["manager"].Desired, states); err == nil {
		t.Fatal("guide continued after a failed observation")
	}
	if err = os.WriteFile(file, []byte(strings.Replace(cliInventory, "raspberrypi.local", "other.example", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = c.Overview(t.Context(), inv, v.Server, v.Options); err == nil || len(inspector.calls) != 1 {
		t.Fatal("changed inventory used", err, inspector.calls)
	}
}
