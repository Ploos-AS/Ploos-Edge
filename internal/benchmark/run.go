package benchmark

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"time"

	"github.com/Ploos-AS/Ploos-Edge/internal/host"
)

type Runtime struct {
	Software        map[string]string `json:"softwareVersions"`
	Images          map[string]string `json:"imageDigests"`
	InitialLimits   map[string]Limits `json:"initialContainerLimits"`
	FinalLimits     map[string]Limits `json:"finalContainerLimits"`
	MetadataMissing int               `json:"metadataMissingSamples"`
	EvidenceChanged bool              `json:"evidenceChanged"`
}

type Report struct {
	SchemaVersion string               `json:"schemaVersion"`
	StartedAt     time.Time            `json:"startedAt"`
	ElapsedMillis int64                `json:"elapsedMillis"`
	SampleCount   int                  `json:"sampleCount"`
	StopReason    string               `json:"stopReason,omitempty"`
	Interrupted   bool                 `json:"interrupted"`
	Config        Config               `json:"config"`
	Host          host.Report          `json:"host"`
	Target        *host.ResourceTarget `json:"provisionalTarget"`
	Runtime       Runtime              `json:"runtime"`
	Metrics       map[string]Summary   `json:"measurements"`
	Missing       []string             `json:"missingMeasurements"`
	Workload      Workload             `json:"workload"`
	Evaluation    Evaluation           `json:"evaluation"`
}

type Options struct {
	OutputDir  string
	DiskPath   string
	Metadata   string
	Containers map[string]string
	Endpoint   *Endpoint
}

func Run(ctx context.Context, config Config, opts Options) (Report, error) {
	if err := config.Validate(); err != nil {
		return Report{}, err
	}
	if opts.DiskPath == "" || len(opts.DiskPath) > 4096 || config.Active != (opts.Endpoint != nil) ||
		(opts.Endpoint != nil && config.EndpointFingerprint != opts.Endpoint.Fingerprint()) ||
		config.Metadata != (opts.Metadata != "") || len(opts.Containers) != len(config.Containers) {
		return Report{}, invalid("benchmark options do not match the approved configuration")
	}
	for _, alias := range config.Containers {
		if !ValidateCgroupPath(opts.Containers[alias]) {
			return Report{}, invalid("select a cgroup v2 container path below /sys/fs/cgroup")
		}
	}
	if opts.OutputDir != "" {
		if err := validateOutputDir(opts.OutputDir); err != nil {
			return Report{}, err
		}
	}
	h := host.InspectLocal(ctx, opts.DiskPath)
	h.Filesystem.Path = ""
	source := newSampler(opts.DiskPath, opts.Containers, opts.Metadata)
	return run(ctx, config, h, source, opts.Endpoint), nil
}

type sampleSource interface {
	take(time.Time, []string, time.Duration) snapshot
	limits() map[string]Limits
}

func run(ctx context.Context, config Config, h host.Report, source sampleSource, endpoint *Endpoint) Report {
	r := Report{
		SchemaVersion: SchemaVersion, Config: config, Host: h,
		Runtime: Runtime{Software: map[string]string{}, Images: map[string]string{}, InitialLimits: source.limits()},
		Metrics: map[string]Summary{}, Missing: []string{},
	}
	if target, ok := host.TargetForProfile(config.ResourceProfile); ok {
		r.Target = &target
	}
	duration := time.Duration(config.DurationMillis) * time.Millisecond
	interval := time.Duration(config.IntervalMillis) * time.Millisecond
	specs := metricSpecs(config)
	stats := make(map[string]accumulator, len(specs))
	r.StartedAt = time.Now()
	deadline := r.StartedAt.Add(duration)
	window, cancel := context.WithDeadline(ctx, deadline)
	defer cancel()
	var first, previous *snapshot
	measure := func(at time.Time) {
		current := source.take(at, config.Containers, max(5*time.Second, 2*interval))
		if first == nil {
			first = &current
		}
		for metric, reading := range computeSample(first, previous, current) {
			if _, known := specs[metric]; known {
				a := stats[metric]
				a.add(reading)
				stats[metric] = a
			}
		}
		if config.Active {
			r.StopReason = safetyStop(current, config.Budget)
			if r.StopReason != "" {
				cancel()
			}
		}
		previous = &current
		r.SampleCount++
		if meta := current.metadata; meta != nil {
			r.recordMetadata(*meta)
		} else if config.Metadata {
			r.Runtime.MetadataMissing++
		}
	}
	if ctx.Err() == nil {
		measure(r.StartedAt)
	}
	work := make(chan Workload, 1)
	go func() { work <- executeWorkload(window, r.StartedAt, config, endpoint) }()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
collect:
	for {
		select {
		case <-window.Done():
			break collect
		case <-ticker.C:
			at := time.Now()
			if !at.Before(deadline) || ctx.Err() != nil {
				break collect
			}
			if r.SampleCount < maxSamples-1 {
				measure(at)
			}
		}
	}
	r.Interrupted = ctx.Err() != nil
	if !r.Interrupted && r.StopReason == "" {
		measure(time.Now())
	}
	r.ElapsedMillis = time.Since(r.StartedAt).Milliseconds()
	cancel()
	r.Workload = <-work
	r.Runtime.FinalLimits = source.limits()
	r.Runtime.EvidenceChanged = r.Runtime.EvidenceChanged || !reflect.DeepEqual(r.Runtime.InitialLimits, r.Runtime.FinalLimits)
	for name, spec := range specs {
		expected := r.SampleCount
		if spec.interval {
			expected = max(0, expected-1)
		}
		summary := stats[name].summary(spec, expected)
		r.Metrics[name] = summary
		if summary.Count == 0 || summary.Missing > 0 {
			r.Missing = append(r.Missing, name)
		}
	}
	if r.Runtime.MetadataMissing > 0 {
		r.Missing = append(r.Missing, "runtime.metadata")
	}
	if config.Active && r.Workload.Latency.Count == 0 {
		r.Missing = append(r.Missing, "http.latency")
	}
	if config.Active && (readinessScenario(config.Scenario)) && r.Workload.ReadyMillis == nil {
		r.Missing = append(r.Missing, "http.readiness")
	}
	slices.Sort(r.Missing)
	r.Evaluation = evaluate(r)
	r.StartedAt = r.StartedAt.UTC()
	return r
}

func (r *Report) recordMetadata(meta RuntimeMetadata) {
	for key, value := range meta.Software {
		if previous, ok := r.Runtime.Software[key]; ok && previous != value {
			r.Runtime.EvidenceChanged = true
		}
	}
	maps.Copy(r.Runtime.Software, meta.Software)
	for alias, container := range meta.Containers {
		if container.ImageDigest == "" {
			continue
		}
		if previous, ok := r.Runtime.Images[alias]; ok && previous != container.ImageDigest {
			r.Runtime.EvidenceChanged = true
		}
		r.Runtime.Images[alias] = container.ImageDigest
	}
}

func safetyStop(current snapshot, budget Budget) string {
	for _, floor := range []struct {
		metric string
		limit  *float64
	}{
		{"host.memoryAvailable", budget.MinAvailableMiB},
		{"filesystem.free", budget.MinFreeDiskMiB},
	} {
		if floor.limit == nil {
			continue
		}
		value, ok := current.gauges[floor.metric]
		if !ok || value < *floor.limit {
			return "active workload stopped: safety floor unavailable or crossed for " + floor.metric
		}
	}
	return ""
}
