package benchmark

import (
	"io"
	"time"
)

type ContainerMetadata struct {
	ImageDigest string  `json:"imageDigest,omitempty"`
	Instance    string  `json:"instance,omitempty"`
	Restarts    *uint64 `json:"restartCount,omitempty"`
}

// RuntimeMetadata is a sanitized snapshot produced by an external operator tool.
type RuntimeMetadata struct {
	ObservedAt time.Time                    `json:"observedAt"`
	Software   map[string]string            `json:"software"`
	Containers map[string]ContainerMetadata `json:"containers"`
}

type Limits struct {
	MemoryUnlimited bool     `json:"memoryUnlimited"`
	CPUUnlimited    bool     `json:"cpuUnlimited"`
	MemoryMiB       *float64 `json:"memoryMiB"`
	CPU             *float64 `json:"cpuMillis"`
}

type sampler struct {
	disk     string
	cgroup   string
	groups   map[string]string
	metadata string
	read     func(string) string
}

func readMetadata(reader io.Reader, aliases []string) (RuntimeMetadata, error) {
	var metadata RuntimeMetadata
	err := decode(reader, &metadata, 16<<10)
	if err != nil {
		return metadata, err
	}
	if metadata.ObservedAt.IsZero() || len(metadata.Containers) > maxContainers {
		return metadata, invalid("invalid runtime metadata timestamp or container count")
	}
	for name, version := range metadata.Software {
		switch name {
		case "edge", "docker", "compose", "awareness":
		default:
			return metadata, invalid("unknown runtime software key")
		}
		if !token.MatchString(version) {
			return metadata, invalid("invalid software version")
		}
	}
	for alias, info := range metadata.Containers {
		if !contains(aliases, alias) || (info.ImageDigest != "" && !digest.MatchString(info.ImageDigest)) ||
			(info.Instance != "" && !token.MatchString(info.Instance)) ||
			(info.Restarts != nil && *info.Restarts > 1<<53) {
			return metadata, invalid("invalid container metadata")
		}
	}
	return metadata, nil
}

func contains(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}
