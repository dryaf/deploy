package install

import (
	"context"
	"fmt"
	"strings"

	"github.com/dryaf/deploy/internal/config"
)

// UserServiceSpec shares the loaded-definition, executable, argv and process
// ownership checks used by the native services. It grants no start authority.
type UserServiceSpec struct {
	Unit, Directory, Executable string
	Arguments                   []string
}
type UserServiceObservation struct {
	Loaded, Active, Enabled bool
	PID                     uint32
}

func InspectOwnedUserService(ctx context.Context, s UserServiceSpec) (UserServiceObservation, error) {
	if !strings.HasSuffix(s.Unit, ".service") || strings.ContainsAny(s.Unit, "/\\ \t\r\n") || !config.WorkerAbsolutePath(s.Directory) || !config.WorkerAbsolutePath(s.Executable) {
		return UserServiceObservation{}, fmt.Errorf("invalid owned user service specification")
	}
	var escaped strings.Builder
	for i, b := range []byte(s.Unit) {
		if (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9' && i > 0) {
			escaped.WriteByte(b)
		} else {
			fmt.Fprintf(&escaped, "_%02x", b)
		}
	}
	state, err := (userSignalServiceManager{}).inspectUnit(ctx, s.Unit, s.Directory, "/org/freedesktop/systemd1/unit/"+escaped.String(), s.Executable, s.Arguments)
	return UserServiceObservation{Loaded: state.Loaded, Active: state.Active, Enabled: state.Enabled, PID: state.PID}, err
}
