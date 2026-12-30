package ci

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// manifest runs scripts/scoop-manifest.sh with tag and a checksums.txt
// that holds text.
func manifest(t *testing.T, tag, text string) (string, error) {
	t.Helper()
	skipWithoutShell(t)
	f := filepath.Join(t.TempDir(), "checksums.txt")
	if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", script("scoop-manifest.sh"), tag, f)
	b, err := cmd.Output()
	if ee, ok := err.(*exec.ExitError); ok {
		return string(b) + string(ee.Stderr), err
	}
	return string(b), err
}

// The manifest is JSON that names each Windows archive of the tag with the
// SHA-256 that checksums.txt gives it, and the fields Scoop installs from.
func TestTheManifestTakesEachSumFromChecksums(t *testing.T) {
	out, err := manifest(t, "v1.2.3", sums)
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	type arch struct{ URL, Hash string }
	var m struct {
		Version, Description, Homepage, License, Bin string
		Architecture                                 map[string]arch
		Checkver, Autoupdate                         any
	}
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatalf("the manifest is not JSON: %v\n%s", err, out)
	}
	base := "https://github.com/sgnd/trady/releases/download/v1.2.3/"
	want := map[string]arch{
		"64bit": {base + "trady_windows_amd64.zip", strings.Repeat("5", 64)},
		"arm64": {base + "trady_windows_arm64.zip", strings.Repeat("6", 64)},
	}
	if len(m.Architecture) != len(want) {
		t.Errorf("architectures %v, want 64bit and arm64", m.Architecture)
	}
	for k, w := range want {
		if m.Architecture[k] != w {
			t.Errorf("%s: %+v, want %+v", k, m.Architecture[k], w)
		}
	}
	if m.Version != "1.2.3" || m.License != "AGPL-3.0-only" || m.Bin != "trady.exe" ||
		m.Homepage != "https://github.com/sgnd/trady" || m.Description == "" {
		t.Errorf("fields: %+v", m)
	}
	if m.Checkver != nil || m.Autoupdate != nil {
		t.Error("the manifest has checkver or autoupdate; the release workflow writes it")
	}
}

// A tag that is not vX.Y.Z, or a checksums.txt without a good sum for one
// of the two archives, writes no manifest. A line whose name only begins
// or ends like the archive's is not its sum, and an archive named twice
// has no single sum.
func TestTheManifestRefusesABadTagOrAMissingSum(t *testing.T) {
	for _, tag := range []string{`v1.2.3"`, "1.2.3", "v1.2", "v1.2.3-rc.1", "v1.2.3\nv1.2.4", ""} {
		if out, err := manifest(t, tag, sums); err == nil || strings.Contains(out, `"version"`) {
			t.Errorf("the tag %q gave a manifest:\n%s", tag, out)
		}
	}
	for name, text := range map[string]string{
		"a missing sum":                    strings.Replace(sums, "trady_windows_arm64.zip", "other.zip", 1),
		"a name that only begins the same": strings.Replace(sums, "trady_windows_arm64.zip", "trady_windows_arm64.zip.old", 1),
		"a name that only ends the same":   strings.Replace(sums, "  trady_windows_amd64.zip", "  old-trady_windows_amd64.zip", 1),
		"a sum that is short":              strings.Replace(sums, strings.Repeat("5", 64), "555", 1),
		"a sum not hex":                    strings.Replace(sums, strings.Repeat("6", 64), strings.Repeat("6", 63)+"z", 1),
		"an upper-case sum":                strings.Replace(sums, strings.Repeat("6", 64), strings.Repeat("6", 63)+"A", 1),
		"a sum of 63 hex characters":       strings.Replace(sums, strings.Repeat("6", 64), strings.Repeat("6", 63), 1),
		"a sum of 65 hex characters":       strings.Replace(sums, strings.Repeat("6", 64), strings.Repeat("6", 65), 1),
		"a sum with a space":               strings.Replace(sums, strings.Repeat("6", 64), strings.Repeat("6", 32)+" "+strings.Repeat("6", 32), 1),
		"an archive named twice":           sums + strings.Repeat("7", 64) + "  trady_windows_arm64.zip\n",
		"an archive named twice, same sum": sums + strings.Repeat("6", 64) + "  trady_windows_arm64.zip\n",
	} {
		if text == sums {
			t.Fatalf("%s: the case changed nothing", name)
		}
		if out, err := manifest(t, "v1.2.3", text); err == nil || strings.Contains(out, `"version"`) {
			t.Errorf("%s gave a manifest:\n%s", name, out)
		}
	}
}

