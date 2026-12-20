# Changelog

All notable changes are listed here, newest first. Versions follow
[Semantic Versioning](https://semver.org), and the format follows
[Keep a Changelog](https://keepachangelog.com).

Below 1.0.0, a patch release (`0.0.x`) has only fixes, tests and docs, and
a minor release (`0.x.0`) adds a feature or changes existing use. Many
changes go into one release; not every merge gets a tag.

## [Unreleased]

### Added

- Word-by-word captions. `source transcribe` now asks whisper.cpp for word times (`-ml 1 -sow`) and keeps them with the transcript. `project run` burns them in with ffmpeg and libass as an ASS file: up to four words a line, each word fills with colour while it is spoken, sized for the video (portrait or landscape). A transcript made before this release has line times only: its clips keep the old one-line captions, and `source transcribe` again gives word by word.
- `doctor` prints the exact next command for each missing tool (ffmpeg, whisper-cli, the model) for macOS, Linux and Windows. It prints them and runs nothing.
- `moment set PROJECT --start SEC --end SEC [--title TEXT]` records the moments a person or an agent picked (5 to 180 seconds, at most 8, no two overlapping), and `moment set PROJECT --clear` removes the picks. `project run` cuts exactly the picks when there are any, and keeps them across runs.
- `guide install` now teaches Claude Code (`~/.claude/skills`), Codex, Cursor and Gemini CLI (`~/.agents/skills`), with `--project`, `--dry-run` and a `.bak` of a changed file. It writes the skill that is built into the binary. The home-wide install is a person's to run; an agent may add `--project` (from a project folder, not from the home folder) or `--dry-run`, and gets `NEEDS_PERSON` otherwise.
- `skills/trady/SKILL.md`, `AGENTS.md` and the README list exactly the commands the binary has; a test fails when they drift.

### Fixed

- `project run` without ffmpeg no longer exits 0 with no clip. It keeps the moments, marks each clip `skipped`, sets the job and project to `failed`, and fails with `TOOL_MISSING` (exit 6).

### Changed

- `guide install` no longer writes `~/.cursor/skills`: Cursor reads `~/.agents/skills`.
- Release headings are `## vX.Y.Z` and the release title is the tag.
- The README quick start uses `trady`, with caption setup for each system.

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
