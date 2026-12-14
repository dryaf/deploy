package workerctl

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/config"
	"github.com/dryaf/deploy/internal/notification/install"
	"github.com/dryaf/deploy/internal/safefs"
)

type setupInspector struct {
	calls  []string
	fail   map[string]bool
	broken bool
}

func (s *setupInspector) Inspect(_ context.Context, server config.ServerConfig) (TargetFacts, error) {
	s.calls = append(s.calls, server.Host)
	if s.fail[server.Host] {
		return TargetFacts{}, errors.New("unreachable")
	}
	f := testFacts()
	f.User = server.User
	for _, name := range []string{"python3", "loginctl", "quadlet", "cgroup_v2", "sqlite3", "prlimit", "timeout", "sqlite_nofollow"} {
		f.Tools[name] = true
	}
	if s.broken {
		f.Linger = false
		f.Tools["quadlet"] = false
		f.Tools["sqlite_nofollow"] = false
	}
	return f, nil
}
func (s *setupInspector) Status(context.Context, config.ServerConfig, string, ResolvedPaths) (TargetStatus, error) {
	return TargetStatus{LoadState: "not-found", ActiveState: "inactive", Paths: []PathObservation{{Name: "manifest", Safe: true}, {Name: "state", Safe: true}}}, nil
}

func setupFixture(t *testing.T, body string) (string, string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "server.yaml")
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "workers")
	if _, _, err := AssembleCoreBundle(dir, bundleFixture(t), true); err != nil {
		t.Fatal(err)
	}
	return file, filepath.Join(dir, "catalog.json")
}

func TestWorkersParsingOfflineAndUnattendedSafety(t *testing.T) {
	file, catalog := setupFixture(t, cliInventory)
	before, _ := os.ReadFile(file)
	for _, op := range []string{"setup", "configure", "check", "status"} {
		for _, args := range [][]string{{op, "manager", "--json", "--dry-run"}, {"--servers", file, op, "manager", "--dry-run", "--json"}, {op, "--dry-run", "--json"}, {"--servers", file, op, "--json", "--dry-run"}} {
			var out bytes.Buffer
			inspector := &setupInspector{}
			c := CLI{Out: &out, Inspector: inspector, Controller: qualificationController(func(ControlRequest) (ControlResult, error) {
				t.Fatal("offline command invoked controller")
				return ControlResult{}, nil
			})}
			if err := c.RunWorkers(context.Background(), args, Options{Inventory: file, Catalog: catalog}); err != nil {
				t.Fatal(args, err)
			}
			var response struct {
				Version int
				Plans   []Plan
			}
			if err := json.Unmarshal(out.Bytes(), &response); err != nil || response.Version != 1 || len(response.Plans) != 2 {
				t.Fatal(out.String(), err)
			}
			if len(inspector.calls) != 0 {
				t.Fatal("offline guide used SSH")
			}
		}
	}
	for _, args := range [][]string{{"setup", ""}, {"check", "source"}, {"status", "typo"}, {"manager"}, {"setup", "manager", "extra"}, {"check", "manager", "--provider", "signal"}, {"setup", "manager", "--non-interactive"}, {"setup", "manager", "--json"}, {"configure", "manager", "--non-interactive"}, {"setup", "--recover", "--fenced"}} {
		inspector := &setupInspector{}
		if err := (CLI{Inspector: inspector}).RunWorkers(context.Background(), args, Options{Inventory: file, Catalog: catalog}); err == nil {
			t.Fatal("invalid/unattended invocation accepted", args)
		}
		if len(inspector.calls) != 0 {
			t.Fatal("invalid/unattended guide used SSH", args)
		}
	}
	after, _ := os.ReadFile(file)
	if !bytes.Equal(before, after) {
		t.Fatal("preview changed inventory")
	}
}

