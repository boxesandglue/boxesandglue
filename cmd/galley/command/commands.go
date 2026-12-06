// Package command is the command line of galley: the root commands and the
// function that runs them and turns the outcome into an exit code.
package command

import (
	"errors"
	"fmt"
	"io"
	"log/slog"

	"github.com/jessevdk/go-flags"

	"github.com/dihedron/galley/internal/cli"
	"github.com/dihedron/galley/internal/command/renderer"
	"github.com/dihedron/galley/internal/command/style"
	"github.com/dihedron/galley/internal/command/version"
	"github.com/dihedron/galley/internal/renderers"
)

// Exit codes (specification FR-31).
const (
	ExitOK      = 0
	ExitFailure = 1
	ExitUsage   = 2
)

// Commands is the set of root commands, in the form <object> <verb>.
type Commands struct {
	Version  version.Version   `command:"version" alias:"v" description:"Print program version information."`
	Renderer renderer.Renderer `command:"renderer" description:"The output formats: list, show."`
	Style    style.Style       `command:"style" description:"Styles of the output formats: dump the default one, check yours."`
}

// Run runs the command line args (without the program name) with the
// built-in renderers and returns the exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	reg, err := renderers.New()
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "galley: %v\n", err)
		return ExitFailure
	}
	return RunWith(args, &cli.Env{Registry: reg, Stdout: stdout, Stderr: stderr})
}

// RunWith is Run with the environment given: tests use it with fake
// renderers. Diagnostics and logs go to standard error only (FR-32).
func RunWith(args []string, env *cli.Env) int {
	slog.SetDefault(slog.New(slog.NewTextHandler(env.Stderr, nil)))
	var options Commands
	parser := flags.NewParser(&options, flags.HelpFlag|flags.PassDoubleDash)
	parser.CommandHandler = func(cmd flags.Commander, args []string) error {
		if cmd == nil {
			return nil
		}
		if c, ok := cmd.(interface{ SetEnv(*cli.Env) }); ok {
			c.SetEnv(env)
		}
		return cmd.Execute(args)
	}
	if _, err := parser.ParseArgs(args); err != nil {
		var fe *flags.Error
		if errors.As(err, &fe) {
			if fe.Type == flags.ErrHelp {
				_, _ = fmt.Fprintln(env.Stdout, fe.Message)
				return ExitOK
			}
			_, _ = fmt.Fprintf(env.Stderr, "galley: %v\n", fe.Message)
			return ExitUsage
		}
		_, _ = fmt.Fprintf(env.Stderr, "galley: %v\n", err)
		return ExitFailure
	}
	return ExitOK
}
