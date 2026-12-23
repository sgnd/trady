package ci

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// releaseYML is the release workflow.
func releaseYML(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// stepScript returns the run block of the step named name in yml.
func stepScript(t *testing.T, yml, name string) string {
	t.Helper()
	lines := strings.Split(yml, "\n")
	for i, l := range lines {
		if strings.TrimSpace(l) != "- name: "+name {
			continue
		}
		for j := i + 1; j < len(lines); j++ {
			r := lines[j]
			if strings.TrimSpace(r) == "run: |" {
				indent := r[:strings.Index(r, "run")] + "  "
				var out []string
				for _, b := range lines[j+1:] {
					if strings.TrimSpace(b) != "" && !strings.HasPrefix(b, indent) {
						break
					}
					out = append(out, strings.TrimPrefix(b, indent))
				}
				return strings.Join(out, "\n")
			}
			if strings.HasPrefix(strings.TrimSpace(r), "- ") {
				break
			}
		}
	}
	t.Fatalf("no step %q with a run block in release.yml", name)
	return ""
}

// publish runs the publish step for tag in a repository that holds tags,
// with a fake gh and the shell options GitHub uses, and returns the
// arguments gh got and what the step wrote to GITHUB_OUTPUT.
func publish(t *testing.T, tag, prerelease string, tags ...string) (args, output string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	repo, bin := t.TempDir(), t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, b)
		}
	}
	git("init", "-q")
	git("-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "made-up")
	for _, tg := range tags {
		git("tag", tg)
	}
	got := filepath.Join(bin, "args")
	fake := "#!/bin/sh\nprintf '%s\\n' \"$@\" >" + got + "\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(bin, "output")
	cmd := exec.Command("bash", "-eo", "pipefail", "-c", stepScript(t, releaseYML(t), "Publish the release"))
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "GITHUB_REF_NAME="+tag, "GITHUB_OUTPUT="+out, "PRERELEASE="+prerelease)
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("publish step: %v: %s", err, b)
	}
	a, err := os.ReadFile(got)
	if err != nil {
		t.Fatal(err)
	}
	o, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	return string(a), string(o)
}

// Only the highest version becomes the latest release, and only then does
// the step tell the Homebrew and Scoop steps to run: a patch for an older
// line or a pre-release does not become what install.sh, brew or Scoop
// installs.
func TestOnlyTheHighestTagIsLatest(t *testing.T) {
	tags := []string{"v0.9.0", "v1.0.0", "v1.0.1", "v1.10.0", "v1.9.0", "v1.11.0-rc.1"}
	for tag, want := range map[string]string{"v1.10.0": "true", "v1.0.1": "false", "v1.9.0": "false"} {
		args, output := publish(t, tag, "false", tags...)
		if args != "release\nedit\n"+tag+"\n--draft=false\n--latest="+want+"\n" {
			t.Errorf("%s: gh got %q, want --latest=%s", tag, args, want)
		}
		if output != "latest="+want+"\n" {
			t.Errorf("%s: GITHUB_OUTPUT is %q, want latest=%s", tag, output, want)
		}
	}
	args, output := publish(t, "v1.11.0-rc.1", "true", tags...)
	if args != "release\nedit\nv1.11.0-rc.1\n--draft=false\n--prerelease\n--latest=false\n" || output != "latest=false\n" {
		t.Errorf("pre-release: gh got %q, GITHUB_OUTPUT %q", args, output)
	}
}

// The Homebrew step runs only on the latest release, and two release runs
// never overlap, so an older tag never overwrites the formula.
func TestTheFormulaFollowsOnlyTheLatestRelease(t *testing.T) {
	yml := releaseYML(t)
	if !strings.Contains(yml, "      - name: Update the Homebrew formula\n        if: steps.publish.outputs.latest == 'true'\n") {
		t.Error("the Homebrew step does not wait for latest=true from the publish step")
	}
	if !strings.Contains(yml, "\nconcurrency:\n  group: release\n  cancel-in-progress: false\n") {
		t.Error("release.yml has no concurrency group that queues runs")
	}
}

// runStep runs the run block of the release step named name in dir, with
// the shell options GitHub uses and env added, and returns its output and
// whether it passed.
func runStep(t *testing.T, name, dir string, env ...string) (string, bool) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	cmd := exec.Command("bash", "-eo", "pipefail", "-c", stepScript(t, releaseYML(t), name))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), append([]string{"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null"}, env...)...)
	b, err := cmd.CombinedOutput()
	return string(b), err == nil
}

