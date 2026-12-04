package main

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/Ploos-AS/Ploos-Edge/internal/registry"
)

func TestRegistryCommands(t *testing.T) {
	reference := "../../examples/modules"
	catalog := "../../internal/registry/testdata"
	for _, tc := range []struct {
		name        string
		args        []string
		code        int
		out, stderr string
	}{
		{"list filter", []string{"list", "--dir", reference, "--category", "knowledge"}, 0,
			"ploos.knowledge\t0.1.0\tknowledge\tillustrative\tinstallable=false\n", ""},
		{"inspect", []string{"inspect", "--dir", reference, "ploos.awareness", "0.1.0"}, 0, "\"installable\": false", ""},
		{"versions", []string{"versions", "--dir", catalog + "/catalog-a", "--dir", catalog + "/catalog-b", "demo.library"},
			0, "demo.library\t1.10.0", ""},
		{"compatible illustrative", []string{"check-compatibility", "--dir", reference, "--arch", "linux/amd64", "--platform", "0.1.0", "ploos.awareness"},
			0, "installable=false", ""},
		{"incompatible platform", []string{"check-compatibility", "--dir", reference, "--arch", "linux/amd64", "--platform", "0.0.1", "ploos.awareness"},
			1, "", "requires platform"},
		{"resolve illustrative", []string{"resolve", "--dir", reference, "--arch", "linux/amd64", "--platform", "0.1.0", "ploos.awareness"},
			1, "", "non-installable"},
		{"resolve release", []string{"resolve", "--dir", catalog + "/catalog-a", "--dir", catalog + "/catalog-b", "--arch", "linux/amd64", "--platform", "2.0.0", "demo.automation"},
			0, "demo.library\t1.10.0", ""},
		{"validate reference", []string{"validate-registry", "--dir", reference}, 0, "valid registry: 3 module versions", ""},
		{"validate cyclic", []string{"validate-registry", "--dir", catalog + "/invalid/cycle"}, 1, "", "dependency cycle"},
		{"missing flags", []string{"list"}, 2, "", "Usage:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, stderr bytes.Buffer
			code := run(tc.args, &out, &stderr)
			if code != tc.code || !matches(out.String(), tc.out) || !matches(stderr.String(), tc.stderr) {
				t.Fatalf("got exit %d, stdout %q, stderr %q", code, &out, &stderr)
			}
			if tc.name == "list filter" && out.String() != tc.out {
				t.Fatalf("filtered list contains other categories: %s", &out)
			}
		})
	}
}

func TestRegistryExport(t *testing.T) {
	var out, stderr bytes.Buffer
	args := []string{"export", "--dir", "../../examples/modules"}
	if code := run(args, &out, &stderr); code != 0 {
		t.Fatalf("export failed (%d): %s", code, &stderr)
	}
	var payload registry.Export
	if err := json.Unmarshal(out.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, entry := range payload.Modules {
		ids = append(ids, entry.ID)
		if entry.Installable || len(entry.SHA256) != 64 || !strings.Contains(string(entry.Manifest), "\"metadata\"") {
			t.Fatalf("unexpected example entry %s", entry.ID)
		}
	}
	if payload.SchemaVersion != "0.1" || !slices.Equal(ids, []string{"ploos.awareness", "ploos.knowledge", "ploos.signage"}) {
		t.Fatalf("unexpected export schema or IDs: %s, %v", payload.SchemaVersion, ids)
	}
}
