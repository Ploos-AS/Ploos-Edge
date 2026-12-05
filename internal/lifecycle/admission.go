package lifecycle

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/Ploos-AS/Ploos-Edge/internal/host"
	"github.com/Ploos-AS/Ploos-Edge/internal/registry"
)

type DependencyRequirement struct {
	ID             string `json:"id"`
	MinimumVersion string `json:"minimumVersion"`
}

type ModuleRequirement struct {
	ID                   string                  `json:"id"`
	Version              string                  `json:"version"`
	ManifestSHA256       string                  `json:"manifestSha256"`
	Minimum              Resources               `json:"minimum"`
	RecommendedMemoryMiB *int64                  `json:"recommendedMemoryMiB"`
	DeploymentProfiles   []string                `json:"deploymentProfiles"`
	RequiredCapabilities []string                `json:"requiredHostCapabilities"`
	Dependencies         []DependencyRequirement `json:"requiredDependencies"`
	OptionalDependencies []DependencyRequirement `json:"optionalDependencies"`
	OptionalEgress       []string                `json:"optionalEgress"`
}

type AvailableResources struct {
	CPU     *int64 `json:"cpuMillis"`
	Memory  *int64 `json:"memoryMiB"`
	Storage *int64 `json:"storageMiB"`
}

type Assessment struct {
	SchemaVersion           string               `json:"schemaVersion"`
	Status                  string               `json:"status"`
	DeploymentProfile       string               `json:"deploymentProfile"`
	SelectedResourceProfile string               `json:"selectedResourceProfile"`
	Requested               []registry.Selection `json:"requested"`
	Modules                 []ModuleRequirement  `json:"modules"`
	Minimum                 *Resources           `json:"combinedMinimum"`
	RecommendedMemoryMiB    *int64               `json:"combinedRecommendedMemoryMiB"`
	SiteCapacity            Resources            `json:"siteCapacity"`
	Headroom                *Resources           `json:"hostHeadroom"`
	Observed                AvailableResources   `json:"observedAvailable"`
	Available               AvailableResources   `json:"availableAfterReservations"`
	ResourceConflicts       []string             `json:"resourceConflicts"`
	Unsupported             []string             `json:"unsupported"`
	Conditions              []string             `json:"conditions"`
	Unknown                 []string             `json:"unknownRequirements"`
	Host                    host.Report          `json:"host"`
}

func Assess(catalog *registry.Registry, site Site, report host.Report, requests []registry.Selection) (Assessment, error) {
	target, err := site.target()
	if err != nil {
		return Assessment{}, err
	}
	if len(requests) == 0 || len(requests) > 128 {
		return Assessment{}, fmt.Errorf("assessment requires between 1 and 128 modules")
	}
	a := Assessment{
		SchemaVersion: SchemaVersion, DeploymentProfile: site.DeploymentProfile,
		SelectedResourceProfile: site.ResourceProfile, Requested: slices.Clone(requests),
		SiteCapacity: site.Capacity, Headroom: site.Headroom, Host: report,
		Modules: []ModuleRequirement{}, ResourceConflicts: []string{}, Unsupported: []string{},
		Conditions: []string{}, Unknown: []string{},
		Observed: observedResources(report),
	}
	a.checkHost(site)
	seen := map[string]bool{}
	missing := false
	for _, req := range requests {
		if seen[req.ID] || !validID(req.ID) || (req.Version != "" && !validVersion(req.Version)) {
			return Assessment{}, fmt.Errorf("invalid or duplicate requested module %q", req.ID)
		}
		seen[req.ID] = true
		if _, err := catalog.Find(req.ID, req.Version); err != nil {
			a.Unknown = append(a.Unknown, err.Error())
			missing = true
		}
	}
	// Keep the full request visible. A partial closure would understate its budget.
	if missing {
		return a.finish(), nil
	}
	entries, err := catalog.ResolveSet(requests, target)
	switch {
	case errors.Is(err, registry.ErrResolutionLimit):
		a.Unknown = append(a.Unknown, err.Error())
		return a.finish(), nil
	case err != nil:
		a.Unsupported = append(a.Unsupported, err.Error())
		return a.finish(), nil
	}
	var total Resources
	var recommended, knownRecommendations int64
	for _, entry := range entries {
		b, err := loadBundle(entry)
		if err != nil {
			return Assessment{}, err
		}
		a.checkBundle(b)
		total.add(b.Resources)
		if memory := b.Admission.RecommendedMemoryMiB; memory != nil {
			recommended += *memory
			knownRecommendations++
		} else {
			recommended += b.Resources.Memory
		}
	}
	a.Minimum = &total
	if knownRecommendations == int64(len(entries)) {
		a.RecommendedMemoryMiB = &recommended
	}
	a.checkResources(total, site)
	if knownRecommendations > 0 && a.Available.Memory != nil && *a.Available.Memory < recommended && *a.Available.Memory >= total.Memory {
		a.Conditions = append(a.Conditions, "available memory falls short when declared recommendations are included")
	}
	return a.finish(), nil
}

