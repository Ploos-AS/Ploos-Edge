package benchmark

import (
	"maps"
	"math"
	"strconv"
	"strings"
	"time"
)

type snapshot struct {
	at       time.Time
	gauges   map[string]float64
	counters map[string]uint64
	identity map[string]uint64
	cpu      []uint64
	network  map[string][2]uint64
	metadata *RuntimeMetadata
}

type metricSpec struct {
	unit     string
	interval bool
	sum      bool
}

func metricSpecs(c Config) map[string]metricSpec {
	specs := map[string]metricSpec{
		"host.cpu": {"percent", true, false}, "host.cpuSteal": {"percent", true, false},
		"host.memoryUsed": {"MiB", false, false}, "host.memoryAvailable": {"MiB", false, false},
		"host.swapCapacity": {"MiB", false, false}, "host.swapFree": {"MiB", false, false},
		"host.swapUsed": {"MiB", false, false}, "host.swapIn": {"pages", true, true}, "host.swapOut": {"pages", true, true},
		"filesystem.capacity": {"MiB", false, false}, "filesystem.utilization": {"percent", false, false},
		"filesystem.used": {"MiB", false, false}, "filesystem.free": {"MiB", false, false},
		"filesystem.growth": {"MiB", false, false},
		"network.rx":        {"bytes/s", true, false}, "network.tx": {"bytes/s", true, false},
	}
	for _, scope := range append([]string{"cgroup"}, containerScopes(c.Containers)...) {
		specs[scope+".memory"] = metricSpec{"MiB", false, false}
		specs[scope+".memoryPeak"] = metricSpec{"MiB", false, false}
		specs[scope+".cpu"] = metricSpec{"percent-of-one-cpu", true, false}
		specs[scope+".oom"] = metricSpec{"events", true, true}
		specs[scope+".oomKills"] = metricSpec{"events", true, true}
		if scope != "cgroup" {
			specs[scope+".restarts"] = metricSpec{"events", true, true}
		}
	}
	return specs
}

func containerScopes(aliases []string) []string {
	out := make([]string, 0, len(aliases))
	for _, alias := range aliases {
		out = append(out, "container."+alias)
	}
	return out
}

func computeSample(first, previous *snapshot, current snapshot) map[string]float64 {
	out := maps.Clone(current.gauges)
	if out == nil {
		out = map[string]float64{}
	}
	if start, ok := first.gauges["filesystem.used"]; ok {
		if used, ok := out["filesystem.used"]; ok && first.identity["filesystem"] != 0 &&
			first.identity["filesystem"] == current.identity["filesystem"] &&
			first.gauges["filesystem.capacity"] == current.gauges["filesystem.capacity"] {
			out["filesystem.growth"] = used - start
		}
	}
	if previous == nil || !current.at.After(previous.at) {
		return out
	}
	seconds := current.at.Sub(previous.at).Seconds()
	if busy, steal, ok := cpuPercent(previous.cpu, current.cpu); ok {
		out["host.cpu"] = busy
		out["host.cpuSteal"] = steal
	}
	if rx, tx, ok := networkRates(previous.network, current.network, seconds); ok {
		out["network.rx"], out["network.tx"] = rx, tx
	}
	for name, v := range current.counters {
		prior, ok := previous.counters[name]
		scope, kind := splitMetric(name)
		if !ok || prior > v || previous.identity[scope] != current.identity[scope] ||
			(scope != "host" && current.identity[scope] == 0) {
			continue
		}
		diff := float64(v - prior)
		if kind == "cpu" {
			diff *= 0.0001 / seconds
		}
		out[name] = diff
	}
	// A repeated metadata snapshot cannot establish that no restart occurred.
	if previous.metadata != nil && current.metadata != nil && current.metadata.ObservedAt.After(previous.metadata.ObservedAt) {
		for alias, now := range current.metadata.Containers {
			before, found := previous.metadata.Containers[alias]
			if found && before.Restarts != nil && now.Restarts != nil && *now.Restarts >= *before.Restarts &&
				now.ImageDigest != "" && now.ImageDigest == before.ImageDigest && now.Instance != "" && now.Instance == before.Instance {
				out["container."+alias+".restarts"] = float64(*now.Restarts - *before.Restarts)
			}
		}
	}
	return out
}