func TestWorkersCheckCollectsProblemsAndDoesNotMutate(t *testing.T) {
	body := strings.Replace(cliInventory, "sources: [source]", "sources: [source, unavailable]", 1) + "  unavailable: {host: absent.test, user: app}\n"
	file, catalog := setupFixture(t, body)
	before, _ := os.ReadFile(file)
	inspector := &setupInspector{broken: true, fail: map[string]bool{"absent.test": true}}
	var out bytes.Buffer
	c := CLI{Inspector: inspector, Out: &out, Controller: qualificationController(func(ControlRequest) (ControlResult, error) {
		t.Fatal("check invoked mutation controller")
		return ControlResult{}, nil
	})}
	if err := c.RunWorkers(context.Background(), []string{"check", "manager", "--json"}, Options{Inventory: file, Catalog: catalog}); err == nil {
		t.Fatal("missing prerequisites passed")
	}
	var report SetupReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.State != "needs_action" {
		t.Fatal(out.String(), err)
	}
	for _, want := range []string{"Telegram bot token", "Background services after logout", "quadlet", "sqlite_nofollow", "unavailable"} {
		if !strings.Contains(out.String(), want) {
			t.Fatal("missing collected issue", want, out.String())
		}
	}
	if len(inspector.calls) != 3 {
		t.Fatal("did not inspect worker and all sources", inspector.calls)
	}
	after, _ := os.ReadFile(file)
	if !bytes.Equal(before, after) {
		t.Fatal("check edited inventory")
	}
}

func TestWorkersCheckPassAndCombinedStatusJSON(t *testing.T) {
	body := strings.Replace(cliInventory, "providers: [telegram]", "providers: {telegram: {token_file: ~/.config/private/token, chat_id_file: ~/.config/private/chat}}", 1)
	file, catalog := setupFixture(t, body)
	for _, op := range []string{"check", "status"} {
		var out bytes.Buffer
		c := CLI{Inspector: &setupInspector{}, Out: &out, Controller: qualificationController(func(ControlRequest) (ControlResult, error) {
			t.Fatal("unexpected controller call")
			return ControlResult{}, nil
		})}
		if err := c.RunWorkers(context.Background(), []string{op, "manager", "--json"}, Options{Inventory: file, Catalog: catalog}); err != nil {
			t.Fatal(op, err, out.String())
		}
		if op == "check" {
			var report SetupReport
			if err := json.Unmarshal(out.Bytes(), &report); err != nil || report.State != "checks_passed" || !strings.Contains(report.Next, "source opt-ins") {
				t.Fatal(out.String(), err)
			}
		} else {
			var result struct {
				Version int
				Workers map[string]json.RawMessage
			}
			if err := json.Unmarshal(out.Bytes(), &result); err != nil || result.Version != 1 || len(result.Workers) != 2 {
				t.Fatal(out.String(), err)
			}
		}
	}
}

func TestWorkersCheckReportsLocalInputsEvenWhenWorkerSSHIsUnavailable(t *testing.T) {
	body := strings.Replace(cliInventory, "sources: [source]", "sources: []", 1)
	file, catalog := setupFixture(t, body)
	var out bytes.Buffer
	c := CLI{Out: &out, Inspector: &setupInspector{fail: map[string]bool{"raspberrypi.local": true}}}
	if err := c.RunWorkers(context.Background(), []string{"check", "manager", "--json"}, Options{Inventory: file, Catalog: catalog}); err == nil {
		t.Fatal("unreachable worker passed")
	}
	for _, field := range []string{"Telegram bot token", "Telegram destination chat ID", "Backup source servers", "SSH login and Python 3"} {
		if !strings.Contains(out.String(), field) {
			t.Fatal("SSH failure hid an independently known configuration issue", field, out.String())
		}
	}
}

