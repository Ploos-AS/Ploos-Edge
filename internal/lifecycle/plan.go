package lifecycle

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/Ploos-AS/Ploos-Edge/internal/registry"
	"golang.org/x/mod/semver"
)

type Request struct {
	Operation Operation
	ModuleID  string
	Version   string
}

type Snapshot struct {
	Version  string `json:"version,omitempty"`
	Desired  State  `json:"desiredState"`
	Observed State  `json:"observedState"`
}

type DataImpact struct {
	Policy string          `json:"policy"`
	Before []DataReference `json:"before"`
	After  []DataReference `json:"after"`
}

type Backup struct {
	Required        bool            `json:"required"`
	Strategy        string          `json:"strategy,omitempty"`
	RestoreDocument string          `json:"restoreDocument,omitempty"`
	Data            []DataReference `json:"data,omitempty"`
}

type Plan struct {
	SchemaVersion   string     `json:"schemaVersion"`
	ID              string     `json:"planId"`
	Operation       Operation  `json:"operation"`
	ModuleID        string     `json:"moduleId"`
	Revision        uint64     `json:"inventoryRevision"`
	InventorySHA256 string     `json:"inventorySha256"`
	SiteSHA256      string     `json:"siteSha256"`
	Architecture    string     `json:"architecture"`
	PlatformVersion string     `json:"platformVersion"`
	NoOp            bool       `json:"noOp"`
	Before          Snapshot   `json:"before"`
	After           Snapshot   `json:"after"`
	Artifact        *Artifact  `json:"targetArtifact,omitempty"`
	Verify          []Artifact `json:"verifyArtifacts"`
	Approvals       []string   `json:"approvals"`
	Steps           []string   `json:"steps"`
	Bindings        Bindings   `json:"bindings"`
	Data            DataImpact `json:"persistentData"`
	Backup          Backup     `json:"backup"`
	Blockers        []string   `json:"blockers"`
}

// BuildPlan never writes inventory or changes runtime state. An unavailable
// verifier leaves a reviewable draft with blockers.
func BuildPlan(ctx context.Context, catalog *registry.Registry, state Inventory, site Site, request Request, verifier ArtifactVerifier) (Plan, error) {
	if err := state.Validate(); err != nil {
		return Plan{}, err
	}
	if err := state.CheckReady(); err != nil {
		return Plan{}, err
	}
	target, err := site.target()
	if err != nil {
		return Plan{}, err
	}
	if !validID(request.ModuleID) || !request.Operation.Valid() ||
		(request.Version != "" && (!validVersion(request.Version) || (request.Operation != Install && request.Operation != Upgrade))) {
		return Plan{}, fmt.Errorf("invalid lifecycle request; only install and upgrade accept a version")
	}
	before, exists := state.Modules[request.ModuleID]
	p, err := initialPlan(state, request, site, before, exists)
	if err != nil {
		return Plan{}, err
	}
	if p.NoOp && !exists {
		return seal(p)
	}

	installed, err := installedBundles(catalog, state)
	if err != nil {
		return Plan{}, err
	}
	if p.NoOp {
		return seal(p)
	}
	current := installed[request.ModuleID]
	if request.Operation == Disable || request.Operation == Remove {
		if err := checkDependents(installed, state, request); err != nil {
			return Plan{}, err
		}
		pin := artifact(current.entry)
		p.Artifact = &pin
		p.Verify = []Artifact{*p.Artifact}
	} else {
		if err := prepareActivation(&p, catalog, state, installed, site, target, request); err != nil {
			return Plan{}, err
		}
	}

	if (p.Operation == Upgrade || p.Operation == Remove) && len(before.Data) != 0 {
		p.Backup = Backup{Required: true, Strategy: current.Backup.Strategy, RestoreDocument: current.Backup.RestoreDocument, Data: p.Data.Before}
		p.Approvals = append(p.Approvals, "confirm-backup")
	}
	p.Steps = operationSteps(p)
	for _, a := range p.Verify {
		if verifier == nil {
			p.Blockers = append(p.Blockers, fmt.Sprintf("artifact verification unavailable for %s@%s", a.ModuleID, a.Version))
		} else if err := verifier.VerifyArtifact(ctx, a); err != nil {
			p.Blockers = append(p.Blockers, fmt.Sprintf("artifact verification failed for %s@%s", a.ModuleID, a.Version))
		}
	}
	return seal(p)
}

