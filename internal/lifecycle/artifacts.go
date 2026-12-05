package lifecycle

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/Ploos-AS/Ploos-Edge/internal/registry"
)

type Artifact struct {
	ModuleID       string `json:"moduleId"`
	Version        string `json:"version"`
	ManifestSHA256 string `json:"manifestSha256"`
}

// ArtifactVerifier must establish trusted local bundle verification for the
// exact manifest pin, including images and rendered Compose security policy.
type ArtifactVerifier interface {
	VerifyArtifact(context.Context, Artifact) error
}

// DeploymentAdapter is the Ploos Deploy boundary. Apply must be idempotent for
// the plan ID and return an observed result. Edge supplies no production adapter.
type DeploymentAdapter interface {
	ArtifactVerifier
	Apply(context.Context, Plan) (State, error)
}

type requirement struct {
	ID       string
	Required bool
}

type bundle struct {
	entry        *registry.Entry
	Resources    Resources
	Conflicts    []string
	Dependencies []DependencyRequirement
	Admission    struct {
		RecommendedMemoryMiB     *int64
		DeploymentProfiles       []string
		RequiredHostCapabilities []string
		OptionalDependencies     []DependencyRequirement
	}
	NetworkAccess struct {
		Egress []struct {
			Scope, Host, Protocol string
			Port                  int
			Required              bool
		}
	}
	Configuration  []requirement
	Secrets        []requirement
	PersistentData []struct{ ID, Path string }
	Backup         struct{ Strategy, RestoreDocument string }
	Routes         []Route
}

func loadBundle(e *registry.Entry) (bundle, error) {
	b := bundle{entry: e}
	if err := json.Unmarshal(e.Manifest, &b); err != nil {
		return bundle{}, fmt.Errorf("read validated manifest for %s@%s: %w", e.ID, e.Version, err)
	}
	return b, nil
}

func (b bundle) data() []DataReference {
	refs := make([]DataReference, 0, len(b.PersistentData))
	for _, item := range b.PersistentData {
		refs = append(refs, DataReference{ID: item.ID, Path: "modules/" + b.entry.ID + "/" + item.Path})
	}
	slices.SortFunc(refs, compareData)
	return refs
}

func artifact(e *registry.Entry) Artifact { return Artifact{e.ID, e.Version, e.SHA256} }

func useReferences(old, site map[string]string, declarations []requirement, kind, id string) (map[string]string, error) {
	result := map[string]string{}
	for _, d := range declarations {
		ref := site[d.ID]
		if ref == "" {
			ref = old[d.ID]
		}
		if d.Required && ref == "" {
			return nil, fmt.Errorf("%s is missing required %s reference %s", id, kind, d.ID)
		}
		if ref != "" {
			result[d.ID] = ref
		}
	}
	for _, key := range slices.Sorted(maps.Keys(site)) {
		if _, ok := result[key]; !ok {
			return nil, fmt.Errorf("%s has an undeclared %s reference %s", id, kind, key)
		}
	}
	return result, nil
}
