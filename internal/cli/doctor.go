package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
	"strings"

	"github.com/sgnd/trady/internal/home"
	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
	"github.com/sgnd/trady/internal/sealdb"
	"github.com/sgnd/trady/internal/store"
)

// doctorData sums up the store, `engine list` and `model list`: every
// missing thing comes with the command that fixes it.
type doctorData struct {
	Home     string      `json:"home"`
	Store    string      `json:"store"`
	KeyMode  string      `json:"key_mode,omitempty"`
	Network  string      `json:"network"`
	Links    settingRow  `json:"links"`
	Engines  []engineRow `json:"engines"`
	Models   []modelRow  `json:"models"`
	Warnings []string    `json:"warnings,omitempty"`
	Next     []nextStep  `json:"next,omitempty"`
	OK       bool        `json:"ok"`
}

// nextStep is the one command that fixes one missing thing. trady prints it
// and never runs it: the person decides what gets installed.
type nextStep struct {
	Tool    string `json:"tool"`
	Command string `json:"command"`
}

// doctorSteps are the next steps and warnings of the engine and model rows,
// in the order to run them.
func doctorSteps(engines []engineRow, models []modelRow) (steps []nextStep, warnings []string) {
	for _, e := range engines {
		switch {
		case e.Next == "":
		case e.Found: // there, but without libass
			steps = append(steps, nextStep{"libass", e.Next})
			warnings = append(warnings, e.Note)
		default:
			steps = append(steps, nextStep{e.Name, e.Next})
			warnings = append(warnings, e.Name+" is missing: `trady engine list` says what needs it")
		}
	}
	if slices.ContainsFunc(models, func(m modelRow) bool { return m.Found && !m.idle }) || len(models) == 0 {
		return steps, warnings
	}
	get := models[0]
	if i := slices.IndexFunc(models, func(m modelRow) bool { return !m.idle && len(m.Next) > 0 }); i >= 0 {
		get = models[i]
	}
	for _, cmd := range get.Next {
		steps = append(steps, nextStep{"whisper model", cmd})
	}
	warnings = append(warnings, "no whisper model: no transcript and no captions; see docs/features/captions.md")
	return steps, warnings
}

// doctorModels are the model rows doctor shows: the default, the one in
// use and what is there. A larger model that is missing is no fault.
func doctorModels(rows []modelRow) []modelRow {
	var keep []modelRow
	for i, r := range rows {
		if i == 0 || r.Found || !r.idle {
			keep = append(keep, r)
		}
	}
	return keep
}

// shellQuote quotes s for a POSIX shell only when it needs it. Control
// characters show as text (out.SafeText), so a name from the store never
// reaches the terminal as a terminal command.
func shellQuote(s string) string {
	if strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("/._-:~", r))
	}) < 0 {
		return s
	}
	// inside double quotes \ escapes " $ ` and \, so each is escaped; a
	// name ending in \ would otherwise escape the closing quote
	return `"` + out.SafeText(strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`").Replace(s)) + `"`
}

