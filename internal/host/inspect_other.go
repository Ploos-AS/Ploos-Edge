//go:build !linux

package host

import "context"

func Inspect(_ context.Context, path string) Report { return emptyReport(path) }
