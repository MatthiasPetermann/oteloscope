// Package buildinfo exposes the version of the running binary.
package buildinfo

import (
	"runtime"
	"runtime/debug"
	"strings"
)

// Version is set at build time from the git tag:
// go build -ldflags "-X oteloscope/internal/buildinfo.Version=$(git describe --tags --always --dirty)".
var Version = "dev"

// Info describes how the binary was built.
type Info struct {
	Version string
	Commit  string // short commit hash, "+dirty" appended for modified trees; "—" if unknown
	Built   string // commit time; "—" if unknown
	Go      string
}

// Read collects the version information embedded in the binary.
func Read() Info {
	in := Info{Version: Version, Go: strings.TrimPrefix(runtime.Version(), "go")}
	if bi, ok := debug.ReadBuildInfo(); ok {
		dirty := false
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				in.Commit = s.Value
				if len(in.Commit) > 9 {
					in.Commit = in.Commit[:9]
				}
			case "vcs.time":
				in.Built = s.Value
			case "vcs.modified":
				dirty = s.Value == "true"
			}
		}
		if dirty && in.Commit != "" {
			in.Commit += "+dirty"
		}
	}
	if in.Commit == "" {
		in.Commit = "—"
	}
	if in.Built == "" {
		in.Built = "—"
	}
	return in
}
