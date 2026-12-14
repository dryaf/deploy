package worker

import (
	"testing"

	"github.com/dryaf/deploy/internal/notification/protocol"
)

func TestStoreAdmissionRejectsMixedAuthority(t *testing.T) {
	id := protocol.Identity{Worker: "gateway", Recovery: "original"}
	b := &GatewayBootstrap{Identity: id}
	for _, a := range []storeAdmission{
		{create: true, expected: id},
		{bootstrap: b},
		{expected: id, enrollment: &bootstrapEnrollment{}},
		{expected: id, bootstrap: b, limits: &bootstrapLimits{}, enrollment: &bootstrapEnrollment{}},
		{expected: id, bootstrap: b, enrolledPolicy: &enrolledLimits{}},
		{expected: id, recoveryCommit: "retained", enrolledPolicy: &enrolledLimits{}},
		{expected: id, create: true, bootstrap: b, limits: &bootstrapLimits{}},
	} {
		if a.validate() == nil {
			t.Fatal("incompatible admission accepted")
		}
	}
}
