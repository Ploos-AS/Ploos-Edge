//go:build !linux

package host

import "context"

func Inspect(_ context.Context, path string) Report { return emptyReport(path) }

func InspectLocal(ctx context.Context, path string) Report { return Inspect(ctx, path) }
func InspectFilesystem(path string) Filesystem             { return Filesystem{Path: path} }
func ProcessCgroup() string                                { return "" }