func initialPlan(state Inventory, r Request, site Site, before Module, exists bool) (Plan, error) {
	fingerprint, err := checksum(state)
	if err != nil {
		return Plan{}, err
	}
	siteFingerprint, err := checksum(site)
	if err != nil {
		return Plan{}, err
	}
	p := Plan{
		SchemaVersion: SchemaVersion, Operation: r.Operation, ModuleID: r.ModuleID, Revision: state.Revision,
		InventorySHA256: fingerprint, SiteSHA256: siteFingerprint, Architecture: site.Architecture, PlatformVersion: site.PlatformVersion,
		Before: Snapshot{Desired: Available, Observed: Available}, Verify: []Artifact{},
		Approvals: []string{}, Steps: []string{}, Blockers: []string{},
		Bindings: Bindings{Configuration: map[string]string{}, Secrets: map[string]string{}},
		Data:     DataImpact{Policy: "preserve", Before: []DataReference{}, After: []DataReference{}},
	}
	if exists {
		p.Before = Snapshot{before.Version, before.Desired, before.Observed}
		p.Data.Before = append(p.Data.Before, before.Data...)
		slices.SortFunc(p.Data.Before, compareData)
		p.Data.After = slices.Clone(p.Data.Before)
		maps.Copy(p.Bindings.Configuration, before.Configuration)
		maps.Copy(p.Bindings.Secrets, before.Secrets)
	}
	p.After = p.Before
	switch r.Operation {
	case Install:
		if exists {
			if r.Version != "" && r.Version != before.Version {
				return Plan{}, fmt.Errorf("%s is installed; use upgrade for a different version", r.ModuleID)
			}
			p.NoOp = true
		} else {
			if len(state.RetainedData[r.ModuleID]) != 0 {
				return Plan{}, fmt.Errorf("%s has retained data; reconcile it before reinstalling", r.ModuleID)
			}
			p.After.Desired, p.After.Observed = Installed, Installed
		}
	case Enable, Disable:
		if !exists {
			return Plan{}, fmt.Errorf("%s is not installed", r.ModuleID)
		}
		next := Disabled
		if r.Operation == Enable {
			next = Enabled
		}
		p.NoOp = before.Desired == next && before.Observed == next
		p.After.Desired, p.After.Observed = next, next
	case Upgrade:
		if !exists || r.Version == "" {
			return Plan{}, fmt.Errorf("upgrade requires an installed module and an explicit target version")
		}
		p.NoOp = r.Version == before.Version
		if !p.NoOp && (semver.Compare("v"+r.Version, "v"+before.Version) <= 0 || before.Desired != before.Observed) {
			return Plan{}, fmt.Errorf("upgrade requires a newer version and matching desired and observed states")
		}
		p.After.Version = r.Version
	case Remove:
		p.NoOp = !exists
		if exists && (before.Desired == Enabled || (before.Observed != Installed && before.Observed != Disabled)) {
			return Plan{}, fmt.Errorf("disable %s and confirm it is inactive before removal", r.ModuleID)
		}
		p.After = Snapshot{Desired: Available, Observed: Available}
	}
	if !p.NoOp {
		p.Approvals = append(p.Approvals, "approve-"+string(r.Operation))
	}
	return p, nil
}

func operationSteps(p Plan) []string {
	steps := []string{"verify-artifacts", "confirm-operation-approval"}
	if p.Backup.Required {
		steps = append(steps, "verify-backup")
	}
	switch p.Operation {
	case Install:
		steps = append(steps, "stage-verified-bundle")
	case Enable:
		steps = append(steps, "start-module-and-publish-routes")
	case Disable:
		steps = append(steps, "withdraw-routes-and-stop-module")
	case Upgrade:
		steps = append(steps, "replace-bundle-preserving-data")
	case Remove:
		steps = append(steps, "retain-persistent-data", "remove-inactive-bundle")
	}
	return append(steps, "observe-runtime", "record-inventory")
}

func checksum(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func seal(plan Plan) (Plan, error) {
	plan.ID = ""
	id, err := checksum(plan)
	plan.ID = id
	return plan, err
}

func compareData(a, b DataReference) int { return strings.Compare(a.ID, b.ID) }

// CheckFingerprint checks that the serialized plan still matches its plan ID.
func (p Plan) CheckFingerprint() error {
	sealed, err := seal(p)
	if err != nil || sealed.ID != p.ID {
		return fmt.Errorf("plan fingerprint mismatch")
	}
	return nil
}
