//go:build linux

package host

import (
	"math"
	"path/filepath"
	"slices"
	"strings"
)

func inspectCgroup(r *Report, read fileReader) {
	mount, group, version := cgroupLocation(read)
	if version != 0 {
		r.CgroupVersion = value(version)
	}
	// A namespaced subtree may look like a root mount but expose limit files.
	// Its hidden ancestors cannot be included in a complete effective budget.
	if mount == "" || read.text(filepath.Join(mount, "cpu.max")) != "" ||
		read.text(filepath.Join(mount, "memory.max")) != "" {
		clearEffective(r)
		return
	}
	// Root has no cpu.max or memory.max. Walk every visible non-root ancestor,
	// including parents with stricter limits or memory shared with siblings.
	cpu, ram := r.EffectiveCPUMillis != nil, r.EffectiveMemoryBytes != nil
	headroom := r.EffectiveAvailable != nil
	for dir := filepath.Join(mount, group); dir != mount; dir = filepath.Dir(dir) {
		controllers, readable := read(filepath.Join(filepath.Dir(dir), "cgroup.subtree_control"))
		enabled := strings.Fields(controllers)
		quotaText := read.text(filepath.Join(dir, "cpu.max"))
		quota, cpuOK := cpuQuota(quotaText)
		r.EffectiveCPUMillis = minimum(r.EffectiveCPUMillis, quota)
		cpu = cpu && (cpuOK || (quotaText == "" && readable && !slices.Contains(enabled, "cpu")))
		limitText := read.text(filepath.Join(dir, "memory.max"))
		limit, memOK := memoryLimit(limitText)
		ram = ram && (memOK || (limitText == "" && readable && !slices.Contains(enabled, "memory")))
		if limit != nil {
			r.EffectiveMemoryBytes = minimum(r.EffectiveMemoryBytes, limit)
			if used := number(read.text(filepath.Join(dir, "memory.current"))); used != nil {
				r.EffectiveAvailable = minimum(r.EffectiveAvailable, value(max(0, *limit-*used)))
			} else {
				headroom = false
			}
		}
	}
	if !cpu {
		r.EffectiveCPUMillis = nil
	}
	if !ram {
		r.EffectiveMemoryBytes = nil
		r.EffectiveAvailable = nil
	}
	if !headroom {
		r.EffectiveAvailable = nil
	}
	if cpu && ram {
		r.CgroupScope = Available
	}
}

func clearEffective(r *Report) {
	r.EffectiveCPUMillis = nil
	r.EffectiveMemoryBytes = nil
	r.EffectiveAvailable = nil
}

func cpuQuota(raw string) (*int64, bool) {
	fields := strings.Fields(raw)
	if len(fields) != 2 {
		return nil, false
	}
	period := number(fields[1])
	if period == nil || *period == 0 {
		return nil, false
	}
	if fields[0] == "max" {
		return nil, true
	}
	quota := number(fields[0])
	if quota == nil || *quota > math.MaxInt64/1000 {
		return nil, false
	}
	return value(*quota * 1000 / *period), true
}

func memoryLimit(raw string) (*int64, bool) {
	if strings.TrimSpace(raw) == "max" {
		return nil, true
	}
	limit := number(raw)
	return limit, limit != nil
}

// ProcessCgroup returns the visible unified cgroup directory for this process.
func ProcessCgroup() string {
	mount, group, _ := cgroupLocation(readBounded)
	if mount == "" {
		return ""
	}
	return filepath.Join(mount, group)
}

func cgroupLocation(read fileReader) (string, string, int) {
	membership := strings.TrimSpace(read.text("/proc/self/cgroup"))
	var group string
	for _, line := range strings.Split(membership, "\n") {
		if path, ok := strings.CutPrefix(line, "0::"); ok {
			group = path
			break
		}
	}
	if group == "" {
		if membership != "" {
			return "", "", 1
		}
		return "", "", 0
	}
	if len(group) > 4096 || strings.Count(group, "/") > 128 || !filepath.IsAbs(group) || filepath.Clean(group) != group {
		return "", "", 2
	}
	var mount string
	hybrid := false
	for _, line := range strings.Split(read.text("/proc/self/mountinfo"), "\n") {
		before, after, ok := strings.Cut(line, " - ")
		fields, fs := strings.Fields(before), strings.Fields(after)
		if !ok || len(fields) < 6 || len(fs) < 3 {
			continue
		}
		if fs[0] == "cgroup" {
			hybrid = true
		}
		if fs[0] == "cgroup2" && fields[3] == "/" && filepath.IsAbs(fields[4]) &&
			filepath.Clean(fields[4]) == fields[4] && !strings.Contains(fields[4], `\`) {
			mount = fields[4]
		}
	}
	if hybrid {
		return "", "", 2
	}
	return mount, group, 2
}
