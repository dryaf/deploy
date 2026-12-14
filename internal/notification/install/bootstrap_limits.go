package install

import (
	"context"
	"fmt"

	"github.com/dryaf/deploy/internal/notification/protocol"
	"github.com/dryaf/deploy/internal/notification/provider"
	"github.com/dryaf/deploy/internal/notification/worker"
	"github.com/dryaf/deploy/internal/safefs"
)

func validateManagedBootstrapLimits(m ManagedManifest, before, after Runtime) error {
	return validateManagedBootstrapPolicy(m, before, after, "bootstrap-limits")
}

// EnrolledPolicy identifies an existing installer operation in a durable journal.
type EnrolledPolicy string

const (
	EnrolledLimits          EnrolledPolicy = "enrolled-limits"
	EnrolledFreshness       EnrolledPolicy = "enrolled-freshness"
	EnrolledRoutes          EnrolledPolicy = "enrolled-routes"
	EnrolledProducerPolicy  EnrolledPolicy = "enrolled-producer"
	EnrolledProviders       EnrolledPolicy = "enrolled-providers"
	EnrolledCommands        EnrolledPolicy = "enrolled-commands"
	EnrolledCommandPolicy   EnrolledPolicy = "enrolled-command-policy"
	EnrolledCommandActivity EnrolledPolicy = "enrolled-command-activity"
)

// Validation, read-only preflight and locked migration must agree on the
// policy even when resuming an operation started by an earlier executable.
var enrolledPolicies = map[EnrolledPolicy]struct {
	validate  func(ManagedManifest, Runtime, Runtime) error
	preflight func(context.Context, string, protocol.Identity, worker.Config, worker.Config) error
	migrate   func(context.Context, string, protocol.Identity, worker.Config, worker.Config, string) (worker.EnrolledLimitsReceipt, error)
}{
	EnrolledLimits:          {ValidateManagedEnrolledLimits, worker.PreflightEnrolledLimits, worker.MigrateEnrolledLimits},
	EnrolledFreshness:       {ValidateManagedEnrolledFreshness, worker.PreflightEnrolledFreshness, worker.MigrateEnrolledFreshness},
	EnrolledRoutes:          {ValidateManagedEnrolledRoutes, worker.PreflightEnrolledRoutes, worker.MigrateEnrolledRoutes},
	EnrolledProducerPolicy:  {ValidateManagedEnrolledProducerPolicy, worker.PreflightEnrolledProducerPolicy, worker.MigrateEnrolledProducerPolicy},
	EnrolledProviders:       {ValidateManagedEnrolledProviders, worker.PreflightEnrolledProviders, worker.MigrateEnrolledProviders},
	EnrolledCommands:        {ValidateManagedEnrolledCommands, worker.PreflightEnrolledCommands, worker.MigrateEnrolledCommands},
	EnrolledCommandPolicy:   {ValidateManagedEnrolledCommandPolicy, worker.PreflightEnrolledCommandPolicy, worker.MigrateEnrolledCommandPolicy},
	EnrolledCommandActivity: {ValidateManagedEnrolledCommandActivity, worker.PreflightEnrolledCommandActivity, worker.MigrateEnrolledCommandActivity},
}

func enrolledPolicyOperation(operation string) bool {
	_, ok := enrolledPolicies[EnrolledPolicy(operation)]
	return ok
}

func (p EnrolledPolicy) Validate(m ManagedManifest, before, after Runtime) error {
	policy, ok := enrolledPolicies[p]
	if !ok {
		return fmt.Errorf("unknown enrolled policy %q", p)
	}
	return policy.validate(m, before, after)
}

func (p EnrolledPolicy) Preflight(ctx context.Context, state string, id protocol.Identity, before, after worker.Config) error {
	policy, ok := enrolledPolicies[p]
	if !ok {
		return fmt.Errorf("unknown enrolled policy %q", p)
	}
	return policy.preflight(ctx, state, id, before, after)
}

func (p EnrolledPolicy) Migrate(ctx context.Context, spec ManagedSpec, expected string) (ManagedManifest, error) {
	if !enrolledPolicyOperation(string(p)) {
		return ManagedManifest{}, fmt.Errorf("unknown enrolled policy %q", p)
	}
	return newManagedInstaller().migrateBootstrapPolicy(ctx, spec, expected, string(p))
}

func isManagedPolicyOperation(operation string) bool {
	return enrolledPolicyOperation(operation) || operation == "bootstrap-limits" || operation == "bootstrap-routes" || operation == "bootstrap-providers"
}

func validateManagedBootstrapPolicy(m ManagedManifest, before, after Runtime, operation string) error {
	if policy, ok := enrolledPolicies[EnrolledPolicy(operation)]; ok {
		return policy.validate(m, before, after)
	}
	if !isManagedPolicyOperation(operation) {
		return fmt.Errorf("unsupported bootstrap policy operation")
	}
	if m.LEDOutput != nil && !safefs.ValidID(m.LEDOutput.Operation, "n") {
		return fmt.Errorf("bootstrap policy require an exact completed LED output disposition")
	}
	if m.Mode != "verification" || m.DeliveryOwnerHash != "" || m.RecoveryCommitHash != "" || m.Commands != nil || !before.Bootstrap || !after.Bootstrap {
		return fmt.Errorf("bootstrap policy migration requires an unbound verification gateway")
	}
	if operation == "bootstrap-providers" {
		if m.SignalVerification != nil || m.SignalProfiles != nil || m.CommandHistoryHash != "" {
			return fmt.Errorf("provider migration excludes retained account or command ownership")
		}
		for _, runtime := range []Runtime{before, after} {
			for _, profile := range runtime.Providers {
				if profile.Kind == "signal" {
					if m.FreshSignal == nil {
						return fmt.Errorf("retained Signal profile requires its owned native service")
					}
					continue
				}
				if err := provider.CheckTelegramProfile(profile); err != nil {
					return err
				}
			}
		}
		return ValidateBootstrapProvidersChange(before, after)
	}
	validate := worker.ValidateBootstrapLimitsChange
	if operation == "bootstrap-routes" {
		validate = worker.ValidateBootstrapRoutesChange
	}
	if err := validate(before.Worker, after.Worker); err != nil {
		return err
	}
	want := before
	want.Worker = after.Worker
	if protocol.Hash(want) != protocol.Hash(after) {
		return fmt.Errorf("apply provider, LED and runtime changes separately from bootstrap policy")
	}
	return nil
}

