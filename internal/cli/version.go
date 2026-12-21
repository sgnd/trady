package cli

import (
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
