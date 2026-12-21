// Package run keeps the files of trady's long runs on this computer: the
// run ID, the folder under TRADY_HOME/runs, the log the worker writes, the
// locks that say a worker is alive and that let one heavy run work at a
// time, and the start and stop of the worker process. What a run does and
// how it ended is its record in the sealed store (package inventory).
package run

import (
	"crypto/rand"
	"encoding/base32"
	"regexp"
	"strings"
)

var idShape = regexp.MustCompile(`^[a-z2-7]{52}$`)

var encoding = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewID makes a run ID: 256 bits from crypto/rand as lowercase base32
// without padding, 52 letters.
func NewID() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return strings.ToLower(encoding.EncodeToString(b[:])), nil
}

// ValidID says whether id has the shape NewID makes. Every ID is checked
// with it before it names a folder.
func ValidID(id string) bool { return idShape.MatchString(id) }