func TestWorkersGuideRequiresExplicitSendBackupAndActivation(t *testing.T) {
	body := strings.Replace(cliInventory, "providers: [telegram]", "providers: {telegram: {token_file: ~/.config/private/token, chat_id_file: ~/.config/private/chat}}", 1)
	file, catalog := setupFixture(t, body)
	inv, err := config.ReadInventory(file)
	if err != nil {
		t.Fatal(err)
	}
	for i, action := range setupActions(*inv.Servers["manager"].Desired) {
		if action.operation != "test" && action.operation != "run" && action.operation != "activate" {
			continue
		}
		var out bytes.Buffer
		inspector := &setupInspector{}
		answers := strconv.Itoa(i+1) + "\n\n"
		c := CLI{Out: &out, Inspector: inspector, Prompt: StreamPrompt{Input: bufio.NewReader(strings.NewReader(answers))}, Controller: qualificationController(func(ControlRequest) (ControlResult, error) {
			t.Fatal("blank input performed sensitive action")
			return ControlResult{}, nil
		})}
		if err := c.RunWorkers(context.Background(), []string{"setup", "manager"}, Options{Inventory: file, Catalog: catalog}); err != nil {
			t.Fatal(action, err)
		}
		if len(inspector.calls) != 0 || !strings.Contains(out.String(), action.label) {
			t.Fatal("guide did not display and defer selected action", out.String())
		}
	}
}

func TestWorkersGuideStopsAfterUnknownOutcome(t *testing.T) {
	body := strings.Replace(cliInventory, "providers: [telegram]", "providers: {telegram: {token_file: ~/.config/private/token, chat_id_file: ~/.config/private/chat}}", 1)
	file, catalog := setupFixture(t, body)
	calls := 0
	var out bytes.Buffer
	c := CLI{Out: &out, Err: &out, Inspector: &setupInspector{}, Prompt: StreamPrompt{Input: bufio.NewReader(strings.NewReader("4\nsend\nactivate\n"))}, Controller: qualificationController(func(r ControlRequest) (ControlResult, error) {
		calls++
		if r.Action != "test" {
			t.Fatal("guide executed another action", r.Action)
		}
		return ControlResult{Version: 1, State: "needs_review", Code: "unknown", Next: "inspect the uncertain provider outcome"}, errors.New("lost reply")
	})}
	if err := c.RunWorkers(context.Background(), []string{"setup", "manager"}, Options{Inventory: file, Catalog: catalog}); err == nil || calls != 1 {
		t.Fatal("guide retried/ignored unknown outcome", calls, err)
	}
	if !strings.Contains(out.String(), "inspect the uncertain provider outcome") || !strings.Contains(out.String(), "Setup stopped") {
		t.Fatal(out.String())
	}
}

func TestWorkersConfigureRetentionIsExplicitAndKeepsExistingPolicy(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	for _, answer := range []string{"\n", "all\n", "bad\n0\n48\n"} {
		file, _ := setupFixture(t, backupOnlyInventory)
		before, _ := os.ReadFile(file)
		var out bytes.Buffer
		c := CLI{Out: &out, Err: &out, Prompt: StreamPrompt{Input: bufio.NewReader(strings.NewReader(answer))}}
		if err := c.RunWorkers(context.Background(), []string{"configure", "manager"}, Options{Inventory: file}); err != nil {
			t.Fatal(err)
		}
		inv, err := config.ReadInventory(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(answer, "48") {
			if inv.Servers["manager"].Desired.Backup.Retention.KeepLast != 48 {
				t.Fatal("retention selection lost")
			}
			c.Prompt = StreamPrompt{Input: bufio.NewReader(strings.NewReader(""))}
			if err := c.RunWorkers(context.Background(), []string{"configure", "manager"}, Options{Inventory: file}); err != nil {
				t.Fatal("existing retention prompted", err)
			}
		} else {
			after, _ := os.ReadFile(file)
			if !bytes.Equal(before, after) || inv.Servers["manager"].Desired.Backup.Retention != nil {
				t.Fatal("enabled cleanup by default")
			}
		}
	}
}

func TestWorkersPrerequisiteScriptPreservesOrdinaryFacts(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 unavailable")
	}
	bin := t.TempDir()
	for _, name := range []string{"systemctl", "loginctl", "sqlite3", "prlimit", "timeout", "podman", "ssh", "ssh-keygen", "bwrap", "busctl", "python3"} {
		body := "#!/bin/sh\nexit 0\n"
		if name == "loginctl" {
			body = "#!/bin/sh\nprintf 'yes\\n'\n"
		}
		if name == "sqlite3" {
			body = "#!/bin/sh\ntest \"$#\" = 6 && test \"$1\" = -init && test \"$2\" = /dev/null && test \"$3\" = -batch && test \"$4\" = -nofollow && test \"$5\" = :memory: && test \"$6\" = 'SELECT 1;'\n"
		}
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, script := range []string{inspectScript, prerequisiteScript} {
		cmd := exec.Command(python, "-I", "-c", script)
		cmd.Env = append(os.Environ(), "PATH="+bin)
		raw, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(err, string(raw))
		}
		var facts TargetFacts
		if err := json.Unmarshal(raw, &facts); err != nil {
			t.Fatal(err, string(raw))
		}
		if !facts.UserManager || !facts.Linger {
			t.Fatal(facts)
		}
		if script == inspectScript {
			if _, ok := facts.Tools["sqlite3"]; ok {
				t.Fatal("ordinary operation facts changed")
			}
		} else if !facts.Tools["sqlite_nofollow"] {
			t.Fatal("prerequisite probe touched another database or used different flags", facts)
		}
	}
}

