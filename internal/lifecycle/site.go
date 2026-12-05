package lifecycle

import (
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"

	"github.com/Ploos-AS/Ploos-Edge/internal/host"
	"github.com/Ploos-AS/Ploos-Edge/internal/registry"
)

type Resources struct {
	CPU     int64 `json:"cpuMillis"`
	Memory  int64 `json:"memoryMiB"`
	Storage int64 `json:"storageMiB"`
}

func (r *Resources) add(o Resources) {
	r.CPU += o.CPU
	r.Memory += o.Memory
	r.Storage += o.Storage
}

type Route struct {
	Host       string `json:"host"`
	PathPrefix string `json:"pathPrefix"`
}

type Bindings struct {
	Configuration map[string]string `json:"configurationReferences"`
	Secrets       map[string]string `json:"secretReferences"`
}

type Site struct {
	DeploymentProfile string              `json:"deploymentProfile,omitempty"`
	ResourceProfile   string              `json:"resourceProfile,omitempty"`
	Architecture      string              `json:"architecture"`
	PlatformVersion   string              `json:"platformVersion"`
	Capacity          Resources           `json:"capacity"`
	Headroom          *Resources          `json:"hostHeadroom,omitempty"`
	Bindings          map[string]Bindings `json:"bindings"`
	ReservedRoutes    []Route             `json:"reservedRoutes"`
}

var httpPath = regexp.MustCompile(`^(/|(/[A-Za-z0-9_-][A-Za-z0-9._~-]*)+)$`)

func ReadSite(reader io.Reader) (Site, error) {
	var site Site
	if err := readJSON(reader, &site); err != nil {
		return Site{}, fmt.Errorf("invalid site inputs: %w", err)
	}
	if _, err := site.target(); err != nil {
		return Site{}, err
	}
	return site, nil
}

func (s Site) target() (registry.Target, error) {
	switch s.DeploymentProfile {
	case "", "local", "vps", "hybrid":
	default:
		return registry.Target{}, fmt.Errorf("invalid deploymentProfile: expected local, vps or hybrid")
	}
	if _, ok := host.TargetForProfile(s.ResourceProfile); s.ResourceProfile != "" && !ok {
		return registry.Target{}, fmt.Errorf("invalid resourceProfile: expected extreme-lite, lite, standard, plus or local-reference")
	}

	target, err := registry.NewTarget(s.Architecture, s.PlatformVersion)
	if err != nil {
		return registry.Target{}, fmt.Errorf("invalid site target: %w", err)
	}
	if s.Capacity.CPU <= 0 || s.Capacity.Memory <= 0 || s.Capacity.Storage < 0 {
		return registry.Target{}, fmt.Errorf("site capacity requires positive CPU and memory budgets and nonnegative storage")
	}
	if s.Headroom != nil && (s.Headroom.CPU < 0 || s.Headroom.Memory < 0 || s.Headroom.Storage < 0) {
		return registry.Target{}, fmt.Errorf("hostHeadroom requires nonnegative CPU, memory and storage reservations")
	}
	for _, id := range slices.Sorted(maps.Keys(s.Bindings)) {
		if !validID(id) {
			return registry.Target{}, fmt.Errorf("invalid module ID in site bindings")
		}
		bindings := s.Bindings[id]
		if err := checkBindings(bindings.Configuration, "config"); err != nil {
			return registry.Target{}, fmt.Errorf("%s: %w", id, err)
		}
		if err := checkBindings(bindings.Secrets, "secret"); err != nil {
			return registry.Target{}, fmt.Errorf("%s: %w", id, err)
		}
	}
	for i, route := range s.ReservedRoutes {
		if len(route.Host) > 63 || !dataID.MatchString(route.Host) ||
			len(route.PathPrefix) > 255 || !httpPath.MatchString(route.PathPrefix) {
			return registry.Target{}, fmt.Errorf("invalid reserved route at index %d", i)
		}
	}
	return target, nil
}
