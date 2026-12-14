package backup

import (
	"flag"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWorkerOperationForwarding(t *testing.T) {
	op := workerOperation{name: "verify"}
	flags := flag.NewFlagSet(op.name, flag.ContinueOnError)
	if err := op.parse(flags, []string{"--local=false", "--full=false", "--archive=/data/a b", "--backup=b1", "manager"}); err != nil {
		t.Fatal(err)
	}
	want := []string{"verify", "--local", "--archive=/data/a b", "--backup=b1", "--full=false"}
	got := workerRemoteArgs(op.name, flags)
	if flags.Arg(0) != "manager" || !slices.Equal(got, want) {
		t.Fatalf("forwarded %q", got)
	}
	local := workerOperation{name: got[0]}
	if err := local.parse(flag.NewFlagSet(local.name, flag.ContinueOnError), got[1:]); err != nil {
		t.Fatal(err)
	}
	op.local = true
	if local != op {
		t.Fatalf("forwarded options changed: %+v", local)
	}
}

func TestWorkerOperationValidation(t *testing.T) {
	for _, test := range []struct{ args, problem string }{
		{"status --local manager", "excludes a worker"},
		{"logs --local --config=ignored", "--config does not apply"},
		{"__health --local --json", "--json does not apply"},
		{"pin --local --latest", "--latest does not apply"},
		{"verify --local", "requires --backup"},
		{"retire --source=host manager", "--reason"},
		{"prune --list --apply manager", "requires --list"},
		{"prune --apply --source=host manager", "--instance"},
		{"pause --local --until=invalid", "future --until"},
		{"resume", "select a worker"},
	} {
		args := strings.Fields(test.args)
		op := workerOperation{name: args[0]}
		err := op.parse(flag.NewFlagSet(op.name, flag.ContinueOnError), args[1:])
		if err == nil || !strings.Contains(err.Error(), test.problem) {
			t.Errorf("%s returned %v", test.args, err)
		}
	}
	op := workerOperation{name: "pause"}
	until := time.Now().In(time.FixedZone("operator", 3*3600)).Add(time.Hour).Format(time.RFC3339)
	if err := op.parse(flag.NewFlagSet(op.name, flag.ContinueOnError), []string{"--local", "--until=" + until}); err != nil || op.expires.Format(time.RFC3339) != until {
		t.Fatal(op.expires, err)
	}
}