type setupPrompt func(context.Context, string, bool) (string, error)

func (p setupPrompt) Ask(ctx context.Context, label string, secret bool) (string, error) {
	return p(ctx, label, secret)
}

func TestWorkersRetentionConflictsAndReadonlyCandidate(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	file, _ := setupFixture(t, backupOnlyInventory)
	before, _ := os.ReadFile(file)
	concurrent := append(append([]byte(nil), before...), []byte("# external change\n")...)
	c := CLI{Prompt: setupPrompt(func(context.Context, string, bool) (string, error) {
		if err := os.WriteFile(file, concurrent, 0600); err != nil {
			t.Fatal(err)
		}
		return "48", nil
	})}
	if err := c.RunWorkers(context.Background(), []string{"configure", "manager"}, Options{Inventory: file}); err == nil {
		t.Fatal("retention overwrote concurrent edit")
	}
	after, _ := os.ReadFile(file)
	if !bytes.Equal(after, concurrent) {
		t.Fatal("concurrent inventory lost")
	}
	body := strings.Replace(cliInventory, "providers: [telegram]", "providers: {telegram: {token_file: ~/.config/token, chat_id_file: ~/.config/chat}}", 1)
	body = strings.Replace(body, "sources: [source]", "sources: []", 1)
	file, _ = setupFixture(t, body)
	if err := os.Chmod(file, 0400); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	c = CLI{Out: &out, Prompt: StreamPrompt{Input: bufio.NewReader(strings.NewReader("source\n"))}}
	if err := c.RunWorkers(context.Background(), []string{"configure", "manager"}, Options{Inventory: file}); err != nil {
		t.Fatal(err)
	}
	candidate, err := config.ParseInventory(file, out.Bytes())
	if err != nil || len(candidate.Servers["manager"].Desired.Backup.Sources) != 1 {
		t.Fatal("expected one complete YAML candidate", out.String(), err)
	}
	after, _ = os.ReadFile(file)
	if string(after) != body {
		t.Fatal("readonly inventory changed")
	}
}

