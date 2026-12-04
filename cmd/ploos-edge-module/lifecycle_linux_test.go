package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/Ploos-AS/Ploos-Edge/internal/lifecycle"
)

func stateDirectory(t *testing.T, fixture string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if fixture != "" {
		data, err := os.ReadFile(filepath.Join(fixture, "modules-state.json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "modules-state.json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLifecycleCommands(t *testing.T) {
	root := "../../internal/lifecycle/testdata/"
	stateDir := stateDirectory(t, root+"valid-state")
	invalidDir := stateDirectory(t, root+"invalid")
	for _, tc := range []struct {
		name        string
		args        []string
		code        int
		out, stderr string
	}{
		{"list installed", []string{"list-installed", "--state-dir", stateDir}, 0,
			"demo.library\t1.2.0\tdesired=installed\tobserved=installed", ""},
		{"inspect", []string{"inspect-state", "--state-dir", stateDir, "demo.library"}, 0, "\"installedVersion\": \"1.2.0\"", ""},
		{"validate", []string{"validate-state", "--state-dir", stateDir}, 0, "valid inventory: 1 installed modules", ""},
		{"invalid inventory", []string{"validate-state", "--state-dir", invalidDir}, 1, "", "duplicate JSON key"},
		{"export", []string{"export-state", "--state-dir", stateDir}, 0, "\"revision\": 2", ""},
		{"illustrative", []string{"plan", "--dir", "../../examples/modules", "--state-dir", stateDirectory(t, ""), "--site", root + "site.json", "install", "ploos.signage"},
			1, "", "illustrative and non-installable"},
		{"no apply", []string{"apply"}, 2, "", "Usage:"},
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

func TestBlockedLifecyclePlanJSONDoesNotWriteState(t *testing.T) {
	root := "../../internal/lifecycle/testdata/"
	stateDir := stateDirectory(t, "")
	args := []string{"plan", "--dir", root + "catalog", "--state-dir", stateDir, "--site", root + "site.json", "--json", "install", "demo.library"}
	var out, stderr bytes.Buffer
	code := run(args, &out, &stderr)
	if code != 1 || !matches(stderr.String(), "plan blocked") {
		t.Fatalf("unexpected behavior: %d, %s", code, &stderr)
	}
	var plan lifecycle.Plan
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil || len(plan.Blockers) != 1 ||
		plan.Before.Desired != lifecycle.Available || plan.After.Observed != lifecycle.Installed || plan.Data.Policy != "preserve" {
		t.Fatalf("unexpected plan: %+v, %v", plan, err)
	}
	if _, err := os.Stat(filepath.Join(stateDir, "modules-state.json")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("planning wrote the state file: %v", err)
	}
	again := append([]string{}, args[:len(args)-3]...)
	again = append(again, args[len(args)-2:]...)
	out.Reset()
	stderr.Reset()
	if code := run(again, &out, &stderr); code != 1 ||
		!matches(out.String(), "Backup required: no") || !matches(out.String(), "1. verify-artifacts") ||
		!matches(out.String(), "Approval required") {
		t.Fatalf("unexpected human plan: %d, %s", code, &out)
	}
}
