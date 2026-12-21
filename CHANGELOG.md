# Changelog

All notable changes are listed here, newest first. Versions follow
[Semantic Versioning](https://semver.org), and the format follows
[Keep a Changelog](https://keepachangelog.com).

Below 1.0.0, a patch release (`0.0.x`) has only fixes, tests and docs, and
a minor release (`0.x.0`) adds a feature or changes existing use. Many
changes go into one release; not every merge gets a tag.

## [Unreleased]

### Changed

- The command tree follows komando's: `trady TYPE VERB NAME [ITEM] [flags]` for `source`, `transcript`, `moment` and `clip`, and `trady NOUN [KIND] VERB` for trady's own things. One table in the code is the source of the router, `--help` at every level and `trady schema`. Old names answer "unknown command"; there are no aliases:

  | Was | Now |
  |---|---|
  | `source add PATH --name NAME` | `source add NAME PATH`, or `source add PATH...` |
  | `source transcribe NAME` | `transcript create NAME` |
  | `source transcript NAME` | `transcript read NAME` |
  | `source rm NAME` | `source remove NAME` (also its transcript, moments, clips and runs; files stay) |
  | `project create`, `list`, `get`, `status` | gone: moments and clips hang on the recording; `source show NAME`, `status` |
  | `project run NAME --out DIR` | `clip create NAME --to DIR` |
  | `project rm` | `moment remove NAME --all` |
  | `moment set NAME --start --end --title` | `moment add NAME --start SEC --end SEC --title TEXT` |
  | `moment set NAME --clear` | `moment remove NAME --picked` |
  | `job list`, `job get` | `status` |
  | `guide install` | `agent skill install` |
  | `guide`, `help` | `--help` or `-h` on any command, the skill, `trady schema` |

- Error codes follow komando's `<SUBJECT>_<OUTCOME>` rule, and the exit codes are komando's: 0, 1, 2, 3, 6, 7 and 8. A missing ffmpeg, ffprobe or whisper-cli is `ENGINE_MISSING` and a missing model `MODEL_MISSING`, both exit 3 (was `TOOL_MISSING`, exit 6, the code komando keeps for a safety stop). `NOT_FOUND` is `SOURCE_NOT_FOUND`, `CONFLICT` is `SOURCE_EXISTS`, `NO_TRANSCRIPT` is `TRANSCRIPT_NOT_FOUND`, and the store's `KEY` and `LOCKED` are `STORE_KEY_FAILED` and `STORE_LOCKED`, exit 1 (were exit 6).
- `trady schema` prints every command with its type, verb, class, tier, what an AI agent may do, its flags and examples, plus the global flags, the exit codes, the error codes and the store version.
- `store.db` keeps a format version. A store without one is version 1; this release writes version 2, where moments, clips and runs hang on their recording. Opening a version 1 store upgrades it in one write and keeps the old file as `store.db.v1.bak`. A store from a newer trady is refused with `STORE_NEWER`.
- `-o text` prints words for every command; `source add`, `source remove` and `moment set` printed JSON before. `-o` with any value but `json`, `text` or `auto` is a usage error.
- `agent skill install` no longer writes `~/.cursor/skills`: Cursor reads `~/.agents/skills`.
- Release headings are `## vX.Y.Z` and the release title is the tag.
- The README quick start uses `trady`, with caption setup for each system.

### Added

- `source show`, `transcript remove`, `moment create` (score without cutting), and `moment remove NAME ITEM` to drop one moment before `clip create`. `clip create` cuts the moments a recording has and scores new ones only when it has none.
- `--limit N` on `list`, `source list`, `moment list`, `clip list` and `status`; a cut list sets `meta.truncated`.
- Word-by-word captions. `transcript create` asks whisper.cpp for word times (`-ml 1 -sow`) and keeps them with the transcript. `clip create` burns them in with ffmpeg and libass as an ASS file: up to four words a line, each word fills with colour while it is spoken, sized for the video (portrait or landscape). A transcript made before this release has line times only: its clips keep the old one-line captions, and `transcript create` again gives word by word.
- `doctor` prints the exact next command for each missing tool (ffmpeg, whisper-cli, the model) for macOS, Linux and Windows. It prints them and runs nothing.
- `moment add NAME --start SEC --end SEC [--title TEXT]` records the moments a person or an agent picked (5 to 180 seconds, at most 8, no two overlapping), and `moment remove NAME --picked` removes the picks. `clip create` cuts exactly the picks when there are any, and keeps them across runs.
- `agent skill install` teaches Claude Code (`~/.claude/skills`), Codex, Cursor and Gemini CLI (`~/.agents/skills`), with `--project`, `--dry-run` and a `.bak` of a changed file. It writes the skill that is built into the binary. The home-wide install is a person's to run; an agent may add `--project` (from a project folder, not from the home folder) or `--dry-run`, and gets `NEEDS_PERSON` otherwise.
- `moment remove --picked` and `--all` of more than 3 moments by an AI agent stop with `CONFIRM_REQUIRED` (exit 6). The agent asks the person, then runs it again with `--yes`. A person is not asked.
- `skills/trady/SKILL.md`, `AGENTS.md` and the README list exactly the commands the binary has; a test fails when they drift.

### Removed

- `secret set`, `list`, `show` and `rm`, and the vault behind them: no command needs a secret. The store of records stays sealed. Secrets stored by v0.0.1 are not deleted: they stay in `store.db.v1.bak` (and sealed in `store.db`), and v0.0.1 reads them from that copy. [docs/features/store.md](docs/features/store.md) says how to go back to v0.0.1.

### Fixed

- `clip create` without ffmpeg no longer exits 0 with no clip. It keeps the moments, marks each clip `skipped`, records the run as `failed`, and fails with `ENGINE_MISSING` (exit 3).

## v0.0.1 - 2026-11-18

The first release of trady.

The macOS binaries are not signed or notarized yet, so macOS warns the
first time you run `trady`. To allow it, open System Settings, then Privacy
& Security, and click "Open Anyway" next to the message about trady. Then
run `trady` again.

Known issues:

- `-o text` prints JSON instead of a table for `source add`,
  `project create` and `secret set`.
- CI downloads the whisper tiny model without a hash check. This affects
  only the CI test, never a release file.

### Added

- Sealed local store under `~/.trady` (`TRADY_HOME`), with three key modes:
  passphrase (`TRADY_VAULT_PASS`), keychain, or key file.
- Vault for secrets: `trady secret set NAME --from-env VAR`, plus `list`,
  `show` and `rm`. A value on the command line is refused, and an AI agent
  cannot reveal a value.
- Media flow: `trady source add|list|rm`, `trady project create|list|get|status|run|rm`,
  `trady moment list`, `trady clip list`, `trady job list|get`, `trady list`.
- `trady source transcribe` and `trady source transcript`: local
  transcription with whisper.cpp. `trady project run` burns captions into
  each clip when a transcript exists or can be made.
- `trady project run` picks moments from the transcript: 15 to 60 second
  windows on sentence edges, ranked locally by cue words, questions,
  numbers and speech pace. Without a transcript it uses evenly spaced
  placeholders; the `selection` field says which.
- trady makes no network calls. `trady doctor` says so in a new `network`
  field, and a test keeps network code out of the binary.
- Releases: `make dist` builds an archive per platform and
  `checksums.txt`; a `v*` tag runs every check, then publishes them with
  build provenance. `install.sh` installs the newest release and checks its
  sha256 first.
- `trady doctor`, `trady guide`, `trady schema`, and `-o json` output with a
  stable envelope for AI agents.

### Fixed

- A source or project name that is already taken fails with `CONFLICT`
  (exit 8) instead of making a second record.
- Empty lists are `[]` in JSON, not `null`.
- `trady project rm` also removes the project's moments and clips.
- Running `trady project run` again replaces the last run's moments and
  clips instead of adding more.
- A vault passphrase shorter than 15 characters fails with `KEY` (exit 6).
- `trady secret list` with no secrets gives `[]`, not `null`.
- `trady secret set` hides a value typed at a terminal.
- Secret names are 1 to 64 letters, digits, `_`, `-` or `.`; others fail
  with `USAGE`.
- `trady clip export` is gone: it only repeated `trady clip list`.
- Help text and `trady schema` print the same usage lines, from one list.
- Docs, help text and comments: em dashes removed, bold list headers turned
  into tables or plain lists, and "e2ee" replaced by what the store does
  (AES-256-GCM on this machine).
- `trady guide install` no longer reads `skills/trady/SKILL.md` from the
  current folder, which let a repo plant instructions for your AI agent.
  The installed skill comes from the binary.
- Caption text drops `{ } < > \`, so words in a recording cannot restyle
  or hide captions.
- `trady secret show --reveal` asks the person in a window of their own
  (macOS, or Linux with zenity). An AI agent in a pseudo-terminal can no
  longer pass as a person. Cancel gives `DECLINED`; no window gives
  `NEEDS_PERSON`.
- On macOS the store key reaches the keychain through `security -i` on
  stdin, not as a command line argument.
- Every command rejects unknown flags, flags without a value, and missing
  or extra arguments (`USAGE`, exit 2).