func TestWorkersGuideStopsForPendingQualificationAndUnknownDelivery(t *testing.T) {
	body := strings.Replace(cliInventory, "providers: [telegram]", "providers: {telegram: {token_file: ~/.config/token, chat_id_file: ~/.config/chat}}", 1)
	file, catalog := setupFixture(t, body)
	id, err := safefs.NewID("n")
	if err != nil {
		t.Fatal(err)
	}
	for _, pending := range []bool{false, true} {
		calls := []string{}
		answers := "4\nsend\n"
		if pending {
			answers = "5\n\npending\n"
		}
		var out bytes.Buffer
		c := CLI{Out: &out, Err: &out, Inspector: &setupInspector{}, Prompt: StreamPrompt{Input: bufio.NewReader(strings.NewReader(answers))}, Controller: qualificationController(func(r ControlRequest) (ControlResult, error) {
			calls = append(calls, r.Action)
			if !pending {
				if r.Action != "test" {
					t.Fatal("advanced beyond uncertain send", r.Action)
				}
				return ControlResult{Version: 1, State: "delivery_unknown", Code: "delivery_unknown", Next: "inspect provider outcome"}, nil
			}
			if r.Action != "qualify-begin" && r.Action != "qualify-commit" {
				t.Fatal("pending observation allowed unrelated operation", r.Action)
			}
			return ControlResult{Version: 1, State: "qualification_recorded", Code: "ok", QualificationSession: &install.QualificationSession{ID: id, Recorded: r.Action == "qualify-commit", Checks: []install.QualificationCheckSummary{{Scope: "installation", ID: "native-runtime", Result: "pending"}}}}, nil
		})}
		err := c.RunWorkers(context.Background(), []string{"setup", "manager"}, Options{Inventory: file, Catalog: catalog})
		if pending {
			if err != nil || len(calls) != 2 || !strings.Contains(out.String(), "Checks are still pending") {
				t.Fatal(calls, out.String(), err)
			}
		} else if err == nil || len(calls) != 1 || !strings.Contains(out.String(), "inspect provider outcome") {
			t.Fatal(calls, out.String(), err)
		}
	}
}

