// Package version is the "version" command.
package version

import (
	"github.com/dihedron/galley/internal/cli"
	"github.com/dihedron/galley/pkg/metadata"
)

// Version prints information about the application, in one line or, with
// --verbose, in full.
type Version struct {
	cli.Holder
	Verbose bool `short:"v" long:"verbose" description:"Print verbose information about the application."`
}

// Execute implements flags.Commander.
func (c *Version) Execute([]string) error {
	env, err := c.Env()
	if err != nil {
		return err
	}
	if c.Verbose {
		metadata.PrintFull(env.Stdout)
	} else {
		metadata.Print(env.Stdout)
	}
	return nil
}
