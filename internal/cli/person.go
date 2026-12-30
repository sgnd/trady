package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/sgnd/trady/internal/out"
)

// personPhrase is what a person types at the terminal device to go on.
const personPhrase = "yes"

// hasAgentSignal says whether the caller is an AI agent by its environment
// (out.AgentSignal), not only by stdin or stderr. An MCP call replaces it.
var hasAgentSignal = func() bool { return out.AgentSignal(os.LookupEnv) }

// openTerminalDevice opens the terminal of this session (/dev/tty, or
// CONIN$ and CONOUT$ on Windows), so a person who runs trady from a script
// or with piped input can still answer. Tests replace it.
var openTerminalDevice = openTTY

// Why askAtDevice has no answer.
var (
	errNoDevice = errors.New("there is no terminal device to ask at")
	errNoAnswer = errors.New("there was no answer at the terminal")
)

// askAtDevice writes prompt to the terminal device and reads one line. Its
// error is errNoDevice or errNoAnswer.
func askAtDevice(prompt string) (string, error) {
	dev, err := openTerminalDevice()
	if err != nil {
		return "", errNoDevice
	}
	defer func() { _ = dev.Close() }()
	if _, err := fmt.Fprint(dev, prompt); err != nil {
		return "", errNoAnswer
	}
	line, err := bufio.NewReader(io.LimitReader(dev, 256)).ReadString('\n')
	if err != nil && line == "" {
		return "", errNoAnswer
	}
	return strings.TrimSpace(line), nil
}

// notAsked is the refusal when stdin or stderr is not a terminal and
// askAtDevice got no answer; why is its error.
func notAsked(what string, why error) *out.Error {
	return errc(codeNeedsPerson, "%s needs a person: stdin or stderr is not a terminal, and %v", what, why).
		WithHint("run it in a terminal, or add --dry-run to see the steps")
}
