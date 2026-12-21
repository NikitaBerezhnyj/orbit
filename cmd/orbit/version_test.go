package main

import (
	"runtime/debug"
	"testing"
)

func TestResolveVersion(t *testing.T) {
	installed := &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}}
	local := &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}
	tests := []struct {
		name, ldflags string
		info          *debug.BuildInfo
		want          string
	}{
		{"go install", "dev", installed, "v1.2.3"},
		{"local build", "dev", local, "dev"},
		{"no build info", "dev", nil, "dev"},
		{"release ldflags", "v0.9.0", installed, "v0.9.0"},
	}
	for _, tt := range tests {
		if got := resolveVersion(tt.ldflags, tt.info); got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, got, tt.want)
		}
	}
}
