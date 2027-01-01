package cli

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// The command table is the one source of the router, `trady schema`,
// --help at every level and the checks in checkTable. A command is
// `trady TYPE VERB NAME [ITEM] [flags]`, trady's own thing is
// `trady NOUN [KIND] VERB`, and a built-in is `trady VERB`.

// flag is one flag of a command: its name, the word for its value ("" for
// a switch) and its one meaning. A name means the same on every command.
type flag struct {
	Name    string `json:"name"`
	Value   string `json:"value,omitempty"`
	Meaning string `json:"meaning"`
}

var (
	flagLimit       = flag{"--limit", "N", "show at most N items; 0 shows all"}
	flagTo          = flag{"--to", "DIR", "where the result is written: a file, or a folder when the command writes many files"}
	flagStart       = flag{"--start", "SEC", "where the moment starts, in seconds from the start of the recording"}
	flagEnd         = flag{"--end", "SEC", "where the moment ends, in seconds from the start of the recording"}
	flagTitle       = flag{"--title", "TEXT", "the title of the moment: plain text, at most 120 characters"}
	flagPicked      = flag{"--picked", "", "only the moments picked with `trady moment add`"}
	flagAll         = flag{"--all", "", "every item instead of one named item"}
	flagProject     = flag{"--project", "", "the project in the current folder instead of the home folder"}
	flagDryRun      = flag{"--dry-run", "", "show what would change, and change nothing"}
	flagYes         = flag{"--yes", "", "a person agreed to this change; an AI agent adds it only after asking"}
	flagStyle       = flag{"--style", "STYLE", "the caption style: a name `trady style list` shows, or a style file (a path ending in .json, or with a / in it); highlight when not given"}
	flagCaptions    = flag{"--captions", "MODE", "burn (into the picture; an .srt beside the clip when this ffmpeg has no libass), file (an .srt beside the clip) or off; burn when not given"}
	flagFrame       = flag{"--frame", "MODE", "original (the recording's own frame), crop (vertical 9:16, 1080x1920, the middle of the picture) or blur (vertical 9:16, the whole picture over a blurred copy of itself); original when not given"}
	flagFrom        = flag{"--from", "FILE", "the file to read in: one you downloaded or made outside Trady"}
	flagOverwrite   = flag{"--overwrite", "", "replace a file that is where the result goes; Trady replaces only a file it made"}
	flagSidecar     = flag{"--sidecar", "MODE", "on (a .json beside each clip that says what it is: the recording, the times, the moment, the frame and the captions) or off; on when not given"}
	flagHeading     = flag{"--heading", "MODE", "on (the moment's title as a line at the top of the clip, in the caption style's font and colours) or off; off when not given"}
	flagHeadingText = flag{"--heading-text", "TEXT", "the heading of every clip instead of its moment's title: plain text, at most 120 characters; turns --heading on"}
	flagHeadingFor  = flag{"--heading-for", "SEC", "how long the heading stands from where the moment starts (after a teaser, when the clip has one): 1 to 60 seconds, or all for the whole moment; the caption style's heading.for_sec when not given (3 in highlight); turns --heading on"}
	flagLanguage    = flag{"--language", "CODE", "the language of the speech, as a code whisper.cpp knows, such as en or id; when not given, whisper.cpp finds it (auto), and an imported file's is not known"}
	flagVoice       = flag{"--voice-detection", "MODE", "on (whisper-cli leaves out the parts it hears no voice in, so silence gets no false captions; needs a voice detection model, whose path is in TRADY_VAD_MODEL) or off; off when not given"}
	flagSignals     = flag{"--signals", "LIST", "what scores the moments, joined by commas: words (the transcript's words), loudness (loud peaks: laughter, shouting, applause), chat (spikes in the chat file of --chat), scene (changes of the picture) and topic (clips that start and end where the talk moves to another topic, by the words of the transcript); words when not given"}
	flagChat        = flag{"--chat", "FILE", "the chat of the recording, as yt-dlp's live_chat.json or a text file with one message a line, its time first; only the times are read; turns the chat signal on"}
	flagLoudness    = flag{"--loudness", "MODE", "on (the sound of each clip brought to one level with ffmpeg's loudnorm, -14 LUFS) or off; off when not given"}
	flagTeaser      = flag{"--teaser", "MODE", "on (the moment's 2 to 3 seconds of speech that score highest, played before the clip) or off; off when not given"}
	flagCutPauses   = flag{"--cut-pauses", "MODE", "on (each silence of 0.7 seconds or more between the words of a clip cut to 0.3 seconds) or off; off when not given"}
	flagKeepInfo    = flag{"--keep-info", "", "for a link: also keep yt-dlp's info file (cut to title, uploader, date, length, chapters, most replayed parts, language and link) and the subtitles beside the video"}
)

