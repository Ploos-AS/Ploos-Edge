package benchmark

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Ploos-AS/Ploos-Edge/internal/host"
)

func ReadConfig(path string) (Config, error) {
	file, err := OpenInput(path)
	if err != nil { return Config{}, err }
	defer file.Close()
	var config Config
	if err := decode(file, &config, 64<<10); err != nil { return Config{}, err }
	return config, config.Validate()
}

func WriteReport(dir string, report Report) (string, error) {
	if err := validateOutputDir(dir); err != nil { return "", err }
	raw, err := EncodeReport(report)
	if err != nil { return "", err }
	name := "ploos-benchmark-" + report.StartedAt.UTC().Format("20060102T150405Z") + ".json"
	target := filepath.Join(dir, name)
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil { return "", invalid("could not create report in output directory") }
	if _, err := f.Write(raw); err != nil { f.Close(); os.Remove(target); return "", err }
	if err := f.Sync(); err != nil { f.Close(); os.Remove(target); return "", err }
	if err := f.Close(); err != nil { os.Remove(target); return "", err }
	return target, nil
}

func validateOutputDir(path string) error {
	if len(path) > 4096 { return invalid("output path too long") }
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 { return invalid("output directory must exist and be a directory") }
	return nil
}

func ReadReport(path string) (Report, error) {
	f, err := OpenInput(path); if err != nil { return Report{}, err }; defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxReport+1))
	if err != nil { return Report{}, invalid("could not read report") }
	return ValidateReport(raw)
}

func WriteJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w); enc.SetIndent("", "  "); return enc.Encode(v)
}

func HumanReport(w io.Writer, r Report) error {
	_, err := fmt.Fprintf(w, "Benchmark %s: %s, %d samples over %d ms\n", r.Config.Scenario, r.Evaluation.Status, r.SampleCount, r.ElapsedMillis)
	for _, key := range slices.Sorted(func() map[string]bool { m:=map[string]bool{}; for k:=range r.Metrics { m[k]=true }; return m }()) {
		s:=r.Metrics[key]
		if s.Average == nil { fmt.Fprintf(w, "%s: unknown (%d missing)\n",key,s.Missing); continue }
		fmt.Fprintf(w,"%s: min %.2f, avg %.2f, max %.2f %s (%d samples, %d missing)\n",key,*s.Min,*s.Average,*s.Max,s.Unit,s.Count,s.Missing)
	}
	for _, finding := range r.Evaluation.Findings { fmt.Fprintf(w,"Finding: %s\n",finding) }
	fmt.Fprintln(w,"Measured observations do not alone establish workload qualification.")
	return err
}

func CompareJSON(w io.Writer, a,b Report) error { return WriteJSON(w, Compare(a,b)) }

func RunObservation(ctx context.Context, c Config, disk, metadata string, groups map[string]string) (Report,error) {
	h:=host.InspectLocal(ctx,disk); h.Filesystem.Path=""
	return run(ctx,c,h,newSampler(disk,groups,metadata),nil),nil
}

func finite(v *float64) bool { return v==nil || (!math.IsInf(*v,0)&&!math.IsNaN(*v)) }
func sameHostClass(a,b Report) bool { return a.Host.Architecture!=nil && b.Host.Architecture!=nil && *a.Host.Architecture==*b.Host.Architecture && strings.TrimSpace(a.Host.OSVersionValue())==strings.TrimSpace(b.Host.OSVersionValue()) }
func duration(d int64) time.Duration { return time.Duration(d)*time.Millisecond }
