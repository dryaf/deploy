package install

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/dryaf/deploy/internal/safefs"
)

func TestManagedCapabilityPair(t *testing.T) {
	for _, tc := range []struct{ revision, path string }{
		{"", "recovery-helper"},
		{"older", "releases/older/recovery-helper"},
	} {
		m := ManagedManifest{Revision: "current", BinaryHash: "binary", HelperRevision: tc.revision, HelperHash: "helper"}
		want := [][2]string{{"releases/current/deploy", "binary"}, {tc.path, "helper"}}
		for _, failAt := range []int{0, 1, 2} {
			var got [][2]string
			failure := errors.New("probe rejected")
			probe := capabilityProbe("test", func(_ context.Context, _ *safefs.Directory, name, hash string) error {
				got = append(got, [2]string{name, hash})
				if len(got) == failAt {
					return failure
				}
				return nil
			})
			err := probe.checkPair(context.Background(), nil, m)
			if failAt == 0 && err != nil || failAt != 0 && err != failure {
				t.Fatalf("failure at %d returned %v", failAt, err)
			}
			n := len(want)
			if failAt != 0 {
				n = failAt
			}
			if !slices.Equal(got, want[:n]) {
				t.Fatalf("failure at %d checked %v", failAt, got)
			}
		}
	}
}