// globalFlags work on every command.
var globalFlags = []flag{
	{"--output", "FORMAT", "the output format: json, text, or auto (JSON when stdout is not a terminal); short -o"},
	{"--help", "", "show the help of the command; short -h"},
}

// Tiers say what an AI agent may run (spec section 7.2): read and change
// it may run; safety needs the person's yes; person it never runs.
const (
	tierRead   = "read"
	tierChange = "change"
	tierSafety = "safety"
	tierPerson = "person"
)

const agentMayRun = "may run"

// verb is one word of trady's closed verb list with komando's class for
// it. A read-only verb only looks, so its commands are tier read.
type verb struct {
	class    string
	readOnly bool
}

// verbs is trady's closed list (spec section 3.1), each verb with
// komando's meaning. A verb outside it fails checkTable.
var verbs = map[string]verb{
	"add": {"inventory", false}, "create": {"inventory", false}, "edit": {"inventory", false},
	"list": {"inventory", true}, "show": {"inventory", true}, "rename": {"inventory", false},
	"remove": {"inventory", false}, "read": {"target", true}, "test": {"check", true},
	"run": {"run", false}, "start": {"life", false}, "stop": {"life", false}, "status": {"life", true},
	"install": {"setup", false}, "uninstall": {"setup", false},
	"get": {"settings", true}, "set": {"settings", false},
	"export": {"data", false}, "import": {"data", false},
	"update": {"about", false}, "version": {"about", true}, "schema": {"about", true}, "doctor": {"about", true},
}

// topNames is the closed list of first words (spec section 2.2): the
// built-ins, the five types and trady's own nouns. A new one needs the
// owner's yes.
var topNames = []string{
	"list", "status", "config", "update", "version", "schema", "agent", "doctor",
	"source", "transcript", "moment", "clip", "animation",
	"style", "template", "engine", "model",
}

// command is one row of the table.
type command struct {
	Path     string   `json:"path"`
	Usage    []string `json:"usage"`
	Short    string   `json:"short"`
	Tier     string   `json:"tier"`
	Agent    string   `json:"agent"`
	Flags    []flag   `json:"flags"`
	Engines  []string `json:"engines,omitempty"`
	Examples []string `json:"examples"`
	// Experimental says what CI does not check of the command on a system.
	Experimental string `json:"experimental,omitempty"`
	run          func(c call) int
}

// words splits the path: the type or noun words, then the verb.
func (c *command) words() (typ, verb string) {
	f := strings.Fields(c.Path)
	return strings.Join(f[:len(f)-1], " "), f[len(f)-1]
}

func (c *command) flag(name string) (flag, bool) {
	i := slices.IndexFunc(c.Flags, func(f flag) bool { return f.Name == name })
	if i < 0 {
		return flag{}, false
	}
	return c.Flags[i], true
}

// groups are the words that stand before a verb, with what they hold.
var groups = map[string]string{
	"source":      "Recordings in Trady's list: add, list, show, read what yt-dlp saved beside one, remove",
	"transcript":  "The timed text of a recording: create, import, read, export, remove",
	"moment":      "The parts of a recording worth cutting: score, pick, list, export, remove",
	"clip":        "Short captioned clips cut from the moments: create, list",
	"style":       "Caption styles, built in or in a file you change: list, show, export",
	"engine":      "Programs Trady runs and never ships: ffmpeg, whisper-cli and yt-dlp",
	"config":      "Trady's settings, in the sealed store: get, set",
	"model":       "Whisper models for transcripts: list, test, install",
	"agent":       "AI agents that use Trady: install the skill, start the MCP server",
	"agent skill": "The Trady skill for AI agents: install",
	"agent mcp":   "The local MCP server for AI agents, on stdin and stdout: start",
}

