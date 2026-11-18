package workerctl

import (
	"context"
	"strings"
	"time"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/monitor"
	"github.com/dryaf/deploy/internal/safefs"
	"github.com/dryaf/deploy/internal/workerweb"
)

func overviewMonitor(ctx context.Context, name string, d config.DesiredWorkers, f TargetFacts, w workerweb.Worker) (workerweb.Worker, []workerweb.Server, []workerweb.Incident, []string) {
	servers := []workerweb.Server{}
	for _, alias := range d.Monitor.Targets {
		servers = append(servers, workerweb.Server{Name: alias, Condition: "unknown"})
	}
	if config.WorkerEnabled(d.Monitor.Local) {
		servers = append(servers, workerweb.Server{Name: name, Condition: "unknown"})
	}
	paths, err := ResolvePaths("monitor-worker", d.Monitor.Paths, f)
	if err != nil {
		return w, servers, nil, nil
	}
	hash, _ := d.Fingerprint()
	result, err := operateMonitorInstallation(ctx, ControlRequest{Version: 1, Worker: "monitor-worker", Server: name, Action: "status", Facts: f, Desired: d, DesiredHash: hash}, paths, "")
	if err != nil || result.Monitor == nil || result.Monitor.Status == nil {
		w.Detail = "Monitoring observations are unavailable, not installed, or busy. Check terminal status."
		return w, servers, nil, nil
	}
	w.State = result.State
	w.Service = webService(ctx, monitorUnitName)
	status := result.Monitor.Status
	w.ObservedAt = status.State.LastCycle
	stale, _ := time.ParseDuration(d.Monitor.StaleAfter)
	w.ValidUntil = w.ObservedAt.Add(stale)
	w.Condition = "ok"
	w.Pending = &status.PendingBatches
	if result.State != "active" {
		w.Condition = "paused"
	}
	if status.Stale || status.State.LastCycle.After(time.Now().Add(5*time.Second)) || result.Code != "ok" || status.State.HistoryError != "" || status.State.DeliveryError != "" || status.State.HeartbeatError != "" {
		w.Condition = "unknown"
	}
	w.Detail = "Fresh observations and incident decisions are independent of notification delivery."
	for _, problem := range []string{status.State.HistoryError, status.State.DeliveryError, status.State.HeartbeatError} {
		if problem != "" {
			w.Detail += " " + strings.ReplaceAll(problem, "_", " ") + "."
		}
	}
	incidents := []workerweb.Incident{}
	for key, s := range status.Subjects {
		incidents = append(incidents, workerweb.Incident{Subject: key, Condition: s.Condition, Reason: s.Reason, ObservedAt: s.ObservedAt, ValidUntil: s.ValidUntil})
	}
	control, err := safefs.Open(paths.Control)
	if err != nil {
		return w, servers, incidents, nil
	}
	defer control.Close()
	var prep monitorPreparation
	if err = control.ReadJSON("installation.json", &prep); err != nil || prep.Reservation != status.State.Reservation {
		return w, servers, incidents, nil
	}
	r, err := monitor.ReadRuntime(prep.Runtime)
	if err != nil || r.Hash() != status.State.RuntimeHash {
		return w, servers, incidents, nil
	}
	s, err := monitor.OpenReadOnly(paths.State, r)
	if err != nil {
		return w, servers, incidents, nil
	}
	defer s.Close()
	for i := range incidents {
		if actual, ok := s.State.Subjects[incidents[i].Subject]; ok && actual.Condition == "retired" {
			incidents[i].Condition = "retired"
		}
	}
	for i := range servers {
		key := "host/" + servers[i].Name
		if servers[i].Name == name {
			key = "local/host"
		}
		obs, found := s.State.Baseline[key]
		if !found {
			continue
		}
		stateKey := actualOverviewSubject(key, s.State.SubjectEpochs)
		state, ok := status.Subjects[stateKey]
		if !ok {
			continue
		}
		servers[i].Condition = state.Condition
		servers[i].ObservedAt = obs.At
		servers[i].ValidUntil = obs.At.Add(stale)
		if obs.At.After(time.Now().Add(5 * time.Second)) {
			servers[i].Condition = "unknown"
		}
		if obs.OK && !obs.At.After(time.Now().Add(5*time.Second)) && servers[i].ValidUntil.After(time.Now()) {
			value := func(key string) *float64 {
				v, ok := obs.Values[key]
				if !ok {
					return nil
				}
				return &v
			}
			servers[i].CPU = value("cpu_percent")
			servers[i].Memory = value("memory_percent")
			servers[i].Disk = value("disk_percent")
			servers[i].Uptime = value("uptime_seconds")
		}
		// Include independent host threshold faults in the server's badge.
		for subject, v := range status.Subjects {
			if strings.HasPrefix(subject, key+"/") && s.State.Subjects[subject].Condition != "retired" && overviewRank(v.Condition) > overviewRank(servers[i].Condition) {
				servers[i].Condition = v.Condition
			}
		}
	}
	notes := []string{}
	history, err := s.OpenHistory(ctx, r.Policy.History, true)
	if err == nil {
		defer history.Close()
		samples, e := history.Query(ctx, "", time.Now().Add(-6*time.Hour), 1000)
		if e == nil {
			for n := len(samples) - 1; n >= 0; n-- {
				obs := samples[n]
				v, ok := obs.Values["cpu_percent"]
				if !ok {
					continue
				}
				for i := range servers {
					key := "host/" + servers[i].Name
					if servers[i].Name == name {
						key = "local/host"
					}
					if obs.Key == key && obs.ConfigRevision == r.Hash() {
						servers[i].History = append(servers[i].History, workerweb.Point{At: obs.At, Value: v})
					}
				}
			}
		} else {
			notes = append(notes, "Monitoring history is unavailable; current status is shown separately.")
		}
	} else {
		notes = append(notes, "Monitoring history is unavailable; current status is shown separately.")
	}
	return w, servers, incidents, notes
}
func actualOverviewSubject(key string, epochs map[string]string) string {
	if epochs[key] != "" {
		return key + "/" + epochs[key]
	}
	return key
}
