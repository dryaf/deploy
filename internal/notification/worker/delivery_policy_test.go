package worker

import (
	"context"
	"fmt"
	"testing"

	"github.com/dryaf/deploy/internal/notification/protocol"
)

func TestEnrolledReceiptVersionCompatibility(t *testing.T) {
	for v := -1; v <= 42; v++ {
		base, pinned := enrolledReceiptVersion(v)
		expected, led := 0, false
		switch v {
		case 1, 2, 3, 4, 5, 11, 12, 13, 21, 23, 24, 25, 31, 32, 33, 34, 35:
			expected = v
		case 6, 7, 8, 9, 10, 16, 17, 18, 26, 28, 29, 30, 36, 37, 38, 39, 40:
			expected, led = v-5, true
		}
		if expected != base || led != pinned {
			t.Errorf("version %d decoded as %d, LED pin %v", v, base, pinned)
		}
	}
}

func TestDeliveryPolicyRejectsUnrelatedVersions(t *testing.T) {
	for _, p := range []DeliveryPolicy{0, 1, 11, 22, 26, 27, 36, 40, 41} {
		if p.Validate(Config{}, Config{}) == nil {
			t.Fatalf("invalid policy %d accepted", p)
		}
		if _, err := p.Migrate(context.Background(), "", protocol.Identity{}, Config{}, Config{}, "", ""); err == nil || err.Error() != "unknown delivery policy "+fmt.Sprint(p) {
			t.Fatalf("policy %d did not fail before storage access, %v", p, err)
		}
	}
}
