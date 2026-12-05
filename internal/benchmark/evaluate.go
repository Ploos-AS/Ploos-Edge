package benchmark

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"
)

type Evaluation struct {
	Status   string   `json:"status"`
	Findings []string `json:"findings"`
	Limits   []string `json:"provisionalLimitations"`
}

func evaluate(r Report) Evaluation {
	e := Evaluation{Findings: []string{}, Limits: []string{
		"short observations do not establish workload qualification",
		"host samples are process-visible Linux counters and may omit hypervisor or device activity",
		"runtime container values require an explicitly supplied sanitized metadata snapshot and cgroup aliases",
	}}
	check := func(name string, metric string, limit *float64, above bool) {
		if limit == nil {
			return
		}
		summary, ok := r.Metrics[metric]
		if !ok || summary.Max == nil {
			e.Findings = append(e.Findings, name+": measurement unavailable")
		} else if (above && *summary.Max > *limit) || (!above && *summary.Min < *limit) {
			e.Findings = append(e.Findings, name+": budget violated")
		}
	}
	b := r.Config.Budget
	check("host memory", "host.memoryUsed", b.MaxHostMemoryMiB, true)
	check("available memory", "host.memoryAvailable", b.MinAvailableMiB, false)
	check("host CPU", "host.cpu", b.MaxHostCPUPercent, true)
	check("free disk", "filesystem.free", b.MinFreeDiskMiB, false)
	if b.MaxDiskGrowthMiB != nil {
		check("disk growth", "filesystem.growth", b.MaxDiskGrowthMiB, true)
		if summary := r.Metrics["filesystem.growth"]; summary.Min != nil && *summary.Min < 0 {
			e.Findings = append(e.Findings, "filesystem growth: initial and final filesystem samples are incomparable")
		}
	}
	if b.MaxP95Millis != nil && r.Workload.Latency.P95 != nil && *r.Workload.Latency.P95 > *b.MaxP95Millis {
		e.Findings = append(e.Findings, "HTTP p95 latency: budget violated")
	} else if b.MaxP95Millis != nil && r.Workload.Latency.P95 == nil {
		e.Findings = append(e.Findings, "HTTP p95 latency: measurement unavailable")
	}
	if b.MaxReadinessMillis != nil && r.Workload.ReadyMillis != nil && *r.Workload.ReadyMillis > *b.MaxReadinessMillis {
		e.Findings = append(e.Findings, "HTTP readiness: budget violated")
	} else if b.MaxReadinessMillis != nil && r.Workload.ReadyMillis == nil {
		e.Findings = append(e.Findings, "HTTP readiness: measurement unavailable")
	}
	if b.MaxFailures != nil && float64(sum(r.Workload.Failures)) > *b.MaxFailures {
		e.Findings = append(e.Findings, "workload failures: budget violated")
	}
	if b.MaxCgroupOOMKills != nil {
		for metric, value := range r.Metrics {
			if len(metric) >= 4 && metric[len(metric)-7:] == "oomKills" && value.Total != nil && *value.Total > *b.MaxCgroupOOMKills {
				e.Findings = append(e.Findings, metric+": budget violated")
			}
		}
	}
	if b.BackupSpaceMiB > 0 && r.Host.Filesystem.FreeBytes != nil &&
		float64(*r.Host.Filesystem.FreeBytes)/(1<<20) < b.BackupSpaceMiB {
		e.Findings = append(e.Findings, "backup working space: budget violated")
	}
	if r.Config.SiteCapacity != nil {
		reserve := r.Config.Headroom
		for _, module := range r.Config.Declared {
			if reserve == nil {
				e.Findings = append(e.Findings, "declared modules: host headroom is unknown")
				break
			}
			if module.Minimum.CPU > r.Config.SiteCapacity.CPU-reserve.CPU ||
				module.Minimum.Memory > r.Config.SiteCapacity.Memory-reserve.Memory ||
				module.Minimum.Storage > r.Config.SiteCapacity.Storage-reserve.Storage {
				e.Findings = append(e.Findings, module.ID+": declared resource budget violated")
			}
		}
	}
	slices.Sort(e.Findings)
	switch {
	case len(e.Findings) > 0:
		e.Status = "violated-or-incomplete"
	case r.Interrupted:
		e.Status = "incomplete"
	case r.Config.DurationMillis < 30*time.Minute.Milliseconds():
		e.Status = "observed"
	default:
		e.Status = "observed"
	}
	return e
}

func sum(values map[string]int) int {
	total := 0
	for _, n := range values {
		total += n
	}
	return total
}

type RunFile struct {
	Report Report `json:"report"`
}