// largerModel says how a transcript picks its model and how to use a
// larger one: `model install` checks it and copies it in, and
// TRADY_WHISPER_MODEL puts it to use.
const largerModel = "A transcript uses the file TRADY_WHISPER_MODEL names when it is set, else base in ~/.trady/models. " +
	"For a larger model, more accurate and slower, run `trady model install small` (or medium), then set TRADY_WHISPER_MODEL to the path it was copied to. " +
	"Any other whisper.cpp model works by its path too, without a checksum: `trady model list` then shows it as custom."

// modelHome is where the whisper.cpp models are published.
const modelHome = "https://huggingface.co/ggerganov/whisper.cpp"

// groupNotes are lines a group's help shows above its last line.
var groupNotes = map[string]string{"model": largerModel}

// commands is the table, batch 1 of the command structure spec. It is
// filled in init because schema and help read it.
var commands []*command

func init() {
	commands = []*command{
		{Path: "list", Usage: []string{"trady list [--limit N]"}, Short: "List the recordings in Trady's list",
			Tier: tierRead, Agent: agentMayRun, Flags: []flag{flagLimit},
			Examples: []string{"trady list", "trady list --limit 5"}, run: cmdList},
		{Path: "status", Usage: []string{"trady status [--limit N]"}, Short: "Show the runs that go now and how the last ones ended",
			Tier: tierRead, Agent: agentMayRun, Flags: []flag{flagLimit},
			Examples: []string{"trady status", "trady status --limit 3"}, run: cmdStatus},
		{Path: "version", Usage: []string{"trady version"}, Short: "Show the version of Trady",
			Tier: tierRead, Agent: agentMayRun,
			Examples: []string{"trady version"}, run: cmdVersion},
		{Path: "schema", Usage: []string{"trady schema [COMMAND...]"}, Short: "Show every command, exit code and error code as data",
			Tier: tierRead, Agent: agentMayRun,
			Examples: []string{"trady schema", "trady schema moment add"}, run: cmdSchema},
		{Path: "doctor", Usage: []string{"trady doctor"}, Short: "Check the store, the engines and the models, with what to do next",
			Tier: tierRead, Agent: agentMayRun,
			Examples: []string{"trady doctor"}, run: cmdDoctor},

		{Path: "source add", Usage: []string{"trady source add NAME PATH [--dry-run]", "trady source add PATH... [--dry-run]", "trady source add [NAME] LINK [--keep-info] [--dry-run]"}, Flags: []flag{flagKeepInfo, flagDryRun},
			Short: "Add a recording to Trady's list, from a file or a link", Tier: tierChange,
			Agent: "may run; a LINK needs links on, which only a person turns on (`LINKS_ON_REQUIRED`, exit 6), and yt-dlp",
			Examples: []string{"trady source add ep1 ./episode.mp4", "trady source add ./ep1.mp4 ./ep2.mp4", "trady source add ep1 ./episode.mp4 --dry-run",
				"trady source add talk 'https://www.youtube.com/watch?v=dQw4w9WgXcQ'", "trady source add https://youtu.be/dQw4w9WgXcQ --keep-info --dry-run"}, run: sourceAdd},
		{Path: "source list", Usage: []string{"trady source list [--limit N]"}, Short: "List the recordings in Trady's list",
			Tier: tierRead, Agent: agentMayRun, Flags: []flag{flagLimit},
			Examples: []string{"trady source list", "trady source list --limit 10"}, run: sourceList},
		{Path: "source show", Usage: []string{"trady source show NAME"}, Short: "Show a recording with its transcript, moments and clips",
			Tier: tierRead, Agent: agentMayRun,
			Examples: []string{"trady source show ep1"}, run: sourceShow},
		{Path: "source read", Usage: []string{"trady source read NAME"}, Short: "Read what yt-dlp saved beside a recording: info, subtitles, chat",
			Tier: tierRead, Agent: agentMayRun,
			Examples: []string{"trady source read ep1"}, run: sourceRead},
		{Path: "source remove", Usage: []string{"trady source remove NAME [--dry-run]"}, Short: "Take a recording and its records out of Trady's list",
			Tier: tierChange, Agent: agentMayRun, Flags: []flag{flagDryRun},
			Examples: []string{"trady source remove ep1", "trady source remove ep1 --dry-run"}, run: sourceRemove},

		{Path: "transcript create", Usage: runUsage("trady transcript create NAME [--language CODE] [--voice-detection MODE] [--wait DURATION] [--dry-run]"),
			Short: "Make the timed text of a recording with whisper.cpp", Tier: tierChange, Agent: agentMayRun,
			Flags: append([]flag{flagLanguage, flagVoice}, runFlags...), Engines: []string{"ffmpeg", "whisper-cli"},
			Examples: []string{"trady transcript create ep1", "trady transcript create ep1 --language id", "trady transcript create ep1 --voice-detection on", "trady transcript create ep1 --wait 0", "trady transcript create ep1 --dry-run"}, Experimental: windowsRuns, run: transcriptCreate},
		{Path: "transcript import", Usage: []string{"trady transcript import NAME --from FILE [--language CODE] [--dry-run]"},
			Short: "Use an .srt or .vtt file as the transcript of a recording", Tier: tierChange, Agent: agentMayRun,
			Flags:    []flag{flagFrom, flagLanguage, flagDryRun},
			Examples: []string{"trady transcript import ep1 --from ./ep1.srt", "trady transcript import ep1 --from ./ep1.id.vtt --language id", "trady transcript import ep1 --from ./ep1.srt --dry-run"}, run: transcriptImport},
		{Path: "transcript read", Usage: []string{"trady transcript read NAME"}, Short: "Print the transcript of a recording",
			Tier: tierRead, Agent: agentMayRun,
			Examples: []string{"trady transcript read ep1"}, run: transcriptRead},
		{Path: "transcript export", Usage: []string{"trady transcript export NAME --to FILE [--overwrite] [--dry-run]"},
			Short: "Write the subtitles of the whole recording to one .srt file", Tier: tierChange, Agent: agentMayRun,
			Flags:    []flag{flagTo, flagOverwrite, flagDryRun},
			Examples: []string{"trady transcript export ep1 --to ./ep1.srt", "trady transcript export ep1 --to ./ep1.srt --overwrite", "trady transcript export ep1 --to ./ep1.srt --dry-run"}, run: transcriptExport},
		{Path: "transcript remove", Usage: []string{"trady transcript remove NAME [--dry-run]"}, Short: "Remove the transcript of a recording",
			Tier: tierChange, Agent: agentMayRun, Flags: []flag{flagDryRun},
			Examples: []string{"trady transcript remove ep1", "trady transcript remove ep1 --dry-run"}, run: transcriptRemove},

		{Path: "moment create", Usage: []string{"trady moment create NAME [--signals LIST] [--chat FILE] [--dry-run]"}, Short: "Score the transcript and save the best moments",
			Tier: tierChange, Agent: agentMayRun, Flags: []flag{flagSignals, flagChat, flagDryRun},
			Examples: []string{"trady moment create ep1", "trady moment create ep1 --signals words,loudness,scene", "trady moment create ep1 --signals words,topic", "trady moment create ep1 --chat ./ep1.live_chat.json --dry-run", "trady moment create ep1 --dry-run"}, run: momentCreate},
		{Path: "moment add", Usage: []string{"trady moment add NAME --start SEC --end SEC [--title TEXT] [--dry-run]"},
			Short: "Pick a moment of a recording yourself", Tier: tierChange, Agent: agentMayRun,
			Flags:    []flag{flagStart, flagEnd, flagTitle, flagDryRun},
			Examples: []string{`trady moment add ep1 --start 30 --end 62.5 --title "Why the plan failed"`, "trady moment add ep1 --start 120 --end 150 --dry-run"}, run: momentAdd},
		{Path: "moment list", Usage: []string{"trady moment list NAME [--limit N]"}, Short: "List the moments of a recording",
			Tier: tierRead, Agent: agentMayRun, Flags: []flag{flagLimit},
			Examples: []string{"trady moment list ep1"}, run: momentList},
		{Path: "moment export", Usage: []string{"trady moment export NAME --to FILE [--overwrite] [--dry-run]"},
			Short: "Write the moments to one edit list for a video editor: .edl or .csv", Tier: tierChange, Agent: agentMayRun,
			Flags:    []flag{flagTo, flagOverwrite, flagDryRun},
			Examples: []string{"trady moment export ep1 --to ./ep1.edl", "trady moment export ep1 --to ./ep1.csv --overwrite", "trady moment export ep1 --to ./ep1.edl --dry-run"}, run: momentExport},
		{Path: "moment remove", Usage: []string{"trady moment remove NAME ITEM [--dry-run]", "trady moment remove NAME --picked [--yes] [--dry-run]", "trady moment remove NAME --all [--yes] [--dry-run]"},
			Short: "Remove one moment, the picked moments or every moment", Tier: tierChange,
			Agent:    "may run; more than 3 at once needs `--yes` after the person agrees (`CONFIRM_REQUIRED`)",
			Flags:    []flag{flagPicked, flagAll, flagYes, flagDryRun},
			Examples: []string{"trady moment remove ep1 3f2a9c1d", "trady moment remove ep1 --picked", "trady moment remove ep1 --all --dry-run"}, run: momentRemove},

		{Path: "clip create", Usage: runUsage("trady clip create NAME [--to DIR] [--style STYLE] [--captions MODE] [--frame MODE] [--heading MODE] [--heading-text TEXT] [--heading-for SEC] [--teaser MODE] [--cut-pauses MODE] [--loudness MODE] [--sidecar MODE] [--overwrite] [--wait DURATION] [--dry-run]"),
			Short: "Cut the moments of a recording into captioned clips", Tier: tierChange, Agent: agentMayRun,
			Flags: append([]flag{flagTo, flagStyle, flagCaptions, flagFrame, flagHeading, flagHeadingText, flagHeadingFor, flagTeaser, flagCutPauses, flagLoudness, flagSidecar, flagOverwrite}, runFlags...), Engines: []string{"ffmpeg"},
			Examples: []string{"trady clip create ep1", "trady clip create ep1 --to ./clips --wait 0", "trady clip create ep1 --captions file --overwrite", "trady clip create ep1 --frame blur", "trady clip create ep1 --style karaoke", "trady clip create ep1 --style ./brand.json", "trady clip create ep1 --frame crop --heading on --teaser on", "trady clip create ep1 --cut-pauses on", "trady clip create ep1 --loudness on", "trady clip create ep1 --heading-text \"Watch this\" --heading-for all", "trady clip create ep1 --sidecar off", "trady clip create ep1 --dry-run"}, Experimental: windowsRuns, run: clipCreate},
		{Path: "clip list", Usage: []string{"trady clip list NAME [--limit N]"}, Short: "List the clips of a recording",
			Tier: tierRead, Agent: agentMayRun, Flags: []flag{flagLimit},
			Examples: []string{"trady clip list ep1"}, run: clipList},

		{Path: "style list", Usage: []string{"trady style list"}, Short: "List the caption styles",
			Tier: tierRead, Agent: agentMayRun,
			Examples: []string{"trady style list"}, run: styleList},
		{Path: "style show", Usage: []string{"trady style show STYLE"}, Short: "Show how a caption style looks: font, size, colours, place, heading",
			Tier: tierRead, Agent: agentMayRun,
			Examples: []string{"trady style show highlight", "trady style show ./brand.json"}, run: styleShow},
		{Path: "style export", Usage: []string{"trady style export STYLE --to FILE [--dry-run]"}, Short: "Write a caption style to a new file that you can change",
			Tier: tierChange, Agent: agentMayRun, Flags: []flag{flagTo, flagDryRun},
			Examples: []string{"trady style export highlight --to ./brand.json", "trady style export karaoke --to ./big.json --dry-run"}, run: styleExport},

		{Path: "config get", Usage: []string{"trady config get [KEY]"}, Short: "Show Trady's settings: links, and when and how it was set",
			Tier: tierRead, Agent: agentMayRun,
			Examples: []string{"trady config get", "trady config get links"}, run: configGet},
		{Path: "config set", Usage: []string{"trady config set KEY VALUE [--dry-run]"}, Short: "Set a setting: links on (a person, at a terminal) or off",
			Tier: tierChange, Agent: "may run `links off` and --dry-run; `links on` stops with NEEDS_PERSON: a person turns links on at a terminal",
			Flags:    []flag{flagDryRun},
			Examples: []string{"trady config set links on", "trady config set links off", "trady config set links on --dry-run"}, run: configSet},

		{Path: "engine list", Usage: []string{"trady engine list"}, Short: "List the programs Trady needs, found or missing",
			Tier: tierRead, Agent: agentMayRun,
			Examples: []string{"trady engine list"}, run: engineList},
		{Path: "engine test", Usage: []string{"trady engine test [NAME...]"}, Short: "Run each program once to see that it works",
			Tier: tierRead, Agent: agentMayRun,
			Examples: []string{"trady engine test", "trady engine test ffmpeg", "trady engine test yt-dlp"}, run: engineTest},
		{Path: "engine install", Usage: []string{"trady engine install NAME [--dry-run]"},
			Short: "Show the command that installs a program; trady installs nothing", Tier: tierChange,
			Agent: agentMayRun, Flags: []flag{flagDryRun},
			Examples: []string{"trady engine install ffmpeg", "trady engine install whisper-cli --dry-run", "trady engine install yt-dlp --dry-run"}, run: engineInstall},
		{Path: "model list", Usage: []string{"trady model list"}, Short: "List the whisper models, found or missing",
			Tier: tierRead, Agent: agentMayRun,
			Examples: []string{"trady model list"}, run: modelList},
		{Path: "model test", Usage: []string{"trady model test [NAME...]"}, Short: "Check that each whisper model has its SHA-256",
			Tier: tierRead, Agent: agentMayRun,
			Examples: []string{"trady model test", "trady model test base"}, run: modelTest},
		{Path: "model install", Usage: []string{"trady model install NAME [--dry-run]", "trady model install NAME --from FILE [--overwrite] [--dry-run]"},
			Short: "Check a downloaded whisper model and copy it in", Tier: tierChange,
			Agent: agentMayRun, Flags: []flag{flagFrom, flagOverwrite, flagDryRun},
			Examples: []string{"trady model install base", "trady model install base --from ./ggml-base.bin", "trady model install small", "trady model install base --from ./ggml-base.bin --dry-run"}, run: modelInstall},

		{Path: "agent skill install", Usage: []string{"trady agent skill install [--project] [--dry-run]"},
			Short: "Teach Claude Code, Codex, Cursor and other AI agents to use Trady", Tier: tierChange,
			Agent:    "may run with --project or --dry-run; the home-wide install stops with NEEDS_PERSON",
			Flags:    []flag{flagProject, flagDryRun},
			Examples: []string{"trady agent skill install --dry-run", "trady agent skill install --project"}, run: agentSkillInstall},
		{Path: "agent mcp start", Usage: []string{"trady agent mcp start [--dry-run]"},
			Short: "Serve the commands as MCP tools on stdin and stdout, for an AI agent", Tier: tierChange,
			Agent: "may run; its MCP client starts it, and it serves the commands an agent may run", Flags: []flag{flagDryRun},
			Examples: []string{"trady agent mcp start", "trady agent mcp start --dry-run"}, run: agentMCPStart},
	}
}