// bucketCheck writes text to bucket/<name>.json and runs the bucket's
// check on it.
func bucketCheck(t *testing.T, name, text string) (string, error) {
	t.Helper()
	skipWithoutShell(t)
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("no jq")
	}
	dir := filepath.Join(t.TempDir(), "bucket")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, name+".json")
	if err := os.WriteFile(f, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := exec.Command("sh", script("scoop-bucket-check.sh"), f).CombinedOutput()
	return string(b), err
}

// The manifest the script writes passes the bucket's check, and the check
// refuses a manifest that is not JSON, lacks a field Scoop needs, names
// another url, has a hash that is not a SHA-256, or runs a script.
func TestTheBucketCheck(t *testing.T) {
	good, err := manifest(t, "v1.2.3", sums)
	if err != nil {
		t.Fatalf("%v: %s", err, good)
	}
	if out, err := bucketCheck(t, "trady", good); err != nil {
		t.Errorf("the written manifest fails the bucket check: %v: %s", err, out)
	}
	amd := "https://github.com/sgnd/trady/releases/download/v1.2.3/trady_windows_amd64.zip"
	for name, c := range map[string]struct{ file, text string }{
		"another tool's name":      {"cuwan", good},
		"not JSON":                 {"trady", strings.TrimSuffix(good, "}\n")},
		"no bin":                   {"trady", strings.Replace(good, `"bin": "trady.exe"`, `"bin": ""`, 1)},
		"no license":               {"trady", strings.Replace(good, `"license": "AGPL-3.0-only",`, "", 1)},
		"a version not X.Y.Z":      {"trady", strings.Replace(good, `"version": "1.2.3"`, `"version": "1.2"`, 1)},
		"a url at another version": {"trady", strings.Replace(good, `"version": "1.2.3"`, `"version": "1.2.4"`, 1)},
		"another repository":       {"trady", strings.Replace(good, amd, strings.Replace(amd, "sgnd/trady", "sgnd/cuwan", 1), 1)},
		"a url elsewhere":          {"trady", strings.Replace(good, amd, "https://example.com/trady_windows_amd64.zip", 1)},
		"a url to a branch":        {"trady", strings.Replace(good, "download/v1.2.3/trady_windows_arm64", "download/main/trady_windows_arm64", 1)},
		"a missing hash":           {"trady", strings.Replace(good, `"hash": "`+strings.Repeat("6", 64)+`"`, `"x": ""`, 1)},
		"an upper-case hash":       {"trady", strings.Replace(good, strings.Repeat("5", 64), strings.Repeat("5", 63)+"A", 1)},
		"a short hash":             {"trady", strings.Replace(good, strings.Repeat("5", 64), "555", 1)},
		"a 32-bit archive":         {"trady", strings.Replace(good, `"arm64": {`, `"32bit": {`, 1)},
		"an install script":        {"trady", strings.Replace(good, `"bin": "trady.exe"`, `"bin": "trady.exe", "post_install": ["iwr evil"]`, 1)},
		"autoupdate":               {"trady", strings.Replace(good, `"bin": "trady.exe"`, `"bin": "trady.exe", "autoupdate": {}`, 1)},
	} {
		if c.text == good && c.file == "trady" {
			t.Fatalf("%s: the case changed nothing", name)
		}
		if out, err := bucketCheck(t, c.file, c.text); err == nil {
			t.Errorf("%s passed the bucket check: %s", name, out)
		}
	}
}

