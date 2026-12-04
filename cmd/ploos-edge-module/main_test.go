package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	root := "../../"
	valid := root + "examples/modules/awareness.yaml"
	invalid := root + "internal/manifest/testdata/invalid/unknown-version.yaml"
	for _, tc := range []struct {
		name        string
		args        []string
		code        int
		out, stderr string
	}{
		{"help", []string{"--help"}, 0, "Usage:", ""},
		{"usage", []string{"validate"}, 2, "", "Usage:"},
		{"unknown operation", []string{"install", valid}, 2, "", "Usage:"},
		{"valid example", []string{"validate", valid}, 0, "non-installable example", ""},
		{"mixed files", []string{"validate", invalid, valid}, 1, "ploos.awareness", "/schemaVersion"},
		{"directory", []string{"validate", root}, 1, "", "regular manifest file"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := run(tc.args, &out, &stderr)
			if code != tc.code || !matches(out.String(), tc.out) || !matches(stderr.String(), tc.stderr) {
				t.Fatalf("got exit %d, stdout %q, stderr %q", code, &out, &stderr)
			}
		})
	}
}

func matches(got, expected string) bool {
	if expected == "" {
		return got == ""
	}
	return strings.Contains(got, expected)
}