func TestWorkersSignalQuestionsValidatePrivatelyBeforeLinking(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	private := t.TempDir()
	if err := os.Chmod(private, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", private)
	file, _ := setupFixture(t, strings.Replace(cliInventory, "[telegram]", "[signal]", 1))
	account := "+431234567890"
	wrong := "unapproved-recipient.123"
	recipient := "c981fc36-17be-4d64-839d-e3dbf699660d"
	var out bytes.Buffer
	inspector := &setupInspector{}
	c := CLI{Out: &out, Err: &out, Inspector: inspector, Prompt: StreamPrompt{Input: bufio.NewReader(strings.NewReader("\n" + account + "\n\n" + wrong + "\n" + recipient + "\n"))}}
	if err := c.Run(context.Background(), "notification-worker", []string{"configure", "manager"}, Options{Inventory: file}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(file)
	for _, secret := range []string{account, wrong, recipient} {
		if strings.Contains(string(raw), secret) || strings.Contains(out.String(), secret) {
			t.Fatal("private value exposed")
		}
	}
	if len(inspector.calls) != 0 || !strings.Contains(out.String(), "Phone lookup happens once") || strings.Contains(out.String(), "Private notification_worker") {
		t.Fatal("unclear prompt or premature remote work", out.String())
	}
	inv, err := config.ReadInventory(file)
	if err != nil {
		t.Fatal(err)
	}
	p := inv.Servers["manager"].Desired.Notification.Providers["signal"]
	for path, want := range map[string]string{p.AccountInput: account, p.RecipientInput: recipient} {
		value, err := ReadCredentialInput(path)
		if err != nil || string(value) != want {
			t.Fatal("private input mismatch", err)
		}
	}
}

func TestWorkersCheckRejectsInvalidLocalSignalDestinationWithoutDisclosingIt(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "recipient")
	bad := "not-a-signal-recipient"
	if err := os.WriteFile(file, []byte(bad), 0600); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(cliInventory, "providers: [telegram]", "providers: {signal: {account_file: ~/.config/account, recipient_input: "+file+"}}", 1)
	inventory, catalog := setupFixture(t, body)
	var out bytes.Buffer
	c := CLI{Out: &out, Inspector: &setupInspector{}}
	if err := c.RunWorkers(context.Background(), []string{"check", "manager", "--json"}, Options{Inventory: inventory, Catalog: catalog}); err == nil {
		t.Fatal("unsupported recipient passed")
	}
	if strings.Contains(out.String(), bad) || !strings.Contains(out.String(), "Signal recipient") {
		t.Fatal("invalid recipient not safely explained", out.String())
	}
	if err := os.WriteFile(file, []byte("123e4567-e89b-42d3-a456-426614174000"), 0600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := c.RunWorkers(context.Background(), []string{"check", "manager", "--json"}, Options{Inventory: inventory, Catalog: catalog}); err != nil {
		t.Fatal(out.String(), err)
	}
}

type setupFailWriter struct{ writes, failAt int }

func (w *setupFailWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes >= w.failAt {
		return 0, errors.New("display unavailable")
	}
	return len(p), nil
}

func TestWorkersGuideRefusesUnreviewableOrDisabledActions(t *testing.T) {
	body := strings.Replace(cliInventory, "providers: [telegram]", "providers: {telegram: {token_file: ~/.config/token, chat_id_file: ~/.config/chat}}", 1)
	file, catalog := setupFixture(t, body)
	inspector := &setupInspector{}
	c := CLI{Out: &setupFailWriter{failAt: 5}, Inspector: inspector, Prompt: StreamPrompt{Input: bufio.NewReader(strings.NewReader("4\nsend\n"))}}
	if err := c.RunWorkers(context.Background(), []string{"setup", "manager"}, Options{Inventory: file, Catalog: catalog}); err == nil || len(inspector.calls) != 0 {
		t.Fatal("performed action after display failure", err, inspector.calls)
	}
	c = CLI{Inspector: inspector, Prompt: setupPrompt(func(context.Context, string, bool) (string, error) {
		changed := strings.Replace(body, "    backup_worker:", "    backup_worker:\n      enabled: false", 1)
		if err := os.WriteFile(file, []byte(changed), 0600); err != nil {
			t.Fatal(err)
		}
		return "3", nil
	})}
	if err := c.RunWorkers(context.Background(), []string{"setup", "manager"}, Options{Inventory: file, Catalog: catalog}); err == nil || len(inspector.calls) != 0 {
		t.Fatal("guide applied a concurrent disable", err, inspector.calls)
	}
}

func TestWorkersGuideRefusesIndependentPairBeforeAnyChanges(t *testing.T) {
	body := strings.Replace(cliInventory, "sources: [source]", "sources: [source]\n      notifications: {enabled: false}", 1)
	file, catalog := setupFixture(t, body)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	inspector := &setupInspector{}
	var out bytes.Buffer
	c := CLI{Out: &out, Inspector: inspector, Prompt: setupPrompt(func(context.Context, string, bool) (string, error) {
		t.Fatal("unsupported pair entered configuration or selected an action")
		return "", nil
	})}
	err = c.RunWorkers(context.Background(), []string{"setup", "manager"}, Options{Inventory: file, Catalog: catalog})
	if err == nil || !strings.Contains(err.Error(), "independent workers") || len(inspector.calls) != 0 {
		t.Fatal("unsupported guide topology did not fail before effects", err, inspector.calls)
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("guide changed unsupported declaration", err)
	}
}

func runSetupGuideThroughTerminal(t *testing.T, binary, inventory string) string {
	t.Helper()
	payload, err := json.Marshal(map[string]any{"args": []string{binary, "--servers", inventory, "workers", "setup", "manager"}, "answers": "status\ndone\n"})
	if err != nil {
		t.Fatal(err)
	}
	script := `import json,os,pty,subprocess,sys,termios
request=json.load(sys.stdin)
master,slave=pty.openpty()
attrs=termios.tcgetattr(slave)
attrs[3] &= ~termios.ECHO
termios.tcsetattr(slave,termios.TCSANOW,attrs)
p=subprocess.Popen(request['args'],stdin=slave,stdout=subprocess.PIPE,stderr=subprocess.PIPE,start_new_session=True)
os.close(slave)
try:
 os.write(master,request['answers'].encode())
 out,err=p.communicate(timeout=60)
 sys.stdout.buffer.write(out)
 sys.stderr.buffer.write(err)
 sys.exit(p.returncode)
finally:
 if p.poll() is None:
  p.kill()
  p.wait()
 os.close(master)
`
	cmd := exec.Command("python3", "-I", "-c", script)
	cmd.Stdin = bytes.NewReader(payload)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal("actual guided terminal flow", string(out), err)
	}
	return string(out)
}

// Setup diagnostics must still describe everything needed to capture when a
// co-located gateway has reporting disabled. ResolvePlan also supports stopping
// shared activity, which intentionally needs fewer tools than installation.
type missingSandboxInspector struct{ setupInspector }

func (s *missingSandboxInspector) Inspect(ctx context.Context, server config.ServerConfig) (TargetFacts, error) {
	facts, err := s.setupInspector.Inspect(ctx, server)
	if server.Host == "raspberrypi.local" {
		facts.Tools["bwrap"] = false
	}
	return facts, err
}

func TestWorkersCheckRequiresSandboxWithReportingDisabled(t *testing.T) {
	body := strings.Replace(cliInventory, "providers: [telegram] # keep provider comment", "providers: {telegram: {token_file: /private/token, chat_id_file: /private/chat}}", 1)
	body = strings.Replace(body, "sources: [source]", "sources: [source]\n      notifications: {enabled: false}", 1)
	file, catalog := setupFixture(t, body)
	var out bytes.Buffer
	c := CLI{Out: &out, Inspector: &missingSandboxInspector{}}
	err := c.RunWorkers(context.Background(), []string{"check", "manager", "--json"}, Options{Inventory: file, Catalog: catalog})
	if err == nil {
		t.Fatal("setup check accepted an enabled backup worker without its sandbox executable")
	}
	var report SetupReport
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatal(err, out.String())
	}
	for _, check := range report.Checks {
		if check.Server == "manager" && check.Name == "bwrap" && !check.Passed {
			return
		}
	}
	t.Fatal("missing precise sandbox diagnostic", out.String())
}

