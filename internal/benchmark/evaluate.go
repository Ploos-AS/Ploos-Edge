package benchmark

import (
	"bytes"
	"fmt"
	"github.com/Ploos-AS/Ploos-Edge/internal/lifecycle"
	"maps"
	"math"
	"reflect"
	"slices"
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
	violated, incomplete, checked := false, false, false
	finding := func(message string, violation bool) {
		e.Findings = append(e.Findings, message)
		violated = violated || violation
		incomplete = incomplete || !violation
	}
	check := func(metric string, limit *float64, above, total bool) {
		if limit == nil {
			return
		}
		checked = true
		summary := r.Metrics[metric]
		value := summary.Min
		if above {
			value = summary.Max
		}
		if total {
			value = summary.Total
		}
		if value != nil && ((above && *value > *limit) || (!above && *value < *limit)) {
			finding(metric+": budget violated", true)
		}
		if value == nil || summary.Missing > 0 {
			finding(metric+": measurement unavailable or incomplete", false)
		}
	}
	b := r.Config.Budget
	check("host.memoryUsed", b.MaxHostMemoryMiB, true, false)
	check("host.memoryAvailable", b.MinAvailableMiB, false, false)
	check("host.cpu", b.MaxHostCPUPercent, true, false)
	check("filesystem.free", b.MinFreeDiskMiB, false, false)
	check("filesystem.growth", b.MaxDiskGrowthMiB, true, false)
	if b.BackupSpaceMiB > 0 {
		check("filesystem.free", &b.BackupSpaceMiB, false, false)
	}
	checkWorkload := func(metric string, limit, measured *float64) {
		if limit == nil {
			return
		}
		checked = true
		if measured == nil {
			finding(metric+": measurement unavailable", false)
		} else if *measured > *limit {
			finding(metric+": budget violated", true)
		}
	}
	var failures *float64
	if r.Workload.Attempts > 0 {
		count := float64(r.Workload.Attempts - r.Workload.Successes)
		failures = &count
	}
	checkWorkload("http.latency.p95", b.MaxP95Millis, r.Workload.Latency.P95)
	checkWorkload("http.readiness", b.MaxReadinessMillis, r.Workload.ReadyMillis)
	checkWorkload("http.failures", b.MaxFailures, failures)
	for _, scope := range append([]string{"cgroup"}, containerScopes(r.Config.Containers)...) {
		check(scope+".oomKills", b.MaxCgroupOOMKills, true, true)
	}
	if len(r.Config.Declared) > 0 {
		checked = true
		if r.Config.SiteCapacity == nil {
			finding("declared modules: site capacity unavailable", false)
		} else {
			var total lifecycle.Resources
			for _, module := range r.Config.Declared {
				total.CPU += module.Minimum.CPU
				total.Memory += module.Minimum.Memory
				total.Storage += module.Minimum.Storage
			}
			conflicts, unknown := lifecycle.AssessResources(total, lifecycle.Site{
				Capacity: *r.Config.SiteCapacity, Headroom: r.Config.Headroom,
			}, r.Host)
			for _, problem := range conflicts {
				finding(problem, true)
			}
			for _, problem := range unknown {
				finding(problem, false)
			}
		}
	}
	if r.Interrupted || r.SampleCount < 2 {
		finding("sampling window incomplete", false)
	}
	if r.StopReason != "" {
		finding(r.StopReason, false)
	}
	if r.Config.Metadata && r.Runtime.MetadataMissing > 0 {
		finding("requested runtime metadata unavailable or stale", false)
	}
	if r.Runtime.EvidenceChanged {
		finding("runtime evidence changed during the observation", false)
	}
	if r.Config.Active && (r.Workload.Attempts == 0 ||
		(r.Workload.Attempts < r.Config.RequestLimit && r.Workload.ReadyMillis == nil) ||
		r.Workload.Failures["window-ended"] > 0) {
		finding("approved workload did not complete", false)
	}
	if r.Config.Active && r.Workload.Successes == 0 {
		finding("active workload recorded no successful response", false)
	}
	slices.Sort(e.Findings)
	switch {
	case violated:
		e.Status = "budget-violated"
	case incomplete:
		e.Status = "incomplete"
	case checked:
		e.Status = "within-budget"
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
	if err := decode(bytes.NewReader(raw), &file, maxReport); err != nil {
		return Report{}, fmt.Errorf("invalid benchmark report")
	}
	r := file.Report
	if r.SchemaVersion != SchemaVersion || r.SampleCount < 0 || r.SampleCount > maxSamples ||
		r.ElapsedMillis < 0 || len(r.Metrics) > 128 || len(r.Missing) > 128 ||
		r.StartedAt.IsZero() || r.StartedAt.Location() != time.UTC {
		return Report{}, fmt.Errorf("invalid benchmark report structure")
	}
	if err := r.Config.Validate(); err != nil {
		return Report{}, fmt.Errorf("invalid report configuration")
	}
	if len(r.Workload.Failures) > 16 || r.Workload.Attempts < 0 || r.Workload.Successes < 0 ||
		r.Workload.Successes > r.Workload.Attempts || r.Workload.Attempts > r.Config.RequestLimit ||
		!validSummary(r.Workload.Latency, r.Workload.Attempts) || r.Workload.Latency.Count != r.Workload.Successes ||
		!finitePointers(r.Workload.ReadyMillis) {
		return Report{}, fmt.Errorf("invalid workload summary")
	}
	failures := 0
	for kind, count := range r.Workload.Failures {
		switch kind {
		case "transport", "timeout", "http-status", "window-ended":
		default:
			return Report{}, fmt.Errorf("invalid workload failure category")
		}
		if count <= 0 || count > r.Workload.Attempts {
			return Report{}, fmt.Errorf("invalid workload failure count")
		}
		failures += count
	}
	if failures != r.Workload.Attempts-r.Workload.Successes {
		return Report{}, fmt.Errorf("inconsistent workload totals")
	}
	specs := metricSpecs(r.Config)
	if len(r.Metrics) != len(specs) {
		return Report{}, fmt.Errorf("invalid measurement set")
	}
	for name, summary := range r.Metrics {
		spec, ok := specs[name]
		expected := r.SampleCount
		if spec.interval {
			expected = max(0, expected-1)
		}
		if !ok || summary.Unit != spec.unit || !validSummary(summary, expected) ||
			(summary.Total != nil) != (spec.sum && summary.Count > 0) {
			return Report{}, fmt.Errorf("invalid metric summary")
		}
	}
	return r, nil
}

func validSummary(s Summary, expected int) bool {
	if s.Count < 0 || s.Count > expected || s.Missing != expected-s.Count ||
		!finitePointers(s.Min, s.Max, s.Average, s.Total, s.P50, s.P95) {
		return false
	}
	if s.Count == 0 {
		return s.Min == nil && s.Max == nil && s.Average == nil && s.Total == nil && s.P50 == nil && s.P95 == nil
	}
	if s.Min == nil || s.Max == nil || s.Average == nil || *s.Average < *s.Min || *s.Average > *s.Max {
		return false
	}
	for _, p := range []*float64{s.P50, s.P95} {
		if p != nil && (*p < *s.Min || *p > *s.Max) {
			return false
		}
	}
	return s.P50 == nil || s.P95 == nil || *s.P50 <= *s.P95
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
	Unit   string   `json:"unit"`
}

func Compare(before, after Report) Comparison {
	c := Comparison{SchemaVersion: SchemaVersion, Compatible: true, Warnings: []string{}, Changes: []Difference{}}
	if before.Config.Scenario != after.Config.Scenario {
		c.warn("scenario differs")
	}
	if before.Config.ResourceProfile != after.Config.ResourceProfile || before.Config.DeploymentProfile != after.Config.DeploymentProfile {
		c.warn("resource profile differs")
	}
	if before.Config.DurationMillis != after.Config.DurationMillis {
		c.warn("measurement duration differs")
	}
	if before.Config.IntervalMillis != after.Config.IntervalMillis {
		c.warn("sampling interval differs")
	}
	if before.Config.Active != after.Config.Active || before.Config.Concurrency != after.Config.Concurrency ||
		before.Config.RequestIntervalMillis != after.Config.RequestIntervalMillis ||
		before.Config.RequestLimit != after.Config.RequestLimit || before.Config.Fixture != after.Config.Fixture ||
		before.Config.EndpointFingerprint != after.Config.EndpointFingerprint {
		c.warn("workload configuration differs")
	}
	if !sameHostClass(before, after) {
		c.warn("host OS, kernel or architecture differs or is unknown")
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
	if !sameKnown(before.Host.TotalMemoryBytes, after.Host.TotalMemoryBytes) ||
		!sameKnown(before.Host.LogicalCPUs, after.Host.LogicalCPUs) || !sameKnown(before.Host.Filesystem.TotalBytes, after.Host.Filesystem.TotalBytes) {
		c.warn("host or filesystem capacity differs or is unknown")
	}
	if !maps.Equal(before.Runtime.Software, after.Runtime.Software) || !maps.Equal(before.Runtime.Images, after.Runtime.Images) {
		c.warn("software versions or image digests differ or are incomplete")
	}
	if !reflect.DeepEqual(before.Runtime.InitialLimits, after.Runtime.InitialLimits) ||
		before.Runtime.EvidenceChanged || after.Runtime.EvidenceChanged {
		c.warn("runtime limits or evidence differ")
	}
	if before.Interrupted || after.Interrupted || before.StopReason != "" || after.StopReason != "" {
		c.warn("one or both runs ended early")
	}
	if !slices.Equal(before.Config.Containers, after.Config.Containers) || before.Config.Metadata != after.Config.Metadata {
		c.warn("runtime observation settings differ")
	}
	if before.Config.Metadata && (len(before.Runtime.Software) == 0 || len(after.Runtime.Software) == 0 ||
		before.Runtime.MetadataMissing > 0 || after.Runtime.MetadataMissing > 0) {
		c.warn("requested software evidence is unavailable")
	}
	all := make(map[string]Summary)
	maps.Copy(all, before.Metrics)
	maps.Copy(all, after.Metrics)
	for _, metric := range slices.Sorted(maps.Keys(all)) {
		old, now := before.Metrics[metric], after.Metrics[metric]
		unit := all[metric].Unit
		c.add(metric, unit, old.Average, now.Average, old.Unit == now.Unit && old.Missing == 0 && now.Missing == 0)
	}
	if before.Config.Active || after.Config.Active {
		c.add("http.latency.p95", "ms", before.Workload.Latency.P95, after.Workload.Latency.P95,
			before.Workload.Latency.Missing == 0 && after.Workload.Latency.Missing == 0)
		c.add("http.readiness", "ms", before.Workload.ReadyMillis, after.Workload.ReadyMillis, true)
	}
	return c
}

func (c *Comparison) warn(message string) {
	c.Compatible = false
	c.Warnings = append(c.Warnings, message)
}

func (c *Comparison) add(metric, unit string, old, now *float64, comparable bool) {
	change := Difference{Metric: metric, Unit: unit, Before: old, After: now}
	if c.Compatible && comparable && old != nil && now != nil {
		delta := *now - *old
		if finitePointers(&delta) {
			change.Delta = &delta
		}
	}
	c.Changes = append(c.Changes, change)
}