// AssessResources applies the same resource checks as admission to an already
// resolved aggregate requirement. Full admission also checks the module closure,
// deployment capabilities and compatibility.
func AssessResources(total Resources, site Site, report host.Report) (conflicts, unknown []string) {
	a := Assessment{Observed: observedResources(report)}
	if site.Headroom == nil {
		a.Unknown = append(a.Unknown, "host headroom reservations undeclared")
	}
	a.Available = resourceAvailability(a.Observed, site)
	a.checkResources(total, site)
	return a.ResourceConflicts, a.Unknown
}

func observedResources(report host.Report) AvailableResources {
	return AvailableResources{report.EffectiveCPUMillis, toMiB(report.EffectiveAvailable), toMiB(report.Filesystem.FreeBytes)}
}

func resourceAvailability(observed AvailableResources, site Site) AvailableResources {
	if site.Headroom == nil {
		return AvailableResources{}
	}
	return AvailableResources{
		afterReservation(observed.CPU, site.Headroom.CPU, site.Capacity.CPU),
		afterReservation(observed.Memory, site.Headroom.Memory, site.Capacity.Memory),
		afterReservation(observed.Storage, site.Headroom.Storage, site.Capacity.Storage),
	}
}

func toMiB(bytes *int64) *int64 {
	if bytes == nil {
		return nil
	}
	mib := *bytes >> 20
	return &mib
}

func afterReservation(observed *int64, reserve, capacity int64) *int64 {
	if observed == nil {
		return nil
	}
	available := min(capacity, max(0, *observed-reserve))
	return &available
}

func (a *Assessment) checkHost(site Site) {
	r := a.Host
	switch {
	case r.OS == nil || r.OSVersion == nil:
		a.Unknown = append(a.Unknown, "host OS or version unknown")
	case *r.OS != "debian" || *r.OSVersion != "13":
		a.Unsupported = append(a.Unsupported, "host is outside the Debian 13 target")
	}
	switch {
	case r.Architecture == nil:
		a.Unknown = append(a.Unknown, "host architecture unknown")
	case *r.Architecture != site.Architecture:
		a.Unsupported = append(a.Unsupported, "host architecture differs from site architecture")
	}
	switch r.Docker {
	case host.Unavailable:
		a.Conditions = append(a.Conditions, "default local Docker runtime endpoint is absent")
	case host.Available:
		if r.DockerVersion == nil {
			a.Unknown = append(a.Unknown, "Docker Engine version unknown")
		} else {
			raw, _, dot := strings.Cut(*r.DockerVersion, ".")
			major, err := strconv.Atoi(raw)
			if !dot || err != nil || major <= 0 {
				a.Unknown = append(a.Unknown, "Docker Engine version unknown")
			} else if major < 28 {
				a.Conditions = append(a.Conditions, "reference preflight requires Docker Engine 28 or newer")
			}
		}
	default:
		a.Unknown = append(a.Unknown, "local Docker runtime availability unknown")
	}
	if r.Compose != host.Available {
		a.Unknown = append(a.Unknown, "Compose plugin availability unknown")
	}
	for _, capability := range []string{"bridge-networking", "cpu-limits", "memory-limits", "namespaces", "seccomp"} {
		a.checkCapability("platform baseline", capability)
	}
	if site.Headroom == nil {
		a.Unknown = append(a.Unknown, "host headroom reservations undeclared")
	}
	a.Available = resourceAvailability(a.Observed, site)

}