// The release job checks the tag and its commit before it builds the release archives:
// both checks come before setup-go and the first build step.
func TestTheTagChecksComeFirst(t *testing.T) {
	yml := releaseYML(t)
	job := yml[strings.Index(yml, "\n  release:\n"):]
	order := []string{"- name: Check the tag\n", "- uses: actions/checkout@", "- name: Check the tag is on main\n", "- uses: actions/setup-go@"}
	last := -1
	for _, s := range order {
		i := strings.Index(job, s)
		if i <= last {
			t.Fatalf("the release job does not run %q in the order %q", s, order)
		}
		last = i
	}
}

// Only vX.Y.Z and vX.Y.Z-<pre> pass: the tag goes into shell programs, file
// names and the release notes, and a hyphen is what marks a pre-release.
func TestTheTagFormIsChecked(t *testing.T) {
	dir := t.TempDir()
	for tag, want := range map[string]bool{
		"v1.2.3": true, "v0.0.1": true, "v10.20.30": true,
		"v1.2.3-rc.1": true, "v1.2.3-rc-1": true, "v1.2.3-alpha": true,
		"1.2.3": false, "v1.2": false, "v1.2.3.4": false, "v01.2.3": false,
		"v1.02.3": false, "v1.2.03": false, "v1.2.3-": false, "v1.2.3-rc.": false,
		"v1.2.3-rc..1": false, "v1.2.3+meta": false, "v1.2.3 x": false,
		"v1.2.3;touch made": false, "v1.2.3$(touch made)": false, "v1.2.3`touch made`": false,
		"v1.2.3\nv1.2.3": false, "": false, "V1.2.3": false,
	} {
		out, ok := runStep(t, "Check the tag", dir, "GITHUB_REF_NAME="+tag)
		if ok != want {
			t.Errorf("tag %q: passed=%v, want %v: %s", tag, ok, want, out)
		}
		if !ok && !strings.Contains(out, "::error::") {
			t.Errorf("tag %q: refused without an ::error:: line: %q", tag, out)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "made")); err == nil {
		t.Error("a tag name ran a command")
	}
}

// A release is made only from a commit on main, also from a shallow clone
// and from main's first commit; a commit only on another branch is refused.
func TestTheTagCommitIsOnMain(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script")
	}
	origin := t.TempDir()
	git := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "protocol.file.allow=always"}, args...)...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_SYSTEM=/dev/null")
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	git(origin, "init", "-q", "-b", "main")
	git(origin, "commit", "-q", "--allow-empty", "-m", "first")
	git(origin, "tag", "v0.0.1")
	git(origin, "checkout", "-q", "-b", "side")
	git(origin, "commit", "-q", "--allow-empty", "-m", "side")
	git(origin, "tag", "v1.2.3-side")
	git(origin, "checkout", "-q", "main")
	for i := 0; i < 3; i++ {
		git(origin, "commit", "-q", "--allow-empty", "-m", "on main")
	}
	git(origin, "tag", "-a", "-m", "v1.2.3", "v1.2.3")
	git(origin, "commit", "-q", "--allow-empty", "-m", "after")
	for _, c := range []struct {
		tag     string
		shallow bool
		want    bool
	}{
		{"v1.2.3", false, true}, {"v1.2.3", true, true},
		{"v0.0.1", false, true}, {"v0.0.1", true, true},
		{"v1.2.3-side", false, false}, {"v1.2.3-side", true, false},
	} {
		work := t.TempDir()
		args := []string{"clone", "-q", "--no-checkout"}
		if c.shallow {
			args = append(args, "--depth", "1", "--branch", c.tag)
		}
		git(work, append(args, "file://"+origin, "repo")...)
		repo := filepath.Join(work, "repo")
		// the checkout action leaves the tag's commit checked out and no main
		git(repo, "checkout", "-q", "--detach", c.tag)
		git(repo, "update-ref", "-d", "refs/remotes/origin/main")
		out, ok := runStep(t, "Check the tag is on main", repo, "GITHUB_REF_NAME="+c.tag)
		if ok != c.want {
			t.Errorf("%s (shallow %v): passed=%v, want %v: %s", c.tag, c.shallow, ok, c.want, out)
		}
		if !ok && !strings.Contains(out, "::error::") {
			t.Errorf("%s: refused without an ::error:: line: %q", c.tag, out)
		}
	}
}
