//go:build linux

package benchmark

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Ploos-AS/Ploos-Edge/internal/host"
)

const cgroup2Magic = 0x63677270

func newSampler(disk string, selection map[string]string, metadata string) sampler {
	return sampler{disk, host.ProcessCgroup(), selection, metadata, readKernel}
}

func OpenInput(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, invalid("could not open a benchmark input")
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, invalid("expected a regular benchmark input file")
	}
	return file, nil
}

func readKernel(path string) string {
	file, err := OpenInput(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	const limit = 256 << 10
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || len(data) > limit {
		return ""
	}
	return string(data)
}

func ValidateCgroupPath(path string) bool {
	return len(path) <= 4096 && filepath.Clean(path) == path && strings.HasPrefix(path, "/sys/fs/cgroup/")
}

func cgroupInode(path string) uint64 {
	var fs syscall.Statfs_t
	var info syscall.Stat_t
	if path == "" || syscall.Statfs(path, &fs) != nil || fs.Type != cgroup2Magic ||
		syscall.Stat(path, &info) != nil || info.Mode&syscall.S_IFMT != syscall.S_IFDIR {
		return 0
	}
	return info.Ino
}

func (s sampler) take(at time.Time, aliases []string, metadataMaxAge time.Duration) snapshot {
	result := snapshot{
		at: at, gauges: map[string]float64{}, counters: map[string]uint64{}, identity: map[string]uint64{},
		cpu: parseCPU(s.read("/proc/stat")), network: parseNetwork(s.read("/proc/net/dev")),
	}
	memory := values(s.read("/proc/meminfo"), true)
	setDifference(result.gauges, "host.memoryUsed", memory, "MemTotal", "MemAvailable")
	setDifference(result.gauges, "host.swapUsed", memory, "SwapTotal", "SwapFree")
	if free, ok := memory["MemAvailable"]; ok {
		result.gauges["host.memoryAvailable"] = float64(free) / 1024
	}
	vm := values(s.read("/proc/vmstat"), false)
	for source, metric := range map[string]string{"pswpin": "host.swapIn", "pswpout": "host.swapOut"} {
		if n, ok := vm[source]; ok {
			result.counters[metric] = n
		}
	}
	fs := host.InspectFilesystem(s.disk)
	if fs.FreeBytes != nil {
		result.gauges["filesystem.free"] = float64(*fs.FreeBytes) / (1 << 20)
	}
	if fs.UsedBytes != nil {
		result.gauges["filesystem.used"] = float64(*fs.UsedBytes) / (1 << 20)
	}
	s.sampleCgroup(&result, "cgroup", s.cgroup)
	for alias, path := range s.groups {
		s.sampleCgroup(&result, "container."+alias, path)
	}
	if s.metadata != "" {
		if file, err := OpenInput(s.metadata); err == nil {
			meta, err := readMetadata(file, aliases)
			file.Close()
			age := at.Sub(meta.ObservedAt)
			if err == nil && age >= 0 && age <= metadataMaxAge {
				result.metadata = &meta
			}
		}
	}
	return result
}

func (s sampler) sampleCgroup(result *snapshot, scope, path string) {
	if inode := cgroupInode(path); inode != 0 {
		result.identity[scope] = inode
	} else {
		return
	}
	for name, file := range map[string]string{"memory": "memory.current", "memoryPeak": "memory.peak"} {
		if n, ok := unsigned(strings.TrimSpace(s.read(filepath.Join(path, file)))); ok {
			result.gauges[scope+"."+name] = float64(n) / (1 << 20)
		}
	}
	if n, ok := values(s.read(filepath.Join(path, "cpu.stat")), false)["usage_usec"]; ok {
		result.counters[scope+".cpu"] = n
	}
	events := values(s.read(filepath.Join(path, "memory.events")), false)
	for name, event := range map[string]string{"oom": "oom", "oomKills": "oom_kill"} {
		if n, ok := events[event]; ok {
			result.counters[scope+"."+name] = n
		}
	}
}

func (s sampler) limits() map[string]Limits {
	out := make(map[string]Limits, len(s.groups))
	for alias, path := range s.groups {
		var limit Limits
		if cgroupInode(path) != 0 {
			if n, ok := unsigned(strings.TrimSpace(s.read(filepath.Join(path, "memory.max")))); ok {
				mib := float64(n) / (1 << 20)
				limit.MemoryMiB = &mib
			}
			fields := strings.Fields(s.read(filepath.Join(path, "cpu.max")))
			if len(fields) == 2 {
				quota, quotaOK := unsigned(fields[0])
				period, periodOK := unsigned(fields[1])
				if quotaOK && periodOK && period > 0 {
					millis := float64(quota) * 1000 / float64(period)
					limit.CPU = &millis
				}
			}
		}
		out[alias] = limit
	}
	return out
}
