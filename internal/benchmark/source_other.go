//go:build !linux

package benchmark

import (
	"os"
	"time"
)

func newSampler(string, map[string]string, string) sampler              { return sampler{} }
func ValidateCgroupPath(string) bool                                    { return false }
func (sampler) take(at time.Time, _ []string, _ time.Duration) snapshot { return snapshot{at: at} }
func (sampler) limits() map[string]Limits                               { return nil }

func OpenInput(path string) (*os.File, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, invalid("expected a regular benchmark input file")
	}
	return os.Open(path)
}
