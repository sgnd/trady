package cli

import (
	"regexp"
	"runtime/debug"

	"github.com/sgnd/trady/internal/out"
)

type versionData struct {
	Version string `json:"version"`
}

func (v versionData) Text() string { return "trady " + v.Version }

func cmdVersion(c call) int {
	if err := c.want(); err != nil {
		return c.fail(err)
	}
	out.P.Print(versionData{Version: Version})
	return 0
}

// releaseVersion is a release's tag: not (devel), and not the version Go
// makes up for a commit or a changed checkout.
var releaseVersion = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$`)

// versionOf is the version set at build time, or, for a program built by
// `go install MODULE@vX.Y.Z`, which sets none, the module's.
func versionOf(set, module string) string {
	if set == "dev" && releaseVersion.MatchString(module) {
		return module
	}
	return set
}

func init() {
	if bi, ok := debug.ReadBuildInfo(); ok {
		Version = versionOf(Version, bi.Main.Version)
	}
}
