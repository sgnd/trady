package ci

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// repoFile reads a file at the top of the repository.
func repoFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// archives are the archives `make dist` builds for goos, read from
// PLATFORMS in the Makefile.
func archives(t *testing.T, goos string) []string {
	t.Helper()
	m := regexp.MustCompile(`(?m)^PLATFORMS \?= (.+)$`).FindStringSubmatch(repoFile(t, "Makefile"))
	if m == nil {
		t.Fatal("Makefile has no PLATFORMS line")
	}
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	var got []string
	for _, p := range strings.Fields(m[1]) {
		if g, arch, _ := strings.Cut(p, "/"); g == goos {
			got = append(got, "trady_"+goos+"_"+arch+ext)
		}
	}
	if len(got) == 0 {
		t.Fatalf("PLATFORMS builds no %s archive", goos)
	}
	return got
}

// Every way to install that the release workflow keeps up to date is named
// in the README, in the install guide and in install.sh's answer on
// Windows, with every Windows archive. The README named only the amd64
// zip and no Scoop after both had shipped.
func TestInstallDocsNameEveryWay(t *testing.T) {
	yml := releaseYML(t)
	brew := "brew install sgnd/tap/trady"
	scoop := []string{"scoop bucket add sgnd https://github.com/sgnd/scoop-bucket", "scoop install sgnd/trady"}
	if !strings.Contains(yml, "sgnd/homebrew-tap") || !strings.Contains(yml, "sgnd/scoop-bucket") {
		t.Fatal("release.yml no longer writes to sgnd/homebrew-tap and sgnd/scoop-bucket; change this test with it")
	}
	want := map[string][]string{
		"README.md":                {brew},
		"docs/features/install.md": {brew},
		"install.sh":               nil,
	}
	for file, lines := range want {
		lines = append(append(lines, scoop...), archives(t, "windows")...)
		body := repoFile(t, file)
		for _, l := range lines {
			if !strings.Contains(body, l) {
				t.Errorf("%s does not name %q", file, l)
			}
		}
	}
	// the agent skill sets trady up for a person too, so it names each way;
	// the archives are for a person who downloads by hand
	skill := repoFile(t, "skills/trady/SKILL.md")
	for _, l := range append([]string{brew, "install.sh"}, scoop...) {
		if !strings.Contains(skill, l) {
			t.Errorf("skills/trady/SKILL.md does not name %q", l)
		}
	}
}

// A Mac without Homebrew has a way in: the README and the install guide
// name install.sh and every macOS archive, with the quarantine step a
// browser download needs. The download page once showed macOS only brew.
func TestInstallDocsGiveMacOSAWayWithoutHomebrew(t *testing.T) {
	if !strings.Contains(repoFile(t, "docs/features/install.md"), "does not print `OK`, stop") {
		t.Error("docs/features/install.md does not say to stop when the checksum fails")
	}
	for _, file := range []string{"README.md", "docs/features/install.md"} {
		body := repoFile(t, file)
		for _, l := range append(archives(t, "darwin"), "install.sh", "xattr -d com.apple.quarantine") {
			if !strings.Contains(body, l) {
				t.Errorf("%s does not name %q", file, l)
			}
		}
	}
}

// stateWords are the words that hedge about what trady does today. Docs
// say what ships; a part that does not ship yet says "Coming soon".
var stateWords = regexp.MustCompile(`(?i)\b(planned|not yet|yet|so far|untested|experimental|early access|early|when available|beta|preview|in testing|sample|example|for now)\b`)

// The docs a user reads now carry no hedging word. CHANGELOG.md (history)
// and the dated security review are left out: they describe a past state.
func TestDocsUseNoStateWords(t *testing.T) {
	files := []string{"README.md", "CONTRIBUTING.md", "SECURITY.md", "AGENTS.md", "skills/trady/SKILL.md", "docs/plan.md"}
	more, err := filepath.Glob(filepath.Join("..", "..", "docs", "features", "*.md"))
	if err != nil || len(more) == 0 {
		t.Fatalf("docs/features: %v", err)
	}
	for _, m := range more {
		files = append(files, filepath.ToSlash(strings.TrimPrefix(m, filepath.Join("..", "..")+string(filepath.Separator))))
	}
	for _, f := range files {
		for i, line := range strings.Split(repoFile(t, f), "\n") {
			if w := stateWords.FindString(line); w != "" {
				t.Errorf("%s:%d says %q; write what ships, or \"Coming soon\"", f, i+1, w)
			}
		}
	}
}

// install.sh ends by printing the version as text: its output is often
// not a terminal, where trady prints JSON unless -o says otherwise.
func TestInstallScriptPrintsTheVersionAsText(t *testing.T) {
	lines := strings.Split(strings.TrimSpace(repoFile(t, "install.sh")), "\n")
	if last := lines[len(lines)-1]; last != `"$dir/trady" version -o text` {
		t.Errorf("install.sh ends with %q", last)
	}
}

