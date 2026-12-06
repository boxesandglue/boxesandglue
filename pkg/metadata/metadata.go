// Package metadata holds the build information of the command: its name,
// version, licence and the Git and Go details of the build.
package metadata

import (
	"fmt"
	"io"
	"runtime/debug"
)

// These variables are set at build time with -ldflags
// "-X github.com/dihedron/galley/pkg/metadata.Version=1.2.3"; the Makefile
// and goreleaser do it.
var (
	// Name is the name of the application.
	Name = "galley"
	// Description is a one-liner description of the application.
	Description = "AsciiDoc publishing tool and typesetting library"
	// Copyright is the copyright clause of the application.
	Copyright = "Copyright (c) 2026, Andrea Funtò"
	// License is the licence under which the code is released.
	License = "BSD-3-Clause"
	// LicenseURL is the URL at which the licence is available.
	LicenseURL = "https://opensource.org/license/bsd-3-clause"
	// Version is the version of the application.
	Version = "0.0.0"
	// BuildTime is the time at which the application was built.
	BuildTime string
	// GitTag is the Git tag of the build.
	GitTag string
	// GitBranch is the Git branch of the build.
	GitBranch string
	// GitCommit is the Git commit of the build.
	GitCommit string
	// GitTreeState is the state of the Git tree of the build.
	GitTreeState string
	// Vendor is the vendor or organisation responsible for the application.
	Vendor string
	// Maintainer is who maintains the application.
	Maintainer string

	// GoVersion, GoOS and GoArch describe the build; they are read from the
	// binary.
	GoVersion string
	GoOS      string
	GoArch    string
)

func init() {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return
	}
	GoVersion = bi.GoVersion
	for _, s := range bi.Settings {
		switch s.Key {
		case "GOOS":
			GoOS = s.Value
		case "GOARCH":
			GoArch = s.Value
		case "vcs.revision":
			if GitCommit == "" {
				GitCommit = s.Value
			}
		}
	}
}

// Print writes the one-line form.
func Print(w io.Writer) {
	_, _ = fmt.Fprintf(w, "%s v%s (%s - %s/%s) - %s - %s\n",
		Name, Version, GoVersion, GoOS, GoArch, Copyright, Description)
}

// PrintFull writes the verbose form: the application, its version, licence,
// author, and the build and packaging environment.
func PrintFull(w io.Writer) {
	row := func(label, value string) { _, _ = fmt.Fprintf(w, "  - %-18s : %s\n", label, value) }
	row("Name", Name)
	row("Description", Description)
	row("Copyright", Copyright)
	row("License", License)
	row("License URL", LicenseURL)
	row("Version", Version)
	row("Vendor", Vendor)
	row("Maintainer", Maintainer)
	row("Built on", BuildTime)
	row("Compiler", GoVersion)
	row("Operating System", GoOS)
	row("Architecture", GoArch)
	row("Git Tag", GitTag)
	row("Git Branch", GitBranch)
	row("Git Tree State", GitTreeState)
	row("Build Commit", GitCommit)
}
