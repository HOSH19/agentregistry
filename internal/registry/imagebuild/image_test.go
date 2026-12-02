package imagebuild

import (
	"errors"
	"strings"
	"testing"
)

func TestParseImageRef(t *testing.T) {
	tests := []struct {
		name     string
		ref      string
		wantName string
		wantTag  string
		wantErr  bool
	}{
		{"local registry with tag", "localhost:5001/helloagent:latest", "localhost:5001/helloagent", "latest", false},
		{"default tag", "localhost:5001/helloagent", "localhost:5001/helloagent", "latest", false},
		{"bare repo", "helloagent", "helloagent", "latest", false},
		{"bare repo with tag", "helloagent:v1.2.3", "helloagent", "v1.2.3", false},
		{"nested path", "ghcr.io/acme/team/agent:1", "ghcr.io/acme/team/agent", "1", false},
		{"docker hub user", "acme/agent:dev", "acme/agent", "dev", false},
		{"separators in path", "reg.example.com/my_agent-v2.core:tag_1", "reg.example.com/my_agent-v2.core", "tag_1", false},
		{"empty", "", "", "", true},
		{"space", "my agent:latest", "", "", true},
		{"newline", "agent:latest\n", "", "", true},
		{"shell chars", "agent;rm -rf /", "", "", true},
		{"dollar", "agent$(id)", "", "", true},
		{"digest", "localhost:5001/agent@sha256:" + strings.Repeat("a", 64), "", "", true},
		{"uppercase repo", "localhost:5001/HelloAgent", "", "", true},
		{"empty tag", "agent:", "", "", true},
		{"bad tag start", "agent:-x", "", "", true},
		{"tag too long", "agent:" + strings.Repeat("a", 129), "", "", true},
		{"leading slash", "/agent", "", "", true},
		{"double slash", "localhost:5001//agent", "", "", true},
		{"bad port", "localhost:port/agent", "", "", true},
		{"bad host", "-bad.example.com/agent", "", "", true},
		{"too long", strings.Repeat("a", 256), "", "", true},
		{"path traversal", "localhost:5001/../agent", "", "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseImageRef(tt.ref)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseImageRef(%q) error = %v, wantErr %v", tt.ref, err, tt.wantErr)
			}
			if err != nil {
				if !errors.Is(err, ErrInvalidInput) {
					t.Fatalf("error %v does not wrap ErrInvalidInput", err)
				}
				return
			}
			if got.Name != tt.wantName || got.Tag != tt.wantTag {
				t.Fatalf("ParseImageRef(%q) = %q:%q, want %q:%q", tt.ref, got.Name, got.Tag, tt.wantName, tt.wantTag)
			}
		})
	}
}
