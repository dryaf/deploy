package workerctl

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/process"
)

// A shallow inspection has plan details for the public CLI. The guide and
// overview use only the explicit observation, never serialized command output.
type workerStatus struct {
	kind   string
	plan   *Plan
	result ControlResult
	err    error
}

type statusQuery struct {
	helper  Artifact
	request ControlRequest
	into    *workerStatus
}

func (c CLI) prepareStatus(ctx context.Context, inv config.ServerInventory, alias string, facts TargetFacts, catalog string, s *workerStatus) (*statusQuery, error) {
	server := inv.Servers[alias]
	req := ControlRequest{Version: 1, Server: alias, Worker: s.kind, Action: "status", Facts: facts, Desired: *server.Desired}
	if s.kind == "monitor-worker" {
		a, err := ResolveArtifacts(req.Desired.Monitor.Artifacts, facts.Arch, catalog)
		if err != nil {
			return nil, err
		}
		req.DesiredHash, err = req.Desired.Fingerprint()
		if err != nil {
			return nil, err
		}
		return &statusQuery{a.Helper, req, s}, nil
	}
	p, err := DeclarationPlan(inv, s.kind, alias, "status")
	if err != nil {
		return nil, err
	}
	p, err = ResolvePlan(p, server, facts, catalog)
	if err != nil {
		return nil, err
	}
	inspector, ok := c.Inspector.(StatusInspector)
	if !ok {
		return nil, fmt.Errorf("target status inspection is unavailable")
	}
	observed, err := inspector.Status(ctx, server, s.kind, *p.Paths)
	if err != nil {
		return nil, err
	}
	p = ApplyStatus(p, observed)
	if p.Artifacts == nil || p.Code != "admission_unverified" {
		s.plan = &p
		s.result = ControlResult{Version: p.Version, State: p.State, Code: p.Code, Next: p.Next}
		return nil, nil
	}
	req.DesiredScope, req.DesiredHash = p.DesiredScope, p.DesiredHash
	if s.kind == "backup-worker" {
		req.Desired = backupDesired(req.Desired)
		req.SourceTargets, err = declaredSourceTargets(inv, req.Desired)
		if err != nil {
			return nil, err
		}
	}
	return &statusQuery{p.Artifacts.Helper, req, s}, nil
}

// A refresh is scoped to one resolved host. Each role keeps its own admission,
// source bindings, result and error, even when the helper transfer is shared.
func (c CLI) workerStatuses(ctx context.Context, inv config.ServerInventory, v Invocation, kinds []string) []workerStatus {
	if c.Inspector == nil {
		c.Inspector = SSHInspector{}
	}
	server := inv.Servers[v.Server]
	results := make([]workerStatus, len(kinds))
	facts, hostErr := c.Inspector.Inspect(ctx, server)
	catalog := v.Options.Catalog
	if catalog == "" {
		catalog = DefaultCatalog()
	}
	var queries []*statusQuery
	for i, kind := range kinds {
		s := &results[i]
		s.kind = kind
		if hostErr != nil {
			s.err = hostErr
			s.result.Code = "host_unavailable"
			continue
		}
		if s.err = ctx.Err(); s.err != nil {
			continue
		}
		q, err := c.prepareStatus(ctx, inv, v.Server, facts, catalog, s)
		if err != nil {
			s.err = err
			continue
		}
		if q != nil {
			queries = append(queries, q)
		}
	}
	c.runStatusQueries(ctx, server, queries)
	for i := range results {
		s := &results[i]
		if s.err == nil && (s.result.Version != 1 || s.result.State == "") {
			s.err = fmt.Errorf("incomplete status reply")
		}
	}
	return results
}

func (c CLI) runStatusQueries(ctx context.Context, server config.ServerConfig, queries []*statusQuery) {
	if c.Controller != nil {
		for _, q := range queries {
			if q.into.err = ctx.Err(); q.into.err == nil {
				q.into.result, q.into.err = c.Controller.Apply(ctx, server, q.helper, q.request)
			}
		}
		return
	}
	// prepareStatus verified each local artifact. Group only within this refresh
	// and keep the original role order even when digests differ.
	groups := map[string][]*statusQuery{}
	for _, q := range queries {
		groups[q.helper.SHA256] = append(groups[q.helper.SHA256], q)
	}
	for _, first := range queries {
		group := groups[first.helper.SHA256]
		if len(group) == 0 {
			continue
		}
		delete(groups, first.helper.SHA256)
		var more []ControlRequest
		for _, q := range group[1:] {
			more = append(more, q.request)
		}
		out := process.Buffer{Limit: len(group) * (maxControlFrame + 4)}
		err := ctx.Err()
		if err == nil {
			err = runControlHelper(ctx, server, first.helper, first.request, more, &out)
		}
		replies := bytes.NewReader(out.Bytes())
		for _, q := range group {
			if err != nil {
				q.into.err = err
				continue
			}
			q.into.result, q.into.err = readControlResult(replies, "status")
		}
	}
}

func (s workerStatus) observation(v Invocation) ControlResult {
	if s.err == nil {
		return s.result
	}
	// Only expose the diagnostic fields of a framed control failure. Local
	// errors may contain private paths, SSH output or credential inputs.
	var remote controlResponseError
	if errors.As(s.err, &remote) {
		r := remote.Result
		if r.Version == 1 && r.State == "needs_action" && (r.Code == "operation_failed" || r.Code == "invalid_request") && len(r.Next) <= 1024 && strings.IndexFunc(r.Next, unicode.IsControl) < 0 {
			return ControlResult{Version: 1, State: r.State, Code: r.Code, Next: r.Next}
		}
	}
	code := "unavailable"
	if s.result.Code == "host_unavailable" {
		code = s.result.Code
	}
	return ControlResult{State: "unknown", Code: code, Next: "Check prerequisites with " + workersCommand(v, "check")}
}

func (c CLI) printStatuses(ctx context.Context, inv config.ServerInventory, v Invocation, kinds []string, grouped bool) error {
	statuses := c.workerStatuses(ctx, inv, v, kinds)
	workers := map[string]any{}
	for _, s := range statuses {
		if s.err != nil {
			return s.err
		}
		if s.plan != nil {
			workers[s.kind] = s.plan
		} else {
			workers[s.kind] = s.result
		}
		if grouped && v.Options.JSON {
			continue
		}
		var err error
		switch {
		case s.plan != nil:
			err = PrintPlan(c.Out, *s.plan, v.Options.JSON)
		case s.kind == "monitor-worker":
			err = c.printMonitorResult(v, s.result)
		case v.Options.JSON:
			err = json.NewEncoder(c.Out).Encode(s.result)
		default:
			err = c.showResult(v, s.kind, s.result)
		}
		if err != nil {
			return err
		}
	}
	if grouped && v.Options.JSON {
		return json.NewEncoder(c.Out).Encode(struct {
			Version int            `json:"version"`
			Workers map[string]any `json:"workers"`
		}{1, workers})
	}
	return nil
}
