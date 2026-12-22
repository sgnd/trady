package cli

import (
	"slices"
	"strings"
	"testing"
)

func TestCommandTableIsClean(t *testing.T) {
	for _, p := range checkTable(commands) {
		t.Error(p)
	}
}

func fixture(path, tier string, flags ...flag) *command {
	words := "trady " + path
	for _, f := range flags {
		words += " " + f.Name
		if f.Value != "" {
			words += " " + f.Value
		}
	}
	return &command{Path: path, Usage: []string{words}, Short: "Do a thing", Tier: tier, Agent: agentMayRun,
		Flags: flags, Examples: []string{"trady " + path}, run: func(call) int { return 0 }}
}

// checkTable fails on each kind of break the spec names. The checks are
// proved on broken tables, so a clean result on the real one means something.
func TestCheckTableCatches(t *testing.T) {
	cases := []struct {
		name string
		cmds []*command
		want string
	}{
		{"a verb outside the list", []*command{fixture("source delete", tierChange)}, `verb "delete" is not in trady's verb list`},
		{"a first word outside the list", []*command{fixture("project create", tierChange)}, `"project" is not a top-level name`},
		{"no tier", []*command{fixture("source add", "")}, "no tier"},
		{"a read verb as a change", []*command{fixture("source list", tierChange)}, "only looks"},
		{"a change verb as a read", []*command{fixture("source remove", tierRead)}, "changes something"},
		{"a flag with two meanings", []*command{
			fixture("clip create", tierChange, flag{"--to", "DIR", "the folder"}),
			fixture("source add", tierChange, flag{"--to", "FILE", "the file"})}, "has two meanings"},
		{"a flag missing from the usage", func() []*command {
			c := fixture("source list", tierRead, flagLimit)
			c.Usage = []string{"trady source list"}
			return []*command{c}
		}(), "usage does not show --limit"},
		{"an example with a flag it lacks", func() []*command {
			c := fixture("source list", tierRead)
			c.Examples = []string{"trady source list --limit 3"}
			return []*command{c}
		}(), "which it does not have"},
		{"listed twice", []*command{fixture("list", tierRead), fixture("list", tierRead)}, "listed twice"},
		{"a remove of many without --yes", []*command{fixture("clip remove", tierChange, flagAll)}, "needs --yes and an agent rule naming CONFIRM_REQUIRED"},
		{"a change without --dry-run", []*command{fixture("source add", tierChange)}, "changes something, so it takes --dry-run"},
		{"a change without a --dry-run example", []*command{fixture("source add", tierChange, flagDryRun)}, "no example with --dry-run"},
	}
	for _, c := range cases {
		got := strings.Join(checkTable(c.cmds), "\n")
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: problems %q, want one with %q", c.name, got, c.want)
		}
	}
}

// komandoVerbs is komando's closed verb list (its command structure spec
// v2.7, section 3.1). trady's list may hold only these.
var komandoVerbs = strings.Fields(`add create edit list show rename remove delete test check exec run raw
query shell backup restore read move link copy prune info start stop status install uninstall trust
discover get set export import update version schema doctor upload`)

func TestVerbsAreKomandos(t *testing.T) {
	for v := range verbs {
		if !slices.Contains(komandoVerbs, v) {
			t.Errorf("trady's verb %q is not in komando's list", v)
		}
	}
	for _, v := range []string{"delete", "exec"} {
		if _, ok := verbs[v]; ok {
			t.Errorf("%q is in trady's list: trady deletes no file and runs nothing on a target", v)
		}
	}
}

func TestSplitExample(t *testing.T) {
	got := splitExample(`trady moment add ep1 --title "Why the plan failed" --start 30`)
	want := []string{"trady", "moment", "add", "ep1", "--title", "Why the plan failed", "--start", "30"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}
