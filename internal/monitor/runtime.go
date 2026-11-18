package monitor

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/dryaf/deploy/internal/safefs"
)

// Cycle stores incident intent before history and delivery. Auxiliary failures
// remain visible in status and stop the external success heartbeat.
func Cycle(ctx context.Context, path string, r Runtime, c Collector) error {
	s, err := Open(path, false, r)
	if err != nil {
		return err
	}
	defer s.Close()
	now := time.Now().UTC()
	if c.Now != nil {
		now = c.Now().UTC()
	}
	interval, _ := time.ParseDuration(r.Policy.Interval)
	if !s.State.LastCycle.IsZero() && now.Sub(s.State.LastCycle) < interval {
		return fmt.Errorf("next monitoring sample is not due yet; wait for the configured interval")
	}
	observations := c.Collect(ctx, r)
	at := time.Now().UTC()
	if c.Now != nil {
		at = c.Now().UTC()
	}
	if err = s.Evaluate(r, at, observations); err != nil {
		var capacity *outboxCapacityError
		if !errors.As(err, &capacity) {
			return err
		}
		if err = s.recordBackpressure(capacity.candidate); err != nil {
			return err
		}
	}
	s.State.HistoryError = ""
	h, historyErr := s.OpenHistory(ctx, r.Policy.History)
	if historyErr == nil {
		historyErr = h.Append(ctx, at, observations)
		if closeErr := h.Close(); historyErr == nil {
			historyErr = closeErr
		}
	}
	if historyErr != nil {
		s.State.HistoryError = "history_unavailable"
	}
	s.State.DeliveryError = ""
	if s.State.Backpressure != nil {
		s.State.DeliveryError = "outbox_capacity"
	}
	if s.State.Active {
		if err = s.Flush(ctx, r); err != nil {
			s.State.DeliveryError = "gateway_unavailable"
		}
	}
	s.State.HeartbeatError = ""
	if s.State.Active && s.State.HistoryError == "" && s.State.DeliveryError == "" {
		if err = Heartbeat(ctx, r.Policy.HeartbeatURLFile); err != nil {
			s.State.HeartbeatError = "heartbeat_unavailable"
		}
	}
	return s.save()
}

func RunLocal(ctx context.Context, args []string, out io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("monitor-worker <serve|run|status|history> --local --config FILE --state-dir DIR")
	}
	f := flag.NewFlagSet("monitor-worker", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	local := f.Bool("local", false, "")
	file := f.String("config", "", "")
	path := f.String("state-dir", "", "")
	probe := f.String("probe", "", "")
	limit := f.Int("limit", 100, "")
	since := f.String("since", "24h", "")
	if err := f.Parse(args[1:]); err != nil {
		return err
	}
	if !*local || *file == "" || *path == "" || f.NArg() != 0 {
		return fmt.Errorf("monitor local operation requires exact config and state paths")
	}
	raw, err := readPrivate(*file, 128<<10)
	if err != nil {
		return err
	}
	var r Runtime
	if err = safefs.DecodeJSON(raw, &r, 128<<10); err != nil {
		return err
	}
	if err = r.Validate(); err != nil {
		return err
	}
	executable, e := os.Executable()
	if e != nil {
		return e
	}
	binaryFile, e := os.Open(executable)
	if e != nil {
		return e
	}
	digest := sha256.New()
	_, e = io.Copy(digest, binaryFile)
	binaryFile.Close()
	if e != nil || fmt.Sprintf("%x", digest.Sum(nil)) != r.HelperSHA256 {
		return fmt.Errorf("monitor helper differs from the installed runtime pin")
	}

	switch args[0] {
	case "serve":
		d, err := safefs.Open(*path)
		if err != nil {
			return err
		}
		defer d.Close()
		lease, err := d.Lock("service.lease", true, true)
		if err != nil {
			return err
		}
		defer lease.Close()
		interval, _ := time.ParseDuration(r.Policy.Interval)
		for {
			if err = Cycle(ctx, *path, r, Collector{}); err != nil {
				fmt.Fprintln(out, "monitor cycle failed; retained state requires inspection")
			}
			timer := time.NewTimer(interval)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	case "run":
		return Cycle(ctx, *path, r, Collector{})
	case "status", "history":
		s, err := OpenReadOnly(*path, r)
		if err != nil {
			return err
		}
		defer s.Close()
		if args[0] == "status" {
			return json.NewEncoder(out).Encode(s.Status(time.Now().UTC()))
		}
		duration, err := time.ParseDuration(*since)
		if err != nil || duration <= 0 || duration > 365*24*time.Hour {
			return fmt.Errorf("since must be a duration up to 365 days")
		}
		h, err := s.OpenHistory(ctx, r.Policy.History, true)
		if err != nil {
			return err
		}
		defer h.Close()
		samples, err := h.Query(ctx, *probe, time.Now().UTC().Add(-duration), *limit)
		if err != nil {
			return err
		}
		return json.NewEncoder(out).Encode(samples)
	default:
		return fmt.Errorf("unsupported monitor local operation")
	}
}

// ReadRuntime reads private input without exposing it through status/history.
func ReadRuntime(file string) (Runtime, error) {
	var r Runtime
	raw, err := readPrivate(file, 128<<10)
	if err != nil {
		return r, err
	}
	if err = safefs.DecodeJSON(raw, &r, 128<<10); err != nil {
		return r, err
	}
	return r, r.Validate()
}
