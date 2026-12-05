package lifecycle

import (
	"strings"
	"testing"
)

func TestReadSiteProfileLabels(t *testing.T) {
	const base = `{"architecture":"linux/arm64","platformVersion":"0.1.0","capacity":{"cpuMillis":500,"memoryMiB":256,"storageMiB":1024}`
	tests := []struct {
		name    string
		fields  string
		wantErr string
	}{
		{name: "legacy"},
		{name: "local", fields: `,"deploymentProfile":"local","resourceProfile":"plus"`},
		{name: "VPS", fields: `,"deploymentProfile":"vps","resourceProfile":"extreme-lite"`},
		{name: "hybrid", fields: `,"deploymentProfile":"hybrid","resourceProfile":"lite"`},
		{name: "capacity independent", fields: `,"resourceProfile":"local-reference"`},
		{name: "environment independent", fields: `,"deploymentProfile":"vps"`},
		{name: "standard", fields: `,"resourceProfile":"standard"`},
		{name: "bad environment", fields: `,"deploymentProfile":"arm64"`, wantErr: "invalid deploymentProfile"},
		{name: "bad tier", fields: `,"resourceProfile":"business"`, wantErr: "invalid resourceProfile"},
		{name: "bad type", fields: `,"resourceProfile":512`, wantErr: "unexpected fields or types"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			site, err := ReadSite(strings.NewReader(base + tt.fields + "}"))
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("expected %q, got %v", tt.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if site.Architecture != "linux/arm64" || site.Capacity != (Resources{CPU: 500, Memory: 256, Storage: 1024}) {
				t.Fatalf("target or capacity changed: %+v", site)
			}
		})
	}
}
