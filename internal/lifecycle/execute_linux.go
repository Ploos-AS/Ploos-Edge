package lifecycle

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// execute exercises the adapter transaction for tests. There is intentionally
// no production entry point or adapter wired to this function.
func execute(ctx context.Context, store Store, plan Plan, approvals map[string]bool, adapter DeploymentAdapter, now func() time.Time) error {
	sealed, err := seal(plan)
	if err != nil || sealed.ID != plan.ID {
		return fmt.Errorf("plan fingerprint mismatch")
	}
	if plan.NoOp {
		return nil
	}
	if len(plan.Blockers) > 0 || adapter == nil || len(plan.Verify) == 0 || plan.Artifact == nil {
		return fmt.Errorf("deployment blocked pending artifact verification")
	}
	for _, approval := range plan.Approvals {
		if !approvals[approval] {
			return fmt.Errorf("missing approval %s", approval)
		}
	}
	for _, artifact := range plan.Verify {
		if err := adapter.VerifyArtifact(ctx, artifact); err != nil {
			return fmt.Errorf("artifact re-verification failed for %s@%s", artifact.ModuleID, artifact.Version)
		}
	}

	started := now().UTC()
	if err := store.update(func(state *Inventory) error {
		if err := state.CheckReady(); err != nil {
			return err
		}
		hash, err := checksum(*state)
		if err != nil {
			return err
		}
		if state.Revision != plan.Revision || hash != plan.InventorySHA256 {
			return fmt.Errorf("inventory changed since planning; generate a new plan")
		}
		state.Pending = &Pending{plan.ID, plan.Operation, plan.ModuleID, "applying", started}
		return nil
	}); err != nil {
		return err
	}

	observed, applyErr := adapter.Apply(ctx, plan)
	complete := now().UTC()
	failed := applyErr != nil || observed != plan.After.Observed
	recordErr := store.update(func(state *Inventory) error {
		if state.Pending == nil || state.Pending.PlanID != plan.ID || state.Pending.Phase != "applying" {
			return fmt.Errorf("operation journal changed; reconcile with Ploos Deploy")
		}
		module, existed := state.Modules[plan.ModuleID]
		if failed {
			state.Pending.Phase = "failed"
			if existed {
				module.Observed = Failed
				if observed == Degraded {
					module.Observed = Degraded
				}
				state.Modules[plan.ModuleID] = module
			}
			return nil
		}
		state.Pending = nil
		if plan.Operation == Remove {
			if len(module.Data) > 0 {
				state.RetainedData[plan.ModuleID] = module.Data
			}
			delete(state.Modules, plan.ModuleID)
			return nil
		}
		if !existed {
			module.ID, module.InstalledAt = plan.ModuleID, started
		}
		module.Version, module.ManifestSHA256 = plan.Artifact.Version, plan.Artifact.ManifestSHA256
		module.Desired, module.Observed = plan.After.Desired, observed
		module.Configuration, module.Secrets, module.Data = plan.Bindings.Configuration, plan.Bindings.Secrets, plan.Data.After
		module.LastSuccessful = SuccessfulOperation{plan.Operation, plan.ID, complete}
		state.Modules[plan.ModuleID] = module
		return nil
	})
	if failed {
		return errors.Join(fmt.Errorf("deployment failed or returned an unexpected observation; reconcile with Ploos Deploy"), recordErr)
	}
	return recordErr
}
