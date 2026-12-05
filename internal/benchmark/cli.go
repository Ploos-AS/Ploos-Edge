package benchmark

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func ReadConfig(path string) (Config, error) {
	file, err := OpenInput(path)
	if err != nil {
		return Config{}, err
	}
	defer file.Close()
	var config Config
	if err := decode(file, &config, 64<<10); err != nil {
		return Config{}, err
	}
	return config, config.Validate()
}

func WriteReport(dir string, report Report) (string, error) {
	if err := validateOutputDir(dir); err != nil {
		return "", err
	}
	raw, err := EncodeReport(report)
	if err != nil {
		return "", err
	}
	name := "ploos-benchmark-" + report.StartedAt.UTC().Format("20060102T150405.000000000Z") + ".json"
	target := filepath.Join(dir, name)
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", invalid("could not create report in output directory")
	}
	if _, err := f.Write(raw); err != nil {
		f.Close()
		os.Remove(target)
		return "", err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(target)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(target)
		return "", err
	}
	return target, nil
}

func validateOutputDir(path string) error {
	if len(path) > 4096 {
		return invalid("output path too long")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return invalid("output directory must exist and be a directory")
	}
	return nil
}

func ReadReport(path string) (Report, error) {
	f, err := OpenInput(path)
	if err != nil {
		return Report{}, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxReport+1))
	if err != nil {
		return Report{}, invalid("could not read report")
	}
	return ValidateReport(raw)
}

func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func HumanReport(w io.Writer, r Report) error {
	var out strings.Builder
	fmt.Fprintf(&out, "Benchmark %s: %s, %d samples over %d ms\n", r.Config.Scenario, r.Evaluation.Status, r.SampleCount, r.ElapsedMillis)
	for _, key := range slices.Sorted(maps.Keys(r.Metrics)) {
		s := r.Metrics[key]
		if s.Average == nil {
			fmt.Fprintf(&out, "%s: unknown (%d missing)\n", key, s.Missing)
			continue
		}
		fmt.Fprintf(&out, "%s: min %.2f, avg %.2f, max %.2f %s (%d samples, %d missing)\n", key, *s.Min, *s.Average, *s.Max, s.Unit, s.Count, s.Missing)
	}
	fmt.Fprintf(&out, "Host: %v %v, %v, kernel %v; effective CPU %v millicores, RAM %v bytes\n",
		display(r.Host.OS), display(r.Host.OSVersion), display(r.Host.Architecture), display(r.Host.Kernel),
		display(r.Host.EffectiveCPUMillis), display(r.Host.EffectiveMemoryBytes))
	if r.Target != nil {
		fmt.Fprintf(&out, "Provisional target: %s (%d MiB RAM, %d GiB disk)\n", r.Target.Profile, r.Target.MemoryMiB, r.Target.DiskGiB)
	}
	for _, scope := range slices.Sorted(maps.Keys(r.Runtime.FinalLimits)) {
		limit := r.Runtime.FinalLimits[scope]
		fmt.Fprintf(&out, "%s limits: CPU %s millicores, memory %s MiB\n", scope,
			displayLimit(limit.CPU, limit.CPUUnlimited), displayLimit(limit.MemoryMiB, limit.MemoryUnlimited))
	}
	if r.Config.Active {
		fmt.Fprintf(&out, "HTTP responses: %d/%d successful, p95 %s ms, readiness %s ms\n",
			r.Workload.Successes, r.Workload.Attempts, metricValue(r.Workload.Latency.P95), metricValue(r.Workload.ReadyMillis))
	}
	for _, finding := range r.Evaluation.Findings {
		fmt.Fprintf(&out, "Finding: %s\n", finding)
	}
	fmt.Fprintln(&out, "Measured observations do not alone establish workload qualification.")
	_, err := io.WriteString(w, out.String())
	return err
}

func sameHostClass(a, b Report) bool {
	return sameKnown(a.Host.Architecture, b.Host.Architecture) &&
		sameKnown(a.Host.OS, b.Host.OS) && sameKnown(a.Host.OSVersion, b.Host.OSVersion) &&
		sameKnown(a.Host.Kernel, b.Host.Kernel)
}

func sameKnown[T comparable](a, b *T) bool { return a != nil && b != nil && *a == *b }

func HumanComparison(w io.Writer, comparison Comparison) error {
	var out strings.Builder
	fmt.Fprintf(&out, "Comparable benchmark settings: %t\n", comparison.Compatible)
	for _, warning := range comparison.Warnings {
		fmt.Fprintf(&out, "Warning: %s\n", warning)
	}
	for _, change := range comparison.Changes {
		fmt.Fprintf(&out, "%s (%s): %s → %s (change %s)\n", change.Metric, change.Unit,
			metricValue(change.Before), metricValue(change.After), metricValue(change.Delta))
	}
	_, err := io.WriteString(w, out.String())
	return err
}

func metricValue(value *float64) string {
	if value == nil {
		return "unknown"
	}
	return fmt.Sprintf("%.2f", *value)
}

func display[T any](value *T) any {
	if value == nil {
		return "unknown"
	}
	return *value
}

func displayLimit(value *float64, unlimited bool) string {
	if unlimited {
		return "unlimited at this level"
	}
	return metricValue(value)
}
