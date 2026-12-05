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

func suggest(r Report) *string {
	if r.EffectiveCPUMillis == nil || r.EffectiveMemoryBytes == nil || r.Filesystem.TotalBytes == nil {
		return nil
	}
	for _, tier := range []struct {
		name              string
		cpu, memory, disk int64
	}{
		{"plus", 4000, 4096, 40},
		{"standard", 2000, 2048, 25},
		{"lite", 1000, 1024, 15},
		{"extreme-lite", 1000, 768, 10},
	} {
		if *r.EffectiveCPUMillis >= tier.cpu && *r.EffectiveMemoryBytes >= tier.memory<<20 &&
			*r.Filesystem.TotalBytes >= tier.disk<<30 {
			return value(tier.name)
		}
	}
	return nil
}
