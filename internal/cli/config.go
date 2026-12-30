package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/sgnd/trady/internal/inventory"
	"github.com/sgnd/trady/internal/out"
)

// Trady's settings live in the sealed store, one record each, set with
// `trady config set KEY VALUE`. There is one setting: links. Links are off
// until a person turns them on at a terminal by typing linksPhrase; no
// environment variable or flag turns them on. That records a decision: an
// agent that fakes a terminal can still type the phrase, so it is not a
// sandbox (docs/features/links.md).

const (
	keyLinks    = "links"
	linksPhrase = "fetch links"
	howTyped    = "typed at a terminal"
)

// linksSetting is the stored links setting; on is true only for a record
// that says on.
func linksSetting(ctx context.Context) (s inventory.Setting, on bool, err error) {
	s, err = inventory.GetSetting(ctx, keyLinks)
	if isNotFound(err) {
		return inventory.Setting{Key: keyLinks, Value: "off"}, false, nil
	}
	if err != nil {
		return s, false, err
	}
	return s, s.Value == "on", nil
}

// linksOn says whether links are on; a store that cannot be read says no.
func linksOn(ctx context.Context) bool {
	_, on, err := linksSetting(ctx)
	return err == nil && on
}

// readPhrase reads one line the person types; tests replace it. It reads
// the terminal on stdin only after isAgent said stdin is a terminal.
var readPhrase = func() (string, error) {
	line, err := bufio.NewReader(io.LimitReader(os.Stdin, 256)).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// settingRow is one setting as `config get` and `config set` show it.
type settingRow struct {
	Key   string     `json:"key"`
	Value string     `json:"value"`
	SetAt *time.Time `json:"set_at,omitempty"`
	How   string     `json:"how,omitempty"`
}

func rowOf(s inventory.Setting) settingRow {
	r := settingRow{Key: s.Key, Value: s.Value, How: s.How}
	if !s.SetAt.IsZero() {
		t := s.SetAt
		r.SetAt = &t
	}
	return r
}

// linksText is the links setting in words, as doctor and config show it.
func linksText(r settingRow) string {
	if r.SetAt == nil {
		return r.Value
	}
	return fmt.Sprintf("%s (set %s by `trady config set links %s`, %s)", r.Value, clock(*r.SetAt), r.Value, r.How)
}

type configData struct {
	Settings []settingRow `json:"settings"`
	note     string
	dryRun   bool // the settings are what would be set: the text shows only the note
}

func (d configData) Text() string {
	var b strings.Builder
	for _, r := range d.Settings {
		if d.dryRun {
			break
		}
		fmt.Fprintf(&b, "%s: %s\n", r.Key, linksText(r))
	}
	if d.note != "" {
		b.WriteString(d.note + "\n")
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func checkKey(c call, key string) *out.Error {
	if key != keyLinks {
		return c.usage("Trady has no setting %q; it has links", key)
	}
	return nil
}

func configGet(c call) int {
	if len(c.pos) > 1 {
		return c.fail(c.usage("config get: unexpected argument %q", c.pos[1]))
	}
	if len(c.pos) == 1 {
		if err := checkKey(c, c.pos[0]); err != nil {
			return c.fail(err)
		}
	}
	s, _, err := linksSetting(c.ctx)
	if err != nil {
		return c.fail(storeErr(err))
	}
	out.P.Print(configData{Settings: []settingRow{rowOf(s)}})
	return 0
}

// linksOnNote is what turning links on means, shown before the phrase is
// asked and in the result.
const linksOnNote = "With links on, `trady source add LINK` runs the yt-dlp you installed for one YouTube or TikTok video: " +
	"the link and your IP address go to the video site (and to a proxy you set) through yt-dlp; nothing goes to Efolusi. " +
	"You are responsible for having the right to download the video; YouTube's and TikTok's terms restrict downloading. " +
	"See docs/features/links.md."

// configSet sets a setting. Links go on only for a person at a terminal
// who types linksPhrase; an agent, a call without a terminal, a call with
// an agent's variable set and a call over MCP get NEEDS_PERSON. Links go
// off for anyone, without a question.
func configSet(c call) int {
	if err := c.want("KEY", "VALUE"); err != nil {
		return c.fail(err)
	}
	if err := checkKey(c, c.pos[0]); err != nil {
		return c.fail(err)
	}
	value := c.pos[1]
	if value != "on" && value != "off" {
		return c.fail(c.usage("links is on or off, not %q", value))
	}
	if c.on("--dry-run") {
		out.P.DryRun()
		note := "would turn links off; `trady source add LINK` would be refused"
		if value == "on" {
			note = "would ask a person at a terminal to type \"" + linksPhrase + "\", then turn links on. " + linksOnNote
		}
		out.P.Print(configData{Settings: []settingRow{{Key: keyLinks, Value: value}}, note: note, dryRun: true})
		return 0
	}
	s := inventory.Setting{Key: keyLinks, Value: "off", How: "turned off"}
	note := "links are off; `trady source add LINK` is refused"
	if value == "on" {
		prompt := fmt.Sprintf("%s\nType %q to turn links on: ", linksOnNote, linksPhrase)
		var typed string
		var err error
		switch {
		case !isAgent():
			fmt.Fprint(out.P.Err, prompt)
			typed, err = readPhrase()
		case hasAgentSignal():
			return c.fail(out.NeedsPerson("turning links on"))
		default: // a person whose stdin or stderr is not a terminal
			var why error
			if typed, why = askAtDevice(prompt); why != nil {
				return c.fail(notAsked("turning links on", why))
			}
		}
		if err != nil || typed != linksPhrase {
			return c.fail(out.Usage("links stay off: the words typed were not %q", linksPhrase).
				WithHint("run `trady config set links on` again and type the words exactly"))
		}
		s = inventory.Setting{Key: keyLinks, Value: "on", How: howTyped}
		note = linksOnNote
	}
	if err := inventory.SetSetting(c.ctx, s); err != nil {
		return c.fail(storeErr(err))
	}
	s, _, err := linksSetting(c.ctx)
	if err != nil {
		return c.fail(storeErr(err))
	}
	out.P.Print(configData{Settings: []settingRow{rowOf(s)}, note: note})
	return 0
}
