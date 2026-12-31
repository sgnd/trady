// Package cli wires trady commands (person + AI agent).
package cli

import (
	"os"

	"github.com/sgnd/trady/internal/out"
)

// Version is set at build time via -ldflags -X; versionOf fills it in for
// a `go install`.
var Version = "dev"

// Execute runs trady with os.Args[1:] and returns the process exit code.
func Execute() int {
	if len(os.Args) == 3 && os.Args[1] == workerArg {
		return runWorker(os.Args[2])
	}
	args, format, ferr := out.ParseOutputFlag(os.Args[1:])
	out.P.Version = Version
	if ferr != nil {
		return out.P.Fail(ferr)
	}
	out.P.Format = format
	return route(args)
}
