// Package benchmark measures an explicitly scoped, on-demand qualification run.
package benchmark

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"time"

	"github.com/Ploos-AS/Ploos-Edge/internal/host"
	"github.com/Ploos-AS/Ploos-Edge/internal/lifecycle"
)

const (
	SchemaVersion = "0.1"
	maxSamples    = 60_000
	maxRequests   = 4_096
	maxContainers = 4
	maxReport     = 256 << 10
)

var token = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)
var digest = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)

type Budget struct {
	MaxHostMemoryMiB   *float64 `json:"maxHostMemoryMiB,omitempty"`
	MinAvailableMiB    *float64 `json:"minAvailableMemoryMiB,omitempty"`
	MaxHostCPUPercent  *float64 `json:"maxHostCpuPercent,omitempty"`
	MinFreeDiskMiB     *float64 `json:"minFreeDiskMiB,omitempty"`
	MaxDiskGrowthMiB   *float64 `json:"maxDiskGrowthMiB,omitempty"`
	MaxP95Millis       *float64 `json:"maxHttpP95Millis,omitempty"`
	MaxReadinessMillis *float64 `json:"maxReadinessMillis,omitempty"`
	MaxFailures        *float64 `json:"maxWorkloadFailures,omitempty"`
	MaxCgroupOOMKills  *float64 `json:"maxCgroupOomKills,omitempty"`
	BackupSpaceMiB     float64  `json:"backupWorkingSpaceMiB,omitempty"`
}

type DeclaredModule struct {
	ID      string              `json:"id"`
	Version string              `json:"version"`
	Minimum lifecycle.Resources `json:"minimum"`
}

type Config struct {
	Scenario              string               `json:"scenario"`
	DurationMillis        int64                `json:"durationMillis"`
	IntervalMillis        int64                `json:"intervalMillis"`
	DeploymentProfile     string               `json:"deploymentProfile,omitempty"`
	ResourceProfile       string               `json:"resourceProfile,omitempty"`
	Fixture               string               `json:"fixtureRevision,omitempty"`
	Active                bool                 `json:"active"`
	Concurrency           int                  `json:"concurrency"`
	RequestLimit          int                  `json:"requestLimit"`
	RequestIntervalMillis int64                `json:"requestIntervalMillis"`
	EndpointFingerprint   string               `json:"endpointFingerprint,omitempty"`
	Containers            []string             `json:"containers"`
	Metadata              bool                 `json:"runtimeMetadata"`
	Budget                Budget               `json:"budget"`
	SiteCapacity          *lifecycle.Resources `json:"siteCapacity"`
	Headroom              *lifecycle.Resources `json:"hostHeadroom"`
	Declared              []DeclaredModule     `json:"declaredRequirements"`
}

var scenarios = []string{
	"host-baseline", "idle-stack", "startup", "http-dashboard",
	"concurrent-dashboard", "feed-refresh", "restart", "stability",
	"base-platform", "awareness", "combined", "resource-exhaustion", "recovery",
}

func (c Config) Validate() error {
	if !slices.Contains(scenarios, c.Scenario) {
		return fmt.Errorf("unknown benchmark scenario")
	}
	if c.IntervalMillis < 250 || c.DurationMillis < c.IntervalMillis ||
		c.DurationMillis > (72*time.Hour).Milliseconds() || c.DurationMillis/c.IntervalMillis+2 > maxSamples {
		return fmt.Errorf("require interval >=250 ms, duration from one interval to 72h, and at most %d samples", maxSamples)
	}
	if c.Fixture != "" && !token.MatchString(c.Fixture) {
		return fmt.Errorf("invalid fixture revision")
	}
	if c.DeploymentProfile != "" && c.DeploymentProfile != "local" && c.DeploymentProfile != "vps" {
		return fmt.Errorf("benchmark deployment profile must be local or vps")
	}
	if c.ResourceProfile != "" {
		target, ok := host.TargetForProfile(c.ResourceProfile)
		if !ok || (c.DeploymentProfile == "vps" && target.Reference != "") ||
			(c.DeploymentProfile == "local" && target.Reference == "") {
			return fmt.Errorf("unknown resource profile or incompatible deployment profile")
		}
	}
	if c.Active {
		if c.Budget.MinAvailableMiB == nil || *c.Budget.MinAvailableMiB <= 0 ||
			c.Budget.MinFreeDiskMiB == nil || *c.Budget.MinFreeDiskMiB <= 0 {
			return fmt.Errorf("active workloads require positive available memory and free disk safety floors")
		}
		switch c.Scenario {
		case "host-baseline", "idle-stack", "feed-refresh", "resource-exhaustion":
			return fmt.Errorf("this scenario only supports observation")
		case "concurrent-dashboard":
			if c.Concurrency < 2 {
				return fmt.Errorf("concurrent dashboard requires at least two users")
			}
		default:
			if c.Concurrency != 1 {
				return fmt.Errorf("this workload requires one user")
			}
		}
		if c.Concurrency < 1 || c.Concurrency > 8 || c.RequestLimit < c.Concurrency || c.RequestLimit > maxRequests ||
			c.RequestIntervalMillis < 250 || c.RequestIntervalMillis > c.DurationMillis || !token.MatchString(c.Fixture) ||
			!digest.MatchString(c.EndpointFingerprint) {
			return fmt.Errorf("invalid active workload bounds, endpoint or fixture revision")
		}
	} else if c.EndpointFingerprint != "" || c.Concurrency != 0 || c.RequestLimit != 0 || c.RequestIntervalMillis != 0 {
		return fmt.Errorf("active workload settings require explicit approval")
	}
	if len(c.Containers) > maxContainers || len(c.Declared) > 8 {
		return fmt.Errorf("too many container selections or declared modules")
	}
	for i, name := range c.Containers {
		if !token.MatchString(name) || slices.Contains(c.Containers[:i], name) {
			return fmt.Errorf("invalid or duplicate container alias")
		}
	}
	seen := map[string]bool{}
	for _, module := range c.Declared {
		if !token.MatchString(module.ID) || !token.MatchString(module.Version) ||
			seen[module.ID] || module.Minimum.CPU <= 0 || module.Minimum.Memory <= 0 || !validResources(module.Minimum) {
			return fmt.Errorf("invalid module declaration")
		}
		seen[module.ID] = true
	}
	for _, r := range []*lifecycle.Resources{c.Headroom, c.SiteCapacity} {
		if r != nil && !validResources(*r) {
			return fmt.Errorf("invalid site capacity or headroom")
		}
	}
	return c.Budget.validate()
}

func (b Budget) validate() error {
	for _, limit := range []*float64{
		b.MaxHostMemoryMiB, b.MinAvailableMiB, b.MaxHostCPUPercent, b.MinFreeDiskMiB, b.MaxDiskGrowthMiB,
		b.MaxP95Millis, b.MaxReadinessMillis, b.MaxFailures, b.MaxCgroupOOMKills, &b.BackupSpaceMiB,
	} {
		if limit != nil && (math.IsNaN(*limit) || *limit < 0 || *limit > 1<<40) {
			return fmt.Errorf("benchmark budget values must be finite, nonnegative and at most 2^40")
		}
	}
	if b.MaxHostCPUPercent != nil && *b.MaxHostCPUPercent > 100 {
		return fmt.Errorf("host CPU percentage budget cannot exceed 100")
	}
	return nil
}

func validResources(r lifecycle.Resources) bool {
	const limit = 1 << 40
	return r.CPU >= 0 && r.CPU <= limit && r.Memory >= 0 && r.Memory <= limit && r.Storage >= 0 && r.Storage <= limit
}
