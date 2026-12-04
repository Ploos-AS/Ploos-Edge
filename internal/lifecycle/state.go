// Package lifecycle plans local Ploos Edge module changes and records inventory.
package lifecycle

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

const SchemaVersion = "0.1"

type State string

const (
	Available State = "available"
	Installed State = "installed"
	Enabled   State = "enabled"
	Disabled  State = "disabled"
	Degraded  State = "degraded"
	Failed    State = "failed"
)

type Operation string

const (
	Install Operation = "install"
	Enable  Operation = "enable"
	Disable Operation = "disable"
	Upgrade Operation = "upgrade"
	Remove  Operation = "remove"
)

func (o Operation) Valid() bool {
	return o == Install || o == Enable || o == Disable || o == Upgrade || o == Remove
}

type DataReference struct {
	ID   string `json:"id"`
	Path string `json:"path"`
}

type SuccessfulOperation struct {
	Operation Operation `json:"operation"`
	PlanID    string    `json:"planId"`
	At        time.Time `json:"at"`
}

type Module struct {
	ID             string              `json:"id"`
	Version        string              `json:"installedVersion"`
	ManifestSHA256 string              `json:"manifestSha256"`
	InstalledAt    time.Time           `json:"installedAt"`
	Desired        State               `json:"desiredState"`
	Observed       State               `json:"observedState"`
	Configuration  map[string]string   `json:"configurationReferences"`
	Secrets        map[string]string   `json:"secretReferences"`
	Data           []DataReference     `json:"persistentDataReferences"`
	LastSuccessful SuccessfulOperation `json:"lastSuccessfulOperation"`
}

type Pending struct {
	PlanID    string    `json:"planId"`
	Operation Operation `json:"operation"`
	ModuleID  string    `json:"moduleId"`
	Phase     string    `json:"phase"`
	StartedAt time.Time `json:"startedAt"`
}

type Inventory struct {
	SchemaVersion string                     `json:"schemaVersion"`
	Revision      uint64                     `json:"revision"`
	Modules       map[string]Module          `json:"modules"`
	RetainedData  map[string][]DataReference `json:"retainedData"`
	Pending       *Pending                   `json:"pendingOperation,omitempty"`
}

func empty() Inventory {
	return Inventory{SchemaVersion: SchemaVersion, Modules: map[string]Module{}, RetainedData: map[string][]DataReference{}}
}

var (
	moduleID = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*([.][a-z][a-z0-9]*(-[a-z0-9]+)*)+$`)
	digest   = regexp.MustCompile(`^[a-f0-9]{64}$`)
	setting  = regexp.MustCompile(`^[A-Z][A-Z0-9_]{0,62}$`)
	handle   = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,62}$`)
	dataID   = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	dataPath = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(/[A-Za-z0-9][A-Za-z0-9._-]*)*$`)
)

func validID(s string) bool { return len(s) <= 127 && moduleID.MatchString(s) }

func validVersion(v string) bool {
	core, _, _ := strings.Cut(v, "+")
	core, _, _ = strings.Cut(core, "-")
	return len(v) <= 100 && strings.Count(core, ".") == 2 && semver.IsValid("v"+v)
}

func validDesired(s State) bool { return s == Installed || s == Enabled || s == Disabled }

func checkBindings(bindings map[string]string, kind string) error {
	for _, key := range slices.Sorted(maps.Keys(bindings)) {
		value, ok := strings.CutPrefix(bindings[key], kind+":")
		if !setting.MatchString(key) || !ok || !handle.MatchString(value) {
			return fmt.Errorf("invalid %s reference; use a setting ID and an opaque %s:handle", kind, kind)
		}
	}
	return nil
}

func checkData(id string, refs []DataReference) error {
	prefix := "modules/" + id + "/"
	seen := map[string]bool{}
	for i, ref := range refs {
		path, ok := strings.CutPrefix(ref.Path, prefix)
		if !ok || len(path) > 255 || !dataPath.MatchString(path) ||
			len(ref.ID) > 63 || !dataID.MatchString(ref.ID) || seen[ref.ID] {
			return fmt.Errorf("invalid data reference %d for %s", i, id)
		}
		seen[ref.ID] = true
		for _, prior := range refs[:i] {
			if overlaps(prior.Path, ref.Path) {
				return fmt.Errorf("overlapping data references for %s", id)
			}
		}
	}
	return nil
}

func overlaps(a, b string) bool {
	return a == b || a == "/" || b == "/" || strings.HasPrefix(a, b+"/") || strings.HasPrefix(b, a+"/")
}

// Validate checks inventory structure. An interrupted journal is valid data,
// but blocks further planning and is reported by CheckReady.
func (s Inventory) Validate() error {
	if s.SchemaVersion != SchemaVersion || s.Modules == nil || s.RetainedData == nil {
		return fmt.Errorf("invalid inventory schema version or missing inventory maps")
	}
	for _, id := range slices.Sorted(maps.Keys(s.Modules)) {
		m := s.Modules[id]
		if !validID(id) || m.ID != id {
			return fmt.Errorf("invalid inventory module identity")
		}
		if !validVersion(m.Version) || !digest.MatchString(m.ManifestSHA256) ||
			!validDesired(m.Desired) || (!validDesired(m.Observed) && m.Observed != Degraded && m.Observed != Failed) ||
			m.InstalledAt.IsZero() || m.LastSuccessful.At.IsZero() || m.LastSuccessful.At.Before(m.InstalledAt) ||
			!m.LastSuccessful.Operation.Valid() || m.LastSuccessful.Operation == Remove || !digest.MatchString(m.LastSuccessful.PlanID) {
			return fmt.Errorf("%s: invalid installed version, checksum, state or operation history", id)
		}
		if err := checkBindings(m.Configuration, "config"); err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		if err := checkBindings(m.Secrets, "secret"); err != nil {
			return fmt.Errorf("%s: %w", id, err)
		}
		if err := checkData(id, m.Data); err != nil {
			return err
		}
	}
	for _, id := range slices.Sorted(maps.Keys(s.RetainedData)) {
		data := s.RetainedData[id]
		_, installed := s.Modules[id]
		if !validID(id) || installed || len(data) == 0 {
			return fmt.Errorf("invalid retained data record")
		}
		if err := checkData(id, data); err != nil {
			return err
		}
	}
	if p := s.Pending; p != nil {
		_, installed := s.Modules[p.ModuleID]
		if !validID(p.ModuleID) || !digest.MatchString(p.PlanID) || !p.Operation.Valid() ||
			p.StartedAt.IsZero() || (p.Phase != "applying" && p.Phase != "failed") ||
			installed == (p.Operation == Install) {
			return fmt.Errorf("invalid pending operation")
		}
	}
	return nil
}

func (s Inventory) CheckReady() error {
	if s.Pending != nil {
		return fmt.Errorf("interrupted operation %s for %s (%s, plan %s); reconcile with Ploos Deploy before planning",
			s.Pending.Operation, s.Pending.ModuleID, s.Pending.Phase, s.Pending.PlanID)
	}
	return nil
}
