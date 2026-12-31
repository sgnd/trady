package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/skills"
)

// personTerminal says whether stdin and stderr are both terminals. Tests replace it.
var personTerminal = out.PersonTerminal

// callerIsAgent says whether prompts and person-only commands must wait for
// a person: the one check, out.CallerIsAgent, on this process.
func callerIsAgent() bool { return out.CallerIsAgent(os.LookupEnv, personTerminal()) }

// isAgent is callerIsAgent; an MCP call and tests replace it.
var isAgent = callerIsAgent

// skillDirs are the folders AI agents read skills from: Claude Code reads
// .claude/skills; Codex, Cursor, Gemini CLI, Cline, Factory, Kiro's command
// line from 3.7.1 and others read .agents/skills.
var skillDirs = []string{".claude/skills", ".agents/skills"}

// kiroSkills is the one folder Kiro's app reads skills from. It is written
// only where a .kiro folder is, so no one else gets that folder.
const kiroSkills = ".kiro/skills"

// skillDirsIn are the folders the skill goes to under base. A .kiro that is
// a link counts: the check for links in a project then refuses it.
func skillDirsIn(base string) []string {
	if fi, err := os.Lstat(filepath.Join(base, ".kiro")); err == nil && !fi.Mode().IsRegular() {
		return append(slices.Clone(skillDirs), kiroSkills)
	}
	return skillDirs
}

type skillFile struct {
	Path   string `json:"path"`
	Action string `json:"action"` // created | updated | unchanged
	Backup string `json:"backup,omitempty"`
}

type skillResult struct {
	Files  []skillFile `json:"files"`
	dryRun bool
}

func (r skillResult) Text() string {
	var b strings.Builder
	changed := false
	for _, f := range r.Files {
		action := f.Action
		if r.dryRun && action != "unchanged" {
			action = "would " + map[string]string{"created": "create", "updated": "update"}[action]
		}
		b.WriteString(action + "  " + pathLine(f.Path) + "\n")
		if f.Backup != "" {
			b.WriteString("  old version kept as " + pathLine(f.Backup) + "\n")
		}
		changed = changed || f.Action != "unchanged"
	}
	if changed && !r.dryRun {
		b.WriteString("Restart your AI agent so it sees the skill.")
	}
	return strings.TrimRight(b.String(), "\n")
}

// agentSkillInstall teaches the AI agents of skillDirsIn to use trady by
// writing the skill that is built into this binary. An agent may
// look (--dry-run) and may install into the project it works in
// (--project); the home-wide install changes every project on the machine,
// so a person runs it.
func agentSkillInstall(c call) int {
	if err := c.want(); err != nil {
		return c.fail(err)
	}
	project, dry := c.on("--project"), c.on("--dry-run")
	if isAgent() && !dry && !project {
		return out.P.Fail(out.NeedsPerson("agent skill install"))
	}
	home, homeErr := os.UserHomeDir()
	base, err := home, homeErr
	if project {
		base, err = os.Getwd()
	}
	if err != nil {
		return out.P.Fail(errc(codeNoFolder, "cannot find the folder to install into: %v", pathLine(err.Error())))
	}
	// --project from the home folder is the home-wide install. When the home
	// folder cannot be found, or is not there, that cannot be ruled out.
	if isAgent() && !dry && project {
		if homeErr != nil {
			return out.P.Fail(out.NeedsPerson("agent skill install without a home folder to check against"))
		}
		same, err := sameFolder(base, home)
		if err != nil || same {
			return out.P.Fail(out.NeedsPerson("agent skill install in the home folder"))
		}
	}
	var paths []string
	for _, d := range skillDirsIn(base) {
		paths = append(paths, filepath.Join(base, d, "trady", "SKILL.md"))
	}
	if project {
		if err := noLinksUnder(base, paths); err != nil {
			return out.P.Fail(errc(codeWriteFailed, "%v", pathLine(err.Error())).WithHint("remove the link, or install for your home folder without --project"))
		}
	}
	if dry {
		out.P.DryRun()
	}
	res := skillResult{Files: []skillFile{}, dryRun: dry}
	for _, p := range paths {
		f, err := installSkill(p, dry)
		if err != nil {
			return out.P.Fail(errc(codeWriteFailed, "%v", pathLine(err.Error())))
		}
		res.Files = append(res.Files, f)
	}
	out.P.Print(res)
	return 0
}

// sameFolder says whether a and b are the same folder once links are
// resolved. A folder that cannot be resolved, also one that is not there,
// is an error, so the caller can refuse.
func sameFolder(a, b string) (bool, error) {
	var infos [2]os.FileInfo
	for i, p := range []string{a, b} {
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			return false, err
		}
		if infos[i], err = os.Stat(r); err != nil {
			return false, err
		}
	}
	return os.SameFile(infos[0], infos[1]), nil
}

// installSkill writes the skill to path. A different old copy is kept as a
// backup first. Every write goes through a temporary file of a random name
// in the same folder, so no name trady writes to is one a link could hold.
func installSkill(path string, dryRun bool) (skillFile, error) {
	f := skillFile{Path: path, Action: "created"}
	old, err := os.ReadFile(path)
	switch {
	case err == nil && string(old) == skills.Trady:
		f.Action = "unchanged"
		return f, nil
	case err == nil:
		f.Action, f.Backup = "updated", backupName(path, time.Now())
	case !errors.Is(err, fs.ErrNotExist):
		return f, err
	}
	if dryRun {
		return f, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return f, err
	}
	if f.Backup != "" {
		if err := writeAtomic(f.Backup, old, 0o600, false); err != nil {
			return f, err
		}
	}
	return f, writeAtomic(path, []byte(skills.Trady), 0o644, true)
}

// backupName is PATH.bak, or PATH.bak.<UTC time> when that is taken. A file
// already there (the person's own .bak, or a link) is never written over.
func backupName(path string, now time.Time) string {
	name := path + ".bak"
	if _, err := os.Lstat(name); err == nil {
		name = path + ".bak." + now.UTC().Format("20060102T150405Z")
	}
	return name
}

// writeAtomic writes b next to path and renames it into place. With
// replace false it refuses a name that exists by then.
func writeAtomic(path string, b []byte, mode os.FileMode, replace bool) error {
	if !replace {
		if _, err := os.Lstat(path); err == nil {
			return fmt.Errorf("%s appeared while Trady wrote it; nothing was changed, run it again", path)
		}
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// noLinksUnder refuses a link on the way from base to any of paths. A
// project folder is often a repository someone else wrote, and a link
// committed there could point the write at a file elsewhere.
func noLinksUnder(base string, paths []string) error {
	for _, p := range paths {
		rel, err := filepath.Rel(base, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return fmt.Errorf("%s is not in %s", p, base)
		}
		cur := base
		for _, part := range strings.Split(rel, string(filepath.Separator)) {
			cur = filepath.Join(cur, part)
			fi, err := os.Lstat(cur)
			if errors.Is(err, fs.ErrNotExist) {
				break
			}
			if err != nil {
				return err
			}
			if fi.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 { // Irregular: a Windows junction
				return fmt.Errorf("%s is a link, and Trady does not follow links in a project folder; nothing was changed", cur)
			}
		}
	}
	return nil
}
