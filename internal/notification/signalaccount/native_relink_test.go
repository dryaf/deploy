package signalaccount

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dryaf/deploy/internal/safefs"
)

func relinkCLIFixture(t *testing.T) NativeCLI {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "main.go")
	source := `package main
import("os";"path/filepath";"syscall")
func main(){if syscall.Flock(3,syscall.LOCK_EX|syscall.LOCK_NB)!=nil{os.Exit(8)};if len(os.Args)!=11||os.Args[1]!="--config"||os.Args[3]!="-a"||os.Args[5]!="relink"||os.Args[8]!="--operation"{os.Exit(9)};if _,e:=os.Stat(filepath.Join(os.Getenv("HOME"),"native-fail"));e==nil{os.Exit(1)}}`
	// The argv grammar includes executable plus ten arguments.
	source = strings.ReplaceAll(source, "len(os.Args)!=11", "len(os.Args)!=10")
	if err := os.WriteFile(file, []byte(source), 0600); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "native")
	cmd := exec.Command("go", "build", "-o", binary, file)
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(string(raw), err)
	}
	os.Chmod(binary, 0700)
	raw, _ := os.ReadFile(binary)
	return NativeCLI{Path: binary, SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), Version: NativeVersion}
}

type nativeRelinkServiceFixture struct {
	binding         string
	active          bool
	stop, start     int
	onStop, onStart func() error
}

func (s *nativeRelinkServiceFixture) Inspect(context.Context) (ServiceState, error) {
	return ServiceState{Binding: s.binding, Active: s.active}, nil
}
func (s *nativeRelinkServiceFixture) Stop(context.Context) error {
	s.stop++
	if s.onStop != nil {
		if err := s.onStop(); err != nil {
			return err
		}
	}
	s.active = false
	return nil
}
func (s *nativeRelinkServiceFixture) Start(context.Context) error {
	s.start++
	if s.onStart != nil {
		if err := s.onStart(); err != nil {
			return err
		}
	}
	s.active = true
	return nil
}

func TestNativeRelinkKeepsOwnershipAndFencesUnknownOperation(t *testing.T) {
	ctx := context.Background()
	native := relinkCLIFixture(t)
	path, id, l, _ := fixture(t)
	l.native = &native
	linked, err := l.link(ctx, path, "deploy", id, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	b := NativeServiceBinding{Version: 1, ServiceRoot: filepath.Join(t.TempDir(), "service"), ServiceHash: strings.Repeat("b", 64), Account: "11111111-1111-4111-8111-111111111111", LinkOperation: id, LinkHash: linked.RecordHash, CLISHA256: native.SHA256, CLIVersion: NativeVersion}
	if err = BindNativeService(path, b); err != nil {
		t.Fatal(err)
	}
	live, err := OpenNativeRuntime(path, b, func() error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer live.Close()
	svc := &nativeRelinkServiceFixture{binding: b.ServiceHash, active: true, onStop: func() error { live.Close(); return nil }, onStart: func() error {
		r, e := OpenNativeRuntime(path, b, func() error { return nil })
		if e == nil {
			r.Close()
		}
		return e
	}}
	op, _ := safefs.NewID("n")
	request := NativeRelinkRequest{Operation: op, Reason: "reviewed devices"}
	if _, err = RelinkNative(ctx, path, b, native, request, svc, io.Discard); err == nil || svc.stop != 0 {
		t.Fatal("relink lacked review", err)
	}
	request.ReviewedDevices = true
	if err = os.WriteFile(filepath.Join(path, "native-fail"), []byte("lost reply"), 0600); err != nil {
		t.Fatal(err)
	}
	status, err := RelinkNative(ctx, path, b, native, request, svc, io.Discard)
	if err == nil || status.Phase != "started" || svc.active {
		t.Fatal("unknown link was admitted", status, err)
	}
	if r, e := OpenNativeRuntime(path, b, func() error { return nil }); e == nil {
		r.Close()
		t.Fatal("uncertain relink allowed runtime")
	}
	if err = os.Remove(filepath.Join(path, "native-fail")); err != nil {
		t.Fatal(err)
	}
	status, err = RelinkNative(ctx, path, b, native, request, svc, io.Discard)
	if err != nil || status.Phase != "complete" || !svc.active {
		t.Fatal("same operation did not resume", status, err)
	}
	if err = InspectNativeService(path, b); err != nil {
		t.Fatal("original account/service identity changed", err)
	}
	if _, err = RelinkNative(ctx, path, b, native, request, svc, io.Discard); err != nil {
		t.Fatal("completed retry changed ownership", err)
	}
}

func TestInitialNativeRepairResolvesOnlyTheOriginalUncertainLink(t *testing.T) {
	ctx := context.Background()
	native := relinkCLIFixture(t)
	path, id, l, _ := fixture(t)
	l.native = &native
	l.run = func(context.Context, *Lease, string, io.Writer) error { return fmt.Errorf("uncertain initial link") }
	if _, err := l.link(ctx, path, "deploy", id, io.Discard); err == nil {
		t.Fatal("fixture did not become uncertain")
	}
	op, _ := safefs.NewID("n")
	request := NativeRelinkRequest{Operation: op, ReviewedDevices: true, Reason: "reviewed unconfirmed initial device"}
	repaired, err := RepairInitialNativeLink(ctx, path, "+43123456789", strings.Repeat("a", 64), id, native, request, io.Discard)
	if err != nil || repaired.Phase != "complete" {
		t.Fatal(repaired, err)
	}
	status, err := Inspect(path)
	if err != nil || status.Operation != id || status.State != "reviewed" {
		t.Fatal("initial operation was replaced", status, err)
	}
	lease, err := AcquireRuntime(path)
	if err != nil {
		t.Fatal(err)
	}
	lease.Close()
	request.Reason = "changed pins"
	if _, err = RepairInitialNativeLink(ctx, path, "+43123456789", strings.Repeat("a", 64), id, native, request, io.Discard); err == nil {
		t.Fatal("changed repair was accepted")
	}
}
