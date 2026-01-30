// Package version provides version information for the MESHX Manager.
package version

import (
	"fmt"
	"runtime"
)

// These variables are set at build time via -ldflags
var (
	Version   = "dev"
	Build     = "unknown"
	BuildTime = "unknown"
)

// Info contains version information.
type Info struct {
	Version   string `json:"version"`
	Build     string `json:"build"`
	BuildTime string `json:"build_time"`
	GoVersion string `json:"go_version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
}

// Get returns the current version information.
func Get() Info {
	return Info{
		Version:   Version,
		Build:     Build,
		BuildTime: BuildTime,
		GoVersion: runtime.Version(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
	}
}

// String returns a formatted version string.
func (i Info) String() string {
	return fmt.Sprintf("MESHX Manager v%s (build %s)", i.Version, i.Build)
}

// Full returns detailed version information.
func (i Info) Full() string {
	return fmt.Sprintf("MESHX Manager v%s\nBuild: %s\nBuild Time: %s\nGo: %s\nOS/Arch: %s/%s",
		i.Version, i.Build, i.BuildTime, i.GoVersion, i.OS, i.Arch)
}