func TestWorkersRequireUnambiguousHost(t *testing.T) {
	file, _ := setupFixture(t, cliInventory+"  another: {host: other.test, monitor_worker: {}}\n")
	for _, op := range []string{"setup", "configure", "check", "status"} {
		var out bytes.Buffer
		inspector := &setupInspector{}
		c := CLI{Out: &out, Inspector: inspector, Prompt: setupPrompt(func(context.Context, string, bool) (string, error) {
			t.Fatal("prompted before selecting a host")
			return "", nil
		})}
		err := c.RunWorkers(context.Background(), []string{op, "--json"}, Options{Inventory: file})
		if err == nil || !strings.Contains(err.Error(), "another, manager") || !json.Valid(out.Bytes()) || len(inspector.calls) > 0 {
			t.Fatal(op, err, out.String(), inspector.calls)
		}
		if err := c.RunWorkers(context.Background(), []string{op, "another", "--dry-run"}, Options{Inventory: file}); err != nil {
			t.Fatal("explicit choice rejected", err)
		}
	}
	if _, _, err := webDeclaration(file, "", testFacts()); err == nil {
		t.Fatal("ambiguous web host selected")
	}
}

func TestWorkersSetupUsesDefaultsAndHiddenInputs(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	private := t.TempDir()
	if err := os.Chmod(private, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", private)
	body := strings.ReplaceAll(strings.Replace(cliInventory, "[telegram]", "[signal]", 1), "    user: deploy\n", "")
	file, _ := setupFixture(t, strings.Replace(body, "    backup_worker:", "    monitor_worker: {}\n    backup_worker:", 1))
	var out bytes.Buffer
	inspector := &setupInspector{}
	account := "+431234567890"
	c := CLI{Out: &out, Err: &out, Inspector: inspector}
	opts := Options{Inventory: file}
	if err := c.RunWorkers(context.Background(), []string{"setup", "--dry-run"}, opts); err != nil {
		t.Fatal(err)
	}
	if strings.Count(out.String(), "Signal account") != 1 || strings.Contains(out.String(), "_file") || !strings.Contains(out.String(), "deploy@raspberrypi.local") || !strings.Contains(out.String(), "this worker, source") || !strings.Contains(out.String(), file) {
		t.Fatal("preview not specific to this inventory", out.String())
	}
	out.Reset()
	answers := []string{"", account, "", "done"}
	c.Prompt = setupPrompt(func(_ context.Context, label string, secret bool) (string, error) {
		if len(answers) == 0 || secret != (len(answers) == 3 || len(answers) == 2) || len(answers) == 2 && !strings.Contains(label, "[self]") || strings.Contains(label, "retain") {
			t.Fatal("unexpected prompt", label, secret)
		}
		answer := answers[0]
		answers = answers[1:]
		return answer, nil
	})
	if err := c.RunWorkers(context.Background(), []string{"setup"}, opts); err != nil {
		t.Fatal(err, out.String())
	}
	inv, err := config.ReadInventory(file)
	if err != nil {
		t.Fatal(err)
	}
	d := inv.Servers["manager"].Desired
	p := d.Notification.Providers["signal"]
	for path, want := range map[string]string{p.AccountInput: account, p.RecipientInput: "self"} {
		data, err := ReadCredentialInput(path)
		if err != nil || string(data) != want {
			t.Fatal("wrong private input", err)
		}
	}
	raw, err := os.ReadFile(file)
	if err != nil || len(answers) != 0 || d.Backup.Retention != nil || len(d.MissingInputs()) != 0 || strings.Contains(out.String(), account) || strings.Contains(string(raw), account) || len(inspector.calls) != 0 {
		t.Fatal("unexpected setup state", err)
	}
	out.Reset()
	answers = []string{"done"}
	if err := c.RunWorkers(context.Background(), []string{"setup"}, opts); err != nil || strings.Contains(out.String(), "Step 1 of") || !strings.Contains(out.String(), "Check worker") {
		t.Fatal("setup repeated configuration", err, out.String())
	}
}

func TestWorkersGuidedSetupAcceptsFileInputs(t *testing.T) {
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	file, _ := setupFixture(t, cliInventory)
	answers := "\nfile\n~/.config/private/chat\nfile\nlocal:token\ndone\n"
	c := CLI{Prompt: StreamPrompt{Input: bufio.NewReader(strings.NewReader(answers))}}
	if err := c.RunWorkers(context.Background(), []string{"setup"}, Options{Inventory: file}); err != nil {
		t.Fatal(err)
	}
	inv, err := config.ReadInventory(file)
	if err != nil {
		t.Fatal(err)
	}
	p := inv.Servers["manager"].Desired.Notification.Providers["telegram"]
	if p.ChatIDFile != "~/.config/private/chat" || p.TokenInput != filepath.Join(filepath.Dir(file), "token") {
		t.Fatal("existing credential file choices lost")
	}
}

func TestWorkersSetupSummarizesChecks(t *testing.T) {
	file, catalog := setupFixture(t, backupOnlyInventory)
	for _, broken := range []bool{false, true} {
		var out bytes.Buffer
		c := CLI{Inspector: &setupInspector{broken: broken}, Out: &out, Prompt: StreamPrompt{Input: bufio.NewReader(strings.NewReader("\ndone\n"))}}
		err := c.RunWorkers(context.Background(), []string{"setup"}, Options{Inventory: file, Catalog: catalog})
		if (err != nil) != broken || strings.Contains(out.String(), "[OK]") || strings.Contains(out.String(), "[FIX]") != broken || strings.Contains(out.String(), "prerequisite checks passed") == broken {
			t.Fatal("unexpected prerequisite summary", err, out.String())
		}
	}
}