// The README's quick start says that its first command makes the store,
// whose key goes to the macOS Keychain, and how to choose another key
// before it: a newcomer whose Keychain did not answer met
// STORE_KEY_FAILED with no word of it on the page.
func TestQuickStartNamesTheStoreKey(t *testing.T) {
	_, quick, ok := strings.Cut(repoFile(t, "README.md"), "## Quick start\n")
	if !ok {
		t.Fatal("README.md has no Quick start")
	}
	quick, _, _ = strings.Cut(quick, "\n## ")
	for _, w := range []string{"Keychain", "STORE_KEY_FAILED", "TRADY_KEYCHAIN=off", "TRADY_VAULT_PASS", "store.key"} {
		if !strings.Contains(quick, w) {
			t.Errorf("the quick start does not name %s", w)
		}
	}
}

// The captions guide shows how to use a larger model, step by step, and
// how a transcript picks its model.
func TestCaptionsDocShowsALargerModel(t *testing.T) {
	doc := repoFile(t, "docs/features/captions.md")
	for _, size := range []string{"487601967 bytes", "1533763059 bytes"} {
		if !strings.Contains(doc, size) {
			t.Errorf("captions.md does not give the size %s", size)
		}
	}
	_, section, ok := strings.Cut(doc, "### A larger model\n")
	if !ok {
		t.Fatal("docs/features/captions.md has no section A larger model")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	for _, w := range []string{"resolve/main/ggml-small.bin", "trady model install small --from", "export TRADY_WHISPER_MODEL=", "trady model list", "`custom`"} {
		if !strings.Contains(section, w) {
			t.Errorf("the larger-model section lacks %q", w)
		}
	}
}

// Kiro's command line reads .agents/skills only from 3.7.1, so the README
// says the version where it names that folder's readers.
func TestReadmeNamesKirosVersion(t *testing.T) {
	if body := strings.Join(strings.Fields(repoFile(t, "README.md")), " "); !strings.Contains(body, "Kiro's command line from 3.7.1") {
		t.Error("README.md does not say from which version Kiro's command line reads .agents/skills")
	}
}

// The go install line in the README and the install guide builds the
// program of this module: its path is go.mod's module and the folder of
// package main, and both say that no release checksum is checked.
func TestGoInstallLineMatchesGoMod(t *testing.T) {
	m := regexp.MustCompile(`(?m)^module (\S+)$`).FindStringSubmatch(repoFile(t, "go.mod"))
	if m == nil {
		t.Fatal("go.mod has no module line")
	}
	if !strings.Contains(repoFile(t, "cmd/trady/main.go"), "package main") {
		t.Fatal("cmd/trady is not the program")
	}
	want := m[1] + "/cmd/trady@latest"
	line := regexp.MustCompile(`(?m)^go install (\S+)$`)
	for _, file := range []string{"README.md", "docs/features/install.md"} {
		body := repoFile(t, file)
		found := line.FindAllStringSubmatch(body, -1)
		if len(found) == 0 {
			t.Errorf("%s has no go install line", file)
		}
		for _, f := range found {
			if f[1] != want {
				t.Errorf("%s installs %s, want %s", file, f[1], want)
			}
		}
		if !strings.Contains(strings.Join(strings.Fields(body), " "), "does not check a release's `checksums.txt`") {
			t.Errorf("%s does not say what go install leaves out", file)
		}
	}
}

// The skill's header follows the Agent Skills format
// (agentskills.io/specification), so a directory that reads the file from
// the repository can list it: the name is its folder's, and the
// description is one plain line of at most 1024 characters.
func TestSkillHeaderFollowsTheFormat(t *testing.T) {
	parts := strings.SplitN(repoFile(t, "skills/trady/SKILL.md"), "---\n", 3)
	if len(parts) != 3 || parts[0] != "" {
		t.Fatal("SKILL.md does not start with a header")
	}
	fields := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(parts[1]), "\n") {
		k, v, ok := strings.Cut(line, ": ")
		if !ok || strings.Contains(v, ": ") || strings.Contains(v, " #") {
			t.Errorf("the header line %q is not a plain key: value", line)
		}
		fields[k] = v
	}
	if fields["name"] != "trady" {
		t.Errorf("name %q, want the folder's, trady", fields["name"])
	}
	if d := fields["description"]; d == "" || len([]rune(d)) > 1024 {
		t.Errorf("a description of %d characters", len([]rune(d)))
	}
	if fields["license"] != "AGPL-3.0-only" {
		t.Errorf("license %q", fields["license"])
	}
}
