package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/store"
)

// paths is every command path in the table.
func paths() []string {
	var got []string
	for _, c := range commands {
		got = append(got, c.Path)
	}
	slices.Sort(got)
	return got
}

var commandLine = regexp.MustCompile("(?m)^[-|] *`trady ([a-z-]+(?: [a-z-]+){0,2})")

// listedCommands reads the command paths a document lists in its
// "## Commands" section, one per line as "- `trady PATH ...`" or a table
// row "| `trady PATH ...` |".
func listedCommands(t *testing.T, file string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", file))
	if err != nil {
		t.Fatal(err)
	}
	body := string(b)
	i := strings.Index(body, "\n## Commands\n")
	if i < 0 {
		t.Fatalf("%s has no \"## Commands\" section", file)
	}
	rest := body[i+len("\n## Commands\n"):]
	if j := strings.Index(rest, "\n## "); j >= 0 {
		rest = rest[:j]
	}
	var got []string
	for _, m := range commandLine.FindAllStringSubmatch(rest, -1) {
		// the longest path the line names, as the router reads it
		cmd, _ := lookup(strings.Fields(m[1]))
		if cmd == nil {
			got = append(got, m[1])
			continue
		}
		got = append(got, cmd.Path)
	}
	if len(got) == 0 {
		t.Fatalf("%s: no command lines in its Commands section", file)
	}
	return got
}

func checkSameCommands(t *testing.T, file string) {
	t.Helper()
	got := listedCommands(t, file)
	slices.Sort(got)
	got = slices.Compact(got)
	want := paths()
	for _, w := range want {
		if !slices.Contains(got, w) {
			t.Errorf("%s does not list `trady %s`, but the binary has it", file, w)
		}
	}
	for _, g := range got {
		if !slices.Contains(want, g) {
			t.Errorf("%s lists `trady %s`, but the binary has no such command", file, g)
		}
	}
}

func TestReadmeMatchesSchema(t *testing.T)     { checkSameCommands(t, "README.md") }
func TestSkillListsEveryCommand(t *testing.T)  { checkSameCommands(t, "skills/trady/SKILL.md") }
func TestAgentsListsEveryCommand(t *testing.T) { checkSameCommands(t, "AGENTS.md") }

// The skill tells an agent what a refused file and a scoring run again
// mean: the error code of source add and the field of moment create.
func TestSkillNamesTheFileAndClipRecordAnswers(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "skills", "trady", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []string{codeFileUnsupported, "clip_records_dropped"} {
		if !strings.Contains(string(b), w) {
			t.Errorf("SKILL.md does not name %s", w)
		}
	}
}

// trady schema prints the whole contract: every command with its tier and
// agent rule, the global flags, the exit codes, the error codes and the
// store version.
func TestSchemaPrintsTheContract(t *testing.T) {
	code, env := trady(t, "schema")
	d := dataOf(env)
	if code != 0 || d["store_version"] != float64(store.Version) || d["contract"] != float64(out.Contract) {
		t.Fatalf("exit %d, %v", code, d)
	}
	cmds, _ := d["commands"].([]any)
	var got []string
	for _, c := range cmds {
		m := c.(map[string]any)
		got = append(got, m["path"].(string))
		for _, k := range []string{"verb", "class", "tier", "agent", "short", "usage", "flags", "batch", "examples"} {
			if _, ok := m[k]; !ok {
				t.Errorf("%s: schema has no %q", m["path"], k)
			}
		}
	}
	slices.Sort(got)
	if !slices.Equal(got, paths()) {
		t.Errorf("schema lists %v, the table %v", got, paths())
	}
	if e, _ := d["errors"].([]any); len(e) != len(errorCodes) {
		t.Errorf("schema lists %d error codes, the catalogue %d", len(e), len(errorCodes))
	}
	if x, _ := d["exit_codes"].([]any); len(x) != len(out.ExitCodes) {
		t.Errorf("schema lists %d exit codes, want %d", len(x), len(out.ExitCodes))
	}
}

// The schema tells an agent before it runs that removing more than 3
// moments at once needs --yes, and which code it gets without.
func TestSchemaSaysARemoveOfManyNeedsYes(t *testing.T) {
	code, env := trady(t, "schema", "moment", "remove")
	d := dataOf(env)
	cmds, _ := d["commands"].([]any)
	if code != 0 || len(cmds) != 1 {
		t.Fatalf("schema moment remove: exit %d, %v", code, env)
	}
	c := cmds[0].(map[string]any)
	if agent, _ := c["agent"].(string); !strings.Contains(agent, "--yes") || !strings.Contains(agent, codeConfirmRequired) {
		t.Errorf("agent rule %q", c["agent"])
	}
	flags, _ := c["flags"].([]any)
	if !slices.ContainsFunc(flags, func(f any) bool { return f.(map[string]any)["name"] == "--yes" }) {
		t.Errorf("flags %v: no --yes", flags)
	}
	_, env = trady(t, "schema")
	errs, _ := dataOf(env)["errors"].([]any)
	if !slices.ContainsFunc(errs, func(e any) bool {
		m := e.(map[string]any)
		return m["code"] == codeConfirmRequired && m["exit"] == float64(out.ExitPolicy)
	}) {
		t.Errorf("schema errors have no %s with exit 6", codeConfirmRequired)
	}
}

func TestSchemaOfSomeCommands(t *testing.T) {
	code, env := trady(t, "schema", "moment", "add")
	cmds, _ := dataOf(env)["commands"].([]any)
	if code != 0 || len(cmds) != 1 || cmds[0].(map[string]any)["tier"] != tierChange {
		t.Fatalf("schema moment add: exit %d, %v", code, env)
	}
	_, env = trady(t, "schema", "moment")
	if cmds, _ := dataOf(env)["commands"].([]any); len(cmds) != 4 {
		t.Errorf("schema moment: %d commands, want 4", len(cmds))
	}
	if code, _ := trady(t, "schema", "project"); code != out.ExitUsage {
		t.Errorf("schema of a removed command: exit %d, want 2", code)
	}
}

// schema and --help say what CI checks of the long run on Windows and what
// it checks on Linux only, as plain facts.
var stateWord = regexp.MustCompile(`(?i)\b(experimental|yet)\b`)

func TestSchemaSaysWhatCIChecksOnWindows(t *testing.T) {
	for _, path := range [][]string{{"clip", "create"}, {"transcript", "create"}} {
		_, env := trady(t, append([]string{"schema"}, path...)...)
		cmds, _ := dataOf(env)["commands"].([]any)
		if e, _ := cmds[0].(map[string]any)["experimental"].(string); !strings.Contains(e, "on Windows, CI tests the long run's worker") || stateWord.MatchString(e) {
			t.Errorf("schema %v: experimental %q", path, e)
		}
		_, stdout, _ := tradyText(t, append(path, "--help")...)
		if !strings.Contains(stdout, "Note: on Windows, CI tests the long run's worker") || stateWord.MatchString(stdout) {
			t.Errorf("%v --help:\n%s", path, stdout)
		}
	}
}
