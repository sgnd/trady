package cli

import (
	"fmt"
	"strings"

	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/store"
)

// schemaEntry is what `trady schema` says about one command: the table row
// with the type, verb and komando class that its path gives.
type schemaEntry struct {
	Path     string   `json:"path"`
	Type     string   `json:"type,omitempty"`
	Verb     string   `json:"verb"`
	Class    string   `json:"class"`
	Tier     string   `json:"tier"`
	Agent    string   `json:"agent"`
	Short    string   `json:"short"`
	Usage    []string `json:"usage"`
	Flags    []flag   `json:"flags"`
	Engines  []string `json:"engines,omitempty"`
	Batch    int      `json:"batch"`
	Examples []string `json:"examples"`
	// Experimental says what CI does not check of the command on a system.
	Experimental string `json:"experimental,omitempty"`
}

func entryOf(c *command) schemaEntry {
	typ, v := c.words()
	flags := c.Flags
	if flags == nil {
		flags = []flag{}
	}
	return schemaEntry{
		Path: c.Path, Type: typ, Verb: v, Class: verbs[v].class, Tier: c.Tier, Agent: c.Agent,
		Short: c.Short, Usage: c.Usage, Flags: flags, Engines: c.Engines, Batch: 1, Examples: c.Examples,
		Experimental: c.Experimental,
	}
}

// schemaData is the whole contract: every command, the global flags, the
// exit codes, the error codes and the version of the store.
type schemaData struct {
	Contract     int           `json:"contract"`
	StoreVersion int           `json:"store_version"`
	Commands     []schemaEntry `json:"commands"`
	GlobalFlags  []flag        `json:"global_flags"`
	ExitCodes    any           `json:"exit_codes"`
	Errors       []errorCode   `json:"errors"`
}

func (d schemaData) Text() string {
	var b strings.Builder
	width := screenWidth()
	for _, c := range d.Commands {
		for _, u := range c.Usage {
			b.WriteString(wrap(u, fmt.Sprintf("%-7s ", c.Tier), strings.Repeat(" ", 12), width) + "\n")
		}
	}
	b.WriteString("\nGlobal flags:\n")
	writeFlags(&b, d.GlobalFlags, width)
	b.WriteString("\nExit codes:\n")
	for _, e := range out.ExitCodes {
		b.WriteString(wrap(e.Meaning, fmt.Sprintf("  %d  ", e.Exit), strings.Repeat(" ", 5), width) + "\n")
	}
	b.WriteString("\nError codes:\n")
	for _, e := range d.Errors {
		b.WriteString(wrap(e.Meaning, fmt.Sprintf("  %-24s %d  ", e.Code, e.Exit), strings.Repeat(" ", 30), width) + "\n")
	}
	fmt.Fprintf(&b, "\nStore version %d, output contract %d.", d.StoreVersion, d.Contract)
	return b.String()
}

// schemaPart is the schema of the commands that some words name.
type schemaPart struct {
	Commands []schemaEntry `json:"commands"`
}

func (d schemaPart) Text() string {
	var b strings.Builder
	for i, c := range d.Commands {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(commandHelp{c}.Text())
	}
	return b.String()
}

func cmdSchema(c call) int {
	if len(c.pos) == 0 {
		d := schemaData{Contract: out.Contract, StoreVersion: store.Version, GlobalFlags: globalFlags,
			ExitCodes: out.ExitCodes, Errors: errorCodes}
		for _, cmd := range commands {
			d.Commands = append(d.Commands, entryOf(cmd))
		}
		out.P.Print(d)
		return 0
	}
	prefix := strings.Join(c.pos, " ")
	var d schemaPart
	for _, cmd := range commands {
		if cmd.Path == prefix || strings.HasPrefix(cmd.Path, prefix+" ") {
			d.Commands = append(d.Commands, entryOf(cmd))
		}
	}
	if len(d.Commands) == 0 {
		return c.fail(c.usage("no command %q", prefix).WithHint("see every command with `trady schema`"))
	}
	out.P.Print(d)
	return 0
}