func ValidateReport(raw []byte) (Report, error) {
	var file RunFile
	if len(raw) == 0 || len(raw) > maxReport {
		return Report{}, fmt.Errorf("benchmark report exceeds size limit")
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		return Report{}, fmt.Errorf("invalid benchmark report")
	}
	r := file.Report
	if r.SchemaVersion != SchemaVersion || r.SampleCount < 0 || r.SampleCount > maxSamples ||
		r.ElapsedMillis < 0 || len(r.Metrics) > 128 || len(r.Missing) > 128 ||
		!r.StartedAt.IsZero() && r.StartedAt.Location() != time.UTC {
		return Report{}, fmt.Errorf("invalid benchmark report structure")
	}
	if err := r.Config.Validate(); err != nil {
		return Report{}, fmt.Errorf("invalid report configuration")
	}
	if len(r.Workload.Failures) > 16 || r.Workload.Attempts < 0 || r.Workload.Successes < 0 ||
		r.Workload.Successes > r.Workload.Attempts {
		return Report{}, fmt.Errorf("invalid workload summary")
	}
	for name, summary := range r.Metrics {
		if !token.MatchString(strings.ReplaceAll(name, ".", "-")) || summary.Count < 0 ||
			summary.Missing < 0 || summary.Count+summary.Missing > r.SampleCount ||
			!finitePointers(summary.Min, summary.Max, summary.Average, summary.Total, summary.P50, summary.P95) {
			return Report{}, fmt.Errorf("invalid metric summary")
		}
		if summary.Count == 0 && (summary.Min != nil || summary.Max != nil || summary.Average != nil) {
			return Report{}, fmt.Errorf("empty metric contains values")
		}
		if summary.Count > 0 && (summary.Min == nil || summary.Max == nil || summary.Average == nil ||
			*summary.Min > *summary.Max || *summary.Average < *summary.Min || *summary.Average > *summary.Max) {
			return Report{}, fmt.Errorf("invalid metric range")
		}
	}
	return r, nil
}

func finitePointers(values ...*float64) bool {
	for _, v := range values {
		if v != nil && (math.IsInf(*v, 0) || math.IsNaN(*v)) {
			return false
		}
	}
	return true
}

type Comparison struct {
	SchemaVersion string       `json:"schemaVersion"`
	Compatible    bool         `json:"compatible"`
	Warnings      []string     `json:"warnings"`
	Changes       []Difference `json:"changes"`
}

type Difference struct {
	Metric string   `json:"metric"`
	Before *float64 `json:"before"`
	After  *float64 `json:"after"`
	Delta  *float64 `json:"delta"`
}

func Compare(before, after Report) Comparison {
	c := Comparison{SchemaVersion: SchemaVersion, Compatible: true, Warnings: []string{}, Changes: []Difference{}}
	if before.Config.Scenario != after.Config.Scenario {
		c.warn("scenario differs")
	}
	if before.Config.ResourceProfile != after.Config.ResourceProfile {
		c.warn("resource profile differs")
	}
	if before.Config.DurationMillis != after.Config.DurationMillis {
		c.warn("measurement duration differs")
	}
	if before.Config.IntervalMillis != after.Config.IntervalMillis {
		c.warn("sampling interval differs")
	}
	if before.Config.Active != after.Config.Active || before.Config.Concurrency != after.Config.Concurrency ||
		before.Config.RequestLimit != after.Config.RequestLimit || before.Config.Fixture != after.Config.Fixture ||
		before.Config.EndpointFingerprint != after.Config.EndpointFingerprint {
		c.warn("workload configuration differs")
	}
	if before.Host.Architecture == nil || after.Host.Architecture == nil || *before.Host.Architecture != *after.Host.Architecture {
		c.warn("host architecture differs or is unknown")
	}
	if before.Host.CgroupVersion == nil || after.Host.CgroupVersion == nil ||
		before.Host.EffectiveCPUMillis == nil || after.Host.EffectiveCPUMillis == nil ||
		before.Host.EffectiveMemoryBytes == nil || after.Host.EffectiveMemoryBytes == nil {
		c.warn("host resource limits are incomplete")
	} else if *before.Host.CgroupVersion != *after.Host.CgroupVersion ||
		*before.Host.EffectiveCPUMillis != *after.Host.EffectiveCPUMillis ||
		*before.Host.EffectiveMemoryBytes != *after.Host.EffectiveMemoryBytes {
		c.warn("host cgroup version or effective resource limits differ")
	}
	if !maps.Equal(before.Runtime.Software, after.Runtime.Software) || !maps.Equal(before.Runtime.Images, after.Runtime.Images) {
		c.warn("software versions or image digests differ or are incomplete")
	}
	for _, metric := range slices.Sorted(maps.Keys(before.Metrics)) {
		old := before.Metrics[metric]
		now, ok := after.Metrics[metric]
		if !ok || old.Unit != now.Unit || old.Average == nil || now.Average == nil {
			continue
		}
		delta := *now.Average - *old.Average
		c.Changes = append(c.Changes, Difference{metric, old.Average, now.Average, &delta})
	}
	return c
}

func (c *Comparison) warn(message string) {
	c.Compatible = false
	c.Warnings = append(c.Warnings, message)
}
