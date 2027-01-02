# Trady

[![CI](https://github.com/sgnd/trady/actions/workflows/ci.yml/badge.svg)](https://github.com/sgnd/trady/actions/workflows/ci.yml)
[![License: AGPL-3.0](https://img.shields.io/badge/License-AGPL--3.0-blue.svg)](LICENSE)

**One local command line that turns your long recordings into short captioned clips. For you and your AI agent.**

[Website](https://trady.efolusi.com) · [Install](#install) · [Quick start](#quick-start) · [Docs](#docs)

A long recording holds a few minutes worth sharing. Finding them, cutting
them and adding captions usually means an editor, a web service that wants
your upload, and your own scripts. Trady does it on your machine, behind
one command that you and an AI agent (Claude Code, Codex, Cursor, Gemini
CLI, your own bot) can both use:

- It finds the moments from a local transcript and cuts them with ffmpeg.
- Captions are burned in from speech that whisper.cpp turns into text on
  your machine.
- Nothing is uploaded. Trady has no network code, and its records are
  encrypted (AES-256-GCM) in `~/.trady`. A YouTube or TikTok link is
  fetched by the yt-dlp you installed, only after you turned links on
  ([Links](docs/features/links.md)).
- Readable text for you in a terminal, JSON for an agent or a script.
- One file to install: a static Go binary, built like
  [Komando](https://github.com/sgnd/komando).

## Install

Each release has a build for macOS, Linux and Windows, on amd64 and arm64.

On macOS or Linux, open a terminal and paste:

```bash
curl --proto '=https' --tlsv1.2 -fsSL https://raw.githubusercontent.com/sgnd/trady/main/install.sh | sh
```

It installs the newest release, and only when the download matches the
release's `checksums.txt`.

With Homebrew, on macOS or Linux:

```bash
brew install sgnd/tap/trady
```

The formula installs the same release archive and checks it against the
SHA-256 from the release's `checksums.txt`; update with `brew upgrade trady`.

With Scoop, on Windows:

```powershell
scoop bucket add sgnd https://github.com/sgnd/scoop-bucket
scoop install sgnd/trady
```

The manifest installs the release archive for your CPU and checks it
against the SHA-256 from the release's `checksums.txt`; update with
`scoop update` and then `scoop update trady`.

With [Go](https://go.dev/dl/) installed, on any system:

```bash
go install github.com/sgnd/trady/cmd/trady@latest
```

This builds Trady from source on your computer. Go checks the source
against its public checksum database; it does not check a release's
`checksums.txt`, so the ways above stay the recommended ones
([Install](docs/features/install.md#go-install)).

Or download the archive for your computer from
[Releases](https://github.com/sgnd/trady/releases), check it against
`checksums.txt`, unpack it, and put `trady` (`trady.exe` on Windows) in a
folder on your `PATH`:

| Computer | Archive |
|---|---|
| Mac with Apple silicon | `trady_darwin_arm64.tar.gz` |
| Mac with Intel | `trady_darwin_amd64.tar.gz` |
| Linux | `trady_linux_amd64.tar.gz`, `trady_linux_arm64.tar.gz` |
| Windows | `trady_windows_amd64.zip`, `trady_windows_arm64.zip` |

The macOS build is not notarized, so macOS blocks a `trady` that a browser
downloaded: run `xattr -d com.apple.quarantine trady` once, or use
install.sh, which downloads with curl. [Install](docs/features/install.md)
has the steps.

Check that it works:

```bash
trady version
trady doctor
```

Clips need `ffmpeg` (it brings `ffprobe`), and captions need `whisper-cli`
and a model. A command that lacks one stops with `ENGINE_MISSING` or
`MODEL_MISSING` (exit 3) and starts nothing. `trady doctor` prints the exact
command for each missing one; `trady engine install NAME` and `trady model
install NAME` say where it comes from and its licence. Trady never
downloads or installs anything itself:

| System | ffmpeg | whisper-cli | Model |
|---|---|---|---|
| macOS | `brew install ffmpeg-full && export PATH="$(brew --prefix ffmpeg-full)/bin:$PATH"` | `brew install whisper-cpp` | `curl -fL -o ggml-base.bin https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-base.bin`, then `trady model install base --from ggml-base.bin` |
| Linux | `sudo apt install ffmpeg` | build whisper.cpp from its repository ([steps](docs/features/captions.md)) | the same two commands as on macOS |
| Windows | `winget install Gyan.FFmpeg` | `whisper-bin-x64.zip` from [whisper.cpp releases](https://github.com/ggml-org/whisper.cpp/releases) | the same with `curl.exe`; it runs in cmd and in PowerShell |

`model install --from` checks the file against the model's SHA-256 before
it copies it into `~/.trady/models`. The larger models `small` and `medium`
come in the same way ([A larger model](docs/features/captions.md#a-larger-model)).

Burned-in captions need an ffmpeg built with libass. Homebrew's `ffmpeg` is
not: with it, `clip create` cuts each clip and saves its captions as an
`.srt` beside it. So the macOS line installs the Homebrew formula
`ffmpeg-full`, which is built with libass. It is keg-only, so the line puts
its folder first on your `PATH`; add the `export` line to your shell
profile to keep it. Then run `trady doctor`, which says which ffmpeg it
found and whether it burns captions in.

On Windows (amd64; arm64 is built and vetted), CI runs Trady's tests, and the Scoop bucket's check installs
Trady and runs it. Those tests cover the long run's worker (start,
`--attach`, `--stop`, `--remove`, one run at a time) with a stand-in job;
the cut with ffmpeg and the transcript with whisper-cli are tested on
Linux only. `trady schema` says so on both commands.

More detail: [Install](docs/features/install.md). To remove Trady, follow
[Uninstall](docs/features/install.md#uninstall): removing `~/.trady`
deletes your records.

## Quick start

```bash
trady source add ep1 ./episode.mp4
trady clip create ep1 --to ./clips
trady clip list ep1
```

The first command makes Trady's sealed store. On macOS its key goes to
your login Keychain, so a locked Keychain can ask for your password; when
the Keychain gives no answer in 20 seconds, the command stops with
`STORE_KEY_FAILED`. Set `TRADY_KEYCHAIN=off` to keep the key in a file,
`store.key`, or `TRADY_VAULT_PASS` to derive it from a passphrase, before
that first command. On Linux and Windows the key is `store.key`. See
[Store](docs/features/store.md).

`clip create` makes the transcript (when whisper.cpp and a model are
installed) and the moments first, when the recording has none. Each step
has its own command too: `transcript create`, `moment create`.

Transcribing and cutting take minutes, so they run in a worker that keeps
going after the command ends. The command waits for it one minute
(`--wait`); a run still going exits 7 with its ID, and `trady clip create
ep1 --attach ID` reads on. `trady status` lists every run. See
[Clips](docs/features/clips.md#long-runs).

Agents: set `TRADY_AGENT=1`, prefer `-o json`, start with `trady doctor`
and `trady schema`.

To choose the moments yourself (or let your agent choose them), read the
transcript with `trady transcript read ep1`, then:

```bash
trady moment add ep1 --start 30 --end 62.5 --title "Why the plan failed"
trady clip create ep1 --to ./clips   # cuts exactly your picks
trady moment remove ep1 --picked     # back to scored moments
```

## Connect your AI agent

```bash
trady agent skill install            # for every project of yours
trady agent skill install --project  # only for the folder you are in
trady agent skill install --dry-run  # show where it would write
```

It writes the Trady skill to `~/.claude/skills/trady/SKILL.md` (Claude Code)
and `~/.agents/skills/trady/SKILL.md` (Codex, Cursor, Gemini CLI, Cline,
Factory, Kiro's command line from 3.7.1 and others), and, when you have a `~/.kiro`
folder, to `~/.kiro/skills/trady/SKILL.md` (the Kiro app), and nothing else. It makes no network call. Run it again after an update: a
changed file is kept as `.bak`. The home-wide install is for a person: an agent that
tries gets `NEEDS_PERSON`, except with `--project` or `--dry-run`. See [AGENTS.md](AGENTS.md) for
agents that read no skills.

An agent with an MCP client (Claude Desktop, Claude Code, Cursor, Codex)
can use Trady's commands as tools instead. The client starts `trady agent
mcp start`, which talks MCP on stdin and stdout, listens on no port, and
gives each tool the JSON of its command:

```bash
claude mcp add trady -- trady agent mcp start
```

The config for each client is in [MCP server](docs/features/mcp.md).

## Commands

A command is `trady TYPE VERB NAME [ITEM] [flags]`, where NAME is the
recording's name. Every command takes `-o json|text|auto` and `--help`, and
every command that changes something takes `--dry-run`; `trady schema`
prints all of them as data, with their exit and error codes. Without `-o`
(`auto`) a command prints text in a terminal and JSON when its output is not
a terminal (a pipe, a file, a script), errors too, on stdout; `-o text` keeps
the text ([Output](docs/features/output.md)). A command
that starts a run also takes `--wait DURATION`, `--attach ID`, `--offset
N`, `--stop` and `--remove`.

| Command | What it does |
|---|---|
| `trady list` | List the recordings in Trady's list |
| `trady status` | Show the runs that go now and how the last ones ended |
| `trady version` | Show the version of Trady |
| `trady schema [COMMAND...]` | Show every command, exit code and error code as data |
| `trady doctor` | Check the store, the engines and the models, with what to do next |
| `trady source add NAME PATH` | Add a recording; `trady source add PATH...` adds each file under its own name; `trady source add [NAME] LINK` fetches a YouTube or TikTok video with your yt-dlp when links are on (`--keep-info` keeps its info file and subtitles) |
| `trady source list` | List the recordings |
| `trady source show NAME` | Show a recording with its transcript, moments and clips |
| `trady source read NAME` | Read what yt-dlp saved beside a recording (info file, subtitles, live chat), with the command that uses each |
| `trady source remove NAME` | Take a recording and its records out of Trady's list; your files stay; a link's video goes with the folder Trady made for it |
| `trady transcript create NAME` | Make the timed text of a recording with whisper.cpp, as a long run; `--language CODE` (such as `id`) names the language instead of auto, `--voice-detection on` leaves out the parts without speech |
| `trady transcript import NAME --from FILE` | Use an `.srt` or `.vtt` file as the transcript instead of transcribing; it has no word times, so captions show one line per segment |
| `trady transcript read NAME` | Print the transcript |
| `trady transcript export NAME --to FILE` | Write the subtitles of the whole recording to one `.srt` file; `--overwrite` replaces one Trady wrote |
| `trady transcript remove NAME` | Remove the transcript |
| `trady moment create NAME` | Score the transcript and save the best moments; picks stay; `--signals words,loudness,chat,scene,topic` adds local signals, `--chat FILE` a chat file |
| `trady moment add NAME --start SEC --end SEC` | Pick a moment yourself |
| `trady moment list NAME` | List the moments of a recording |
| `trady moment export NAME --to FILE` | Write the moments to one edit list for a video editor: a file ending in `.edl` or `.csv`; `--overwrite` replaces one Trady wrote |
| `trady moment remove NAME ITEM` | Remove one moment, or the picks (`--picked`), or all (`--all`) |
| `trady clip create NAME` | Cut the moments into captioned clips, as a long run, each with a `.json` beside it (`--to DIR`, `--style NAME\|FILE`, `--captions burn\|file\|off`, `--frame original\|crop\|blur`, `--heading on\|off`, `--heading-text TEXT`, `--heading-for SEC\|all`, `--teaser on\|off`, `--cut-pauses on\|off`, `--loudness on\|off`, `--sidecar on\|off`, `--overwrite`) |
| `trady clip list NAME` | List the clips of a recording |
| `trady style list` | List the caption styles |
| `trady style show NAME\|FILE` | Show how a caption style looks: font, size, colours, place, heading |
| `trady style export NAME --to FILE` | Write a caption style to a new file that you change and use with `--style FILE` |
| `trady config get [KEY]` | Show Trady's settings: `links`, and when and how it was set |
| `trady config set KEY VALUE` | `links on` (a person types `fetch links` at a terminal) or `links off` |
| `trady engine list` | List the programs Trady needs (ffmpeg, whisper-cli, and yt-dlp for links), found or missing |
| `trady engine test [NAME...]` | Run each program once to see that it works |
| `trady engine install NAME` | Show where a program comes from and the command that installs it; Trady installs nothing |
| `trady model list` | List the whisper models, found or missing |
| `trady model test [NAME...]` | Check each whisper model against its SHA-256 |
| `trady model install NAME` | Show how to get a model; `--from FILE` checks a downloaded one and copies it in |
| `trady agent skill install` | Teach Claude Code, Codex, Cursor and other AI agents to use Trady |
| `trady agent mcp start` | Serve the commands as MCP tools on stdin and stdout, for an AI agent |

## Scope

With a transcript, `moment create` ranks moments with simple local rules
(cue words in English or Indonesian, questions, numbers, speech pace), not
an AI judge. Without one
it uses evenly spaced windows. `--signals` adds optional local signals:
loud peaks, spikes in a chat file you already have (`--chat`), changes
of the picture, and changes of topic in the transcript, each read with
ffmpeg or from the file, without a model
([Clips](docs/features/clips.md#signals)). Moments you pick with `moment add` replace
the scored ones. Clips are cut with ffmpeg, and captions are burned in word
by word when whisper.cpp and a model are installed, in the style `highlight`: up to four words a line,
each word fills with colour while it is spoken. Four more built-in styles (`karaoke`, `boxed`,
`lower-third`, `minimal`) and your own style files change the look of the captions and the heading
([Captions](docs/features/captions.md#style-files)). The edges of a scored
moment move into the pauses of the recording, so a clip does not open
inside a word or end on the next one ([Clips](docs/features/clips.md#scope)).

## Docs

- [Features](docs/features/README.md)
- [Install](docs/features/install.md)
- [Store](docs/features/store.md)
- [Clips](docs/features/clips.md)
- [Captions](docs/features/captions.md)
- [Privacy](docs/features/privacy.md)
- [Links](docs/features/links.md)
- [Output](docs/features/output.md)
- [MCP server](docs/features/mcp.md)
- [Roadmap](docs/plan.md)
- [Changelog](CHANGELOG.md)
- [Contributing](CONTRIBUTING.md)
- [Security](SECURITY.md)

## License

Trady is free and open source under the
[GNU Affero General Public License v3.0](LICENSE) (AGPL-3.0). You can use it
for any purpose, at home or at work. If you change Trady and give it to
others, or let them use it over a network, you must share the source code
of your version under the same license.

Want to build Trady into a closed-source product, or does your company
not allow AGPL software? A [commercial license](COMMERCIAL_LICENSE.md) is
available. Contributors sign a short
[Contributor License Agreement](CLA.md) once.

© Sugeng Agung Suganda