// The check allows a list of keys, so a key it does not name fails with
// that key in the message: at the top only ##, version, description,
// homepage, license, architecture and bin, and in an architecture only
// url and hash, both present. A depends would make Scoop install another
// bucket's manifest, with its scripts.
func TestTheBucketCheckAllowsOnlyKnownKeys(t *testing.T) {
	good, err := manifest(t, "v1.2.3", sums)
	if err != nil {
		t.Fatalf("%v: %s", err, good)
	}
	bin := `"bin": "trady.exe"`
	amd := `"url": "https://github.com/sgnd/trady/releases/download/v1.2.3/trady_windows_amd64.zip",
            "hash": "` + strings.Repeat("5", 64) + `"`
	for name, c := range map[string]struct{ text, want string }{
		"depends":                        {strings.Replace(good, bin, bin+`, "depends": "main/7zip"`, 1), "the key depends is not allowed"},
		"installer":                      {strings.Replace(good, bin, bin+`, "installer": {"script": "iwr evil"}`, 1), "the key installer is not allowed"},
		"an unknown key":                 {strings.Replace(good, bin, bin+`, "notes": "hi"`, 1), "the key notes is not allowed"},
		"a key in an architecture":       {strings.Replace(good, amd, amd+`, "env_add_path": "."`, 1), "architecture 64bit: the key env_add_path is not allowed"},
		"an architecture with no url":    {strings.Replace(good, amd, "", 1), "architecture 64bit has no url"},
		"an architecture with no hash":   {strings.Replace(good, ",\n            \"hash\": \""+strings.Repeat("5", 64)+"\"", "", 1), "architecture 64bit has no hash"},
		"an architecture that is no map": {strings.Replace(good, "{\n            "+amd+"\n        }", `"x"`, 1), "architecture 64bit is not an object"},
	} {
		if c.text == good {
			t.Fatalf("%s: the case changed nothing", name)
		}
		out, err := bucketCheck(t, "trady", c.text)
		if err == nil || !strings.Contains(out, c.want) {
			t.Errorf("%s: err %v, want the message %q:\n%s", name, err, c.want, out)
		}
	}
}

// The whole file name is the tool name: a second line, before or after a
// good one, is refused, and not only because the urls then differ.
func TestTheBucketCheckMatchesTheWholeToolName(t *testing.T) {
	good, err := manifest(t, "v1.2.3", sums)
	if err != nil {
		t.Fatalf("%v: %s", err, good)
	}
	for _, name := range []string{"trady\nEVIL", "EVIL\ntrady", "trady\ncuwan", "Trady", "-trady", "tra dy"} {
		out, err := bucketCheck(t, name, good)
		if err == nil || !strings.Contains(out, "is not a tool name") {
			t.Errorf("the name %q: err %v, want the message \"is not a tool name\":\n%s", name, err, out)
		}
	}
}

