// Package host reports local host evidence without changing runtime state.
package host

const SchemaVersion = "0.1"

type Status string

const (
	Available   Status = "available"
	Unavailable Status = "unavailable"
	Unknown     Status = "unknown"
)

type Filesystem struct {
	Path       string `json:"path"`
	TotalBytes *int64 `json:"totalBytes"`
	UsedBytes  *int64 `json:"usedBytes,omitempty"`
	FreeBytes  *int64 `json:"availableBytes"`
}

type Report struct {
	SchemaVersion        string            `json:"schemaVersion"`
	OS                   *string           `json:"os"`
	OSVersion            *string           `json:"osVersion"`
	Kernel               *string           `json:"kernel"`
	Architecture         *string           `json:"architecture"`
	LogicalCPUs          *int64            `json:"logicalCpus"`
	TotalMemoryBytes     *int64            `json:"totalMemoryBytes"`
	AvailableMemoryBytes *int64            `json:"availableMemoryBytes"`
	SwapBytes            *int64            `json:"swapBytes"`
	Filesystem           Filesystem        `json:"filesystem"`
	Virtualization       *string           `json:"virtualization"`
	Docker               Status            `json:"docker"`
	DockerVersion        *string           `json:"dockerVersion"`
	Compose              Status            `json:"compose"`
	CgroupVersion        *int              `json:"cgroupVersion"`
	CgroupScope          Status            `json:"cgroupScope"`
	EffectiveCPUMillis   *int64            `json:"effectiveCpuMillis"`
	EffectiveMemoryBytes *int64            `json:"effectiveMemoryBytes"`
	EffectiveAvailable   *int64            `json:"effectiveAvailableMemoryBytes"`
	Capabilities         map[string]Status `json:"capabilities"`
	SuggestedProfile     *string           `json:"suggestedResourceProfile"`
}

var baselineCapabilities = []string{
	"bridge-networking", "cpu-limits", "memory-limits", "namespaces", "seccomp",
}

func value[T any](v T) *T { return &v }

func emptyReport(path string) Report {
	r := Report{
		SchemaVersion: SchemaVersion, Filesystem: Filesystem{Path: path},
		Docker: Unknown, Compose: Unknown, CgroupScope: Unknown, Capabilities: map[string]Status{},
	}
	for _, capability := range baselineCapabilities {
		r.Capabilities[capability] = Unknown
	}
	return r
}

// ResourceTarget is a provisional provisioned size, before baseline overhead.
type ResourceTarget struct {
	Profile   string `json:"profile"`
	CPUMillis int64  `json:"cpuMillis,omitempty"`
	MemoryMiB int64  `json:"memoryMiB"`
	DiskGiB   int64  `json:"diskGiB"`
	Reference string `json:"physicalReference,omitempty"`
}

var resourceTargets = [...]ResourceTarget{
	{Profile: "n150-8g", MemoryMiB: 8192, DiskGiB: 256, Reference: "Intel N150"},
	{Profile: "n150-32g", MemoryMiB: 32768, DiskGiB: 256, Reference: "Intel N150"},
	{Profile: "local-reference", MemoryMiB: 16384, DiskGiB: 256, Reference: "Intel N150"},
	{Profile: "plus", CPUMillis: 4000, MemoryMiB: 4096, DiskGiB: 40},
	{Profile: "standard", CPUMillis: 2000, MemoryMiB: 2048, DiskGiB: 25},
	{Profile: "lite", CPUMillis: 1000, MemoryMiB: 1024, DiskGiB: 15},
	{Profile: "extreme-lite", CPUMillis: 1000, MemoryMiB: 768, DiskGiB: 10},
}

func TargetForProfile(profile string) (ResourceTarget, bool) {
	for _, target := range resourceTargets {
		if target.Profile == profile {
			return target, true
		}
	}
	return ResourceTarget{}, false
}

func suggest(r Report) *string {
	if r.EffectiveCPUMillis == nil || r.EffectiveMemoryBytes == nil || r.Filesystem.TotalBytes == nil {
		return nil
	}
	for _, target := range resourceTargets {
		if target.Reference == "" && *r.EffectiveCPUMillis >= target.CPUMillis &&
			*r.EffectiveMemoryBytes >= target.MemoryMiB<<20 && *r.Filesystem.TotalBytes >= target.DiskGiB<<30 {
			return value(target.Profile)
		}
	}
	return nil
}