func (a *Assessment) checkCapability(owner, capability string) {
	switch a.Host.Capabilities[capability] {
	case host.Available:
	case host.Unavailable:
		a.Unsupported = append(a.Unsupported, owner+" requires unavailable capability "+capability)
	default:
		a.Unknown = append(a.Unknown, owner+" requires capability with unknown availability "+capability)
	}
}

func (a *Assessment) checkBundle(b bundle) {
	ref := b.entry.ID + "@" + b.entry.Version
	req := ModuleRequirement{
		ID: b.entry.ID, Version: b.entry.Version, ManifestSHA256: b.entry.SHA256, Minimum: b.Resources,
		RecommendedMemoryMiB: b.Admission.RecommendedMemoryMiB, DeploymentProfiles: b.Admission.DeploymentProfiles,
		RequiredCapabilities: b.Admission.RequiredHostCapabilities, Dependencies: b.Dependencies,
		OptionalDependencies: b.Admission.OptionalDependencies, OptionalEgress: []string{},
	}
	switch {
	case a.DeploymentProfile == "" || len(b.Admission.DeploymentProfiles) == 0:
		a.Unknown = append(a.Unknown, ref+": deployment environment compatibility undeclared or unselected")
	case !slices.Contains(b.Admission.DeploymentProfiles, a.DeploymentProfile):
		a.Unsupported = append(a.Unsupported, ref+": deployment environment is outside the declaration")
	}
	if b.Admission.RequiredHostCapabilities == nil {
		a.Unknown = append(a.Unknown, ref+": additional host capabilities undeclared")
	}
	for _, capability := range b.Admission.RequiredHostCapabilities {
		a.checkCapability(ref, capability)
	}
	for _, egress := range b.NetworkAccess.Egress {
		endpoint := fmt.Sprintf("%s %s port %d/%s", egress.Scope, egress.Host, egress.Port, egress.Protocol)
		if egress.Required && egress.Scope == "local" {
			a.Conditions = append(a.Conditions, ref+": verify required egress to "+endpoint)
		} else if !egress.Required {
			req.OptionalEgress = append(req.OptionalEgress, endpoint)
		}
	}
	a.Modules = append(a.Modules, req)
}

func (a *Assessment) checkResources(total Resources, site Site) {
	for _, resource := range []struct {
		name                string
		need, capacity      int64
		observed, available *int64
	}{
		{"CPU millicores", total.CPU, site.Capacity.CPU, a.Observed.CPU, a.Available.CPU},
		{"memory MiB", total.Memory, site.Capacity.Memory, a.Observed.Memory, a.Available.Memory},
		{"persistent storage MiB", total.Storage, site.Capacity.Storage, a.Observed.Storage, a.Available.Storage},
	} {
		switch {
		case resource.available != nil && resource.need > *resource.available:
			a.ResourceConflicts = append(a.ResourceConflicts, budgetConflict(resource.name, resource.need, *resource.available))
		case resource.need > resource.capacity:
			a.ResourceConflicts = append(a.ResourceConflicts, budgetConflict(resource.name, resource.need, resource.capacity))
		case resource.observed != nil && resource.need > *resource.observed:
			a.ResourceConflicts = append(a.ResourceConflicts, budgetConflict(resource.name, resource.need, *resource.observed))
		case resource.observed == nil && resource.need > 0:
			a.Unknown = append(a.Unknown, "observed "+resource.name+" available unknown")
		}
	}
}

func budgetConflict(unit string, need, available int64) string {
	return fmt.Sprintf("%s: requires %d, available %d", unit, need, available)
}

func (a Assessment) finish() Assessment {
	switch {
	case len(a.Unsupported) > 0:
		a.Status = "unsupported"
	case len(a.ResourceConflicts) > 0:
		a.Status = "insufficient-resources"
	case len(a.Unknown) > 0:
		a.Status = "unknown"
	case len(a.Conditions) > 0:
		a.Status = "conditional"
	default:
		a.Status = "compatible"
	}
	return a
}