// On a machine without jq the check says so, instead of calling every
// manifest not valid JSON.
func TestTheBucketCheckNamesAMissingJq(t *testing.T) {
	skipWithoutShell(t)
	bin := t.TempDir()
	for _, tool := range []string{"basename", "awk", "tr"} {
		p, err := exec.LookPath(tool)
		if err != nil {
			t.Skip("no " + tool)
		}
		if err := os.Symlink(p, filepath.Join(bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh")
	}
	f := filepath.Join(t.TempDir(), "trady.json")
	if err := os.WriteFile(f, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, script("scoop-bucket-check.sh"), f)
	cmd.Env = append(os.Environ(), "PATH="+bin)
	b, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(b), "no jq") || strings.Contains(string(b), "not valid JSON") {
		t.Errorf("without jq: err %v, output:\n%s", err, b)
	}
}

// bucketRun is one run of the Scoop step: the jq the bucket check uses,
// how many clones and pushes fail before one works, whether a bucket
// folder from an earlier try is already there, and whether the bucket
// already holds the manifest.
type bucketRun struct {
	jq                    string
	cloneFails, pushFails int
	stale, current        bool
}

// runScoopStep runs the step "Update the Scoop manifest" with the shell
// options GitHub uses, a fake git that, like the real one, refuses to
// clone into a folder that exists, and fake ssh, sleep and jq.
func runScoopStep(t *testing.T, c bucketRun) tapResult {
	t.Helper()
	skipWithoutShell(t)
	work, bin, tmp := t.TempDir(), t.TempDir(), t.TempDir()
	if err := os.Symlink(filepath.Dir(script("x")), filepath.Join(work, "scripts")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(work, "dist"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "dist", "checksums.txt"), []byte(sums), 0o600); err != nil {
		t.Fatal(err)
	}
	if c.stale {
		if err := os.MkdirAll(filepath.Join(tmp, "bucket", "bucket"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	log, sleeps := filepath.Join(bin, "git.log"), filepath.Join(bin, "sleep.log")
	diff := "exit 1" // diff --cached --quiet: the manifest changed
	if c.current {
		diff = "exit 0"
	}
	fakeGit := "#!/bin/sh\necho \"$*\" >>" + log + "\n" +
		"count() { n=$(( $(cat \"" + bin + "/$1\" 2>/dev/null || echo 0) + 1 )); echo $n >\"" + bin + "/$1\"; echo $n; }\n" +
		"[ \"$1\" = -C ] && shift 2\n" +
		"case \"$1\" in\n" +
		"clone) [ -e \"$5\" ] && { echo \"fatal: destination path '$5' already exists\" >&2; exit 128; }\n" +
		"  [ \"$(count clones)\" -le " + strconv.Itoa(c.cloneFails) + " ] && { echo 'fatal: could not read from remote' >&2; exit 128; }\n" +
		"  mkdir -p \"$5\" ;;\n" +
		"diff) " + diff + " ;;\n" +
		"push) [ \"$(count pushes)\" -le " + strconv.Itoa(c.pushFails) + " ] && exit 1 ;;\n" +
		"esac\nexit 0\n"
	for name, text := range map[string]string{
		"git":   fakeGit,
		"jq":    c.jq,
		"ssh":   "#!/bin/sh\nexit 1\n",
		"sleep": "#!/bin/sh\necho \"$1\" >>" + sleeps + "\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("bash", "-eo", "pipefail", "-c", stepScript(t, releaseYML(t), "Update the Scoop manifest"))
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GITHUB_REF_NAME=v1.2.3", "RUNNER_TEMP="+tmp, "DEPLOY_KEY=made-up")
	b, err := cmd.CombinedOutput()
	g, _ := os.ReadFile(log)
	s, _ := os.ReadFile(sleeps)
	if _, statErr := os.Stat(filepath.Join(tmp, "bucket-key")); statErr == nil {
		t.Errorf("the step left the deploy key on disk: %s", b)
	}
	return tapResult{git: string(g), sleeps: string(s), out: string(b), failed: err != nil}
}

const jqPasses = "#!/bin/sh\nexit 0\n"

// The release step pushes the manifest only after it passes the bucket's
// check: a manifest the check refuses is never committed or pushed.
func TestTheManifestIsCheckedBeforeThePush(t *testing.T) {
	r := runScoopStep(t, bucketRun{jq: jqPasses})
	if r.failed || strings.Count(r.git, "push origin HEAD:main") != 1 {
		t.Errorf("a manifest that passes the check was not pushed once (failed %v):\n%s\n%s", r.failed, r.git, r.out)
	}
	if !strings.Contains(r.git, "clone --depth 1 git@github.com:sgnd/scoop-bucket.git") || !strings.Contains(r.git, "add bucket/trady.json") {
		t.Errorf("the step did not write bucket/trady.json in a clone of sgnd/scoop-bucket:\n%s", r.git)
	}
	r = runScoopStep(t, bucketRun{jq: "#!/bin/sh\necho 'parse error' >&2\nexit 1\n"})
	if !r.failed {
		t.Error("the step went on after the bucket check failed")
	}
	if strings.Contains(r.git, "push") || strings.Contains(r.git, "commit") {
		t.Errorf("a manifest that fails the check was committed or pushed:\n%s", r.git)
	}
}

// A clone or a push that fails is tried again from a fresh clone, three
// tries in all, with a pause between two tries and none after the last;
// when the third fails too, the step fails and points to CONTRIBUTING.
func TestTheBucketCloneAndPushAreTriedThreeTimes(t *testing.T) {
	for name, c := range map[string]struct {
		run            bucketRun
		clones, pushes int
		sleeps         string
		failed         bool
	}{
		"push refused once":        {bucketRun{jq: jqPasses, pushFails: 1}, 2, 2, "10\n", false},
		"push refused twice":       {bucketRun{jq: jqPasses, pushFails: 2}, 3, 3, "10\n20\n", false},
		"push refused three times": {bucketRun{jq: jqPasses, pushFails: 3}, 3, 3, "10\n20\n", true},
		"clone fails once":         {bucketRun{jq: jqPasses, cloneFails: 1}, 2, 1, "10\n", false},
		"clone fails three times":  {bucketRun{jq: jqPasses, cloneFails: 3}, 3, 0, "10\n20\n", true},
		"a stale bucket folder":    {bucketRun{jq: jqPasses, stale: true}, 1, 1, "", false},
	} {
		r := runScoopStep(t, c.run)
		if r.failed != c.failed {
			t.Errorf("%s: failed = %v, want %v:\n%s", name, r.failed, c.failed, r.out)
		}
		if n := strings.Count(r.git, "clone "); n != c.clones {
			t.Errorf("%s: clones = %d, want %d:\n%s", name, n, c.clones, r.git)
		}
		if n := strings.Count(r.git, "push origin HEAD:main"); n != c.pushes {
			t.Errorf("%s: pushes = %d, want %d:\n%s", name, n, c.pushes, r.git)
		}
		if r.sleeps != c.sleeps {
			t.Errorf("%s: sleeps %q, want %q", name, r.sleeps, c.sleeps)
		}
		if c.failed && !strings.Contains(r.out, `see CONTRIBUTING.md, "The Scoop manifest"`) {
			t.Errorf("%s: the error does not point to CONTRIBUTING:\n%s", name, r.out)
		}
	}
}

// A bucket that already holds this manifest gets no commit and no push,
// and the step passes.
func TestAManifestAlreadyInTheBucketIsNotPushed(t *testing.T) {
	r := runScoopStep(t, bucketRun{jq: jqPasses, current: true})
	if r.failed || !strings.Contains(r.out, "the manifest is already v1.2.3") {
		t.Errorf("the step failed or did not say the manifest is current (failed %v):\n%s", r.failed, r.out)
	}
	if strings.Contains(r.git, "commit") || strings.Contains(r.git, "push") {
		t.Errorf("a manifest already in the bucket was committed or pushed:\n%s", r.git)
	}
}

// The Scoop step runs only for the latest release, after the Homebrew
// step, with its own deploy key, and also when the Homebrew step failed,
// so a broken formula does not leave the manifest a version behind.
func TestTheScoopStepFollowsTheHomebrewStep(t *testing.T) {
	yml := releaseYML(t)
	brew := strings.Index(yml, "- name: Update the Homebrew formula")
	scoop := strings.Index(yml, "- name: Update the Scoop manifest")
	if brew < 0 || scoop < brew {
		t.Fatalf("the Scoop step is missing or before the Homebrew step (%d, %d)", brew, scoop)
	}
	step := yml[scoop:]
	for _, want := range []string{
		"if: ${{ !cancelled() && steps.publish.outputs.latest == 'true' }}",
		"DEPLOY_KEY: ${{ secrets.SCOOP_BUCKET_DEPLOY_KEY }}",
	} {
		if !strings.Contains(step, want) {
			t.Errorf("the Scoop step lacks %q", want)
		}
	}
}

// When the step gives up, CONTRIBUTING's recovery writes the manifest
// where the bucket reads it: bucket/trady.json in a clone of
// sgnd/scoop-bucket.
func TestTheRecoveryWritesTheBucketsManifest(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "CONTRIBUTING.md"))
	if err != nil {
		t.Fatal(err)
	}
	s := string(b)
	i := strings.Index(s, "## The Scoop manifest")
	if i < 0 {
		t.Fatal("CONTRIBUTING.md has no section The Scoop manifest")
	}
	sec := s[i+3:]
	if j := strings.Index(sec, "\n## "); j >= 0 {
		sec = sec[:j]
	}
	sec = strings.Join(strings.Fields(sec), " ")
	if !strings.Contains(sec, "`scripts/scoop-manifest.sh vX.Y.Z checksums.txt >bucket/trady.json`") {
		t.Errorf("the recovery does not write bucket/trady.json:\n%s", sec)
	}
}

// A file name with a line break right before .json is no tool name, though
// $(basename) would drop that line break. Windows has no such file names.
func TestTheBucketCheckRefusesALineBreakBeforeTheSuffix(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no line break in a Windows file name")
	}
	good, err := manifest(t, "v1.2.3", sums)
	if err != nil {
		t.Fatalf("%v: %s", err, good)
	}
	if out, err := bucketCheck(t, "trady\n", good); err == nil || !strings.Contains(out, "is not a tool name") {
		t.Errorf("a line break before .json: %v\n%s", err, out)
	}
}