func splitMetric(name string) (string, string) {
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return "", name
	}
	return name[:i], name[i+1:]
}

func cpuPercent(previous, current []uint64) (float64, float64, bool) {
	if len(previous) != 8 || len(current) != 8 {
		return 0, 0, false
	}
	var total, idle, steal float64
	for i, v := range current {
		if v < previous[i] {
			return 0, 0, false
		}
		delta := float64(v - previous[i])
		total += delta
		switch i {
		case 3, 4:
			idle += delta
		case 7:
			steal = delta
		}
	}
	if total == 0 {
		return 0, 0, false
	}
	return 100 * (total - idle - steal) / total, 100 * steal / total, true
}

func networkRates(previous, current map[string][2]uint64, seconds float64) (float64, float64, bool) {
	if len(previous) != len(current) || len(current) == 0 {
		return 0, 0, false
	}
	var rx, tx float64
	for iface, v := range current {
		old, ok := previous[iface]
		if !ok || v[0] < old[0] || v[1] < old[1] {
			return 0, 0, false
		}
		rx += float64(v[0] - old[0])
		tx += float64(v[1] - old[1])
	}
	return rx / seconds, tx / seconds, true
}

func unsigned(text string) (uint64, bool) {
	n, err := strconv.ParseUint(text, 10, 64)
	return n, err == nil
}

func values(text string, colon bool) map[string]uint64 {
	out := make(map[string]uint64)
	for line := range strings.SplitSeq(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := fields[0]
		if colon {
			name = strings.TrimSuffix(name, ":")
			if len(fields) != 3 || fields[2] != "kB" {
				continue
			}
		}
		if n, ok := unsigned(fields[1]); ok {
			out[name] = n
		}
	}
	return out
}

func setDifference(out map[string]float64, name string, stats map[string]uint64, total, available string) {
	t, ok := stats[total]
	a, known := stats[available]
	if ok && known && t >= a {
		out[name] = float64(t-a) / 1024
	}
}

func parseCPU(text string) []uint64 {
	line, _, _ := strings.Cut(text, "\n")
	fields := strings.Fields(line)
	if len(fields) < 9 || fields[0] != "cpu" {
		return nil
	}
	cpu := make([]uint64, 8)
	for i := range cpu {
		n, ok := unsigned(fields[i+1])
		if !ok {
			return nil
		}
		cpu[i] = n
	}
	return cpu
}

func parseNetwork(text string) map[string][2]uint64 {
	out := map[string][2]uint64{}
	for line := range strings.SplitSeq(text, "\n") {
		name, metrics, ok := strings.Cut(line, ":")
		name = strings.TrimSpace(name)
		if !ok || name == "" || name == "lo" {
			continue
		}
		fields := strings.Fields(metrics)
		if len(fields) != 16 {
			return nil
		}
		rx, rxOK := unsigned(fields[0])
		tx, txOK := unsigned(fields[8])
		if !rxOK || !txOK {
			return nil
		}
		out[name] = [2]uint64{rx, tx}
	}
	return out
}

type Summary struct {
	Unit    string   `json:"unit"`
	Count   int      `json:"count"`
	Missing int      `json:"missing"`
	Min     *float64 `json:"min"`
	Max     *float64 `json:"max"`
	Average *float64 `json:"average"`
	Total   *float64 `json:"total,omitempty"`
	P50     *float64 `json:"p50,omitempty"`
	P95     *float64 `json:"p95,omitempty"`
}

type accumulator struct {
	count int
	min   float64
	max   float64
	sum   float64
}

func (a *accumulator) add(v float64) {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return
	}
	if a.count == 0 {
		a.min, a.max = v, v
	}
	a.count++
	a.min, a.max, a.sum = min(a.min, v), max(a.max, v), a.sum+v
}

func (a accumulator) summary(spec metricSpec, expected int) Summary {
	s := Summary{Unit: spec.unit, Count: a.count, Missing: expected - a.count}
	if a.count > 0 {
		mean := min(a.max, max(a.min, a.sum/float64(a.count)))
		s.Min, s.Max, s.Average = &a.min, &a.max, &mean
		if spec.sum {
			s.Total = &a.sum
		}
	}
	return s
}