func preflightManagedPolicy(ctx context.Context, m ManagedManifest, before, after Runtime, operation string) error {
	if err := validateManagedBootstrapPolicy(m, before, after, operation); err != nil {
		return err
	}
	preflight := worker.PreflightBootstrapLimits
	if policy, ok := enrolledPolicies[EnrolledPolicy(operation)]; ok {
		preflight = policy.preflight
	} else if operation == "bootstrap-routes" || operation == "bootstrap-providers" {
		preflight = worker.PreflightBootstrapRoutes
	}
	return preflight(ctx, m.Paths.State, m.Identity, before.Worker, after.Worker)
}

func migrateManagedPolicy(ctx context.Context, m ManagedManifest, before, after worker.Config, operation, id string) error {
	if policy, ok := enrolledPolicies[EnrolledPolicy(operation)]; ok {
		_, err := policy.migrate(ctx, m.Paths.State, m.Identity, before, after, id)
		return err
	}
	switch operation {
	case "bootstrap-providers":
		// Rotating a token alone keeps the audience. Recheck the stopped database
		// without creating a new route generation.
		if protocol.Hash(before) == protocol.Hash(after) {
			return worker.PreflightBootstrapRoutes(ctx, m.Paths.State, m.Identity, before, after)
		}
		fallthrough
	case "bootstrap-routes":
		_, err := worker.MigrateBootstrapRoutes(ctx, m.Paths.State, m.Identity, before, after, id)
		return err
	case "bootstrap-limits":
		_, err := worker.MigrateBootstrapLimits(ctx, m.Paths.State, m.Identity, before, after, id)
		return err
	default:
		return fmt.Errorf("unsupported bootstrap policy operation")
	}
}

func (i managedInstaller) requireBootstrapLimitsCapability(ctx context.Context, d *safefs.Directory, m ManagedManifest, required bool) error {
	present, err := worker.BootstrapLimitsRequired(m.Paths.State)
	if err != nil {
		return err
	}
	if required || present {
		return i.probeBootstrapLimits(ctx, d, m)
	}
	return nil
}
func managedBootstrapLimitsPair(d *safefs.Directory, j managedJournal, after Runtime) (Runtime, error) {
	if j.Intent.Before == nil {
		return Runtime{}, fmt.Errorf("bootstrap policy migration lacks prior authority")
	}
	before, err := managedRuntime(d, *j.Intent.Before)
	if err != nil {
		return before, err
	}
	return before, validateManagedBootstrapPolicy(*j.Intent.Before, before, after, j.Intent.Operation)
}

func (i managedInstaller) probeBootstrapLimits(ctx context.Context, d *safefs.Directory, m ManagedManifest) error {
	// All future executables opening a migrated store need this capability,
	// including retained recovery helpers and later compatible artifact updates.
	return capabilityProbe("__managed-bootstrap-limits-probe", i.bootstrapLimitsProbe).checkPair(ctx, d, m)
}

// MigrateBootstrapLimits preserves the original reservation and account owners;
// it stops verification, migrates the durable policy, and restarts verification.
func MigrateBootstrapLimits(ctx context.Context, spec ManagedSpec, expected string) (ManagedManifest, error) {
	return newManagedInstaller().migrateBootstrapLimits(ctx, spec, expected)
}
func (i managedInstaller) migrateBootstrapLimits(ctx context.Context, spec ManagedSpec, expected string) (ManagedManifest, error) {
	return i.migrateBootstrapPolicy(ctx, spec, expected, "bootstrap-limits")
}
func MigrateBootstrapRoutes(ctx context.Context, spec ManagedSpec, expected string) (ManagedManifest, error) {
	return newManagedInstaller().migrateBootstrapPolicy(ctx, spec, expected, "bootstrap-routes")
}
func (i managedInstaller) migrateBootstrapPolicy(ctx context.Context, spec ManagedSpec, expected, operation string) (ManagedManifest, error) {
	if !isManagedPolicyOperation(operation) {
		return ManagedManifest{}, fmt.Errorf("unsupported bootstrap policy operation")
	}

	if !safefs.DigestPattern.MatchString(expected) {
		return ManagedManifest{}, fmt.Errorf("exact prior installation receipt required")
	}
	if err := spec.validate(); err != nil {
		return ManagedManifest{}, err
	}
	d, err := privateManagedDir(spec.Root, true)
	if err != nil {
		return ManagedManifest{}, err
	}
	lock, err := d.Lock("operation.lock", false, false)
	if err != nil {
		d.Close()
		return ManagedManifest{}, err
	}
	j, err := readManagedJournal(d)
	lock.Close()
	d.Close()
	if err != nil {
		return ManagedManifest{}, err
	}
	if j.Intent.Operation == operation && j.Intent.Before != nil && protocol.Hash(*j.Intent.Before) == expected {
		return i.ensureVerification(ctx, spec)
	}
	return i.prepareExpected(ctx, operation, spec, expected)
}
