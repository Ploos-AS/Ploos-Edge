// Package registry indexes and resolves local Ploos Edge module manifests.
package registry

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"golang.org/x/mod/semver"
)

const SchemaVersion = "0.1"

// Entry represents one version. Installable indicates eligibility for
// resolution according to the declaration, before artifact and site checks.
type Entry struct {
	ID          string          `json:"id"`
	Version     string          `json:"version"`
	Category    string          `json:"category"`
	Status      string          `json:"status"`
	Installable bool            `json:"installable"`
	SHA256      string          `json:"sha256"`
	Path        string          `json:"path"`
	Manifest    json.RawMessage `json:"manifest"`

	architectures []string
	minimum       string
	dependencies  []dependency
	conflicts     []string
}

type dependency struct {
	ID             string `json:"id"`
	MinimumVersion string `json:"minimumVersion"`
}

// Registry has one entry per module ID and exact version string.
type Registry struct {
	entries []*Entry
	byID    map[string][]*Entry
}

// Export is a versioned, filesystem-location-independent snapshot.
type Export struct {
	SchemaVersion string   `json:"schemaVersion"`
	Modules       []*Entry `json:"modules"`
}

func (r *Registry) Export() Export {
	return Export{SchemaVersion: SchemaVersion, Modules: slices.Clone(r.entries)}
}

// List returns the newest version in the requested category for each ID.
// An empty category means all categories.
func (r *Registry) List(category string) []*Entry {
	entries := make([]*Entry, 0, len(r.byID))
	for _, id := range slices.Sorted(maps.Keys(r.byID)) {
		for _, entry := range r.byID[id] {
			if category == "" || category == entry.Category {
				entries = append(entries, entry)
				break
			}
		}
	}
	return entries
}

// Versions returns newest-first entries for id, including illustrative entries.
func (r *Registry) Versions(id string) ([]*Entry, error) {
	versions := r.byID[id]
	if len(versions) == 0 {
		return nil, fmt.Errorf("unknown module %q", id)
	}
	return slices.Clone(versions), nil
}

// Find returns an exact version or the newest version when version is empty.
func (r *Registry) Find(id, version string) (*Entry, error) {
	versions, err := r.Versions(id)
	if err != nil {
		return nil, err
	}
	for _, entry := range versions {
		if version == "" || version == entry.Version {
			return entry, nil
		}
	}
	return nil, fmt.Errorf("unknown version %q for module %q", version, id)
}

type Target struct {
	Architecture    string
	PlatformVersion string
}

func NewTarget(architecture, platformVersion string) (Target, error) {
	if architecture != "linux/amd64" && architecture != "linux/arm64" {
		return Target{}, fmt.Errorf("architecture must be linux/amd64 or linux/arm64")
	}
	core := platformVersion
	if suffix := strings.IndexAny(core, "-+"); suffix >= 0 {
		core = core[:suffix]
	}
	if strings.Count(core, ".") != 2 || !semver.IsValid("v"+platformVersion) {
		return Target{}, fmt.Errorf("platform version must be full SemVer without a leading v")
	}
	return Target{Architecture: architecture, PlatformVersion: platformVersion}, nil
}

// Compatibility checks the entry's declared architecture and platform floor.
func (e *Entry) Compatibility(target Target) error {
	if !slices.Contains(e.architectures, target.Architecture) {
		return fmt.Errorf("%s does not support architecture %s", e.ref(), target.Architecture)
	}
	if target.PlatformVersion != "" && compareVersion(target.PlatformVersion, e.minimum) < 0 {
		return fmt.Errorf("%s requires platform >= %s, got %s", e.ref(), e.minimum, target.PlatformVersion)
	}
	return nil
}

func (e *Entry) ref() string { return e.ID + "@" + e.Version }

func compareVersion(a, b string) int {
	return semver.Compare("v"+a, "v"+b)
}
