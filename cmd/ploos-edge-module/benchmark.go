package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/Ploos-AS/Ploos-Edge/internal/benchmark"
)

const benchmarkUsage = `Usage: ploos-edge-module benchmark run --config FILE [--disk-path PATH] [--json] [--output-dir DIR]
                                  [--metadata FILE] [--cgroup ALIAS=PATH ...]
                                  [--approve-workload --endpoint URL [--authority HOST] [--ca FILE]]
       ploos-edge-module benchmark fingerprint --endpoint URL [--authority HOST] [--ca FILE]
       ploos-edge-module benchmark compare [--json] BEFORE AFTER`

func runBenchmark(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprintln(stdout, benchmarkUsage)
		return 0
	}
	if len(args) == 0 {
		fmt.Fprintln(stderr, benchmarkUsage)
		return 2
	}
	flags := flag.NewFlagSet("benchmark "+args[0], flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprintln(stderr, benchmarkUsage) }
	var configPath, disk, metadata, output, raw, authority, ca string
	var approved, asJSON bool
	groups := map[string]string{}
	switch args[0] {
	case "run":
		flags.StringVar(&configPath, "config", "", "scenario JSON")
		flags.StringVar(&disk, "disk-path", "", "local filesystem path")
		flags.StringVar(&metadata, "metadata", "", "sanitized runtime snapshot")
		flags.StringVar(&output, "output-dir", "", "existing report directory")
		flags.BoolVar(&approved, "approve-workload", false, "approve GETs to an isolated synthetic fixture")
		flags.Func("cgroup", "explicit cgroup v2 alias and path", func(value string) error {
			alias, path, ok := strings.Cut(value, "=")
			if _, exists := groups[alias]; !ok || alias == "" || path == "" || exists {
				return fmt.Errorf("expected unique ALIAS=PATH")
			}
			groups[alias] = path
			return nil
		})
	case "compare", "fingerprint":
	default:
		flags.Usage()
		return 2
	}
	if args[0] != "compare" {
		flags.StringVar(&raw, "endpoint", "", "numeric loopback fixture URL")
		flags.StringVar(&authority, "authority", "", "optional synthetic Host and TLS name")
		flags.StringVar(&ca, "ca", "", "optional PEM CA file")
	}
	if args[0] != "fingerprint" {
		flags.BoolVar(&asJSON, "json", false, "render versioned JSON")
	}
	if err := flags.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if args[0] == "compare" {
		if flags.NArg() != 2 {
			flags.Usage()
			return 2
		}
		return benchmarkResult(stderr, compareBenchmarks(stdout, flags.Arg(0), flags.Arg(1), asJSON))
	}
	if flags.NArg() != 0 || (raw == "" && (authority != "" || ca != "")) ||
		(args[0] == "fingerprint" && raw == "") ||
		(args[0] == "run" && (configPath == "" || approved != (raw != ""))) {
		flags.Usage()
		return 2
	}
	var endpoint *benchmark.Endpoint
	if raw != "" {
		var err error
		endpoint, err = benchmarkEndpoint(raw, authority, ca)
		if err != nil {
			return benchmarkResult(stderr, err)
		}
	}
	if args[0] == "fingerprint" {
		_, err := fmt.Fprintln(stdout, endpoint.Fingerprint())
		return benchmarkResult(stderr, err)
	}
	config, err := benchmark.ReadConfig(configPath)
	if err != nil {
		return benchmarkResult(stderr, err)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	report, err := benchmark.Run(ctx, config, benchmark.Options{
		DiskPath: dataPath(disk), Metadata: metadata, Containers: groups, Endpoint: endpoint, OutputDir: output,
	})
	if err != nil {
		return benchmarkResult(stderr, err)
	}
	if output != "" {
		path, err := benchmark.WriteReport(output, report)
		if err != nil {
			return benchmarkResult(stderr, err)
		}
		fmt.Fprintf(stderr, "Report saved to %q\n", path)
	}
	if asJSON {
		var data []byte
		data, err = benchmark.EncodeReport(report)
		if err == nil {
			_, err = stdout.Write(data)
		}
	} else {
		err = benchmark.HumanReport(stdout, report)
	}
	if err != nil {
		return benchmarkResult(stderr, err)
	}
	if report.Interrupted {
		return 130
	}
	return 0
}

func benchmarkEndpoint(raw, authority, ca string) (*benchmark.Endpoint, error) {
	var pem []byte
	if ca != "" {
		file, err := benchmark.OpenInput(ca)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		const limit = 64 << 10
		pem, err = io.ReadAll(io.LimitReader(file, limit+1))
		if err != nil || len(pem) == 0 || len(pem) > limit {
			return nil, fmt.Errorf("expected a nonempty CA file up to 64 KiB")
		}
	}
	return benchmark.NewEndpoint(raw, authority, pem)
}

func compareBenchmarks(w io.Writer, before, after string, asJSON bool) error {
	a, err := benchmark.ReadReport(before)
	if err != nil {
		return err
	}
	b, err := benchmark.ReadReport(after)
	if err != nil {
		return err
	}
	comparison := benchmark.Compare(a, b)
	if asJSON {
		return benchmark.WriteJSON(w, comparison)
	}
	return benchmark.HumanComparison(w, comparison)
}

func benchmarkResult(stderr io.Writer, err error) int {
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}
