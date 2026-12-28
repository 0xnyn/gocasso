package version

import (
	"runtime/debug"
	"testing"
)

func TestResolve(t *testing.T) {
	t.Parallel()

	vcs := func(modified string) []debug.BuildSetting {
		return []debug.BuildSetting{
			{Key: "vcs.revision", Value: "abc123"},
			{Key: "vcs.time", Value: "2026-01-02T03:04:05Z"},
			{Key: "vcs.modified", Value: modified},
		}
	}

	tests := map[string]struct {
		injected Info
		build    *debug.BuildInfo
		want     Info
	}{
		"release build uses linker values": {
			injected: Info{Version: "1.2.3", Commit: "fff", Date: "2026-05-06T00:00:00Z"},
			build:    &debug.BuildInfo{Main: debug.Module{Version: "v9.9.9"}, Settings: vcs("true")},
			want:     Info{Version: "1.2.3", Commit: "fff", Date: "2026-05-06T00:00:00Z"},
		},
		"partly injected values are not mixed with build info": {
			injected: Info{Version: "1.2.3"},
			build:    &debug.BuildInfo{Main: debug.Module{Version: "v9.9.9"}, Settings: vcs("false")},
			want:     Info{Version: "1.2.3", Commit: "unknown", Date: "unknown"},
		},
		"go install of a tag has a version and no commit": {
			build: &debug.BuildInfo{Main: debug.Module{Version: "v0.1.0"}},
			want:  Info{Version: "0.1.0", Commit: "unknown", Date: "unknown"},
		},
		"local build has a commit": {
			build: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}, Settings: vcs("false")},
			want:  Info{Version: "dev", Commit: "abc123", Date: "2026-01-02T03:04:05Z"},
		},
		"uncommitted changes are marked": {
			build: &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}, Settings: vcs("true")},
			want:  Info{Version: "dev", Commit: "abc123 (modified)", Date: "2026-01-02T03:04:05Z"},
		},
		"no information at all": {
			want: Info{Version: "dev", Commit: "unknown", Date: "unknown"},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := resolve(tt.injected, tt.build); got != tt.want {
				t.Errorf("resolve() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestGetHasNoEmptyField(t *testing.T) {
	t.Parallel()

	got := Get()
	for name, value := range map[string]string{
		"Version":   got.Version,
		"Commit":    got.Commit,
		"Date":      got.Date,
		"GoVersion": got.GoVersion,
		"Platform":  got.Platform,
	} {
		if value == "" {
			t.Errorf("%s is empty", name)
		}
	}
}
