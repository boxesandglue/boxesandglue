// Command galley turns AsciiDoc into documents.
package main

import (
	"os"

	"github.com/dihedron/galley/cmd/galley/command"
)

func main() {
	os.Exit(command.Run(os.Args[1:], os.Stdout, os.Stderr))
}