func (d doctorData) Text() string {
	var b strings.Builder
	fmt.Fprintf(&b, "home: %s\n", out.SafeText(d.Home))
	fmt.Fprintf(&b, "store: %s\n", out.SafeText(d.Store))
	if d.KeyMode != "" {
		fmt.Fprintf(&b, "key_mode: %s\n", d.KeyMode)
	}
	for _, e := range d.Engines {
		fmt.Fprintf(&b, "%s: %s\n", e.Name, emptyDash(out.SafeText(e.Path)))
	}
	for _, m := range d.Models {
		state := "(not found)"
		if m.Found {
			state = out.SafeText(m.Path)
		}
		fmt.Fprintf(&b, "whisper model %s: %s\n", m.Name, state)
	}
	fmt.Fprintf(&b, "links: %s\n", linksText(d.Links))
	fmt.Fprintf(&b, "network: %s\n", d.Network)
	for _, w := range d.Warnings {
		fmt.Fprintf(&b, "warning: %s\n", out.SafeText(w))
	}
	for _, n := range d.Next {
		fmt.Fprintf(&b, "next: %s   (%s)\n", n.Command, n.Tool)
	}
	switch {
	case d.OK && len(d.Warnings) > 0:
		fmt.Fprintf(&b, "ok, with %s above\n", plural(len(d.Warnings), "warning"))
	case d.OK:
		b.WriteString("ok\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func emptyDash(s string) string {
	if s == "" {
		return "(not found)"
	}
	return s
}

func cmdDoctor(c call) int {
	if err := c.want(); err != nil {
		return c.fail(err)
	}
	ctx := c.ctx
	dir, err := home.Ensure()
	if err != nil {
		return out.P.Fail(err)
	}
	d := doctorData{Home: dir, OK: true, Network: networkNote, Links: settingRow{Key: keyLinks, Value: "off"},
		Engines: engineRows(ctx), Models: doctorModels(modelRows())}
	// steps, with the store's links setting once it is read: yt-dlp is a
	// next step only while links are on
	steps := func(on bool) {
		d.Next, d.Warnings = doctorSteps(stepRows(d.Engines, on), d.Models)
		if w := homeWarning(dir); w != "" {
			d.Warnings = append(d.Warnings, w)
		}
	}
	steps(false)

	path := store.Path(store.DBFile)
	meta, err := sealdb.Peek(ctx, path)
	if errors.Is(err, os.ErrNotExist) {
		d.Store = "missing (made when you add the first recording)"
		out.P.Print(d)
		return 0
	}
	if err != nil {
		return out.P.Fail(err)
	}
	d.KeyMode = meta["key_mode"]
	db, mode, err := store.Open(ctx, false)
	if err != nil {
		d.Store = "present but cannot open: " + err.Error()
		d.KeyMode = mode
		d.OK = false
		d.Warnings = append(d.Warnings, err.Error())
		out.P.Print(d)
		return 1
	}
	secrets, links, on, err := storeFacts(ctx, db)
	db.Close()
	if err != nil {
		d.Store = "present but a record does not open: " + err.Error()
		d.KeyMode = mode
		d.OK = false
		d.Warnings = append(d.Warnings, err.Error())
		out.P.Print(d)
		return 1
	}
	d.Store = path
	d.KeyMode = mode
	if links.Key != "" {
		d.Links = rowOf(links)
	}
	if on {
		d.Network = networkLinksNote
		steps(true)
	}
	for _, w := range []string{passphraseWarning(mode, os.Getenv("TRADY_VAULT_PASS")), oldSecretsWarning(secrets)} {
		if w != "" {
			d.Warnings = append(d.Warnings, w)
		}
	}
	out.P.Print(d)
	return 0
}

// homeWarning is doctor's warning for a home folder that other users of
// this computer may open, with what to do about it on this system.
func homeWarning(dir string) string {
	if ok, err := home.Private(dir); err == nil && ok {
		return ""
	}
	fix := "run `chmod 700 " + shellQuote(dir) + "`"
	if runtime.GOOS == "windows" {
		fix = "in the folder's Properties, Security, leave access for your own account only, or use a TRADY_HOME inside your user folder"
	}
	return "other users of this computer may open the home folder " + out.SafeText(dir) + ", and with it the store and its key: " + fix
}

// storeFacts reads what doctor says about the store: how many secrets the
// `secret` commands of v0.0.1 left sealed in it (no command of this trady
// reads or removes them), and the links setting.
func storeFacts(ctx context.Context, db *sealdb.DB) (secrets int, links inventory.Setting, on bool, err error) {
	err = db.View(ctx, func(tx *sealdb.Tx) error {
		rows, err := tx.List("secret")
		if err != nil {
			return err
		}
		secrets = len(rows)
		links, on, err = inventory.ReadSetting(tx, keyLinks)
		on = on && links.Value == "on"
		return err
	})
	return secrets, links, on, err
}

// stepRows are the engine rows doctor makes next steps of: yt-dlp only
// while links are on.
func stepRows(rows []engineRow, linksOn bool) []engineRow {
	var keep []engineRow
	for _, r := range rows {
		if e, ok := findEngine(r.Name); ok && e.forLinks && !linksOn {
			continue
		}
		keep = append(keep, r)
	}
	return keep
}

// oldSecretsWarning says how many secrets of v0.0.1 are still in the
// store, and in store.db.v1.bak when it is there. It names none of them.
func oldSecretsWarning(n int) string {
	if n == 0 {
		return ""
	}
	what := fmt.Sprintf("%d secrets that the `secret` commands of v0.0.1 stored are", n)
	if n == 1 {
		what = "1 secret that the `secret` commands of v0.0.1 stored is"
	}
	where := "store.db"
	if _, err := os.Lstat(store.Path(store.DBFile + ".v1.bak")); err == nil {
		where = "store.db and in store.db.v1.bak"
	}
	return what + " still sealed in " + where + "; this Trady cannot show or remove them (see docs/features/store.md)"
}

// passphraseWarning is doctor's warning for a store whose passphrase a
// person made up: an older trady took one, and such a store still opens.
func passphraseWarning(mode, pass string) string {
	if mode != "passphrase" || store.GeneratedForm(pass) {
		return ""
	}
	return "the store's key comes from a passphrase a person made up, which can be guessed from a copy of store.db; " +
		"to move to a key Trady makes, unset TRADY_VAULT_PASS and set TRADY_HOME to a new folder (see docs/features/store.md)"
}

// networkNote is what doctor says about the network while links are off.
// A test in cmd/trady keeps network packages out of the binary, so this
// stays true; networkLinksNote is the line while links are on.
const (
	networkNote      = "none: Trady has no network code and links are off; ffmpeg, ffprobe and whisper-cli run on local files"
	networkLinksNote = "links on: the yt-dlp you installed fetches the links you give to `trady source add`; the link and your IP address go to the video site (and to a proxy you set); nothing goes to Efolusi; Trady has no network code, and everything else stays on this computer"
)
