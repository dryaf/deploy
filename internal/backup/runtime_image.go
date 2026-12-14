package backup

import (
	"errors"
	"fmt"
	"os/exec"
	"time"

	"github.com/dryaf/deploy/internal/process"
)

func ensurePinnedRuntimeImage(image string) error {
	_, err := process.LimitedOutput(exec.Command("podman", "image", "exists", image), 30*time.Second, 4096)
	if err == nil {
		return nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		return fmt.Errorf("pinned runtime image lookup failed")
	}
	// Podman pull has no --policy flag. Only the documented 'image exists'
	// not-found status permits a pull; storage/runtime failures remain failures.
	if _, err := process.LimitedOutput(exec.Command("podman", "pull", "--quiet", image), 15*time.Minute, 64<<10); err != nil {
		return fmt.Errorf("pinned runtime image pull failed")
	}
	return nil
}