// windowsRuns says what CI checks of a long run on Windows, on every
// command that starts a run.
const windowsRuns = "on Windows, CI tests the long run's worker (start, --attach, --stop, --remove, one run at a time) with a stand-in job; the cut with ffmpeg and the transcript with whisper-cli are tested on Linux only"

// runUsage is the usage of a command that starts a long run: start is how
// it starts one; the other lines come back to one.
func runUsage(start string) []string {
	cmd := strings.Join(strings.Fields(start)[:3], " ") + " NAME --attach ID"
	return []string{start, cmd + " [--offset N] [--wait DURATION]", cmd + " --stop [--dry-run]", cmd + " --remove [--dry-run]"}
}

var flagName = regexp.MustCompile(`^--[a-z][a-z-]*$`)

// checkTable lists every way the table breaks the rules of the command
// structure spec: a verb outside the closed list, a first word outside the
// closed list, a command without a tier or with the wrong one, a flag with
// two meanings, a remove of many items an agent could run without --yes,
// and help that does not match the command.
func checkTable(cmds []*command) []string {
	var bad []string
	add := func(format string, a ...any) { bad = append(bad, fmt.Sprintf(format, a...)) }
	seen := map[string]bool{}
	meaning := map[string]flag{}
	for _, c := range cmds {
		if seen[c.Path] {
			add("%s: listed twice", c.Path)
		}
		seen[c.Path] = true
		typ, v := c.words()
		first := strings.Fields(c.Path)[0]
		if !slices.Contains(topNames, first) {
			add("%s: %q is not a top-level name of Trady", c.Path, first)
		}
		vb, ok := verbs[v]
		if !ok {
			add("%s: the verb %q is not in Trady's verb list", c.Path, v)
		}
		switch c.Tier {
		case tierRead, tierChange, tierSafety, tierPerson:
		case "":
			add("%s: no tier", c.Path)
		default:
			add("%s: unknown tier %q", c.Path, c.Tier)
		}
		if ok && vb.readOnly && c.Tier != "" && c.Tier != tierRead {
			add("%s: the verb %q only looks, so the tier is read, not %s", c.Path, v, c.Tier)
		}
		if ok && !vb.readOnly && c.Tier == tierRead {
			add("%s: the verb %q changes something, so the tier is not read", c.Path, v)
		}
		if c.Agent == "" {
			add("%s: no agent rule", c.Path)
		}
		if _, dry := c.flag("--dry-run"); ok && !vb.readOnly && !dry {
			add("%s: the verb %q changes something, so it takes --dry-run (spec 7.2)", c.Path, v)
		} else if ok && !vb.readOnly && !slices.ContainsFunc(c.Examples, func(e string) bool { return slices.Contains(splitExample(e), "--dry-run") }) {
			add("%s: the verb %q changes something, but it has no example with --dry-run (spec 2.5)", c.Path, v)
		}
		if _, many := c.flag("--all"); many && v == "remove" {
			if _, yes := c.flag("--yes"); !yes || !strings.Contains(c.Agent, codeConfirmRequired) {
				add("%s: a remove of many items needs --yes and an agent rule naming %s", c.Path, codeConfirmRequired)
			}
		}
		if typ != "" && groups[typ] == "" {
			add("%s: the group %q has no help line", c.Path, typ)
		}
		if c.Short == "" || len(c.Short) > 72 || strings.HasSuffix(c.Short, ".") {
			add("%s: the short help is empty, longer than 72 characters or ends with a full stop", c.Path)
		}
		if c.run == nil {
			add("%s: nothing runs it", c.Path)
		}
		for _, f := range c.Flags {
			if !flagName.MatchString(f.Name) || f.Meaning == "" {
				add("%s: flag %q needs a lower-case --name and a meaning", c.Path, f.Name)
			}
			if prev, ok := meaning[f.Name]; ok && prev != f {
				add("%s: flag %s has two meanings: %q (%s) and %q (%s)", c.Path, f.Name, prev.Meaning, prev.Value, f.Meaning, f.Value)
			}
			meaning[f.Name] = f
		}
		bad = append(bad, checkUsage(c)...)
	}
	return bad
}

