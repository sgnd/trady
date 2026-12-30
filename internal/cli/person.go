package cli

import (
	"bufio"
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

// askAtDevice writes prompt to the terminal device and reads one line. It
// says no when there is no device.
func askAtDevice(prompt string) (string, bool) {
	dev, err := openTerminalDevice()
	if err != nil {
		return "", false
	}
	defer func() { _ = dev.Close() }()
	if _, err := fmt.Fprint(dev, prompt); err != nil {
		return "", false
	}
	line, err := bufio.NewReader(io.LimitReader(dev, 256)).ReadString('\n')
	if err != nil && line == "" {
		return "", false
	}
	return strings.TrimSpace(line), true
}

// noDevice is the refusal when stdin or stderr is not a terminal and no
// terminal device can ask the person.
func noDevice(what string) *out.Error {
	return errc(codeNeedsPerson, "%s needs a person: stdin or stderr is not a terminal, and there is no terminal device to ask at", what).
		WithHint("run it in a terminal, or add --dry-run to see the steps")
}