// checkUsage checks that the usage lines and examples of c name its path
// and exactly its flags.
func checkUsage(c *command) []string {
	var bad []string
	inUsage := map[string]bool{}
	if len(c.Usage) == 0 {
		bad = append(bad, c.Path+": no usage line")
	}
	for _, u := range c.Usage {
		if !strings.HasPrefix(u+" ", "trady "+c.Path+" ") {
			bad = append(bad, fmt.Sprintf("%s: usage %q does not start with the command", c.Path, u))
		}
		for _, w := range strings.Fields(u) {
			if name := strings.Trim(w, "[]"); strings.HasPrefix(name, "--") {
				inUsage[name] = true
				if _, ok := c.flag(name); !ok {
					bad = append(bad, fmt.Sprintf("%s: usage names %s, which it does not have", c.Path, name))
				}
			}
		}
	}
	for _, f := range c.Flags {
		if !inUsage[f.Name] {
			bad = append(bad, fmt.Sprintf("%s: usage does not show %s", c.Path, f.Name))
		}
	}
	if len(c.Examples) == 0 {
		bad = append(bad, c.Path+": no example")
	}
	for _, e := range c.Examples {
		words := splitExample(e)
		if !strings.HasPrefix(strings.Join(words, " ")+" ", "trady "+c.Path+" ") {
			bad = append(bad, fmt.Sprintf("%s: example %q runs another command", c.Path, e))
			continue
		}
		for _, w := range words {
			if strings.HasPrefix(w, "--") {
				if _, ok := c.flag(w); !ok {
					bad = append(bad, fmt.Sprintf("%s: example %q has %s, which it does not have", c.Path, e, w))
				}
			}
		}
	}
	return bad
}

// splitExample splits an example line into words as a shell would, for
// the quotes the examples use.
func splitExample(s string) []string {
	var words []string
	var cur strings.Builder
	quote, in := rune(0), false
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote, in = r, true
		case quote == 0 && r == ' ':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteRune(r)
			in = true
		}
	}
	if in {
		words = append(words, cur.String())
	}
	return words
}
